package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JtheGunner/ticktack/internal/shellhook"
	"github.com/JtheGunner/ticktack/launchd"
)

// staleBlock is a managed block an older version wrote.
func staleBlock(lines ...string) string {
	return renderManagedBlock(strings.Join(append([]string{"old hook"}, lines...), "\n"))
}

// currentBlock is the managed block this version writes.
func currentBlock(t *testing.T, shell string, alias bool) string {
	t.Helper()
	script, err := shellhook.Script(shell)
	if err != nil {
		t.Fatal(err)
	}
	if alias {
		line, err := shellhook.AliasLine(shell)
		if err != nil {
			t.Fatal(err)
		}
		script = strings.TrimRight(script, "\n") + "\n" + line + "\n"
	}
	return renderManagedBlock(script)
}

func writeTestFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestRefreshHooksRewritesTheManagedBlockOnly(t *testing.T) {
	const before, after = "export A=1\n\n", "export B=2\n# tail without newline"
	tests := []struct {
		name  string
		file  string
		old   string
		shell string
		alias bool
	}{
		{"zsh", ".zshrc", staleBlock(), "zsh", false},
		{"zsh keeps the alias", ".zshrc", staleBlock("alias tt=ticktack"), "zsh", true},
		{"bashrc", ".bashrc", staleBlock(), "bash", false},
		{"bash_profile keeps the alias", ".bash_profile", staleBlock("alias tt=ticktack"), "bash", true},
		{"bash_login", ".bash_login", staleBlock(), "bash", false},
		{"profile", ".profile", staleBlock(), "bash", false},
		{"fish", ".config/fish/config.fish", staleBlock(), "fish", false},
		{"fish keeps the alias", ".config/fish/config.fish", staleBlock("alias tt ticktack"), "fish", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			rc := filepath.Join(home, tt.file)
			writeTestFile(t, rc, before+tt.old+after, 0o640)

			if err := refreshHooks(home, ""); err != nil {
				t.Fatal(err)
			}
			want := before + currentBlock(t, tt.shell, tt.alias) + after
			if got := readFile(t, rc); got != want {
				t.Errorf("content:\n%s\nwant:\n%s", got, want)
			}
			info, err := os.Stat(rc)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o640 {
				t.Errorf("mode = %o, want 640", info.Mode().Perm())
			}
		})
	}
}

func TestRefreshHooksLeavesFilesWithoutABlockAlone(t *testing.T) {
	home := t.TempDir()
	rc := filepath.Join(home, ".zshrc")
	const content = "export A=1\nalias tt=ticktack\n" + rcBlockEnd + "\n"
	writeTestFile(t, rc, content, 0o644)

	if err := refreshHooks(home, ""); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, rc); got != content {
		t.Errorf("content changed:\n%s", got)
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("home holds %d entries, want only .zshrc", len(entries))
	}
}

func TestRefreshHooksUsesZDOTDIR(t *testing.T) {
	home := t.TempDir()
	zdot := filepath.Join(home, "zdot")
	rc := filepath.Join(zdot, ".zshrc")
	writeTestFile(t, rc, staleBlock(), 0o644)

	if err := refreshHooks(home, zdot); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, rc); got != currentBlock(t, "zsh", false) {
		t.Errorf("content:\n%s", got)
	}
}

func TestRefreshHooksKeepsASymlink(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(home, "dotfiles", "zshrc")
	writeTestFile(t, target, staleBlock(), 0o644)
	rc := filepath.Join(home, ".zshrc")
	if err := os.Symlink(target, rc); err != nil {
		t.Fatal(err)
	}

	if err := refreshHooks(home, ""); err != nil {
		t.Fatal(err)
	}
	if !isSymlink(rc) {
		t.Error("the rc file is no symlink any more")
	}
	if got := readFile(t, target); got != currentBlock(t, "zsh", false) {
		t.Errorf("target content:\n%s", got)
	}
}

