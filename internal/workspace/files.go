package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// The files are kept in the worktree's directory in the repository
// (.git/worktrees/<name>), so that git status never shows them and git
// worktree remove takes them away with the worktree.
const (
	ownerFile = "rex-workspaces.owner"
	stateFile = "rex-workspaces.state"
	version   = 1
)

// Owner says that rex-workspaces made the worktree, so may remove it. It is
// written once, when the worktree is made, and never changed.
type Owner struct {
	Version int    `json:"version"`
	Branch  string `json:"branch,omitempty"` // the branch made with it, by its first name
	// The commit the branch was made at, and the time between Started and
	// Created when it was: the first entry of its reflog, which stays with it
	// through a rename, tells it from another branch of the same name
	Base    string    `json:"base,omitempty"`
	Started time.Time `json:"started,omitzero"`
	Created time.Time `json:"created"`
}

// State is what rex-workspaces last knew of a worktree it opened.
type State struct {
	Version  int       `json:"version"`
	Label    string    `json:"label,omitempty"`
	Tab      string    `json:"tab,omitempty"`      // the Rex window it is open in
	Session  string    `json:"session,omitempty"`  // the Rex session of that window
	Instance string    `json:"instance,omitempty"` // the Rex server's instance then
	Opening  *Opening  `json:"opening,omitempty"`
	Kept     string    `json:"kept,omitempty"` // why it was last kept
	KeptAt   time.Time `json:"kept_at,omitzero"`
}

// Opening marks a worktree that a tab is being opened for. While it is there,
// nothing decides whether to remove the worktree.
type Opening struct {
	Op    string    `json:"op"`
	Since time.Time `json:"since"`
}

func readJSON(path string, v any) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	return true, nil
}

// writeJSON replaces the file at once, so that a reader never sees half of it.
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (w *Worktree) readOwner() (*Owner, error) {
	var o Owner
	ok, err := readJSON(filepath.Join(w.Admin, ownerFile), &o)
	if !ok || err != nil {
		return nil, err
	}
	return &o, nil
}

func (w *Worktree) readState() (State, error) {
	s := State{Version: version}
	_, err := readJSON(filepath.Join(w.Admin, stateFile), &s)
	if s.Version > version {
		return s, fmt.Errorf("the state of %s is from a newer rex-workspaces (version %d)", w.Path, s.Version)
	}
	return s, err
}

func (w *Worktree) writeState(s State) error {
	s.Version = version
	return writeJSON(filepath.Join(w.Admin, stateFile), s)
}
