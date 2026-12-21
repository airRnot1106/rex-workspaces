package watch

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"time"

	"github.com/babarot/rex-workspaces/internal/workspace"
)

// Repo is what the watcher asks of the repository.
type Repo interface {
	// The worktrees with a tab recorded in the session, by tab.
	Tabs(session string) (map[string]string, error)
	// Reclaims the worktree at path, whose tab was closed, if confirm
	// passes right before anything is removed.
	Reclaim(path, tab string, confirm func() error) (workspace.Reclaimed, error)
}

// tab is a worktree's tab as the watcher knows it.
type tab struct {
	path   string
	seen   bool            // it was seen in Rex: only such a tab is judged
	closed bool            // window_closed came, and no window_created since
	panes  map[string]bool // its panes not freed yet
}

// Watcher follows one session's tabs.
type Watcher struct {
	Rex     Rex
	Repo    Repo
	Session string
	Log     *log.Logger
	// How often to read the tabs again, in case an event was missed or a
	// tab was recorded after its events came
	Every time.Duration
	// Called once the first reading of the tabs is done
	Ready func()
	// Called after each reading with the tabs seen in Rex, which are those
	// it will judge when they close
	Seen func(tabs []string)

	instance string
	tabs     map[string]*tab
	// Panes made whose tab is not known yet: until each is placed or freed,
	// any tab may have more panes than it seems, and none is judged
	unplaced map[string]bool
}

