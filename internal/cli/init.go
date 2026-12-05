package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/JtheGunner/ticktack/internal/config"
	"github.com/JtheGunner/ticktack/internal/paths"
	"github.com/JtheGunner/ticktack/internal/render"
	"github.com/JtheGunner/ticktack/internal/shellhook"
	"github.com/JtheGunner/ticktack/internal/token"
	"github.com/JtheGunner/ticktack/launchd"
)

// initOptions are the flags of `ticktack init`.
type initOptions struct {
	Yes        bool
	URL        string
	Shell      string
	SkipConfig bool
	SkipToken  bool
	SkipHook   bool
	SkipAgent  bool
	SkipAlias  bool
}

// initDeps holds everything init touches outside of pure logic.
type initDeps struct {
	Doctor doctorDeps
	// In supplies answers to prompts.
	In *bufio.Reader
	// ReadSecret reads the token without echoing it.
	ReadSecret func() (string, error)
	SetToken   func(secret string) error
	// Launchctl runs launchctl with args and returns its combined output.
	Launchctl func(ctx context.Context, args ...string) (string, error)
	// Sleep waits for d and returns early with an error once ctx is done.
	Sleep func(ctx context.Context, d time.Duration) error
	// Binary returns the absolute path of the running executable in the form
	// that survives upgrades.
	Binary  func() (string, error)
	Getenv  func(key string) string
	LogPath func() (string, error)
	// Render styles the output; the zero value renders plain text.
	Render render.Renderer
}

func newInitCommand() *cobra.Command {
	var opts initOptions
	var printSnippet string
	cmd := &cobra.Command{
		Use:   "init",
		Short: msgInitShort,
		Long:  msgInitLong,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if printSnippet != "" {
				script, err := shellhook.Script(printSnippet)
				if err != nil {
					return err
				}
				_, err = io.WriteString(cmd.OutOrStdout(), script)
				return err
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			deps := defaultInitDeps(ctx, cmd, bufio.NewReader(cmd.InOrStdin()))
			return runInit(ctx, deps, opts, cmd.OutOrStdout())
		},
	}
	f := cmd.Flags()
	f.BoolVarP(&opts.Yes, "yes", "y", false, msgInitYesFlag)
	f.StringVar(&opts.URL, "url", "", msgInitURLFlag)
	f.StringVar(&opts.Shell, "shell", "", msgInitShellFlag)
	f.BoolVar(&opts.SkipConfig, "skip-config", false, msgInitSkipConfigFlag)
	f.BoolVar(&opts.SkipToken, "skip-token", false, msgInitSkipTokenFlag)
	f.BoolVar(&opts.SkipHook, "skip-hook", false, msgInitSkipHookFlag)
	f.BoolVar(&opts.SkipAgent, "skip-agent", false, msgInitSkipAgentFlag)
	f.BoolVar(&opts.SkipAlias, "skip-alias", false, msgInitSkipAliasFlag)
	f.StringVar(&printSnippet, "print-snippet", "", msgInitPrintSnippetFlag)
	return cmd
}

func defaultInitDeps(ctx context.Context, cmd *cobra.Command, in *bufio.Reader) initDeps {
	return initDeps{
		Doctor: defaultDoctorDeps(cmd),
		Render: rendererFor(cmd, cmd.OutOrStdout()),
		In:     in,
		ReadSecret: func() (string, error) {
			fd := int(os.Stdin.Fd())
			if term.IsTerminal(fd) {
				return readTerminalSecret(ctx, fd)
			}
			line, err := in.ReadString('\n')
			if err != nil && !errors.Is(err, io.EOF) {
				return "", err
			}
			return line, nil
		},
		SetToken:  token.Set,
		Launchctl: runLaunchctl,
		Sleep:     sleepContext,
		Binary:    currentBinary,
		Getenv:    os.Getenv,
		LogPath:   paths.LogPath,
	}
}

