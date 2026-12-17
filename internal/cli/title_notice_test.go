package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JtheGunner/ticktack/internal/agentstate"
	"github.com/JtheGunner/ticktack/internal/collector/title"
	"github.com/JtheGunner/ticktack/internal/config"
)

type fakeStatusRecorder struct {
	states []title.ProbeState
	err    error
}

func (r *fakeStatusRecorder) Record(state title.ProbeState, _ time.Time) error {
	r.states = append(r.states, state)
	return r.err
}

func noticeIdentity(size int64) agentstate.Identity {
	return agentstate.Identity{Path: "/opt/ticktack", Size: size, ModTime: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
}

func TestTitleNotice(t *testing.T) {
	old, current := noticeIdentity(1), noticeIdentity(2)
	denied := []title.ProbeState{title.ProbeDenied, title.ProbeDenied}
	tests := []struct {
		name        string
		states      []title.ProbeState
		noticed     *agentstate.Identity // notice file before the first probe
		corrupt     bool                 // notice file holds garbage
		unwritable  bool                 // notice file cannot be written
		notifyErr   error
		identityErr error
		wantCalls   int
		wantNoticed *agentstate.Identity // notice file afterwards
		wantLogs    []string
	}{
		{name: "denied notifies once", states: denied, wantCalls: 1, wantNoticed: &current},
		{name: "already noticed for this binary", states: denied, noticed: &current, wantNoticed: &current},
		{name: "new binary notifies again", states: denied, noticed: &old, wantCalls: 1, wantNoticed: &current},
		{name: "ok and failed never notify", states: []title.ProbeState{title.ProbeOK, title.ProbeFailed}},
		{
			name: "failed notification is tried once and not marked as done", states: denied,
			notifyErr: errors.New("open refused"), wantCalls: 1, wantLogs: []string{"open refused"},
		},
		{
			name: "unreadable notice file is replaced", states: denied, corrupt: true,
			wantCalls: 1, wantNoticed: &current, wantLogs: []string{"decode agent state"},
		},
		{
			name: "unknown binary never notifies", states: denied,
			identityErr: errors.New("no executable"), wantLogs: []string{"no executable"},
		},
		{
			name: "unwritable notice file does not repeat the notification", states: denied, unwritable: true,
			wantCalls: 1, wantLogs: []string{"read agent state", "create state directory"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			noticePath := filepath.Join(dir, "title-notice.json")
			if tt.unwritable {
				// The parent of the notice file is a regular file.
				blocker := filepath.Join(dir, "blocker")
				if err := os.WriteFile(blocker, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				noticePath = filepath.Join(blocker, "title-notice.json")
			}
			if tt.noticed != nil {
				if err := agentstate.Write(noticePath, *tt.noticed); err != nil {
					t.Fatal(err)
				}
			}
			if tt.corrupt {
				if err := os.WriteFile(noticePath, []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			next := &fakeStatusRecorder{}
			calls := 0
			var logged []string
			notice := &titleNotice{
				Next:       next,
				NoticePath: noticePath,
				Identity:   func() (agentstate.Identity, error) { return current, tt.identityErr },
				Notify:     func() error { calls++; return tt.notifyErr },
				Logf: func(format string, args ...any) {
					logged = append(logged, fmt.Sprintf(format, args...))
				},
			}
			for _, state := range tt.states {
				if err := notice.Record(state, time.Now()); err != nil {
					t.Fatalf("Record: %v", err)
				}
			}

			if len(next.states) != len(tt.states) {
				t.Errorf("next recorded %v, want %v", next.states, tt.states)
			}
			if calls != tt.wantCalls {
				t.Errorf("notify calls = %d, want %d", calls, tt.wantCalls)
			}
			got, err := agentstate.Read(noticePath)
			switch {
			case tt.wantNoticed == nil && err == nil:
				t.Errorf("notice file written: %+v", got)
			case tt.wantNoticed != nil && (err != nil || !got.Same(*tt.wantNoticed)):
				t.Errorf("notice file = %+v, %v; want %+v", got, err, *tt.wantNoticed)
			}
			if len(logged) != len(tt.wantLogs) {
				t.Fatalf("log = %q, want %d lines", logged, len(tt.wantLogs))
			}
			for i, want := range tt.wantLogs {
				if !strings.Contains(logged[i], want) {
					t.Errorf("log line %q lacks %q", logged[i], want)
				}
			}
		})
	}
}

func TestTitleNoticeReturnsTheErrorOfTheNextRecorder(t *testing.T) {
	want := errors.New("status not written")
	calls := 0
	notice := &titleNotice{
		Next:       &fakeStatusRecorder{err: want},
		NoticePath: filepath.Join(t.TempDir(), "title-notice.json"),
		Identity:   func() (agentstate.Identity, error) { return noticeIdentity(1), nil },
		Notify:     func() error { calls++; return nil },
		Logf:       t.Logf,
	}
	if err := notice.Record(title.ProbeDenied, time.Now()); !errors.Is(err, want) {
		t.Fatalf("Record = %v, want %v", err, want)
	}
	if calls != 1 {
		t.Fatalf("notify calls = %d; an unwritable status file must not suppress the notice", calls)
	}
}

func TestPointToTitlePermission(t *testing.T) {
	openCall := "open x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"
	notifyCall := `osascript -e display notification "Allow your IDEs and browser under ` +
		`Privacy & Security > System & App Protection Override > Choose Apps ` +
		`(before macOS 27.3: Accessibility)." with title "ticktack"`
	tests := []struct {
		name      string
		goos      string
		failing   string // command that fails
		wantCalls []string
		wantErr   bool
		wantLogs  int
	}{
		{name: "opens the page and notifies", goos: "darwin", wantCalls: []string{openCall, notifyCall}},
		{name: "failing open is an error", goos: "darwin", failing: "open", wantCalls: []string{openCall}, wantErr: true},
		{
			name: "failing notification is only logged", goos: "darwin", failing: "osascript",
			wantCalls: []string{openCall, notifyCall}, wantLogs: 1,
		},
		{name: "nothing outside darwin", goos: "linux"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls, logged []string
			run := func(_ context.Context, name string, args ...string) error {
				calls = append(calls, strings.Join(append([]string{name}, args...), " "))
				if name == tt.failing {
					return errors.New("exit status 1")
				}
				return nil
			}
			logf := func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }
			err := pointToTitlePermission(tt.goos, run, logf)()
			if (err != nil) != tt.wantErr {
				t.Errorf("error = %v, want error %v", err, tt.wantErr)
			}
			if strings.Join(calls, "\n") != strings.Join(tt.wantCalls, "\n") {
				t.Errorf("calls = %q, want %q", calls, tt.wantCalls)
			}
			if len(logged) != tt.wantLogs {
				t.Errorf("log = %q, want %d lines", logged, tt.wantLogs)
			}
		})
	}
}

func TestNewTitleCollectorPointsToTheDeniedPermission(t *testing.T) {
	cfg := config.Config{TitleHint: config.TitleHint{Enabled: true}}
	dir := t.TempDir()
	statusPath := filepath.Join(dir, "title-status.json")
	src := &title.Fake{}
	src.PushError(title.ErrPermission)
	calls := 0
	notice := &titleNotice{
		NoticePath: filepath.Join(dir, "title-notice.json"),
		Identity:   func() (agentstate.Identity, error) { return noticeIdentity(1), nil },
		Notify:     func() error { calls++; return nil },
		Logf:       t.Logf,
	}
	c := newTitleCollector(cfg, src, "", "", statusPath, time.Second, notice, nil)
	if c == nil {
		t.Fatal("collector expected")
	}
	c.Tick(context.Background(), &titleRecorder{})
	got, err := title.ReadStatus(statusPath)
	if err != nil || got.State != title.ProbeDenied || calls != 1 {
		t.Fatalf("status = %+v, %v, notify calls = %d; want denied and one call", got, err, calls)
	}
}

func TestIdentityAtStartDoesNotFollowALaterUpgrade(t *testing.T) {
	dir := t.TempDir()
	oldBinary, newBinary := filepath.Join(dir, "old"), filepath.Join(dir, "new")
	link := filepath.Join(dir, "ticktack")
	for path, content := range map[string]string{oldBinary: "old", newBinary: "newer"} {
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(oldBinary, link); err != nil {
		t.Fatal(err)
	}
	want, err := agentstate.Of(oldBinary)
	if err != nil {
		t.Fatal(err)
	}
	identity := identityAtStart(func() (string, error) { return link, nil })
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(newBinary, link); err != nil {
		t.Fatal(err)
	}
	got, err := identity()
	if err != nil || !got.Same(want) {
		t.Fatalf("identity = %+v, %v; want %+v", got, err, want)
	}
}

type lastOKRecorder struct {
	fakeStatusRecorder
	lastOK time.Time
}

func (r *lastOKRecorder) LastOK() time.Time { return r.lastOK }

func TestTitleNoticeWaitsForALastingDenialAndSkipsABinaryThatCouldRead(t *testing.T) {
	start := time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC)
	step := func(at time.Duration, state title.ProbeState) struct {
		at    time.Time
		state title.ProbeState
	} {
		return struct {
			at    time.Time
			state title.ProbeState
		}{start.Add(at), state}
	}
	type probe = struct {
		at    time.Time
		state title.ProbeState
	}
	tests := []struct {
		name      string
		lastOK    time.Time
		probes    []probe
		wantCalls int
	}{
		{"denied only briefly", time.Time{}, []probe{step(0, title.ProbeDenied), step(10*time.Minute, title.ProbeDenied)}, 0},
		{"denied for the whole grace period", time.Time{}, []probe{step(0, title.ProbeDenied), step(31*time.Minute, title.ProbeDenied)}, 1},
		{"a read in between restarts the wait", time.Time{}, []probe{step(0, title.ProbeDenied), step(20*time.Minute, title.ProbeOK), step(40*time.Minute, title.ProbeDenied), step(60*time.Minute, title.ProbeDenied)}, 0},
		{"binary that could read before is never pointed to settings", start.Add(-time.Hour), []probe{step(0, title.ProbeDenied), step(2*time.Hour, title.ProbeDenied)}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			notice := &titleNotice{
				Next:       &lastOKRecorder{lastOK: tt.lastOK},
				NoticePath: filepath.Join(t.TempDir(), "title-notice.json"),
				Identity:   func() (agentstate.Identity, error) { return noticeIdentity(1), nil },
				Notify:     func() error { calls++; return nil },
				Logf:       func(string, ...any) {},
				Grace:      30 * time.Minute,
			}
			for _, p := range tt.probes {
				if err := notice.Record(p.state, p.at); err != nil {
					t.Fatal(err)
				}
			}
			if calls != tt.wantCalls {
				t.Errorf("notify calls = %d, want %d", calls, tt.wantCalls)
			}
		})
	}
}
