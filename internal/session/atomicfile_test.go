package session

import (
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
)

func TestWriteFileAtomicReplacesContentAndMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	if err := os.WriteFile(path, []byte("old and longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(path, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "new" {
		t.Errorf("content = %q, %v, want %q", got, err, "new")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, %v, want 0600", info.Mode(), err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("dir = %v, want no temp file left behind", entries)
	}
}

func TestWriteFileAtomicKeepsASymlink(t *testing.T) {
	target := filepath.Join(t.TempDir(), "dotfile")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "config")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(link, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("link mode = %v, %v, want it to still be a symlink", info.Mode(), err)
	}
	if got, _ := os.ReadFile(target); string(got) != "new" {
		t.Errorf("target content = %q, want %q", got, "new")
	}
}

func TestWithFileLockSerializesItsCallers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := WithFileLock(path, func() error {
				data, _ := os.ReadFile(path)
				return WriteFileAtomic(path, append(data, 'x'), 0o600)
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got, _ := os.ReadFile(path); len(got) != 8 {
		t.Errorf("content = %q, want all 8 updates", got)
	}
}

func TestWithFileLockGivesUpInsteadOfHanging(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	holder, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Close() }()
	if err := syscall.Flock(int(holder.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	ran := false
	if err := WithFileLock(path, func() error { ran = true; return nil }); err == nil || ran {
		t.Errorf("err = %v, ran = %v, want an error without running fn", err, ran)
	}
}

func TestWithFileLockStillSavesWithoutLockSupport(t *testing.T) {
	original := flock
	t.Cleanup(func() { flock = original })
	flock = func(int, int) error { return syscall.ENOLCK }
	ran := false
	if err := WithFileLock(filepath.Join(t.TempDir(), "f"), func() error { ran = true; return nil }); err != nil || !ran {
		t.Errorf("err = %v, ran = %v, want fn to run anyway", err, ran)
	}
}
