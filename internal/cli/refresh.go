package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/JtheGunner/ticktack/internal/shellhook"
	"github.com/JtheGunner/ticktack/launchd"
)

// refreshForAgent refreshes the installed files for the binary the agent plist
// runs, so that a restart started by hand from another build does not point the
// update job at that build.
func refreshForAgent(home, zdotdir string) error {
	plist := agentPlistPath(home)
	data, err := os.ReadFile(plist)
	if err != nil {
		return fmt.Errorf("read %s: %w", plist, err)
	}
	binary, err := launchd.ProgramPath(data)
	if err != nil {
		return fmt.Errorf("%s: %w", plist, err)
	}
	return refreshInstalled(home, zdotdir, binary)
}

// refreshInstalled brings the installed shell hook and launchd plists up to
// date with this version. Only what is already installed is rewritten. The
// update job is not reloaded: it may be the job running this. Every file is
// tried; the errors are joined.
func refreshInstalled(home, zdotdir, binary string) error {
	hookErr := refreshHooks(home, zdotdir)
	_, agentErr := refreshAgentPlist(agentPlistPath(home))
	updaterErr := refreshUpdaterPlist(updaterPlistPath(home), binary)
	return errors.Join(hookErr, agentErr, updaterErr)
}

// rcHook is one startup file with a managed block.
type rcHook struct {
	path    string
	shell   string
	content string
	info    os.FileInfo
}

// refreshHooks rewrites the managed block of every startup file that has one.
// A block keeps the tt alias when it has it and does not gain it otherwise.
func refreshHooks(home, zdotdir string) error {
	var hooks []rcHook
	var errs []error
	for _, path := range rcFileCandidates(home, zdotdir) {
		hook, found, err := readHook(path)
		if err != nil {
			errs = append(errs, err)
		}
		if found {
			hooks = append(hooks, hook)
		}
	}
	for _, hook := range hooks {
		if sharedWithOtherShell(hook, hooks) {
			errs = append(errs, fmt.Errorf("%s: %s", hook.path, msgRefreshSharedFile))
			continue
		}
		if err := rewriteHook(hook); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// readHook reads a startup file and reports whether it holds a managed block
// that can be rewritten.
func readHook(path string) (rcHook, bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return rcHook{}, false, nil
	}
	if err != nil {
		return rcHook{}, false, fmt.Errorf("read %s: %w", path, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return rcHook{}, false, fmt.Errorf("read %s: %w", path, err)
	}
	content := string(data)
	if !strings.Contains(content, rcBlockBegin) {
		return rcHook{}, false, nil
	}
	if err := checkMarkers(content); err != nil {
		return rcHook{}, false, fmt.Errorf("%s: %w", path, err)
	}
	return rcHook{path: path, shell: shellOfRCFile(path), content: content, info: info}, true, nil
}

// checkMarkers makes sure replacing the managed block cannot reach text of the
// user: there is one begin and one end marker, in this order, each on a line of
// its own. Rewriting without being asked needs more certainty than `init`.
func checkMarkers(content string) error {
	begin := strings.Index(content, rcBlockBegin)
	end := strings.Index(content, rcBlockEnd)
	if end < 0 {
		return errors.New(msgRCBlockNoEndMarker)
	}
	if strings.Count(content, rcBlockBegin) != 1 || strings.Count(content, rcBlockEnd) != 1 ||
		end < begin || !onOwnLine(content, begin, rcBlockBegin) || !onOwnLine(content, end, rcBlockEnd) {
		return errors.New(msgRefreshAmbiguousMarkers)
	}
	return nil
}

// onOwnLine reports whether the marker at index at has nothing but indentation
// before it and nothing after it on its line.
func onOwnLine(content string, at int, marker string) bool {
	before := content[strings.LastIndexByte(content[:at], '\n')+1 : at]
	after := content[at+len(marker):]
	return strings.Trim(before, " \t") == "" && (after == "" || after[0] == '\n')
}

// shellOfRCFile names the shell that reads the startup file, which is one of
// rcFileCandidates.
func shellOfRCFile(path string) string {
	switch filepath.Base(path) {
	case ".zshrc":
		return "zsh"
	case "config.fish":
		return "fish"
	}
	return "bash"
}

// sharedWithOtherShell reports whether another shell reads the same file under
// its own name, for example through a symlink.
func sharedWithOtherShell(hook rcHook, hooks []rcHook) bool {
	for _, other := range hooks {
		if other.shell != hook.shell && os.SameFile(hook.info, other.info) {
			return true
		}
	}
	return false
}

func rewriteHook(hook rcHook) error {
	script, err := shellhook.Script(hook.shell)
	if err != nil {
		return err
	}
	var alias aliasPlan
	if blockHasAlias(hook.content) {
		if alias.Line, err = shellhook.AliasLine(hook.shell); err != nil {
			return err
		}
	}
	_, err = upsertHook(hook.path, alias.withAlias(script))
	return err
}

// refreshSameFile decides whether an opt bin link and the app bundle next to
// it are one file. It is a variable so that tests do not depend on a ticktack
// that is installed on the machine that runs them.
var refreshSameFile = sameFile

// refreshAgentPlist renders an installed agent plist again from its own values
// and reports whether the file changed. A program that is the opt bin link of
// an app bundle moves to the executable inside the bundle, which is what macOS
// keeps the permissions for.
func refreshAgentPlist(path string) (changed bool, err error) {
	return rerenderPlist(path, func(data []byte) (string, error) {
		params, err := launchd.ParseAgentPlist(data)
		if err != nil {
			return "", err
		}
		params.Binary = bundleProgram(params.Binary, refreshSameFile)
		return launchd.RenderAgentPlist(params)
	})
}

// refreshUpdaterPlist renders an installed update job plist again, for binary
// and with the directories it already names.
func refreshUpdaterPlist(path, binary string) error {
	_, err := rerenderPlist(path, func(data []byte) (string, error) {
		params, err := launchd.ParseUpdaterPlist(data)
		if err != nil {
			return "", err
		}
		params.Binary = bundleProgram(binary, refreshSameFile)
		params.WatchPaths = launchd.WatchPathsFor(params.Binary)
		return launchd.RenderUpdaterPlist(params)
	})
	return err
}

// rerenderPlist replaces the plist at path with what render makes of it. A
// missing file stays missing, and a file holding settings the result would drop
// is left as it is.
func rerenderPlist(path string, render func([]byte) (string, error)) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", path, err)
	}
	rendered, err := render(data)
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	if rendered == string(data) {
		return false, nil
	}
	lost, err := launchd.LostSettings(data, []byte(rendered))
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	if len(lost) > 0 {
		return false, fmt.Errorf(msgRefreshPlistEdited, path, SanitizeForTerminal(strings.Join(lost, ", ")))
	}
	if err := writeFileAtomic(path, []byte(rendered), 0o644); err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	return true, nil
}
