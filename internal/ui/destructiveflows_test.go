package ui

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/jagottsicher/breakthrough/internal/archive"
	"github.com/jagottsicher/breakthrough/internal/fsops"
	"github.com/jagottsicher/breakthrough/internal/operations"
	"github.com/jagottsicher/breakthrough/internal/remotefs"
	"github.com/jagottsicher/breakthrough/internal/replace"
	"github.com/jagottsicher/breakthrough/internal/rsync"
)

// Every test here pins a flow that used to lose or overwrite data the
// user did not ask to lose. Most run against a real event loop (see
// runApp), since the damage happened across a background goroutine and
// its result coming back.

// runApp runs r's own Application on a simulated screen until the test
// ends. From then on r may only be touched through onUI.
func runApp(t *testing.T, r *Root) {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	screen.SetSize(120, 40)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = r.app.SetScreen(screen).SetRoot(r, true).Run()
	}()
	t.Cleanup(func() {
		r.app.Stop()
		<-done
	})
}

func onUI(r *Root, fn func()) { r.app.QueueUpdate(fn) }

// waitUI polls cond on the UI goroutine until it holds.
func waitUI(t *testing.T, r *Root, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		ok := false
		onUI(r, func() { ok = cond() })
		if ok {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func wantContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Errorf("%s = %q (%v), want %q", path, got, err, want)
	}
}

func wantGone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("%s: err = %v, want it gone", path, err)
	}
}

// pasteAndAnswer pastes item into destDir and gives answer to the conflict.
func pasteAndAnswer(t *testing.T, r *Root, item, destDir string, cut bool, answer conflictResolution) {
	t.Helper()
	runApp(t, r)
	onUI(r, func() {
		r.setClipboard([]string{item}, cut)
		r.startPaste([]string{item}, cut, destDir, false, nil, "", nil, nil)
	})
	waitUI(t, r, "the conflict dialog", func() bool { return r.activePage == pasteConflictPage })
	onUI(r, func() { r.chooseConflictResolution(answer, true) })
	waitUI(t, r, "the paste to finish", func() bool { return r.pasteJob == nil })
}

func TestOverwriteIfSourceNotEmptyLooksInsideFolders(t *testing.T) {
	r, dir, _ := newTestRootWithFile(t)
	src, dst := filepath.Join(dir, "src", "d"), filepath.Join(dir, "dst")
	writeTestFile(t, filepath.Join(src, "empty.txt"), "")
	writeTestFile(t, filepath.Join(src, "full.txt"), "new")
	writeTestFile(t, filepath.Join(src, "sub", "only-in-src.txt"), "added")
	for _, name := range []string{"empty.txt", "full.txt", "only-in-dst.txt"} {
		writeTestFile(t, filepath.Join(dst, "d", name), "old")
	}

	pasteAndAnswer(t, r, src, dst, false, resolveOverwriteIfSourceNotEmpty)

	wantContent(t, filepath.Join(dst, "d", "empty.txt"), "old")
	wantContent(t, filepath.Join(dst, "d", "full.txt"), "new")
	wantContent(t, filepath.Join(dst, "d", "only-in-dst.txt"), "old")
	wantContent(t, filepath.Join(dst, "d", "sub", "only-in-src.txt"), "added")
}

func TestOverwriteIfNewerDecidesPerFileInsideFoldersAndKeepsSkippedSources(t *testing.T) {
	r, dir, _ := newTestRootWithFile(t)
	src, dst := filepath.Join(dir, "src", "d"), filepath.Join(dir, "dst")
	past := time.Now().Add(-time.Hour)
	for _, name := range []string{"src-newer", "dst-newer"} {
		writeTestFile(t, filepath.Join(src, "sub", name), "src")
		writeTestFile(t, filepath.Join(dst, "d", "sub", name), "dst")
	}
	writeTestFile(t, filepath.Join(src, "all", "x"), "src")
	for _, d := range []string{filepath.Join(src, "all", "empty"), filepath.Join(dst, "d", "all", "empty")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(dst, "d", "all", "x"), "dst")
	for _, old := range []string{filepath.Join(dst, "d", "sub", "src-newer"), filepath.Join(src, "sub", "dst-newer"), filepath.Join(dst, "d", "all", "x")} {
		if err := os.Chtimes(old, past, past); err != nil {
			t.Fatal(err)
		}
	}

	pasteAndAnswer(t, r, src, dst, true, resolveOverwriteIfNewer)

	wantContent(t, filepath.Join(dst, "d", "sub", "src-newer"), "src")
	wantGone(t, filepath.Join(src, "sub", "src-newer"))
	wantContent(t, filepath.Join(dst, "d", "sub", "dst-newer"), "dst")
	wantContent(t, filepath.Join(src, "sub", "dst-newer"), "src") // skipped, so not moved
	wantGone(t, filepath.Join(src, "all"))                        // moved completely
}