// readTerminalSecret reads the token from the terminal without echo and gives
// up as soon as ctx is done. A blocked terminal read cannot be interrupted, so
// it keeps running in its own goroutine and its result is dropped; the process
// ends right after the cancellation. term.ReadPassword switches echo off and
// would only switch it on again when it returns, so the saved terminal state is
// restored here, before the caller gives up.
func readTerminalSecret(ctx context.Context, fd int) (string, error) {
	saved, err := term.GetState(fd)
	if err != nil {
		return "", fmt.Errorf("read terminal state: %w", err)
	}
	return readSecretUnlessCancelled(ctx,
		func() ([]byte, error) { return term.ReadPassword(fd) },
		func() { _ = term.Restore(fd, saved) })
}

// readSecretUnlessCancelled runs read and returns its result, or ctx.Err() as
// soon as ctx is done, after calling restore. A cancelled read never yields
// input.
func readSecretUnlessCancelled(ctx context.Context, read func() ([]byte, error), restore func()) (string, error) {
	type result struct {
		secret []byte
		err    error
	}
	done := make(chan result, 1)
	go func() {
		secret, err := read()
		done <- result{secret, err}
	}()
	select {
	case <-ctx.Done():
		restore()
		return "", ctx.Err()
	case res := <-done:
		return string(res.secret), res.err
	}
}

func runLaunchctl(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "launchctl", args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// initRun carries the state shared by the init steps.
type initRun struct {
	deps     initDeps
	opts     initOptions
	out      io.Writer
	sections int
	// failed is set once any step reported a failure.
	failed bool
}

// step prints a step header as a heading, separated from the previous step by
// a blank line.
func (r *initRun) step(format string, args ...any) {
	if r.sections > 0 {
		_, _ = fmt.Fprintln(r.out)
	}
	r.sections++
	_, _ = fmt.Fprintln(r.out, r.deps.Render.Heading(fmt.Sprintf(format, args...)))
}

// say prints one result line behind the gutter symbol of status.
func (r *initRun) say(status render.Status, format string, args ...any) {
	if status == render.StatusFail {
		r.failed = true
	}
	_, _ = fmt.Fprintln(r.out, r.deps.Render.Gutter(status, fmt.Sprintf(format, args...)))
}

// confirm asks a [Y/n] question. --yes accepts; end of input declines.
func (r *initRun) confirm(question string) bool {
	if r.opts.Yes {
		return true
	}
	_, _ = fmt.Fprintf(r.out, msgInitConfirmSuffix, question)
	line, err := r.deps.In.ReadString('\n')
	answer := strings.ToLower(strings.TrimSpace(line))
	if err != nil && answer == "" {
		_, _ = fmt.Fprintln(r.out)
		return false
	}
	return answer == "" || answer == "y" || answer == "yes"
}

// runInit performs the four setup steps. Step failures are reported and do
// not stop the remaining steps; they make the command return
// ErrInitIncomplete, so the exit code is non-zero. A cancelled ctx (SIGINT,
// SIGTERM) ends the run after the step in progress with the cancellation as
// the error, so the exit code is 130 and never 0; the cancellation wins over a
// failed step, and an answer cut short by it is never taken as input or
// consent.
func runInit(ctx context.Context, deps initDeps, opts initOptions, out io.Writer) error {
	r := &initRun{deps: deps, opts: opts, out: out}
	steps := []func(){
		func() { r.configStep(ctx) },
		func() { r.tokenStep(ctx) },
		r.hookStep,
		func() { r.agentStep(ctx) },
	}
	for _, step := range steps {
		if err := ctx.Err(); err != nil {
			return err
		}
		step()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(out)
	if r.failed {
		r.say(render.StatusWarn, "%s", msgInitFinishedWithFailures)
		return ErrInitIncomplete
	}
	r.say(render.StatusOK, "%s", msgInitFinished)
	return nil
}

func (r *initRun) configStep(ctx context.Context) {
	path, err := r.deps.Doctor.ConfigPath()
	if err != nil {
		r.step("%s", msgInitConfigIntroNoPath)
		r.say(render.StatusFail, msgInitConfigFailed, SanitizeForTerminal(err.Error()))
		return
	}
	r.step(msgInitConfigIntro, SanitizeForTerminal(path))
	if r.opts.SkipConfig {
		r.say(render.StatusSkip, "%s", msgInitSkipped)
		return
	}
	if fileExists(path) {
		r.say(render.StatusOK, msgInitConfigKept, SanitizeForTerminal(path))
		return
	}
	if !r.confirm(msgInitConfirm) {
		r.say(render.StatusSkip, "%s", msgInitSkipped)
		return
	}
	address := strings.TrimSpace(r.opts.URL)
	if address == "" && !r.opts.Yes {
		_, _ = fmt.Fprint(r.out, msgInitConfigURL)
		line, _ := r.deps.In.ReadString('\n')
		if ctx.Err() != nil {
			// A read cut short by the cancellation is not an empty answer.
			_, _ = fmt.Fprintln(r.out)
			return
		}
		address = strings.TrimSpace(line)
	}
	if address != "" {
		if u, err := url.Parse(address); err != nil || u.Scheme == "" || u.Host == "" {
			r.say(render.StatusFail, msgInitConfigBadURL, SanitizeForTerminal(address))
			return
		}
		// Same rule as the loader: a config it rejects must not be written.
		if err := config.CheckYouTrackURL(address); err != nil {
			r.say(render.StatusFail, msgInitConfigNoHTTPS, SanitizeForTerminal(err.Error()))
			return
		}
	}
	if err := writeNewConfig(path, config.DefaultTOML(address)); err != nil {
		r.say(render.StatusFail, msgInitConfigFailed, SanitizeForTerminal(err.Error()))
		return
	}
	r.say(render.StatusOK, msgInitConfigWritten, SanitizeForTerminal(path))
}

// writeNewConfig creates the config file with mode 0600 and never overwrites.
func writeNewConfig(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create config file: %w", err)
	}
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		return fmt.Errorf("write config file: %w", err)
	}
	return f.Close()
}

