package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/JtheGunner/ticktack/internal/config"
	"github.com/JtheGunner/ticktack/internal/event"
	"github.com/JtheGunner/ticktack/internal/paths"
	"github.com/JtheGunner/ticktack/internal/render"
	"github.com/JtheGunner/ticktack/internal/store"
	"github.com/JtheGunner/ticktack/internal/token"
	"github.com/JtheGunner/ticktack/launchd"
)

const (
	testSecret = "perm:TOP-SECRET-xyz-123"
	testBinary = "/opt/ticktack/bin/ticktack"
)

// fakeLaunchctl records calls and models which jobs are loaded.
type fakeLaunchctl struct {
	calls  []string
	loaded map[string]bool
}

func (f *fakeLaunchctl) run(_ context.Context, args ...string) (string, error) {
	f.calls = append(f.calls, strings.Join(args, " "))
	if f.loaded == nil {
		f.loaded = map[string]bool{}
	}
	// The label ends the service target of print and bootout, and names the
	// plist given to bootstrap.
	label := strings.TrimSuffix(path.Base(args[len(args)-1]), ".plist")
	switch args[0] {
	case "print":
		if !f.loaded[label] {
			return `Could not find service "` + label + `" in domain for user gui: 501`,
				errors.New("exit status 113")
		}
	case "bootout":
		f.loaded[label] = false
	case "bootstrap":
		f.loaded[label] = true
	}
	return "", nil
}

type testEnv struct {
	home string
	fl   *fakeLaunchctl
	deps initDeps
}

// newTestEnv confines every file, keychain and launchctl access to temp
// directories and fakes.
func newTestEnv(t *testing.T, secret, answers string) *testEnv {
	t.Helper()
	keyring.MockInit()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg-config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "xdg-data"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "xdg-state"))
	env := &testEnv{home: home, fl: &fakeLaunchctl{}}
	doc := defaultDoctorDeps(newDoctorCommand())
	doc.Render = render.Plain()
	doc.Home = home
	doc.GOOS = "darwin"
	doc.UID = 501
	doc.LookPath = func(name string) (string, error) {
		if name == "tt" {
			return "", errors.New("not found")
		}
		return "/usr/bin/x", nil
	}
	env.deps = initDeps{
		Doctor:     doc,
		In:         bufio.NewReader(strings.NewReader(answers)),
		ReadSecret: func() (string, error) { return secret, nil },
		SetToken:   token.Set,
		Launchctl:  env.fl.run,
		Sleep:      func(context.Context, time.Duration) error { return nil },
		Binary:     func() (string, error) { return testBinary, nil },
		Getenv:     func(string) string { return "/bin/zsh" },
		LogPath:    paths.LogPath,
		Render:     render.Plain(),
	}
	return env
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInitIsIdempotent(t *testing.T) {
	env := newTestEnv(t, "", "")
	opts := initOptions{Yes: true, URL: "https://yt.example.com", SkipToken: true}
	cfgPath, _ := config.DefaultPath()
	rc := filepath.Join(env.home, ".zshrc")
	plist := agentPlistPath(env.home)
	updater := updaterPlistPath(env.home)

	var out bytes.Buffer
	if err := runInit(context.Background(), env.deps, opts, &out); err != nil {
		t.Fatal(err)
	}
	snapshot := map[string]string{}
	for _, p := range []string{cfgPath, rc, plist, updater} {
		snapshot[p] = readFile(t, p)
	}
	if !strings.Contains(snapshot[rc], rcBlockBegin) || !strings.Contains(snapshot[plist], testBinary) {
		t.Fatalf("first run did not install hook and plist:\n%s\n%s", snapshot[rc], snapshot[plist])
	}
	if _, err := config.Load(cfgPath); err != nil {
		t.Fatalf("written config does not load: %v", err)
	}
	firstCalls := len(env.fl.calls)
	wantFirst := []string{
		"print gui/501/dev.ticktack.agent", "bootstrap gui/501 " + plist,
		"print gui/501/dev.ticktack.updater", "bootstrap gui/501 " + updater,
	}
	if strings.Join(env.fl.calls, "|") != strings.Join(wantFirst, "|") {
		t.Fatalf("first launchctl sequence = %v", env.fl.calls)
	}

	out.Reset()
	if err := runInit(context.Background(), env.deps, opts, &out); err != nil {
		t.Fatal(err)
	}
	for p, before := range snapshot {
		if got := readFile(t, p); got != before {
			t.Errorf("%s changed on the second run", p)
		}
	}
	if strings.Count(readFile(t, rc), rcBlockBegin) != 1 {
		t.Error("managed block duplicated")
	}
	wantSecond := []string{
		"print gui/501/dev.ticktack.agent", "bootout gui/501/dev.ticktack.agent", "bootstrap gui/501 " + plist,
		"print gui/501/dev.ticktack.updater", "bootout gui/501/dev.ticktack.updater", "bootstrap gui/501 " + updater,
	}
	if got := env.fl.calls[firstCalls:]; strings.Join(got, "|") != strings.Join(wantSecond, "|") {
		t.Errorf("second launchctl sequence = %v", got)
	}
	for _, p := range []string{plist, updater} {
		if want := fmt.Sprintf(msgInitAgentKept, p); !strings.Contains(out.String(), want) {
			t.Errorf("second run does not report %q:\n%s", want, out.String())
		}
	}
	if !strings.Contains(out.String(), "exists, kept") {
		t.Errorf("second run should report the kept config:\n%s", out.String())
	}
	info, err := os.Stat(cfgPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("config mode = %v, %v", info.Mode(), err)
	}
}