// A file whose markers do not enclose exactly one block is left as it is, and
// the other rc files are still refreshed.
func TestRefreshHooksRefusesAmbiguousMarkers(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{"begin without end", "a\n" + rcBlockBegin + "\nhook\nexport B=2\n"},
		{"two begins before one end", rcBlockBegin + "\nexport MINE=1\n" + staleBlock()},
		{"two blocks", staleBlock() + "export MINE=1\n" + staleBlock()},
		{"end before begin", rcBlockEnd + "\n" + rcBlockBegin + "\nexport MINE=1\n"},
		{"begin marker quoted in a comment", "# see '" + rcBlockBegin + "' below\nexport MINE=1\n" + staleBlock()},
		{"begin marker followed by text", rcBlockBegin + " keep\nexport MINE=1\n" + rcBlockEnd + "\n"},
		{"end marker followed by text", rcBlockBegin + "\nhook\n" + rcBlockEnd + " export MINE=1\n"},
		{"text before the begin marker", "export MINE=1; " + staleBlock()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			broken := filepath.Join(home, ".zshrc")
			other := filepath.Join(home, ".bashrc")
			writeTestFile(t, broken, tt.content, 0o644)
			writeTestFile(t, other, staleBlock(), 0o644)

			err := refreshHooks(home, "")
			if err == nil || !strings.Contains(err.Error(), broken) {
				t.Errorf("error = %v, want one naming %s", err, broken)
			}
			if got := readFile(t, broken); got != tt.content {
				t.Errorf("broken file changed:\n%s", got)
			}
			if got := readFile(t, other); got != currentBlock(t, "bash", false) {
				t.Errorf("other file not refreshed:\n%s", got)
			}
		})
	}
}

// One file reached through the names of two shells has no single right hook.
func TestRefreshHooksLeavesAFileSharedByTwoShells(t *testing.T) {
	home := t.TempDir()
	shared := filepath.Join(home, "shellrc")
	writeTestFile(t, shared, staleBlock(), 0o644)
	for _, name := range []string{".zshrc", ".bashrc"} {
		if err := os.Symlink(shared, filepath.Join(home, name)); err != nil {
			t.Fatal(err)
		}
	}

	if err := refreshHooks(home, ""); err == nil {
		t.Error("error = nil, want one")
	}
	if got := readFile(t, shared); got != staleBlock() {
		t.Errorf("shared file changed:\n%s", got)
	}
}

func TestRefreshHooksReportsAnUnreadableFile(t *testing.T) {
	home := t.TempDir()
	// A directory in place of the rc file cannot be read on any platform.
	if err := os.Mkdir(filepath.Join(home, ".zshrc"), 0o700); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(home, ".bashrc")
	writeTestFile(t, other, staleBlock(), 0o644)

	if err := refreshHooks(home, ""); err == nil {
		t.Error("error = nil, want one")
	}
	if got := readFile(t, other); got != currentBlock(t, "bash", false) {
		t.Errorf("other file not refreshed:\n%s", got)
	}
}

func renderAgent(t *testing.T, p launchd.Params) string {
	t.Helper()
	rendered, err := launchd.RenderAgentPlist(p)
	if err != nil {
		t.Fatal(err)
	}
	return rendered
}

func renderUpdater(t *testing.T, p launchd.UpdaterParams) string {
	t.Helper()
	rendered, err := launchd.RenderUpdaterPlist(p)
	if err != nil {
		t.Fatal(err)
	}
	return rendered
}