func (r *initRun) tokenStep(ctx context.Context) {
	r.step("%s", msgInitTokenIntro)
	if r.opts.SkipToken {
		r.say(render.StatusSkip, "%s", msgInitSkipped)
		return
	}
	if !r.confirm(msgInitConfirm) {
		r.say(render.StatusSkip, "%s", msgInitSkipped)
		return
	}
	_, _ = fmt.Fprint(r.out, msgInitTokenPrompt)
	secret, err := r.deps.ReadSecret()
	_, _ = fmt.Fprintln(r.out)
	if ctx.Err() != nil {
		// Cancelled while reading: whatever was typed is dropped, not stored.
		return
	}
	secret = strings.TrimSpace(secret)
	if err != nil {
		// The reader error carries no input; the token is never formatted.
		r.say(render.StatusFail, msgInitTokenFailed, SanitizeForTerminal(err.Error()))
		return
	}
	if secret == "" {
		r.say(render.StatusSkip, "%s", msgInitTokenSkipped)
		return
	}
	if err := r.deps.SetToken(secret); err != nil {
		r.say(render.StatusFail, msgInitTokenFailed, SanitizeForTerminal(err.Error()))
		return
	}
	r.say(render.StatusOK, "%s", msgInitTokenStored)
	if r.confirm(msgInitTokenValidate) {
		res := checkToken(ctx, r.deps.Doctor)
		r.failed = r.failed || res.Status == statusFail
		printResult(r.out, r.deps.Render, res)
	}
}

func (r *initRun) hookStep() {
	shell := r.opts.Shell
	if shell == "" {
		shell = filepath.Base(r.deps.Getenv("SHELL"))
	}
	script, err := shellhook.Script(shell)
	if err != nil {
		r.step("%s", msgInitHookIntroNoPath)
		r.say(render.StatusFail, msgInitHookUnsupported, SanitizeForTerminal(shell))
		return
	}
	rc, err := rcFileFor(r.deps.Doctor.Home, r.deps.Doctor.GOOS, shell, r.deps.Doctor.ZDotDir)
	if err != nil {
		r.say(render.StatusFail, msgInitHookFailed, SanitizeForTerminal(err.Error()))
		return
	}
	r.step(msgInitHookIntro, SanitizeForTerminal(rc))
	r.say(render.StatusInfo, "%s", msgInitAliasExplain)
	if r.opts.SkipHook || !r.confirm(msgInitConfirm) {
		r.say(render.StatusSkip, "%s", msgInitSkipped)
		return
	}
	alias, err := planAlias(r.opts.SkipAlias, shell, rc, r.deps.Doctor.LookPath)
	if err != nil {
		r.say(render.StatusFail, msgInitHookFailed, SanitizeForTerminal(err.Error()))
		return
	}
	changed, err := upsertHook(rc, alias.withAlias(script))
	if err != nil {
		r.say(render.StatusFail, msgInitHookFailed, SanitizeForTerminal(err.Error()))
		return
	}
	if changed {
		r.say(render.StatusOK, msgInitHookWritten, SanitizeForTerminal(rc))
	} else {
		r.say(render.StatusOK, msgInitHookUnchanged, SanitizeForTerminal(rc))
	}
	r.sayAlias(alias)
}