// remoteTree is a fake server holding files (full path -> content).
func remoteTree(files map[string]string) *fakeRemoteClient {
	c := &fakeRemoteClient{root: "/", entries: map[string][]fsops.Entry{"/": nil}, content: map[string][]byte{}}
	var mkdirAll func(string)
	mkdirAll = func(d string) {
		if _, ok := c.entries[d]; !ok {
			mkdirAll(filepath.Dir(d))
			_ = c.Mkdir(d)
		}
	}
	for p, content := range files {
		mkdirAll(filepath.Dir(p))
		c.content[p] = []byte(content)
		c.entries[filepath.Dir(p)] = append(c.entries[filepath.Dir(p)], fsops.Entry{Name: filepath.Base(p), Type: fsops.TypeFile, Size: int64(len(content))})
	}
	return c
}

func TestRemoteOverwriteRefusesToReplaceTheSourcesOwnParent(t *testing.T) {
	r, _, _ := newTestRootWithFile(t)
	runApp(t, r)
	c := remoteTree(map[string]string{"/p/p/f": "x", "/p/other": "y"})
	job := newPasteTestJob(r, true, "/", 1)
	job.srcClient, job.destClient = c, c

	r.pasteOne(job, "/p/p", "/p", true, fsops.ReplaceEntirely)

	if len(job.errors) != 1 {
		t.Errorf("errors = %v, want one refusal", job.errors)
	}
	if string(c.content["/p/p/f"]) != "x" || string(c.content["/p/other"]) != "y" {
		t.Errorf("content = %q, want both files untouched", c.content)
	}
}

