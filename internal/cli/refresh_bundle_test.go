package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/JtheGunner/ticktack/launchd"
)

// homebrewPrefix builds the layout of an installed formula: the executable in
// the Cellar, the opt link and the bin link. It returns the opt bin link and
// the executable inside the bundle below the opt link, or the empty string for
// a release without a bundle.
func homebrewPrefix(t *testing.T, bundled bool) (prefix, binLink, bundle string) {
	t.Helper()
	prefix = t.TempDir()
	version := filepath.Join(prefix, "Cellar", "ticktack", "1")
	for _, dir := range []string{filepath.Join(version, "bin"), filepath.Join(prefix, "opt")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := func(target, name string) {
		if err := os.Symlink(target, name); err != nil {
			t.Fatal(err)
		}
	}
	link(version, filepath.Join(prefix, "opt", "ticktack"))
	binLink = filepath.Join(prefix, "opt", "ticktack", "bin", "ticktack")
	if !bundled {
		writeTestFile(t, filepath.Join(version, "bin", "ticktack"), "bare", 0o755)
		return prefix, binLink, ""
	}
	macOS := filepath.Join(version, "ticktack.app", "Contents", "MacOS")
	if err := os.MkdirAll(macOS, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(macOS, "ticktack"), "bundled", 0o755)
	link(filepath.Join(macOS, "ticktack"), filepath.Join(version, "bin", "ticktack"))
	return prefix, binLink, filepath.Join(prefix, "opt", "ticktack", "ticktack.app", "Contents", "MacOS", "ticktack")
}

func TestRefreshMovesJobsToBundle(t *testing.T) {
	tests := []struct {
		name    string
		bundled bool
	}{
		{"a bundle moves both jobs into it", true},
		{"a bare binary keeps both jobs", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prefix, binLink, bundle := homebrewPrefix(t, tt.bundled)
			want := binLink
			if tt.bundled {
				want = bundle
			}
			home := t.TempDir()
			writeTestFile(t, agentPlistPath(home), renderAgent(t, launchd.Params{Binary: binLink, LogPath: "/x/log"}), 0o644)
			writeTestFile(t, updaterPlistPath(home), renderUpdater(t, launchd.UpdaterParams{
				Binary: binLink, LogPath: "/x/log", WatchPaths: launchd.WatchPathsFor(binLink),
			}), 0o644)

			if err := refreshInstalled(home, "", binLink); err != nil {
				t.Fatal(err)
			}

			program, err := launchd.ProgramPath([]byte(readFile(t, agentPlistPath(home))))
			if err != nil || program != want {
				t.Errorf("agent program = %q, %v; want %q", program, err, want)
			}
			updater, err := launchd.ParseUpdaterPlist([]byte(readFile(t, updaterPlistPath(home))))
			if err != nil || updater.Binary != want {
				t.Errorf("updater target = %q, %v; want %q", updater.Binary, err, want)
			}
			watched := []string{filepath.Join(prefix, "opt"), filepath.Join(prefix, "Cellar", "ticktack")}
			if !slices.Equal(updater.WatchPaths, watched) {
				t.Errorf("watch paths = %q, want %q", updater.WatchPaths, watched)
			}
		})
	}
}

func TestRefreshKeepsAnEditedPlistOfABundle(t *testing.T) {
	_, binLink, _ := homebrewPrefix(t, true)
	home := t.TempDir()
	edited := strings.Replace(renderAgent(t, launchd.Params{Binary: binLink, LogPath: "/x/log"}),
		"<key>Label</key>", "<key>Nice</key><integer>5</integer><key>Label</key>", 1)
	writeTestFile(t, agentPlistPath(home), edited, 0o644)

	err := refreshInstalled(home, "", binLink)
	if err == nil || !strings.Contains(err.Error(), "Nice") {
		t.Errorf("error = %v, want one naming Nice", err)
	}
	if got := readFile(t, agentPlistPath(home)); got != edited {
		t.Errorf("agent plist changed:\n%s", got)
	}
}
