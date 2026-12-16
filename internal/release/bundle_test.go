package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// runBundleScript runs scripts/bundle-app.sh in a temporary directory on a
// copy of the test binary and returns that directory, the bundle and the
// result. An empty identity leaves CODESIGN_IDENTITY unset.
func runBundleScript(t *testing.T, identity, snapshot string) (dir, bundle, output string, err error) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("codesign exists on macOS only")
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "bundle-app.sh"))
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	bundle = filepath.Join(dir, "ticktack.app")
	executable := filepath.Join(bundle, "Contents", "MacOS", "ticktack")
	if err := os.MkdirAll(filepath.Dir(executable), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, program, 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(script, executable, "1.2.3", "arm64", snapshot)
	cmd.Dir = dir
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "CODESIGN_IDENTITY=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	if identity != "" {
		cmd.Env = append(cmd.Env, "CODESIGN_IDENTITY="+identity)
	}
	out, err := cmd.CombinedOutput()
	return dir, bundle, string(out), err
}

func TestBundleScriptSignsASnapshotAdHoc(t *testing.T) {
	dir, bundle, output, err := runBundleScript(t, "", "true")
	if err != nil {
		t.Fatalf("script: %v\n%s", err, output)
	}
	if out, err := exec.Command("codesign", "--verify", "--strict", bundle).CombinedOutput(); err != nil {
		t.Errorf("verify: %v\n%s", err, out)
	}
	for key, want := range map[string]string{
		"CFBundleIdentifier":         "li.wuermli.ticktack",
		"CFBundleExecutable":         "ticktack",
		"CFBundleShortVersionString": "1.2.3",
		"LSUIElement":                "true",
	} {
		out, err := exec.Command("plutil", "-extract", key, "raw",
			filepath.Join(bundle, "Contents", "Info.plist")).Output()
		if got := strings.TrimSpace(string(out)); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", key, got, err, want)
		}
	}
	// The permissions follow the identifier of the signature.
	out, err := exec.Command("codesign", "--display", "--verbose", bundle).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Identifier=li.wuermli.ticktack\n") {
		t.Errorf("signature = %v\n%s\nwant Identifier=li.wuermli.ticktack", err, out)
	}
	// The archive takes these two files from here.
	for _, name := range []string{"Info.plist", "CodeResources"} {
		if _, err := os.Stat(filepath.Join(dir, "dist", "bundle_arm64", name)); err != nil {
			t.Error(err)
		}
	}
}

func TestBundleScriptRefusesAReleaseWithoutTheCertificate(t *testing.T) {
	tests := []struct {
		name     string
		identity string
		want     string
	}{
		{name: "no identity", want: "CODESIGN_IDENTITY is not set"},
		{name: "another signature", identity: "-", want: "not signed with the release certificate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, output, err := runBundleScript(t, tt.identity, "false")
			if err == nil || !strings.Contains(output, tt.want) {
				t.Errorf("err = %v, output:\n%s\nwant a failure saying %q", err, output, tt.want)
			}
		})
	}
}
