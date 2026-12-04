package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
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
	StatePath   func() (string, error)
	AcquireLock func() (func(), error)
	// Sleep waits for d and returns early with an error once ctx is done.
	Sleep func(ctx context.Context, d time.Duration) error
	Now   func() time.Time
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
		Home:        doctor.Home,
		ZDotDir:     doctor.ZDotDir,
		GOOS:        doctor.GOOS,
		UID:         doctor.UID,
		Launchctl:   runLaunchctl,
		StatePath:   paths.AgentStatePath,
		AcquireLock: acquireBookingLock,
		Sleep:       sleepContext,
		Now:         time.Now,
		Refresh:     func() error { return refreshForAgent(doctor.Home, doctor.ZDotDir) },
		// A result that cannot be printed has nowhere else to go.
		Logf: func(format string, args ...any) { _, _ = fmt.Fprintf(out, format+"\n", args...) },
	}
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
// binary, and loads it when it is not loaded. It first waits settle, so that an
// upgrade in progress can finish. The agent is left alone while its program is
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
	stale, err := agentIsStale(deps, program)
	if err != nil {
		return err
	}
	loaded, err := agentIsLoaded(ctx, deps)
	if err != nil {
		return err
	}
	if !stale && loaded {
		return nil
	}

	// Once the agent is booted out, the reload runs to its end: a signal before
	// the bootstrap would leave the agent unloaded.
	reloadCtx := context.WithoutCancel(ctx)
	if err := stopAgent(ctx, deps); err != nil {
		return err
	}
	// A failed refresh is reported but does not keep the agent stopped.
	var refreshErr error
	if stale {
		if err := deps.Refresh(); err != nil {
			refreshErr = fmt.Errorf(msgAgentRestartRefreshFailed, err)
		}
	}
	if err := startAgent(reloadCtx, deps, plist); err != nil {
		return errors.Join(refreshErr, err)
	}
	deps.Logf("%s", msgAgentRestartDone)
	return refreshErr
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

// agentIsStale reports whether the agent may run another binary than program.
// Without a readable record of what it runs, that counts as stale.
func agentIsStale(deps restartDeps, program string) (bool, error) {
	statePath, err := deps.StatePath()
	if err != nil {
		return false, err
	}
	recorded, err := agentstate.Read(statePath)
	if err != nil {
		// An agent of an older version records nothing.
		if !errors.Is(err, os.ErrNotExist) {
			deps.Logf(msgAgentRestartStateBad, SanitizeForTerminal(err.Error()))
		}
		return true, nil
	}
	installed, err := agentstate.Of(program)
	if err != nil {
		return false, err
	}
	return !installed.Same(recorded), nil
}

// agentIsLoaded asks launchd for the agent. An answer other than "loaded" or
// "no such service" is an error, so an unknown state changes nothing.
func agentIsLoaded(ctx context.Context, deps restartDeps) (bool, error) {
	out, err := deps.Launchctl(ctx, "print", fmt.Sprintf("gui/%d/%s", deps.UID, launchd.Label))
	switch {
	case err == nil:
		return true, nil
	case isServiceNotFound(out):
		return false, nil
	default:
		return false, fmt.Errorf("launchctl print: %w: %s", err, out)
	}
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
	service := fmt.Sprintf("gui/%d/%s", deps.UID, launchd.Label)
	// A signal must not cut off a bootout that has started.
	if out, err := deps.Launchctl(context.WithoutCancel(ctx), "bootout", service); err != nil {
		return fmt.Errorf("launchctl bootout: %w: %s", err, out)
	}
	return nil
}

// startAgent loads the agent from plist. launchd may refuse a bootstrap right
// after a bootout, so it is retried.
func startAgent(ctx context.Context, deps restartDeps, plist string) error {
	domain := fmt.Sprintf("gui/%d", deps.UID)
	for attempt := 1; ; attempt++ {
		out, err := deps.Launchctl(ctx, "bootstrap", domain, plist)
		if err == nil {
			return nil
		}
		if attempt >= bootstrapAttempts {
			return fmt.Errorf(msgAgentRestartBootstrapFailed, err, out)
		}
		if err := deps.Sleep(ctx, restartPoll); err != nil {
			return err
		}
	}
}
