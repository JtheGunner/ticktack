package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/JtheGunner/ticktack/internal/agentstate"
	"github.com/JtheGunner/ticktack/internal/paths"
	"github.com/JtheGunner/ticktack/launchd"
)

const (
	// restartPoll is the pause between two looks at something the restart
	// waits for, and between two bootstrap attempts.
	restartPoll = 5 * time.Second
	// restartProgramWait is how long a missing agent program is waited for. An
	// upgrade removes the old binary before the new one is in place.
	restartProgramWait = 5 * time.Minute
	// restartLockWait is how long a running booking run is waited for.
	restartLockWait   = 10 * time.Minute
	bootstrapAttempts = 3
	// restartHandedOffEnv is set in the environment of a restart that another
	// binary handed over, so that it never hands over again.
	restartHandedOffEnv = "TICKTACK_RESTART_HANDED_OFF"
)

// restartDeps holds everything `agent restart` touches outside of pure logic.
type restartDeps struct {
	Home string
	// ZDotDir is the value of $ZDOTDIR, where `init` put the zsh hook.
	ZDotDir string
	GOOS    string
	UID     int
	// Launchctl runs launchctl with args and returns its combined output.
	Launchctl func(ctx context.Context, args ...string) (string, error)
	// StatePath returns the path of the file naming the binary the agent runs.
	StatePath func() (string, error)
	// RefreshStatePath returns the path of the file naming the binary the
	// installed files were last refreshed for.
	RefreshStatePath func() (string, error)
	AcquireLock      func() (func(), error)
	// Sleep waits for d and returns early with an error once ctx is done.
	Sleep func(ctx context.Context, d time.Duration) error
	Now   func() time.Time
	// Running returns the identity the binary of this process had when it
	// started, before an upgrade could move a link to another one.
	Running func() (agentstate.Identity, error)
	// HandedOff tells that another binary handed this restart over.
	HandedOff bool
	// Exec replaces this process with program run with args. It returns only
	// when that fails.
	Exec func(program string, args []string) error
	// Refresh updates the installed files before an upgraded agent starts.
	Refresh func() error
	Logf    func(format string, args ...any)
}

func newAgentRestartCommand() *cobra.Command {
	var settle time.Duration
	cmd := &cobra.Command{
		Use:   "restart",
		Short: msgAgentRestartShort,
		Long:  msgAgentRestartLong,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAgentRestart(cmd.Context(), defaultRestartDeps(cmd), settle)
		},
	}
	cmd.Flags().DurationVar(&settle, "settle", 0, msgAgentRestartSettleFlag)
	return cmd
}

func defaultRestartDeps(cmd *cobra.Command) restartDeps {
	doctor := defaultDoctorDeps(cmd)
	out := cmd.OutOrStdout()
	return restartDeps{
		Home:             doctor.Home,
		ZDotDir:          doctor.ZDotDir,
		GOOS:             doctor.GOOS,
		UID:              doctor.UID,
		Launchctl:        runLaunchctl,
		StatePath:        paths.AgentStatePath,
		RefreshStatePath: paths.RefreshStatePath,
		AcquireLock:      acquireBookingLock,
		Sleep:            sleepContext,
		Now:              time.Now,
		// Read now, before the settle: an upgrade moves the link the
		// executable path leads through.
		Running:   identityAtStart(os.Executable),
		HandedOff: os.Getenv(restartHandedOffEnv) != "",
		Exec:      execHandedOff,
		Refresh:   func() error { return refreshForAgent(doctor.Home, doctor.ZDotDir) },
		// A result that cannot be printed has nowhere else to go.
		Logf: func(format string, args ...any) { _, _ = fmt.Fprintf(out, format+"\n", args...) },
	}
}

// execHandedOff replaces this process with program run with args and marks the
// restart as handed over in its environment.
func execHandedOff(program string, args []string) error {
	env := append(os.Environ(), restartHandedOffEnv+"=1")
	return syscall.Exec(program, append([]string{program}, args...), env)
}

