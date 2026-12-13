package watch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The test binary has a role by how it is run, told by its arguments alone:
// the environment of one role is passed on to what it runs, and a test that
// forgot to set it would run the whole suite again in a child.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "rex" {
		os.Exit(fakeRexMain(os.Args[1:]))
	}
	os.Exit(m.Run())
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
func newFakeRex(t *testing.T) (CLI, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin", "rex")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(exe, bin); err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeRexDirEnv, dir)
	// Built with -race, the fake rex would wait a second as it exits
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Cleanup(func() { _ = os.WriteFile(filepath.Join(dir, "stop"), nil, 0o644) })
	return CLI{Bin: bin}, dir
}
