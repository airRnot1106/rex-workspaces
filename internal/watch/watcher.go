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
	// Reclaims the worktree at path, whose tab was closed.
	Reclaim(path, tab string) (workspace.Reclaimed, error)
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

	instance string
	tabs     map[string]*tab
}

// Run follows the session until it is gone, the server stops or another
// server takes its place, or ctx is done. It removes nothing then: a
// restarted server brings its tabs back.
func (w *Watcher) Run(ctx context.Context) error {
	if w.Every == 0 {
		w.Every = 10 * time.Second
	}
	w.tabs = map[string]*tab{}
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
		return true
	case "window_closed":
		if t := w.tabs[e.WindowID]; t != nil {
			t.closed = true
			w.maybeReclaim(e.WindowID)
		}
	case "block_closed":
		for id, t := range w.tabs {
			if t.panes[e.BlockID] {
				delete(t.panes, e.BlockID)
				w.maybeReclaim(id)
			}
		}
	}
	return false
}

// refresh reads the tabs recorded for the session and their panes again.
func (w *Watcher) refresh() {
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
	panes := map[string]map[string]bool{}
	for _, b := range blocks {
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
	if t == nil || !t.seen || !t.closed || len(t.panes) > 0 {
		return
	}
	delete(w.tabs, id)
	if now, err := w.Rex.Instance(); err != nil || now != w.instance {
		w.Log.Printf("%s: the server is not the one it was in (%v); left alone", id, err)
		return
	}
	// It may have moved to another session
	if status, err := w.Rex.Resolve("window", id); err != nil || status != "not_found" {
		w.Log.Printf("%s: Rex doesn't say it is gone (%q, %v); left alone", id, status, err)
		return
	}
	r, err := w.Repo.Reclaim(t.path, id)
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
