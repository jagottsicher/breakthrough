package search

import (
	"archive/tar"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// runBounded runs req and fails t if the search hasn't finished by
// itself within a few seconds — most tests in this file exist because
// some input used to hang a search forever, which would otherwise only
// show up as the whole test binary timing out minutes later.
func runBounded(t *testing.T, req Request) ([]Result, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	results, errs := Run(ctx, req)
	var got []Result
	for r := range results {
		got = append(got, r)
	}
	err := <-errs
	if ctx.Err() != nil {
		t.Fatalf("search did not finish on its own; results so far: %d", len(got))
	}
	return got, err
}

func mustRun(t *testing.T, req Request) []Result {
	t.Helper()
	got, err := runBounded(t, req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return got
}

// writeFiles creates one file per name/content pair under dir.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func assertPaths(t *testing.T, got []Result, want ...string) {
	t.Helper()
	sort.Strings(want)
	if g := paths(got); strings.Join(g, "\n") != strings.Join(want, "\n") {
		t.Errorf("paths = %q, want %q", g, want)
	}
}

// TestRunArchiveMemberNameIsNeverACommandLineOption: a tar member's own
// name is untrusted input. It used to be passed to tar(1) as an
// argument, so a member called "--use-compress-program=..." ran an
// arbitrary command just by searching a directory containing it.
func TestRunArchiveMemberNameIsNeverACommandLineOption(t *testing.T) {
	dir, cwd := t.TempDir(), t.TempDir()
	t.Chdir(cwd)
	tarPath := makePlainTarContentFixture(t, dir, "evil.tar", []tarMember{
		{`--use-compress-program=sh -c "touch PWNED" x`, "needle\n"},
	})

	got := mustRun(t, Request{Pattern: "needle", Scope: dir, Mode: ModeKeyword, Content: ContentGrep, IncludeCompressed: true})
	assertPaths(t, got, tarPath)
	if _, err := os.Stat(filepath.Join(cwd, "PWNED")); err == nil {
		t.Error("the archive member's name was executed as a tar option")
	}
}

// TestRunContentSearchFindsArchiveMembersWithGlobCharacters: unzip(1)
// treats a member argument as a glob, so "a[1].txt" matched nothing.
func TestRunContentSearchFindsArchiveMembersWithGlobCharacters(t *testing.T) {
	dir := t.TempDir()
	zipPath := makeZipContentFixture(t, dir, "m.zip", "a[1].txt", "needle\n")

	for _, name := range []string{"", "*.txt"} {
		got := mustRun(t, Request{Pattern: "needle", NamePattern: name, Scope: dir, Mode: ModeKeyword, Content: ContentGrep, IncludeCompressed: true})
		if len(got) != 1 || got[0].Path != zipPath || got[0].ArchiveMember != "a[1].txt" {
			t.Errorf("NamePattern %q: got %+v, want one hit in %s -> a[1].txt", name, got, zipPath)
		}
	}
}

func TestRunContentSearchSurvivesVeryLongMatchingLine(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"a.min.js": "needle" + strings.Repeat("x", 3<<20) + "\nneedle again\n",
		"b.txt":    "needle\n",
	})

	got := mustRun(t, Request{Pattern: "needle", Scope: dir, Mode: ModeKeyword, Content: ContentGrep})
	assertPaths(t, got, filepath.Join(dir, "a.min.js"), filepath.Join(dir, "a.min.js"), filepath.Join(dir, "b.txt"))
	for _, r := range got {
		if len(r.Text) > maxMatchText {
			t.Errorf("Text of %s:%d is %d bytes, want at most %d", r.Path, r.Line, len(r.Text), maxMatchText)
		}
	}
}