// sayAlias reports what the hook step decided about the tt alias.
func (r *initRun) sayAlias(p aliasPlan) {
	switch {
	case p.Skipped:
		r.say(render.StatusSkip, "%s", msgInitAliasSkipped)
	case p.Conflict != "":
		r.say(render.StatusInfo, msgInitAliasConflict, SanitizeForTerminal(p.Conflict))
	default:
		r.say(render.StatusOK, "%s", msgInitAliasSet)
	}
}

// upsertHook writes the managed block and reports whether the file changed.
func upsertHook(rc, script string) (bool, error) {
	existing, err := os.ReadFile(rc)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("read %s: %w", rc, err)
	}
	updated, err := upsertManagedBlock(string(existing), renderManagedBlock(script))
	if err != nil {
		return false, fmt.Errorf("%s: %w", rc, err)
	}
	if updated == string(existing) {
		return false, nil
	}
	if err := writeFileAtomic(rc, []byte(updated), 0o644); err != nil {
		return false, fmt.Errorf("%s: %w", rc, err)
	}
	return true, nil
}

func (r *initRun) agentStep(ctx context.Context) {
	plist := agentPlistPath(r.deps.Doctor.Home)
	updater := updaterPlistPath(r.deps.Doctor.Home)
	r.step(msgInitAgentIntro, SanitizeForTerminal(plist))
	r.say(render.StatusInfo, msgInitUpdaterExplain, SanitizeForTerminal(updater))
	if r.opts.SkipAgent {
		r.say(render.StatusSkip, "%s", msgInitSkipped)
		return
	}
	if r.deps.Doctor.GOOS != "darwin" {
		r.say(render.StatusSkip, "%s", msgInitAgentNotMac)
		return
	}
	if !r.confirm(msgInitConfirm) {
		r.say(render.StatusSkip, "%s", msgInitSkipped)
		return
	}
	uid := r.deps.Doctor.UID
	// Before the update job is loaded, so that it refreshes everything again.
	if err := forgetRefresh(r.deps.Doctor.RefreshStatePath); err != nil {
		r.say(render.StatusFail, msgInitRefreshRecordKept, SanitizeForTerminal(err.Error()))
	}
	params, err := r.installAgent(ctx, plist, uid)
	if err != nil {
		r.sayJobFailed(msgInitAgentFailed, err, uid, plist)
		return
	}
	// The update job runs `agent restart` as soon as it is loaded, so it comes
	// after the agent.
	if err := r.installUpdater(ctx, updater, uid, params); err != nil {
		r.sayJobFailed(msgInitUpdaterFailed, err, uid, updater)
	}
}

// forgetRefresh removes the record of the last refresh.
func forgetRefresh(statePath func() (string, error)) error {
	path, err := statePath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// sayJobFailed reports a job that could not be installed and how to load it by
// hand.
func (r *initRun) sayJobFailed(failedMsg string, err error, uid int, plist string) {
	r.say(render.StatusFail, failedMsg, SanitizeForTerminal(err.Error()))
	r.say(render.StatusInfo, msgInitAgentHint, uid, SanitizeForTerminal(plist))
}

// xdgBaseOf returns the absolute XDG base directory behind a ticktack file.
// Every such file lives at <base>/ticktack/<file>.
func xdgBaseOf(file func() (string, error)) (string, error) {
	path, err := file()
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", path, err)
	}
	return filepath.Dir(filepath.Dir(abs)), nil
}

