package watch

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// What Rex printed, from scripts/rex-fixtures.sh: every field as Rex has it,
// with its values replaced.
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "rex", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func reply(t *testing.T, dir, method string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, method+".json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// calls are the arguments the fake rex was run with, one call each.
func calls(t *testing.T, dir string) [][]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatal(err)
	}
	var all [][]string
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		var args []string
		if err := json.Unmarshal([]byte(line), &args); err != nil {
			t.Fatal(err)
		}
		all = append(all, args)
	}
	return all
}

func TestCLIInstance(t *testing.T) {
	rex, dir := newFakeRex(t)
	data := fixture(t, "server.status.json")
	var want struct {
		InstanceID string `json:"instance_id"`
	}
	if err := json.Unmarshal(data, &want); err != nil || want.InstanceID == "" {
		t.Fatalf("server.status.json has no instance_id: %v", err)
	}
	reply(t, dir, "server.status", data)
	if got, err := rex.Instance(); err != nil || got != want.InstanceID {
		t.Errorf("Instance() = %q, %v; want %q", got, err, want.InstanceID)
	}

	// Not one a healthy Rex gives
	reply(t, dir, "server.status", []byte(`{"instance_id":""}`))
	if _, err := rex.Instance(); err == nil {
		t.Error("Instance() with no instance ID: no error")
	}
}

func TestCLIBlocks(t *testing.T) {
	rex, dir := newFakeRex(t)
	data := fixture(t, "session.list_blocks.json")
	var want struct {
		Blocks []Block `json:"blocks"`
	}
	if err := json.Unmarshal(data, &want); err != nil || len(want.Blocks) == 0 {
		t.Fatalf("session.list_blocks.json has no blocks: %v", err)
	}
	for _, b := range want.Blocks {
		if b.BlockID == "" || b.WindowID == "" {
			t.Fatalf("session.list_blocks.json: a block without block_id or window_id: %+v", b)
		}
	}
	reply(t, dir, "session.list_blocks", data)
	got, err := rex.Blocks("session:1")
	if err != nil || !reflect.DeepEqual(got, want.Blocks) {
		t.Errorf("Blocks() = %+v, %v; want %+v", got, err, want.Blocks)
	}
	if c := calls(t, dir); !slices.Equal(c[len(c)-1], []string{"--autostart=false", "api", "call", "-s", "session:1", "session.list_blocks", "{}"}) {
		t.Errorf("called with %q", c[len(c)-1])
	}

	reply(t, dir, "session.list_blocks", []byte(`{"blocks":null}`))
	if got, err := rex.Blocks("session:1"); err != nil || len(got) != 0 {
		t.Errorf("Blocks() with null = %+v, %v", got, err)
	}
}

func TestCLIResolve(t *testing.T) {
	rex, dir := newFakeRex(t)
	for _, c := range []struct {
		fixture, kind, want string
	}{
		{"target.resolve.window.json", "window", "resolved"},
		{"target.resolve.block.json", "block", "resolved"},
		{"target.resolve.not_found.json", "window", "not_found"},
	} {
		reply(t, dir, "target.resolve", fixture(t, c.fixture))
		if got, err := rex.Resolve(c.kind, "x"); err != nil || got != c.want {
			t.Errorf("%s: Resolve() = %q, %v; want %q", c.fixture, got, err, c.want)
		}
	}
	if c := calls(t, dir); !slices.Equal(c[0], []string{"--autostart=false", "api", "call", "target.resolve", `{"kinds":["window"],"queries":["x"]}`}) {
		t.Errorf("called with %q", c[0])
	}
	for _, results := range []string{`{"results":[]}`, `{"results":[{"status":"resolved"},{"status":"resolved"}]}`} {
		reply(t, dir, "target.resolve", []byte(results))
		if _, err := rex.Resolve("window", "x"); err == nil {
			t.Errorf("Resolve() with %s: no error", results)
		}
	}
}