// Run follows the session until it is gone, the server stops or another
// server takes its place, or ctx is done. It removes nothing then: a
// restarted server brings its tabs back.
func (w *Watcher) Run(ctx context.Context) error {
	if w.Every == 0 {
		w.Every = 10 * time.Second
	}
	w.tabs = map[string]*tab{}
	w.unplaced = map[string]bool{}
	instance, err := w.Rex.Instance()
	if err != nil {
		return err
	}
	w.instance = instance

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Events first, so that none is lost between the reading and them
	events, err := w.Rex.Events(ctx, w.Session)
	if err != nil {
		// Done before the events started (replaced at once): an end like
		// any other, not a failure
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	w.refresh()
	if w.Ready != nil {
		w.Ready()
	}
	tick := time.NewTicker(w.Every)
	defer tick.Stop()
	soon := time.NewTimer(0)
	<-soon.C
	for {
		select {
		case <-ctx.Done():
			return nil
		case e, ok := <-events:
			if !ok {
				w.Log.Print("the events ended: the server or the session is gone")
				return nil
			}
			if e.Type == "session_destroyed" {
				w.Log.Print("the session is gone")
				return nil
			}
			if w.handle(e) {
				// A tab may be recorded for a worktree a moment after it is made
				soon.Reset(2 * time.Second)
			}
		case <-soon.C:
			w.refresh()
		case <-tick.C:
			if now, err := w.Rex.Instance(); err == nil && now != w.instance {
				w.Log.Printf("another server (%s) took the place of %s", now, w.instance)
				return nil
			}
			w.refresh()
		}
	}
}

// handle takes an event in, and says whether the tabs should be read again.
func (w *Watcher) handle(e Event) bool {
	switch e.Type {
	case "window_created":
		if t := w.tabs[e.WindowID]; t != nil {
			// Undo Close brings a tab back with the same ID
			t.closed = false
		}
		return true
	case "block_created":
		w.place(e.BlockID)
		return true
	case "window_closed":
		if t := w.tabs[e.WindowID]; t != nil {
			t.closed = true
			w.maybeReclaim(e.WindowID)
		}
	case "block_closed":
		if w.unplaced[e.BlockID] {
			delete(w.unplaced, e.BlockID)
			for id := range w.tabs {
				w.maybeReclaim(id)
			}
		}
		for id, t := range w.tabs {
			if t.panes[e.BlockID] {
				delete(t.panes, e.BlockID)
				w.maybeReclaim(id)
			}
		}
	}
	return false
}

// place finds the tab of a pane just made.
func (w *Watcher) place(block string) {
	window, known, err := w.Rex.WindowOf(block)
	if err != nil || !known {
		w.unplaced[block] = true
		return
	}
	if t := w.tabs[window]; t != nil {
		t.panes[block] = true
	}
}

// refresh reads the tabs recorded for the session and their panes again.
func (w *Watcher) refresh() {
	defer func() {
		if w.Seen == nil {
			return
		}
		var seen []string
		for id, t := range w.tabs {
			if t.seen && !t.closed {
				seen = append(seen, id)
			}
		}
		w.Seen(seen)
	}()
	recorded, err := w.Repo.Tabs(w.Session)
	if err != nil {
		w.Log.Printf("can't read the worktrees: %v", err)
		return
	}
	blocks, err := w.Rex.Blocks(w.Session)
	if err != nil {
		w.Log.Printf("can't read the panes: %v", err)
		return
	}
	waiting := len(w.unplaced) > 0
	defer func() {
		// Tabs held back while a pane was unplaced are judged now
		if waiting && len(w.unplaced) == 0 {
			for id := range w.tabs {
				w.maybeReclaim(id)
			}
		}
	}()
	panes := map[string]map[string]bool{}
	for _, b := range blocks {
		delete(w.unplaced, b.BlockID)
		if panes[b.WindowID] == nil {
			panes[b.WindowID] = map[string]bool{}
		}
		panes[b.WindowID][b.BlockID] = true
	}
	for id := range w.tabs {
		if _, ok := recorded[id]; !ok {
			// Its worktree is gone, or was opened in another tab since
			delete(w.tabs, id)
		}
	}
	for id, path := range recorded {
		t := w.tabs[id]
		if t == nil {
			t = &tab{panes: map[string]bool{}}
			w.tabs[id] = t
		}
		t.path = path
		// A tab closed with undo held is not listed: what is known of its
		// panes stays until they are freed
		if p, ok := panes[id]; ok {
			t.seen, t.closed, t.panes = true, false, p
		}
	}
}

// maybeReclaim reclaims the worktree of a tab that was seen, has been closed,
// and whose panes have all been freed, if Rex says the tab is gone.
func (w *Watcher) maybeReclaim(id string) {
	t := w.tabs[id]
	if t == nil || !t.seen || !t.closed || len(t.panes) > 0 || len(w.unplaced) > 0 {
		return
	}
	delete(w.tabs, id)
	// Asked first, and again under the repository's lock right before
	// anything is removed, as waiting for the lock takes time
	gone := func() error {
		if now, err := w.Rex.Instance(); err != nil || now != w.instance {
			return fmt.Errorf("the server is not the one the tab was in (%s, %w)", now, err)
		}
		// It may have moved to another session
		if status, err := w.Rex.Resolve("window", id); err != nil || status != "not_found" {
			return fmt.Errorf("Rex doesn't say the tab is gone (%q, %w)", status, err)
		}
		return nil
	}
	if err := gone(); err != nil {
		w.Log.Printf("%s: %v; left alone", id, err)
		return
	}
	r, err := w.Repo.Reclaim(t.path, id, gone)
	if err != nil {
		w.Log.Printf("%s: %s: %v", id, t.path, err)
		return
	}
	w.Log.Printf("%s: %s: %+v", id, t.path, r)
	name := filepath.Base(t.path)
	switch {
	case r.Held != "":
		w.Rex.Notify(w.Session, "Worktree "+name+" is removed",
			fmt.Sprintf("Its last commit is kept as %s, as the branch that had it moved meanwhile", r.Held))
	case !r.Removed && r.Owned && r.Skipped == "":
		w.Rex.Notify(w.Session, "Worktree "+name+" is kept", r.Reason)
	case r.Removed && r.BranchKept != "":
		w.Rex.Notify(w.Session, "Branch "+r.Branch+" is kept", r.BranchKept)
	}
}
