package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// lockWait is how long Lock waits for another rex-workspaces to finish.
var lockWait = 30 * time.Second

// Lock holds the repository's lock until unlock is called. Making, opening and
// removing a worktree, and writing why one was kept, all happen under it, so a
// worktree can't be opened while it is being judged and removed.
func (r *Repo) Lock() (unlock func(), err error) {
	path := filepath.Join(r.Common, "rex-workspaces.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(lockWait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			f.Close()
			if errors.Is(err, syscall.EWOULDBLOCK) {
				return nil, fmt.Errorf("another rex-workspaces holds %s", path)
			}
			return nil, err
		}
		time.Sleep(50 * time.Millisecond)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}
