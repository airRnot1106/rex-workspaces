package workspace

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/babarot/rex-workspaces/internal/git"
)

// Reclaimed is what Reclaim did.
type Reclaimed struct {
	Verdict
	// Skipped says why nothing was judged: the worktree is open in another tab.
	Skipped string `json:"skipped,omitempty"`
	Removed bool   `json:"removed"`
	// A ref that holds the commit the worktree was at, left when the ref
	// that also had it moved while the worktree was being removed
	Held string `json:"held,omitempty"`
	// The branch made with it, followed through renames
	Branch        string `json:"branch,omitempty"`
	BranchDeleted bool   `json:"branch_deleted"`
	BranchKept    string `json:"branch_kept,omitempty"`
}

// ReclaimOptions say which tab was closed.
type ReclaimOptions struct {
	// How long to wait for the processes in it to end before keeping it.
	// Every process counts: the tab is closed by now.
	Wait time.Duration
	// The tab whose closing this is. When the worktree has been opened in
	// another tab since, it is left alone. Empty only for a worktree that
	// has no tab recorded.
	Tab string
	// Called under the lock right before anything is removed; an error
	// leaves the worktree alone, as Skipped, recording nothing
	Confirm func() error
}

// Reclaim judges the worktree and removes it, with the branch made with it,
// when all their work is elsewhere. Otherwise it writes down why it was kept.
// It holds the repository's lock from the judgment to the removal.
func (w *Worktree) Reclaim(o ReclaimOptions) (Reclaimed, error) {
	unlock, err := w.Repo.Lock()
	if err != nil {
		return Reclaimed{}, err
	}
	defer unlock()
	if err := w.refresh(); err != nil {
		return Reclaimed{}, err
	}

	s, err := w.readState()
	if err != nil {
		return Reclaimed{}, err
	}
	if s.Tab != o.Tab {
		return Reclaimed{Verdict: Verdict{Result: DontTouch}, Skipped: "it is open in another tab"}, nil
	}

	v := w.judge(JudgeOptions{Wait: o.Wait})
	if v.Result != Removable {
		if v.Owned {
			s.Kept, s.KeptAt = v.Reason, time.Now().UTC()
			if err := w.writeState(s); err != nil {
				return Reclaimed{}, err
			}
		}
		return Reclaimed{Verdict: v}, nil
	}

	if o.Confirm != nil {
		if err := o.Confirm(); err != nil {
			return Reclaimed{Verdict: Verdict{Result: DontTouch, Owned: true}, Skipped: err.Error()}, nil
		}
	}

	// Read before the worktree is gone
	branch, err := w.createdBranch()
	if err != nil {
		return Reclaimed{}, err
	}
	keep := func(reason string) (Reclaimed, error) {
		v = Verdict{Result: DontTouch, Owned: true, Reason: reason}
		s.Kept, s.KeptAt = v.Reason, time.Now().UTC()
		_ = w.writeState(s)
		return Reclaimed{Verdict: v}, nil
	}

	// HEAD's commits were judged to be on another ref, which Git's own
	// commands may delete meanwhile, and removing the worktree takes HEAD and
	// its reflog away. A ref of our own holds the commit until that other
	// ref is seen in place, in the same transaction that lets it go.
	head, err := git.Run(w.Path, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return keep("can't read its HEAD: " + err.Error())
	}
	except := ""
	if w.Branch != "" {
		except = "refs/heads/" + w.Branch
	}
	keeper, at, err := w.Repo.keeper(head, except)
	if err != nil || keeper == "" {
		return keep("its commits are no longer on another branch or remote")
	}
	hold := "refs/rex-workspaces/kept/" + filepath.Base(w.Path)
	if _, err := git.RunInput(w.Repo.Root, fmt.Sprintf("create %s %s\n", hold, head), "update-ref", "--stdin"); err != nil {
		return keep("can't hold its commit: " + err.Error())
	}
	if _, err := git.Run(w.Repo.Root, "worktree", "remove", w.Path); err != nil {
		_, _ = git.RunInput(w.Repo.Root, fmt.Sprintf("delete %s %s\n", hold, head), "update-ref", "--stdin")
		return keep("Git can't remove it: " + err.Error())
	}
	r := Reclaimed{Verdict: v, Removed: true, Branch: branch}
	tx := fmt.Sprintf("verify %s %s\ndelete %s %s\n", keeper, at, hold, head)
	if _, err := git.RunInput(w.Repo.Root, tx, "update-ref", "--stdin"); err != nil {
		// The other ref moved: the commit stays on ours, said in the result
		r.Held = hold
	}
	if branch == "" {
		return r, nil
	}
	// Git refuses to delete a branch checked out elsewhere, and so does this
	if list, err := git.Worktrees(w.Repo.Root); err != nil {
		r.BranchKept = err.Error()
		return r, nil
	} else if slices.ContainsFunc(list, func(e git.Worktree) bool { return e.Branch == branch }) {
		r.BranchKept = "it is checked out in another worktree"
		return r, nil
	}
	// Judged by the commit it is at, and deleted only if it is still there:
	// Git's own commands don't take this lock, and could move it meanwhile
	ref := "refs/heads/" + branch
	tip, err := git.Run(w.Repo.Root, "rev-parse", "--verify", ref)
	if err != nil {
		r.BranchKept = err.Error()
		return r, nil
	}
	keeper, at, err = w.Repo.keeper(tip, ref)
	switch {
	case err != nil:
		r.BranchKept = err.Error()
	case keeper == "":
		r.BranchKept = "it has commits that are on no other branch or remote"
	default:
		// One transaction: the branch goes only if the one that keeps its
		// commits is still where it was judged to be
		tx := fmt.Sprintf("verify %s %s\ndelete %s %s\n", keeper, at, ref, tip)
		if _, err := git.RunInput(w.Repo.Root, tx, "update-ref", "--stdin"); err != nil {
			r.BranchKept = err.Error()
		} else {
			r.BranchDeleted = true
		}
	}
	return r, nil
}