func TestRemoteCutKeepsASourceWithSkippedSymlinks(t *testing.T) {
	r, dir, _ := newTestRootWithFile(t)
	runApp(t, r)
	src := filepath.Join(dir, "d")
	writeTestFile(t, filepath.Join(src, "f"), "x")
	if err := os.Symlink("f", filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	job := newPasteTestJob(r, true, "/", 1)
	job.destClient = remoteTree(nil)

	r.pasteOne(job, src, "/d", false, fsops.ReplaceEntirely)

	if _, err := os.Lstat(filepath.Join(src, "link")); err != nil {
		t.Errorf("the skipped symlink is gone: %v", err)
	}
	if len(job.errors) != 1 || !strings.Contains(job.errors[0].Error(), "kept the original") {
		t.Errorf("errors = %v, want it to say the original was kept", job.errors)
	}
}

func TestCancelledRemoteCutKeepsItsSource(t *testing.T) {
	r, _, file := newTestRootWithFile(t)
	runApp(t, r)
	job := newPasteTestJob(r, true, "/", 1)
	job.destClient = remoteTree(nil)
	orig := runPasteTransferItem
	t.Cleanup(func() { runPasteTransferItem = orig })
	runPasteTransferItem = func(src, dest transferSide, a, b string, force bool, mode fsops.OverwriteMode, f func(string), n func(int64), s *[]string) (bool, error) {
		job.cancel() // the user cancels while the transfer is running
		return orig(src, dest, a, b, force, mode, f, n, s)
	}

	r.pasteOne(job, file, "/a.txt", false, fsops.ReplaceEntirely)

	wantContent(t, file, "hello")
}

func TestSameServerInTwoTabsCountsAsOneMachine(t *testing.T) {
	r := newTestRemoteRoot(t)
	first := r.panel.remote
	r.newTabHere()
	second := remoteTree(nil)
	if err := r.panel.connectRemote(second, remotefs.Connection{Host: "EXAMPLE.com", Port: 22}); err != nil {
		t.Fatal(err)
	}

	if !r.sameServer(first, second) {
		t.Fatal("sameServer = false, want true: same host, user and (default) port")
	}
	if !pasteOverlaps(&pasteJob{srcClient: first, destClient: second, sameServer: true}, "/a/f", "/a/f") {
		t.Error("pasting a file onto itself through a second tab was not recognized")
	}

	r.panel.remoteConn.User = "somebody"
	if r.sameServer(first, second) {
		t.Error("sameServer = true for two different users")
	}
}

func TestPasteOntoItselfThroughAHostAliasIsRefused(t *testing.T) {
	files := map[string]string{"/a/f": "content"}
	here, alias, other := remoteTree(files), remoteTree(files), remoteTree(map[string]string{"/a/f": "something else"})

	if !overlapsThroughAlias(&pasteJob{srcClient: here, destClient: alias}, "/a/f", "/a/f") {
		t.Error("the same file seen through an alias was not recognized")
	}
	if overlapsThroughAlias(&pasteJob{srcClient: here, destClient: other}, "/a/f", "/a/f") {
		t.Error("a different file at the same path on another server was refused")
	}
	if overlapsThroughAlias(&pasteJob{srcClient: here, destClient: alias}, "/a/f", "/b/f") {
		t.Error("two different paths were refused")
	}
}

func TestSedApplyNeverWritesAnEarlierPreview(t *testing.T) {
	r, _, file := newTestRootWithFile(t)
	block := make(chan struct{})
	orig := sedPreviewFunc
	t.Cleanup(func() { sedPreviewFunc = orig })
	t.Cleanup(func() { close(block) })
	sedPreviewFunc = func([]string, string, bool, func(string)) ([]replace.FileChange, map[string]string, error) {
		<-block
		return nil, nil, errors.New("test over")
	}

	for name, leave := range map[string]func(){"cancel": r.closeSedPreview, "back": r.backToSedForm, "rerun": func() {}} {
		r.openSedReplace()
		r.showSedPreviewResult([]replace.FileChange{{Path: file, Before: []byte("hello"), After: []byte("WRONG")}}, nil, nil)
		leave()
		r.sed.FindField.SetText("x")
		r.runSedPreview() // still checking when Apply is pressed

		r.confirmApplySed()

		if r.activePage == confirmPage {
			t.Errorf("%s: Apply offered to write the previous preview's changes", name)
		}
	}
	wantContent(t, file, "hello")
}

func TestQueuedCompressRunsWhereItsTargetsWereChosen(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	isolateUserConfigFile(t)
	r, dir, _ := newTestRootWithFile(t)
	one, two := filepath.Join(dir, "one"), filepath.Join(dir, "two")
	writeTestFile(t, filepath.Join(one, "data.txt"), "RIGHT")
	writeTestFile(t, filepath.Join(two, "data.txt"), "WRONG")
	if err := r.panel.load(one); err != nil {
		t.Fatal(err)
	}
	r.panel.focusRow(1)
	r.compress.Job = &compressJob{ctx: context.Background(), cancel: func() {}}
	r.openCompress()
	r.compress.FormatIndex = archiveFormatIndexByID(compressibleArchiveFormats(), "tar")
	r.compress.OutputName = "backup"
	r.runCompress()
	if err := r.panel.load(two); err != nil {
		t.Fatal(err)
	}
	r.compress.Job = nil
	runApp(t, r)

	onUI(r, r.advanceCompressQueue)
	waitUI(t, r, "the archive", func() bool { return r.compress.Job == nil })

	got, err := exec.Command("tar", "-xOf", filepath.Join(one, "backup.tar"), "data.txt").Output()
	if err != nil || string(got) != "RIGHT" {
		t.Errorf("archived data.txt = %q (%v), want the one it was started for", got, err)
	}
}

// TestCompressReportsAnUnreadableFile pins why no format may go through a
// shell pipe: its exit code would be the compressor's, which is happy.
func TestCompressReportsAnUnreadableFile(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can read everything")
	}
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "d", "secret"), "x")
	if err := os.Chmod(filepath.Join(dir, "d", "secret"), 0); err != nil {
		t.Fatal(err)
	}
	for _, f := range compressibleArchiveFormats() {
		if checkTools(f.compressTools) != nil || f.ext == ".7z" {
			continue
		}
		cmd := exec.Command("/bin/sh", "-c", f.compress(shellQuoteArg(filepath.Join(dir, "out"+f.ext)), []string{"'d'"}))
		cmd.Dir = dir
		if err := cmd.Run(); err == nil {
			t.Errorf("%s: reported success although a file is missing from the archive", f.ext)
		}
	}
}

func TestExtractReportsACorruptArchive(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "f"), strings.Repeat("content ", 1000))
	archivePath := filepath.Join(dir, "a.tar.gz")
	if out, err := exec.Command("tar", "-czf", archivePath, "-C", dir, "f").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	data, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-6] ^= 0xff // gzip's own checksum
	if err := os.WriteFile(archivePath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	format, _ := archiveFormatFor(archivePath)

	if err := exec.Command("/bin/sh", "-c", format.extract(shellQuoteArg(archivePath), shellQuoteArg(t.TempDir()))).Run(); err == nil {
		t.Error("reported success, which would send the original archive to the trash")
	}
}