func TestInitCreatesLogFileOwnerOnly(t *testing.T) {
	env := newTestEnv(t, "", "")
	opts := initOptions{Yes: true, URL: "https://yt.example.com", SkipToken: true}
	var out bytes.Buffer
	if err := runInit(context.Background(), env.deps, opts, &out); err != nil {
		t.Fatal(err)
	}
	logPath, err := paths.LogPath()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(logPath)
	if err != nil {
		t.Fatalf("log file was not created: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("log file mode = %v, want 0600", got)
	}
}

func TestInitNeverEchoesToken(t *testing.T) {
	env := newTestEnv(t, testSecret+"\n", "")
	// A failing token setter must not leak the secret through its error path.
	env.deps.Doctor.NewMe = func(string, string) (meClient, error) { return stubMe{login: "jane"}, nil }
	failing := env.deps
	failing.SetToken = func(string) error { return errors.New("keychain locked") }

	var out bytes.Buffer
	opts := initOptions{Yes: true, URL: "https://yt.example.com"}
	if err := runInit(context.Background(), failing, opts, &out); !errors.Is(err, ErrInitIncomplete) {
		t.Fatalf("err = %v, want ErrInitIncomplete", err)
	}
	if err := runInit(context.Background(), env.deps, opts, &out); err != nil {
		t.Fatal(err)
	}
	if got, err := token.Get(); err != nil || got != testSecret {
		t.Fatalf("token not stored: %q, %v", got, err)
	}
	_ = filepath.Walk(env.home, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if strings.Contains(readFile(t, path), testSecret) {
			t.Errorf("token found in %s", path)
		}
		return nil
	})
	if strings.Contains(out.String(), testSecret) {
		t.Errorf("token echoed in output:\n%s", out.String())
	}
}

