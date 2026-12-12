package cli

import (
	"bytes"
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
	"github.com/JtheGunner/ticktack/internal/collector/title"
	"github.com/JtheGunner/ticktack/internal/config"
	"github.com/JtheGunner/ticktack/internal/event"
	"github.com/JtheGunner/ticktack/internal/logfile"
)

func TestAgentCommandFlags(t *testing.T) {
	cmd := newAgentCommand()
	f := cmd.Flags().Lookup("interval")
	if f == nil || f.DefValue != (30*time.Second).String() {
		t.Fatalf("interval flag missing or wrong default: %+v", f)
	}
	root := NewRootCommand()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"agent", "--interval", "0s"})
	if err := root.Execute(); err == nil {
		t.Fatal("expected error for non-positive interval")
	}
}

// A log rotation that cannot write its backup must not keep the agent from
// starting: the logger is returned regardless and still records the failure.
func TestNewAgentLoggerSurvivesFailedRotation(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "ticktack.log")
	oversized := strings.Repeat("x", int(logfile.DefaultMaxBytes)+1) + "\n"
	if err := os.WriteFile(logPath, []byte(oversized), 0o600); err != nil {
		t.Fatal(err)
	}
	// The backup path is a directory, so the rotation cannot replace it.
	if err := os.Mkdir(logPath+".1", 0o700); err != nil {
		t.Fatal(err)
	}

	logger := newAgentLogger(logPath)
	if logger == nil {
		t.Fatal("no logger after a failed rotation")
	}
	logger.Printf("presence sample skipped: %v", "boom")

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	appended := strings.TrimPrefix(string(data), oversized)
	if appended == string(data) {
		t.Fatal("failed rotation changed the existing log")
	}
	for _, want := range []string{"agent: ", "log rotation failed", "presence sample skipped: boom"} {
		if !strings.Contains(appended, want) {
			t.Fatalf("log after failed rotation lacks %q: %q", want, appended)
		}
	}
}

func TestNewAgentLoggerRotatesOversizedLog(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "ticktack.log")
	oversized := strings.Repeat("x", int(logfile.DefaultMaxBytes)+1)
	if err := os.WriteFile(logPath, []byte(oversized), 0o600); err != nil {
		t.Fatal(err)
	}
	newAgentLogger(logPath)
	for path, wantSize := range map[string]int64{logPath: 0, logPath + ".1": logfile.DefaultMaxBytes} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() != wantSize {
			t.Fatalf("%s is %d bytes, want %d", filepath.Base(path), info.Size(), wantSize)
		}
	}
}

