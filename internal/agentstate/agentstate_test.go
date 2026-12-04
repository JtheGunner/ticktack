package agentstate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOfFollowsSymlinks(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "Cellar", "1", "bin", "t")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("binary"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}

	got, err := Of(link)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join("Cellar", "1", "bin", "t"); !strings.HasSuffix(got.Path, want) {
		t.Fatalf("path %q does not end in %q", got.Path, want)
	}
	if got.Size != info.Size() || !got.ModTime.Equal(info.ModTime()) {
		t.Fatalf("got %+v, want size %d and mod time %v", got, info.Size(), info.ModTime())
	}
}

func TestOfMissingFile(t *testing.T) {
	if _, err := Of(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("got %v, want os.ErrNotExist", err)
	}
}

func TestSame(t *testing.T) {
	modTime := time.Date(2026, 3, 1, 10, 0, 0, 5, time.UTC)
	base := Identity{Path: "/opt/t", Size: 10, ModTime: modTime}
	tests := []struct {
		name  string
		other Identity
		want  bool
	}{
		{"identical", base, true},
		{"same instant in another zone", Identity{Path: "/opt/t", Size: 10, ModTime: modTime.In(time.FixedZone("x", 3600))}, true},
		{"other path", Identity{Path: "/opt/u", Size: 10, ModTime: modTime}, false},
		{"other size", Identity{Path: "/opt/t", Size: 11, ModTime: modTime}, false},
		{"other mod time", Identity{Path: "/opt/t", Size: 10, ModTime: modTime.Add(time.Nanosecond)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := base.Same(tt.other); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWriteRead(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	file := filepath.Join(dir, "agent-state.json")
	first := Identity{Path: "/opt/t", Size: 1, ModTime: time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)}
	second := Identity{Path: "/opt/u", Size: 2, ModTime: time.Date(2026, 3, 2, 10, 0, 0, 123456789, time.UTC)}
	for _, id := range []Identity{first, second} {
		if err := Write(file, id); err != nil {
			t.Fatal(err)
		}
		got, err := Read(file)
		if err != nil {
			t.Fatal(err)
		}
		if !got.Same(id) {
			t.Fatalf("got %+v, want %+v", got, id)
		}
	}

	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"path"`, `"size"`, `"modTime"`} {
		if !strings.Contains(string(data), key) {
			t.Errorf("state file lacks key %s: %s", key, data)
		}
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("leftover files next to the state file: %v", entries)
	}
}

func TestWriteFailureLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	// The target is a non-empty directory, so the rename cannot replace it.
	file := filepath.Join(dir, "agent-state.json")
	if err := os.MkdirAll(filepath.Join(file, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Write(file, Identity{Path: "/opt/t"}); err == nil {
		t.Fatal("expected an error")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("leftover files after a failed write: %v", entries)
	}
}

func TestReadFailures(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		write       bool
		wantMissing bool
	}{
		{name: "missing file", wantMissing: true},
		{name: "garbage", content: "not json", write: true},
		{name: "empty file", write: true},
		{name: "no path", content: "{}", write: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "agent-state.json")
			if tt.write {
				if err := os.WriteFile(file, []byte(tt.content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, err := Read(file)
			if err == nil {
				t.Fatal("expected an error")
			}
			if got := errors.Is(err, os.ErrNotExist); got != tt.wantMissing {
				t.Fatalf("errors.Is(os.ErrNotExist) = %v, want %v: %v", got, tt.wantMissing, err)
			}
		})
	}
}
