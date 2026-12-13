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
	"slices"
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

// seenPath is where the watcher writes, after each reading, its version and
// the tabs it has seen in Rex, a line each.
func (o Options) seenPath() string { return o.name() + ".seen" }

// WaitSeen waits until the watcher running now, of this version, has seen
// the tab, so that it will judge it when it closes. What a watcher that has
// ended wrote doesn't count: the tab would be closed with nobody to see it.
func WaitSeen(o Options, tab string, timeout time.Duration) error {
	lockPath, _, _ := o.files()
	for deadline := time.Now().Add(timeout); ; {
		data, _ := os.ReadFile(o.seenPath())
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		version, run := held(lockPath)
		if version == o.Version && run != "" && len(lines) > 1 && lines[0] == run &&
			slices.Contains(lines[1:], tab) && locked(lockPath) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the watcher hasn't seen tab %s", tab)
		}
		time.Sleep(200 * time.Millisecond)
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

// held reads what the watcher holding the lock wrote in it: its version,
// and a token of its own run, which it also writes in the tabs it has seen.
func held(lockPath string) (version, run string) {
	data, _ := os.ReadFile(lockPath)
	version, run, _ = strings.Cut(strings.TrimSpace(string(data)), "\n")
	return version, run
}

func running(lockPath string) string {
	version, _ := held(lockPath)
	return version
}

// wanted is the version an action last started a watcher of.
func wanted(wantPath string) string {
	data, _ := os.ReadFile(wantPath)
	return strings.TrimSpace(string(data))
}

// locked says whether a watcher holds the lock.
func locked(lockPath string) bool {
	f, err := os.Open(lockPath)
	if err != nil {
		return false
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.Is(err, syscall.EWOULDBLOCK)
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false
}

func writeFile(path, content string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content+"\n"), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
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
	for deadline := time.Now().Add(time.Minute); ; {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return err
		}
		if running(lockPath) == o.Version || wanted(wantPath) != o.Version {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the watcher of version %q doesn't end", running(lockPath))
		}
		time.Sleep(200 * time.Millisecond)
	}
	_ = os.Remove(o.seenPath())
	run := strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + strconv.Itoa(os.Getpid())
	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := f.WriteAt([]byte(o.Version+"\n"+run+"\n"), 0); err != nil {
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
			time.Sleep(2 * time.Second)
		}
	}()
	logger := log.New(os.Stderr, "", log.LstdFlags)
	logger.Printf("watching %s for %s (version %s)", o.Session, o.Repo.Root, o.Version)
	w := &Watcher{Rex: o.Rex, Repo: repo{o.Repo, o.Wait}, Session: o.Session, Log: logger,
		Seen: func(tabs []string) {
			if err := writeFile(o.seenPath(), strings.Join(append([]string{run}, tabs...), "\n")); err != nil {
				logger.Printf("can't write the tabs seen: %v", err)
			}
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
