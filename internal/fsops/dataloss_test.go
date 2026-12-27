//go:build unix

package fsops

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// tree returns every file below dir with its content, keyed by its path
// relative to dir; directories are listed with a trailing slash.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		switch {
		case rel == ".":
		case d.IsDir():
			found[rel+"/"] = ""
		case d.Type().IsRegular():
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			found[rel] = string(content)
		default:
			found[rel] = d.Type().String()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func assertTree(t *testing.T, dir string, want map[string]string) {
	t.Helper()
	got := tree(t, dir)
	for path, content := range want {
		if have, ok := got[path]; !ok || have != content {
			t.Errorf("%s = %q (exists: %v), want %q", path, have, ok, content)
		}
	}
	for path := range got {
		if _, ok := want[path]; !ok {
			t.Errorf("unexpected %s left behind", path)
		}
	}
}

func mustMkdirAll(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

// within5s fails t if f doesn't return in time, for what used to hang.
func within5s(t *testing.T, f func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- f() }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("still not finished after 5s")
		return nil
	}
}

// TestReplacingADirectoryWithItsOwnChildIsRefused covers "project/project",
// the usual result of unpacking an archive, pasted one level up:
// replacing the outer one deleted the inner one along with it.
func TestReplacingADirectoryWithItsOwnChildIsRefused(t *testing.T) {
	for name, transfer := range map[string]func(src, dst string) error{
		"copy": func(src, dst string) error {
			return Copy(src, dst, CopyOptions{Force: true, Mode: ReplaceEntirely})
		},
		"move": func(src, dst string) error {
			return Move(src, dst, MoveOptions{Force: true, Mode: ReplaceEntirely})
		},
		"move following symlinks": func(src, dst string) error {
			return MoveFollowingSymlinks(src, dst, MoveOptions{Force: true, Mode: ReplaceEntirely})
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			mustMkdirAll(t, filepath.Join(dir, "project", "project"))
			mustWriteFile(t, filepath.Join(dir, "project", "project", "f"), "important")
			before := tree(t, dir)

			if err := transfer(filepath.Join(dir, "project", "project"), filepath.Join(dir, "project")); err == nil {
				t.Error("want an error")
			}
			assertTree(t, dir, before)
		})
	}
}

// TestMergingADirectoryIntoItsOwnParent: fine as long as nothing in it has
// its own name; otherwise the merge writes into the source, which a move
// then deletes.
func TestMergingADirectoryIntoItsOwnParent(t *testing.T) {
	merge := MoveOptions{Force: true, Mode: MergeInto}
	for name, move := range map[string]func(string, string, MoveOptions) error{
		"move": Move, "move following symlinks": MoveFollowingSymlinks,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			inner := filepath.Join(dir, "a", "a")
			mustMkdirAll(t, inner)
			mustWriteFile(t, filepath.Join(inner, "f"), "f")
			if err := move(inner, filepath.Join(dir, "a"), merge); err != nil {
				t.Fatalf("harmless merge: %v", err)
			}
			assertTree(t, dir, map[string]string{"a/": "", "a/f": "f"})

			mustMkdirAll(t, filepath.Join(inner, "a"))
			mustWriteFile(t, filepath.Join(inner, "a", "f"), "deep")
			before := tree(t, dir)
			if err := move(inner, filepath.Join(dir, "a"), merge); err == nil {
				t.Error("merging over itself: want an error")
			}
			assertTree(t, dir, before)
		})
	}
}

// TestOverlapsSeesThroughSymlinkedParents: "link/f" and "real/f" are one
// file, so overwriting one with the other deleted it.
func TestOverlapsSeesThroughSymlinkedParents(t *testing.T) {
	dir := t.TempDir()
	mustMkdirAll(t, filepath.Join(dir, "real", "sub"))
	mustWriteFile(t, filepath.Join(dir, "real", "f"), "only copy")
	if err := os.Symlink("real", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}

	if err := Copy(filepath.Join(dir, "real", "f"), filepath.Join(dir, "link", "f"), CopyOptions{Force: true}); err == nil {
		t.Error("copy onto itself through a link: want an error")
	}
	if err := Move(filepath.Join(dir, "real", "sub"), filepath.Join(dir, "link", "sub"), MoveOptions{Force: true, Mode: ReplaceEntirely}); err == nil {
		t.Error("move onto itself through a link: want an error")
	}
	assertTree(t, dir, map[string]string{"link": "L---------", "real/": "", "real/sub/": "", "real/f": "only copy"})

	if Overlaps(filepath.Join(dir, "real", "f"), filepath.Join(dir, "link")) {
		t.Error("replacing the link itself is not an overlap")
	}
}

