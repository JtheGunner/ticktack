// Package launchd renders and reads the launchd job definitions of the presence
// agent and of the update job. Installing the rendered files is the job of
// "ticktack init", not this package.
package launchd

import (
	"bytes"
	_ "embed"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/template"
)

// Label is the launchd job label.
const Label = "dev.ticktack.agent"

//go:embed dev.ticktack.agent.plist.tmpl
var agentTemplate string

// Params are the values substituted into the plist template.
type Params struct {
	// Binary is the absolute path of the ticktack executable. It should be a
	// path that survives upgrades, not a versioned install directory.
	Binary string
	// ExtraArgs are the arguments after "agent".
	ExtraArgs []string
	// LogPath is where stdout and stderr of the agent are written.
	LogPath string
	// ConfigHome, DataHome and StateHome are the XDG base directories the
	// agent runs with. launchd does not inherit the environment of the shell,
	// so they are pinned to keep the agent on the same config file, database
	// and pause flag as the CLI. An empty value is left out of the plist; the
	// agent then falls back to the default below the home directory.
	ConfigHome string
	DataHome   string
	StateHome  string
}

// RenderAgentPlist renders the agent plist. Values are XML-escaped.
func RenderAgentPlist(p Params) (string, error) {
	escaped := p
	escaped.ExtraArgs = slices.Clone(p.ExtraArgs)
	fields := []*string{
		&escaped.Binary, &escaped.LogPath,
		&escaped.ConfigHome, &escaped.DataHome, &escaped.StateHome,
	}
	for i := range escaped.ExtraArgs {
		fields = append(fields, &escaped.ExtraArgs[i])
	}
	if err := escapeAll(fields); err != nil {
		return "", err
	}
	tmpl, err := template.New("agent").Parse(agentTemplate)
	if err != nil {
		return "", fmt.Errorf("parse plist template: %w", err)
	}
	var b strings.Builder
	if err := tmpl.Execute(&b, escaped); err != nil {
		return "", fmt.Errorf("render plist template: %w", err)
	}
	return b.String(), nil
}

// escapeAll XML-escapes every value in place.
func escapeAll(values []*string) error {
	for _, value := range values {
		escaped, err := escapeXML(*value)
		if err != nil {
			return err
		}
		*value = escaped
	}
	return nil
}

func escapeXML(s string) (string, error) {
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return "", fmt.Errorf("escape %q: %w", s, err)
	}
	return b.String(), nil
}

// ErrNoProgram reports a plist without a program to run.
var ErrNoProgram = errors.New("plist names no program")

// ProgramPath returns the program a launchd plist runs: the first entry of
// its ProgramArguments array, with XML escapes resolved.
func ProgramPath(plist []byte) (string, error) {
	return programArgument(plist, 0)
}

// programArgument returns the entry at index of the ProgramArguments array of
// a plist. A missing or empty entry is ErrNoProgram.
func programArgument(plist []byte, index int) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(plist))
	afterKey, inArguments := false, false
	position := 0
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return "", ErrNoProgram
		}
		if err != nil {
			return "", fmt.Errorf("parse plist: %w", err)
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch {
			case el.Name.Local == "key":
				var key string
				if err := dec.DecodeElement(&key, &el); err != nil {
					return "", fmt.Errorf("parse plist: %w", err)
				}
				afterKey = strings.TrimSpace(key) == "ProgramArguments"
			case el.Name.Local == "array" && afterKey:
				inArguments = true
			case el.Name.Local == "string" && inArguments:
				var argument string
				if err := dec.DecodeElement(&argument, &el); err != nil {
					return "", fmt.Errorf("parse plist: %w", err)
				}
				if position < index {
					position++
					continue
				}
				if argument = strings.TrimSpace(argument); argument == "" {
					return "", ErrNoProgram
				}
				return argument, nil
			default:
				afterKey = false
			}
		case xml.EndElement:
			if inArguments && el.Name.Local == "array" {
				return "", ErrNoProgram
			}
		}
	}
}

