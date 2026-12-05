package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JtheGunner/ticktack/internal/agentstate"
	"github.com/JtheGunner/ticktack/launchd"
)

// restartScenario describes the machine one `agent restart` run meets.
type restartScenario struct {
	// refreshed tells for which binary the files were refreshed: "current",
	// "old" or "none".
	refreshed string
	goos      string
	noPlist   bool
	// plist replaces the content of the installed plist when set.
	plist  string
	loaded bool
	// state is what the agent recorded: "same", "differs", "missing" or
	// "corrupt".
	state string
	// programAfter is the number of sleeps after which the program of the
	// plist appears; zero means it is there from the start, a negative value
	// that it never appears.
	programAfter int
	// lockHeldFor is how long another booking run keeps the lock.
	lockHeldFor       time.Duration
	lockErr           error
	printErr          error
	bootoutErr        error
	bootstrapFailures int
	// loadedChanges makes launchd answer the opposite from the second look on,
	// as when the agent was loaded or unloaded during the wait for the lock.
	loadedChanges bool
	// secondPrintErr fails the second look at the service.
	secondPrintErr error
	refreshErr     error
	settle         time.Duration
	// cancelOn cancels the context of the run at this launchctl subcommand.
	cancelOn string
	// running is the binary of the restart itself: "" for the program of the
	// plist, "other" for another binary, "unknown" when it cannot be read.
	running string
	// handedOff marks a restart that another binary already handed over.
	handedOff bool
	execErr   error
}

// restartRun records what one run did.
type restartRun struct {
	refreshState string
	// trace lists the launchctl calls, the lock, the refresh and the exec in
	// order.
	trace   []string
	logs    []string
	slept   time.Duration
	sleeps  int
	err     error
	plist   string
	program string
}

