// Package agentstate records which binary the agent runs, so that it can be
// told apart from the binary installed after an upgrade.
package agentstate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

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
	data, err := json.Marshal(id)
	if err != nil {
		return fmt.Errorf("encode agent state: %w", err)
	}
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	// CreateTemp creates the file with mode 0600.
	tmp, err := os.CreateTemp(dir, ".agent-state-*")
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
