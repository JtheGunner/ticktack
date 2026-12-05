package launchd

import (
	_ "embed"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"text/template"
)

// UpdaterLabel is the launchd label of the update job, which restarts the
// agent after the installed binary changed.
const UpdaterLabel = "dev.ticktack.updater"

// updaterTargetArgument is the position of the ticktack path in the
// ProgramArguments of the update job, after the /bin/sh wrapper.
const updaterTargetArgument = 3

//go:embed dev.ticktack.updater.plist.tmpl
var updaterTemplate string

// UpdaterParams are the values substituted into the update job template.
type UpdaterParams struct {
	// Binary is the absolute path of the ticktack executable the job runs.
	Binary string
	// LogPath is where stdout and stderr of the job are written.
	LogPath string
	// ZDotDir, ConfigHome, DataHome and StateHome are the shell and XDG base
	// directories the job runs with, because launchd does not inherit them
	// from the shell. An empty value is left out of the plist.
	ZDotDir    string
	ConfigHome string
	DataHome   string
	StateHome  string
	// WatchPaths are the paths whose change starts the job (see
	// WatchPathsFor).
	WatchPaths []string
}

// RenderUpdaterPlist renders the update job plist. Values are XML-escaped.
func RenderUpdaterPlist(p UpdaterParams) (string, error) {
	escaped := p
	escaped.WatchPaths = slices.Clone(p.WatchPaths)
	fields := []*string{
		&escaped.Binary, &escaped.LogPath,
		&escaped.ZDotDir, &escaped.ConfigHome, &escaped.DataHome, &escaped.StateHome,
	}
	for i := range escaped.WatchPaths {
		fields = append(fields, &escaped.WatchPaths[i])
	}
	if err := escapeAll(fields); err != nil {
		return "", err
	}
	tmpl, err := template.New("updater").Parse(updaterTemplate)
	if err != nil {
		return "", fmt.Errorf("parse plist template: %w", err)
	}
	var b strings.Builder
	if err := tmpl.Execute(&b, escaped); err != nil {
		return "", fmt.Errorf("render plist template: %w", err)
	}
	return b.String(), nil
}

// UpdaterTarget returns the ticktack executable an update job plist runs, with
// XML escapes resolved.
func UpdaterTarget(plist []byte) (string, error) {
	return programArgument(plist, updaterTargetArgument)
}

// ParseUpdaterPlist reads the values an update job plist was rendered from,
// with XML escapes resolved.
func ParseUpdaterPlist(data []byte) (UpdaterParams, error) {
	job, err := parseJob(data)
	if err != nil {
		return UpdaterParams{}, err
	}
	if len(job.arguments) <= updaterTargetArgument {
		return UpdaterParams{}, ErrNoProgram
	}
	return UpdaterParams{
		Binary:     job.arguments[updaterTargetArgument],
		LogPath:    job.logPath,
		ZDotDir:    job.environment["ZDOTDIR"],
		ConfigHome: job.environment["XDG_CONFIG_HOME"],
		DataHome:   job.environment["XDG_DATA_HOME"],
		StateHome:  job.environment["XDG_STATE_HOME"],
		WatchPaths: job.watchPaths,
	}, nil
}

// WatchPathsFor returns the paths to watch to notice that the binary was
// replaced. A Homebrew opt link (<prefix>/opt/<name>/bin/<file>) is switched
// to a new Cellar directory on upgrade, so the directory holding the link and
// the formula's Cellar directory are watched. Any other binary is watched
// itself.
func WatchPathsFor(binary string) []string {
	sep := string(filepath.Separator)
	parts := strings.Split(filepath.Clean(binary), sep)
	// The last four elements are opt, name, bin and the file. Before them
	// come at least the leading separator and one element of the prefix.
	n := len(parts)
	if !filepath.IsAbs(binary) || n < 6 || parts[n-4] != "opt" || parts[n-2] != "bin" {
		return []string{binary}
	}
	prefix := strings.Join(parts[:n-4], sep)
	return []string{filepath.Join(prefix, "opt"), filepath.Join(prefix, "Cellar", parts[n-3])}
}
