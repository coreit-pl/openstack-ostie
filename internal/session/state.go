// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/coreit-pl/openstack-ostie/internal/config"
	"github.com/coreit-pl/openstack-ostie/internal/rc"
)

// StateFile is the name of the session state file in the session directory.
const StateFile = "state.json"

// State records which context is loaded in the session shell.
type State struct {
	// Context is the context name.
	Context string `json:"context"`
	// File is the path of the context's RC file.
	File string `json:"file"`
	// SHA256 is the hex SHA-256 of the RC file at load time.
	SHA256 string `json:"sha256"`
}

// Loaded is a context read from disk.
type Loaded struct {
	Context config.Context
	Result  *rc.Result
	// SHA256 is the hex SHA-256 of the file content that was parsed.
	SHA256 string
}

// Load reads and parses a context's RC file. The file is read once, so the
// hash always matches the parsed content.
func Load(ctx config.Context) (*Loaded, error) {
	data, err := os.ReadFile(ctx.Path)
	if err != nil {
		return nil, err
	}
	res, err := rc.Parse(bytes.NewReader(data), ctx.Path)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	return &Loaded{Context: ctx, Result: res, SHA256: hex.EncodeToString(sum[:])}, nil
}

// State returns the session state describing l.
func (l *Loaded) State() State {
	return State{Context: l.Context.Name, File: l.Context.Path, SHA256: l.SHA256}
}

// WriteState writes the state file atomically.
func WriteState(dir string, st State) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(dir, StateFile, append(data, '\n'))
}

// ReadState reads the state file.
func ReadState(dir string) (State, error) {
	var st State
	data, err := os.ReadFile(filepath.Join(dir, StateFile))
	if err != nil {
		return st, err
	}
	err = json.Unmarshal(data, &st)
	return st, err
}

// Stale reports whether the RC file changed (or disappeared) since the
// state was recorded.
func (s State) Stale() (bool, error) {
	data, err := os.ReadFile(s.File)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) != s.SHA256, nil
}

// writeFileAtomic writes data to dir/name via a temporary file and rename,
// with mode 0600.
func writeFileAtomic(dir, name string, data []byte) error {
	tmp, err := os.CreateTemp(dir, name+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}
