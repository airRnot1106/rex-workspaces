// Package workspace makes, opens and removes the worktrees rex-workspaces looks
// after, and keeps what it knows about each next to Git's own files for it.
package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/babarot/rex-workspaces/internal/git"
)

// Repo is a repository, found from any directory in it or in its worktrees.
type Repo struct {
	Root   string // the main checkout
	Common string // the directory Git keeps the repository in (.git)
	Slug   string // owner/repo from origin, or local/<name of the main checkout>
}

// FindRepo finds the repository that contains dir.
func FindRepo(dir string) (*Repo, error) {
	list, err := git.Worktrees(dir)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 || list[0].Bare {
		return nil, errors.New("bare repositories are not supported")
	}
	root, err := realPath(list[0].Path)
	if err != nil {
		return nil, err
	}
	common, err := git.Run(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return nil, err
	}
	url, _ := git.Run(root, "config", "--get", "remote.origin.url")
	return &Repo{Root: root, Common: common, Slug: slug(url, root)}, nil
}

// slug turns a remote URL (scp-like or a URL, with or without .git) into
// owner/repo, or names the repository local/<dir> when there is no remote.
func slug(url, root string) string {
	url = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(url), "/"), ".git")
	parts := strings.FieldsFunc(url, func(r rune) bool { return r == '/' || r == ':' })
	if len(parts) >= 2 {
		owner, name := parts[len(parts)-2], parts[len(parts)-1]
		if owner != "" && name != "" && owner != "." && name != "." && owner != ".." && name != ".." {
			return owner + "/" + name
		}
	}
	return "local/" + filepath.Base(root)
}

// Dir is where the repository's worktrees go under root.
func (r *Repo) Dir(root string) (string, error) {
	if root == "" || !filepath.IsAbs(root) {
		return "", fmt.Errorf("the root must be an absolute path: %q", root)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	real, err := realPath(root)
	if err != nil {
		return "", err
	}
	return filepath.Join(real, filepath.FromSlash(r.Slug)), nil
}

// Find returns the repository's worktree at path, not the main checkout.
func (r *Repo) Find(path string) (*git.Worktree, error) {
	list, err := git.Worktrees(r.Root)
	if err != nil {
		return nil, err
	}
	for i, wt := range list {
		real, err := realPath(wt.Path)
		if err != nil {
			real = wt.Path
		}
		if real == path {
			if i == 0 {
				return nil, errors.New("that is the main checkout, not a worktree")
			}
			return &list[i], nil
		}
	}
	return nil, nil
}

// realPath is path with its symbolic links resolved, as lsof and Git print it.
func realPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}
