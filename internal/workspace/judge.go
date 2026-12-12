package workspace

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/babarot/rex-workspaces/internal/git"
)

// Result is what may be done with a worktree whose work may be over.
type Result string

const (
	// Removable: all its work is kept elsewhere in Git.
	Removable Result = "removable"
	// WorkRemains: it has work that is nowhere else.
	WorkRemains Result = "work_remains"
	// DontTouch: it is not ours to remove, or in use, or can't be judged.
	DontTouch Result = "dont_touch"
)

// Verdict is a Result and why.
type Verdict struct {
	Result Result `json:"result"`
	Reason string `json:"reason,omitempty"`
	// Owned: rex-workspaces made it. One it didn't make is kept without a word.
	Owned bool `json:"owned"`
}

// JudgeOptions are what the caller knows about the processes in the worktree.
type JudgeOptions struct {
	// The terminals of the panes of the tab being closed: their processes are
	// on their way out, and are not counted as working in the worktree.
	IgnoreTTYs []string
	// How long to wait for the processes in it to end before keeping it.
	Wait time.Duration
}

// Judge decides what may be done with the worktree, under the repository's lock.
func (w *Worktree) Judge(o JudgeOptions) (Verdict, error) {
	unlock, err := w.Repo.Lock()
	if err != nil {
		return Verdict{}, err
	}
	defer unlock()
	if err := w.refresh(); err != nil {
		return Verdict{}, err
	}
	return w.judge(o), nil
}

func (w *Worktree) judge(o JudgeOptions) Verdict {
	keep := func(r Result, owned bool, format string, a ...any) Verdict {
		return Verdict{Result: r, Owned: owned, Reason: fmt.Sprintf(format, a...)}
	}
	owner, err := w.readOwner()
	if err != nil {
		return keep(DontTouch, false, "can't read who made it: %v", err)
	}
	if owner == nil {
		return keep(DontTouch, false, "it was not made by rex-workspaces")
	}
	s, err := w.readState()
	if err != nil {
		return keep(DontTouch, true, "%v", err)
	}
	if s.Opening != nil {
		return keep(DontTouch, true, "it is being opened")
	}
	if w.Locked {
		return keep(DontTouch, true, "it is locked (git worktree lock)")
	}
	if n, err := w.waitForProcesses(o); err != nil {
		return keep(DontTouch, true, "can't tell whether it is in use: %v", err)
	} else if n > 0 {
		return keep(DontTouch, true, "another process is working in it")
	}

	// Whatever the configuration leaves out of git status, and the files marked
	// assume-unchanged or skip-worktree, whose changes it never shows
	changes, err := git.Run(w.Path, "status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none")
	if err != nil {
		return keep(DontTouch, true, "%v", err)
	}
	if changes != "" {
		return keep(WorkRemains, true, "it has uncommitted changes")
	}
	files, err := git.Run(w.Path, "ls-files", "-v")
	if err != nil {
		return keep(DontTouch, true, "%v", err)
	}
	for line := range strings.Lines(files) {
		if line != "" && (line[0] == 'S' || (line[0] >= 'a' && line[0] <= 'z')) {
			return keep(WorkRemains, true, "it has files whose changes Git is told not to show")
		}
	}
	// The branch checked out is not "elsewhere": whatever it is named, the
	// commits only on it go with the worktree
	only, err := w.Repo.onlyOn("HEAD", w.Path, w.Branch)
	if err != nil {
		return keep(DontTouch, true, "%v", err)
	}
	if only {
		return keep(WorkRemains, true, "it has commits that are on no other branch or remote")
	}
	return Verdict{Result: Removable, Owned: true}
}

// onlyOn says whether rev, read in dir, has a commit that no branch other than
// except, nor any remote-tracking branch, has.
func (r *Repo) onlyOn(rev, dir, except string) (bool, error) {
	args := []string{"rev-list", "--max-count=1", rev, "--not"}
	if except != "" {
		args = append(args, "--exclude="+except)
	}
	out, err := git.Run(dir, append(args, "--branches", "--remotes")...)
	return out != "", err
}

// waitForProcesses waits up to o.Wait for the processes working in the
// worktree to end, and returns how many are left.
func (w *Worktree) waitForProcesses(o JudgeOptions) (int, error) {
	deadline := time.Now().Add(o.Wait)
	for {
		pids, err := processesIn(w.Path, o.IgnoreTTYs)
		if err != nil || len(pids) == 0 || time.Now().After(deadline) {
			return len(pids), err
		}
		time.Sleep(time.Second)
	}
}

// processesIn lists the processes whose current directory is in dir, other
// than this one and those on the terminals ignored.
func processesIn(dir string, ignoreTTYs []string) ([]int, error) {
	// A process lsof could not read may be one in the worktree, so any
	// failure leaves it in doubt
	out, err := exec.Command("lsof", "-w", "-d", "cwd", "-Fpn").Output()
	if err != nil {
		return nil, fmt.Errorf("lsof: %w", err)
	}
	if len(out) == 0 {
		return nil, errors.New("lsof listed nothing")
	}
	var pids []int
	pid := 0
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "p"):
			pid, _ = strconv.Atoi(line[1:])
		case strings.HasPrefix(line, "n"):
			name := line[1:]
			if (name == dir || strings.HasPrefix(name, dir+"/")) && pid != os.Getpid() {
				pids = append(pids, pid)
			}
		}
	}
	if len(pids) == 0 || len(ignoreTTYs) == 0 {
		return pids, nil
	}
	ttys, err := terminals(pids)
	if err != nil {
		return nil, err
	}
	ignored := make([]string, len(ignoreTTYs))
	for i, t := range ignoreTTYs {
		ignored[i] = shortTTY(t)
	}
	return slices.DeleteFunc(pids, func(p int) bool {
		t, ok := ttys[p]
		return ok && slices.Contains(ignored, t)
	}), nil
}

// terminals returns the controlling terminal of each process that has one.
func terminals(pids []int) (map[int]string, error) {
	list := make([]string, len(pids))
	for i, p := range pids {
		list[i] = strconv.Itoa(p)
	}
	out, err := exec.Command("ps", "-o", "pid=,tty=", "-p", strings.Join(list, ",")).Output()
	// ps fails when one of them has ended, and still lists the rest
	if len(out) == 0 && err != nil {
		if _, ok := errors.AsType[*exec.ExitError](err); !ok {
			return nil, fmt.Errorf("ps: %w", err)
		}
	}
	ttys := map[int]string{}
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) == 2 && f[1] != "??" && f[1] != "?" {
			if p, err := strconv.Atoi(f[0]); err == nil {
				ttys[p] = shortTTY(f[1])
			}
		}
	}
	return ttys, nil
}

// shortTTY names a terminal as ps does: ttys003, not /dev/ttys003.
func shortTTY(t string) string { return strings.TrimPrefix(t, "/dev/") }