// ensureOwnerOnlyFile creates path with mode 0600 when it is missing and
// leaves the content of an existing file alone.
func ensureOwnerOnlyFile(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

// installAgent writes and loads the agent and returns the values its plist was
// rendered from.
func (r *initRun) installAgent(ctx context.Context, plist string, uid int) (launchd.Params, error) {
	var params launchd.Params
	binary, err := r.deps.Binary()
	if err != nil {
		return params, err
	}
	logPath, err := r.deps.LogPath()
	if err != nil {
		return params, err
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return params, fmt.Errorf("create log directory: %w", err)
	}
	// launchd creates a missing StandardOutPath file with mode 0644. Creating
	// it first keeps the log owner-only; launchd appends to an existing file.
	if err := ensureOwnerOnlyFile(logPath); err != nil {
		return params, fmt.Errorf("create log file: %w", err)
	}
	params = launchd.Params{Binary: binary, LogPath: logPath}
	// launchd does not inherit the shell environment. Pinning the XDG base
	// directories this run resolved keeps the agent on the same config file,
	// database and pause flag as the CLI.
	if params.DataHome, err = xdgBaseOf(r.deps.Doctor.DBPath); err != nil {
		return params, err
	}
	if params.StateHome, err = xdgBaseOf(r.deps.LogPath); err != nil {
		return params, err
	}
	// The config step already reported an unresolvable config path. The agent
	// runs its presence sampling without a config file, so that alone does not
	// stop the installation; the plist then names no config directory.
	if configHome, err := xdgBaseOf(r.deps.Doctor.ConfigPath); err == nil {
		params.ConfigHome = configHome
	}
	rendered, err := launchd.RenderAgentPlist(params)
	if err != nil {
		return params, err
	}
	return params, r.installJob(ctx, uid, launchdJob{
		label: launchd.Label, plist: plist, content: rendered, loadedMsg: msgInitAgentLoaded,
	})
}

// installUpdater writes and loads the update job, which runs the binary of the
// agent with the same log file and directories.
func (r *initRun) installUpdater(ctx context.Context, plist string, uid int, agent launchd.Params) error {
	params := launchd.UpdaterParams{
		Binary:     agent.Binary,
		LogPath:    agent.LogPath,
		ConfigHome: agent.ConfigHome,
		DataHome:   agent.DataHome,
		StateHome:  agent.StateHome,
		WatchPaths: launchd.WatchPathsFor(agent.Binary),
	}
	// The job refreshes the zsh hook, so it needs the ZDOTDIR the hook step
	// honours: an absolute one.
	if zdotdir := r.deps.Doctor.ZDotDir; filepath.IsAbs(zdotdir) {
		params.ZDotDir = zdotdir
	}
	rendered, err := launchd.RenderUpdaterPlist(params)
	if err != nil {
		return err
	}
	return r.installJob(ctx, uid, launchdJob{
		label: launchd.UpdaterLabel, plist: plist, content: rendered, loadedMsg: msgInitUpdaterLoaded,
	})
}

// launchdJob is a job definition `init` installs.
type launchdJob struct {
	label     string
	plist     string
	content   string
	loadedMsg string
}

// installJob writes the plist of job unless it is up to date and (re)loads it.
func (r *initRun) installJob(ctx context.Context, uid int, job launchdJob) error {
	existing, readErr := os.ReadFile(job.plist)
	if readErr == nil && string(existing) == job.content {
		r.say(render.StatusOK, msgInitAgentKept, SanitizeForTerminal(job.plist))
	} else {
		if err := writeFileAtomic(job.plist, []byte(job.content), 0o644); err != nil {
			return err
		}
		r.say(render.StatusOK, msgInitAgentWritten, SanitizeForTerminal(job.plist))
	}

	// A job in an unknown state is not booted out; the bootstrap then reports
	// what is wrong.
	if loaded, err := serviceIsLoaded(ctx, r.deps.Launchctl, uid, job.label); err == nil && loaded {
		if err := bootoutJob(ctx, r.deps.Launchctl, uid, job.label); err != nil {
			return err
		}
	}
	if err := bootstrapJob(ctx, r.deps.Launchctl, r.deps.Sleep, uid, job.plist); err != nil {
		return err
	}
	r.say(render.StatusOK, "%s", job.loadedMsg)
	return nil
}