func TestCompressTreatsOptionLikeNamesAsFiles(t *testing.T) {
	names := []string{"--checkpoint=1", "--checkpoint-action=exec=touch PWNED", "-x", "@list"}
	for _, f := range compressibleArchiveFormats() {
		if checkTools(f.compressTools) != nil {
			continue
		}
		dir := t.TempDir()
		quoted := make([]string, len(names))
		for i, n := range names {
			writeTestFile(t, filepath.Join(dir, n), "x")
			quoted[i] = shellQuoteArg(compressTargetName(filepath.Join(dir, n), dir))
		}
		out := filepath.Join(t.TempDir(), "out"+f.ext)
		cmd := exec.Command("/bin/sh", "-c", f.compress(shellQuoteArg(out), quoted))
		cmd.Dir = dir
		if msg, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v: %s", f.ext, err, msg)
		}
		wantGone(t, filepath.Join(dir, "PWNED"))
		if f.ext == ".tar.zst" {
			continue // archive.List can't read it
		}
		if entries, err := archive.List(out); err != nil || len(entries) != len(names) {
			t.Errorf("%s: archive holds %v (%v), want all of %v", f.ext, entries, err, names)
		}
	}
}

func TestAPanickingExtractKeepsTheOriginalArchive(t *testing.T) {
	r, _, file := newTestRootWithFile(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir()) // the crash log
	runApp(t, r)

	onUI(r, func() {
		r.startCompressJob(compressRequest{
			verb: "Extracting", label: "a", deleteOriginal: file,
			goFunc: func(context.Context) error { panic("boom") },
		})
	})
	waitUI(t, r, "the job to end", func() bool { return r.compress.Job == nil && r.activePage == errorPage })

	wantContent(t, file, "hello")
	if op := r.operations.List()[0]; op.Outcome != operations.OutcomeFailed {
		t.Errorf("Outcome = %v, want failed", op.Outcome)
	}
}

func TestExtractAsksBeforeOverwriting(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	r, dir, file := newTestRootWithFile(t)
	archivePath := filepath.Join(dir, "x.tar.gz")
	if out, err := exec.Command("tar", "-czf", archivePath, "-C", dir, "a.txt").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	writeTestFile(t, file, "my edits")
	if err := r.panel.load(dir); err != nil {
		t.Fatal(err)
	}
	focusRowNamed(t, r.panel, "x.tar.gz")
	runApp(t, r)

	onUI(r, func() { r.extractCurrentArchive(false) })
	waitUI(t, r, "the question", func() bool { return r.activePage == confirmPage })
	onUI(r, func() {
		if got := r.confirmDialog.GetCurrentItem(); got != 1 {
			t.Errorf("preselected item = %d, want Cancel", got)
		}
		r.cancelConfirm()
	})
	waitUI(t, r, "everything to settle", func() bool { return r.compress.Job == nil })
	wantContent(t, file, "my edits")

	onUI(r, func() { r.extractCurrentArchive(false) })
	waitUI(t, r, "the question", func() bool { return r.activePage == confirmPage })
	onUI(r, r.acceptConfirm)
	waitUI(t, r, "the extraction", func() bool { return r.compress.Job == nil })
	wantContent(t, file, "hello")

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	onUI(r, func() { r.extractCurrentArchive(false) })
	waitUI(t, r, "the extraction without a question", func() bool {
		_, err := os.Stat(file)
		return err == nil && r.compress.Job == nil
	})
}

func TestExtractFindsExistingTargetsByTopLevelName(t *testing.T) {
	src, dest := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(src, "sub", "deep", "f"), "x")
	writeTestFile(t, filepath.Join(src, "new"), "x")
	archivePath := filepath.Join(src, "a.tar")
	if out, err := exec.Command("tar", "-cf", archivePath, "-C", src, "./sub", "./new").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	writeTestFile(t, filepath.Join(dest, "sub", "mine"), "x")

	got, err := existingExtractTargets(archivePath, dest)

	if err != nil || len(got) != 1 || got[0] != "sub" {
		t.Errorf("existingExtractTargets = %v (%v), want [sub]", got, err)
	}
}

// TestUploadStageIsNotOvertakenByTheQueue: a job that chains into a second
// stage keeps its place, instead of the queue starting on top of it.
func TestUploadStageIsNotOvertakenByTheQueue(t *testing.T) {
	r, _, _ := newTestRootWithFile(t)
	runApp(t, r)
	var order []string
	stage := func(name string, next func(r *Root)) compressRequest {
		return compressRequest{verb: "Testing", label: name, onSuccess: next, goFunc: func(context.Context) error {
			order = append(order, name)
			return nil
		}}
	}
	onUI(r, func() {
		r.startCompressJob(stage("extract", func(r *Root) { r.startCompressJob(stage("upload", nil)) }))
		r.startCompressJob(stage("queued", nil))
	})
	waitUI(t, r, "all three", func() bool { return r.compress.Job == nil && len(r.compress.Queue) == 0 })

	if got := strings.Join(order, " "); got != "extract upload queued" {
		t.Errorf("order = %q", got)
	}
	for _, op := range r.operations.List() {
		if op.State != operations.StateDone {
			t.Errorf("%s is still listed as %v", op.Source, op.State)
		}
	}
}

