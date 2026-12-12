package reporoots

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func mkdir(t *testing.T, parts ...string) string {
	t.Helper()
	p := filepath.Join(parts...)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDiscoverFindsChildRepos(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root, "app", ".git")
	linked := mkdir(t, root, "linked")
	if err := os.WriteFile(filepath.Join(linked, ".git"), []byte("gitdir: /elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mkdir(t, root, "plain")
	mkdir(t, root, "plain", "nested", ".git") // grandchild: ignored
	if err := os.WriteFile(filepath.Join(root, "file.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	got := Discover([]string{root}, "/unused")
	want := []string{filepath.Join(root, "app"), filepath.Join(root, "linked")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Discover = %v, want %v", got, want)
	}
}

func TestDiscoverExpandsTildeAndDedupes(t *testing.T) {
	home := t.TempDir()
	mkdir(t, home, "Projects", "app", ".git")

	got := Discover([]string{"~/Projects", filepath.Join(home, "Projects")}, home)
	want := []string{filepath.Join(home, "Projects", "app")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Discover = %v, want %v", got, want)
	}
}

func TestDiscoverIgnoresUnreadableRoot(t *testing.T) {
	if got := Discover([]string{filepath.Join(t.TempDir(), "missing")}, "/home"); len(got) != 0 {
		t.Errorf("Discover = %v, want none", got)
	}
}

func TestFolderOf(t *testing.T) {
	roots := []string{"/work", "~/Projects", "/work/deep"}
	home := "/home/me"
	tests := []struct {
		name string
		repo string
		want string
		ok   bool
	}{
		{"direct child", "/work/app", "app", true},
		{"subdirectory of a repo", "/work/app/sub/dir", "app", true},
		{"worktree below the repo", "/work/app/.worktrees/x/sub", "app", true},
		{"tilde root", "/home/me/Projects/ticktack", "ticktack", true},
		{"longest root wins", "/work/deep/inner/x", "inner", true},
		{"repo equals root", "/work", "", false},
		{"outside every root", "/other/app", "", false},
		{"prefix is not a boundary", "/workshop/app", "", false},
		{"trailing slash on repo", "/work/app/", "app", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := FolderOf(roots, home, tt.repo)
			if got != tt.want || ok != tt.ok {
				t.Errorf("FolderOf(%q) = (%q, %v), want (%q, %v)", tt.repo, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestByName(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, second := mkdir(t, base, "first"), mkdir(t, base, "second")
	app := mkdir(t, first, "app")
	mkdir(t, app, ".git")
	mkdir(t, first, "twice", ".git")
	mkdir(t, second, "twice", ".git")
	mkdir(t, first, "plain")
	mkdir(t, first, "plain", "nested", ".git")
	other := mkdir(t, second, "Other")
	mkdir(t, other, ".git")
	linkedRoot := filepath.Join(base, "linked-root")
	if err := os.Symlink(first, linkedRoot); err != nil {
		t.Fatal(err)
	}

	both := []string{first, second}
	tests := []struct {
		name    string
		roots   []string
		project string
		want    string
	}{
		{"unique folder", both, "app", app},
		{"found in the second root", both, "Other", other},
		{"unknown name", both, "missing", ""},
		{"same folder name in two roots", both, "twice", ""},
		{"same name is unique with one root", []string{second}, "twice", filepath.Join(second, "twice")},
		{"match is case-sensitive", both, "other", ""},
		{"partial name", both, "ap", ""},
		{"folder without .git", both, "plain", ""},
		{"grandchild is no candidate", both, "nested", ""},
		{"root itself is no candidate", both, "first", ""},
		{"path is no name", both, "first/app", ""},
		{"empty name", both, "", ""},
		{"symlinked root is resolved", []string{linkedRoot}, "app", app},
		{"two spellings of one root are one repo", []string{first, linkedRoot}, "app", app},
		{"tilde root", []string{"~/first"}, "app", app},
		{"unreadable root contributes nothing", []string{filepath.Join(base, "gone"), first}, "app", app},
		{"no roots", nil, "app", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ByName(tt.roots, base, tt.project)
			if got != tt.want || ok != (tt.want != "") {
				t.Errorf("ByName(%q) = (%q, %v), want %q", tt.project, got, ok, tt.want)
			}
		})
	}
}
