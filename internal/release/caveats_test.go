package release

import (
	"bytes"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// caveatsScript puts the custom block of the formula into a stub class and
// prints what its caveats method returns. The release configuration is read
// from stdin.
const caveatsScript = `
require "yaml"
block = YAML.load($stdin.read).fetch("brews").fetch(0).fetch("custom_block")
formula = Class.new
formula.class_eval(block, "custom_block")
print formula.new.caveats
`

const (
	agentPlist   = "Library/LaunchAgents/dev.ticktack.agent.plist"
	updaterPlist = "Library/LaunchAgents/dev.ticktack.updater.plist"

	quickStart = "Quick start:\n" +
		"  ticktack doctor    checks the setup and names fixes\n" +
		"  Config file:       ~/.config/ticktack/config.toml\n"
	withoutAlias = quickStart + "  Command:           ticktack\n"
	withAlias    = quickStart + "  Commands:          ticktack, tt (alias)\n"

	finishSetup = "Run `ticktack init` to finish the setup.\n"
	addUpdater  = "Run `ticktack init` once, so that upgrades apply themselves.\n"
	grantAgain  = "Window-title hints need the macOS permission once more after this upgrade " +
		"(Privacy & Security > System & App Protection Override; before macOS 27.3: " +
		"Accessibility); later upgrades keep it.\n"

	bundled = "<string>/opt/homebrew/opt/ticktack/ticktack.app/Contents/MacOS/ticktack</string>"
	bare    = "<string>/opt/homebrew/opt/ticktack/bin/ticktack</string>"
)

func TestCaveats(t *testing.T) {
	ruby, err := exec.LookPath("ruby")
	if err != nil {
		t.Skip("ruby is not installed")
	}
	// Read here, not in ruby, so that the test cache sees the dependency.
	config, err := os.ReadFile(filepath.Join("..", "..", ".goreleaser.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	installed := map[string]string{agentPlist: bundled, updaterPlist: ""}
	installedWith := func(name, content string) map[string]string {
		files := maps.Clone(installed)
		files[name] = content
		return files
	}

	tests := []struct {
		name  string
		files map[string]string
		// unreadable names one of files whose permissions are removed.
		unreadable string
		want       string
	}{
		{name: "fresh install", want: withoutAlias + finishSetup},
		{name: "agent only", files: map[string]string{agentPlist: bundled}, want: withoutAlias + addUpdater},
		{name: "agent of a bare binary", files: installedWith(agentPlist, bare), want: withoutAlias + grantAgain},
		{
			name:  "agent of a bare binary without update job",
			files: map[string]string{agentPlist: bare},
			want:  withoutAlias + addUpdater + grantAgain,
		},
		{name: "agent and update job", files: installed, want: withoutAlias},
		{
			name:  "alias in zshrc",
			files: installedWith(".zshrc", "export A=1\n# >>> ticktack >>>\nalias tt=ticktack\n# <<< ticktack <<<\n"),
			want:  withAlias,
		},
		{name: "alias in bash profile", files: installedWith(".bash_profile", "  alias tt=ticktack\n"), want: withAlias},
		{name: "alias in fish config", files: installedWith(".config/fish/config.fish", "alias tt ticktack\n"), want: withAlias},
		{name: "commented alias", files: installedWith(".zshrc", "# alias tt=ticktack\n"), want: withoutAlias},
		{name: "rc file that is not UTF-8", files: installedWith(".zshrc", "# Z\xfcrich\nalias tt=ticktack\n"), want: withAlias},
		{
			name:       "unreadable rc file",
			files:      installedWith(".zshrc", "alias tt=ticktack\n"),
			unreadable: ".zshrc",
			want:       withoutAlias,
		},
		{name: "rc path that is a directory", files: installedWith(".zshrc/keep", ""), want: withoutAlias},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.unreadable != "" && os.Geteuid() == 0 {
				t.Skip("root reads every file")
			}
			home := t.TempDir()
			for name, content := range tt.files {
				path := filepath.Join(home, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if tt.unreadable != "" {
				if err := os.Chmod(filepath.Join(home, tt.unreadable), 0); err != nil {
					t.Fatal(err)
				}
			}

			cmd := exec.Command(ruby, "-e", caveatsScript)
			cmd.Env = append(os.Environ(), "HOME="+home)
			cmd.Stdin = bytes.NewReader(config)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			got, err := cmd.Output()
			if err != nil {
				t.Fatalf("ruby: %v\n%s", err, stderr.String())
			}
			if string(got) != tt.want {
				t.Errorf("caveats =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}
