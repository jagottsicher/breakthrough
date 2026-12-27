//go:build unix

package replace

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Error(err)
	}
	return string(data)
}

func previewOne(t *testing.T, path string) []FileChange {
	t.Helper()
	changes, skipped, err := Preview([]string{path}, "s/foo/bar/", false, nil)
	if err != nil || len(changes) != 1 {
		t.Fatalf("Preview: %d changes, skipped %v, err %v; want one change", len(changes), skipped, err)
	}
	return changes
}

func TestApplyRefusesAFileEditedSinceThePreview(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	write(t, file, "foo\n")
	changes := previewOne(t, file)
	write(t, file, "foo\nedited meanwhile\n")

	applied, err := Apply(changes, true)
	if err == nil || applied != 0 {
		t.Errorf("Apply = %d, %v; want a refusal", applied, err)
	}
	if got := read(t, file); got != "foo\nedited meanwhile\n" {
		t.Errorf("file = %q, want the newer edit kept", got)
	}
	if _, err := os.Lstat(file + ".bak"); !os.IsNotExist(err) {
		t.Errorf("a refused file got a backup, stat err = %v", err)
	}
}

func TestApplyNeverOverwritesAnExistingBackup(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	write(t, file, "foo\n")
	write(t, file+".bak", "precious")

	if _, err := Apply(previewOne(t, file), true); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := read(t, file+".bak"); got != "precious" {
		t.Errorf(".bak = %q, want it untouched", got)
	}
	if got := read(t, file+".bak.1"); got != "foo\n" {
		t.Errorf(".bak.1 = %q, want the original content", got)
	}
}

func TestApplyWritesThroughASymlink(t *testing.T) {
	dir := t.TempDir()
	target, link := filepath.Join(dir, "target"), filepath.Join(dir, "link")
	write(t, target, "foo\n")
	if err := os.Symlink("target", link); err != nil {
		t.Fatal(err)
	}

	if _, err := Apply(previewOne(t, link), false); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got, err := os.Readlink(link); err != nil || got != "target" {
		t.Errorf("link = %q, %v; want it to still point at target", got, err)
	}
	if got := read(t, target); got != "bar\n" {
		t.Errorf("target = %q, want the replacement", got)
	}
}

// TestApplyFileSelectedTwice: a file and a symlink to it both selected
// is one change, not a conflict of the second with the first.
func TestApplyFileSelectedTwice(t *testing.T) {
	dir := t.TempDir()
	target, link := filepath.Join(dir, "target"), filepath.Join(dir, "link")
	write(t, target, "foo\n")
	if err := os.Symlink("target", link); err != nil {
		t.Fatal(err)
	}
	changes := append(previewOne(t, target), previewOne(t, link)...)
	if applied, err := Apply(changes, false); err != nil || applied != 2 {
		t.Errorf("Apply = %d, %v; want 2, nil", applied, err)
	}
	if got := read(t, target); got != "bar\n" {
		t.Errorf("target = %q", got)
	}
}

func TestPreviewSkipsANamedPipe(t *testing.T) {
	dir := t.TempDir()
	fifo, link := filepath.Join(dir, "fifo"), filepath.Join(dir, "link")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	if err := os.Symlink("fifo", link); err != nil {
		t.Fatal(err)
	}

	result := make(chan map[string]string, 1)
	go func() {
		_, skipped, _ := Preview([]string{fifo, link}, "s/foo/bar/", false, nil)
		result <- skipped
	}()
	select {
	case skipped := <-result:
		if skipped[fifo] == "" || skipped[link] == "" {
			t.Errorf("skipped = %v, want both the pipe and the link to it", skipped)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Preview blocked on a named pipe")
	}
}
