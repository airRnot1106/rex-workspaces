package watch

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/babarot/rex-workspaces/internal/workspace"
)

// Options say which session to watch, and how.
type Options struct {
	Repo    *workspace.Repo
	Session string
	Rex     CLI
	// The version of this program: a watcher of another version is
	// replaced, as it may not read what this one writes
	Version string
	// How long to wait for the processes of a closed tab to end
	Wait time.Duration
}

// files are the watcher's lock, which it holds for as long as it runs and
// which says its process and version, and its log.
func (o Options) files() (lock, logs string) {
	name := "rex-workspaces-watch-" + strings.NewReplacer(":", "-", "/", "-").Replace(o.Session)
	return filepath.Join(o.Repo.Common, name+".lock"), filepath.Join(o.Repo.Common, name+".log")
}

// Ensure starts a watcher for the session, unless one of this version runs.
// The watcher is detached from the caller (a new session, as setsid), so
// that it outlives the action and the pane that started it. Returns whether
// one was started.
func Ensure(o Options) (bool, error) {
	lockPath, logPath := o.files()
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return true, spawn(o, logPath)
	} else if !errors.Is(err, syscall.EWOULDBLOCK) {
		return false, err
	}

	// One runs: the lock is held, so the process it names is that one
	data, _ := os.ReadFile(lockPath)
	pid, version, _ := strings.Cut(strings.TrimSpace(string(data)), " ")
	if version == o.Version {
		return false, nil
	}
	// The process the lock names may have ended and its ID gone to another
	// process: only one that is this session's watcher is stopped
	if p, err := strconv.Atoi(pid); err == nil && p > 0 && isWatcher(p, o.Session) {
		_ = syscall.Kill(p, syscall.SIGTERM)
	}
	for deadline := time.Now().Add(5 * time.Second); ; {
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
			break
		}
		if time.Now().After(deadline) {
			return false, fmt.Errorf("the watcher of version %q doesn't stop", version)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return true, spawn(o, logPath)
}

// isWatcher says whether the process is a watcher of the session.
func isWatcher(pid int, session string) bool {
	out, err := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return false
	}
	f := strings.Fields(string(out))
	return len(f) > 1 && filepath.Base(f[0]) == "rex-workspaces" && f[1] == "watch" &&
		strings.Contains(string(out), " --session "+session+" ")
}

func spawn(o Options, logPath string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	logs, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer logs.Close()
	args := []string{"watch", "-C", o.Repo.Root, "--session", o.Session, "--rex", o.Rex.Bin,
		"--wait", o.Wait.String()}
	if o.Rex.Server != "" {
		args = append(args, "--rex-server", o.Rex.Server)
	}
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = logs, logs
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// Serve is the watcher: it takes the session's lock, or ends at once when
// another watcher has it, and follows the session until it is gone.
func Serve(o Options) error {
	lockPath, _ := o.files()
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil
		}
		return err
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(f, "%d %s\n", os.Getpid(), o.Version); err != nil {
		return err
	}

	// Detached, it has no terminal to lose; SIGTERM is how it is replaced
	signal.Ignore(syscall.SIGHUP)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	logger := log.New(os.Stderr, "", log.LstdFlags)
	logger.Printf("watching %s for %s (version %s)", o.Session, o.Repo.Root, o.Version)
	w := &Watcher{Rex: o.Rex, Repo: repo{o.Repo, o.Wait}, Session: o.Session, Log: logger}
	err = w.Run(ctx)
	logger.Printf("done: %v", err)
	return err
}

type repo struct {
	*workspace.Repo
	wait time.Duration
}

func (r repo) Reclaim(path, tab string, confirm func() error) (workspace.Reclaimed, error) {
	w, err := r.Worktree(path)
	if err != nil {
		return workspace.Reclaimed{}, err
	}
	return w.Reclaim(workspace.ReclaimOptions{Tab: tab, Wait: r.wait, Confirm: confirm})
}