func TestExtractToRemoteKeepsTheArchiveIfSymlinksWereSkipped(t *testing.T) {
	r, _, file := newTestRootWithFile(t)
	tempDir := t.TempDir()
	if err := os.Symlink("x", filepath.Join(tempDir, "link")); err != nil {
		t.Fatal(err)
	}
	runApp(t, r)

	onUI(r, func() { r.startExtractUpload(tempDir, &Panel{path: "/", remote: remoteTree(nil)}, file, true) })
	waitUI(t, r, "the upload", func() bool { return r.compress.Job == nil })

	wantContent(t, file, "hello")
	onUI(r, func() {
		if r.activePage != errorPage || !strings.Contains(r.errorView.GetText(true), "1 symlink(s)") {
			t.Errorf("page %q, text %q: want the skipped symlink reported", r.activePage, r.errorView.GetText(true))
		}
	})
}

func TestDuplicateIsRefusedOnARemotePanel(t *testing.T) {
	r := newTestRemoteRoot(t)
	r.panel.focusRow(1)

	r.openDuplicate()

	if r.activePage != errorPage {
		t.Errorf("activePage = %q, want a refusal: the path would be copied on this machine", r.activePage)
	}
}

func TestChmodOnASymlinkShowsAndKeepsTheTargetsMode(t *testing.T) {
	r, dir, file := newTestRootWithFile(t)
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	if err := r.panel.load(dir); err != nil {
		t.Fatal(err)
	}
	focusRowNamed(t, r.panel, "link")

	r.openChmod()
	if r.stagedChmodMode != 0o600 {
		t.Errorf("dialog shows %04o, want the target's 0600", r.stagedChmodMode)
	}
	r.applyChmodDialog()
	wantMode(t, file, 0o600)

	r.target = link
	r.openProperties()
	if r.stagedMode != 0o600 {
		t.Errorf("Properties shows %04o, want the target's 0600", r.stagedMode)
	}
}

func TestChmodRecursiveFollowsTheChosenSymlink(t *testing.T) {
	r, dir, _ := newTestRootWithFile(t)
	sub := filepath.Join(dir, "real", "sub")
	writeTestFile(t, filepath.Join(sub, "f"), "x")
	link := filepath.Join(dir, "link")
	if err := os.Symlink("real", link); err != nil {
		t.Fatal(err)
	}
	r.stagedChmodMode, r.stagedChmodRecursiveDirs = 0o700, true
	r.stagedChmodFilesMode, r.stagedChmodFilesEnabled = 0o600, true

	if err := r.applyChmodToTarget(link); err != nil {
		t.Fatal(err)
	}

	wantMode(t, sub, os.ModeDir|0o700)
	wantMode(t, filepath.Join(sub, "f"), 0o600)
}

func TestPermissionEditorsKeepSetgid(t *testing.T) {
	r, dir, _ := newTestRootWithFile(t)
	shared := filepath.Join(dir, "shared")
	if err := os.Mkdir(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, os.ModeSetgid|0o775); err != nil {
		t.Fatal(err)
	}

	r.chmodTargets, r.stagedChmodMode = []string{shared}, 0o770
	r.applyChmodDialog()
	wantMode(t, shared, os.ModeDir|os.ModeSetgid|0o770)

	r.target = shared
	r.openProperties()
	r.stagedMode = 0o750
	r.savePropertiesEdit()
	wantMode(t, shared, os.ModeDir|os.ModeSetgid|0o750)
}

func wantMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode() != want {
		t.Errorf("%s: mode %v, want %v", path, fi.Mode(), want)
	}
}

func TestChownShortcutAppliesToTheSelectionNotTheLastRightClick(t *testing.T) {
	r, dir, file := newTestRootWithFile(t)
	b, c := filepath.Join(dir, "b.txt"), filepath.Join(dir, "c.txt")
	writeTestFile(t, b, "b")
	writeTestFile(t, c, "c")
	if err := r.panel.load(dir); err != nil {
		t.Fatal(err)
	}
	r.target, r.targetRow = file, 1 // an earlier right-click
	readLog := attachTestActivityLog(t, r)
	confirmBothPickers := func() {
		r.openChown()
		if r.activePage != pickerPage {
			t.Skip("no user list available here")
		}
		for range 2 {
			r.picker.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), nil)
		}
	}

	focusRowNamed(t, r.panel, "b.txt")
	confirmBothPickers()
	if got := readLog(); strings.Contains(got, file) || !strings.Contains(got, b) {
		t.Errorf("log = %q, want only %s changed", got, b)
	}

	r.panel.selected[b], r.panel.selected[c] = true, true
	confirmBothPickers()
	if got := readLog(); !strings.Contains(got, c) {
		t.Errorf("log = %q, want every selected file changed", got)
	}
}

