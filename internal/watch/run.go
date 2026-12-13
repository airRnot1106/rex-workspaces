package watch

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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

	// How often a watcher reads which version is wanted; 2 seconds when zero
	wantEvery time.Duration
	// How often questions are read and answers looked for; 200ms when zero
	askEvery time.Duration
}

func or(d, otherwise time.Duration) time.Duration {
	if d == 0 {
		return otherwise
	}
	return d
}

// files are the watcher's lock, which it holds for as long as it runs and
// which says its version; the version wanted, which a watcher of another
// version reads and ends on; and its log.
func (o Options) files() (lock, want, logs string) {
	name := o.name()
	return name + ".lock", name + ".want", name + ".log"
}

func (o Options) name() string {
	return filepath.Join(o.Repo.Common,
		"rex-workspaces-watch-"+strings.NewReplacer(":", "-", "/", "-").Replace(o.Session))
}

// WaitSeen asks the watcher running now whether it has seen the tab, so that
// it will judge it when it closes, and waits for its answer. The question
// carries a token made for it, and only a watcher that reads it answers, so
// nothing a watcher that has ended left behind can pass for an answer.
func WaitSeen(o Options, tab string, timeout time.Duration) error {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return err
	}
	token := hex.EncodeToString(b[:])
	ask, answer := o.name()+".ask."+token, o.name()+".seen."+token
	defer os.Remove(ask)
	defer os.Remove(answer)
	// Only a watcher of this version answers: one being replaced by it may
	// end before it takes in the tab's close
	if err := writeFile(ask, o.Version+"\n"+tab); err != nil {
		return err
	}
	for deadline := time.Now().Add(timeout); ; {
		if _, err := os.Stat(answer); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the watcher hasn't seen tab %s", tab)
		}
		time.Sleep(or(o.askEvery, 200*time.Millisecond))
	}
}

// answer answers the questions asked of the watcher (WaitSeen) about tabs it
// has seen, until ctx is done. A watcher that is being replaced answers none.
func answer(ctx context.Context, o Options, seen func() []string) {
	_, wantPath, _ := o.files()
	dir, prefix := filepath.Dir(o.name()), filepath.Base(o.name())+".ask."
	for ctx.Err() == nil {
		entries, _ := os.ReadDir(dir)
		tabs := seen()
		replaced := wanted(wantPath) != "" && wanted(wantPath) != o.Version
		for _, e := range entries {
			token, ok := strings.CutPrefix(e.Name(), prefix)
			if !ok || strings.Contains(token, ".") {
				continue
			}
			ask := filepath.Join(dir, e.Name())
			// One whose asker was killed
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > time.Minute {
				_ = os.Remove(ask)
				_ = os.Remove(o.name() + ".seen." + token)
				continue
			}
			data, err := os.ReadFile(ask)
			version, tab, _ := strings.Cut(strings.TrimSpace(string(data)), "\n")
			if err == nil && !replaced && version == o.Version && slices.Contains(tabs, tab) {
				_ = writeFile(o.name()+".seen."+token, "")
			}
		}
		sleep(ctx, or(o.askEvery, 200*time.Millisecond))
	}
}

// sleep waits for d, or until ctx is done.
func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// Ensure starts a watcher for the session, unless one of this version runs.
// The watcher is detached from the caller (a new session, as setsid), so
// that it outlives the action and the pane that started it. A watcher of
// another version is sent no signal, as the process ID it had may have gone
// to another process: it sees that this version is wanted and ends, and the
// one started here takes its place. Returns whether one was started.
func Ensure(o Options) (bool, error) {
	lockPath, wantPath, logPath := o.files()
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	} else if !errors.Is(err, syscall.EWOULDBLOCK) {
		return false, err
	} else if running(lockPath) == o.Version {
		return false, nil
	}
	if err := writeFile(wantPath, o.Version); err != nil {
		return false, err
	}
	return true, spawn(o, logPath)
}

// running is the version of the watcher holding the lock, as it wrote it.
func running(lockPath string) string {
	data, _ := os.ReadFile(lockPath)
	return strings.TrimSpace(string(data))
}

// wanted is the version an action last started a watcher of.
func wanted(wantPath string) string {
	data, _ := os.ReadFile(wantPath)
	return strings.TrimSpace(string(data))
}

// writeFile replaces the file at path whole. The file written first has a
// name of its own, as actions starting a watcher at once write .want together.
func writeFile(path, content string) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(content + "\n"); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(0o644); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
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

// Serve is the watcher: it takes the session's lock and follows the session
// until it is gone, or another version is wanted. While another watcher has
// the lock it waits for it to end, unless that one is of its own version or
// it is itself no longer wanted.
func Serve(o Options) error {
	lockPath, wantPath, _ := o.files()
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	same := false
	for deadline := time.Now().Add(time.Minute); ; {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return err
		}
		// The lock may be held for a moment by an action checking it, with
		// the version a watcher that ended wrote: only one seen twice runs
		if running(lockPath) == o.Version {
			if same {
				return nil
			}
			same = true
		} else {
			same = false
		}
		if wanted(wantPath) != o.Version {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the watcher of version %q doesn't end", running(lockPath))
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := f.WriteAt([]byte(o.Version+"\n"), 0); err != nil {
		return err
	}

	// Detached, it has no terminal to lose
	signal.Ignore(syscall.SIGHUP)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	ctx, replaced := context.WithCancel(ctx)
	defer replaced()
	go func() {
		for ctx.Err() == nil {
			if v := wanted(wantPath); v != "" && v != o.Version {
				log.Printf("version %s is wanted", v)
				replaced()
				return
			}
			sleep(ctx, or(o.wantEvery, 2*time.Second))
		}
	}()
	logger := log.New(os.Stderr, "", log.LstdFlags)
	logger.Printf("watching %s for %s (version %s)", o.Session, o.Repo.Root, o.Version)
	var mu sync.Mutex
	var seen []string
	go answer(ctx, o, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return seen
	})
	w := &Watcher{Rex: o.Rex, Repo: repo{o.Repo, o.Wait}, Session: o.Session, Log: logger,
		Seen: func(tabs []string) {
			mu.Lock()
			defer mu.Unlock()
			seen = tabs
		}}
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
