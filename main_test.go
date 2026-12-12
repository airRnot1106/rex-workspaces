package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestExitCodes(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	dir := t.TempDir()
	repo, root := filepath.Join(dir, "repo"), filepath.Join(dir, "wt")
	for _, args := range [][]string{{"init", "-q", repo}, {"-C", repo, "commit", "-q", "--allow-empty", "-m", "init"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}

	call := func(want int, args ...string) map[string]any {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if got := run(args, &stdout, &stderr); got != want {
			t.Fatalf("%v: exit %d, want %d: %s", args, got, want, stderr.String())
		}
		var v map[string]any
		if want == 0 {
			if err := json.Unmarshal(stdout.Bytes(), &v); err != nil {
				t.Fatalf("%v: %v: %s", args, err, stdout.String())
			}
		}
		return v
	}

	o := call(0, "create", "-C", repo, "--root", root, "--id", "one")
	path, ok1 := o["path"].(string)
	op, ok2 := o["op"].(string)
	if !ok1 || !ok2 {
		t.Fatalf("create: %v", o)
	}
	call(exitTaken, "create", "-C", repo, "--root", root, "--id", "one")
	call(exitBusy, "reopen", "--path", path)
	call(0, "check", "--path", path, "--op", op)
	call(0, "done", "--path", path, "--op", op, "--tab", "window:1")
	call(exitNotOur, "check", "--path", path, "--op", op)
	if r := call(0, "reclaim", "--path", path, "--tab", "window:1"); r["removed"] != true {
		t.Errorf("reclaim: %v", r)
	}
	call(exitUsage, "where", "-C", repo)
	call(exitUsage, "nope")
}
