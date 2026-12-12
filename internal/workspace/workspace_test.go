package workspace

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rex-workspaces/internal/git"
)

// newRepo makes a repository with one commit, which origin/main has too.
func newRepo(t *testing.T) (*Repo, string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	// Git reads $XDG_CONFIG_HOME/git/ignore with no configuration
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_AUTHOR_NAME", "test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	dir := t.TempDir()
	root := filepath.Join(dir, "repo")
	run(t, dir, "init", "-q", "-b", "main", root)
	run(t, root, "commit", "-q", "--allow-empty", "-m", "init")
	run(t, root, "remote", "add", "origin", "https://github.com/acme/widget.git")
	run(t, root, "update-ref", "refs/remotes/origin/main", "HEAD")
	repo, err := FindRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	return repo, filepath.Join(dir, "worktrees")
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git.Run(dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func commit(t *testing.T, dir, file string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "add", file)
	run(t, dir, "commit", "-q", "-m", file)
}

// opened makes a worktree and opens it in a tab, as the plugin does.
func opened(t *testing.T, repo *Repo, root, id string) *Worktree {
	t.Helper()
	o, err := repo.Create(root, id, "HEAD", "")
	if err != nil {
		t.Fatal(err)
	}
	w, err := Load(o.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Done(o.Op, Tab{Window: "window:" + id}); err != nil {
		t.Fatal(err)
	}
	return w
}

func reload(t *testing.T, w *Worktree) *Worktree {
	t.Helper()
	w, err := Load(w.Path)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestSlug(t *testing.T) {
	for url, want := range map[string]string{
		"git@github.com:acme/widget.git":      "acme/widget",
		"https://github.com/acme/widget":      "acme/widget",
		"https://github.com/acme/widget.git/": "acme/widget",
		"ssh://git@host:22/acme/widget.git":   "acme/widget",
		"":                                    "local/repo",
		"/srv/widget.git":                     "srv/widget",
	} {
		if got := slug(url, "/x/repo"); got != want {
			t.Errorf("slug(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestWhere(t *testing.T) {
	repo, root := newRepo(t)
	p, err := repo.Where(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Exists || p.Branch != p.ID || !strings.HasSuffix(p.Path, "/acme/widget/"+p.ID) {
		t.Errorf("Where = %+v", p)
	}
	if _, err := repo.Where(root, "../x"); err == nil {
		t.Error("an ID with .. was taken")
	}
	if _, err := repo.Where("relative", "x"); err == nil {
		t.Error("a relative root was taken")
	}
}

func TestCreateTaken(t *testing.T) {
	repo, root := newRepo(t)
	opened(t, repo, root, "one")
	if _, err := repo.Create(root, "one", "HEAD", ""); !errors.Is(err, ErrTaken) {
		t.Errorf("the same ID again: %v", err)
	}
	run(t, repo.Root, "branch", "two")
	if _, err := repo.Create(root, "two", "HEAD", ""); !errors.Is(err, ErrTaken) {
		t.Errorf("an existing branch: %v", err)
	}
}

func TestOpening(t *testing.T) {
	repo, root := newRepo(t)
	o, err := repo.Create(root, "one", "HEAD", "dev")
	if err != nil {
		t.Fatal(err)
	}
	w, err := Load(o.Path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Reopen(); !errors.Is(err, ErrBusy) {
		t.Errorf("reopened while being opened: %v", err)
	}
	if v, _ := w.Judge(JudgeOptions{}); v.Result != DontTouch {
		t.Errorf("judged while being opened: %+v", v)
	}
	if err := w.Check(o.Op); err != nil {
		t.Error(err)
	}
	if err := w.Done("other", Tab{Window: "w"}); !errors.Is(err, ErrNotOurs) {
		t.Errorf("done by another operation: %v", err)
	}
	if err := w.Done(o.Op, Tab{Window: "w1", Session: "s", Instance: "i"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Check(o.Op); !errors.Is(err, ErrNotOurs) {
		t.Errorf("checked after done: %v", err)
	}

	again, err := w.Reopen()
	if err != nil || !again.Reopened || again.Label != "dev" {
		t.Fatalf("reopen = %+v, %v", again, err)
	}
	if err := w.Cancel(again.Op); err != nil {
		t.Fatal(err)
	}
	list, err := repo.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if e := list[0]; !e.Owned || e.Tab != "w1" || e.Label != "dev" || e.Opening {
		t.Errorf("after cancel: %+v", e)
	}
}

func TestStaleMark(t *testing.T) {
	repo, root := newRepo(t)
	o, err := repo.Create(root, "one", "HEAD", "")
	if err != nil {
		t.Fatal(err)
	}
	w, _ := Load(o.Path)
	defer func(d time.Duration) { staleAfter = d }(staleAfter)
	staleAfter = 0
	again, err := w.Reopen()
	if err != nil {
		t.Fatal(err)
	}
	// The late operation records nothing
	if err := w.Done(o.Op, Tab{Window: "late"}); !errors.Is(err, ErrNotOurs) {
		t.Errorf("the replaced operation: %v", err)
	}
	if err := w.Done(again.Op, Tab{Window: "w"}); err != nil {
		t.Error(err)
	}
}

func TestJudge(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, w *Worktree)
		want   Result
		reason string
	}{
		{"clean", func(*testing.T, *Worktree) {}, Removable, ""},
		{"ignored files", func(t *testing.T, w *Worktree) {
			_ = os.WriteFile(filepath.Join(w.Path, ".gitignore"), []byte("*.log\n"), 0o644)
			run(t, w.Path, "add", ".gitignore")
			run(t, w.Path, "commit", "-q", "-m", "ignore")
			run(t, w.Path, "push", "-q", ".", "HEAD:refs/heads/elsewhere")
			_ = os.WriteFile(filepath.Join(w.Path, "x.log"), nil, 0o644)
		}, Removable, ""},
		{"untracked", func(t *testing.T, w *Worktree) {
			_ = os.WriteFile(filepath.Join(w.Path, "new"), nil, 0o644)
		}, WorkRemains, "uncommitted"},
		{"assume-unchanged", func(t *testing.T, w *Worktree) {
			commit(t, w.Path, "a")
			run(t, w.Path, "push", "-q", ".", "HEAD:refs/heads/elsewhere")
			run(t, w.Path, "update-index", "--assume-unchanged", "a")
		}, WorkRemains, "told not to show"},
		{"commit only on its branch", func(t *testing.T, w *Worktree) {
			commit(t, w.Path, "a")
		}, WorkRemains, "no other branch"},
		{"commit only on its renamed branch", func(t *testing.T, w *Worktree) {
			commit(t, w.Path, "a")
			run(t, w.Path, "branch", "-m", "feature")
		}, WorkRemains, "no other branch"},
		{"commit on another branch", func(t *testing.T, w *Worktree) {
			commit(t, w.Path, "a")
			run(t, w.Path, "push", "-q", ".", "HEAD:refs/heads/elsewhere")
		}, Removable, ""},
		{"locked", func(t *testing.T, w *Worktree) {
			run(t, w.Repo.Root, "worktree", "lock", w.Path)
		}, DontTouch, "locked"},
		{"in use", func(t *testing.T, w *Worktree) {
			cmd := exec.Command("sleep", "30")
			cmd.Dir = w.Path
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		}, DontTouch, "another process"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, root := newRepo(t)
			w := opened(t, repo, root, "one")
			tc.change(t, w)
			v, err := reload(t, w).Judge(JudgeOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if v.Result != tc.want || !strings.Contains(v.Reason, tc.reason) || !v.Owned {
				t.Errorf("Judge = %+v, want %s (%s)", v, tc.want, tc.reason)
			}
		})
	}
}

func TestNotOurs(t *testing.T) {
	repo, root := newRepo(t)
	path := filepath.Join(root, "by-hand")
	run(t, repo.Root, "worktree", "add", "-q", "-b", "by-hand", path)
	w, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	// It can be opened, and is never removed
	o, err := w.Reopen()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Done(o.Op, Tab{Window: "w"}); err != nil {
		t.Fatal(err)
	}
	r, err := reload(t, w).Reclaim(ReclaimOptions{Tab: "w"})
	if err != nil || r.Result != DontTouch || r.Owned || r.Removed {
		t.Errorf("Reclaim = %+v, %v", r, err)
	}
	if list, _ := repo.List(); list[0].Kept != "" {
		t.Errorf("a reason was recorded for a worktree not ours: %+v", list[0])
	}
}

func TestReclaim(t *testing.T) {
	branches := func(t *testing.T, repo *Repo) string {
		return run(t, repo.Root, "branch", "--format=%(refname:short)")
	}

	t.Run("removes it and its branch", func(t *testing.T) {
		repo, root := newRepo(t)
		w := opened(t, repo, root, "one")
		r, err := w.Reclaim(ReclaimOptions{Tab: "window:one"})
		if err != nil || !r.Removed || !r.BranchDeleted || r.Branch != "one" {
			t.Fatalf("Reclaim = %+v, %v", r, err)
		}
		if _, err := os.Stat(w.Path); !os.IsNotExist(err) {
			t.Error("the directory is still there")
		}
		if b := branches(t, repo); b != "main" {
			t.Errorf("branches left: %q", b)
		}
	})

	t.Run("removes the files Git ignores with it", func(t *testing.T) {
		repo, root := newRepo(t)
		w := opened(t, repo, root, "one")
		_ = os.WriteFile(filepath.Join(w.Path, ".gitignore"), []byte("*.log\n"), 0o644)
		run(t, w.Path, "add", ".gitignore")
		run(t, w.Path, "commit", "-q", "-m", "ignore")
		run(t, w.Path, "push", "-q", ".", "HEAD:refs/heads/elsewhere")
		_ = os.WriteFile(filepath.Join(w.Path, "x.log"), nil, 0o644)
		if r, err := w.Reclaim(ReclaimOptions{Tab: "window:one"}); err != nil || !r.Removed {
			t.Fatalf("Reclaim = %+v, %v", r, err)
		}
	})

	t.Run("follows a renamed branch", func(t *testing.T) {
		repo, root := newRepo(t)
		w := opened(t, repo, root, "one")
		commit(t, w.Path, "a")
		run(t, w.Path, "branch", "-m", "feature")
		run(t, w.Path, "push", "-q", ".", "HEAD:refs/heads/elsewhere")
		r, err := reload(t, w).Reclaim(ReclaimOptions{Tab: "window:one"})
		if err != nil || !r.Removed || !r.BranchDeleted || r.Branch != "feature" {
			t.Fatalf("Reclaim = %+v, %v", r, err)
		}
		if b := branches(t, repo); b != "elsewhere\nmain" {
			t.Errorf("branches left: %q", b)
		}
	})

	t.Run("leaves a branch not renamed from it", func(t *testing.T) {
		repo, root := newRepo(t)
		w := opened(t, repo, root, "one")
		run(t, w.Path, "checkout", "-q", "-b", "other")
		run(t, w.Path, "branch", "-D", "one")
		r, err := reload(t, w).Reclaim(ReclaimOptions{Tab: "window:one"})
		if err != nil || !r.Removed || r.Branch != "" || r.BranchDeleted {
			t.Fatalf("Reclaim = %+v, %v", r, err)
		}
		if b := branches(t, repo); b != "main\nother" {
			t.Errorf("branches left: %q", b)
		}
	})

	t.Run("leaves a branch made later under its first name", func(t *testing.T) {
		repo, root := newRepo(t)
		w := opened(t, repo, root, "one")
		run(t, w.Path, "branch", "-m", "feature")
		time.Sleep(1100 * time.Millisecond) // the reflog keeps whole seconds
		run(t, repo.Root, "branch", "one", "main")
		r, err := reload(t, w).Reclaim(ReclaimOptions{Tab: "window:one"})
		if err != nil || !r.Removed || r.Branch != "feature" || !r.BranchDeleted {
			t.Fatalf("Reclaim = %+v, %v", r, err)
		}
		if b := branches(t, repo); b != "main\none" {
			t.Errorf("branches left: %q", b)
		}
	})

	t.Run("lets its own ref go once the work is seen elsewhere", func(t *testing.T) {
		repo, root := newRepo(t)
		w := opened(t, repo, root, "one")
		commit(t, w.Path, "a")
		run(t, w.Path, "checkout", "-q", "--detach")
		run(t, w.Path, "push", "-q", ".", "HEAD:refs/heads/backup")
		r, err := reload(t, w).Reclaim(ReclaimOptions{Tab: "window:one"})
		if err != nil || !r.Removed || r.Held != "" {
			t.Fatalf("Reclaim = %+v, %v", r, err)
		}
		if refs := run(t, repo.Root, "for-each-ref", "refs/rex-workspaces"); refs != "" {
			t.Errorf("refs left: %q", refs)
		}
	})

	t.Run("leaves a copy of it", func(t *testing.T) {
		repo, root := newRepo(t)
		w := opened(t, repo, root, "one")
		run(t, w.Path, "branch", "-m", "feature")
		run(t, repo.Root, "branch", "-c", "feature", "one")
		r, err := reload(t, w).Reclaim(ReclaimOptions{Tab: "window:one"})
		if err != nil || r.Branch != "feature" || !r.BranchDeleted {
			t.Fatalf("Reclaim = %+v, %v", r, err)
		}
		if b := branches(t, repo); b != "main\none" {
			t.Errorf("branches left: %q", b)
		}
	})

	t.Run("keeps a branch checked out elsewhere", func(t *testing.T) {
		repo, root := newRepo(t)
		w := opened(t, repo, root, "one")
		run(t, w.Path, "checkout", "-q", "--detach")
		run(t, repo.Root, "checkout", "-q", "one")
		r, err := reload(t, w).Reclaim(ReclaimOptions{Tab: "window:one"})
		if err != nil || !r.Removed || r.BranchDeleted || !strings.Contains(r.BranchKept, "checked out") {
			t.Fatalf("Reclaim = %+v, %v", r, err)
		}
	})

	t.Run("without a tab, only a worktree that has none", func(t *testing.T) {
		repo, root := newRepo(t)
		w := opened(t, repo, root, "one")
		if r, err := w.Reclaim(ReclaimOptions{}); err != nil || r.Removed || r.Skipped == "" {
			t.Fatalf("Reclaim = %+v, %v", r, err)
		}
		o, _ := repo.Create(root, "two", "HEAD", "")
		two, _ := Load(o.Path)
		_ = two.Cancel(o.Op)
		if r, err := two.Reclaim(ReclaimOptions{}); err != nil || !r.Removed {
			t.Fatalf("Reclaim = %+v, %v", r, err)
		}
	})

	t.Run("keeps a branch with commits only on it", func(t *testing.T) {
		repo, root := newRepo(t)
		w := opened(t, repo, root, "one")
		commit(t, w.Path, "a")
		run(t, w.Path, "checkout", "-q", "--detach", "HEAD~")
		r, err := reload(t, w).Reclaim(ReclaimOptions{Tab: "window:one"})
		if err != nil || !r.Removed || r.BranchDeleted || r.BranchKept == "" {
			t.Fatalf("Reclaim = %+v, %v", r, err)
		}
	})

	t.Run("records why it was kept", func(t *testing.T) {
		repo, root := newRepo(t)
		w := opened(t, repo, root, "one")
		_ = os.WriteFile(filepath.Join(w.Path, "new"), nil, 0o644)
		r, err := w.Reclaim(ReclaimOptions{Tab: "window:one"})
		if err != nil || r.Removed || r.Result != WorkRemains {
			t.Fatalf("Reclaim = %+v, %v", r, err)
		}
		list, _ := repo.List()
		if !strings.Contains(list[0].Kept, "uncommitted") || list[0].KeptAt.IsZero() {
			t.Errorf("List = %+v", list[0])
		}
		// Opening it again forgets the reason
		o, _ := w.Reopen()
		_ = w.Done(o.Op, Tab{Window: "w2"})
		if list, _ := repo.List(); list[0].Kept != "" {
			t.Errorf("after reopening: %+v", list[0])
		}
	})

	t.Run("leaves a worktree opened in another tab since", func(t *testing.T) {
		repo, root := newRepo(t)
		w := opened(t, repo, root, "one")
		o, _ := w.Reopen()
		_ = w.Done(o.Op, Tab{Window: "window:new"})
		r, err := w.Reclaim(ReclaimOptions{Tab: "window:one"})
		if err != nil || r.Removed || r.Skipped == "" {
			t.Fatalf("Reclaim = %+v, %v", r, err)
		}
	})
}

func TestNotAWorktree(t *testing.T) {
	repo, root := newRepo(t)
	if _, err := Load(repo.Root); err == nil {
		t.Error("the main checkout was taken as a worktree")
	}
	// A directory where a worktree would be, that Git doesn't know
	p, _ := repo.Where(root, "stray")
	_ = os.MkdirAll(p.Path, 0o755)
	if _, err := repo.Create(root, "stray", "HEAD", ""); !errors.Is(err, ErrTaken) {
		t.Errorf("Create over a stray directory: %v", err)
	}
	if _, err := repo.Worktree(p.Path); err == nil {
		t.Error("a stray directory was taken as a worktree")
	}
}
