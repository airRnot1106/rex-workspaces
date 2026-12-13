package workspace

import (
	"path/filepath"
	"time"

	"github.com/babarot/rex-workspaces/internal/git"
)

// Entry is a worktree as a picker shows it.
type Entry struct {
	Path      string    `json:"path"`
	ID        string    `json:"id"`
	Branch    string    `json:"branch"` // empty when detached
	Owned     bool      `json:"owned"`
	Label     string    `json:"label,omitempty"`
	Tab       string    `json:"tab,omitempty"`
	Session   string    `json:"session,omitempty"`
	Instance  string    `json:"instance,omitempty"`
	Opening   bool      `json:"opening"`
	Kept      string    `json:"kept,omitempty"`
	KeptAt    time.Time `json:"kept_at,omitzero"`
	Locked    bool      `json:"locked"`
	Prunable  bool      `json:"prunable"`
	ReadError string    `json:"read_error,omitempty"`
}

// List lists the repository's worktrees, without the main checkout.
func (r *Repo) List() ([]Entry, error) {
	list, err := git.Worktrees(r.Root)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for _, e := range list[1:] {
		path, err := realPath(e.Path)
		if err != nil {
			path = e.Path
		}
		entry := Entry{Path: path, ID: filepath.Base(path), Branch: e.Branch, Locked: e.Locked, Prunable: e.Prunable}
		if !e.Prunable {
			if w, err := r.worktreeOf(path, e); err != nil {
				entry.ReadError = err.Error()
			} else {
				owner, err1 := w.readOwner()
				s, err2 := w.readState()
				entry.Owned = owner != nil
				entry.Label, entry.Tab, entry.Session, entry.Instance = s.Label, s.Tab, s.Session, s.Instance
				entry.Opening, entry.Kept, entry.KeptAt = s.Opening != nil, s.Kept, s.KeptAt
				for _, err := range []error{err1, err2} {
					if err != nil {
						entry.ReadError = err.Error()
					}
				}
			}
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// Tabs lists the worktrees with a tab recorded in the Rex session, by tab.
func (r *Repo) Tabs(session string) (map[string]string, error) {
	list, err := r.List()
	if err != nil {
		return nil, err
	}
	tabs := map[string]string{}
	for _, e := range list {
		if e.Tab != "" && e.Session == session {
			tabs[e.Tab] = e.Path
		}
	}
	return tabs, nil
}