func TestInitValidatesTokenAfterStoringIt(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"login":"jane"}`))
	}))
	t.Cleanup(srv.Close)
	env := newTestEnv(t, testSecret, "")
	var out bytes.Buffer
	opts := initOptions{Yes: true, URL: srv.URL, SkipHook: true, SkipAgent: true}
	if err := runInit(context.Background(), env.deps, opts, &out); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer "+testSecret || !strings.Contains(out.String(), "valid (user jane)") {
		t.Errorf("auth header sent=%v output:\n%s", gotAuth != "", out.String())
	}
	if strings.Contains(out.String(), testSecret) {
		t.Error("token echoed")
	}
}

func TestInitStepsAreSkippableByAnswer(t *testing.T) {
	env := newTestEnv(t, testSecret, "n\nn\nn\nn\n")
	var out bytes.Buffer
	if err := runInit(context.Background(), env.deps, initOptions{}, &out); err != nil {
		t.Fatal(err)
	}
	cfgPath, _ := config.DefaultPath()
	for _, p := range []string{cfgPath, filepath.Join(env.home, ".zshrc"), agentPlistPath(env.home), updaterPlistPath(env.home)} {
		if fileExists(p) {
			t.Errorf("%s created despite answer n", p)
		}
	}
	if _, err := token.Get(); !errors.Is(err, token.ErrNotSet) {
		t.Errorf("token stored despite answer n: %v", err)
	}
	if len(env.fl.calls) != 0 {
		t.Errorf("launchctl called: %v", env.fl.calls)
	}
}

func TestInitReportsLaunchctlFailureWithHintAndContinues(t *testing.T) {
	env := newTestEnv(t, "", "")
	env.deps.Launchctl = func(context.Context, ...string) (string, error) {
		return "boom", errors.New("exit status 5")
	}
	var out bytes.Buffer
	opts := initOptions{Yes: true, SkipToken: true, SkipConfig: true}
	err := runInit(context.Background(), env.deps, opts, &out)
	if !errors.Is(err, ErrInitIncomplete) {
		t.Fatalf("err = %v, want ErrInitIncomplete", err)
	}
	if !strings.Contains(out.String(), "launchctl bootstrap gui/501") {
		t.Errorf("missing hint:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "hook") {
		t.Errorf("the failing step must not stop the others:\n%s", out.String())
	}
}

func TestInitExitCodeNonZeroWhenAStepFails(t *testing.T) {
	failing := fmt.Errorf("wrapped: %w", ErrInitIncomplete)
	if ExitCode(failing) == 0 {
		t.Error("exit code is 0 although a step failed")
	}
	if !IsSilent(failing) {
		t.Error("main would print the failure a second time")
	}
}

func TestInitKeepsExistingConfig(t *testing.T) {
	env := newTestEnv(t, "", "")
	cfgPath, _ := config.DefaultPath()
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("# mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	opts := initOptions{Yes: true, SkipToken: true, SkipHook: true, SkipAgent: true}
	if err := runInit(context.Background(), env.deps, opts, &out); err != nil {
		t.Fatal(err)
	}
	if readFile(t, cfgPath) != "# mine\n" {
		t.Error("existing config overwritten")
	}
}

func TestInitHookReplacesBlockInPlaceAndKeepsModeAndSymlink(t *testing.T) {
	env := newTestEnv(t, "", "")
	real := filepath.Join(env.home, "dotfiles-zshrc")
	old := "export A=1\n" + rcBlockBegin + "\nold\n" + rcBlockEnd + "\nexport B=2\n"
	if err := os.WriteFile(real, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	rc := filepath.Join(env.home, ".zshrc")
	if err := os.Symlink(real, rc); err != nil {
		t.Fatal(err)
	}
	opts := initOptions{Yes: true, SkipConfig: true, SkipToken: true, SkipAgent: true}
	if err := runInit(context.Background(), env.deps, opts, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, real)
	if !strings.HasPrefix(got, "export A=1\n"+rcBlockBegin+"\n") || !strings.HasSuffix(got, rcBlockEnd+"\nexport B=2\n") || strings.Contains(got, "\nold\n") {
		t.Errorf("block not replaced in place:\n%s", got)
	}
	if info, _ := os.Lstat(rc); info.Mode()&os.ModeSymlink == 0 {
		t.Error("symlink replaced by a regular file")
	}
	if info, _ := os.Stat(real); info.Mode().Perm() != 0o600 {
		t.Errorf("mode changed to %v", info.Mode().Perm())
	}
}

func TestInitHookRefusesBrokenBlock(t *testing.T) {
	block := renderManagedBlock("old hook")
	for _, tt := range []struct {
		name   string
		broken string
	}{
		{"no end marker", rcBlockBegin + "\nno end marker\n"},
		{"quoted begin marker before the block", "echo \"" + rcBlockBegin + "\"\nmine\n" + block},
		{"two begin markers", rcBlockBegin + "\nmine\n" + block},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := newTestEnv(t, "", "")
			rc := filepath.Join(env.home, ".zshrc")
			if err := os.WriteFile(rc, []byte(tt.broken), 0o644); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			opts := initOptions{Yes: true, SkipConfig: true, SkipToken: true, SkipAgent: true}
			if err := runInit(context.Background(), env.deps, opts, &out); !errors.Is(err, ErrInitIncomplete) {
				t.Fatalf("err = %v, want ErrInitIncomplete", err)
			}
			if readFile(t, rc) != tt.broken {
				t.Error("file with a broken block was modified")
			}
			if !strings.Contains(out.String(), "by hand") {
				t.Errorf("output does not ask to fix the file by hand:\n%s", out.String())
			}
		})
	}
}

func TestUpsertManagedBlock(t *testing.T) {
	block := renderManagedBlock("new hook")
	old := renderManagedBlock("old hook")
	tests := []struct {
		name    string
		content string
		want    string
		wantErr bool
	}{
		{name: "empty file", content: "", want: block},
		{name: "no block", content: "a", want: "a\n\n" + block},
		{name: "block replaced in place", content: "a\n" + old + "b\n", want: "a\n" + block + "b\n"},
		{name: "end marker without newline", content: "a\n" + strings.TrimSuffix(old, "\n"), want: "a\n" + block},
		{name: "indented markers", content: "  " + rcBlockBegin + "\nold\n\t" + rcBlockEnd + "\nb\n", want: "  " + block + "b\n"},
		// A block with CRLF line ends is replaced up to its end marker; the CRLF
		// after the marker stays.
		{name: "CRLF line ends", content: "a\r\n" + rcBlockBegin + "\r\nold\r\n" + rcBlockEnd + "\r\nb\r\n", want: "a\r\n" + block + "\r\nb\r\n"},
		{name: "blanks after the markers", content: "a\n" + rcBlockBegin + " \nold\n" + rcBlockEnd + "\t\r\nb\n", want: "a\n" + block + "\t\r\nb\n"},
		{name: "begin without end", content: rcBlockBegin + "\nold\n", wantErr: true},
		{name: "quoted begin marker before the block", content: "echo \"" + rcBlockBegin + "\"\nmine\n" + old, wantErr: true},
		{name: "two begin markers", content: rcBlockBegin + "\nmine\n" + old, wantErr: true},
		{name: "two blocks", content: old + old, wantErr: true},
		{name: "end before begin", content: rcBlockEnd + "\n" + rcBlockBegin + "\nold\n", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := upsertManagedBlock(tt.content, block)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRCFileFor(t *testing.T) {
	zdot := t.TempDir()
	tests := []struct {
		name    string
		goos    string
		shell   string
		zdotdir string
		// existing lists files created in the home directory first.
		existing []string
		// want is the expected path; a relative one is joined to the home
		// directory.
		want string
	}{
		{name: "zsh without ZDOTDIR", goos: "darwin", shell: "zsh", want: ".zshrc"},
		{name: "zsh with ZDOTDIR", goos: "darwin", shell: "zsh", zdotdir: zdot, want: filepath.Join(zdot, ".zshrc")},
		{name: "zsh ignores a relative ZDOTDIR", goos: "darwin", shell: "zsh", zdotdir: "dots", want: ".zshrc"},
		{name: "bash on macOS defaults to .bash_profile", goos: "darwin", shell: "bash", want: ".bash_profile"},
		{name: "bash on macOS ignores an existing .bashrc", goos: "darwin", shell: "bash", existing: []string{".bashrc"}, want: ".bash_profile"},
		{name: "bash on macOS keeps an existing .bash_profile", goos: "darwin", shell: "bash", existing: []string{".bashrc", ".bash_profile"}, want: ".bash_profile"},
		{name: "bash on macOS keeps .bash_login over .profile", goos: "darwin", shell: "bash", existing: []string{".bash_login", ".profile"}, want: ".bash_login"},
		{name: "bash on macOS keeps .profile when it is the only login file", goos: "darwin", shell: "bash", existing: []string{".profile"}, want: ".profile"},
		{name: "bash on Linux uses .bashrc", goos: "linux", shell: "bash", existing: []string{".bash_profile"}, want: ".bashrc"},
		{name: "fish", goos: "darwin", shell: "fish", want: filepath.Join(".config", "fish", "config.fish")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			for _, name := range tc.existing {
				if err := os.WriteFile(filepath.Join(home, name), nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want := tc.want
			if !filepath.IsAbs(want) {
				want = filepath.Join(home, want)
			}
			got, err := rcFileFor(home, tc.goos, tc.shell, tc.zdotdir)
			if err != nil || got != want {
				t.Errorf("rcFileFor = %q, %v; want %q", got, err, want)
			}
		})
	}
}

func TestInitWritesTheZshHookIntoZDOTDIR(t *testing.T) {
	env := newTestEnv(t, "", "")
	zdot := filepath.Join(env.home, "zdot")
	env.deps.Doctor.ZDotDir = zdot
	opts := initOptions{Yes: true, SkipConfig: true, SkipToken: true, SkipAgent: true}
	if err := runInit(context.Background(), env.deps, opts, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(zdot, ".zshrc")); !strings.Contains(got, rcBlockBegin) {
		t.Errorf("no managed block in $ZDOTDIR/.zshrc:\n%s", got)
	}
	if fileExists(filepath.Join(env.home, ".zshrc")) {
		t.Error("the hook was also written to ~/.zshrc, which zsh does not read")
	}
	if _, ok := installedRCFile(env.deps.Doctor); !ok {
		t.Error("doctor does not find the hook in $ZDOTDIR/.zshrc")
	}
}

func TestInitWritesTheBashHookIntoBashProfileOnMac(t *testing.T) {
	env := newTestEnv(t, "", "")
	env.deps.Getenv = func(string) string { return "/bin/bash" }
	opts := initOptions{Yes: true, SkipConfig: true, SkipToken: true, SkipAgent: true}
	if err := runInit(context.Background(), env.deps, opts, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(env.home, ".bash_profile")); !strings.Contains(got, rcBlockBegin) {
		t.Errorf("no managed block in .bash_profile:\n%s", got)
	}
	if fileExists(filepath.Join(env.home, ".bashrc")) {
		t.Error("the hook was written to .bashrc, which login shells do not read")
	}
}

func TestInitPrintSnippetOutputsHookScript(t *testing.T) {
	root := NewRootCommand()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"init", "--print-snippet", "zsh"})
	if err := root.Execute(); err != nil || !strings.Contains(out.String(), "ticktack") {
		t.Fatalf("err=%v out=%q", err, out.String())
	}
	root.SetArgs([]string{"init", "--print-snippet", "tcsh"})
	if err := root.Execute(); err == nil {
		t.Error("unsupported shell accepted")
	}
}

func seedEvents(t *testing.T, dbPath string, events ...event.Event) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	for _, e := range events {
		if err := st.Append(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInitHookRefusesDanglingSymlink(t *testing.T) {
	env := newTestEnv(t, "", "")
	rc := filepath.Join(env.home, ".zshrc")
	target := filepath.Join(env.home, "missing", "zshrc")
	if err := os.Symlink(target, rc); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	opts := initOptions{Yes: true, SkipConfig: true, SkipToken: true, SkipAgent: true}
	if err := runInit(context.Background(), env.deps, opts, &out); !errors.Is(err, ErrInitIncomplete) {
		t.Fatalf("err = %v, want ErrInitIncomplete", err)
	}
	if !strings.Contains(out.String(), "dangling symlink") {
		t.Errorf("no clear error:\n%s", out.String())
	}
	if dest, err := os.Readlink(rc); err != nil || dest != target {
		t.Errorf("symlink changed: %q, %v", dest, err)
	}
	if fileExists(filepath.Join(env.home, "missing")) {
		t.Error("filesystem touched")
	}
}

// plistValue returns the value that follows key in a rendered plist, with XML
// escapes resolved.
func plistValue(t *testing.T, plist, key string) string {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(plist))
	found := false
	for {
		tok, err := dec.Token()
		if err != nil {
			t.Fatalf("plist has no value for %s: %v", key, err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		var text string
		switch start.Name.Local {
		case "key", "string":
			if err := dec.DecodeElement(&text, &start); err != nil {
				t.Fatal(err)
			}
		default:
			continue
		}
		if found && start.Name.Local == "string" {
			return text
		}
		found = start.Name.Local == "key" && text == key
	}
}

func TestInitPinsTheResolvedPathsInThePlist(t *testing.T) {
	tests := []struct {
		name string
		// env maps an XDG variable to a directory below the test home; an
		// empty value leaves the variable unset.
		env  map[string]string
		want map[string]string
	}{
		{
			name: "exported XDG directories",
			env:  map[string]string{"XDG_CONFIG_HOME": "my config", "XDG_DATA_HOME": "data & more", "XDG_STATE_HOME": "state"},
			want: map[string]string{"XDG_CONFIG_HOME": "my config", "XDG_DATA_HOME": "data & more", "XDG_STATE_HOME": "state"},
		},
		{
			name: "defaults below the home directory",
			env:  map[string]string{"XDG_CONFIG_HOME": "", "XDG_DATA_HOME": "", "XDG_STATE_HOME": ""},
			want: map[string]string{"XDG_CONFIG_HOME": ".config", "XDG_DATA_HOME": ".local/share", "XDG_STATE_HOME": ".local/state"},
		},
		{
			name: "only the data directory exported",
			env:  map[string]string{"XDG_CONFIG_HOME": "", "XDG_DATA_HOME": "elsewhere", "XDG_STATE_HOME": ""},
			want: map[string]string{"XDG_CONFIG_HOME": ".config", "XDG_DATA_HOME": "elsewhere", "XDG_STATE_HOME": ".local/state"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newTestEnv(t, "", "")
			for key, dir := range tt.env {
				if dir != "" {
					dir = filepath.Join(env.home, dir)
				}
				t.Setenv(key, dir)
			}
			opts := initOptions{Yes: true, SkipConfig: true, SkipToken: true, SkipHook: true}
			var out bytes.Buffer
			if err := runInit(context.Background(), env.deps, opts, &out); err != nil {
				t.Fatal(err)
			}
			plist := readFile(t, agentPlistPath(env.home))
			for key, dir := range tt.want {
				if got, want := plistValue(t, plist, key), filepath.Join(env.home, filepath.FromSlash(dir)); got != want {
					t.Errorf("%s = %q, want %q", key, got, want)
				}
			}

			// The agent started from this plist resolves the same files as the CLI.
			cfgPath, _ := config.DefaultPath()
			dbPath, _ := paths.DBPath()
			pausePath, _ := paths.PausePath()
			for key := range tt.want {
				t.Setenv(key, plistValue(t, plist, key))
			}
			agentCfg, _ := config.DefaultPath()
			agentDB, _ := paths.DBPath()
			agentPause, _ := paths.PausePath()
			if agentCfg != cfgPath || agentDB != dbPath || agentPause != pausePath {
				t.Errorf("agent paths %q %q %q differ from CLI paths %q %q %q",
					agentCfg, agentDB, agentPause, cfgPath, dbPath, pausePath)
			}
		})
	}
}

func TestInitWithoutTheAgentStepInstallsNoJob(t *testing.T) {
	tests := []struct {
		name string
		goos string
		skip bool
	}{
		{name: "skip-agent", goos: "darwin", skip: true},
		{name: "not macOS", goos: "linux"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newTestEnv(t, "", "")
			env.deps.Doctor.GOOS = tt.goos
			opts := initOptions{Yes: true, SkipConfig: true, SkipToken: true, SkipHook: true, SkipAgent: tt.skip}
			if err := runInit(context.Background(), env.deps, opts, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			for _, p := range []string{agentPlistPath(env.home), updaterPlistPath(env.home)} {
				if fileExists(p) {
					t.Errorf("%s was written", p)
				}
			}
			if len(env.fl.calls) != 0 {
				t.Errorf("launchctl called: %v", env.fl.calls)
			}
		})
	}
}

func TestInitJobFailures(t *testing.T) {
	tests := []struct {
		name string
		// failing is the label whose first failures bootstraps fail.
		failing  string
		failures int

		wantErr          error
		wantAttempts     int
		wantAgentLoaded  bool
		wantUpdater      bool
		wantUpdaterPlist bool
		// wantHint expects the manual command for the failing job.
		wantHint bool
	}{
		{
			name: "the update job fails and the agent stays loaded", failing: launchd.UpdaterLabel, failures: 3,
			wantErr: ErrInitIncomplete, wantAttempts: 3, wantAgentLoaded: true, wantUpdaterPlist: true, wantHint: true,
		},
		{
			name: "without the agent there is no update job", failing: launchd.Label, failures: 3,
			wantErr: ErrInitIncomplete, wantAttempts: 3, wantHint: true,
		},
		{
			name: "a refused agent bootstrap is retried", failing: launchd.Label, failures: 2,
			wantAttempts: 3, wantAgentLoaded: true, wantUpdater: true, wantUpdaterPlist: true,
		},
		{
			name: "a refused update job bootstrap is retried", failing: launchd.UpdaterLabel, failures: 1,
			wantAttempts: 2, wantAgentLoaded: true, wantUpdater: true, wantUpdaterPlist: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newTestEnv(t, "", "")
			failingPlist := filepath.Join(env.home, "Library", "LaunchAgents", tt.failing+".plist")
			attempts := 0
			env.deps.Launchctl = func(ctx context.Context, args ...string) (string, error) {
				if args[0] == "bootstrap" && args[2] == failingPlist {
					attempts++
					if attempts <= tt.failures {
						return "Bootstrap failed: 5", errors.New("exit status 5")
					}
				}
				return env.fl.run(ctx, args...)
			}
			var out bytes.Buffer
			opts := initOptions{Yes: true, SkipConfig: true, SkipToken: true, SkipHook: true}
			err := runInit(context.Background(), env.deps, opts, &out)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v\n%s", err, tt.wantErr, out.String())
			}
			if attempts != tt.wantAttempts {
				t.Errorf("bootstrap attempts = %d, want %d", attempts, tt.wantAttempts)
			}
			if got := env.fl.loaded[launchd.Label]; got != tt.wantAgentLoaded {
				t.Errorf("agent loaded = %v, want %v", got, tt.wantAgentLoaded)
			}
			if got := env.fl.loaded[launchd.UpdaterLabel]; got != tt.wantUpdater {
				t.Errorf("update job loaded = %v, want %v", got, tt.wantUpdater)
			}
			if got := fileExists(updaterPlistPath(env.home)); got != tt.wantUpdaterPlist {
				t.Errorf("update job plist written = %v, want %v", got, tt.wantUpdaterPlist)
			}
			hint := fmt.Sprintf("launchctl bootstrap gui/501 %s", failingPlist)
			if got := strings.Contains(out.String(), hint); got != tt.wantHint {
				t.Errorf("hint %q shown = %v, want %v:\n%s", hint, got, tt.wantHint, out.String())
			}
		})
	}
}

// An upgrade renders the update job plist again from its own values; what init
// wrote must come out of that unchanged.
func TestInitUpdaterPlistSurvivesTheRefresh(t *testing.T) {
	ignoreInstalledBundle(t)
	const optBinary = "/opt/homebrew/opt/ticktack/bin/ticktack"
	tests := []struct {
		name   string
		binary string
		// zdotdir and wantZDotDir name a directory below the test home,
		// except for a relative value, which is passed on as it is.
		zdotdir     string
		relative    bool
		wantZDotDir string
		wantWatch   []string
	}{
		{
			name: "Homebrew install with ZDOTDIR", binary: optBinary,
			zdotdir: "z dot & <more>", wantZDotDir: "z dot & <more>",
			wantWatch: []string{"/opt/homebrew/opt", "/opt/homebrew/Cellar/ticktack"},
		},
		{name: "plain binary without ZDOTDIR", binary: testBinary, wantWatch: []string{testBinary}},
		{
			name: "a relative ZDOTDIR is not pinned", binary: testBinary,
			zdotdir: "dots", relative: true, wantWatch: []string{testBinary},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newTestEnv(t, "", "")
			configHome := filepath.Join(env.home, "my config")
			dataHome := filepath.Join(env.home, "data & more")
			stateHome := filepath.Join(env.home, "state")
			t.Setenv("XDG_CONFIG_HOME", configHome)
			t.Setenv("XDG_DATA_HOME", dataHome)
			t.Setenv("XDG_STATE_HOME", stateHome)
			below := func(dir string) string {
				if dir == "" || tt.relative {
					return dir
				}
				return filepath.Join(env.home, dir)
			}
			env.deps.Doctor.ZDotDir = below(tt.zdotdir)
			env.deps.Binary = func() (string, error) { return tt.binary, nil }
			opts := initOptions{Yes: true, SkipConfig: true, SkipToken: true, SkipHook: true}
			if err := runInit(context.Background(), env.deps, opts, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			plist := updaterPlistPath(env.home)
			written := readFile(t, plist)

			got, err := launchd.ParseUpdaterPlist([]byte(written))
			if err != nil {
				t.Fatal(err)
			}
			logPath, err := paths.LogPath()
			if err != nil {
				t.Fatal(err)
			}
			want := launchd.UpdaterParams{
				Binary:     tt.binary,
				LogPath:    logPath,
				ZDotDir:    below(tt.wantZDotDir),
				ConfigHome: configHome,
				DataHome:   dataHome,
				StateHome:  stateHome,
				WatchPaths: tt.wantWatch,
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("params = %+v, want %+v", got, want)
			}

			if err := refreshInstalled(env.home, env.deps.Doctor.ZDotDir, tt.binary); err != nil {
				t.Fatalf("refresh: %v", err)
			}
			if after := readFile(t, plist); after != written {
				t.Errorf("refresh changed the plist:\n%s\nwas:\n%s", after, written)
			}
		})
	}
}

// The update job refreshes the files again after `init`, which writes only the
// hook of one shell and clears what an earlier refresh reported.
func TestInitForgetsTheLastRefresh(t *testing.T) {
	env := newTestEnv(t, "", "")
	path, err := env.deps.Doctor.RefreshStatePath()
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, "{}", 0o600)
	var out bytes.Buffer
	opts := initOptions{Yes: true, URL: "https://yt.example.com", SkipToken: true}
	if err := runInit(context.Background(), env.deps, opts, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if fileExists(path) {
		t.Errorf("%s is still there", path)
	}
}
