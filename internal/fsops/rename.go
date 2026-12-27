package fsops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Rename renames the file or directory at path to newName, keeping it in
// the same parent directory. It refuses to rename across directories
// (newName must not contain a path separator — use a future Move
// operation for that) and refuses to silently overwrite an existing
// entry at the destination; the caller (or a future confirmation dialog)
// has to decide about overwrites explicitly. On success it returns the
// new full path.
func Rename(path, newName string) (string, error) {
	if newName == "" {
		return "", fmt.Errorf("fsops: new name must not be empty")
	}
	if strings.ContainsRune(newName, os.PathSeparator) {
		return "", fmt.Errorf("fsops: new name must not contain a path separator: %q", newName)
	}

	dest := filepath.Join(filepath.Dir(path), newName)

	if _, err := os.Lstat(dest); err == nil && !onlyCaseChanges(path, dest) {
		return "", fmt.Errorf("fsops: %s already exists", dest)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	if err := os.Rename(path, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// onlyCaseChanges reports whether dest exists only because the filesystem
// doesn't tell upper from lower case (the default on macOS): it is path
// itself, by the name it is about to get. Being the same file isn't enough,
// since on a case-sensitive filesystem both names can be hard links to one
// file, and then dest has an entry of its own in the directory.
func onlyCaseChanges(path, dest string) bool {
	if !strings.EqualFold(filepath.Base(path), filepath.Base(dest)) {
		return false
	}
	from, err := os.Lstat(path)
	if err != nil {
		return false
	}
	to, err := os.Lstat(dest)
	if err != nil || !os.SameFile(from, to) {
		return false
	}
	entries, err := os.ReadDir(filepath.Dir(dest))
	if err != nil {
		return false
	}
	return !slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == filepath.Base(dest) })
}
