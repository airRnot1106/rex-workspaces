package workspace

import (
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
	// The branch made with it, followed through renames
	Branch        string `json:"branch,omitempty"`
	BranchDeleted bool   `json:"branch_deleted"`
	BranchKept    string `json:"branch_kept,omitempty"`
}

// ReclaimOptions say which tab was closed.
type ReclaimOptions struct {
	JudgeOptions
	// The tab whose closing this is. When the worktree has been opened in
	// another tab since, it is left alone. Empty for a worktree with no tab.
	Tab string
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

	s, err := w.readState()
	if err != nil {
		return Reclaimed{}, err
	}
	if o.Tab != "" && s.Tab != o.Tab {
		return Reclaimed{Verdict: Verdict{Result: DontTouch}, Skipped: "it is open in another tab"}, nil
	}

	v := w.judge(o.JudgeOptions)
	if v.Result != Removable {
		if v.Owned {
			s.Kept, s.KeptAt = v.Reason, time.Now().UTC()
			if err := w.writeState(s); err != nil {
				return Reclaimed{}, err
			}
		}
		return Reclaimed{Verdict: v}, nil
	}

	// Read before the worktree, and its reflog, are gone
	branch, err := w.createdBranch()
	if err != nil {
		return Reclaimed{}, err
	}
	if _, err := git.Run(w.Repo.Root, "worktree", "remove", w.Path); err != nil {
		v = Verdict{Result: DontTouch, Owned: true, Reason: "Git can't remove it: " + err.Error()}
		s.Kept, s.KeptAt = v.Reason, time.Now().UTC()
		_ = w.writeState(s)
		return Reclaimed{Verdict: v}, nil
	}
	r := Reclaimed{Verdict: v, Removed: true, Branch: branch}
	if branch == "" {
		return r, nil
	}
	only, err := w.Repo.onlyOn("refs/heads/"+branch, w.Repo.Root, branch)
	switch {
	case err != nil:
		r.BranchKept = err.Error()
	case only:
		r.BranchKept = "it has commits that are on no other branch or remote"
	default:
		if _, err := git.Run(w.Repo.Root, "branch", "-D", branch); err != nil {
			r.BranchKept = err.Error()
		} else {
			r.BranchDeleted = true
		}
	}
	return r, nil
}

// createdBranch is the branch made with the worktree, by the name it has now.
// A branch renamed with git branch -m keeps its reflog, which records the
// rename: the branch checked out counts as the one made only when that shows
// it was renamed from it. Returns "" when it can't be told.
func (w *Worktree) createdBranch() (string, error) {
	owner, err := w.readOwner()
	if err != nil || owner == nil || owner.Branch == "" {
		return "", err
	}
	if _, err := git.Run(w.Repo.Root, "rev-parse", "--verify", "--quiet", "refs/heads/"+owner.Branch); err == nil {
		return owner.Branch, nil
	}
	if w.Branch == "" {
		return "", nil
	}
	log, err := git.Run(w.Repo.Root, "reflog", "show", "--format=%gs", "refs/heads/"+w.Branch, "--")
	if err != nil {
		return "", nil
	}
	renamed := "renamed refs/heads/" + owner.Branch + " to refs/heads/"
	for line := range strings.Lines(log) {
		if strings.Contains(line, renamed) {
			return w.Branch, nil
		}
	}
	return "", nil
}
