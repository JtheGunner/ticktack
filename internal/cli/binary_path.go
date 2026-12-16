package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// currentBinary returns the path of the running executable in the form that
// survives upgrades (see stableBinaryPath).
func currentBinary() (string, error) {
	invoked, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(invoked)
	if err != nil {
		return "", fmt.Errorf("resolve executable symlinks: %w", err)
	}
	return stableBinaryPath(invoked, resolved, sameFile), nil
}

// stableBinaryPath picks the path of the running binary that keeps working
// after an upgrade. invoked is the path the binary was started through,
// resolved the same path with every symlink followed.
//
// Homebrew installs each version into its own Cellar directory, so a binary
// there maps to the formula's opt link, provided sameFile confirms the link
// currently leads to this binary. Otherwise the invoked path wins over the
// resolved one: a symlink the user started the binary through is more likely
// to follow an upgrade than its target.
func stableBinaryPath(invoked, resolved string, sameFile func(a, b string) bool) string {
	for _, candidate := range []string{invoked, resolved} {
		if link, ok := homebrewOptLink(candidate); ok && sameFile(link, resolved) {
			return link
		}
	}
	return invoked
}

// homebrewOptLink maps a file in a formula's Cellar directory to the same file
// below the formula's opt link. It knows <version>/bin/<file> and
// <version>/<name>.app/Contents/MacOS/<file> and reports false for any other
// path.
func homebrewOptLink(path string) (string, bool) {
	if !filepath.IsAbs(path) {
		return "", false
	}
	sep := string(filepath.Separator)
	parts := strings.Split(filepath.Clean(path), sep)
	n := len(parts)
	// inside counts the elements below the version directory.
	inside := 2
	if n >= 4 && strings.HasSuffix(parts[n-4], ".app") && parts[n-3] == "Contents" && parts[n-2] == "MacOS" {
		inside = 4
	} else if n < 2 || parts[n-2] != "bin" {
		return "", false
	}
	// Before those come Cellar, the formula name and the version.
	cellar := n - inside - 3
	if cellar < 0 || parts[cellar] != "Cellar" {
		return "", false
	}
	prefix := strings.Join(parts[:cellar], sep)
	below := filepath.Join(parts[n-inside:]...)
	return filepath.Join(prefix+sep, "opt", parts[cellar+1], below), true
}

// bundleProgram returns the executable inside the app bundle for a program
// that is the opt bin link of a Homebrew formula shipping that bundle. Any
// other program is returned unchanged.
func bundleProgram(program string, sameFile func(a, b string) bool) string {
	bin := filepath.Dir(program)
	formula := filepath.Dir(bin)
	if !filepath.IsAbs(program) || filepath.Base(bin) != "bin" || filepath.Base(filepath.Dir(formula)) != "opt" {
		return program
	}
	name := filepath.Base(program)
	bundled := filepath.Join(formula, name+".app", "Contents", "MacOS", name)
	if !sameFile(bundled, program) {
		return program
	}
	return bundled
}

// sameFile reports whether both paths exist and lead to the same file once
// symlinks are followed.
func sameFile(a, b string) bool {
	infoA, err := os.Stat(a)
	if err != nil {
		return false
	}
	infoB, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(infoA, infoB)
}