func runRestartScenario(t *testing.T, sc restartScenario) *restartRun {
	t.Helper()
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	run := &restartRun{
		plist:   agentPlistPath(home),
		program: filepath.Join(dir, "bin", "ticktack"),
	}
	statePath := filepath.Join(dir, "state", "agent-state.json")

	writeProgram := func() {
		if err := os.MkdirAll(filepath.Dir(run.program), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(run.program, []byte("binary"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeProgram()
	id, err := agentstate.Of(run.program)
	if err != nil {
		t.Fatal(err)
	}
	if sc.programAfter != 0 {
		if err := os.Remove(run.program); err != nil {
			t.Fatal(err)
		}
	}
	switch sc.state {
	case "same", "differs":
		if sc.state == "differs" {
			id.Size++
		}
		if err := agentstate.Write(statePath, id); err != nil {
			t.Fatal(err)
		}
	case "corrupt":
		if err := os.MkdirAll(filepath.Dir(statePath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(statePath, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	case "missing":
	default:
		t.Fatalf("unknown state %q", sc.state)
	}
	if !sc.noPlist {
		content := sc.plist
		if content == "" {
			content, err = launchd.RenderAgentPlist(launchd.Params{Binary: run.program, LogPath: filepath.Join(dir, "log")})
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := os.MkdirAll(filepath.Dir(run.plist), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(run.plist, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	start := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	now := start
	bootstraps, prints := 0, 0
	goos := sc.goos
	if goos == "" {
		goos = "darwin"
	}
	refreshStatePath := filepath.Join(dir, "refresh-state.json")
	run.refreshState = refreshStatePath
	// Without a choice, the files are as old as the agent.
	refreshed := sc.refreshed
	if refreshed == "" && sc.state == "same" {
		refreshed = "current"
	}
	switch refreshed {
	case "current":
		id, err := agentstate.Of(run.program)
		if err != nil {
			t.Fatal(err)
		}
		if err := agentstate.WriteRefresh(refreshStatePath, agentstate.Refresh{Binary: id}); err != nil {
			t.Fatal(err)
		}
	case "old":
		old := agentstate.Refresh{Binary: agentstate.Identity{Path: filepath.Join(dir, "old"), Size: 1}}
		if err := agentstate.WriteRefresh(refreshStatePath, old); err != nil {
			t.Fatal(err)
		}
	}
	deps := restartDeps{
		RefreshStatePath: func() (string, error) { return refreshStatePath, nil },
		Home:             home,
		GOOS:             goos,
		UID:              501,
		Launchctl: func(callCtx context.Context, args ...string) (string, error) {
			run.trace = append(run.trace, strings.Join(args, " "))
			if args[0] == sc.cancelOn {
				cancel()
			}
			if err := callCtx.Err(); err != nil {
				return "", err
			}
			switch args[0] {
			case "print":
				prints++
				if sc.printErr != nil {
					return "Operation not permitted", sc.printErr
				}
				if sc.secondPrintErr != nil && prints == 2 {
					return "Operation not permitted", sc.secondPrintErr
				}
				if loaded := sc.loaded != (sc.loadedChanges && prints > 1); !loaded {
					return `Could not find service "dev.ticktack.agent" in domain for user gui: 501`,
						errors.New("exit status 113")
				}
			case "bootout":
				if sc.bootoutErr != nil {
					return "Operation not permitted", sc.bootoutErr
				}
			case "bootstrap":
				bootstraps++
				if bootstraps <= sc.bootstrapFailures {
					return "Bootstrap failed: 5: Input/output error", errors.New("exit status 5")
				}
			}
			return "", nil
		},
		StatePath: func() (string, error) { return statePath, nil },
		AcquireLock: func() (func(), error) {
			if sc.lockErr != nil {
				return nil, sc.lockErr
			}
			if now.Sub(start) < sc.lockHeldFor {
				return nil, ErrBookingRunActive
			}
			run.trace = append(run.trace, "lock")
			return func() { run.trace = append(run.trace, "release") }, nil
		},
		Sleep: func(sleepCtx context.Context, d time.Duration) error {
			if err := sleepCtx.Err(); err != nil {
				return err
			}
			// A zero settle time is no wait.
			if d == 0 {
				return nil
			}
			now = now.Add(d)
			run.slept += d
			run.sleeps++
			if run.sleeps == sc.programAfter {
				writeProgram()
			}
			if run.sleeps > 1000 {
				t.Fatal("the run never stops waiting")
			}
			return nil
		},
		Now: func() time.Time { return now },
		Running: func() (agentstate.Identity, error) {
			switch sc.running {
			case "other":
				return agentstate.Identity{Path: filepath.Join(dir, "Cellar", "old", "ticktack"), Size: 1}, nil
			case "unknown":
				return agentstate.Identity{}, errors.New("executable unknown")
			}
			return agentstate.Of(run.program)
		},
		HandedOff: sc.handedOff,
		Exec: func(program string, args []string) error {
			run.trace = append(run.trace, "exec "+strings.Join(append([]string{program}, args...), " "))
			return sc.execErr
		},
		Refresh: func() error {
			run.trace = append(run.trace, "refresh")
			return sc.refreshErr
		},
		Logf: func(format string, args ...any) { run.logs = append(run.logs, fmt.Sprintf(format, args...)) },
	}
	run.err = runAgentRestart(ctx, deps, sc.settle)
	return run
}

func TestRunAgentRestart(t *testing.T) {
	const (
		printCall = "print gui/501/dev.ticktack.agent"
		bootout   = "bootout gui/501/dev.ticktack.agent"
		bootstrap = "bootstrap gui/501 {plist}"
		handOff   = "exec {program} agent restart"
	)
	// The lock covers the bootout only, with a second look at the service.
	reload := []string{printCall, "lock", printCall, bootout, "release", "refresh", bootstrap}
	retried := []string{printCall, "lock", printCall, bootout, "release", "refresh", bootstrap, bootstrap, bootstrap}
	boom := errors.New("boom")

	tests := []struct {
		name string
		sc   restartScenario
		// want is the trace; {plist} stands for the installed plist.
		want []string
		// wantErr lists parts of the error; empty means success.
		wantErr   []string
		wantErrIs error
		wantLog   string
		wantSlept time.Duration
	}{
		{
			name:    "no plist",
			sc:      restartScenario{noPlist: true, state: "missing"},
			wantLog: "not installed",
		},
		{
			name:    "not macOS",
			sc:      restartScenario{goos: "linux", state: "differs", loaded: true},
			wantLog: "macOS-only",
		},
		{
			name: "state matches and loaded",
			sc:   restartScenario{state: "same", loaded: true},
			want: []string{printCall},
		},
		{
			name:    "state matches and not loaded",
			sc:      restartScenario{state: "same"},
			want:    []string{printCall, "lock", printCall, "release", bootstrap},
			wantLog: "agent restarted",
		},
		{
			name:    "state differs",
			sc:      restartScenario{state: "differs", loaded: true},
			want:    reload,
			wantLog: "agent restarted",
		},
		{
			name: "state differs and not loaded",
			sc:   restartScenario{state: "differs"},
			want: []string{printCall, "lock", printCall, "release", "refresh", bootstrap},
		},
		{
			name: "unloaded while waiting for the lock",
			sc:   restartScenario{state: "differs", loaded: true, lockHeldFor: time.Minute, loadedChanges: true},
			want: []string{printCall, "lock", printCall, "release", "refresh", bootstrap},
			// The lock is taken after a minute of polling.
			wantSlept: time.Minute,
		},
		{
			name:      "loaded while waiting for the lock",
			sc:        restartScenario{state: "differs", lockHeldFor: time.Minute, loadedChanges: true},
			want:      reload,
			wantSlept: time.Minute,
		},
		{
			name:      "state of the service unknown after the lock wait",
			sc:        restartScenario{state: "differs", loaded: true, secondPrintErr: boom},
			want:      []string{printCall, "lock", printCall, "release"},
			wantErr:   []string{"launchctl print"},
			wantErrIs: boom,
		},
		{
			name: "state file missing",
			sc:   restartScenario{state: "missing", loaded: true},
			want: reload,
		},
		{
			name:    "state file unreadable",
			sc:      restartScenario{state: "corrupt", loaded: true},
			want:    reload,
			wantLog: "recorded agent binary not readable",
		},
		{
			name:      "settles before it looks",
			sc:        restartScenario{state: "same", loaded: true, settle: 30 * time.Second},
			want:      []string{printCall},
			wantSlept: 30 * time.Second,
		},
		{
			name:    "negative settle",
			sc:      restartScenario{state: "differs", loaded: true, settle: -time.Second},
			wantErr: []string{"--settle"},
		},
		{
			name:      "program appears after two polls",
			sc:        restartScenario{state: "differs", loaded: true, programAfter: 2},
			want:      reload,
			wantSlept: 2 * restartPoll,
		},
		{
			name:      "program never appears",
			sc:        restartScenario{state: "differs", loaded: true, programAfter: -1},
			wantErr:   []string{"ticktack"},
			wantErrIs: os.ErrNotExist,
			wantSlept: restartProgramWait,
		},
		{
			name:    "plist without a program",
			sc:      restartScenario{state: "differs", loaded: true, plist: "<plist><dict></dict></plist>"},
			wantErr: []string{"ticktack init"},
		},
		{
			name:      "state of the service unknown",
			sc:        restartScenario{state: "differs", loaded: true, printErr: boom},
			want:      []string{printCall},
			wantErr:   []string{"launchctl print", "Operation not permitted"},
			wantErrIs: boom,
		},
		{
			name:      "lock held then freed",
			sc:        restartScenario{state: "differs", loaded: true, lockHeldFor: time.Minute},
			want:      reload,
			wantSlept: time.Minute,
		},
		{
			name:      "lock held too long",
			sc:        restartScenario{state: "differs", loaded: true, lockHeldFor: time.Hour},
			want:      []string{printCall},
			wantErrIs: ErrBookingRunActive,
			wantSlept: restartLockWait,
		},
		{
			name:      "lock fails",
			sc:        restartScenario{state: "differs", loaded: true, lockErr: boom},
			want:      []string{printCall},
			wantErrIs: boom,
		},
		{
			name:      "bootout fails",
			sc:        restartScenario{state: "differs", loaded: true, bootoutErr: boom},
			want:      []string{printCall, "lock", printCall, bootout, "release"},
			wantErr:   []string{"launchctl bootout"},
			wantErrIs: boom,
		},
		{
			name:      "bootstrap fails twice",
			sc:        restartScenario{state: "differs", loaded: true, bootstrapFailures: 2},
			want:      retried,
			wantSlept: 2 * restartPoll,
		},
		{
			name:      "bootstrap fails three times",
			sc:        restartScenario{state: "differs", loaded: true, bootstrapFailures: 3},
			want:      retried,
			wantErr:   []string{"ticktack init", "Input/output error"},
			wantSlept: 2 * restartPoll,
		},
		{
			name:      "refresh fails",
			sc:        restartScenario{state: "differs", loaded: true, refreshErr: boom},
			want:      reload,
			wantErr:   []string{"refresh"},
			wantErrIs: boom,
		},
		{
			name: "refresh and bootstrap fail",
			sc:   restartScenario{state: "differs", loaded: true, refreshErr: boom, bootstrapFailures: 3},
			want: retried,
			// Both failures are reported.
			wantErr:   []string{"refresh", "ticktack init"},
			wantErrIs: boom,
			wantSlept: 2 * restartPoll,
		},
		{
			// An upgrade starts the update job before it moves the link to the
			// new binary, so the old binary runs the restart. It hands over to
			// the installed one and does nothing itself.
			name:    "restart run by another binary",
			sc:      restartScenario{state: "differs", loaded: true, running: "other", settle: 30 * time.Second},
			want:    []string{handOff},
			wantLog: "handing the restart over",
			// The installed binary restarts without a second settle.
			wantSlept: 30 * time.Second,
		},
		{
			name:      "hand-over fails",
			sc:        restartScenario{state: "differs", loaded: true, running: "other", execErr: boom},
			want:      []string{handOff},
			wantErr:   []string{"installed binary"},
			wantErrIs: boom,
		},
		{
			// A restart that was handed over never hands over again.
			name: "restart already handed over",
			sc:   restartScenario{state: "differs", loaded: true, running: "other", handedOff: true},
			want: reload,
		},
		{
			name:    "own binary unknown",
			sc:      restartScenario{state: "differs", loaded: true, running: "unknown"},
			want:    reload,
			wantLog: "executable unknown",
		},
		{
			// After a login the agent starts the new binary on its own, before
			// the update job looks.
			name: "agent current, files never refreshed",
			sc:   restartScenario{state: "same", loaded: true, refreshed: "none"},
			want: []string{printCall, "refresh"},
		},
		{
			name: "agent current, files refreshed for an older binary",
			sc:   restartScenario{state: "same", loaded: true, refreshed: "old"},
			want: []string{printCall, "refresh"},
		},
		{
			name:      "agent current, refresh fails",
			sc:        restartScenario{state: "same", loaded: true, refreshed: "old", refreshErr: boom},
			want:      []string{printCall, "refresh"},
			wantErrIs: boom,
		},
		{
			name: "agent stale, files already refreshed",
			sc:   restartScenario{state: "differs", loaded: true, refreshed: "current"},
			want: []string{printCall, "lock", printCall, bootout, "release", bootstrap},
		},
		{
			// A signal must not leave the agent booted out.
			name: "cancelled during bootout",
			sc:   restartScenario{state: "differs", loaded: true, cancelOn: "bootout"},
			want: reload,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run := runRestartScenario(t, tt.sc)

			want := make([]string, len(tt.want))
			for i, entry := range tt.want {
				want[i] = strings.NewReplacer("{plist}", run.plist, "{program}", run.program).Replace(entry)
			}
			if !slices.Equal(run.trace, want) {
				t.Errorf("trace = %q, want %q", run.trace, want)
			}
			if len(tt.wantErr) == 0 && tt.wantErrIs == nil && run.err != nil {
				t.Errorf("error = %v, want none", run.err)
			}
			if (len(tt.wantErr) > 0 || tt.wantErrIs != nil) && run.err == nil {
				t.Fatal("error = nil, want one")
			}
			for _, part := range tt.wantErr {
				if !strings.Contains(run.err.Error(), part) {
					t.Errorf("error %q does not contain %q", run.err, part)
				}
			}
			if tt.wantErrIs != nil && !errors.Is(run.err, tt.wantErrIs) {
				t.Errorf("error = %v, want it to wrap %v", run.err, tt.wantErrIs)
			}
			if logs := strings.Join(run.logs, "\n"); !strings.Contains(logs, tt.wantLog) {
				t.Errorf("log %q does not contain %q", logs, tt.wantLog)
			}
			if run.err != nil && strings.Contains(strings.Join(run.logs, "\n"), "agent restarted") &&
				tt.sc.refreshErr == nil {
				t.Errorf("a failed run reports a restart: %q", run.logs)
			}
			if slices.Contains(run.trace, "refresh") {
				rec, err := agentstate.ReadRefresh(run.refreshState)
				if err != nil {
					t.Fatalf("read refresh record: %v", err)
				}
				id, err := agentstate.Of(run.program)
				if err != nil {
					t.Fatal(err)
				}
				if !rec.Binary.Same(id) || (rec.Error != "") != (tt.sc.refreshErr != nil) {
					t.Errorf("refresh record = %+v, want binary %+v, error %v", rec, id, tt.sc.refreshErr)
				}
			}
			if run.slept != tt.wantSlept {
				t.Errorf("slept %v, want %v", run.slept, tt.wantSlept)
			}
		})
	}
}

func TestSleepContext(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	tests := []struct {
		name string
		ctx  context.Context
		d    time.Duration
		want error
	}{
		{name: "elapses", ctx: context.Background(), d: time.Millisecond},
		{name: "zero", ctx: context.Background()},
		{name: "cancelled", ctx: cancelled, d: time.Hour, want: context.Canceled},
		{name: "cancelled with zero", ctx: cancelled, want: context.Canceled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := sleepContext(tt.ctx, tt.d); !errors.Is(err, tt.want) {
				t.Errorf("sleepContext() = %v, want %v", err, tt.want)
			}
		})
	}
}

// The command is only looked up, never run: running it would reload the agent
// of the machine the tests run on.
func TestAgentRestartCommandIsRegistered(t *testing.T) {
	cmd, _, err := NewRootCommand().Find([]string{"agent", "restart"})
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Name() != "restart" {
		t.Fatalf("found %q, want restart", cmd.CommandPath())
	}
	flag := cmd.Flags().Lookup("settle")
	if flag == nil || flag.DefValue != "0s" {
		t.Errorf("--settle flag = %+v, want default 0s", flag)
	}
}
