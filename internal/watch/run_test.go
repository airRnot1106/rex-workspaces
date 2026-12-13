package watch

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/rex-workspaces/internal/git"
	"github.com/babarot/rex-workspaces/internal/workspace"
)

const testSession = "session:00000000-0000-7000-8000-000000000001"

// watched makes a repository with a worktree opened in a tab of the session,
// a tab the fake rex lists, and the options of a watcher of version for it.
// The waits are short, for a watcher run in the test's process.
func watched(t *testing.T, version string) (Options, string, string) {
	t.Helper()
	rex, dir := newFakeRex(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_AUTHOR_NAME", "test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	t.Setenv(testVersionEnv, version)
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main", root},
		{"-C", root, "commit", "-q", "--allow-empty", "-m", "init"},
		{"-C", root, "remote", "add", "origin", "https://github.com/acme/widget.git"},
		{"-C", root, "update-ref", "refs/remotes/origin/main", "HEAD"},
	} {
		if _, err := git.Run(base, args...); err != nil {
			t.Fatal(err)
		}
	}

	status, blocks := fixture(t, "server.status.json"), fixture(t, "session.list_blocks.json")
	reply(t, dir, "server.status", status)
	reply(t, dir, "session.list_blocks", blocks)
	var s struct {
		InstanceID string `json:"instance_id"`
	}
	var b struct {
		Blocks []Block `json:"blocks"`
	}
	if err := json.Unmarshal(status, &s); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(blocks, &b); err != nil || len(b.Blocks) == 0 {
		t.Fatalf("session.list_blocks.json has no blocks: %v", err)
	}
	tab := b.Blocks[0].WindowID

	// As the plugin opens it, and as the CLI finds the repository
	repo, err := workspace.FindRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	o, err := repo.Create(filepath.Join(base, "worktrees"), "one", "HEAD", "")
	if err != nil {
		t.Fatal(err)
	}
	w, err := workspace.Load(o.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Done(o.Op, workspace.Tab{Window: tab, Session: testSession, Instance: s.InstanceID}); err != nil {
		t.Fatal(err)
	}

	opts := Options{Repo: repo, Session: testSession, Rex: rex, Version: version,
		wantEvery: 20 * time.Millisecond, askEvery: 20 * time.Millisecond}
	// What a watcher started by Ensure said
	t.Cleanup(func() {
		if _, _, logs := opts.files(); t.Failed() {
			data, _ := os.ReadFile(logs)
			t.Logf("watcher's log:\n%s", data)
		}
	})
	return opts, dir, tab
}

// served is a Serve run in the test's process: done is closed when it ends.
type served struct {
	done chan struct{}
	err  error
}

// serve runs Serve in the test's process, and ends it with the test.
func serve(t *testing.T, o Options, dir string) *served {
	t.Helper()
	// As Ensure does: a Serve that finds the lock held, as the test checks it,
	// tries again only while it is wanted
	_, want, _ := o.files()
	if err := writeFile(want, o.Version); err != nil {
		t.Fatal(err)
	}
	s := &served{done: make(chan struct{})}
	go func() {
		s.err = Serve(o)
		close(s.done)
	}()
	t.Cleanup(func() {
		_ = os.WriteFile(filepath.Join(dir, "stop"), nil, 0o644)
		select {
		case <-s.done:
		case <-time.After(20 * time.Second):
			t.Error("Serve didn't end")
		}
	})
	lock, _, _ := o.files()
	eventually(t, 10*time.Second, "the watcher takes the lock", func() bool {
		return locked(lock) && running(lock) == o.Version
	})
	return s
}

func ended(t *testing.T, s *served, o Options) {
	t.Helper()
	select {
	case <-s.done:
		if s.err != nil {
			t.Errorf("Serve() = %v", s.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve didn't end")
	}
	if lock, _, _ := o.files(); locked(lock) {
		t.Error("the lock is held after Serve ended")
	}
}

func TestServeAnswers(t *testing.T) {
	o, dir, tab := watched(t, "v1")
	serve(t, o, dir)
	if err := WaitSeen(o, tab, 10*time.Second); err != nil {
		t.Errorf("WaitSeen() of a tab it sees: %v", err)
	}
	if err := WaitSeen(o, "window:00000000-0000-7000-8000-999999999999", 300*time.Millisecond); err == nil {
		t.Error("WaitSeen() of a tab it doesn't see: no error")
	}
	// One of another version may end before it takes the tab's close in
	other := o
	other.Version = "v2"
	if err := WaitSeen(other, tab, 300*time.Millisecond); err == nil {
		t.Error("WaitSeen() of another version: no error")
	}
}

func TestServeReplaced(t *testing.T) {
	o, dir, _ := watched(t, "v1")
	s := serve(t, o, dir)
	_, want, _ := o.files()
	if err := writeFile(want, "v2"); err != nil {
		t.Fatal(err)
	}
	ended(t, s, o)
}

func TestServeNoAnswerWhileReplaced(t *testing.T) {
	o, dir, tab := watched(t, "v1")
	// Not ending yet, to see that it doesn't answer
	o.wantEvery = time.Minute
	serve(t, o, dir)
	if err := WaitSeen(o, tab, 10*time.Second); err != nil {
		t.Fatalf("WaitSeen() before: %v", err)
	}
	_, want, _ := o.files()
	if err := writeFile(want, "v2"); err != nil {
		t.Fatal(err)
	}
	if err := WaitSeen(o, tab, 500*time.Millisecond); err == nil {
		t.Error("WaitSeen() while another version is wanted: no error")
	}
}

func TestServeSessionDestroyed(t *testing.T) {
	o, dir, _ := watched(t, "v1")
	s := serve(t, o, dir)
	var line []byte
	for l := range bytes.SplitSeq(fixture(t, "events.jsonl"), []byte("\n")) {
		if bytes.Contains(l, []byte(`"type":"session_destroyed"`)) {
			line = l
		}
	}
	if line == nil {
		t.Fatal("events.jsonl has no session_destroyed")
	}
	if err := os.WriteFile(filepath.Join(dir, "events"), append(line, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	ended(t, s, o)
}

func TestServeRemovesStaleQuestions(t *testing.T) {
	o, dir, tab := watched(t, "v1")
	// Asked by one that was killed, and answered
	ask, answer := o.name()+".ask.0123456789abcdef", o.name()+".seen.0123456789abcdef"
	old := time.Now().Add(-time.Hour)
	for _, f := range []string{ask, answer} {
		if err := writeFile(f, o.Version+"\n"+tab); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(f, old, old); err != nil {
			t.Fatal(err)
		}
	}
	serve(t, o, dir)
	eventually(t, 10*time.Second, "a stale question and its answer are removed", func() bool {
		_, err1 := os.Stat(ask)
		_, err2 := os.Stat(answer)
		return os.IsNotExist(err1) && os.IsNotExist(err2)
	})
}

// oneRunning waits until a watcher of the version alone holds the lock, and
// gives its PID.
func oneRunning(t *testing.T, o Options, dir string) int {
	t.Helper()
	lock, _, _ := o.files()
	var pid int
	eventually(t, 20*time.Second, "one watcher of "+o.Version+" holds the lock", func() bool {
		_, alive := pids(t, dir, "watcher")
		if len(alive) != 1 || !locked(lock) || running(lock) != o.Version {
			return false
		}
		pid = alive[0]
		return true
	})
	return pid
}

func TestEnsure(t *testing.T) {
	o, dir, _ := watched(t, "v1")
	if started, err := Ensure(o); err != nil || !started {
		t.Fatalf("Ensure() with none running = %v, %v", started, err)
	}
	pid := oneRunning(t, o, dir)
	if started, err := Ensure(o); err != nil || started {
		t.Errorf("Ensure() with one of its version running = %v, %v", started, err)
	}

	// Killed, it leaves the lock, and the next action starts another
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	lock, _, _ := o.files()
	eventually(t, 10*time.Second, "the lock is let go", func() bool { return !locked(lock) })
	if started, err := Ensure(o); err != nil || !started {
		t.Fatalf("Ensure() after the watcher was killed = %v, %v", started, err)
	}
	if again := oneRunning(t, o, dir); again == pid {
		t.Errorf("the watcher killed (%d) runs", pid)
	}
}

func TestEnsureAtOnce(t *testing.T) {
	o, dir, _ := watched(t, "v1")
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		started int
	)
	for range 8 {
		wg.Go(func() {
			s, err := Ensure(o)
			if err != nil {
				t.Errorf("Ensure() = %v", err)
			}
			if s {
				mu.Lock()
				started++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if started == 0 {
		t.Fatal("none started a watcher")
	}
	// Which of them started one is up to timing; each that did ran
	eventually(t, 20*time.Second, "every watcher started writes its PID", func() bool {
		all, _ := pids(t, dir, "watcher")
		return len(all) == started
	})
	oneRunning(t, o, dir)
}