// ParseAgentPlist reads the values an agent plist was rendered from, with XML
// escapes resolved. A plist that does not run "<binary> agent" or names no log
// file is an error, because rendering it again would change what it does.
func ParseAgentPlist(data []byte) (Params, error) {
	job, err := parseJob(data)
	if err != nil {
		return Params{}, err
	}
	if len(job.arguments) < 2 || job.arguments[1] != "agent" {
		return Params{}, errors.New("plist does not run the agent")
	}
	return Params{
		Binary: job.arguments[0],
		// Without further arguments this stays nil, as in the rendered Params.
		ExtraArgs:  append([]string(nil), job.arguments[2:]...),
		LogPath:    job.logPath,
		ConfigHome: job.environment["XDG_CONFIG_HOME"],
		DataHome:   job.environment["XDG_DATA_HOME"],
		StateHome:  job.environment["XDG_STATE_HOME"],
	}, nil
}

// LostSettings names what replacing the plist original with rendered would
// drop: top-level keys and environment variables that rendered lacks, and a
// StandardErrorPath of another value.
func LostSettings(original, rendered []byte) ([]string, error) {
	before, err := topDictionary(original)
	if err != nil {
		return nil, fmt.Errorf("parse plist: %w", err)
	}
	after, err := topDictionary(rendered)
	if err != nil {
		return nil, fmt.Errorf("parse rendered plist: %w", err)
	}
	var lost []string
	for key, value := range before {
		replacement, kept := after[key]
		if !kept || (key == "StandardErrorPath" && value != replacement) {
			lost = append(lost, key)
		}
	}
	environment, _ := before["EnvironmentVariables"].(map[string]any)
	renderedEnvironment, _ := after["EnvironmentVariables"].(map[string]any)
	for name := range environment {
		if _, kept := renderedEnvironment[name]; !kept {
			lost = append(lost, name)
		}
	}
	slices.Sort(lost)
	return lost, nil
}

// job is the part of a launchd job definition the rendered plists vary in.
type job struct {
	arguments   []string
	environment map[string]string
	logPath     string
	watchPaths  []string
}

// parseJob reads a job definition. The program and the log file are required.
func parseJob(data []byte) (job, error) {
	entries, err := topDictionary(data)
	if err != nil {
		return job{}, fmt.Errorf("parse plist: %w", err)
	}
	parsed := job{environment: map[string]string{}}
	parsed.arguments, _ = entries["ProgramArguments"].([]string)
	if len(parsed.arguments) == 0 || parsed.arguments[0] == "" {
		return job{}, ErrNoProgram
	}
	if parsed.logPath, _ = entries["StandardOutPath"].(string); parsed.logPath == "" {
		return job{}, errors.New("plist names no log file")
	}
	environment, _ := entries["EnvironmentVariables"].(map[string]any)
	for key, value := range environment {
		parsed.environment[key], _ = value.(string)
	}
	parsed.watchPaths, _ = entries["WatchPaths"].([]string)
	return parsed, nil
}

// topDictionary returns the entries of the outermost dictionary of a plist.
func topDictionary(data []byte) (map[string]any, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil, errors.New("no dictionary")
		}
		if err != nil {
			return nil, err
		}
		if el, ok := tok.(xml.StartElement); ok && el.Name.Local == "dict" {
			return dictionary(dec)
		}
	}
}

// dictionary reads the entries of a <dict> whose start tag was just read.
// Strings, dictionaries and arrays of strings are kept; every other key has a
// nil value.
func dictionary(dec *xml.Decoder) (map[string]any, error) {
	entries := map[string]any{}
	key := ""
	for {
		el, ok, err := nextChild(dec)
		if err != nil || !ok {
			return entries, err
		}
		switch el.Name.Local {
		case "key":
			err = dec.DecodeElement(&key, &el)
		case "string":
			var value string
			err = dec.DecodeElement(&value, &el)
			entries[key] = value
		case "dict":
			entries[key], err = dictionary(dec)
		case "array":
			entries[key], err = stringArray(dec)
		default:
			entries[key] = nil
			err = dec.Skip()
		}
		if err != nil {
			return nil, err
		}
	}
}

// stringArray reads an <array> of strings whose start tag was just read.
func stringArray(dec *xml.Decoder) ([]string, error) {
	var values []string
	for {
		el, ok, err := nextChild(dec)
		if err != nil || !ok {
			return values, err
		}
		if el.Name.Local != "string" {
			return nil, fmt.Errorf("array holds a <%s>, want only strings", el.Name.Local)
		}
		var value string
		if err := dec.DecodeElement(&value, &el); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
}

// nextChild returns the next child element of the element being read, and false
// once that element ends.
func nextChild(dec *xml.Decoder) (xml.StartElement, bool, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return xml.StartElement{}, false, err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			return el, true, nil
		case xml.EndElement:
			return xml.StartElement{}, false, nil
		}
	}
}