func TestRunFirstHitStopsInsideLargeArchiveMember(t *testing.T) {
	big := "needle\n" + strings.Repeat("filler\n", 1<<19)
	members := []tarMember{{"big.txt", big}, {"after.txt", "needle\n"}}
	for name, build := range map[string]func(dir string){
		"tar":    func(dir string) { makePlainTarContentFixture(t, dir, "a.tar", members) },
		"tar.gz": func(dir string) { makeTarGzContentFixture(t, dir, "a.tar.gz", members) },
		"zip":    func(dir string) { makeZipContentFixtureMulti(t, dir, "a.zip", members) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			build(dir)
			got := mustRun(t, Request{Pattern: "needle", Scope: dir, Mode: ModeKeyword, Content: ContentGrep, FirstHit: true, IncludeCompressed: true})
			if len(got) != 2 {
				t.Errorf("got %d results, want one per member: %+v", len(got), got)
			}
		})
	}
	t.Run("gz", func(t *testing.T) {
		dir := t.TempDir()
		makeCompressedFixture(t, dir, "big.txt.gz", "gzip", big)
		got := mustRun(t, Request{Pattern: "needle", Scope: dir, Mode: ModeKeyword, Content: ContentGrep, FirstHit: true, IncludeCompressed: true})
		assertPaths(t, got, filepath.Join(dir, "big.txt.gz"))
	})
}

// TestRunContentSearchSkipsSpecialFiles: opening a FIFO nobody writes to
// blocks forever, whichever name it carries.
func TestRunContentSearchSkipsSpecialFiles(t *testing.T) {
	requireTool(t, "mkfifo")
	dir := t.TempDir()
	for _, name := range []string{"a.log", "a.log.gz", "a.zip", "a.tar"} {
		if out, err := exec.Command("mkfifo", filepath.Join(dir, name)).CombinedOutput(); err != nil {
			t.Fatalf("mkfifo: %v: %s", err, out)
		}
	}
	writeFiles(t, dir, map[string]string{"b.log": "needle\n"})

	for _, name := range []string{"", "*.log"} {
		got := mustRun(t, Request{Pattern: "needle", NamePattern: name, Scope: dir, Mode: ModeKeyword, Content: ContentGrep, IncludeCompressed: true})
		assertPaths(t, got, filepath.Join(dir, "b.log"))
	}
	mustRun(t, Request{Pattern: "*", Scope: dir, Mode: ModeGlob, IncludeArchives: true})
}

// TestRunNamePatternMatchesFilesNotDirectories: a directory whose name
// matched used to be grepped recursively, reporting files whose own name
// didn't match and duplicating those whose name did.
func TestRunNamePatternMatchesFilesNotDirectories(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"logs/other.bin":   "needle\n",
		"logs/sub/log.txt": "needle\n",
	})
	got := mustRun(t, Request{Pattern: "needle", NamePattern: "*log*", Scope: dir, Mode: ModeKeyword, Content: ContentGrep})
	assertPaths(t, got, filepath.Join(dir, "logs/sub/log.txt"))
}

func TestRunContentSearchPathWithColonOrNewline(t *testing.T) {
	dir := t.TempDir()
	names := []string{"dump-10:30:00.log", "a:b.txt", "new\nline.txt"}
	var want []string
	for _, n := range names {
		writeFiles(t, dir, map[string]string{n: "x\nneedle: y\n"})
		want = append(want, filepath.Join(dir, n))
	}
	got := mustRun(t, Request{Pattern: "needle", Scope: dir, Mode: ModeKeyword, Content: ContentGrep})
	assertPaths(t, got, want...)
	for _, r := range got {
		if r.Line != 2 || r.Text != "needle: y" {
			t.Errorf("%q: Line=%d Text=%q, want 2 and %q", r.Path, r.Line, r.Text, "needle: y")
		}
	}
}

func TestRunContentSearchHonoursRecursiveAndFollowSymlinks(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	writeFiles(t, dir, map[string]string{"top.txt": "needle\n", "sub/deep.txt": "needle\n"})
	writeFiles(t, outside, map[string]string{"linked.txt": "needle\n"})
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	// A loop back to the start must neither hang nor duplicate anything.
	if err := os.Symlink(dir, filepath.Join(dir, "sub", "loop")); err != nil {
		t.Fatal(err)
	}
	top, deep, linked := filepath.Join(dir, "top.txt"), filepath.Join(dir, "sub/deep.txt"), filepath.Join(dir, "link/linked.txt")

	req := Request{Pattern: "needle", Scope: dir, Mode: ModeKeyword, Content: ContentGrep}
	assertPaths(t, mustRun(t, req), top, deep)
	req.NonRecursive = true
	assertPaths(t, mustRun(t, req), top)
	req.NonRecursive, req.FollowSymlinks = false, true
	assertPaths(t, mustRun(t, req), top, deep, linked)
}