func TestNewTitleCollectorIsOffUnlessEnabled(t *testing.T) {
	cfg, err := config.LoadOrDefault(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if c := newTitleCollector(cfg, &title.Fake{}, "", "", "", time.Second, nil, nil); c != nil {
		t.Fatal("collector must not exist while the feature is disabled")
	}
}

func TestNewTitleCollectorHonoursPauseFlag(t *testing.T) {
	cfg := config.Config{TitleHint: config.TitleHint{Enabled: true, Projects: map[string]string{"proj": "/work/proj"}}}
	pausePath := filepath.Join(t.TempDir(), "paused")
	src := &title.Fake{}
	src.Push("com.jetbrains.goland", "proj – main.go")
	src.Push("com.jetbrains.goland", "proj – main.go")
	sink := &titleRecorder{}
	c := newTitleCollector(cfg, src, "", pausePath, "", time.Second, nil, nil)
	if c == nil {
		t.Fatal("collector expected")
	}
	if err := os.WriteFile(pausePath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c.Tick(context.Background(), sink)
	if len(sink.events) != 0 {
		t.Fatalf("stored while paused: %+v", sink.events)
	}
	if err := os.Remove(pausePath); err != nil {
		t.Fatal(err)
	}
	c.Tick(context.Background(), sink)
	if len(sink.events) != 1 || sink.events[0].Repo != "/work/proj" || sink.events[0].Source != "title" {
		t.Fatalf("events = %+v", sink.events)
	}
}

func TestNewTitleCollectorMapsIDEProjectsToRepoRoots(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, repo := range []string{"Projects/found", "Projects/pinned", "Projects/twice", "Other/twice"} {
		if err := os.MkdirAll(filepath.Join(home, repo, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	found := filepath.Join(home, "Projects", "found")
	tests := []struct {
		name  string
		roots []string
		title string
		want  []string // repos of the stored events
	}{
		{name: "unique folder name", title: "main.go — found — Antigravity", want: []string{found}},
		{name: "explicit entry wins", title: "main.go — pinned — Antigravity", want: []string{"/work/pinned"}},
		{name: "ambiguous name", title: "main.go — twice — Antigravity"},
		{name: "unknown name", title: "main.go — SECRET-PROJECT — Antigravity"},
		{name: "no repo_roots", roots: []string{}, title: "main.go — found — Antigravity"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			roots := tt.roots
			if roots == nil {
				roots = []string{"~/Projects", "~/Other"}
			}
			cfg := config.Config{
				RepoRoots: roots,
				TitleHint: config.TitleHint{Enabled: true, Projects: map[string]string{"pinned": "/work/pinned"}},
			}
			var logged []string
			src := &title.Fake{}
			src.Push("com.google.antigravity", tt.title)
			sink := &titleRecorder{}
			c := newTitleCollector(cfg, src, home, "", "", time.Second, nil, func(format string, args ...any) {
				logged = append(logged, fmt.Sprintf(format, args...))
			})
			c.Tick(context.Background(), sink)

			var repos []string
			for _, e := range sink.events {
				repos = append(repos, e.Repo)
			}
			if !slices.Equal(repos, tt.want) {
				t.Errorf("repos = %v, want %v", repos, tt.want)
			}
			if len(logged) != 0 {
				t.Errorf("nothing must be logged, got %q", logged)
			}
		})
	}
}

func TestNewTitleCollectorRecordsTheProbeStatus(t *testing.T) {
	cfg := config.Config{TitleHint: config.TitleHint{Enabled: true}}
	statusPath := filepath.Join(t.TempDir(), "title-status.json")
	src := &title.Fake{}
	src.PushError(title.ErrPermission)
	c := newTitleCollector(cfg, src, "", "", statusPath, time.Second, nil, nil)
	if c == nil {
		t.Fatal("collector expected")
	}
	c.Tick(context.Background(), &titleRecorder{})
	got, err := title.ReadStatus(statusPath)
	if err != nil || got.State != title.ProbeDenied {
		t.Fatalf("status = %+v, %v; want denied", got, err)
	}
}

func TestRecordAgentIdentity(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "ticktack")
	if err := os.WriteFile(binary, []byte("binary"), 0o700); err != nil {
		t.Fatal(err)
	}
	want, err := agentstate.Of(binary)
	if err != nil {
		t.Fatal(err)
	}
	found := func() (string, error) { return binary, nil }

	tests := []struct {
		name       string
		executable func() (string, error)
		statePath  string // empty means a writable temp file
		wantLog    string // empty means the identity is recorded
	}{
		{name: "records the running binary", executable: found},
		{
			name:       "executable unknown",
			executable: func() (string, error) { return "", errors.New("no executable") },
			wantLog:    "no executable",
		},
		{
			name:       "binary gone",
			executable: func() (string, error) { return binary + "-gone", nil },
			wantLog:    "ticktack-gone",
		},
		{
			name:       "state not writable",
			executable: found,
			// The parent of the state file is a regular file.
			statePath: filepath.Join(binary, "agent-state.json"),
			wantLog:   "create state directory",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			statePath := tt.statePath
			if statePath == "" {
				statePath = filepath.Join(t.TempDir(), "agent-state.json")
			}
			var logged []string
			recordAgentIdentity(statePath, tt.executable, func(format string, args ...any) {
				logged = append(logged, fmt.Sprintf(format, args...))
			})

			got, readErr := agentstate.Read(statePath)
			if tt.wantLog == "" {
				if readErr != nil || !got.Same(want) || len(logged) != 0 {
					t.Fatalf("got %+v, %v, log %q; want %+v", got, readErr, logged, want)
				}
				return
			}
			if readErr == nil {
				t.Fatalf("a state was recorded: %+v", got)
			}
			if len(logged) != 1 || !strings.Contains(logged[0], tt.wantLog) {
				t.Fatalf("log %q lacks %q", logged, tt.wantLog)
			}
		})
	}
}

type titleRecorder struct{ events []event.Event }

func (r *titleRecorder) Append(_ context.Context, e event.Event) error {
	r.events = append(r.events, e)
	return nil
}

func (r *titleRecorder) AppendBatch(ctx context.Context, events []event.Event) error {
	for _, e := range events {
		if err := r.Append(ctx, e); err != nil {
			return err
		}
	}
	return nil
}

func TestPauseFlagCheckIsFailClosed(t *testing.T) {
	dir := t.TempDir()
	flag := filepath.Join(dir, "paused")
	if pauseFlagCheck(flag)() {
		t.Error("missing flag must not pause")
	}
	if err := os.WriteFile(flag, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !pauseFlagCheck(flag)() {
		t.Error("existing flag must pause")
	}
	if !pauseFlagCheck(filepath.Join(flag, "unreadable"))() {
		t.Error("a flag that cannot be read must count as paused")
	}
}

// Only the agent that launchd runs may say what the agent runs: a run in a
// terminal would make an old launchd agent count as current.
func TestRecordLaunchdAgentIdentity(t *testing.T) {
	tests := []struct {
		name      string
		parentPID int
		want      bool
	}{
		{name: "started by launchd", parentPID: 1, want: true},
		{name: "started from a shell", parentPID: 4242},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			binary := filepath.Join(dir, "ticktack")
			if err := os.WriteFile(binary, []byte("x"), 0o700); err != nil {
				t.Fatal(err)
			}
			statePath := filepath.Join(dir, "agent-state.json")
			recordLaunchdAgentIdentity(tt.parentPID, statePath, func() (string, error) { return binary, nil }, t.Logf)
			if got := fileExists(statePath); got != tt.want {
				t.Errorf("recorded = %v, want %v", got, tt.want)
			}
		})
	}
}