func TestRefreshAgentPlist(t *testing.T) {
	params := launchd.Params{
		Binary: "/opt/x/bin/ticktack", LogPath: "/x/log", ConfigHome: "/x/config",
		DataHome: "/x/data", StateHome: "/x/state", ExtraArgs: []string{"--interval", "1m"},
	}
	current := renderAgent(t, params)
	// The layout of another template version, with the same values.
	old := "<plist><dict><key>ProgramArguments</key><array><string>/opt/x/bin/ticktack</string>" +
		"<string>agent</string><string>--interval</string><string>1m</string></array>" +
		"<key>EnvironmentVariables</key><dict><key>XDG_CONFIG_HOME</key><string>/x/config</string>" +
		"<key>XDG_DATA_HOME</key><string>/x/data</string><key>XDG_STATE_HOME</key><string>/x/state</string></dict>" +
		"<key>StandardOutPath</key><string>/x/log</string></dict></plist>"
	// edited is the current plist with one change made by the user.
	edited := func(old, new string) string { return strings.Replace(current, old, new, 1) }
	const logPaths = "<key>StandardErrorPath</key>\n\t<string>/x/log</string>"
	extraVariable := edited("<key>XDG_CONFIG_HOME</key>",
		"<key>HTTPS_PROXY</key><string>http://proxy</string><key>XDG_CONFIG_HOME</key>")
	extraKey := edited("<key>RunAtLoad</key>", "<key>Nice</key><integer>5</integer><key>RunAtLoad</key>")
	otherErrorLog := edited(logPaths, "<key>StandardErrorPath</key>\n\t<string>/x/errors</string>")
	tests := []struct {
		name        string
		content     string
		want        string
		wantChanged bool
		wantErr     bool
		// wantNamed is the setting the error has to name.
		wantNamed string
	}{
		{name: "older plist", content: old, want: current, wantChanged: true},
		{
			name: "environment variable of the user", content: extraVariable, want: extraVariable,
			wantErr: true, wantNamed: "HTTPS_PROXY",
		},
		{name: "key of the user", content: extraKey, want: extraKey, wantErr: true, wantNamed: "Nice"},
		{
			name: "separate error log", content: otherErrorLog, want: otherErrorLog,
			wantErr: true, wantNamed: "StandardErrorPath",
		},
		{name: "current plist", content: current, want: current},
		{name: "unreadable plist", content: "not a plist", want: "not a plist", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "agent.plist")
			writeTestFile(t, path, tt.content, 0o644)

			changed, err := refreshAgentPlist(path)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantNamed != "" && !strings.Contains(err.Error(), tt.wantNamed) {
				t.Errorf("error %q does not name %s", err, tt.wantNamed)
			}
			if changed != tt.wantChanged {
				t.Errorf("changed = %v, want %v", changed, tt.wantChanged)
			}
			if got := readFile(t, path); got != tt.want {
				t.Errorf("content:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

func TestRefreshAgentPlistCreatesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.plist")
	changed, err := refreshAgentPlist(path)
	if err != nil || changed {
		t.Fatalf("refreshAgentPlist = %v, %v; want false, nil", changed, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat = %v, want the file to stay missing", err)
	}
}

// ignoreInstalledBundle makes the refresh behave as on a machine without an
// installed app bundle, whatever is installed where the tests run.
func ignoreInstalledBundle(t *testing.T) {
	t.Helper()
	old := refreshSameFile
	refreshSameFile = func(string, string) bool { return false }
	t.Cleanup(func() { refreshSameFile = old })
}

func TestRefreshInstalled(t *testing.T) {
	ignoreInstalledBundle(t)
	const binary = "/opt/homebrew/opt/ticktack/bin/ticktack"
	oldUpdater := launchd.UpdaterParams{
		Binary: "/old/ticktack", LogPath: "/x/log", ZDotDir: "/z", ConfigHome: "/c",
		DataHome: "/d", StateHome: "/s", WatchPaths: []string{"/old/ticktack"},
	}
	newUpdater := oldUpdater
	newUpdater.Binary = binary
	newUpdater.WatchPaths = launchd.WatchPathsFor(binary)

	t.Run("refreshes hook and both plists", func(t *testing.T) {
		home := t.TempDir()
		rc := filepath.Join(home, ".zshrc")
		writeTestFile(t, rc, staleBlock(), 0o644)
		agent := renderAgent(t, launchd.Params{Binary: binary, LogPath: "/x/log"})
		writeTestFile(t, agentPlistPath(home), agent+"<!-- old -->\n", 0o644)
		writeTestFile(t, updaterPlistPath(home), renderUpdater(t, oldUpdater), 0o644)

		if err := refreshInstalled(home, "", binary); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, rc); got != currentBlock(t, "zsh", false) {
			t.Errorf("rc content:\n%s", got)
		}
		if got := readFile(t, agentPlistPath(home)); got != agent {
			t.Errorf("agent plist:\n%s", got)
		}
		if got, want := readFile(t, updaterPlistPath(home)), renderUpdater(t, newUpdater); got != want {
			t.Errorf("updater plist:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("installs nothing", func(t *testing.T) {
		home := t.TempDir()
		if err := refreshInstalled(home, "", binary); err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(home)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Errorf("home holds %v, want nothing", entries)
		}
	})

	t.Run("one failure does not stop the others", func(t *testing.T) {
		home := t.TempDir()
		writeTestFile(t, filepath.Join(home, ".zshrc"), rcBlockBegin+"\n", 0o644)
		writeTestFile(t, agentPlistPath(home), "not a plist", 0o644)
		writeTestFile(t, updaterPlistPath(home), renderUpdater(t, oldUpdater), 0o644)

		err := refreshInstalled(home, "", binary)
		if err == nil {
			t.Fatal("error = nil, want one")
		}
		for _, part := range []string{".zshrc", agentPlistPath(home)} {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("error %q does not name %s", err, part)
			}
		}
		if got, want := readFile(t, updaterPlistPath(home)), renderUpdater(t, newUpdater); got != want {
			t.Errorf("updater plist not refreshed:\n%s", got)
		}
	})

	t.Run("updater plist with a variable of the user stays", func(t *testing.T) {
		home := t.TempDir()
		edited := strings.Replace(renderUpdater(t, oldUpdater), "<key>ZDOTDIR</key>",
			"<key>PATH</key><string>/mine</string><key>ZDOTDIR</key>", 1)
		writeTestFile(t, updaterPlistPath(home), edited, 0o644)
		err := refreshInstalled(home, "", binary)
		if err == nil || !strings.Contains(err.Error(), "PATH") {
			t.Errorf("error = %v, want one naming PATH", err)
		}
		if got := readFile(t, updaterPlistPath(home)); got != edited {
			t.Errorf("updater plist changed:\n%s", got)
		}
	})

	t.Run("unreadable updater plist stays", func(t *testing.T) {
		home := t.TempDir()
		writeTestFile(t, updaterPlistPath(home), "not a plist", 0o644)
		err := refreshInstalled(home, "", binary)
		if err == nil || !strings.Contains(err.Error(), updaterPlistPath(home)) {
			t.Errorf("error = %v, want one naming the updater plist", err)
		}
		if got := readFile(t, updaterPlistPath(home)); got != "not a plist" {
			t.Errorf("updater plist changed:\n%s", got)
		}
	})
}

func TestRefreshForAgentTakesTheBinaryOfTheAgentPlist(t *testing.T) {
	home := t.TempDir()
	writeTestFile(t, agentPlistPath(home), renderAgent(t, launchd.Params{Binary: "/b/ticktack", LogPath: "/log"}), 0o644)
	writeTestFile(t, updaterPlistPath(home),
		renderUpdater(t, launchd.UpdaterParams{Binary: "/old/ticktack", LogPath: "/log"}), 0o644)

	if err := refreshForAgent(home, ""); err != nil {
		t.Fatal(err)
	}
	got, err := launchd.UpdaterTarget([]byte(readFile(t, updaterPlistPath(home))))
	if err != nil || got != "/b/ticktack" {
		t.Errorf("updater target = %q, %v; want /b/ticktack", got, err)
	}
}
