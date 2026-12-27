package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var memberTime = time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)

func mustWrite(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Errorf("reading extracted file: %v", err)
	}
	return string(data)
}

// tarOf builds a tar from headers; a regular member's content is its
// own name, so a mixed-up extraction shows.
func tarOf(t *testing.T, headers ...tar.Header) string {
	t.Helper()
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	for _, h := range headers {
		content := ""
		if h.Typeflag == tar.TypeReg || h.Typeflag == tar.TypeCont {
			content = h.Name
		}
		h.Size, h.Mode, h.ModTime = int64(len(content)), 0o644, memberTime
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "a.tar")
	mustWrite(t, path, buf.Bytes(), 0o644)
	return path
}

func listedPaths(t *testing.T, archivePath string) []string {
	t.Helper()
	entries, err := List(archivePath)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	var paths []string
	for _, e := range entries {
		paths = append(paths, e.Path)
	}
	return paths
}

func TestTarHardLinksAreListedAndExtracted(t *testing.T) {
	archivePath := tarOf(t,
		tar.Header{Name: "other/first", Typeflag: tar.TypeReg},
		tar.Header{Name: "d/", Typeflag: tar.TypeDir},
		tar.Header{Name: "d/real", Typeflag: tar.TypeReg},
		tar.Header{Name: "d/link", Typeflag: tar.TypeLink, Linkname: "d/real"},
		tar.Header{Name: "d/chained", Typeflag: tar.TypeLink, Linkname: "./d/link"},
		// Its target isn't among the members being extracted.
		tar.Header{Name: "d/outside", Typeflag: tar.TypeLink, Linkname: "other/first"},
	)

	entries, err := List(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	sizes := map[string]int64{}
	for _, e := range entries {
		sizes[e.Path] = e.Size
	}
	for name, want := range map[string]int64{"d/link": 6, "d/chained": 6, "d/outside": 11} {
		if got, ok := sizes[name]; !ok || got != want {
			t.Errorf("%s listed = %v with size %d, want size %d", name, ok, got, want)
		}
	}

	dest := t.TempDir()
	if err := Extract(archivePath, []Entry{{Path: "d", IsDir: true}}, dest); err != nil {
		t.Fatalf("Extract: %v", err)
	}
	for name, want := range map[string]string{
		"d/real": "d/real", "d/link": "d/real", "d/chained": "d/real", "d/outside": "other/first",
	} {
		if got := mustRead(t, filepath.Join(dest, name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if _, err := os.Lstat(filepath.Join(dest, "other")); !os.IsNotExist(err) {
		t.Errorf("a member nobody asked for was extracted, stat err = %v", err)
	}
}

func TestTarHardLinkWithoutItsTargetIsAnError(t *testing.T) {
	archivePath := tarOf(t,
		tar.Header{Name: "a", Typeflag: tar.TypeLink, Linkname: "b"},
		tar.Header{Name: "b", Typeflag: tar.TypeLink, Linkname: "a"},
		tar.Header{Name: "lost", Typeflag: tar.TypeLink, Linkname: "gone"},
	)
	err := Extract(archivePath, []Entry{{Path: "a"}, {Path: "lost"}}, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "lost:") || !strings.Contains(err.Error(), "a:") {
		t.Errorf("Extract error = %v, want both unusable links named", err)
	}
}

func TestTarContiguousFilesAreExtracted(t *testing.T) {
	archivePath := tarOf(t, tar.Header{Name: "cont", Typeflag: tar.TypeCont})
	if got := listedPaths(t, archivePath); !slices.Equal(got, []string{"cont"}) {
		t.Errorf("listed = %v", got)
	}
	dest := t.TempDir()
	if err := Extract(archivePath, []Entry{{Path: "cont"}}, dest); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, filepath.Join(dest, "cont")); got != "cont" {
		t.Errorf("content = %q", got)
	}
}

func TestTarSparseFilesAreExtracted(t *testing.T) {
	src := t.TempDir()
	file := filepath.Join(src, "sparse")
	mustWrite(t, file, nil, 0o644)
	if err := os.Truncate(file, 1<<20); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := f.WriteString("tail")
	if closeErr := f.Close(); writeErr != nil || closeErr != nil {
		t.Fatal(writeErr, closeErr)
	}
	archivePath := filepath.Join(src, "a.tar")
	if out, err := exec.Command("tar", "--format=gnu", "-S", "-C", src, "-cf", archivePath, "sparse").CombinedOutput(); err != nil {
		t.Skipf("needs GNU tar: %v: %s", err, out)
	}

	if got := listedPaths(t, archivePath); !slices.Equal(got, []string{"sparse"}) {
		t.Errorf("listed = %v", got)
	}
	dest := t.TempDir()
	if err := Extract(archivePath, []Entry{{Path: "sparse"}}, dest); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, filepath.Join(dest, "sparse")); got != strings.Repeat("\x00", 1<<20)+"tail" {
		t.Errorf("content differs, got %d bytes", len(got))
	}
}

func TestListDropsTheArchiveRootItself(t *testing.T) {
	archivePath := tarOf(t,
		tar.Header{Name: "./", Typeflag: tar.TypeDir},
		tar.Header{Name: "./a", Typeflag: tar.TypeReg},
	)
	if got := listedPaths(t, archivePath); !slices.Equal(got, []string{"a"}) {
		t.Errorf("listed = %v, want just a", got)
	}
}

func TestExtractRestoresModificationTimes(t *testing.T) {
	tarPath := tarOf(t,
		tar.Header{Name: "f", Typeflag: tar.TypeReg},
		tar.Header{Name: "l", Typeflag: tar.TypeLink, Linkname: "f"},
	)
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, modified := range map[string]time.Time{"f": memberTime, "undated": {}} {
		m, err := w.CreateHeader(&zip.FileHeader{Name: name, Modified: modified})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(t.TempDir(), "a.zip")
	mustWrite(t, zipPath, buf.Bytes(), 0o644)

	mtime := func(archivePath, name string) time.Time {
		t.Helper()
		dest := t.TempDir()
		if err := Extract(archivePath, []Entry{{Path: name}}, dest); err != nil {
			t.Error(err)
		}
		fi, err := os.Stat(filepath.Join(dest, name))
		if err != nil {
			t.Error(err)
			return time.Time{}
		}
		return fi.ModTime()
	}
	for _, tc := range []struct{ archive, name string }{{tarPath, "f"}, {tarPath, "l"}, {zipPath, "f"}} {
		if got := mtime(tc.archive, tc.name); !got.Equal(memberTime) {
			t.Errorf("%s in %s: mtime = %v, want %v", tc.name, filepath.Base(tc.archive), got, memberTime)
		}
	}
	if got := mtime(zipPath, "undated"); time.Since(got) > time.Hour {
		t.Errorf("a member with no date got %v, want the time of extraction", got)
	}
}

// TestCorruptMemberNeverReplacesAGoodFile covers both formats read in
// Go: a zip member failing its checksum, and a tar cut off mid-member.
func TestCorruptMemberNeverReplacesAGoodFile(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	m, err := w.CreateHeader(&zip.FileHeader{Name: "data", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Write([]byte("QQQQQQQQ")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(dir, "bad.zip")
	mustWrite(t, zipPath, bytes.Replace(buf.Bytes(), []byte("QQQQQQQQ"), []byte("QQQXQQQQ"), 1), 0o644)

	whole, err := os.ReadFile(tarOf(t, tar.Header{Name: "data", Typeflag: tar.TypeReg}))
	if err != nil {
		t.Fatal(err)
	}
	tarPath := filepath.Join(dir, "bad.tar")
	mustWrite(t, tarPath, whole[:514], 0o644) // header block plus half the content

	for _, archivePath := range []string{zipPath, tarPath} {
		dest := t.TempDir()
		mustWrite(t, filepath.Join(dest, "data"), []byte("good"), 0o644)
		if err := Extract(archivePath, []Entry{{Path: "data"}}, dest); err == nil {
			t.Errorf("%s: no error", filepath.Base(archivePath))
		}
		if got := mustRead(t, filepath.Join(dest, "data")); got != "good" {
			t.Errorf("%s: existing file now holds %q", filepath.Base(archivePath), got)
		}
		if got := listExtractedFiles(t, dest); !slices.Equal(got, []string{"data"}) {
			t.Errorf("%s: left behind %v", filepath.Base(archivePath), got)
		}
	}
}

// TestExternalToolsGetNamesAfterTheSwitchTerminator uses stand-ins that
// only record their arguments: a member called "-o..." must reach the
// real tool as a name, never as a switch.
func TestExternalToolsGetNamesAfterTheSwitchTerminator(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("needs /bin/sh")
	}
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "args")
	for _, tool := range []string{"7z", "unrar"} {
		mustWrite(t, filepath.Join(bin, tool), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$ARGS_LOG\"\n"), 0o755)
	}
	t.Setenv("PATH", bin)
	t.Setenv("ARGS_LOG", log)

	for _, archivePath := range []string{"/x/a.7z", "/x/a.rar"} {
		for label, call := range map[string]func() error{
			"list":    func() error { _, err := List(archivePath); return err },
			"extract": func() error { return Extract(archivePath, []Entry{{Path: "-o"}}, t.TempDir()) },
		} {
			if err := call(); err != nil {
				t.Fatalf("%s %s: %v", label, archivePath, err)
			}
			args := strings.Split(strings.TrimSpace(mustRead(t, log)), "\n")
			terminator, archiveAt := slices.Index(args, "--"), slices.Index(args, archivePath)
			if terminator < 0 || archiveAt != terminator+1 {
				t.Errorf("%s %s: args %q, want -- right before the archive", label, archivePath, args)
			}
			if label == "extract" && slices.Index(args, "-o") < terminator {
				t.Errorf("%s: member name before --: %q", archivePath, args)
			}
		}
	}
}
