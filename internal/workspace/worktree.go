package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/babarot/rex-workspaces/internal/git"
)

// Worktree is a worktree of a repository, other than its main checkout.
type Worktree struct {
	Repo   *Repo
	Path   string // with symbolic links resolved
	Admin  string // Git's directory for it, .git/worktrees/<name>
	Branch string // checked out now; empty when detached
	Locked bool   // by git worktree lock
}

// Load finds the worktree at path and its repository.
func Load(path string) (*Worktree, error) {
	real, err := realPath(path)
	if err != nil {
		return nil, err
	}
	repo, err := FindRepo(real)
	if err != nil {
		return nil, err
	}
	return repo.Worktree(real)
}

// refresh reads the worktree again, under the lock: Git's directory for it
// and its branch may have changed since it was loaded, or another worktree
// may be at its path now.
func (w *Worktree) refresh() error {
	fresh, err := w.Repo.Worktree(w.Path)
	if err != nil {
		return err
	}
	*w = *fresh
	return nil
}

// Worktree returns the repository's worktree at path, which must be listed by
// git worktree list: a directory that is not is somebody else's.
// worktreeOf is the worktree of an entry of git worktree list, its admin
// directory read from its .git file: the same as Worktree without running
// git, for listing many.
func (r *Repo) worktreeOf(path string, e git.Worktree) (*Worktree, error) {
	data, err := os.ReadFile(filepath.Join(path, ".git"))
	if err != nil {
		return nil, err
	}
	admin, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
	if !ok {
		return nil, fmt.Errorf("%s/.git is not a worktree's", path)
	}
	if !filepath.IsAbs(admin) {
		admin = filepath.Join(path, admin)
	}
	return &Worktree{Repo: r, Path: path, Admin: filepath.Clean(admin), Branch: e.Branch, Locked: e.Locked}, nil
}

func (r *Repo) Worktree(path string) (*Worktree, error) {
	entry, err := r.Find(path)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return nil, fmt.Errorf("%s is not a worktree of %s", path, r.Root)
	}
	admin, err := git.Run(path, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, err
	}
	return &Worktree{Repo: r, Path: path, Admin: admin, Branch: entry.Branch, Locked: entry.Locked}, nil
}
