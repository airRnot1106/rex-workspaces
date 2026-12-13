package watch

import (
	"context"
	"io"
	"log"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/babarot/rex-workspaces/internal/workspace"
)

// fakeRex is a session whose tabs and panes the test changes, sending the
// events Rex would.
type fakeRex struct {
	mu       sync.Mutex
	instance string
	blocks   []Block         // listed: tabs open, not held for undo
	known    map[string]bool // windows Rex still knows anywhere
	events   chan Event
	notes    []string
	tabless  map[string]bool // panes outside any tab
}

func (f *fakeRex) Instance() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.instance, nil
}

func (f *fakeRex) Blocks(string) ([]Block, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Block(nil), f.blocks...), nil
}

func (f *fakeRex) Resolve(_, id string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.known[id] {
		return "resolved", nil
	}
	return "not_found", nil
}

func (f *fakeRex) Events(context.Context, string) (<-chan Event, error) { return f.events, nil }

func (f *fakeRex) WindowOf(block string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, b := range f.blocks {
		if b.BlockID == block {
			return b.WindowID, true, nil
		}
	}
	if f.tabless[block] {
		return "", true, nil
	}
	return "", false, nil
}

func (f *fakeRex) Notify(_, title, _ string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notes = append(f.notes, title)
}

// open adds a tab with its panes.
func (f *fakeRex) open(window string, panes ...string) {
	f.mu.Lock()
	f.known[window] = true
	for _, p := range panes {
		f.blocks = append(f.blocks, Block{BlockID: p, WindowID: window})
	}
	f.mu.Unlock()
}

// close closes a tab as a person does: its panes are held for undo, so no
// longer listed, and Rex no longer resolves it.
func (f *fakeRex) close(window string) []Block {
	f.mu.Lock()
	var held, kept []Block
	for _, b := range f.blocks {
		if b.WindowID == window {
			held = append(held, b)
		} else {
			kept = append(kept, b)
		}
	}
	f.blocks = kept
	delete(f.known, window)
	f.mu.Unlock()
	f.events <- Event{Type: "window_closed", WindowID: window}
	return held
}

func (f *fakeRex) free(panes []Block) {
	for _, b := range panes {
		f.events <- Event{Type: "block_closed", BlockID: b.BlockID}
	}
}

func (f *fakeRex) undo(window string, panes []Block) {
	f.mu.Lock()
	f.known[window] = true
	f.blocks = append(f.blocks, panes...)
	f.mu.Unlock()
	f.events <- Event{Type: "window_created", WindowID: window}
}

type fakeRepo struct {
	before    func() // what happens while the lock is waited for
	calls     int
	mu        sync.Mutex
	tabs      map[string]string
	reclaimed []string
}

func (r *fakeRepo) Tabs(string) (map[string]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return maps.Clone(r.tabs), nil
}

func (r *fakeRepo) Reclaim(path, tab string, confirm func() error) (workspace.Reclaimed, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if r.before != nil {
		r.before()
	}
	if err := confirm(); err != nil {
		return workspace.Reclaimed{Skipped: err.Error()}, nil
	}
	r.reclaimed = append(r.reclaimed, tab)
	return workspace.Reclaimed{Verdict: workspace.Verdict{Result: workspace.Removable, Owned: true}, Removed: true}, nil
}

func (r *fakeRepo) got() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.reclaimed...)
}

// start runs a watcher on a session with tab w1 (panes a, b) recorded for
// /wt/one, and returns once it has read the tabs.
func start(t *testing.T) (*fakeRex, *fakeRepo, func() error) {
	t.Helper()
	rex := &fakeRex{instance: "i1", known: map[string]bool{}, events: make(chan Event)}
	rex.open("w0", "shell")
	rex.open("w1", "a", "b")
	repo := &fakeRepo{tabs: map[string]string{"w1": "/wt/one"}}
	ready := make(chan struct{})
	w := &Watcher{Rex: rex, Repo: repo, Session: "s", Log: log.New(io.Discard, "", 0),
		Every: time.Hour, Ready: func() { close(ready) }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	<-ready
	t.Cleanup(cancel)
	return rex, repo, func() error {
		close(rex.events)
		return <-done
	}
}

// settle lets the watcher take in the events sent so far.
func settle() { time.Sleep(50 * time.Millisecond) }

func eq(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("reclaimed %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("reclaimed %v, want %v", got, want)
		}
	}
}

func TestClosedOnceFreed(t *testing.T) {
	rex, repo, stop := start(t)
	held := rex.close("w1")
	settle()
	eq(t, repo.got(), nil) // held for undo: not yet
	rex.free(held[:1])
	settle()
	eq(t, repo.got(), nil)
	rex.free(held[1:])
	settle()
	eq(t, repo.got(), []string{"w1"})
	_ = stop()
}

func TestUndo(t *testing.T) {
	rex, repo, stop := start(t)
	held := rex.close("w1")
	rex.undo("w1", held)
	settle()
	// Freeing other panes later says nothing of it
	rex.close("w0")
	rex.free([]Block{{BlockID: "shell"}})
	settle()
	eq(t, repo.got(), nil)
	_ = stop()
}

func TestPaneClosedFirst(t *testing.T) {
	rex, repo, stop := start(t)
	rex.mu.Lock()
	rex.blocks = rex.blocks[:2] // b closed on its own
	rex.mu.Unlock()
	rex.free([]Block{{BlockID: "b"}})
	settle()
	eq(t, repo.got(), nil)
	rex.free(rex.close("w1"))
	settle()
	eq(t, repo.got(), []string{"w1"})
	_ = stop()
}

