// Package watch follows the tabs of a Rex session, and reclaims the worktree
// of a tab once the tab is closed for good.
package watch

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Event is what the watcher acts on, from rex events.
type Event struct {
	Type     string // window_created, window_closed, block_created, block_closed, session_destroyed
	WindowID string
	BlockID  string
}

// Block is a pane, and the tab it is in.
type Block struct {
	BlockID  string `json:"block_id"`
	WindowID string `json:"window_id"`
}

// Rex is what the watcher asks of Rex.
type Rex interface {
	// The server's instance: another one is a restarted server.
	Instance() (string, error)
	// The panes of the session's tabs. A pane of a tab closed with undo
	// held is not among them.
	Blocks(session string) ([]Block, error)
	// Whether Rex knows the target anywhere on the server: "resolved" or
	// "not_found". Anything else, an error included, is not knowing.
	Resolve(kind, id string) (string, error)
	// The tab a pane is in. known is false when Rex doesn't know the pane
	// (yet); a pane Rex knows outside any tab has known true and no tab.
	WindowOf(block string) (window string, known bool, err error)
	// The session's events, until the connection ends.
	Events(ctx context.Context, session string) (<-chan Event, error)
	// Shows a notification in the session's apps.
	Notify(session, title, body string)
}

// CLI is Rex through its command line, never starting a server: one the user
// stopped stays stopped.
type CLI struct {
	Bin    string // rex
	Server string // -S, when not the default one

	timeout time.Duration // of a call; callTimeout when zero
}

// FindRex finds the rex command: from PATH, or else the Rex server that runs
// this, which is the same program. A Rex server started by the app runs
// actions with launchd's PATH, which has no rex on it. The watcher is given
// what is found here, as it outlives its parent.
func FindRex() string {
	if p, err := exec.LookPath("rex"); err == nil {
		return p
	}
	out, err := exec.Command("ps", "-o", "comm=", "-p", strconv.Itoa(os.Getppid())).Output()
	if p := strings.TrimSpace(string(out)); err == nil && filepath.Base(p) == "rex" && filepath.IsAbs(p) {
		return p
	}
	return "rex"
}

func (c CLI) args(args ...string) []string {
	a := []string{"--autostart=false"}
	if c.Server != "" {
		a = append(a, "-S", c.Server)
	}
	return append(a, args...)
}

// A call that takes longer is taken as failed. The check before removal is
// made under the repository's lock, which a hung call would keep from
// everything else on the repository.
const callTimeout = 10 * time.Second

func (c CLI) run(args ...string) ([]byte, error) {
	timeout := c.timeout
	if timeout == 0 {
		timeout = callTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Bin, c.args(args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("rex %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func (c CLI) call(method string, params any, session string, v any) error {
	p, err := json.Marshal(params)
	if err != nil {
		return err
	}
	args := []string{"api", "call"}
	if session != "" {
		args = append(args, "-s", session)
	}
	out, err := c.run(append(args, method, string(p))...)
	if err != nil {
		return err
	}
	return json.Unmarshal(out, v)
}

func (c CLI) Instance() (string, error) {
	var s struct {
		InstanceID string `json:"instance_id"`
	}
	if err := c.call("server.status", map[string]any{}, "", &s); err != nil {
		return "", err
	}
	if s.InstanceID == "" {
		return "", errors.New("the server has no instance ID")
	}
	return s.InstanceID, nil
}

func (c CLI) Blocks(session string) ([]Block, error) {
	var r struct {
		Blocks []Block `json:"blocks"`
	}
	err := c.call("session.list_blocks", map[string]any{}, session, &r)
	return r.Blocks, err
}

func (c CLI) Resolve(kind, id string) (string, error) {
	var r struct {
		Results []struct {
			Status string `json:"status"`
		} `json:"results"`
	}
	if err := c.call("target.resolve", map[string]any{"kinds": []string{kind}, "queries": []string{id}}, "", &r); err != nil {
		return "", err
	}
	if len(r.Results) != 1 {
		return "", fmt.Errorf("target.resolve answered %d results", len(r.Results))
	}
	return r.Results[0].Status, nil
}

func (c CLI) WindowOf(block string) (string, bool, error) {
	var r struct {
		Results []struct {
			Status string `json:"status"`
			Target struct {
				WindowID string `json:"window_id"`
			} `json:"target"`
		} `json:"results"`
	}
	if err := c.call("target.resolve", map[string]any{"kinds": []string{"block"}, "queries": []string{block}}, "", &r); err != nil {
		return "", false, err
	}
	if len(r.Results) != 1 || r.Results[0].Status != "resolved" {
		return "", false, nil
	}
	return r.Results[0].Target.WindowID, true, nil
}

func (c CLI) Events(ctx context.Context, session string) (<-chan Event, error) {
	cmd := exec.CommandContext(ctx, c.Bin, c.args("events", "-s", session, "--json")...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	ch := make(chan Event)
	go func() {
		defer close(ch)
		defer func() { _ = cmd.Wait() }()
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			if e, ok := parseEvent(sc.Bytes()); ok {
				select {
				case ch <- e:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return ch, nil
}

// parseEvent reads a line of rex events --json. Most events come wrapped in
// a session_event; the end of the session comes on its own.
func parseEvent(line []byte) (Event, bool) {
	var outer struct {
		Type    string          `json:"type"`
		Payload json.RawMessage `json:"payload"`
	}
	if json.Unmarshal(line, &outer) != nil {
		return Event{}, false
	}
	if outer.Type == "session_destroyed" {
		return Event{Type: outer.Type}, true
	}
	if outer.Type != "session_event" {
		return Event{}, false
	}
	var inner struct {
		Event struct {
			Type    string `json:"type"`
			Payload struct {
				WindowID string `json:"window_id"`
				BlockID  string `json:"block_id"`
			} `json:"payload"`
		} `json:"event"`
	}
	if json.Unmarshal(outer.Payload, &inner) != nil {
		return Event{}, false
	}
	e := inner.Event
	return Event{Type: e.Type, WindowID: e.Payload.WindowID, BlockID: e.Payload.BlockID}, true
}

// Notify asks for a notification as a program in a terminal does (OSC 777),
// so that it shows in the app in use, on another machine too: from a tab in
// the background, for as long as the app needs to pick it up.
func (c CLI) Notify(session, title, body string) {
	_, _ = c.run("window", "new", "rex-workspaces", "-s", session, "--focus=false", "--", "sh", "-c",
		`sleep 1; printf '\033]777;notify;%s;%s\007' "$1" "$2"; sleep 2`, "rex-workspaces", title, body)
}