// TestOverlapsTreatsNamesStartingWithDotsAsNames: "a/..b" is inside a.
func TestOverlapsTreatsNamesStartingWithDotsAsNames(t *testing.T) {
	if !Overlaps("/x/a", "/x/a/..b") {
		t.Error("/x/a/..b is inside /x/a")
	}
	if Overlaps("/x/a", "/x/..b") {
		t.Error("/x/..b is not inside /x/a")
	}
}

// TestMergeRefusesALinkBackIntoTheSource: dst/sub points at src/sub, so
// merging writes src's files over themselves.
func TestMergeRefusesALinkBackIntoTheSource(t *testing.T) {
	for _, move := range []bool{false, true} {
		dir := t.TempDir()
		mustMkdirAll(t, filepath.Join(dir, "src", "sub"))
		mustMkdirAll(t, filepath.Join(dir, "dst"))
		mustWriteFile(t, filepath.Join(dir, "src", "sub", "f"), "only copy")
		if err := os.Symlink("../src/sub", filepath.Join(dir, "dst", "sub")); err != nil {
			t.Fatal(err)
		}
		before := tree(t, dir)

		src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
		var err error
		if move {
			err = Move(src, dst, MoveOptions{Force: true, Mode: MergeInto})
		} else {
			err = Copy(src, dst, CopyOptions{Force: true, Mode: MergeInto})
		}
		if err == nil {
			t.Errorf("move=%v: want an error", move)
		}
		assertTree(t, dir, before)
	}
}

// TestFailedOverwriteKeepsTheOldVersion: whatever goes wrong while
// overwriting, the old file or directory must still be there, and no
// temporary one next to it.
func TestFailedOverwriteKeepsTheOldVersion(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read files without read permission")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	for name, opts := range map[string]CopyOptions{
		"unreadable": {Force: true, Mode: ReplaceEntirely},
		"cancelled":  {Force: true, Mode: ReplaceEntirely, Ctx: cancelled},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			mustMkdirAll(t, filepath.Join(dir, "src"))
			mustMkdirAll(t, filepath.Join(dir, "dst", "d"))
			mustWriteFile(t, filepath.Join(dir, "src", "f"), "new")
			mustWriteFile(t, filepath.Join(dir, "dst", "f"), "old")
			mustWriteFile(t, filepath.Join(dir, "dst", "d", "extra"), "old")
			before := tree(t, dir)
			if name == "unreadable" {
				if err := os.Chmod(filepath.Join(dir, "src", "f"), 0); err != nil {
					t.Fatal(err)
				}
			}

			if err := Copy(filepath.Join(dir, "src", "f"), filepath.Join(dir, "dst", "f"), opts); err == nil {
				t.Error("file: want an error")
			}
			if err := Copy(filepath.Join(dir, "src"), filepath.Join(dir, "dst"), opts); err == nil {
				t.Error("directory: want an error")
			}
			if err := os.Chmod(filepath.Join(dir, "src", "f"), 0o644); err != nil {
				t.Fatal(err)
			}
			assertTree(t, dir, before)
		})
	}
}

// TestSuccessfulReplaceLeavesNothingBehind is the other half: no old
// version stays around under its temporary name.
func TestSuccessfulReplaceLeavesNothingBehind(t *testing.T) {
	for _, move := range []bool{false, true} {
		dir := t.TempDir()
		mustMkdirAll(t, filepath.Join(dir, "src"))
		mustMkdirAll(t, filepath.Join(dir, "dst"))
		mustWriteFile(t, filepath.Join(dir, "src", "f"), "new")
		mustWriteFile(t, filepath.Join(dir, "dst", "f"), "old")
		mustWriteFile(t, filepath.Join(dir, "dst", "extra"), "old")

		src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
		want := map[string]string{"dst/": "", "dst/f": "new"}
		var err error
		if move {
			err = Move(src, dst, MoveOptions{Force: true, Mode: ReplaceEntirely})
		} else {
			err = Copy(src, dst, CopyOptions{Force: true, Mode: ReplaceEntirely})
			want["src/"], want["src/f"] = "", "new"
		}
		if err != nil {
			t.Fatalf("move=%v: %v", move, err)
		}
		assertTree(t, dir, want)
	}
}