// sleepContext waits for d. It returns the error of ctx when ctx ends first.
func sleepContext(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// runAgentRestart reloads the launchd agent when it does not run the installed
// binary, and loads it when it is not loaded. Once per installed binary it also
// refreshes the installed files, whether or not the agent needs a reload. It
// first waits settle, so that an upgrade in progress can finish. The agent is left alone while its program is
// missing and while a booking run is active.
func runAgentRestart(ctx context.Context, deps restartDeps, settle time.Duration) error {
	if settle < 0 {
		return errors.New(msgAgentRestartSettleNegative)
	}
	if deps.GOOS != "darwin" {
		deps.Logf("%s", msgAgentRestartNotMac)
		return nil
	}
	if deps.Home == "" {
		return errors.New(msgAgentRestartNoHome)
	}
	if err := deps.Sleep(ctx, settle); err != nil {
		return err
	}
	plist := agentPlistPath(deps.Home)
	data, err := os.ReadFile(plist)
	if errors.Is(err, os.ErrNotExist) {
		deps.Logf(msgAgentRestartNotInstalled, SanitizeForTerminal(plist))
		return nil
	}
	if err != nil {
		return fmt.Errorf(msgAgentRestartPlistBad, plist, err)
	}
	program, err := launchd.ProgramPath(data)
	if err != nil {
		return fmt.Errorf(msgAgentRestartPlistBad, plist, err)
	}
	if err := waitForProgram(ctx, deps, program); err != nil {
		return err
	}
	handOff, err := shouldHandOff(deps, program)
	if err != nil {
		return err
	}
	if handOff {
		deps.Logf(msgAgentRestartHandOff, SanitizeForTerminal(program))
		if err := deps.Exec(program, []string{"agent", "restart"}); err != nil {
			return fmt.Errorf(msgAgentRestartHandOffFailed, program, err)
		}
		return nil
	}
	stale, err := agentIsStale(deps.StatePath, program, func(err error) {
		deps.Logf(msgAgentRestartStateBad, SanitizeForTerminal(err.Error()))
	})
	if err != nil {
		return err
	}
	loaded, err := agentIsLoaded(ctx, deps)
	if err != nil {
		return err
	}
	installed, due, err := refreshIsDue(deps, program)
	if err != nil {
		return err
	}
	if !stale && loaded {
		if !due {
			return nil
		}
		return refreshAndRecord(deps, installed)
	}

	// Once the agent is booted out, the reload runs to its end: a signal before
	// the bootstrap would leave the agent unloaded.
	reloadCtx := context.WithoutCancel(ctx)
	if err := stopAgent(ctx, deps); err != nil {
		return err
	}
	// A failed refresh is reported but does not keep the agent stopped.
	var refreshErr error
	if due {
		refreshErr = refreshAndRecord(deps, installed)
	}
	if err := startAgent(reloadCtx, deps, plist); err != nil {
		return errors.Join(refreshErr, err)
	}
	deps.Logf("%s", msgAgentRestartDone)
	return refreshErr
}

// shouldHandOff reports whether the restart belongs to the installed program
// because this process runs another binary. An upgrade starts the update job
// before it moves the link to the new binary, and only the new binary refreshes
// the installed files to its own version. A restart that was handed over never
// hands over again, so the two binaries cannot hand it back and forth.
func shouldHandOff(deps restartDeps, program string) (bool, error) {
	if deps.HandedOff {
		return false, nil
	}
	running, err := deps.Running()
	if err != nil {
		deps.Logf(msgAgentRestartRunningUnknown, SanitizeForTerminal(err.Error()))
		return false, nil
	}
	installed, err := agentstate.Of(program)
	if err != nil {
		return false, err
	}
	return !running.Same(installed), nil
}

// waitForProgram waits until the program of the agent plist exists.
func waitForProgram(ctx context.Context, deps restartDeps, program string) error {
	start := deps.Now()
	for {
		_, err := os.Stat(program)
		if err == nil {
			return nil
		}
		if deps.Now().Sub(start) >= restartProgramWait {
			return fmt.Errorf(msgAgentRestartProgramMissing, restartProgramWait, err)
		}
		if err := deps.Sleep(ctx, restartPoll); err != nil {
			return err
		}
	}
}

// refreshIsDue reports whether the installed files have not been refreshed for
// program yet, and returns the identity of program.
func refreshIsDue(deps restartDeps, program string) (agentstate.Identity, bool, error) {
	installed, err := agentstate.Of(program)
	if err != nil {
		return agentstate.Identity{}, false, err
	}
	path, err := deps.RefreshStatePath()
	if err != nil {
		return agentstate.Identity{}, false, err
	}
	record, err := agentstate.ReadRefresh(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			deps.Logf(msgAgentRestartRefreshStateBad, SanitizeForTerminal(err.Error()))
		}
		return installed, true, nil
	}
	return installed, !installed.Same(record.Binary), nil
}

