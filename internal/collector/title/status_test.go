package title

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStatusFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "title-status.json")
	f := &StatusFile{Path: path}
	if err := f.Record(ProbeDenied, testNow); err != nil {
		t.Fatal(err)
	}
	got, err := ReadStatus(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != ProbeDenied || !got.At.Equal(testNow) {
		t.Errorf("status = %+v", got)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, %v; want 0600", info.Mode(), err)
	}
}

func TestStatusFileWritesOnChangeAndThenRarely(t *testing.T) {
	path := filepath.Join(t.TempDir(), "title-status.json")
	f := &StatusFile{Path: path}
	record := func(state ProbeState, at time.Time) ProbeStatus {
		t.Helper()
		if err := f.Record(state, at); err != nil {
			t.Fatal(err)
		}
		got, err := ReadStatus(path)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	tests := []struct {
		name    string
		state   ProbeState
		at      time.Time
		wantAt  time.Time
		wantNew ProbeState
	}{
		{"first probe is written", ProbeOK, testNow, testNow, ProbeOK},
		{"same state soon after is not rewritten", ProbeOK, testNow.Add(30 * time.Second), testNow, ProbeOK},
		{"same state after the refresh period is rewritten", ProbeOK, testNow.Add(10 * time.Minute), testNow.Add(10 * time.Minute), ProbeOK},
		{"a changed state is written at once", ProbeDenied, testNow.Add(10*time.Minute + time.Second), testNow.Add(10*time.Minute + time.Second), ProbeDenied},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := record(tt.state, tt.at)
			if got.State != tt.wantNew || !got.At.Equal(tt.wantAt) {
				t.Errorf("status = %+v, want %s at %s", got, tt.wantNew, tt.wantAt)
			}
		})
	}
}

func TestReadStatusErrors(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.json")
	if _, err := ReadStatus(missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file: err = %v", err)
	}
	for name, content := range map[string]string{
		"not json":      "ok",
		"unknown state": `{"state":"maybe","at":"2026-03-02T09:00:00Z"}`,
		"empty":         "",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, strings.ReplaceAll(name, " ", "-"))
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadStatus(path); !errors.Is(err, ErrBadStatus) {
				t.Errorf("err = %v, want ErrBadStatus", err)
			}
		})
	}
}

func TestCollectorRecordsTheProbeOutcome(t *testing.T) {
	tests := []struct {
		name string
		push func(f *Fake)
		want ProbeState
	}{
		{"read works", func(f *Fake) { f.Push("com.apple.Terminal", "SECRET-TITLE") }, ProbeOK},
		{"permission denied", func(f *Fake) { f.PushError(ErrPermission) }, ProbeDenied},
		{"other failure", func(f *Fake) { f.PushError(errors.New("osascript missing")) }, ProbeFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "title-status.json")
			src := &Fake{}
			tt.push(src)
			c := newCollector(src, &recorder{}, nil)
			c.Status = &StatusFile{Path: path}
			c.Tick(context.Background())

			got, err := ReadStatus(path)
			if err != nil || got.State != tt.want || !got.At.Equal(testNow) {
				t.Fatalf("status = %+v, %v; want %s", got, err, tt.want)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), "SECRET-TITLE") || strings.Contains(string(raw), "Terminal") {
				t.Errorf("status file holds window content: %s", raw)
			}
		})
	}
}

func TestCollectorRecordsNothingWhilePaused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "title-status.json")
	src := &Fake{}
	src.Push("com.apple.Terminal", "x")
	c := newCollector(src, &recorder{}, nil)
	c.Paused = func() bool { return true }
	c.Status = &StatusFile{Path: path}
	c.Tick(context.Background())
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a paused collector wrote a status: %v", err)
	}
}

func TestStatusFilesListsTheFileAndOnlyItsOwnStrayTempFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "title-status.json")
	stray := filepath.Join(dir, statusTempPrefix+"123456")
	other := filepath.Join(dir, "ticktack.log")
	for _, p := range []string{stray, other} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := StatusFiles(path)
	want := map[string]bool{path: true, stray: true}
	if len(got) != len(want) {
		t.Fatalf("StatusFiles = %v, want %v", got, want)
	}
	for _, p := range got {
		if !want[p] {
			t.Errorf("unexpected file %s in %v", p, got)
		}
	}
}

func TestStatusFilesOfAMissingDirectoryIsJustThePath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent", "title-status.json")
	got := StatusFiles(path)
	if len(got) != 1 || got[0] != path {
		t.Errorf("StatusFiles = %v, want just %s", got, path)
	}
}

func TestStatusWriterTempFilesAreRecognisedByStatusFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "title-status.json")
	// Simulate a crash between CreateTemp and Rename: the temp file is left.
	tmp, err := os.CreateTemp(dir, statusTempPrefix+"*")
	if err != nil {
		t.Fatal(err)
	}
	_ = tmp.Close()
	found := false
	for _, p := range StatusFiles(path) {
		found = found || p == tmp.Name()
	}
	if !found {
		t.Errorf("the writer's temp file %s is not listed", tmp.Name())
	}
}

type failingRecorder struct{}

func (failingRecorder) Record(ProbeState, time.Time) error { return errors.New("disk full") }

func TestCollectorSurvivesAStatusWriteFailure(t *testing.T) {
	src := &Fake{}
	src.Push("com.apple.Terminal", "x")
	src.Push("com.apple.Terminal", "x")
	var logged []string
	c := newCollector(src, &recorder{}, nil)
	c.Status = failingRecorder{}
	c.Logf = func(format string, _ ...any) { logged = append(logged, format) }
	c.Tick(context.Background())
	c.Tick(context.Background())
	if len(logged) != 1 {
		t.Errorf("logged %d times, want once per streak: %v", len(logged), logged)
	}
}

func TestStatusFileKeepsTheTimeOfTheLastSuccessfulRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "title-status.json")
	f := &StatusFile{Path: path, Binary: "bin-1"}
	okAt := testNow
	deniedAt := testNow.Add(time.Minute)
	for _, step := range []struct {
		state ProbeState
		at    time.Time
	}{{ProbeOK, okAt}, {ProbeDenied, deniedAt}} {
		if err := f.Record(step.state, step.at); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ReadStatus(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != ProbeDenied || !got.LastOK.Equal(okAt) {
		t.Errorf("status = %+v, want denied with last ok %s", got, okAt)
	}
	if !f.LastOK().Equal(okAt) {
		t.Errorf("LastOK() = %s, want %s", f.LastOK(), okAt)
	}
}

func TestStatusFileCarriesTheLastReadAcrossARestartOfTheSameBinary(t *testing.T) {
	tests := []struct {
		name   string
		binary string
		want   time.Time
	}{
		{"same binary keeps it", "bin-1", testNow},
		{"another binary starts over", "bin-2", time.Time{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "title-status.json")
			if err := (&StatusFile{Path: path, Binary: "bin-1"}).Record(ProbeOK, testNow); err != nil {
				t.Fatal(err)
			}
			restarted := &StatusFile{Path: path, Binary: tt.binary}
			if err := restarted.Record(ProbeDenied, testNow.Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			got, err := ReadStatus(path)
			if err != nil {
				t.Fatal(err)
			}
			if !got.LastOK.Equal(tt.want) || !restarted.LastOK().Equal(tt.want) {
				t.Errorf("last ok = %s / %s, want %s", got.LastOK, restarted.LastOK(), tt.want)
			}
		})
	}
}