// TestCopyRecreatesANamedPipe used to wait forever for a writer.
func TestCopyRecreatesANamedPipe(t *testing.T) {
	dir := t.TempDir()
	mustMkdirAll(t, filepath.Join(dir, "src"))
	if err := syscall.Mkfifo(filepath.Join(dir, "src", "pipe"), 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	err := within5s(t, func() error {
		return Copy(filepath.Join(dir, "src"), filepath.Join(dir, "dst"), CopyOptions{})
	})
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(filepath.Join(dir, "dst", "pipe")); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
		t.Errorf("dst/pipe is not a named pipe: %v, %v", fi, err)
	}
}

func TestCopyRefusesADevice(t *testing.T) {
	err := within5s(t, func() error {
		return Copy("/dev/zero", filepath.Join(t.TempDir(), "zero"), CopyOptions{})
	})
	if err == nil || !strings.Contains(err.Error(), "device") {
		t.Errorf("error = %v, want one naming the reason", err)
	}
}

func TestHashRefusesANamedPipe(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	if err := within5s(t, func() error { _, err := Hash(context.Background(), pipe, nil); return err }); err == nil {
		t.Error("want an error")
	}
}

func TestCopyFollowingSymlinksStopsAtACycle(t *testing.T) {
	dir := t.TempDir()
	mustMkdirAll(t, filepath.Join(dir, "src"))
	if err := os.Symlink(".", filepath.Join(dir, "src", "loop")); err != nil {
		t.Fatal(err)
	}
	if err := Copy(filepath.Join(dir, "src"), filepath.Join(dir, "dst"), CopyOptions{FollowSymlinks: true}); err == nil {
		t.Error("want an error")
	}
	if _, err := os.Lstat(filepath.Join(dir, "dst", "loop", "loop")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the cycle was descended into: %v", err)
	}
}

func TestCopyDirectoryModes(t *testing.T) {
	for _, mode := range []os.FileMode{0o555, 0o775 | os.ModeSetgid, 0o777 | os.ModeSticky} {
		for _, skipAttributes := range []bool{false, true} {
			dir := t.TempDir()
			src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
			mustMkdirAll(t, src)
			mustWriteFile(t, filepath.Join(src, "f"), "x")
			if err := os.Chmod(src, mode); err != nil {
				t.Fatal(err)
			}
			err := Copy(src, dst, CopyOptions{SkipAttributes: skipAttributes})
			fi, statErr := os.Stat(dst)
			_ = os.Chmod(src, 0o755) // so t.TempDir can clean up
			_ = os.Chmod(dst, 0o755)
			if err != nil || statErr != nil {
				t.Errorf("%v: %v, %v", mode, err, statErr)
				continue
			}
			if !skipAttributes && fi.Mode()&^os.ModeDir != mode {
				t.Errorf("mode = %v, want %v", fi.Mode()&^os.ModeDir, mode)
			}
			if fi.Mode().Perm()&^mode.Perm() != 0 {
				t.Errorf("copy grants %v, more than the original's %v", fi.Mode().Perm(), mode.Perm())
			}
		}
	}
}

// TestChownRecursiveLeavesLinkTargetsAlone: a dangling link is the one way
// to see this without being root, since following it fails.
func TestChownRecursiveLeavesLinkTargetsAlone(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("nowhere", filepath.Join(dir, "dangling")); err != nil {
		t.Fatal(err)
	}
	if err := ChownRecursive(dir, os.Getuid(), os.Getgid()); err != nil {
		t.Errorf("the link was followed: %v", err)
	}
}