func TestReopenedTab(t *testing.T) {
	rex, repo, stop := start(t)
	// The worktree is opened again in w2, recorded after its events
	rex.open("w2", "c")
	repo.mu.Lock()
	repo.tabs = map[string]string{"w2": "/wt/one"}
	repo.mu.Unlock()
	rex.events <- Event{Type: "window_created", WindowID: "w2"}
	time.Sleep(2500 * time.Millisecond)
	rex.free(rex.close("w2"))
	settle()
	eq(t, repo.got(), []string{"w2"})
	_ = stop()
}

func TestNotJudged(t *testing.T) {
	t.Run("a tab never seen", func(t *testing.T) {
		rex, repo, stop := start(t)
		repo.mu.Lock()
		repo.tabs["gone"] = "/wt/two"
		repo.mu.Unlock()
		rex.events <- Event{Type: "window_closed", WindowID: "gone"}
		settle()
		eq(t, repo.got(), nil)
		_ = stop()
	})
	t.Run("a tab Rex still knows", func(t *testing.T) {
		rex, repo, stop := start(t)
		held := rex.close("w1")
		rex.mu.Lock()
		rex.known["w1"] = true // moved to another session
		rex.mu.Unlock()
		rex.free(held)
		settle()
		eq(t, repo.got(), nil)
		_ = stop()
	})
	t.Run("another server", func(t *testing.T) {
		rex, repo, stop := start(t)
		held := rex.close("w1")
		rex.mu.Lock()
		rex.instance = "i2"
		rex.mu.Unlock()
		rex.free(held)
		settle()
		eq(t, repo.got(), nil)
		_ = stop()
	})
}

func TestNewPane(t *testing.T) {
	t.Run("placed at once", func(t *testing.T) {
		rex, repo, stop := start(t)
		rex.open("w1", "c")
		rex.events <- Event{Type: "block_created", BlockID: "c"}
		held := rex.close("w1")
		rex.free(held[:2]) // a and b; c is still held
		settle()
		eq(t, repo.got(), nil)
		rex.free(held[2:])
		settle()
		eq(t, repo.got(), []string{"w1"})
		_ = stop()
	})
	t.Run("gone before it was placed", func(t *testing.T) {
		rex, repo, stop := start(t)
		// Rex no longer resolves it when the event is taken in
		rex.events <- Event{Type: "block_created", BlockID: "c"}
		rex.free(rex.close("w1"))
		settle()
		eq(t, repo.got(), nil)
		rex.free([]Block{{BlockID: "c"}})
		settle()
		eq(t, repo.got(), []string{"w1"})
		_ = stop()
	})
}

func TestTablessPane(t *testing.T) {
	rex, repo, stop := start(t)
	rex.mu.Lock()
	rex.tabless = map[string]bool{"h": true}
	rex.mu.Unlock()
	rex.events <- Event{Type: "block_created", BlockID: "h"}
	rex.free(rex.close("w1"))
	settle()
	eq(t, repo.got(), []string{"w1"})
	_ = stop()
}

func TestRestartWhileWaiting(t *testing.T) {
	rex, repo, stop := start(t)
	repo.before = func() {
		rex.mu.Lock()
		rex.instance = "i2"
		rex.mu.Unlock()
	}
	rex.free(rex.close("w1"))
	settle()
	repo.mu.Lock()
	n := repo.calls
	repo.mu.Unlock()
	if n != 1 {
		t.Fatalf("Reclaim called %d times", n)
	}
	eq(t, repo.got(), nil) // the check under the lock stopped it
	_ = stop()
}

func TestSessionGone(t *testing.T) {
	rex, repo, stop := start(t)
	rex.events <- Event{Type: "session_destroyed"}
	settle()
	rex.events = make(chan Event) // the watcher has stopped reading
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	eq(t, repo.got(), nil)
}

func TestParseEvent(t *testing.T) {
	for line, want := range map[string]Event{
		`{"type":"session_event","payload":{"session_id":"s","event":{"type":"window_closed","payload":{"window_id":"w"}}}}`: {Type: "window_closed", WindowID: "w"},
		`{"type":"session_event","payload":{"session_id":"s","event":{"type":"block_closed","payload":{"block_id":"b"}}}}`:   {Type: "block_closed", BlockID: "b"},
		`{"type":"session_destroyed","payload":{"session_id":"s"}}`:                                                          {Type: "session_destroyed"},
	} {
		if got, ok := parseEvent([]byte(line)); !ok || got != want {
			t.Errorf("parseEvent(%s) = %+v, %v", line, got, ok)
		}
	}
	if _, ok := parseEvent([]byte(`{"type":"client_connected"}`)); ok {
		t.Error("a client event was taken")
	}
}

func TestSeen(t *testing.T) {
	rex := &fakeRex{instance: "i1", known: map[string]bool{}, events: make(chan Event)}
	rex.open("w1", "a")
	repo := &fakeRepo{tabs: map[string]string{"w1": "/wt/one", "w9": "/wt/gone"}}
	seen := make(chan []string, 1)
	w := &Watcher{Rex: rex, Repo: repo, Session: "s", Log: log.New(io.Discard, "", 0),
		Every: time.Hour, Seen: func(tabs []string) { seen <- tabs }}
	go func() { _ = w.Run(context.Background()) }()
	eq(t, <-seen, []string{"w1"}) // w9 is recorded, but not in Rex
	close(rex.events)
}