func TestPasteInSearchResultsFollowsTheCursor(t *testing.T) {
	r, dir, _ := newTestRootWithFile(t)
	writeTestFile(t, filepath.Join(dir, "sub", "hit"), "x")
	r.target = filepath.Join(dir, "a.txt") // an earlier right-click
	if err := r.panel.load(filepath.Join(dir, "sub")); err != nil {
		t.Fatal(err)
	}
	r.panel.searchMode = true
	focusRowNamed(t, r.panel, "hit")

	if got, want := r.pasteDestDir(), filepath.Join(dir, "sub"); got != want {
		t.Errorf("pasteDestDir = %q, want %q", got, want)
	}
}

func TestRsyncDeleteAsksFirst(t *testing.T) {
	isolateUserConfigFile(t)
	ep := func(p string) rsync.Endpoint { return rsync.Endpoint{Path: p} }
	for name, c := range map[string]struct {
		job  rsync.Job
		asks bool
	}{
		"plain":              {rsync.Job{Destination: ep("/d")}, false},
		"delete":             {rsync.Job{Destination: ep("/d"), Delete: true}, true},
		"delete dry run":     {rsync.Job{Destination: ep("/d"), Delete: true, DryRun: true}, false},
		"typed delete":       {rsync.Job{Destination: ep("/d"), ExtraArgs: "-v --delete-after"}, true},
		"typed with dry run": {rsync.Job{Destination: ep("/d"), ExtraArgs: "--del -n"}, false},
	} {
		r, _ := newTestRootForRsync(t)
		r.openRsync()
		ran := false
		r.confirmRsyncDelete(c.job, func() { ran = true })
		if asked := r.activePage == confirmPage; asked != c.asks || ran == c.asks {
			t.Errorf("%s: asked = %v, ran = %v, want asked = %v", name, asked, ran, c.asks)
		}
		if !c.asks {
			continue
		}
		if r.confirmDialog.GetCurrentItem() != 1 {
			t.Errorf("%s: Cancel is not preselected", name)
		}
		r.cancelConfirm()
		if ran || r.activePage != rsyncPage {
			t.Errorf("%s: after Cancel ran = %v, page %q, want to be back in the form", name, ran, r.activePage)
		}
	}
}

func TestStopQuestionNeverHitsTheNextJob(t *testing.T) {
	r, _, _ := newTestRootWithFile(t)
	next := func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) }

	newPasteTestJob(r, false, t.TempDir(), 1)
	r.confirmCancelCurrentPaste()
	second := newPasteTestJob(r, false, t.TempDir(), 1) // the first one finished meanwhile
	r.acceptConfirm()
	if second.ctx.Err() != nil {
		t.Error("paste: the question was about the first job, but stopped the second")
	}

	r.requestPastePause()
	third := newPasteTestJob(r, false, t.TempDir(), 1)
	r.cancelPausedPaste()
	if third.ctx.Err() != nil {
		t.Error("paused paste: stopped the next job")
	}
	if r.activePage == pastePausePage {
		t.Error("the pause dialog should have closed")
	}

	ctx, cancel := next()
	r.rsync.Job = &rsyncJob{ctx: ctx, cancel: cancel}
	r.confirmCancelCurrentRsync()
	ctx, cancel = next()
	r.rsync.Job = &rsyncJob{ctx: ctx, cancel: cancel}
	r.acceptConfirm()
	if ctx.Err() != nil {
		t.Error("rsync: stopped the next job")
	}

	ctx, cancel = next()
	r.compress.Job = &compressJob{ctx: ctx, cancel: cancel}
	r.openCompressCancelDialog()
	ctx, cancel = next()
	r.compress.Job = &compressJob{ctx: ctx, cancel: cancel}
	r.runBgJobCancel(r.pendingBgJobCancelCurrent)
	if ctx.Err() != nil {
		t.Error("compress: stopped the next job")
	}
}

// The second shell has job control on, as macOS' own bash 3.2 does even
// without a terminal: every pipeline then gets a process group of its own,
// out of reach of the kill.
func TestCancelKillsEverythingTheJobStarted(t *testing.T) {
	jobControl := filepath.Join(t.TempDir(), "bash-m")
	writeTestFile(t, jobControl, "#!/bin/sh\nexec bash -i -c \"set -m; $3\"\n")
	if err := os.Chmod(jobControl, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, shell := range map[string]string{"sh": "/bin/sh", "job control": jobControl} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("SHELL", shell)
			r, dir, _ := newTestRootWithFile(t)
			runApp(t, r)
			started, finished := filepath.Join(dir, "started"), filepath.Join(dir, "finished")

			onUI(r, func() {
				r.startCompressJob(compressRequest{
					command: "(touch " + shellQuoteArg(started) + "; sleep 2; touch " + shellQuoteArg(finished) + ") | cat",
					workDir: dir,
				})
			})
			waitUI(t, r, "the job to start", func() bool { _, err := os.Stat(started); return err == nil })
			onUI(r, r.cancelCompressJob)
			waitUI(t, r, "the job to end", func() bool { return r.compress.Job == nil })
			time.Sleep(2200 * time.Millisecond)

			wantGone(t, finished)
		})
	}
}

