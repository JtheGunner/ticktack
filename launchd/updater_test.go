package launchd

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// textsBetween returns the entries of texts after the key first and before the
// key next.
func textsBetween(t *testing.T, texts []string, first, next string) []string {
	t.Helper()
	from, to := slices.Index(texts, first), slices.Index(texts, next)
	if from < 0 || to < from {
		t.Fatalf("plist lacks %q followed by %q: %q", first, next, texts)
	}
	return texts[from+1 : to]
}

func TestRenderUpdaterPlist(t *testing.T) {
	tests := []struct {
		name   string
		params UpdaterParams
	}{
		{"plain values", UpdaterParams{
			Binary: "/opt/homebrew/opt/ticktack/bin/ticktack", LogPath: "/x/state/ticktack/updater.log",
			ZDotDir: "/x/zsh", ConfigHome: "/x/config", DataHome: "/x/data", StateHome: "/x/state",
			WatchPaths: []string{"/opt/homebrew/opt", "/opt/homebrew/Cellar/ticktack"},
		}},
		{"values needing XML escapes", UpdaterParams{
			Binary: "/a&b/<ticktack>", LogPath: "/log/a&b",
			ZDotDir: "/z/<dot>", ConfigHome: "/x/<config>", DataHome: "/x/a&b", StateHome: "/x/it's \"state\"",
			WatchPaths: []string{"/w/a&b", "/w/<c>"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			watched := slices.Clone(tt.params.WatchPaths)
			out, err := RenderUpdaterPlist(tt.params)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(tt.params.WatchPaths, watched) {
				t.Errorf("caller's watch paths changed to %q", tt.params.WatchPaths)
			}
			texts := plistTexts(t, out)

			if got := textsBetween(t, texts, "Label", "ProgramArguments"); !slices.Equal(got, []string{UpdaterLabel}) {
				t.Errorf("label = %q, want %q", got, UpdaterLabel)
			}
			wantArguments := []string{
				"/bin/sh", "-c", `exec "$0" "$@"`, tt.params.Binary, "agent", "restart", "--settle", "30s",
			}
			if got := textsBetween(t, texts, "ProgramArguments", "EnvironmentVariables"); !slices.Equal(got, wantArguments) {
				t.Errorf("program arguments = %q, want %q", got, wantArguments)
			}
			wantEnvironment := []string{
				"ZDOTDIR", tt.params.ZDotDir,
				"XDG_CONFIG_HOME", tt.params.ConfigHome,
				"XDG_DATA_HOME", tt.params.DataHome,
				"XDG_STATE_HOME", tt.params.StateHome,
			}
			if got := textsBetween(t, texts, "EnvironmentVariables", "RunAtLoad"); !slices.Equal(got, wantEnvironment) {
				t.Errorf("environment = %q, want %q", got, wantEnvironment)
			}
			if got := textsBetween(t, texts, "WatchPaths", "StandardOutPath"); !slices.Equal(got, tt.params.WatchPaths) {
				t.Errorf("watch paths = %q, want %q", got, tt.params.WatchPaths)
			}
			for _, key := range []string{"StandardOutPath", "StandardErrorPath"} {
				i := slices.Index(texts, key)
				if i < 0 || i+1 >= len(texts) || texts[i+1] != tt.params.LogPath {
					t.Errorf("%s is not %q:\n%s", key, tt.params.LogPath, out)
				}
			}
			for _, want := range []string{
				"<key>RunAtLoad</key>\n\t<true/>",
				"<key>StartInterval</key>\n\t<integer>3600</integer>",
			} {
				if !strings.Contains(out, want) {
					t.Errorf("rendered plist lacks %q:\n%s", want, out)
				}
			}
			if strings.Contains(out, "KeepAlive") {
				t.Errorf("update job must not be kept alive:\n%s", out)
			}
		})
	}
}

func TestRenderUpdaterPlistOmitsEmptyValues(t *testing.T) {
	out, err := RenderUpdaterPlist(UpdaterParams{Binary: "/bin/ticktack", LogPath: "/log", DataHome: "/x/data"})
	if err != nil {
		t.Fatal(err)
	}
	texts := strings.Join(plistTexts(t, out), "\n")
	if !strings.Contains(texts, "XDG_DATA_HOME\n/x/data") {
		t.Errorf("known directory missing:\n%s", out)
	}
	for _, key := range []string{"ZDOTDIR", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "WatchPaths"} {
		if strings.Contains(out, key) {
			t.Errorf("plist sets %s without a value:\n%s", key, out)
		}
	}
}

func TestUpdaterTarget(t *testing.T) {
	rendered, err := RenderUpdaterPlist(UpdaterParams{
		Binary: "/a&b/ticktack", LogPath: "/log", ZDotDir: "/z", WatchPaths: []string{"/w"},
	})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := RenderAgentPlist(Params{Binary: "/bin/ticktack", LogPath: "/log"})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name      string
		plist     string
		want      string
		wantErr   bool
		noProgram bool
	}{
		{name: "rendered plist, unescaped", plist: rendered, want: "/a&b/ticktack"},
		{name: "fewer arguments", plist: agent, wantErr: true, noProgram: true},
		{name: "no program arguments", plist: "<plist><dict><key>Label</key><string>x</string></dict></plist>", wantErr: true, noProgram: true},
		{
			name:    "empty target",
			plist:   "<plist><dict><key>ProgramArguments</key><array><string>/bin/sh</string><string>-c</string><string>x</string><string></string></array></dict></plist>",
			wantErr: true, noProgram: true,
		},
		{name: "truncated", plist: "<plist><dict><key>ProgramArguments</key><array><string>/bin/sh</string>", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := UpdaterTarget([]byte(tt.plist))
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.noProgram && !errors.Is(err, ErrNoProgram) {
				t.Errorf("err = %v, want ErrNoProgram", err)
			}
			if got != tt.want {
				t.Errorf("target = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWatchPathsFor(t *testing.T) {
	tests := []struct {
		name   string
		binary string
		want   []string
	}{
		{
			"apple silicon opt link", "/opt/homebrew/opt/ticktack/bin/ticktack",
			[]string{"/opt/homebrew/opt", "/opt/homebrew/Cellar/ticktack"},
		},
		{
			"intel opt link", "/usr/local/opt/ticktack/bin/ticktack",
			[]string{"/usr/local/opt", "/usr/local/Cellar/ticktack"},
		},
		{
			"versioned formula name", "/opt/homebrew/opt/ticktack@0.3/bin/ticktack",
			[]string{"/opt/homebrew/opt", "/opt/homebrew/Cellar/ticktack@0.3"},
		},
		{
			"app bundle below the opt link", "/opt/homebrew/opt/ticktack/ticktack.app/Contents/MacOS/ticktack",
			[]string{"/opt/homebrew/opt", "/opt/homebrew/Cellar/ticktack"},
		},
		{"go install", "/home/u/go/bin/ticktack", []string{"/home/u/go/bin/ticktack"}},
		{"directly below /opt", "/opt/ticktack/bin/ticktack", []string{"/opt/ticktack/bin/ticktack"}},
		{"opt link without bin", "/opt/homebrew/opt/ticktack/ticktack", []string{"/opt/homebrew/opt/ticktack/ticktack"}},
		{"relative path", "x/opt/ticktack/bin/ticktack", []string{"x/opt/ticktack/bin/ticktack"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := WatchPathsFor(tt.binary); !slices.Equal(got, tt.want) {
				t.Errorf("WatchPathsFor(%q) = %q, want %q", tt.binary, got, tt.want)
			}
		})
	}
}

func TestParseUpdaterPlist(t *testing.T) {
	full := UpdaterParams{
		Binary: "/a&b/ticktack", LogPath: "/log", ZDotDir: "/z", ConfigHome: "/c", DataHome: "/d",
		StateHome: "/s", WatchPaths: []string{"/w", "/v"},
	}
	rendered, err := RenderUpdaterPlist(full)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := RenderAgentPlist(Params{Binary: "/bin/ticktack", LogPath: "/log"})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		plist   string
		want    UpdaterParams
		wantErr bool
	}{
		{name: "rendered plist", plist: rendered, want: full},
		{name: "agent plist", plist: agent, wantErr: true},
		{name: "truncated", plist: "<plist><dict>", wantErr: true},
		{
			name: "no log path",
			plist: "<plist><dict><key>ProgramArguments</key><array><string>/bin/sh</string><string>-c</string>" +
				"<string>x</string><string>/bin/t</string></array></dict></plist>",
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseUpdaterPlist([]byte(tt.plist))
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parsed %#v, want %#v", got, tt.want)
			}
		})
	}
}