// TestRunIgnoreDirsNeverPrunesTheStartDirectory: with "Skip hidden" on,
// searching in ~/.config itself used to find nothing at all.
func TestRunIgnoreDirsNeverPrunesTheStartDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".config")
	writeFiles(t, dir, map[string]string{"app/a.txt": "needle\n", ".cache/b.txt": "needle\n"})
	want := filepath.Join(dir, "app/a.txt")

	assertPaths(t, mustRun(t, Request{Pattern: "needle", Scope: dir, Mode: ModeKeyword, Content: ContentGrep, IgnoreDirs: []string{".*"}}), want)
	assertPaths(t, mustRun(t, Request{Pattern: "*.txt", Scope: dir, Mode: ModeGlob, IgnoreDirs: []string{".*"}}), want)
}

// TestRunStartDirectoryMayBeASymlink: without -L, find doesn't descend
// into a symlink given as its own start path.
func TestRunStartDirectoryMayBeASymlink(t *testing.T) {
	real := t.TempDir()
	writeFiles(t, real, map[string]string{"sub/a.txt": "needle\n"})
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(link, "sub/a.txt")
	assertPaths(t, mustRun(t, Request{Pattern: "needle", Scope: link, Mode: ModeKeyword, Content: ContentGrep}), want)
	assertPaths(t, mustRun(t, Request{Pattern: "*.txt", Scope: link, Mode: ModeGlob}), want)
}

func TestRunReportsInvalidRegex(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.txt": "foo(bar\n"})
	for name, req := range map[string]Request{
		"content":  {Pattern: "foo(", Scope: dir, Mode: ModeRegex, Content: ContentGrep},
		"filename": {Pattern: "foo(", Scope: dir, Mode: ModeRegex},
		"both":     {Pattern: "foo", NamePattern: "foo(", NameMode: ModeRegex, Scope: dir, Mode: ModeRegex, Content: ContentGrep},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := runBounded(t, req); err == nil || !strings.Contains(err.Error(), "regular expression") {
				t.Errorf("err = %v, want one naming the invalid regular expression", err)
			}
		})
	}
	// The same text as a keyword is perfectly fine.
	assertPaths(t, mustRun(t, Request{Pattern: "foo(", Scope: dir, Mode: ModeKeyword, Content: ContentGrep}), filepath.Join(dir, "a.txt"))
}

// TestRunIncludeArchivesSkipsGitGlobalHeader: "git archive" tarballs
// start with a pax_global_header record, which is no member at all.
func TestRunIncludeArchivesSkipsGitGlobalHeader(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "a.tar"))
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(f)
	for _, h := range []*tar.Header{
		{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": "abc"}},
		{Typeflag: tar.TypeReg, Name: "global.txt", Mode: 0o644},
	} {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	got := mustRun(t, Request{Pattern: "*global*", Scope: dir, Mode: ModeGlob, IncludeArchives: true})
	if len(got) != 1 || got[0].ArchiveMember != "global.txt" {
		t.Errorf("got %+v, want only global.txt", got)
	}
}

// TestRunContentSearchWithoutGrepNull covers a grep without --null
// (busybox): slower, but with the very same results.
func TestRunContentSearchWithoutGrepNull(t *testing.T) {
	original := grepSupportsNull
	grepSupportsNull = func() bool { return false }
	t.Cleanup(func() { grepSupportsNull = original })

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a:1:b.txt": "x\nneedle\n", "c.txt": "nothing\n"})
	got := mustRun(t, Request{Pattern: "needle", Scope: dir, Mode: ModeKeyword, Content: ContentGrep})
	assertPaths(t, got, filepath.Join(dir, "a:1:b.txt"))
	if len(got) == 1 && got[0].Line != 2 {
		t.Errorf("Line = %d, want 2", got[0].Line)
	}
}