// keeper finds a branch or remote-tracking branch other than ref that has
// commit, and where it is. Returns "" when there is none.
func (r *Repo) keeper(commit, ref string) (string, string, error) {
	out, err := git.Run(r.Root, "for-each-ref", "--contains", commit, "--format=%(refname) %(objectname)",
		"refs/heads", "refs/remotes")
	if err != nil {
		return "", "", err
	}
	for line := range strings.Lines(out) {
		name, oid, _ := strings.Cut(strings.TrimSpace(line), " ")
		// A symbolic ref such as origin/HEAD may move with what it points at
		if name == ref || strings.HasSuffix(name, "/HEAD") {
			continue
		}
		return name, oid, nil
	}
	return "", "", nil
}

// createdBranch is the branch made with the worktree, by the name it has now:
// its own name, or the branch checked out if it was renamed with git branch -m.
// A name proves nothing, as another branch may have been made under it since.
// The branch is the one made only if the first entry of its reflog, which a
// rename keeps, is its making, at the commit and within the time the owner
// file recorded; and, under another name, if the reflog has the rename from
// its first name. Returns "" when that can't be told (no reflog, or one that
// has expired), so that the branch is kept.
func (w *Worktree) createdBranch() (string, error) {
	owner, err := w.readOwner()
	if err != nil || owner == nil || owner.Branch == "" || owner.Base == "" || owner.Started.IsZero() {
		return "", err
	}
	for _, name := range []string{owner.Branch, w.Branch} {
		if name != "" && w.Repo.madeBy(name, owner) {
			return name, nil
		}
	}
	return "", nil
}

func (r *Repo) madeBy(branch string, owner *Owner) bool {
	log, err := git.Run(r.Root, "log", "--walk-reflogs", "--date=unix", "--format=%H %gd %gs", "refs/heads/"+branch, "--")
	if err != nil || log == "" {
		return false
	}
	lines := strings.Split(log, "\n")
	// git branch -c copies the reflog with the branch, its making included
	copied := " copied refs/heads/"
	if slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, copied) }) {
		return false
	}
	if branch != owner.Branch {
		renamed := " renamed refs/heads/" + owner.Branch + " to refs/heads/"
		if !slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, renamed) }) {
			return false
		}
	}
	// The oldest entry: <hash> refs/heads/<branch>@{<unix time>} <message>
	f := strings.Fields(lines[len(lines)-1])
	if len(f) < 2 || f[0] != owner.Base {
		return false
	}
	i := strings.LastIndex(f[1], "@{")
	if i < 0 {
		return false
	}
	sec, err := strconv.ParseInt(strings.TrimSuffix(f[1][i+2:], "}"), 10, 64)
	if err != nil {
		return false
	}
	// The reflog keeps whole seconds
	made := time.Unix(sec, 0)
	return !made.Before(owner.Started.Truncate(time.Second)) && !made.After(owner.Created)
}
