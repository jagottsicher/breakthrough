package replace

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// FileChange is one file Preview found sed would actually alter.
type FileChange struct {
	Path   string
	Before []byte
	After  []byte
}

// binarySniffLen mirrors grep -I's own general approach (used throughout
// internal/search) of only looking at a leading chunk, not the whole
// file, to decide whether something looks like binary content.
const binarySniffLen = 8000

// LooksBinary reports whether data contains a NUL byte in its first
// binarySniffLen bytes — the same heuristic grep -I uses to decide what
// counts as text. Running sed against a real binary file could corrupt
// it unpredictably, so Preview skips anything this reports true for
// entirely rather than attempting it. Exported so internal/compare can
// ask the identical question before offering a text diff, rather than
// growing a second, possibly-drifting binary sniff of its own.
func LooksBinary(data []byte) bool {
	n := len(data)
	if n > binarySniffLen {
		n = binarySniffLen
	}
	return bytes.IndexByte(data[:n], 0) >= 0
}

// LooksBinaryFile is LooksBinary against a file on disk — reads only
// the leading binarySniffLen bytes, not the whole file: unlike Preview
// (which needs the full content anyway to run sed against it), a
// caller just deciding "should I offer a diff for this pair" has no
// other reason to pull a possibly large file into memory at all.
func LooksBinaryFile(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()

	buf := make([]byte, binarySniffLen)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, err
	}
	return LooksBinary(buf[:n]), nil
}

// Preview runs script (see BuildScript) against each of paths and
// returns one FileChange per file sed actually altered — a directory, an
// unreadable path, or a file that looks binary is left out of changes
// and instead recorded (by path) in skipped, so the caller can still
// tell the user about those rather than have them silently vanish from
// the review list; a file sed left byte-for-byte unchanged is left out
// of both, the same way a content search only reports real matches.
//
// A bad sed script (e.g. a syntax error) fails identically for every
// file, so the first such failure stops Preview immediately (returned as
// err) rather than repeating the same message once per file.
//
// onProgress, if non-nil, is called once per path, after it's been
// looked at (whether it ended up in changes, skipped, or was left out
// as unchanged) — the same "here's what I just looked at" contract
// internal/search's own Request.OnProgress has, letting a caller (see
// internal/ui's Sed Replace dialog) show a live "N of M files" status
// without Preview needing to know anything about how that's displayed.
func Preview(paths []string, script string, extendedRegex bool, onProgress func(path string)) (changes []FileChange, skipped map[string]string, err error) {
	skipped = map[string]string{}

	for _, path := range paths {
		if onProgress != nil {
			onProgress(path)
		}
		// Stat, not Lstat: a link is judged by what it leads to.
		fi, statErr := os.Stat(path)
		if statErr != nil {
			skipped[path] = statErr.Error()
			continue
		}
		if fi.IsDir() {
			skipped[path] = "is a directory"
			continue
		}
		if !fi.Mode().IsRegular() {
			// Reading a named pipe would block until something writes to it.
			skipped[path] = "is not a regular file"
			continue
		}

		before, readErr := os.ReadFile(path)
		if readErr != nil {
			skipped[path] = readErr.Error()
			continue
		}
		if LooksBinary(before) {
			skipped[path] = "looks like a binary file"
			continue
		}

		after, sedErr := RunSed(script, extendedRegex, before)
		if sedErr != nil {
			return nil, nil, sedErr
		}

		if !bytes.Equal(before, after) {
			changes = append(changes, FileChange{Path: path, Before: before, After: after})
		}
	}

	return changes, skipped, nil
}

// Apply writes each change's After back to its Path, atomically (temp
// file plus rename in the same directory, preserving the original
// file's mode — the same pattern internal/config's SetKey already uses
// for settings files). A symlink stays one: what gets replaced is the
// file it leads to. If backup is true, the original content is written
// to Path+".bak" first (or ".bak.1", ".bak.2", ... — an existing backup
// is never overwritten); a failure to write that backup aborts that one
// file's apply entirely rather than silently proceeding without the
// safety net the caller asked for.
//
// A file whose content is no longer what Preview saw is refused: writing
// After back would silently discard whatever was edited in between.
//
// Keeps going past one file's failure rather than stopping the whole
// batch, so one stuck/permission-denied file doesn't block the rest;
// returns how many files were actually written and the first error
// encountered, if any.
func Apply(changes []FileChange, backup bool) (applied int, err error) {
	var firstErr error
	for _, c := range changes {
		if applyErr := applyOne(c, backup); applyErr != nil {
			if firstErr == nil {
				firstErr = applyErr
			}
			continue
		}
		applied++
	}
	return applied, firstErr
}

func applyOne(c FileChange, backup bool) error {
	target, err := filepath.EvalSymlinks(c.Path)
	if err != nil {
		return err
	}
	fi, err := os.Stat(target)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is no longer a regular file", c.Path)
	}
	current, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	if bytes.Equal(current, c.After) {
		return nil // already applied, e.g. through a link to the same file
	}
	if !bytes.Equal(current, c.Before) {
		return fmt.Errorf("%s has changed since the preview, not overwriting it", c.Path)
	}

	if backup {
		if err := writeBackup(c.Path+".bak", c.Before, fi.Mode()); err != nil {
			return err
		}
	}

	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".breakthrough-sed-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()

	if _, err := tmp.Write(c.After); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Chmod(tmpPath, fi.Mode()); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// writeBackup writes data to a new file at path, or at the first free
// one of path.1, path.2, ... if there already is one.
func writeBackup(path string, data []byte, mode os.FileMode) error {
	name := path
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	for n := 1; errors.Is(err, os.ErrExist); n++ {
		name = fmt.Sprintf("%s.%d", path, n)
		f, err = os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	}
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(name) // half a backup is worse than none
	}
	return err
}