// TestTrashRoundTripOfDifficultNames: a 250 byte name left the file in the
// trash without a record; a line break or a space at the end was lost.
func TestTrashRoundTripOfDifficultNames(t *testing.T) {
	for _, name := range []string{
		strings.Repeat("n", 250), strings.Repeat("ü", 125),
		"line\nbreak", "trailing ", "\"quoted\"", "a = b # c", "inv\xffalid",
	} {
		dir := t.TempDir()
		trashDir := filepath.Join(dir, "trash")
		src := filepath.Join(dir, name)
		if err := os.WriteFile(src, []byte("x"), 0o644); err != nil {
			t.Logf("%q: not possible on this filesystem: %v", name, err)
			continue
		}
		if _, err := MoveToTrash(src, trashDir); err != nil {
			t.Errorf("%q: MoveToTrash: %v", name, err)
			continue
		}
		items, err := ListTrash(trashDir)
		if err != nil || len(items) != 1 || items[0].OriginalPath != src {
			t.Errorf("%q: ListTrash = %+v, %v", name, items, err)
			continue
		}
		if err := RestoreFromTrash(items[0], trashDir); err != nil {
			t.Errorf("%q: RestoreFromTrash: %v", name, err)
		}
		if _, err := os.Lstat(src); err != nil {
			t.Errorf("%q: not restored: %v", name, err)
		}
	}
}

func TestFailedMoveToTrashLeavesNoRecord(t *testing.T) {
	trashDir := t.TempDir()
	if _, err := MoveToTrash(filepath.Join(t.TempDir(), "missing"), trashDir); err == nil {
		t.Fatal("want an error")
	}
	if records, _ := os.ReadDir(trashInfoDir(trashDir)); len(records) != 0 {
		t.Errorf("record left behind: %v", records)
	}
}

// TestTrashEntriesWithoutARecord are emptied like all others, but never
// make the quota delete something that can still be restored.
func TestTrashEntriesWithoutARecord(t *testing.T) {
	dir := t.TempDir()
	trashDir := filepath.Join(dir, "trash")
	mustWriteFile(t, filepath.Join(dir, "good"), "x")
	if _, err := MoveToTrash(filepath.Join(dir, "good"), trashDir); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(trashFilesDir(trashDir), "orphan"), strings.Repeat("x", 5000))

	original := fetchDiskUsageForQuota
	defer func() { fetchDiskUsageForQuota = original }()
	fetchDiskUsageForQuota = func(string) (DiskUsage, bool) { return DiskUsage{UsedBytes: 500, AvailBytes: 500}, true }
	if result, err := PruneTrash(trashDir, PruneTrashOptions{QuotaPercent: 10}); err != nil || result.Removed() != 0 {
		t.Errorf("PruneTrash = %+v, %v, want nothing removed", result, err)
	}

	if n, err := CountTrash(trashDir); err != nil || n != 2 {
		t.Errorf("CountTrash = %d, %v, want 2", n, err)
	}
	if n, err := EmptyTrash(trashDir); err != nil || n != 2 {
		t.Errorf("EmptyTrash = %d, %v, want 2", n, err)
	}
	if n, _ := CountTrash(trashDir); n != 0 {
		t.Errorf("%d entries left after emptying", n)
	}
}

func TestFormatStrftimeKeepsLiteralText(t *testing.T) {
	at := time.Date(2026, 3, 4, 15, 6, 7, 0, time.UTC)
	for format, want := range map[string]string{
		"v1-%Y":           "v1-2026",
		"Jan 2 %d.%-m.%y": "Jan 2 04.3.26",
		"100%%":           "100%",
		"%H%M%S":          "150607",
	} {
		if got, err := FormatStrftime(format, at); err != nil || got != want {
			t.Errorf("FormatStrftime(%q) = %q, %v, want %q", format, got, err, want)
		}
	}
	if _, err := FormatStrftime("%Q", at); err == nil {
		t.Error("unknown directive: want an error")
	}
}

// TestRecursiveChmodKeepsSpecialBits: a shared directory's setgid bit is
// not something either recursive variant was asked to change.
func TestRecursiveChmodKeepsSpecialBits(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "shared")
	file := filepath.Join(sub, "f")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sub, 0o700|os.ModeSetgid); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(file, 0o700|os.ModeSetuid); err != nil {
		t.Fatal(err)
	}

	if err := ChmodDirsRecursive(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ChmodFilesRecursive(root, 0o644); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{sub: 0o755 | os.ModeSetgid, file: 0o644 | os.ModeSetuid} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode() &^ os.ModeDir; got != want {
			t.Errorf("%s: mode %v, want %v", path, got, want)
		}
	}
}