// refreshAndRecord refreshes the installed files and records that for binary,
// with the failure if there is one. A refused file is not tried again until the
// next upgrade; `doctor` reports it.
func refreshAndRecord(deps restartDeps, binary agentstate.Identity) error {
	record := agentstate.Refresh{Binary: binary}
	refreshErr := deps.Refresh()
	if refreshErr != nil {
		record.Error = refreshErr.Error()
		refreshErr = fmt.Errorf(msgAgentRestartRefreshFailed, refreshErr)
	}
	path, err := deps.RefreshStatePath()
	if err == nil {
		err = agentstate.WriteRefresh(path, record)
	}
	if err != nil {
		deps.Logf(msgAgentRestartRefreshNotRecorded, SanitizeForTerminal(err.Error()))
	}
	return refreshErr
}

// agentIsStale reports whether the agent may run another binary than program.
// Without a readable record of what it runs, that counts as stale; badRecord is
// told why a record that exists cannot be read.
func agentIsStale(statePath func() (string, error), program string, badRecord func(error)) (bool, error) {
	path, err := statePath()
	if err != nil {
		return false, err
	}
	recorded, err := agentstate.Read(path)
	if err != nil {
		// An agent of an older version records nothing.
		if !errors.Is(err, os.ErrNotExist) {
			badRecord(err)
		}
		return true, nil
	}
	installed, err := agentstate.Of(program)
	if err != nil {
		return false, err
	}
	return !installed.Same(recorded), nil
}

// agentIsLoaded asks launchd for the agent. An unknown state is an error, so it
// changes nothing.
func agentIsLoaded(ctx context.Context, deps restartDeps) (bool, error) {
	return serviceIsLoaded(ctx, deps.Launchctl, deps.UID, launchd.Label)
}

// waitForBookingLock takes the booking lock, waiting while a booking run holds
// it, so that the agent is not stopped in the middle of one.
func waitForBookingLock(ctx context.Context, deps restartDeps) (func(), error) {
	start := deps.Now()
	for {
		release, err := deps.AcquireLock()
		if err == nil {
			return release, nil
		}
		if !errors.Is(err, ErrBookingRunActive) {
			return nil, err
		}
		if deps.Now().Sub(start) >= restartLockWait {
			return nil, fmt.Errorf(msgAgentRestartLockTimeout, restartLockWait, err)
		}
		if err := deps.Sleep(ctx, restartPoll); err != nil {
			return nil, err
		}
	}
}

// stopAgent unloads the agent when it is loaded. It holds the booking lock for
// that, so that no booking run is cut off. The lock is free again on return:
// the agent takes it itself once it runs.
func stopAgent(ctx context.Context, deps restartDeps) error {
	release, err := waitForBookingLock(ctx, deps)
	if err != nil {
		return err
	}
	defer release()
	// The wait may have been long, so launchd is asked again.
	loaded, err := agentIsLoaded(ctx, deps)
	if err != nil || !loaded {
		return err
	}
	// A signal must not cut off a bootout that has started.
	return bootoutJob(context.WithoutCancel(ctx), deps.Launchctl, deps.UID, launchd.Label)
}

// startAgent loads the agent from plist.
func startAgent(ctx context.Context, deps restartDeps, plist string) error {
	if err := bootstrapJob(ctx, deps.Launchctl, deps.Sleep, deps.UID, plist); err != nil {
		return fmt.Errorf(msgAgentRestartBootstrapFailed, err)
	}
	return nil
}