func TestCLIWindowOf(t *testing.T) {
	rex, dir := newFakeRex(t)
	data := fixture(t, "target.resolve.block.json")
	var r struct {
		Results []struct {
			Target struct {
				WindowID string `json:"window_id"`
			} `json:"target"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &r); err != nil || len(r.Results) != 1 || r.Results[0].Target.WindowID == "" {
		t.Fatalf("target.resolve.block.json has no window_id: %v", err)
	}
	reply(t, dir, "target.resolve", data)
	if w, known, err := rex.WindowOf("b"); err != nil || !known || w != r.Results[0].Target.WindowID {
		t.Errorf("WindowOf() = %q, %v, %v", w, known, err)
	}
	for _, data := range [][]byte{fixture(t, "target.resolve.not_found.json"),
		[]byte(`{"results":[]}`), []byte(`{"results":[{"status":"resolved"},{"status":"resolved"}]}`)} {
		reply(t, dir, "target.resolve", data)
		if w, known, err := rex.WindowOf("b"); err != nil || known || w != "" {
			t.Errorf("WindowOf() with %s = %q, %v, %v", data, w, known, err)
		}
	}
}

func TestCLIServerAndErrors(t *testing.T) {
	rex, dir := newFakeRex(t)
	rex.Server = "studio"
	// No answer for the method: rex fails, saying why
	_, err := rex.Instance()
	if err == nil || !strings.Contains(err.Error(), "no method server.status") {
		t.Errorf("Instance() = %v", err)
	}
	if c := calls(t, dir); !slices.Equal(c[0][:3], []string{"--autostart=false", "-S", "studio"}) {
		t.Errorf("called with %q", c[0])
	}
}

func TestCLITimeout(t *testing.T) {
	rex, dir := newFakeRex(t)
	rex.timeout = 200 * time.Millisecond
	reply(t, dir, "server.status", fixture(t, "server.status.json"))
	if err := os.WriteFile(filepath.Join(dir, "hang"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := rex.Instance(); err == nil {
		t.Error("Instance() of a rex that doesn't answer: no error")
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("gave up after %v", d)
	}
}

// The events Rex sent, as the watcher is to get them: every session_event,
// and the end of the session.
func wantEvents(t *testing.T, data []byte) []Event {
	t.Helper()
	var want []Event
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var outer struct {
			Type    string `json:"type"`
			Payload struct {
				Event struct {
					Type    string `json:"type"`
					Payload struct {
						WindowID string `json:"window_id"`
						BlockID  string `json:"block_id"`
					} `json:"payload"`
				} `json:"event"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(sc.Bytes(), &outer); err != nil {
			t.Fatal(err)
		}
		switch outer.Type {
		case "session_destroyed":
			want = append(want, Event{Type: outer.Type})
		case "session_event":
			e := outer.Payload.Event
			want = append(want, Event{Type: e.Type, WindowID: e.Payload.WindowID, BlockID: e.Payload.BlockID})
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return want
}

func TestCLIEvents(t *testing.T) {
	rex, dir := newFakeRex(t)
	data := fixture(t, "events.jsonl")
	want := wantEvents(t, data)
	types := map[string]bool{}
	for _, e := range want {
		types[e.Type] = true
	}
	for _, ty := range []string{"window_created", "window_closed", "block_created", "block_closed", "session_destroyed"} {
		if !types[ty] {
			t.Fatalf("events.jsonl has no %s", ty)
		}
	}
	// What the watcher reads of each: a renamed field would leave it empty
	// here and in what it gets alike
	for _, e := range want {
		switch {
		case (e.Type == "window_created" || e.Type == "window_closed") && e.WindowID == "",
			(e.Type == "block_created" || e.Type == "block_closed") && e.BlockID == "":
			t.Fatalf("events.jsonl: a %s without its ID", e.Type)
		}
	}
	// And lines that are not events, which are skipped
	stream := "not json\n" + `{"type":"something_else","payload":{}}` + "\n" + string(data)
	if err := os.WriteFile(filepath.Join(dir, "events"), []byte(stream), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ch, err := rex.Events(ctx, "session:1")
	if err != nil {
		t.Fatal(err)
	}
	var got []Event
	for e := range ch {
		got = append(got, e)
		if len(got) == len(want) {
			// rex ends when the server goes: the channel closes
			if err := os.WriteFile(filepath.Join(dir, "stop"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if ctx.Err() != nil {
		t.Fatal("the channel didn't close when rex ended")
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if c := calls(t, dir); !slices.Equal(c[0], []string{"--autostart=false", "events", "-s", "session:1", "--json"}) {
		t.Errorf("called with %q", c[0])
	}
}

func TestCLIEventsCanceled(t *testing.T) {
	rex, _ := newFakeRex(t)
	ctx, cancel := context.WithCancel(context.Background())
	ch, err := rex.Events(ctx, "session:1")
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case _, ok := <-ch:
		for ok {
			_, ok = <-ch
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the channel didn't close when ctx was canceled")
	}
}

func TestCLINotify(t *testing.T) {
	rex, dir := newFakeRex(t)
	rex.Notify("session:1", "Kept", "it has uncommitted changes")
	c := calls(t, dir)[0]
	if !slices.Equal(c[:6], []string{"--autostart=false", "window", "new", "rex-workspaces", "-s", "session:1"}) ||
		!slices.Contains(c, "--focus=false") || !strings.Contains(strings.Join(c, " "), `\033]777;notify;`) ||
		!slices.Equal(c[len(c)-2:], []string{"Kept", "it has uncommitted changes"}) {
		t.Errorf("called with %q", c)
	}
}
