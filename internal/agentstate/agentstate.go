// Package agentstate records which binary the agent runs, so that it can be
// told apart from the binary installed after an upgrade.
package agentstate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// tempPrefix starts the name of every temp file a write goes through.
const tempPrefix = ".agent-state-"

// StrayFiles returns the temp files that interrupted writes left in dir.
func StrayFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list state directory: %w", err)
	}
	var stray []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), tempPrefix) {
			stray = append(stray, filepath.Join(dir, e.Name()))
		}
	}
	return stray, nil
}

// Identity tells one installed binary from another.
type Identity struct {
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

// Of returns the identity of the file that path leads to once every symlink is
// followed.
func Of(path string) (Identity, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Identity{}, fmt.Errorf("resolve symlinks: %w", err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return Identity{}, fmt.Errorf("inspect binary: %w", err)
	}
	return Identity{Path: resolved, Size: info.Size(), ModTime: info.ModTime()}, nil
}

// Same reports whether both identities describe the same binary.
func (a Identity) Same(b Identity) bool {
	return a.Path == b.Path && a.Size == b.Size && a.ModTime.Equal(b.ModTime)
}

// Write stores id in file with mode 0600. It goes through a temp file and a
// rename, so a reader never sees a half-written file.
func Write(file string, id Identity) error {
	return writeJSON(file, id)
}

// Refresh records for which binary the installed files were brought up to date.
// It is separate from what the agent runs: after a login the agent starts a new
// binary before anything has refreshed the files.
type Refresh struct {
	Binary Identity `json:"binary"`
	// Error tells why a file was left as it was; empty means none was.
	Error string `json:"error,omitempty"`
}

// WriteRefresh stores r in file the way Write stores an identity.
func WriteRefresh(file string, r Refresh) error {
	return writeJSON(file, r)
}

// ReadRefresh returns the record stored in file. A missing file yields an error
// matching os.ErrNotExist.
func ReadRefresh(file string) (Refresh, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return Refresh{}, fmt.Errorf("read refresh state: %w", err)
	}
	var r Refresh
	if err := json.Unmarshal(data, &r); err != nil {
		return Refresh{}, fmt.Errorf("decode refresh state: %w", err)
	}
	if r.Binary.Path == "" {
		return Refresh{}, errors.New("decode refresh state: no binary path")
	}
	return r, nil
}

func writeJSON(file string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode agent state: %w", err)
	}
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	// CreateTemp creates the file with mode 0600.
	tmp, err := os.CreateTemp(dir, tempPrefix+"*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write agent state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close agent state: %w", err)
	}
	if err := os.Rename(tmp.Name(), file); err != nil {
		return fmt.Errorf("replace agent state: %w", err)
	}
	return nil
}

// Read returns the identity stored in file. A missing file yields an error
// matching os.ErrNotExist.
func Read(file string) (Identity, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return Identity{}, fmt.Errorf("read agent state: %w", err)
	}
	var id Identity
	if err := json.Unmarshal(data, &id); err != nil {
		return Identity{}, fmt.Errorf("decode agent state: %w", err)
	}
	if id.Path == "" {
		return Identity{}, errors.New("decode agent state: no binary path")
	}
	return id, nil
}