// TestCancelStopsRsyncInEveryShell: zsh with an EXIT trap, for one, gives a
// job on a terminal its own process group, out of reach of the kill.
func TestCancelStopsRsyncInEveryShell(t *testing.T) {
	for _, shell := range []string{"sh", "bash", "zsh", "dash"} {
		t.Run(shell, func(t *testing.T) {
			shellPath, err := exec.LookPath(shell)
			if err != nil {
				t.Skip("not installed")
			}
			home := t.TempDir()
			writeTestFile(t, filepath.Join(home, ".zshrc"), "trap : EXIT\n")
			t.Setenv("HOME", home)
			t.Setenv("ZDOTDIR", home)
			t.Setenv("SHELL", shellPath)
			started, finished := filepath.Join(home, "started"), filepath.Join(home, "finished")
			fake := filepath.Join(home, "bin", "rsync")
			writeTestFile(t, fake, "#!/bin/sh\ntouch "+started+"\nsleep 2\ntouch "+finished+"\n")
			if err := os.Chmod(fake, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", filepath.Dir(fake)+":"+os.Getenv("PATH"))
			r, dir, file := newTestRootWithFile(t)
			runApp(t, r)

			onUI(r, func() {
				r.startRsyncBackground(rsync.Job{Source: rsync.Endpoint{Path: file}, Destination: rsync.Endpoint{Path: dir}}, "")
			})
			waitUI(t, r, "rsync to start", func() bool { _, err := os.Stat(started); return err == nil })
			onUI(r, r.cancelRsyncJob)
			time.Sleep(2500 * time.Millisecond)

			wantGone(t, finished)
		})
	}
}

func TestCancelKeepQueueClosesTheCancelledOperation(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	r, _, _ := newTestRootWithFile(t)
	r.startCompressJob(compressRequest{command: "sleep 5", label: "first"})
	r.startCompressJob(compressRequest{command: "sleep 5", label: "second"})
	r.cancelCompressKeepQueue()
	r.cancelCompressJob()
	r.startRsyncBackground(rsync.Job{Source: rsync.Endpoint{Path: "/first"}, Destination: rsync.Endpoint{Path: t.TempDir()}}, "")
	r.startRsyncBackground(rsync.Job{Source: rsync.Endpoint{Path: "/second"}, Destination: rsync.Endpoint{Path: t.TempDir()}}, "")
	r.cancelRsyncKeepQueue()
	r.cancelRsyncJob()

	for _, op := range r.operations.List() {
		if strings.HasSuffix(op.Source, "first") && op.Outcome != operations.OutcomeCancelled {
			t.Errorf("%s %s: %v/%v, want cancelled", op.Type, op.Source, op.State, op.Outcome)
		}
	}
}

func TestUndertowCanCancelACompressJob(t *testing.T) {
	r, _, _ := newTestRootWithFile(t)
	ctx, cancel := context.WithCancel(context.Background())
	r.compress.Job = &compressJob{ctx: ctx, cancel: cancel, opID: r.operations.Start("archive", "a", "b")}
	r.openTransferCenter()
	r.transfer.Table.Select(1, 0)

	r.cancelSelectedTransferCenterOperation()
	r.acceptConfirm()

	if ctx.Err() == nil {
		t.Error("the compress job was not cancelled")
	}
}

func TestFinishedCutLeavesANewerClipboardAlone(t *testing.T) {
	r, dir, file := newTestRootWithFile(t)
	job := newPasteTestJob(r, true, dir, 1)
	job.items = []string{"/elsewhere/old"}
	r.setClipboard([]string{file}, false) // copied while the move was running

	r.applyPasteOneResult(job, "/elsewhere/old", filepath.Join(dir, "old"), nil)

	if len(r.clipboard) != 1 || r.clipboard[0] != file {
		t.Errorf("clipboard = %v, want [%s]", r.clipboard, file)
	}
}

func TestPartialFailuresReloadThePanel(t *testing.T) {
	r, dir, file := newTestRootWithFile(t)
	writeTestFile(t, filepath.Join(dir, "late.txt"), "x") // not listed yet
	r.sed.PendingChanges = []replace.FileChange{{Path: filepath.Join(dir, "missing"), After: []byte("x")}}

	r.confirmApplySed()
	r.acceptConfirm()

	if r.activePage != errorPage {
		t.Errorf("activePage = %q, want the failure reported", r.activePage)
	}
	focusRowNamed(t, r.panel, "late.txt")

	r.panel.focusRow(1)
	r.openBatchRename()
	r.batch.Rules.Template = "new-{name}"
	r.confirmApplyBatchRename()
	writeTestFile(t, filepath.Join(dir, "later.txt"), "x")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	r.acceptConfirm()
	focusRowNamed(t, r.panel, "later.txt")
}

// TestCompressADirectoryIntoItself: tar must not read its own growing
// output, neither for the current directory (".") nor for a target the
// other pane happens to be inside of.
func TestCompressADirectoryIntoItself(t *testing.T) {
	for _, f := range compressibleArchiveFormats() {
		if checkTools(f.compressTools) != nil {
			continue
		}
		for _, inside := range []string{"", "d"} {
			dir := t.TempDir()
			writeTestFile(t, filepath.Join(dir, "d", "keep"), strings.Repeat("x", 1<<20))
			target := filepath.Join(dir, inside)
			out := filepath.Join(target, "o[1]*"+f.ext)
			decoy := filepath.Join(target, "o1x"+f.ext) // what the name would match as a pattern
			writeTestFile(t, decoy, "x")

			command := f.compress(shellQuoteArg(out), compressTargetArgs(f, []string{target}, dir, out))
			for _, shell := range []string{"/bin/sh", "bash", "zsh"} {
				if _, err := exec.LookPath(shell); err != nil {
					continue
				}
				_ = os.Remove(out)
				cmd := exec.Command(shell, "-c", command)
				cmd.Dir = dir
				if msg, err := cmd.CombinedOutput(); err != nil {
					t.Errorf("%s in %q with %s: %v: %s", f.ext, inside, shell, err, msg)
				}
			}
			if f.ext == ".tar.zst" {
				continue // archive.List can't read it
			}
			entries, err := archive.List(out)
			if err != nil {
				t.Errorf("%s in %q: %v", f.ext, inside, err)
			}
			var names []string
			for _, e := range entries {
				names = append(names, filepath.Base(e.Path))
			}
			if !slices.Contains(names, "keep") || !slices.Contains(names, filepath.Base(decoy)) {
				t.Errorf("%s in %q: only %v archived", f.ext, inside, names)
			}
		}
	}
}

// TestTarPipesRoundTrip runs the real pipelines, zstd's through a
// stand-in where it isn't installed.
func TestTarPipesRoundTrip(t *testing.T) {
	src := t.TempDir()
	writeTestFile(t, filepath.Join(src, "it's here", "f"), "content")
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "zstd"), []byte("#!/bin/sh\nexec gzip \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+bin)
	for _, f := range compressibleArchiveFormats() {
		if checkTools(f.compressTools) != nil || f.compressTools[0] != "tar" {
			continue
		}
		dest := t.TempDir()
		out := filepath.Join(t.TempDir(), "a b"+f.ext)
		for _, command := range []string{
			f.compress(shellQuoteArg(out), []string{shellQuoteArg("it's here")}),
			f.extract(shellQuoteArg(out), shellQuoteArg(dest)),
		} {
			cmd := exec.Command("/bin/sh", "-c", command)
			cmd.Dir = src
			if msg, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s: %v: %s", f.ext, err, msg)
			}
		}
		wantContent(t, filepath.Join(dest, "it's here", "f"), "content")
	}
}

// TestExtractQuestionNeverReplacesAnother: the check runs in the
// background and may finish while the user is answering something else.
func TestExtractQuestionNeverReplacesAnother(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	r, dir, file := newTestRootWithFile(t)
	archivePath := filepath.Join(dir, "x.tar.gz")
	if out, err := exec.Command("tar", "-czf", archivePath, "-C", dir, "a.txt").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	writeTestFile(t, file, "my edits")
	if err := r.panel.load(dir); err != nil {
		t.Fatal(err)
	}
	focusRowNamed(t, r.panel, "x.tar.gz")
	runApp(t, r)

	answered := false
	onUI(r, func() {
		r.extractCurrentArchive(false)
		r.openConfirm("Something else?", "Yes", func() { answered = true })
	})
	waitUI(t, r, "the notice", func() bool { return r.compress.Job == nil && r.activePage == errorPage })
	onUI(r, func() {
		r.hideOverlay()
		if got := r.confirmDialogTitleBar.GetText(true); !strings.Contains(got, "Something else?") {
			t.Errorf("the open question now reads %q", got)
		}
		r.acceptConfirm()
	})
	if !answered {
		t.Error("the open question ran another action than its own")
	}
	wantContent(t, file, "my edits")
}
