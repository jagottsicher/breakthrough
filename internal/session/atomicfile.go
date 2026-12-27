package session

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// WriteFileAtomic replaces path's content in one step (temp file plus
// rename in the same directory), so neither a crash nor a second running
// instance can ever leave, or see, a half-written file. perm applies to
// the resulting file even if path already existed with other bits.
//
// A path that is a symlink — a config file kept in a dotfiles repository,
// say — has its target replaced and stays a symlink; renaming over the
// link itself would silently cut that connection.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(tmpPath, perm)
	}
	if err == nil {
		err = os.Rename(tmpPath, path)
	}
	if err != nil {
		_ = os.Remove(tmpPath)
	}
	return err
}

// fileLockTimeout bounds how long WithFileLock waits. Every holder only
// reads and rewrites one small file, so a longer wait means something is
// wrong — and the caller is often the UI goroutine.
const fileLockTimeout = 2 * time.Second

// flock is a var so a test can stand in for a filesystem without locks.
var flock = syscall.Flock

// WithFileLock runs fn while holding an exclusive lock for path, so a
// load-modify-save cycle in one breakthrough instance can't overwrite
// what another one saved in between. The lock lives in its own
// path+".lock" file: path itself is replaced on every save, which would
// leave two instances holding locks on two different files. The kernel
// drops the lock when its holder exits, however it exits.
func WithFileLock(path string, fn func() error) error {
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }() // also releases the lock

	deadline := time.Now().Add(fileLockTimeout)
	for {
		err := flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return fn()
		}
		if err == syscall.ENOTSUP || err == syscall.ENOSYS || err == syscall.ENOLCK || err == syscall.EINVAL {
			// A filesystem without locks (some network or FUSE homes):
			// saving unprotected beats not being able to save at all.
			return fn()
		}
		if err != syscall.EWOULDBLOCK && err != syscall.EINTR {
			return fmt.Errorf("locking %s: %w", path, err)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s is locked by another breakthrough instance", path)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
