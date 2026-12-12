package workspace

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/babarot/rex-workspaces/internal/git"
)

var (
	// ErrTaken is returned when a new worktree's directory or branch is there
	// already: try again with another ID.
	ErrTaken = errors.New("the ID is taken")
	// ErrBusy is returned when another tab is being opened for the worktree.
	ErrBusy = errors.New("the worktree is being opened by another operation")
	// ErrNotOurs is returned when the operation's mark has been replaced.
	ErrNotOurs = errors.New("the worktree is no longer being opened by this operation")
)

// staleAfter is how old an opening mark has to be before opening the worktree
// again may replace it. A mark never expires by itself: it only keeps the
// worktree from being removed, and an opening that is late but still running
// would put a tab on a removed worktree.
var staleAfter = 3 * time.Minute

// Place is where a worktree is, or would be made.
type Place struct {
	Root   string `json:"root"` // the main checkout
	Repo   string `json:"repo"` // owner/repo
	ID     string `json:"id,omitempty"`
	Path   string `json:"path"`
	Branch string `json:"branch"`
	Exists bool   `json:"exists"`
}

// Where says where the worktree id goes under root. Without an id it picks a
// new one that is free now.
func (r *Repo) Where(root, id string) (*Place, error) {
	dir, err := r.Dir(root)
	if err != nil {
		return nil, err
	}
	if id == "" {
		for range 20 {
			id = newID()
			if taken, err := r.taken(dir, id); err != nil {
				return nil, err
			} else if !taken {
				break
			}
			id = ""
		}
		if id == "" {
			return nil, errors.New("can't find a free ID")
		}
	}
	if err := CheckID(id); err != nil {
		return nil, err
	}
	p := &Place{Root: r.Root, Repo: r.Slug, ID: id, Path: filepath.Join(dir, id), Branch: id}
	if entry, err := r.Find(p.Path); err != nil {
		return nil, err
	} else if entry != nil {
		p.Exists, p.Branch = true, entry.Branch
	}
	return p, nil
}

// Opened is a worktree marked as being opened.
type Opened struct {
	Place
	Op       string `json:"op"`
	Label    string `json:"label,omitempty"`
	Created  bool   `json:"created"`
	Reopened bool   `json:"reopened"`
}

// Create makes the worktree id under root, on a new branch of the same name
// from base, and marks it as being opened.
func (r *Repo) Create(root, id, base, label string) (*Opened, error) {
	unlock, err := r.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()

	if id == "" {
		return nil, errors.New("no ID")
	}
	p, err := r.Where(root, id)
	if err != nil {
		return nil, err
	}
	if taken, err := r.taken(filepath.Dir(p.Path), id); err != nil {
		return nil, err
	} else if taken {
		return nil, fmt.Errorf("%w: %s", ErrTaken, id)
	}
	if base == "" {
		base = "HEAD"
	}
	if err := os.MkdirAll(filepath.Dir(p.Path), 0o755); err != nil {
		return nil, err
	}
	started := time.Now().UTC()
	if _, err := git.Run(r.Root, "worktree", "add", "--quiet", "--no-track", "-b", id, p.Path, base); err != nil {
		return nil, err
	}
	w, err := r.Worktree(p.Path)
	if err != nil {
		return nil, err
	}
	at, err := git.Run(r.Root, "rev-parse", "--verify", "refs/heads/"+id)
	if err != nil {
		return nil, err
	}
	// Only now, so that a worktree that was not made here is never removed
	owner := Owner{Version: version, Branch: id, Base: at, Started: started, Created: time.Now().UTC()}
	if err := writeJSON(filepath.Join(w.Admin, ownerFile), owner); err != nil {
		return nil, err
	}
	p.Exists = true
	return w.mark(*p, label, true)
}

// Reopen marks the worktree as being opened in a new tab.
func (w *Worktree) Reopen() (*Opened, error) {
	unlock, err := w.Repo.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := w.refresh(); err != nil {
		return nil, err
	}
	p := Place{Root: w.Repo.Root, Repo: w.Repo.Slug, ID: filepath.Base(w.Path), Path: w.Path, Branch: w.Branch, Exists: true}
	return w.mark(p, "", false)
}

func (w *Worktree) mark(p Place, label string, created bool) (*Opened, error) {
	s, err := w.readState()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if s.Opening != nil && now.Sub(s.Opening.Since) < staleAfter {
		return nil, ErrBusy
	}
	op, err := newOp()
	if err != nil {
		return nil, err
	}
	s.Opening = &Opening{Op: op, Since: now}
	if label != "" {
		s.Label = label
	}
	if err := w.writeState(s); err != nil {
		return nil, err
	}
	return &Opened{Place: p, Op: op, Label: s.Label, Created: created, Reopened: !created}, nil
}

func newOp() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Check says whether the worktree is still being opened by op, so that a tab
// can be made for it.
func (w *Worktree) Check(op string) error {
	s, err := w.readState()
	if err != nil {
		return err
	}
	if s.Opening == nil || s.Opening.Op != op {
		return ErrNotOurs
	}
	return nil
}

// Tab is the Rex tab a worktree was opened in.
type Tab struct {
	Window   string
	Session  string
	Instance string
}

// Done records the tab op opened the worktree in, unless the mark is no
// longer op's: then the tab is not the worktree's.
func (w *Worktree) Done(op string, tab Tab) error {
	return w.update(op, func(s *State) {
		s.Tab, s.Session, s.Instance = tab.Window, tab.Session, tab.Instance
		s.Kept, s.KeptAt = "", time.Time{}
	})
}

// Cancel takes away op's mark, when no tab could be made.
func (w *Worktree) Cancel(op string) error {
	return w.update(op, func(*State) {})
}

func (w *Worktree) update(op string, change func(*State)) error {
	unlock, err := w.Repo.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if err := w.refresh(); err != nil {
		return err
	}
	s, err := w.readState()
	if err != nil {
		return err
	}
	if s.Opening == nil || s.Opening.Op != op {
		return ErrNotOurs
	}
	s.Opening = nil
	change(&s)
	return w.writeState(s)
}
