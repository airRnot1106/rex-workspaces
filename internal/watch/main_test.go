package watch

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/rex-workspaces/internal/workspace"
)

// The test binary has a role by how it is run, told by its arguments alone:
// the environment of one role is passed on to what it runs, and a test that
// forgot to set it would run the whole suite again in a child.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "rex" {
		os.Exit(fakeRexMain(os.Args[1:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "watch" {
		os.Exit(watcherMain(os.Args[2:]))
	}
	os.Exit(m.Run())
}

// The version a watcher started by a test is of
const testVersionEnv = "REXWS_TEST_VERSION"

// watcherMain is the watcher Ensure starts, run as the CLI runs it.
func watcherMain(args []string) int {
	version := os.Getenv(testVersionEnv)
	if version == "" {
		fmt.Fprintln(os.Stderr, "watcher: no "+testVersionEnv)
		return 1
	}
	// Gone with the test that started it
	if err := holdPIDFile(os.Getenv(fakeRexDirEnv), "watcher"); err != nil {
		fmt.Fprintln(os.Stderr, "watcher:", err)
		return 1
	}
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	var (
		dir     = fs.String("C", "", "")
		session = fs.String("session", "", "")
		rex     = fs.String("rex", "", "")
		server  = fs.String("rex-server", "", "")
		wait    = fs.Duration("wait", 0, "")
	)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	repo, err := workspace.FindRepo(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "watcher:", err)
		return 1
	}
	err = Serve(Options{Repo: repo, Session: *session, Rex: CLI{Bin: *rex, Server: *server},
		Version: version, Wait: *wait})
	if err != nil {
		fmt.Fprintln(os.Stderr, "watcher:", err)
		return 1
	}
	return 0
}

// held keeps the PID file open, and so locked, for as long as the process
// runs: a file that is no longer referenced is closed
var held *os.File

// holdPIDFile writes the file <role>.<pid> in the pids directory of dir,
// locked until the process ends, zombie or not. It is locked before it gets
// its name, so that one found unlocked is of a process that ended.
func holdPIDFile(dir, role string) error {
	if dir == "" {
		return errors.New("no " + fakeRexDirEnv)
	}
	f, err := os.CreateTemp(filepath.Join(dir, "pids"), ".new.*")
	if err != nil {
		return err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(dir, "pids", fmt.Sprintf("%s.%d", role, os.Getpid()))); err != nil {
		_ = f.Close()
		return err
	}
	held = f
	return nil
}

// locked says whether a process holds a lock on the file at path.
func locked(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.Is(err, syscall.EWOULDBLOCK)
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false
}

// pids are the processes of a role that wrote their PID file in dir, and
// which of them still run.
func pids(t *testing.T, dir, role string) (all, alive []int) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, "pids"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		s, ok := strings.CutPrefix(e.Name(), role+".")
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(s)
		if err != nil {
			continue
		}
		all = append(all, pid)
		if locked(filepath.Join(dir, "pids", e.Name())) {
			alive = append(alive, pid)
		}
	}
	return all, alive
}

// eventually waits until ok, failing the test after timeout.
func eventually(t *testing.T, timeout time.Duration, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(timeout); !ok(); {
		if time.Now().After(deadline) {
			t.Fatalf("not after %v: %s", timeout, what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The directory the fake rex answers from and writes to
const fakeRexDirEnv = "REXWS_FAKE_REX_DIR"

// fakeRexMain stands in for rex, run through a link named rex to the test
// binary. In its directory:
//   - args: each call's arguments, a JSON array per line
//   - <method>.json: what api call <method> prints; without it, the call fails
//   - hang: api call doesn't answer
//   - events: what events --json streams, read as lines are added to it
//   - stop: events ends, as when the server goes; it ends after 30 seconds
//     anyway, so that none outlives a test
func fakeRexMain(args []string) int {
	dir := os.Getenv(fakeRexDirEnv)
	if dir == "" {
		fmt.Fprintln(os.Stderr, "fake rex: no "+fakeRexDirEnv)
		return 1
	}
	if f, err := os.OpenFile(filepath.Join(dir, "args"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		line, _ := json.Marshal(args)
		_, _ = f.Write(append(line, '\n'))
		_ = f.Close()
	}
	// The options the CLI puts first
	for len(args) > 0 {
		if args[0] == "--autostart=false" {
			args = args[1:]
		} else if args[0] == "-S" && len(args) > 1 {
			args = args[2:]
		} else {
			break
		}
	}
	switch {
	case len(args) >= 3 && args[0] == "api" && args[1] == "call":
		rest := args[2:]
		if rest[0] == "-s" && len(rest) > 2 {
			rest = rest[2:]
		}
		if _, err := os.Stat(filepath.Join(dir, "hang")); err == nil {
			time.Sleep(time.Minute)
		}
		data, err := os.ReadFile(filepath.Join(dir, rest[0]+".json"))
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: no method %s\n", rest[0])
			return 1
		}
		_, _ = os.Stdout.Write(data)
		return 0
	case len(args) >= 1 && args[0] == "events":
		if err := holdPIDFile(dir, "events"); err != nil {
			fmt.Fprintln(os.Stderr, "fake rex:", err)
			return 1
		}
		return fakeEvents(dir)
	case len(args) >= 2 && args[0] == "window" && args[1] == "new":
		return 0
	}
	fmt.Fprintf(os.Stderr, "fake rex: can't do %q\n", args)
	return 2
}

func fakeEvents(dir string) int {
	deadline := time.Now().Add(30 * time.Second)
	path := filepath.Join(dir, "events")
	// Up to where it has been sent; a line is sent once it ends, so that one
	// being written isn't sent in part
	var sent int64
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(path); err == nil && int64(len(data)) > sent {
			if end := bytes.LastIndexByte(data[sent:], '\n'); end >= 0 {
				_, _ = os.Stdout.Write(data[sent : sent+int64(end)+1])
				sent += int64(end) + 1
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "stop")); err == nil {
			return 0
		}
		time.Sleep(20 * time.Millisecond)
	}
	return 0
}

// newFakeRex makes a directory for the fake rex, and a CLI that runs it.
// What a test started there ends with it: the fake rex events, and the
// watchers, which are the test's children.
func newFakeRex(t *testing.T) (CLI, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin", "rex")
	for _, d := range []string{filepath.Dir(bin), filepath.Join(dir, "pids")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(exe, bin); err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeRexDirEnv, dir)
	// Built with -race, the fake rex would wait a second as it exits
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Cleanup(func() { stopAll(t, dir) })
	return CLI{Bin: bin}, dir
}

// stopAll ends what a test started in dir. A watcher stays a zombie until it
// is reaped here, so its PID can't have gone to another process when it is
// killed; no test reaps one before. The fake rex events is reaped by whoever
// started it, maybe right after it is seen alive, so it is sent nothing: it
// ends on stop, or after 30 seconds.
func stopAll(t *testing.T, dir string) {
	_ = os.WriteFile(filepath.Join(dir, "stop"), nil, 0o644)
	// Read again as it waits: one started late writes its PID meanwhile
	var watchers []int
	eventually(t, 40*time.Second, "what the test started ends", func() bool {
		all, alive := pids(t, dir, "watcher")
		watchers = all
		for _, pid := range alive {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
		_, events := pids(t, dir, "events")
		return len(alive)+len(events) == 0
	})
	for _, pid := range watchers {
		var ws syscall.WaitStatus
		_, _ = syscall.Wait4(pid, &ws, 0, nil)
	}
}
