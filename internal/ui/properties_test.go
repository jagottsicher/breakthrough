package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/activitylog"
	"github.com/jagottsicher/breakthrough/internal/fsops"
	"github.com/jagottsicher/breakthrough/internal/operations"
)

func TestPermString(t *testing.T) {
	tests := []struct {
		mode os.FileMode
		want string
	}{
		{0o644, "-rw-r--r--"},
		{os.ModeDir | 0o755, "drwxr-xr-x"},
		{os.ModeSymlink | 0o777, "lrwxrwxrwx"},
		{0o600, "-rw-------"},
	}

	for _, tt := range tests {
		if got := permString(tt.mode); got != tt.want {
			t.Errorf("permString(%v) = %q, want %q", tt.mode, got, tt.want)
		}
	}
}

func TestHumanSize(t *testing.T) {
	tests := []struct {
		size int64
		want string
	}{
		{0, "0B"},
		{1023, "1023B"},
		{1024, "1.0K"},
		{1536, "1.5K"},
		{1024 * 1024, "1.0M"},
		{1024 * 1024 * 1024, "1.0G"},
	}

	for _, tt := range tests {
		if got := humanSize(tt.size); got != tt.want {
			t.Errorf("humanSize(%d) = %q, want %q", tt.size, got, tt.want)
		}
	}
}

func TestSizeWithBytes(t *testing.T) {
	tests := []struct {
		size int64
		want string
	}{
		{0, "0B"},       // below 1024: humanSize is already exact
		{1023, "1023B"}, // below 1024: humanSize is already exact
		{1024, "1.0K (1,024 bytes)"},
		{2184, "2.1K (2,184 bytes)"},
		{1024 * 1024, "1.0M (1,048,576 bytes)"},
	}

	for _, tt := range tests {
		if got := sizeWithBytes(tt.size); got != tt.want {
			t.Errorf("sizeWithBytes(%d) = %q, want %q", tt.size, got, tt.want)
		}
	}
}

// TestGroupThousands pins the digit-grouping itself, separately from
// sizeWithBytes/formatSizeCell's own use of it — including the
// boundary cases those two examples alone wouldn't catch: no separator
// below four digits, and a negative value grouped the same way (size in
// bytes is never actually negative, but the function makes no such
// assumption, so neither should its own test).
func TestGroupThousands(t *testing.T) {
	tests := []struct {
		n    int64
		want string
	}{
		{0, "0"},
		{9, "9"},
		{999, "999"},
		{1000, "1,000"},
		{2184, "2,184"},
		{1048576, "1,048,576"},
		{1000000000, "1,000,000,000"},
		{-2184, "-2,184"},
	}
	for _, tt := range tests {
		if got := groupThousands(tt.n); got != tt.want {
			t.Errorf("groupThousands(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestClassifyKind(t *testing.T) {
	tests := []struct {
		name string
		info fsops.Info
		want string
	}{
		{"plain file", fsops.Info{}, "file"},
		{"directory", fsops.Info{IsDir: true}, "directory"},
		{"symlink to file", fsops.Info{IsSymlink: true}, "symlink to file"},
		{"symlink to directory", fsops.Info{IsSymlink: true, LinkIsDir: true}, "symlink to directory"},
		{"broken symlink", fsops.Info{IsSymlink: true, LinkBroken: true}, "broken symlink"},
		// A broken link takes priority even if LinkIsDir was somehow also
		// set (shouldn't happen together in practice, but the ordering
		// should still be unambiguous).
		{"broken wins over LinkIsDir", fsops.Info{IsSymlink: true, LinkBroken: true, LinkIsDir: true}, "broken symlink"},
	}

	for _, tt := range tests {
		if got := classifyKind(tt.info); got != tt.want {
			t.Errorf("%s: classifyKind() = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestIsDirish(t *testing.T) {
	tests := []struct {
		name string
		info fsops.Info
		want bool
	}{
		{"plain file", fsops.Info{}, false},
		{"directory", fsops.Info{IsDir: true}, true},
		{"symlink to file", fsops.Info{IsSymlink: true}, false},
		{"symlink to directory", fsops.Info{IsSymlink: true, LinkIsDir: true}, true},
		{"broken symlink", fsops.Info{IsSymlink: true, LinkBroken: true}, false},
	}

	for _, tt := range tests {
		if got := isDirish(tt.info); got != tt.want {
			t.Errorf("%s: isDirish() = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestFormatChain(t *testing.T) {
	tests := []struct {
		name  string
		chain fsops.LinkChain
		want  string
	}{
		{"resolves to file", fsops.LinkChain{Hops: []string{"/a", "/b"}}, "/a -> /b (file)"},
		{"resolves to directory", fsops.LinkChain{Hops: []string{"/a", "/b"}, FinalIsDir: true}, "/a -> /b (directory)"},
		{"broken", fsops.LinkChain{Hops: []string{"/a", "/b"}, Broken: true}, "/a -> /b (broken)"},
		{"cyclic", fsops.LinkChain{Hops: []string{"/a", "/b"}, Cyclic: true}, "/a -> /b (cycle detected)"},
		{"too deep", fsops.LinkChain{Hops: []string{"/a", "/b"}, TooDeep: true}, "/a -> /b (too many hops)"},
	}

	for _, tt := range tests {
		if got := formatChain(tt.chain); got != tt.want {
			t.Errorf("%s: formatChain() = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestTextSize(t *testing.T) {
	width, height := textSize("ab\nabcd\na")
	if width != 6 { // longest line "abcd" (4) + 2 padding
		t.Errorf("width = %d, want 6", width)
	}
	if height != 3 {
		t.Errorf("height = %d, want 3", height)
	}
}

// seedProperties builds a real Root (any directory will do — this is for
// exercising renderProperties/propertiesBuilder with a hand-built Info,
// not real navigation) and seeds its Properties state directly, the same
// assignments openProperties itself makes, bypassing fsops.Stat so a
// fabricated fsops.Info can be used without a real file backing it.
// Callers that need Root.properties.Target to resolve to something real on
// disk (Save, hashing, symlink chains) should set info.Path themselves
// and create it under t.TempDir() first.
func seedProperties(t *testing.T, info fsops.Info) *Root {
	t.Helper()
	r, err := NewRoot(tview.NewApplication(), t.TempDir())
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.properties.Target = info.Path
	r.properties.Stat = info
	r.properties.Hashes = nil
	r.properties.Dirty = false
	r.stagedName = info.Name
	r.stagedMode = info.Mode.Perm()
	r.stagedMtime = info.ModTime
	r.renderProperties()
	return r
}

func TestPropertiesShowsLinkTargetOnlyForSymlinks(t *testing.T) {
	file := seedProperties(t, fsops.Info{Name: "a.txt", ModTime: time.Now()})
	if text := file.properties.Text.GetText(true); strings.Contains(text, "Link target") {
		t.Error("a regular file's Properties should not mention a link target")
	}

	link := seedProperties(t, fsops.Info{
		Name:       "b.txt",
		IsSymlink:  true,
		LinkTarget: "/somewhere/else",
		ModTime:    time.Now(),
	})
	text := link.properties.Text.GetText(true)
	wantLinkLine := fmt.Sprintf("%-13s%s", "Link target:", "/somewhere/else")
	if !strings.Contains(text, wantLinkLine) {
		t.Errorf("symlink Properties should contain %q, got:\n%s", wantLinkLine, text)
	}
}

// TestPropertiesShowsLinksOnlyWhenSharedAndNotForDirs pins the "Links"
// field's visibility rule: only shown for a non-directory with Nlink > 1
// (content that exists under another name too) — not for an ordinary
// single-link file, and not for a directory even though directories
// always have Nlink >= 2 trivially.
func TestPropertiesShowsLinksOnlyWhenSharedAndNotForDirs(t *testing.T) {
	single := seedProperties(t, fsops.Info{Name: "a.txt", Nlink: 1, ModTime: time.Now()})
	if text := single.properties.Text.GetText(true); strings.Contains(text, "Links") {
		t.Errorf("a single-link file should not mention Links, got:\n%s", text)
	}

	shared := seedProperties(t, fsops.Info{Name: "b.txt", Nlink: 2, ModTime: time.Now()})
	if text := shared.properties.Text.GetText(true); !strings.Contains(text, "Links") {
		t.Errorf("a file with Nlink=2 should mention Links, got:\n%s", text)
	}

	dir := seedProperties(t, fsops.Info{Name: "c", IsDir: true, Nlink: 2, ModTime: time.Now()})
	if text := dir.properties.Text.GetText(true); strings.Contains(text, "Links") {
		t.Errorf("a directory should not mention Links even with Nlink > 1, got:\n%s", text)
	}
}

// TestPropertiesShowsMountPoint pins that "Mount point: yes" only
// appears when Info.MountPoint is true.
func TestPropertiesShowsMountPoint(t *testing.T) {
	plain := seedProperties(t, fsops.Info{Name: "a", IsDir: true, ModTime: time.Now()})
	if text := plain.properties.Text.GetText(true); strings.Contains(text, "Mount point") {
		t.Errorf("an ordinary directory should not mention a mount point, got:\n%s", text)
	}

	mounted := seedProperties(t, fsops.Info{Name: "b", IsDir: true, MountPoint: true, ModTime: time.Now()})
	text := mounted.properties.Text.GetText(true)
	wantLine := fmt.Sprintf("%-13s%s", "Mount point:", "yes")
	if !strings.Contains(text, wantLine) {
		t.Errorf("a mount point should say so (want %q), got:\n%s", wantLine, text)
	}
}

// TestRenderPropertiesShowsChainForMultiHopSymlink exercises the full
// path from a real multi-hop symlink on disk through Root.openProperties
// to the rendered "Chain" line.
func TestRenderPropertiesShowsChainForMultiHopSymlink(t *testing.T) {
	dir := t.TempDir()
	final := filepath.Join(dir, "final.txt")
	mid := filepath.Join(dir, "mid")
	start := filepath.Join(dir, "start")
	if err := os.WriteFile(final, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(final, mid); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(mid, start); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = start
	r.openProperties()

	text := r.properties.Text.GetText(true)
	wantChain := fmt.Sprintf("%s -> %s (file)", mid, final)
	if !strings.Contains(text, wantChain) {
		t.Errorf("Properties text should contain the chain %q, got:\n%s", wantChain, text)
	}
}

// TestRenderPropertiesOmitsChainForSingleHopSymlink pins that a simple,
// non-chained symlink doesn't get a redundant "Chain" line — "Link
// target" and "Type" already fully describe it.
func TestRenderPropertiesOmitsChainForSingleHopSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.txt")
	link := filepath.Join(dir, "link")
	if err := os.WriteFile(target, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = link
	r.openProperties()

	// "Chain:" (with the colon infoField adds), not just "Chain" — the
	// bare word is a false-positive trap here: t.TempDir() names the
	// directory after this very test function, and this one's own name
	// contains "Chain" too, via the Path/Link target fields.
	if text := r.properties.Text.GetText(true); strings.Contains(text, "Chain:") {
		t.Errorf("a single-hop symlink should not show a Chain line, got:\n%s", text)
	}
}

func TestComputeHashesUpdatesPropertiesText(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.WriteFile(path, []byte("hello world"), 0o640); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	before := r.properties.Text.GetText(true)
	if !strings.Contains(before, "h to compute SHA-256") {
		t.Errorf("Properties text before computing hashes should show the hint, got:\n%s", before)
	}

	// computeHashes itself now only ever *starts* a background
	// computation (see its own doc comment) — the result lands via
	// r.app.QueueUpdateDraw once hashFile returns, which nothing here
	// drains (see isolateHashFile's own doc comment on why that's not
	// safe to do in a test without a running event loop). What's
	// actually being pinned here is renderProperties' own rendering of
	// an already-computed result, so set properties.Hashes directly
	// rather than going through the async path.
	r.properties.Hashes = &fsops.Hashes{
		MD5:    "5eb63bbbe01eeed093cb22bb8f5acdc3", // MD5("hello world")
		SHA1:   "2aae6c35c94fcfb415dbe95f408b9ce91ee846ed",
		SHA256: "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9",
		SHA512: "309ecc489c12d6eb4cc40f50c902f2b4d0ed77ee511a7c7a9bcd3ca86d4cd86f989dd35bc5ff499670da34255b45b0cfd830e81f605dcf7dc5542e93ae9cd76f",
		Blake2: "021ced8799296ceca557832ab941a50b4a11f83478cf141f51f933f653ab9fbcc05a037cddbed06e309bf334942c4e58cdf1a46e237911ccd7fcf9787cbc7fd0",
	}
	r.rerenderProperties()

	after := r.properties.Text.GetText(true)
	if !strings.Contains(after, "5eb63bbbe01eeed093cb22bb8f5acdc3") {
		t.Errorf("Properties text after computing hashes should show the MD5 digest, got:\n%s", after)
	}
	for _, label := range []string{"SHA-256", "SHA-1", "MD5", "SHA-512", "BLAKE2b-512"} {
		if !strings.Contains(after, label) {
			t.Errorf("Properties text after computing hashes should label the %s line, got:\n%s", label, after)
		}
	}
	// The user's own requested order: SHA-256, SHA-1, MD5, SHA-512, Blake2.
	order := []string{"SHA-256", "SHA-1", "MD5", "SHA-512", "BLAKE2b-512"}
	last := -1
	for _, label := range order {
		idx := strings.Index(after, label)
		if idx < last {
			t.Errorf("hash lines are out of order: %v, want %s before whatever precedes it", order, label)
		}
		last = idx
	}
}

// TestHashLinesNeverProducesAWideLine is a regression guard for a real,
// observed bug: a hashLines line wide enough to need tview's own
// word-wrap at render time (a 128-character SHA-512/BLAKE2b-512 digest
// plus its label, 141 columns — wider than most real terminals) wraps
// into an extra row textSize has no way to know to budget for (see its
// own doc comment), silently pushing whatever came after it — BLAKE2b-
// 512's own line, in the actual case this was caught in — below the
// Properties overlay's own bottom edge, invisible even though it was
// still really there. Every line hashLines produces must stay short
// enough that this can never happen again, regardless of how (see
// wideInfoField's own two-line split, the current answer).
func TestHashLinesNeverProducesAWideLine(t *testing.T) {
	hashes := &fsops.Hashes{
		MD5:    "5eb63bbbe01eeed093cb22bb8f5acdc3",
		SHA1:   "2aae6c35c94fcfb415dbe95f408b9ce91ee846ed",
		SHA256: "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9",
		SHA512: "309ecc489c12d6eb4cc40f50c902f2b4d0ed77ee511a7c7a9bcd3ca86d4cd86f989dd35bc5ff499670da34255b45b0cfd830e81f605dcf7dc5542e93ae9cd76f",
		Blake2: "021ced8799296ceca557832ab941a50b4a11f83478cf141f51f933f653ab9fbcc05a037cddbed06e309bf334942c4e58cdf1a46e237911ccd7fcf9787cbc7fd0",
	}
	const safeWidth = 78 // comfortably under even a narrow (80-column) real terminal
	for _, line := range strings.Split(hashLines(hashes, "Press h or click here to compute", propertiesHashFieldWidth), "\n") {
		if w := len([]rune(line)); w > safeWidth {
			t.Errorf("hashLines produced a %d-column line, want at most %d — a line this wide can silently wrap at render time and push later content off the bottom of the overlay: %q", w, safeWidth, line)
		}
	}
}

// TestWideInfoFieldSplitsIntoTwoAlignedLines pins wideInfoField's own
// exact contract: the label on its own first line, the value split
// into two equal halves, the second indented to align under the first
// half's own starting column — not just "somehow shorter".
func TestWideInfoFieldSplitsIntoTwoAlignedLines(t *testing.T) {
	value := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" // 66 chars, deliberately not a real digest
	got := wideInfoField("Label", value)

	lines := strings.Split(got, "\n")
	if len(lines) != 2 {
		t.Fatalf("wideInfoField produced %d line(s), want 2: %q", len(lines), got)
	}

	labelColumn := fmt.Sprintf("%-13s", "Label:") // the same "%-13s" infoField itself uses
	indent := strings.Repeat(" ", len(labelColumn))
	mid := len(value) / 2

	if want := labelColumn + value[:mid]; lines[0] != want {
		t.Errorf("line 1 = %q, want %q (the label column followed by the value's first half)", lines[0], want)
	}
	if want := indent + value[mid:]; lines[1] != want {
		t.Errorf("line 2 = %q, want %q (indented to align under line 1's own value column, then the value's second half)", lines[1], want)
	}
}

// TestWrapInfoFieldNeverExceedsMaxWidth is a regression guard for a
// real, observed bug: Details' hash section initially reused
// wideInfoField's fixed 64-character halves (tuned for Properties' own
// much wider budget — see propertiesHashFieldWidth's doc comment)
// unconditionally, and each half was itself too wide for Details' own
// much narrower sidebar, wrapping again at render time. wrapInfoField
// must keep every line within maxWidth regardless of how narrow that
// is, splitting into as many lines as it actually takes.
func TestWrapInfoFieldNeverExceedsMaxWidth(t *testing.T) {
	value := "309ecc489c12d6eb4cc40f50c902f2b4d0ed77ee511a7c7a9bcd3ca86d4cd86f989dd35bc5ff499670da34255b45b0cfd830e81f605dcf7dc5542e93ae9cd76f" // a real 128-char SHA-512 digest
	for _, maxWidth := range []int{77, 30, 24, 15} {
		got := wrapInfoField("SHA-512", value, maxWidth)
		for _, line := range strings.Split(got, "\n") {
			if w := len([]rune(line)); w > maxWidth {
				t.Errorf("wrapInfoField(maxWidth=%d) produced a %d-column line, want at most %d: %q", maxWidth, w, maxWidth, line)
			}
		}
		// Every byte of value must still be present somewhere, in order —
		// splitting into more/shorter chunks must never drop or reorder
		// any of it.
		if got := strings.Join(strings.Fields(got), ""); !strings.HasSuffix(got, value) {
			t.Errorf("wrapInfoField(maxWidth=%d) lost or reordered part of value: %q", maxWidth, got)
		}
	}
}

func TestComputeHashesSkipsDirectories(t *testing.T) {
	dir := fixtureDir(t)

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "app-data")
	r.openProperties()

	text := r.properties.Text.GetText(true)
	if strings.Contains(text, "Press h or click here") {
		t.Errorf("a directory's Properties should not offer to compute a hash, got:\n%s", text)
	}

	r.computeHashes()
	if r.properties.Text.GetText(true) != text {
		t.Error("computeHashes on a directory should not change the Properties text")
	}
	if r.activePage == errorPage {
		t.Error("computeHashes on a directory should silently no-op, not report an error")
	}
}

// isolateHashFile overrides hashFile (see computeHashes) with a fake
// that blocks until t's own cleanup unblocks it, then returns
// (fsops.Hashes{}, context.Canceled) — restoring the real fsops.Hash
// afterward. Long enough that computeHashes' own background goroutine
// never reaches r.app.QueueUpdateDraw *during* the test itself (nothing
// runs the event loop to drain it — see StartClock's own doc comment
// for the same concern elsewhere), so tests using this only ever check
// computeHashes' own synchronous setup (hashInProgress, the animation's
// first frame).
//
// Deliberately NOT a bare "select {}": that would leave the goroutine
// blocked forever rather than reaped at the end of the test.
//
// The returned channel closes the instant the fake is actually called
// — i.e. once computeHashes' own background goroutine has done its
// one-time read of the package-level hashFile var. Callers MUST
// receive from it before returning (see the call sites below): the
// "go func(){...}()" in computeHashes only *schedules* that goroutine,
// it doesn't run it, so without this wait the goroutine's read can
// still be pending when the test ends and races under -race against
// this helper's own t.Cleanup restoring hashFile. Also register
// isolateHashFile(t) *before* t.Cleanup(r.cancelHashComputation) —
// cleanups run in LIFO order, so cancelHashComputation (which cancels
// this call's own ctx) runs first, and by the time the fake actually
// unblocks, computeHashes' own ctx.Err() check already sees it as
// cancelled and returns without touching hashFile or the UI again.
func isolateHashFile(t *testing.T) <-chan struct{} {
	t.Helper()
	original := hashFile
	started := make(chan struct{})
	unblock := make(chan struct{})
	hashFile = func(context.Context, string, func(int64)) (fsops.Hashes, error) {
		close(started)
		<-unblock
		return fsops.Hashes{}, context.Canceled
	}
	t.Cleanup(func() {
		close(unblock)
		hashFile = original
	})
	return started
}

// TestComputeHashesShowsAnimationImmediately pins the user's own
// request: computing hashes (which can take a few seconds on a large
// file) shows a moving "in progress" indicator right away, rather than
// the hash section just sitting frozen with no feedback that anything
// is happening.
func TestComputeHashesShowsAnimationImmediately(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "banana.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	started := isolateHashFile(t)
	t.Cleanup(r.cancelHashComputation)
	r.target = path
	r.openProperties()

	r.computeHashes()
	<-started // wait for hashFile's one-time read (see isolateHashFile) before this test can safely end

	if !r.hashInProgress {
		t.Fatal("hashInProgress should be true right after computeHashes starts")
	}
	text := r.properties.Text.GetText(true)
	if !strings.Contains(text, hashAnimationFrames[0]) || !strings.Contains(text, "Computing hashes") {
		t.Errorf("properties.Text should show the first animation frame (%q) and \"Computing hashes\", got:\n%s", hashAnimationFrames[0], text)
	}
}

// TestComputeHashesShowsPercentProgress pins hashProgressSuffix's own
// contract: once hashFile's onProgress callback has reported some
// bytes read, the in-progress line should show what fraction of the
// file that is. Uses its own fake (rather than isolateHashFile's
// blocking one) so it can report a specific byte count before
// blocking, against a fixture file sized so the math comes out exact.
func TestComputeHashesShowsPercentProgress(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "sized.txt")
	if err := os.WriteFile(path, make([]byte, 200), 0o640); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	original := hashFile
	unblock := make(chan struct{})
	reported := make(chan struct{})
	hashFile = func(ctx context.Context, target string, onProgress func(int64)) (fsops.Hashes, error) {
		onProgress(100) // half of the 200-byte fixture above
		close(reported)
		<-unblock
		return fsops.Hashes{}, context.Canceled
	}
	t.Cleanup(func() {
		close(unblock)
		hashFile = original
	})
	t.Cleanup(r.cancelHashComputation)

	r.target = path
	r.openProperties()

	r.computeHashes()
	<-reported // wait for onProgress(100) above before this test can safely end (see isolateHashFile's own doc comment on why)

	// Nothing here drains r.app.QueueUpdateDraw, so animateHashProgress's
	// own ticker never actually re-renders during this test (same gap
	// noted throughout this file) — re-render explicitly to observe the
	// byte count onProgress just stored.
	r.rerenderProperties()

	text := r.properties.Text.GetText(true)
	if !strings.Contains(text, "50%") {
		t.Errorf("properties.Text should show 50%% progress for a 100/200-byte read, got:\n%s", text)
	}
}

// TestComputeHashesStartsOperation pins the internal/operations wiring
// (see computeHashes): starting a hash computation records a running
// Operation, not just hashInProgress/the animation.
func TestComputeHashesStartsOperation(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "banana.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	started := isolateHashFile(t)
	t.Cleanup(r.cancelHashComputation)
	r.target = path
	r.openProperties()

	r.computeHashes()
	<-started

	ops := r.operations.List()
	if len(ops) != 1 {
		t.Fatalf("operations.List() = %d entries, want 1", len(ops))
	}
	op := ops[0]
	if op.ID != r.hashOpID {
		t.Errorf("Operation.ID = %d, want r.hashOpID = %d", op.ID, r.hashOpID)
	}
	if op.Type != hashOperationType {
		t.Errorf("Operation.Type = %q, want %q", op.Type, hashOperationType)
	}
	if op.Source != path {
		t.Errorf("Operation.Source = %q, want %q", op.Source, path)
	}
	if op.State != operations.StateRunning {
		t.Errorf("Operation.State = %v, want StateRunning", op.State)
	}
}

// TestFinishHashComputationRecordsSucceeded/Failed pin
// finishHashComputation's own outcome reporting — split out from
// computeHashes specifically so these can call it directly, without a
// real event loop to drain r.app.QueueUpdateDraw first (see its own
// doc comment).
func TestFinishHashComputationRecordsSucceeded(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "banana.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()
	r.properties.Target = path
	r.hashInProgress = true
	r.hashOpID = r.operations.Start(hashOperationType, path, "")

	r.finishHashComputation(path, fsops.Hashes{MD5: "deadbeef"}, nil)

	ops := r.operations.List()
	if len(ops) != 1 {
		t.Fatalf("operations.List() = %d entries, want 1", len(ops))
	}
	if op := ops[0]; op.State != operations.StateDone || op.Outcome != operations.OutcomeSucceeded {
		t.Errorf("Operation = %+v, want StateDone/OutcomeSucceeded", op)
	}
	if r.hashInProgress {
		t.Error("hashInProgress should be false once finishHashComputation has run")
	}
	if r.properties.Hashes == nil || r.properties.Hashes.MD5 != "deadbeef" {
		t.Errorf("properties.Hashes = %+v, want the computed result propagated", r.properties.Hashes)
	}
}

func TestFinishHashComputationRecordsFailed(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "banana.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()
	r.hashOpID = r.operations.Start(hashOperationType, path, "")

	r.finishHashComputation(path, fsops.Hashes{}, fmt.Errorf("permission denied"))

	ops := r.operations.List()
	if len(ops) != 1 {
		t.Fatalf("operations.List() = %d entries, want 1", len(ops))
	}
	op := ops[0]
	if op.State != operations.StateDone || op.Outcome != operations.OutcomeFailed {
		t.Errorf("Operation = %+v, want StateDone/OutcomeFailed", op)
	}
	if len(op.Errors) != 1 || op.Errors[0] != "permission denied" {
		t.Errorf("Operation.Errors = %v, want [\"permission denied\"]", op.Errors)
	}
}

// TestCancelHashComputationOperationRecordsCancelled pins the one
// scenario cancelHashComputationOperation exists for: tearing down
// Properties (or reopening it for a different target) while a
// computation is still genuinely running records OutcomeCancelled,
// unlike the two call sites inside computeHashes itself (which always
// report the real outcome directly, never through this wrapper).
func TestCancelHashComputationOperationRecordsCancelled(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "banana.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	started := isolateHashFile(t)
	t.Cleanup(r.cancelHashComputation)
	r.target = path
	r.openProperties()

	r.computeHashes()
	<-started

	r.cancelHashComputationOperation()

	ops := r.operations.List()
	if len(ops) != 1 {
		t.Fatalf("operations.List() = %d entries, want 1", len(ops))
	}
	if op := ops[0]; op.State != operations.StateDone || op.Outcome != operations.OutcomeCancelled {
		t.Errorf("Operation = %+v, want StateDone/OutcomeCancelled", op)
	}
}

// TestCancelHashComputationOperationIsNoOpWithoutARunningComputation
// pins the hashInProgress guard: calling the wrapper when nothing is
// actually running (the common case — Properties closing normally,
// with no computation ever started) must not record a phantom
// cancelled Operation for opID 0.
func TestCancelHashComputationOperationIsNoOpWithoutARunningComputation(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.cancelHashComputationOperation()

	if ops := r.operations.List(); len(ops) != 0 {
		t.Errorf("operations.List() = %d entries, want 0 (nothing was ever started)", len(ops))
	}
}

// TestComputeHashesIgnoresReentryWhileInProgress pins that pressing h
// or clicking again while a computation is already running (see
// hashInProgress) doesn't start a second, overlapping one.
func TestComputeHashesIgnoresReentryWhileInProgress(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "banana.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	started := isolateHashFile(t)
	t.Cleanup(r.cancelHashComputation)
	r.target = path
	r.openProperties()

	r.computeHashes()
	<-started // wait for hashFile's one-time read (see isolateHashFile) before this test can safely end
	if r.hashCancel == nil {
		t.Fatal("setup: hashCancel should be set after the first call")
	}

	// A real, newly-started computation always resets hashAnimFrame to 0
	// (see computeHashes' own setup) — setting it to something else and
	// confirming a second call leaves it alone is this test's way of
	// observing that the second call actually no-opped, since func
	// values (hashCancel) aren't comparable in Go and can't be checked
	// directly for "is this still the same one".
	r.hashAnimFrame = 3
	r.computeHashes() // should no-op — a computation is already in flight
	if r.hashAnimFrame != 3 {
		t.Errorf("hashAnimFrame = %d, want unchanged at 3 — a second computeHashes call while already in progress should have no-opped", r.hashAnimFrame)
	}
}

// TestOpenPropertiesCancelsStaleHashComputation pins that reopening
// Properties for a — possibly different — target cancels whatever hash
// computation was still running for the previous one (see
// cancelHashComputation), so a stale animation frame or result can
// never land on the new target's own display.
func TestOpenPropertiesCancelsStaleHashComputation(t *testing.T) {
	dir := fixtureDir(t)

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	started := isolateHashFile(t)
	t.Cleanup(r.cancelHashComputation)

	r.target = filepath.Join(dir, "banana.txt")
	r.openProperties()
	r.computeHashes()
	<-started // wait for hashFile's one-time read (see isolateHashFile) before this test can safely end
	if !r.hashInProgress {
		t.Fatal("setup: expected a hash computation to be in progress")
	}

	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()

	if r.hashInProgress {
		t.Error("hashInProgress should be false again after reopening Properties for a different target — the stale computation should have been cancelled")
	}
	if r.hashCancel != nil {
		t.Error("hashCancel should be nil again after reopening Properties for a different target")
	}
}

// TestPropertiesEditFieldHPressDoesNotTriggerHash pins that typing "h"
// into an actively-focused inline editor (see isAutoEditField) still
// inserts a literal character rather than starting a hash computation —
// unaffected by which key, if any, computes hashes at the global
// dispatch layer (Ctrl+K once did; the plain-letter layer's "h" does
// now — see ComputeHashesShortcut/acceptsPropertiesAwareKey in
// keymap.go), since a global Application-level capture always runs
// before an event ever reaches a focused primitive's own InputHandler
// (called directly here, simulating exactly that final delivery step —
// see hashesMouseCapture's own doc comment on the history of why this
// widget-level path exists to be pinned in the first place).
// TestHandlePlainKeyHDoesNotFireWhileEditFieldFocused, right below,
// pins the same thing one layer further up — at HandlePlainKey/
// acceptsPropertiesAwareKey itself, not this widget-level fallback.
func TestPropertiesEditFieldHPressDoesNotTriggerHash(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "banana.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	r.setPropertiesFocus(0) // fieldName is propertyFieldOrder[0] — auto-opens the inline editor, pre-filled with the current name
	if !r.properties.EditField.HasFocus() {
		t.Fatal("setup: expected the inline editor to have opened and taken focus")
	}
	nameBefore := r.properties.EditField.GetText()

	r.properties.Pages.InputHandler()(tcell.NewEventKey(tcell.KeyRune, 'h', tcell.ModNone), func(tview.Primitive) {})

	if r.hashInProgress {
		t.Error("pressing h while the inline editor has real focus should not start computing the hash")
	}
	if got, want := r.properties.EditField.GetText(), nameBefore+"h"; got != want {
		t.Errorf("the inline editor's own text = %q, want %q — h should be typed into it like any other character", got, want)
	}
}

// TestHandlePlainKeyHDoesNotFireWhileEditFieldFocused pins
// acceptsPropertiesAwareKey's own guard (see keymap.go) at the actual
// layer it operates on: HandlePlainKey, not TestPropertiesEditFieldHPressDoesNotTriggerHash's
// widget-level fallback above. Without this check, typing "h" (or
// "k"/"M"/"l"/"I" — every alsoOverProperties command) into the Name
// field would launch a hash computation instead of inserting a letter,
// exactly the regression the user's own original bare-'h' design (later
// replaced by Ctrl+K, later still reclaimed by "h" again — see
// hashesMouseCapture's own doc comment) went through this same trouble
// to avoid in the first place.
func TestHandlePlainKeyHDoesNotFireWhileEditFieldFocused(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "banana.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()
	r.setPropertiesFocus(0) // auto-opens the inline editor, pre-filled — see the sibling test above
	if !r.properties.EditField.HasFocus() {
		t.Fatal("setup: expected the inline editor to have opened and taken focus")
	}

	if r.HandlePlainKey(runeEvent('h')) {
		t.Error("HandlePlainKey should not consume 'h' while the inline editor has real focus")
	}
	if r.hashInProgress {
		t.Error("'h' should not have started computing the hash while the inline editor has real focus")
	}
}

// TestPropertiesHashLineClickTriggersHash pins the click affordance: a
// click landing on (or below) the hash hint line computes the hash,
// dispatched through r.properties.Pages itself (see hashesMouseCapture) the
// way a real click arrives, with a genuinely drawn overlay
// (tcell.SimulationScreen) behind the coordinates rather than assumed
// ones.
func TestPropertiesHashLineClickTriggersHash(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "banana.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	started := isolateHashFile(t)
	t.Cleanup(r.cancelHashComputation)
	r.panel.SetRect(0, 0, 80, 24) // realistic — see clampToPanel's own default-rect gotcha noted elsewhere in this file
	r.target = path
	r.openProperties()

	screen := drawProperties(t, r)
	defer screen.Fini()

	x, y, _, _ := r.properties.Text.GetInnerRect()
	clickY := y + r.hashSectionRow

	consumed, _ := r.properties.Pages.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(x, clickY, tcell.Button1, 0), func(tview.Primitive) {})
	<-started // wait for hashFile's one-time read (see isolateHashFile) before this test can safely end
	if !consumed {
		t.Error("click on the hash line should be consumed")
	}
	// Checks that a computation started, not a finished "MD5:" result:
	// the real result only ever lands via r.app.QueueUpdateDraw, which
	// nothing here drains (see isolateHashFile's own doc comment).
	if !r.hashInProgress {
		t.Error("clicking the hash line should have started computing the hash")
	}
}

// TestPropertiesHashLineClickPastTheButtonDoesNotTriggerHash pins the
// user's own explicit request: the "h" hint is a real button now, not
// "click anywhere on this line" the way it used to work — a click on
// the same row, but past the button's own few columns, must do
// nothing.
func TestPropertiesHashLineClickPastTheButtonDoesNotTriggerHash(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "banana.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.panel.SetRect(0, 0, 80, 24)
	r.target = path
	r.openProperties()
	screen := drawProperties(t, r)
	defer screen.Fini()

	x, y, _, _ := r.properties.Text.GetInnerRect()
	clickY := y + r.hashSectionRow

	// consumed itself isn't checked here: tview's own default TextView
	// MouseHandler already reports a plain click within its own rect as
	// consumed regardless of whether this app's own hashesMouseCapture
	// matched anything — hashInProgress is what actually pins whether
	// the click reached the hash section's own action at all.
	r.properties.Pages.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(x+r.hashButtonWidth+5, clickY, tcell.Button1, 0), func(tview.Primitive) {})
	if r.hashInProgress {
		t.Error("clicking past the button should not have started computing hashes")
	}
}

// TestPropertiesHashLineClickTriggersHashWhileInlineEditorOpen pins the
// fix for the user's own report: clicking the hash line used to instead
// land on whichever of Properties' several other sub-widgets (an
// auto-opened inline editor, or the Cancel/Save button row) happened to
// occupy that screen position once a field had already been tabbed to —
// closing the overlay via Cancel/Save instead of computing hashes, even
// though nothing had actually been changed. hashesMouseCapture (also
// installed on r.properties.Pages) runs before any of that, so this now finds
// the hash line regardless.
func TestPropertiesHashLineClickTriggersHashWhileInlineEditorOpen(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "banana.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	started := isolateHashFile(t)
	t.Cleanup(r.cancelHashComputation)
	r.panel.SetRect(0, 0, 80, 24)
	r.target = path
	r.openProperties()

	r.setPropertiesFocus(0) // auto-opens the inline editor over Name
	if !r.properties.EditField.HasFocus() {
		t.Fatal("setup: expected the inline editor to have opened and taken focus")
	}

	screen := drawProperties(t, r)
	defer screen.Fini()

	x, y, _, _ := r.properties.Text.GetInnerRect()
	clickY := y + r.hashSectionRow

	consumed, _ := r.properties.Pages.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(x, clickY, tcell.Button1, 0), func(tview.Primitive) {})
	<-started // wait for hashFile's one-time read (see isolateHashFile) before this test can safely end
	if !consumed {
		t.Error("click on the hash line should be consumed even while the inline editor is open")
	}
	// Checks that a computation started, not a finished "MD5:" result:
	// the real result only ever lands via r.app.QueueUpdateDraw, which
	// nothing here drains (see isolateHashFile's own doc comment).
	if !r.hashInProgress {
		t.Error("clicking the hash line while the inline editor is open should still have started computing the hash")
	}
	if r.activePage != propertiesPage {
		t.Errorf("activePage = %q after clicking the hash line, want Properties to still be open (%q)", r.activePage, propertiesPage)
	}
}

// TestSavingUntouchedFieldsDoesNotWriteAnything pins the user's own
// expectation ("das Fenster sollte keine Werte schreiben, wenn sie nicht
// geändert wurden"): tabbing all the way through every field stop —
// which auto-opens an inline editor pre-filled with the current value
// for Name/the octal permission/either half of Modified (see
// isAutoEditField), and commits it right back, unchanged, on the very
// next Tab — without ever typing anything new, then Save, must leave the
// file exactly as it was. savePropertiesEdit already only applies a
// field whose staged value differs from the original (see its own doc
// comment); this pins that a real Tab-through-everything sequence,
// dispatched the way real keypresses arrive rather than by calling
// internal methods directly, never disturbs that.
func TestSavingUntouchedFieldsDoesNotWriteAnything(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	tab := tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone)
	for i := 0; i < len(r.currentFieldOrder()); i++ {
		r.properties.Pages.InputHandler()(tab, func(tview.Primitive) {})
	}

	r.savePropertiesEdit()

	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if after.Name() != before.Name() {
		t.Errorf("name changed from %q to %q despite no edit", before.Name(), after.Name())
	}
	if after.Mode() != before.Mode() {
		t.Errorf("mode changed from %v to %v despite no edit", before.Mode(), after.Mode())
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("mtime changed from %v to %v despite no edit", before.ModTime(), after.ModTime())
	}
}

// drawProperties draws root's Properties overlay into a same-sized
// SimulationScreen, so its text's InRect/GetInnerRect have real layout to
// resolve coordinates against — the same drawnRoot helper table_click_
// test.go uses, but scoped to just the overlay under test here.
func drawProperties(t *testing.T, r *Root) tcell.SimulationScreen {
	t.Helper()

	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen.Init: %v", err)
	}
	screen.SetSize(80, 24)
	r.properties.Pages.SetRect(0, 0, 60, 20)
	r.properties.Pages.Draw(screen)
	return screen
}

// drawPropertiesAtCurrentRect is drawProperties' counterpart for tests
// that need r.properties.Pages' own real, already-computed rect (see
// resizeProperties) left alone rather than overridden to a fixed
// 60x20. That matters specifically for the Cancel/Save row: its own
// rect (see newPropertiesView's "buttons" page, added with resize:
// false) is never touched by tview.Pages' own per-Draw resizing, so it
// stays whatever resizeProperties last computed — which, against a
// realistic (wide) panel rect and a long enough t.TempDir() path in the
// rendered "Path:" line, can end up wider than drawProperties' fixed 60
// columns. Overriding to a narrower rect then leaves the button row's
// own already-computed position extending past r.properties.Pages' new
// (narrower) bounds, so a click there gets rejected by Pages' own
// InRect check before ever reaching the button underneath it — not a
// real app bug, just this fixed-size test helper being too narrow for
// realistic content.
func drawPropertiesAtCurrentRect(t *testing.T, r *Root) tcell.SimulationScreen {
	t.Helper()

	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen.Init: %v", err)
	}
	screen.SetSize(120, 40) // generous enough for any realistic content width against an 80x24 panel
	r.properties.Pages.Draw(screen)
	return screen
}

// TestCapturePropertiesMouseClickOnPermissionBitToggles is
// TestRenamePositionsOverRightClickedRow's counterpart for this overlay:
// a real click, dispatched through capturePropertiesMouse against a
// genuinely drawn screen, must land on the actual permission bit under
// the cursor — not some other row's worth of column math, which a
// multi-row TextView (unlike the header's single-row one) has much more
// room to get wrong.
func TestCapturePropertiesMouseClickOnPermissionBitToggles(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	screen := drawProperties(t, r)
	defer screen.Fini()

	span, ok := findPropertySpan(r, fieldPermOwnerWrite)
	if !ok {
		t.Fatal("no fieldPermOwnerWrite span found")
	}
	rectX, rectY, _, _ := r.properties.Text.GetInnerRect()
	clickX, clickY := rectX+span.startCol, rectY+span.row

	action, event := r.capturePropertiesMouse(tview.MouseLeftClick, tcell.NewEventMouse(clickX, clickY, tcell.Button1, 0))
	if action != tview.MouseConsumed || event != nil {
		t.Errorf("click on a permission bit should be consumed, got action=%v event=%v", action, event)
	}
	if r.stagedMode != 0o444 { // owner-write toggled off
		t.Errorf("stagedMode = %o, want %o", r.stagedMode, 0o444)
	}
	if !r.properties.Dirty {
		t.Error("clicking a permission bit should mark Properties dirty")
	}
}

func TestPropertySpanAt(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()

	nameSpan, ok := findPropertySpan(r, fieldName)
	if !ok {
		t.Fatal("no fieldName span found")
	}

	got, ok := r.propertySpanAt(nameSpan.row, nameSpan.startCol)
	if !ok || got.field != fieldName {
		t.Errorf("propertySpanAt(%d, %d) = %+v, %v, want fieldName", nameSpan.row, nameSpan.startCol, got, ok)
	}

	if _, ok := r.propertySpanAt(nameSpan.row, nameSpan.endCol); ok {
		t.Error("propertySpanAt at the span's end column (exclusive) should not match")
	}
}

// findPropertySpan returns the first span for field in r.propertySpans.
func findPropertySpan(r *Root, field propertyField) (propertySpan, bool) {
	for _, s := range r.propertySpans {
		if s.field == field {
			return s, true
		}
	}
	return propertySpan{}, false
}

// TestPropertiesNameSpanAccountsForWideCharacters pins the fix for the
// user's own report: a file name containing double-width (e.g. CJK)
// characters must produce a fieldName span whose width matches how many
// terminal columns the name actually occupies, not its rune count —
// "文档.txt" is 6 runes but 8 terminal columns. minWidth (see
// activatePropertyField's fieldName case) masks the gap in the inline
// editor's own on-screen width for a name this short, but propertySpanAt
// (used by capturePropertiesMouse to route a click) has no such floor:
// a click on the name's real last column used to fall short of the
// (too-narrow) span and miss it entirely.
func TestPropertiesNameSpanAccountsForWideCharacters(t *testing.T) {
	const name = "文档.txt"
	dir := fixtureDir(t)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	span, ok := findPropertySpan(r, fieldName)
	if !ok {
		t.Fatal("no fieldName span found")
	}

	wantWidth := tview.TaggedStringWidth(name)
	if gotWidth := span.endCol - span.startCol; gotWidth != wantWidth {
		t.Errorf("fieldName span width = %d, want %d (real display width of %q, not its rune count of %d)", gotWidth, wantWidth, name, len([]rune(name)))
	}

	// A real click, dispatched through a genuinely drawn screen, on the
	// name's own actual last column must still land inside its span.
	screen := drawProperties(t, r)
	defer screen.Fini()
	rectX, rectY, _, _ := r.properties.Text.GetInnerRect()
	clickX, clickY := rectX+span.endCol-1, rectY+span.row

	action, event := r.capturePropertiesMouse(tview.MouseLeftClick, tcell.NewEventMouse(clickX, clickY, tcell.Button1, 0))
	if action != tview.MouseConsumed || event != nil {
		t.Errorf("click on the name field's own last column should be consumed, got action=%v event=%v", action, event)
	}
	if !r.properties.EditField.HasFocus() {
		t.Error("clicking the name field's last column should open the inline editor, not miss the span")
	}
}

func TestOpenPropertiesInitializesStagedValues(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	if r.stagedName != "apple.txt" {
		t.Errorf("stagedName = %q, want %q", r.stagedName, "apple.txt")
	}
	if r.stagedMode != 0o640 {
		t.Errorf("stagedMode = %o, want %o", r.stagedMode, 0o640)
	}
	if !r.stagedMtime.Equal(r.properties.Stat.ModTime) {
		t.Errorf("stagedMtime = %v, want %v", r.stagedMtime, r.properties.Stat.ModTime)
	}
	if r.properties.Dirty {
		t.Error("properties.Dirty should be false right after opening, before any field is touched")
	}
}

func TestTogglePermBitFlipsStagedModeAndMarksDirty(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	// 0644 already has owner-write set, so toggling it flips it *off*
	// (0444) — matching the user's own example ("wenn ich bei r klicke,
	// wird aus r ein -").
	r.togglePermBit(fieldPermOwnerWrite)

	const want = 0o444
	if r.stagedMode != want {
		t.Errorf("stagedMode = %o, want %o", r.stagedMode, want)
	}
	if !r.properties.Dirty {
		t.Error("toggling a permission bit should mark Properties dirty")
	}
	if !strings.Contains(r.properties.Text.GetText(true), fmt.Sprintf("(%04o)", want)) {
		t.Errorf("rendered text should show the new octal value, got:\n%s", r.properties.Text.GetText(true))
	}

	r.togglePermBit(fieldPermOwnerWrite)
	if r.stagedMode != 0o644 {
		t.Errorf("stagedMode after toggling twice = %o, want %o (back to original)", r.stagedMode, 0o644)
	}
}

// TestPropertiesEditFieldUsesFocusedColor pins the fix for the user's
// own report ("manche Felder leuchten hell auf, wenn man drin ist,
// andere aber nicht"): the shared inline edit field always carries
// theme.FocusedBackground, the same bright color the currently-focused
// field's own span in properties.Text shows (see focusTag) — before this
// fix it used the plainer editableBackgroundColor instead, so a field
// that opened its own editor immediately (Name/Date/Time/the octal
// value) visually covered its own highlight with a duller color, while
// a field that doesn't auto-open (a permission bit, Owner/Group) kept
// showing the brighter one — the exact inconsistency being pinned here.
func TestPropertiesEditFieldUsesFocusedColor(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	_, bg, _ := r.properties.EditField.GetFieldStyle().Decompose()
	if bg != r.theme.FocusedBackground {
		t.Errorf("properties.EditField's field background = %v, want theme.FocusedBackground (%v)", bg, r.theme.FocusedBackground)
	}
}

// TestActivatePropertyFieldMarksDirty pins the literal "as soon as you
// click one to edit" behavior: dirty becomes true, and the Cancel/Save
// row is shown, on the click itself — not only once an actual change is
// confirmed.
func TestActivatePropertyFieldMarksDirty(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()

	if r.properties.Dirty {
		t.Fatal("setup: should not be dirty before any click")
	}

	span, ok := findPropertySpan(r, fieldName)
	if !ok {
		t.Fatal("no fieldName span found")
	}
	r.activatePropertyField(span)

	if !r.properties.Dirty {
		t.Error("clicking a field should mark Properties dirty immediately")
	}
	if got := r.properties.EditField.GetText(); got != "apple.txt" {
		t.Errorf("edit field pre-filled with %q, want %q", got, "apple.txt")
	}
}

func TestFinishPropertyEditAppliesNameOnEnter(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()

	span, _ := findPropertySpan(r, fieldName)
	r.activatePropertyField(span)
	r.properties.EditField.SetText("renamed.txt")
	r.finishPropertyEdit(tcell.KeyEnter)

	if r.stagedName != "renamed.txt" {
		t.Errorf("stagedName = %q, want %q", r.stagedName, "renamed.txt")
	}
	if !strings.Contains(r.properties.Text.GetText(true), "renamed.txt") {
		t.Error("rendered text should reflect the staged name")
	}
}

func TestFinishPropertyEditEscapeDiscardsFieldEdit(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()

	span, _ := findPropertySpan(r, fieldName)
	r.activatePropertyField(span)
	r.properties.EditField.SetText("should-not-apply.txt")
	r.finishPropertyEdit(tcell.KeyEscape)

	if r.stagedName != "apple.txt" {
		t.Errorf("stagedName = %q, want unchanged %q", r.stagedName, "apple.txt")
	}
}

// TestFinishPropertyEditTabCommitsAndAdvances pins the fix for the bug
// the user reported: leaving a field via Tab (the primary way to move
// through fields, now that Properties has real keyboard navigation — see
// capturePropertiesKey) used to discard whatever was just typed, exactly
// like Escape — from the user's own perspective, the edited value
// appeared to silently reset itself. Tab must commit, the same as Enter,
// and then continue on to the next field stop.
func TestFinishPropertyEditTabCommitsAndAdvances(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()
	r.stagedMtime = time.Date(2020, time.January, 1, 14, 30, 45, 0, time.Local)

	dateSpan, _ := findPropertySpan(r, fieldMtimeDate)
	timeIdx, _ := r.propertyFieldIndex(fieldMtimeTime)
	r.activatePropertyField(dateSpan)
	r.properties.EditField.SetText("2026-08-05")
	r.finishPropertyEdit(tcell.KeyTab)

	wantDate := time.Date(2026, time.August, 5, 14, 30, 45, 0, time.Local)
	if !r.stagedMtime.Equal(wantDate) {
		t.Errorf("stagedMtime = %v, want %v — Tab should commit the typed date, not discard it", r.stagedMtime, wantDate)
	}
	if r.properties.FocusIndex != timeIdx {
		t.Errorf("properties.FocusIndex = %d, want %d (the Time field) after Tab out of Date", r.properties.FocusIndex, timeIdx)
	}
}

// TestFinishPropertyEditBacktabCommitsAndRetreats is
// TestFinishPropertyEditTabCommitsAndAdvances's Backtab counterpart.
func TestFinishPropertyEditBacktabCommitsAndRetreats(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()
	r.stagedMtime = time.Date(2020, time.January, 1, 14, 30, 45, 0, time.Local)

	timeSpan, _ := findPropertySpan(r, fieldMtimeTime)
	dateIdx, _ := r.propertyFieldIndex(fieldMtimeDate)
	r.activatePropertyField(timeSpan)
	r.properties.EditField.SetText("09:05:03")
	r.finishPropertyEdit(tcell.KeyBacktab)

	wantTime := time.Date(2020, time.January, 1, 9, 5, 3, 0, time.Local)
	if !r.stagedMtime.Equal(wantTime) {
		t.Errorf("stagedMtime = %v, want %v — Backtab should commit the typed time, not discard it", r.stagedMtime, wantTime)
	}
	if r.properties.FocusIndex != dateIdx {
		t.Errorf("properties.FocusIndex = %d, want %d (the Date field) after Backtab out of Time", r.properties.FocusIndex, dateIdx)
	}
}

// TestActivatePropertyFieldOctalOpensInlineEditor pins that clicking the
// octal permission value opens the same shared inline editor Name/
// Modified use, pre-filled with the current mode as 3 octal digits — the
// direct-entry alternative to toggling bits one at a time the user asked
// for.
func TestActivatePropertyFieldOctalOpensInlineEditor(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	span, ok := findPropertySpan(r, fieldPermOctal)
	if !ok {
		t.Fatal("no fieldPermOctal span found")
	}
	r.activatePropertyField(span)

	// The current value, not blank — per the user's own explicit
	// request: opening this field (click or Tab) keeps "0644" on screen
	// so each digit can be overwritten in place (see octalDigitCapture's
	// own doc comment) rather than requiring the whole value to be
	// retyped from scratch.
	if got := r.properties.EditField.GetText(); got != "0644" {
		t.Errorf("edit field pre-filled with %q, want %q", got, "0644")
	}
}

// TestActivatePropertyFieldOctalLimitsToFourDigits pins the user's own
// explicit request that this field be capped at 4 characters while
// actually typing: octalDigitCapture makes each digit overwrite the one
// already at the cursor and advance, so after 4 valid keystrokes the
// cursor sits past the last digit with nothing left to overwrite — the
// field's own SetAcceptanceFunc (see activateInlineTextField's own doc
// comment on why: this tview version has no real InputField.SetMaxLength
// to reach for instead) then rejects the 5th and 6th outright.
func TestActivatePropertyFieldOctalLimitsToFourDigits(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	span, ok := findPropertySpan(r, fieldPermOctal)
	if !ok {
		t.Fatal("no fieldPermOctal span found")
	}
	r.activatePropertyField(span)

	for _, ch := range "076543" { // 6 digits typed, only the first 4 should land
		r.properties.EditField.InputHandler()(tcell.NewEventKey(tcell.KeyRune, ch, tcell.ModNone), func(tview.Primitive) {})
	}

	if got := r.properties.EditField.GetText(); got != "0765" {
		t.Errorf("edit field text = %q, want %q (capped at 4 characters)", got, "0765")
	}
}

// TestActivatePropertyFieldOctalOverwritesInPlace pins the user's own
// explicit request that typing fewer than 4 digits only overwrites the
// digits actually typed, left to right, leaving the rest of the
// pre-filled value untouched — as opposed to the field's normal
// insert-at-cursor behavior, which would instead grow "0644" into
// "170644".
func TestActivatePropertyFieldOctalOverwritesInPlace(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	span, ok := findPropertySpan(r, fieldPermOctal)
	if !ok {
		t.Fatal("no fieldPermOctal span found")
	}
	r.activatePropertyField(span)

	for _, ch := range "17" { // only the first two digits are touched
		r.properties.EditField.InputHandler()(tcell.NewEventKey(tcell.KeyRune, ch, tcell.ModNone), func(tview.Primitive) {})
	}

	if got := r.properties.EditField.GetText(); got != "1744" {
		t.Errorf("edit field text = %q, want %q (first two digits overwritten, last two untouched)", got, "1744")
	}
}

// TestActivatePropertyFieldOctalRejectsNonOctalDigits pins the user's
// own explicit request that only 0-7 be typeable at all here — '8', '9',
// and anything else are rejected outright rather than landing in the
// field, per octalDigitCapture's own doc comment.
func TestActivatePropertyFieldOctalRejectsNonOctalDigits(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	span, ok := findPropertySpan(r, fieldPermOctal)
	if !ok {
		t.Fatal("no fieldPermOctal span found")
	}
	r.activatePropertyField(span)

	for _, ch := range "89x5" { // '8', '9', 'x' rejected; '5' overwrites the first digit
		r.properties.EditField.InputHandler()(tcell.NewEventKey(tcell.KeyRune, ch, tcell.ModNone), func(tview.Primitive) {})
	}

	if got := r.properties.EditField.GetText(); got != "5644" {
		t.Errorf("edit field text = %q, want %q ('8'/'9'/'x' rejected, only '5' landing)", got, "5644")
	}
}

// TestFinishPropertyEditOctalAppliesValidValue pins that typing a valid
// octal value into that field and confirming (Enter) stages the whole
// mode at once.
func TestFinishPropertyEditOctalAppliesValidValue(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	span, _ := findPropertySpan(r, fieldPermOctal)
	r.activatePropertyField(span)
	r.properties.EditField.SetText("755")
	r.finishPropertyEdit(tcell.KeyEnter)

	if r.stagedMode != 0o755 {
		t.Errorf("stagedMode = %o, want 0755", r.stagedMode)
	}
	if !strings.Contains(r.properties.Text.GetText(true), "(0755)") {
		t.Error("rendered text should show the new octal value")
	}
}

// TestFinishPropertyEditOctalInvalidValueKeepsPreviousStaged mirrors
// TestFinishPropertyEditInvalidDateKeepsPreviousStaged: invalid octal
// input (out of range, or not octal at all) is silently discarded, the
// same convention as an invalid date/time.
func TestFinishPropertyEditOctalInvalidValueKeepsPreviousStaged(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()
	original := r.stagedMode

	span, _ := findPropertySpan(r, fieldPermOctal)
	r.activatePropertyField(span)
	r.properties.EditField.SetText("999") // not valid octal
	r.finishPropertyEdit(tcell.KeyEnter)

	if r.stagedMode != original {
		t.Errorf("stagedMode = %o, want unchanged %o after invalid input", r.stagedMode, original)
	}
}

// TestSavePropertiesEditAppliesOctalEdit is the octal field's end-to-end
// counterpart to TestSavePropertiesEditAppliesAllStagedChanges: editing
// it and saving must actually chmod the real file.
func TestSavePropertiesEditAppliesOctalEdit(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	span, _ := findPropertySpan(r, fieldPermOctal)
	r.activatePropertyField(span)
	r.properties.EditField.SetText("600")
	r.finishPropertyEdit(tcell.KeyEnter)

	r.savePropertiesEdit()

	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 0600", fi.Mode().Perm())
	}
}

func TestFinishPropertyEditDateValidShorthandPadsAndPreservesTime(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()
	r.stagedMtime = time.Date(2020, time.January, 1, 14, 30, 45, 0, time.Local)

	span, _ := findPropertySpan(r, fieldMtimeDate)
	r.activatePropertyField(span)
	r.properties.EditField.SetText("2026-8-5") // shorthand: 1-digit month/day
	r.finishPropertyEdit(tcell.KeyEnter)

	want := time.Date(2026, time.August, 5, 14, 30, 45, 0, time.Local)
	if !r.stagedMtime.Equal(want) {
		t.Errorf("stagedMtime = %v, want %v", r.stagedMtime, want)
	}
	if !strings.Contains(r.properties.Text.GetText(true), "2026-08-05") {
		t.Error("rendered text should show the zero-padded date")
	}
}

func TestFinishPropertyEditTimeValidShorthandPadsAndPreservesDate(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()
	r.stagedMtime = time.Date(2020, time.January, 1, 0, 0, 0, 0, time.Local)

	span, _ := findPropertySpan(r, fieldMtimeTime)
	r.activatePropertyField(span)
	r.properties.EditField.SetText("9:5:3")
	r.finishPropertyEdit(tcell.KeyEnter)

	want := time.Date(2020, time.January, 1, 9, 5, 3, 0, time.Local)
	if !r.stagedMtime.Equal(want) {
		t.Errorf("stagedMtime = %v, want %v", r.stagedMtime, want)
	}
	if !strings.Contains(r.properties.Text.GetText(true), "09:05:03") {
		t.Error("rendered text should show the zero-padded time")
	}
}

func TestFinishPropertyEditInvalidDateKeepsPreviousStaged(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()
	original := r.stagedMtime

	span, _ := findPropertySpan(r, fieldMtimeDate)
	r.activatePropertyField(span)
	r.properties.EditField.SetText("2026-02-30") // no such day
	r.finishPropertyEdit(tcell.KeyEnter)

	if !r.stagedMtime.Equal(original) {
		t.Errorf("stagedMtime = %v, want unchanged %v after invalid input", r.stagedMtime, original)
	}
	if r.activePage == errorPage {
		t.Error("invalid date input should not open the error overlay (see finishPropertyEdit's doc comment)")
	}
}

func TestParseDate(t *testing.T) {
	base := time.Date(2000, time.January, 1, 10, 20, 30, 0, time.Local)

	tests := []struct {
		in      string
		want    time.Time
		wantErr bool
	}{
		{"2026-08-05", time.Date(2026, time.August, 5, 10, 20, 30, 0, time.Local), false},
		{"2026-8-5", time.Date(2026, time.August, 5, 10, 20, 30, 0, time.Local), false}, // shorthand accepted
		{"2026-13-01", time.Time{}, true},                                               // no month 13
		{"2026-02-30", time.Time{}, true},                                               // no Feb 30
		{"not-a-date", time.Time{}, true},
		{"2026-08", time.Time{}, true}, // missing day
	}

	for _, tt := range tests {
		got, err := parseDate(tt.in, base)
		if tt.wantErr {
			if err == nil {
				t.Errorf("parseDate(%q) = %v, want an error", tt.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseDate(%q): unexpected error %v", tt.in, err)
			continue
		}
		if !got.Equal(tt.want) {
			t.Errorf("parseDate(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestParseTime(t *testing.T) {
	base := time.Date(2026, time.August, 5, 0, 0, 0, 0, time.Local)

	tests := []struct {
		in      string
		want    time.Time
		wantErr bool
	}{
		{"14:05:09", time.Date(2026, time.August, 5, 14, 5, 9, 0, time.Local), false},
		{"9:5:3", time.Date(2026, time.August, 5, 9, 5, 3, 0, time.Local), false}, // shorthand accepted
		{"25:00:00", time.Time{}, true},                                           // no hour 25
		{"12:60:00", time.Time{}, true},                                           // no minute 60
		{"garbage", time.Time{}, true},
		{"14:05", time.Time{}, true}, // missing seconds
	}

	for _, tt := range tests {
		got, err := parseTime(tt.in, base)
		if tt.wantErr {
			if err == nil {
				t.Errorf("parseTime(%q) = %v, want an error", tt.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseTime(%q): unexpected error %v", tt.in, err)
			continue
		}
		if !got.Equal(tt.want) {
			t.Errorf("parseTime(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

// TestSavePropertiesEditAppliesAllStagedChanges is the end-to-end test
// for the risky part of this feature: Save must actually rename, chmod,
// and touch the real file to match what was staged, and only then close
// the overlay and reload the panel.
func TestSavePropertiesEditAppliesAllStagedChanges(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	r.togglePermBit(fieldPermOtherRead) // 0644 -> 0640

	nameSpan, _ := findPropertySpan(r, fieldName)
	r.activatePropertyField(nameSpan)
	r.properties.EditField.SetText("saved.txt")
	r.finishPropertyEdit(tcell.KeyEnter)

	wantMtime := time.Date(2021, time.June, 15, 8, 0, 0, 0, time.Local)
	dateSpan, _ := findPropertySpan(r, fieldMtimeDate)
	r.activatePropertyField(dateSpan)
	r.properties.EditField.SetText(wantMtime.Format("2006-01-02"))
	r.finishPropertyEdit(tcell.KeyEnter)
	timeSpan, _ := findPropertySpan(r, fieldMtimeTime)
	r.activatePropertyField(timeSpan)
	r.properties.EditField.SetText(wantMtime.Format("15:04:05"))
	r.finishPropertyEdit(tcell.KeyEnter)

	r.savePropertiesEdit()

	if r.activePage != "" {
		t.Errorf("activePage = %q after Save, want closed", r.activePage)
	}

	newPath := filepath.Join(dir, "saved.txt")
	fi, err := os.Stat(newPath)
	if err != nil {
		t.Fatalf("saved.txt should exist after Save: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("apple.txt should no longer exist after renaming, stat err = %v", err)
	}
	if fi.Mode().Perm() != 0o640 {
		t.Errorf("mode = %o, want 0640", fi.Mode().Perm())
	}
	if !fi.ModTime().Equal(wantMtime) {
		t.Errorf("ModTime = %v, want %v", fi.ModTime(), wantMtime)
	}
}

// TestSavePropertiesEditLogsRenameAndChmod pins savePropertiesEdit's own
// activity-log instrumentation for its rename and chmod sub-steps — the
// same staged edits TestSavePropertiesEditAppliesAllStagedChanges
// already exercises, minus the Modified date/time edit (mtime's own log
// line is covered separately, see its own doc comment there).
func TestSavePropertiesEditLogsRenameAndChmod(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()
	r.togglePermBit(fieldPermOtherRead) // 0644 -> 0640
	nameSpan, _ := findPropertySpan(r, fieldName)
	r.activatePropertyField(nameSpan)
	r.properties.EditField.SetText("saved.txt")
	r.finishPropertyEdit(tcell.KeyEnter)

	readLog := attachTestActivityLog(t, r)
	r.savePropertiesEdit()

	got := readLog()
	if !strings.Contains(got, string(activitylog.CategoryFileOps)) || !strings.Contains(got, `renamed "`+path+`" to "saved.txt"`) {
		t.Errorf("log = %q, want a fileops entry about the rename", got)
	}
	if !strings.Contains(got, string(activitylog.CategoryPermissions)) || !strings.Contains(got, "changed permissions on") {
		t.Errorf("log = %q, want a permissions entry about the chmod", got)
	}
}

// TestSavePropertiesEditLogsOwnerAndGroupChanges mirrors
// TestSavePropertiesEditAppliesOwnerGroupChange's own privilege-
// independent setup, checking that both the owner and the group change
// are logged as their own separate permissions entries (see
// savePropertiesEdit's own doc comment on why they're two independent
// Chown calls).
func TestSavePropertiesEditLogsOwnerAndGroupChanges(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()
	r.stagedOwner = strconv.Itoa(os.Getuid())
	r.stagedGroup = strconv.Itoa(os.Getgid())
	r.markPropertiesDirty()
	readLog := attachTestActivityLog(t, r)

	r.savePropertiesEdit()

	if r.activePage == errorPage {
		t.Fatalf("Save should have succeeded, got error overlay: %q", r.errorView.GetText(true))
	}
	got := readLog()
	if !strings.Contains(got, string(activitylog.CategoryPermissions)) || !strings.Contains(got, "changed owner of") || !strings.Contains(got, "changed group of") {
		t.Errorf("log = %q, want separate permissions entries for the owner and group changes", got)
	}
}

// TestSavePropertiesEditNoopWhenNothingChanged pins that Save works
// cleanly even when nothing was actually edited (dirty could still be
// true from a field having been clicked into and back out of unchanged).
func TestSavePropertiesEditNoopWhenNothingChanged(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	r.savePropertiesEdit()

	if r.activePage != "" {
		t.Errorf("activePage = %q after Save, want closed", r.activePage)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("apple.txt should still exist unchanged: %v", err)
	}
}

// TestSavePropertiesEditAppliesOwnerGroupChange pins that Save actually
// applies a changed stagedOwner/stagedGroup via fsops.Chown — kept
// privilege-independent the same way TestChownNoopToOwnUser in fsops is:
// staging the process's own uid/gid *as a numeric string* differs from
// properties.Stat.Owner/Group (which are resolved names), so the "did
// this change" comparison sees a real change and Chown actually runs,
// but resolves back to a no-op requiring no special privileges.
func TestSavePropertiesEditAppliesOwnerGroupChange(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	r.stagedOwner = strconv.Itoa(os.Getuid())
	r.stagedGroup = strconv.Itoa(os.Getgid())
	r.markPropertiesDirty()

	r.savePropertiesEdit()

	if r.activePage == errorPage {
		t.Fatalf("Save should have succeeded, got error overlay: %q", r.errorView.GetText(true))
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	stat, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		t.Skip("can't inspect raw uid/gid on this platform")
	}
	if int(stat.Uid) != os.Getuid() || int(stat.Gid) != os.Getgid() {
		t.Errorf("file uid:gid = %d:%d, want %d:%d", stat.Uid, stat.Gid, os.Getuid(), os.Getgid())
	}
}

// TestRecursiveApplyFieldsShownForDirectory and
// TestRecursiveApplyFieldsHiddenForFile pin renderProperties'/
// currentFieldOrder's own isDirish guards for the two recursive
// Owner/Group toggles (see recursiveApplyField/toggleRecursiveApply):
// both rows — and so their propertySpans — only exist for a directory
// target, per the user's own explicit request that each sit right
// behind its own Owner/Group line, only for folders.
func TestRecursiveApplyFieldsShownForDirectory(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "app-data")
	r.openProperties()

	if _, ok := findPropertySpan(r, fieldRecursiveApplyOwner); !ok {
		t.Error("a directory target should show the Owner recursive-apply toggle")
	}
	if _, ok := findPropertySpan(r, fieldRecursiveApplyGroup); !ok {
		t.Error("a directory target should show the Group recursive-apply toggle")
	}
}

func TestRecursiveApplyFieldsHiddenForFile(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()

	if _, ok := findPropertySpan(r, fieldRecursiveApplyOwner); ok {
		t.Error("a plain file target should not show the Owner recursive-apply toggle")
	}
	if _, ok := findPropertySpan(r, fieldRecursiveApplyGroup); ok {
		t.Error("a plain file target should not show the Group recursive-apply toggle")
	}
}

// TestToggleRecursiveApplyIndependence pins that clicking either toggle
// (see activatePropertyField's own fieldRecursiveApplyOwner/
// fieldRecursiveApplyGroup cases) flips only its own
// stagedRecursiveOwner/stagedRecursiveGroup half, marks the overlay
// dirty like every other field click already does, and leaves the
// other toggle alone — the independence the user explicitly asked for,
// instead of one combined switch for both.
func TestToggleRecursiveApplyIndependence(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "app-data")
	r.openProperties()

	if r.stagedRecursiveOwner || r.stagedRecursiveGroup {
		t.Fatal("setup: both should start off")
	}

	ownerSpan, ok := findPropertySpan(r, fieldRecursiveApplyOwner)
	if !ok {
		t.Fatal("no fieldRecursiveApplyOwner span found")
	}
	r.activatePropertyField(ownerSpan)
	if !r.stagedRecursiveOwner {
		t.Error("clicking the Owner toggle should turn it on")
	}
	if r.stagedRecursiveGroup {
		t.Error("clicking the Owner toggle should not affect Group's own toggle")
	}
	if !r.properties.Dirty {
		t.Error("clicking the toggle should mark the overlay dirty, same as every other field")
	}

	groupSpan, ok := findPropertySpan(r, fieldRecursiveApplyGroup)
	if !ok {
		t.Fatal("no fieldRecursiveApplyGroup span found")
	}
	r.activatePropertyField(groupSpan)
	if !r.stagedRecursiveGroup {
		t.Error("clicking the Group toggle should turn it on")
	}
	if !r.stagedRecursiveOwner {
		t.Error("clicking the Group toggle should not turn Owner's own toggle back off")
	}

	r.activatePropertyField(ownerSpan)
	if r.stagedRecursiveOwner {
		t.Error("clicking the Owner toggle again should turn it back off")
	}
	if !r.stagedRecursiveGroup {
		t.Error("turning Owner back off should not affect Group's own toggle")
	}
}

// TestSavePropertiesEditRecursiveTogglesAreIndependent proves Save
// actually dispatches Owner and Group through separate
// Chown/ChownRecursive calls, each governed by its own toggle (see
// savePropertiesEdit's own two independent dispatches), rather than one
// combined call that couldn't express "recursive for one, not the
// other" in the first place.
//
// A same-uid/gid chown (see TestSavePropertiesEditAppliesOwnerGroupChange's
// own doc comment on why that's the only privilege-free option) can't
// tell "reached this file" apart from "never touched it" by inspecting
// the result — the uid/gid look identical either way. An unreadable
// directory nested inside the target can: a non-recursive Chown on the
// target itself never looks inside, so it's never reached at all, but
// ChownRecursive's own WalkDir does reach it and fails to list it. That failure surfacing as Properties' error overlay only
// when the relevant toggle is on, and never as a side effect of the
// *other* one, is what this test actually pins.
func TestSavePropertiesEditRecursiveTogglesAreIndependent(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can read everything")
	}
	tests := []struct {
		name             string
		recursiveOwner   bool
		recursiveGroup   bool
		wantErrorOverlay bool
	}{
		{"owner recursive reaches the unreadable directory", true, false, true},
		{"owner non-recursive skips the unreadable directory", false, false, false},
		{"group recursive reaches the unreadable directory", false, true, true},
		{"group non-recursive skips the unreadable directory", false, false, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := fixtureDir(t)
			target := filepath.Join(dir, "app-data")
			unreadable := filepath.Join(target, "unreadable")
			if err := os.Mkdir(unreadable, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(unreadable, 0o700) }) // so TempDir can be removed

			r, err := NewRoot(tview.NewApplication(), dir)
			if err != nil {
				t.Fatalf("NewRoot: %v", err)
			}
			r.target = target
			r.openProperties()
			r.stagedOwner = strconv.Itoa(os.Getuid())
			r.stagedGroup = strconv.Itoa(os.Getgid())
			r.stagedRecursiveOwner = tt.recursiveOwner
			r.stagedRecursiveGroup = tt.recursiveGroup
			r.markPropertiesDirty()

			r.savePropertiesEdit()

			gotErrorOverlay := r.activePage == errorPage
			if gotErrorOverlay != tt.wantErrorOverlay {
				t.Errorf("error overlay shown = %v, want %v", gotErrorOverlay, tt.wantErrorOverlay)
			}
		})
	}
}

// TestCancelPropertiesEditDiscardsChanges pins that Cancel never touches
// the real file, even after a permission bit was toggled.
func TestCancelPropertiesEditDiscardsChanges(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	r.togglePermBit(fieldPermOtherRead)
	if !r.properties.Dirty {
		t.Fatal("setup: should be dirty after toggling a bit")
	}

	r.cancelPropertiesEdit()

	if r.activePage != "" {
		t.Errorf("activePage = %q after Cancel, want closed", r.activePage)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o644 {
		t.Errorf("mode = %o after Cancel, want unchanged 0644", fi.Mode().Perm())
	}
}

// TestPropertiesCancelButtonClickStillClosesOverlay pins the fix for a
// real regression: hashesMouseCapture (installed on r.properties.Pages itself
// — see its own doc comment) used to swallow a click meant for Cancel
// into computeHashes instead, and leave Properties open — because
// tview.Pages gives every visible page (properties.Text included) the
// same rect as the Pages itself, covering the Cancel/Save row too, not
// just properties.Text's own content lines. Dispatched through
// r.properties.Pages.MouseHandler() the way a real click arrives — the
// existing TestCancelPropertiesEditDiscardsChanges calls
// cancelPropertiesEdit directly, which bypasses this routing entirely
// and so never would have caught it.
func TestPropertiesCancelButtonClickStillClosesOverlay(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.panel.SetRect(0, 0, 80, 24)
	r.target = path
	r.openProperties()

	screen := drawPropertiesAtCurrentRect(t, r)
	defer screen.Fini()

	x, y, w, h := r.properties.CancelBtn.GetRect()
	clickX, clickY := x+w/2, y+h/2

	consumed, _ := r.properties.Pages.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(clickX, clickY, tcell.Button1, 0), func(tview.Primitive) {})
	if !consumed {
		t.Error("click on Cancel should be consumed")
	}
	if r.activePage != "" {
		t.Errorf("activePage = %q after clicking Cancel, want closed", r.activePage)
	}
	if strings.Contains(r.properties.Text.GetText(true), "MD5:") {
		t.Error("clicking Cancel should not have computed hashes")
	}
}

// TestPropertiesSaveButtonClickStillSaves is
// TestPropertiesCancelButtonClickStillClosesOverlay's Save-button
// counterpart, pinning the same fix.
func TestPropertiesSaveButtonClickStillSaves(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.panel.SetRect(0, 0, 80, 24)
	r.target = path
	r.openProperties()
	r.togglePermBit(fieldPermOtherRead) // a real, staged change for Save to actually apply

	screen := drawPropertiesAtCurrentRect(t, r)
	defer screen.Fini()

	x, y, w, h := r.properties.SaveBtn.GetRect()
	clickX, clickY := x+w/2, y+h/2

	consumed, _ := r.properties.Pages.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(clickX, clickY, tcell.Button1, 0), func(tview.Primitive) {})
	if !consumed {
		t.Error("click on Save should be consumed")
	}
	if r.activePage != "" {
		t.Errorf("activePage = %q after clicking Save, want closed", r.activePage)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o640 {
		t.Errorf("mode = %o after Save, want the staged change applied (0640 — other-read toggled off from 0644)", fi.Mode().Perm())
	}
}

// TestCaptureOutsideClickBlockedWhilePropertiesDirty pins the user's own
// requirement: once a field's been touched, a click outside Properties
// must not close it — Cancel or Save is the only way out from there.
func TestCaptureOutsideClickBlockedWhilePropertiesDirty(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()
	r.togglePermBit(fieldPermOtherRead) // any touch marks it dirty

	x, y := outsidePropertiesClick(r)
	action, event := r.captureOutsideClick(tview.MouseLeftClick, tcell.NewEventMouse(x, y, tcell.Button1, 0))

	if r.activePage != propertiesPage {
		t.Errorf("activePage = %q, want Properties to still be open", r.activePage)
	}
	if action != tview.MouseConsumed || event != nil {
		t.Errorf("outside click while dirty should be consumed and swallowed, got action=%v event=%v", action, event)
	}
}

// TestCaptureOutsideClickClosesPropertiesBeforeAnyEdit pins that nothing
// changes for the "haven't touched anything yet" case — the existing
// click-outside-closes behavior every other overlay already has.
func TestCaptureOutsideClickClosesPropertiesBeforeAnyEdit(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()

	x, y := outsidePropertiesClick(r)
	r.captureOutsideClick(tview.MouseLeftClick, tcell.NewEventMouse(x, y, tcell.Button1, 0))

	if r.activePage != "" {
		t.Errorf("activePage = %q, want Properties closed by the outside click", r.activePage)
	}
}

// outsidePropertiesClick returns a screen position guaranteed to fall
// outside r.properties.Pages' actual rect — computed from that rect rather
// than assumed (e.g. (0,0)), since r.properties.Pages is positioned relative to
// r.menu's own rect (see openProperties), which is wherever it happens
// to default to when a test opens Properties directly instead of through
// a real right-click (showMenu) first.
func outsidePropertiesClick(r *Root) (x, y int) {
	px, py, pw, ph := r.properties.Pages.GetRect()
	return px + pw + 10, py + ph + 10
}

// TestPropertiesButtonsVisibleImmediately pins the fix for the stray
// placeholder blank row bug the user reported, and the closely related
// request behind it: Cancel/Save show up the moment Properties opens,
// not only once a field's been touched — resizeProperties always
// reserved a row for them, but they used to stay hidden (and that row
// blank) until markPropertiesDirty first ran.
func TestPropertiesButtonsVisibleImmediately(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()

	if r.properties.Dirty {
		t.Fatal("setup: should not be dirty right after opening")
	}
	visible := r.properties.Pages.GetPageNames(true)
	for _, p := range visible {
		if p == "buttons" {
			return
		}
	}
	t.Errorf("buttons page should be visible right after opening, visible pages: %v", visible)
}

// TestCapturePropertiesKeyTabNavigatesInsteadOfClosing pins the fix for
// the bug the user reported ("Datum und Uhrzeit lassen sich nicht
// ändern"): Tab used to fall through to TextView's own default handling
// and close Properties outright — discarding every staged edit with no
// way back — instead of moving keyboard focus to the next field, the way
// it's supposed to.
func TestCapturePropertiesKeyTabNavigatesInsteadOfClosing(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()
	r.togglePermBit(fieldPermOtherRead) // any touch marks it dirty, same as the real bug report's state

	if got := r.capturePropertiesKey(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone)); got != nil {
		t.Error("capturePropertiesKey should consume Tab")
	}
	if r.activePage != propertiesPage {
		t.Errorf("activePage = %q after Tab, want Properties to stay open", r.activePage)
	}
	if r.properties.FocusIndex != 0 {
		t.Errorf("properties.FocusIndex = %d after Tab from nothing focused, want 0 (Name)", r.properties.FocusIndex)
	}
}

// TestCapturePropertiesKeyEnterActivatesFocusedField is
// TestCapturePropertiesKeyTabNavigatesInsteadOfClosing's Enter
// counterpart: once Tab has moved focus onto a field, Enter activates it
// (the same as clicking it) instead of closing the overlay.
func TestCapturePropertiesKeyEnterActivatesFocusedField(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()

	r.capturePropertiesKey(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone)) // -> Name
	if got := r.capturePropertiesKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone)); got != nil {
		t.Error("capturePropertiesKey should consume Enter")
	}

	if got := r.properties.EditField.GetText(); got != "apple.txt" {
		t.Errorf("Enter on the focused Name field should open the inline editor pre-filled with %q, got %q", "apple.txt", got)
	}
	if r.activePage != propertiesPage {
		t.Errorf("activePage = %q, want Properties to stay open", r.activePage)
	}
}

// TestPropertiesFocusCyclesFieldsThenButtonsThenWraps drives Tab through
// the real dispatch path all the way around the loop once: repeated
// capturePropertiesKey calls (properties.Text has real focus) through
// every field stop in propertyFieldOrder, then — once focus reaches a
// button — that button's own InputHandler (see newPropertiesButtons'
// SetExitFunc), through Cancel, Save, and the wrap back to the first
// field.
// propertiesEditFieldOpen reports whether the shared inline text editor
// (see activateInlineTextField) is currently the one showing — used
// below to decide whether the next Tab/Backtab should be dispatched
// through it (finishPropertyEdit, the same as InputField's own
// SetDoneFunc would) or through capturePropertiesKey (properties.Text's
// own navigation), matching whichever one actually holds real keyboard
// focus in the real app at that point.
func propertiesEditFieldOpen(r *Root) bool {
	for _, p := range r.properties.Pages.GetPageNames(true) {
		if p == "editfield" {
			return true
		}
	}
	return false
}

// TestPropertiesFocusCyclesFieldsThenButtonsThenWraps drives Tab all the
// way around the loop once, dispatching each press through whichever
// widget would really have focus at that point — properties.EditField
// once a field has auto-opened (see isAutoEditField), properties.Text
// otherwise — through every field stop in propertyFieldOrder, Cancel,
// Save, and the wrap back to the first field (auto-opening it again).
func TestPropertiesFocusCyclesFieldsThenButtonsThenWraps(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()

	n := len(r.currentFieldOrder())
	tab := tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone)
	noSetFocus := func(tview.Primitive) {}

	tabOnce := func() {
		if propertiesEditFieldOpen(r) {
			r.finishPropertyEdit(tcell.KeyTab) // commit + advance, same as InputField's own SetDoneFunc
		} else {
			r.capturePropertiesKey(tab)
		}
	}

	for i := 0; i < n; i++ {
		tabOnce()
		if r.properties.FocusIndex != i {
			t.Fatalf("after %d Tabs, properties.FocusIndex = %d, want %d", i+1, r.properties.FocusIndex, i)
		}
	}

	tabOnce() // off the last field -> Cancel
	if r.properties.FocusIndex != n {
		t.Fatalf("properties.FocusIndex = %d, want Cancel (%d)", r.properties.FocusIndex, n)
	}

	r.properties.CancelBtn.InputHandler()(tab, noSetFocus) // Cancel -> Save
	if r.properties.FocusIndex != n+1 {
		t.Fatalf("properties.FocusIndex = %d, want Save (%d)", r.properties.FocusIndex, n+1)
	}

	r.properties.SaveBtn.InputHandler()(tab, noSetFocus) // Save -> wraps to the first field
	if r.properties.FocusIndex != 0 {
		t.Errorf("properties.FocusIndex = %d after wrapping, want 0", r.properties.FocusIndex)
	}
	if !propertiesEditFieldOpen(r) {
		t.Error("wrapping back to Name should auto-open its inline editor again")
	}
}

// TestSaveReachableViaKeyboardAfterEditingDate is the end-to-end
// regression test for the bug report itself: edit the Modified date via
// the inline field, then navigate onward and confirm Save using nothing
// but the real key-dispatch path (capturePropertiesKey, then the
// buttons' own InputHandler) — the edit must actually reach disk, not
// get silently discarded by Tab/Enter closing the overlay along the way.
func TestSaveReachableViaKeyboardAfterEditingDate(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	dateSpan, ok := findPropertySpan(r, fieldMtimeDate)
	if !ok {
		t.Fatal("no fieldMtimeDate span found")
	}
	r.activatePropertyField(dateSpan) // click the date field, same as a real click
	wantMtime := time.Date(2021, time.June, 15, r.stagedMtime.Hour(), r.stagedMtime.Minute(), r.stagedMtime.Second(), 0, time.Local)
	r.properties.EditField.SetText(wantMtime.Format("2006-01-02"))
	r.finishPropertyEdit(tcell.KeyEnter) // commit, same as a real Enter — focus returns to properties.Text

	tab := tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone)
	enter := tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone)
	noSetFocus := func(tview.Primitive) {}

	r.capturePropertiesKey(tab)                            // date -> time
	r.capturePropertiesKey(tab)                            // time -> Cancel
	r.properties.CancelBtn.InputHandler()(tab, noSetFocus) // Cancel -> Save
	r.properties.SaveBtn.InputHandler()(enter, noSetFocus) // activate Save

	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.ModTime().Equal(wantMtime) {
		t.Errorf("ModTime = %v, want %v — the date edit should have survived all the way to Save", fi.ModTime(), wantMtime)
	}
	if r.activePage != "" {
		t.Errorf("activePage = %q after Save, want closed", r.activePage)
	}
}

// TestSpaceActivatesFocusedButton pins the user's explicit request that
// either Enter or Space confirm a focused Cancel/Save button.
func TestSpaceActivatesFocusedButton(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()
	r.togglePermBit(fieldPermOtherRead) // 0644 -> 0640, something for Save to actually apply

	r.setPropertiesFocus(len(r.currentFieldOrder()) + 1) // Save

	space := tcell.NewEventKey(tcell.KeyRune, ' ', tcell.ModNone)
	if got := r.properties.SaveBtn.GetInputCapture()(space); got != nil {
		t.Error("space should be consumed by the Save button's input capture")
	}

	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o640 {
		t.Errorf("mode = %o, want 0640 — space on the focused Save button should have saved", fi.Mode().Perm())
	}
}

// TestTabAutoOpensTextFieldsButNotTogglesOrPicker pins isAutoEditField's
// exact split, per the user's own request: landing keyboard focus on
// Name/the octal value/Date/Time opens the inline editor immediately —
// no separate Enter needed just to start typing — but landing on a
// permission bit or Owner/Group does not, since those aren't free text
// (a toggle, or a heavier picker overlay not appropriate to pop open
// just by tabbing past on the way to some other field).
func TestTabAutoOpensTextFieldsButNotTogglesOrPicker(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()

	tab := tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone)

	r.capturePropertiesKey(tab) // -> Name (index 0), auto-edit
	if !propertiesEditFieldOpen(r) {
		t.Error("landing on Name should auto-open its inline editor")
	}

	r.finishPropertyEdit(tcell.KeyTab) // commit + advance -> first permission bit
	if propertiesEditFieldOpen(r) {
		t.Error("landing on a permission bit should not auto-open the inline editor")
	}
	if r.activePage != propertiesPage {
		t.Errorf("activePage = %q, want Properties still open", r.activePage)
	}

	octalIdx, _ := r.propertyFieldIndex(fieldPermOctal)
	r.setPropertiesFocus(octalIdx)
	if !propertiesEditFieldOpen(r) {
		t.Error("landing on the octal value should auto-open its inline editor")
	}

	r.finishPropertyEdit(tcell.KeyEnter) // conclude editing, stay on the octal field

	ownerIdx, _ := r.propertyFieldIndex(fieldOwner)
	r.setPropertiesFocus(ownerIdx)
	if propertiesEditFieldOpen(r) {
		t.Error("landing on Owner should not auto-open the inline editor (it opens the picker instead, on an explicit key/click)")
	}
}

// TestFinishPropertyEditEnterConcludesWithoutReopening pins the
// subtlety behind "jedes Feld braucht für jede Eingabe ein eigenes
// Return, um die Eingabe abzuschließen": pressing Enter while editing an
// auto-edit field must commit and *close* the editor, not immediately
// reopen it again on the very same keystroke — landing on such a field
// via a fresh Tab auto-opens it, but concluding an edit with its own
// Enter is a deliberate "I'm done with this one" action, not something
// that should loop back into edit mode by itself.
func TestFinishPropertyEditEnterConcludesWithoutReopening(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()

	nameSpan, _ := findPropertySpan(r, fieldName)
	r.activatePropertyField(nameSpan)
	r.properties.EditField.SetText("renamed.txt")
	r.finishPropertyEdit(tcell.KeyEnter)

	if r.stagedName != "renamed.txt" {
		t.Errorf("stagedName = %q, want %q", r.stagedName, "renamed.txt")
	}
	if propertiesEditFieldOpen(r) {
		t.Error("Enter should close the inline editor, not immediately reopen it")
	}
	nameIdx, _ := r.propertyFieldIndex(fieldName)
	if r.properties.FocusIndex != nameIdx {
		t.Errorf("properties.FocusIndex = %d, want to stay on Name (%d)", r.properties.FocusIndex, nameIdx)
	}
}

// TestPermBitKeyboardShortcuts pins the three keys the user asked for,
// alongside the existing Space/Enter toggle: the matching letter (r/w/x
// — see permFieldLetter) sets a permission bit on; Delete or '-' clears
// it; a non-matching letter does nothing.
func TestPermBitKeyboardShortcuts(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "apple.txt")
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatal(err)
	}

	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.target = path
	r.openProperties()

	idx, _ := r.propertyFieldIndex(fieldPermOwnerRead)
	r.setPropertiesFocus(idx)

	// The matching letter ('r' for a read bit) sets it on.
	if got := r.capturePropertiesKey(tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModNone)); got != nil {
		t.Error("the matching letter should be consumed")
	}
	if r.stagedMode != 0o400 {
		t.Errorf("stagedMode = %o, want 0400 after 'r'", r.stagedMode)
	}

	// A non-matching letter ('w' on a read bit) does nothing.
	if got := r.capturePropertiesKey(tcell.NewEventKey(tcell.KeyRune, 'w', tcell.ModNone)); got == nil {
		t.Error("a non-matching letter should not be consumed")
	}
	if r.stagedMode != 0o400 {
		t.Errorf("stagedMode = %o, want unchanged 0400 after a non-matching letter", r.stagedMode)
	}

	// Delete clears it.
	r.capturePropertiesKey(tcell.NewEventKey(tcell.KeyDelete, 0, tcell.ModNone))
	if r.stagedMode != 0 {
		t.Errorf("stagedMode = %o, want 0 after Delete", r.stagedMode)
	}

	// '-' also clears it (a no-op here, it's already off, but pins the key works).
	r.setPermBit(fieldPermOwnerRead, true) // back on, so '-' has something to clear
	r.capturePropertiesKey(tcell.NewEventKey(tcell.KeyRune, '-', tcell.ModNone))
	if r.stagedMode != 0 {
		t.Errorf("stagedMode = %o, want 0 after '-'", r.stagedMode)
	}

	// Space toggles, same as Enter.
	r.capturePropertiesKey(tcell.NewEventKey(tcell.KeyRune, ' ', tcell.ModNone))
	if r.stagedMode != 0o400 {
		t.Errorf("stagedMode = %o, want 0400 after Space toggles it on", r.stagedMode)
	}
}

// TestPropertiesDragCanMoveUpAndLeft is a regression test for a real,
// user-reported bug: Properties could only ever be dragged down/right,
// never up/left. Root cause: captureOutsideClick's own primitiveContains
// gate treated a drag's own MouseMove as "outside the overlay" the
// moment the cursor moved above/left of the not-yet-updated rect —
// which, starting a drag from the title bar (the window's own top row),
// an upward move does immediately — and let the event fall through
// toward Root's own ordinary position-based dispatch instead of ever
// reaching dragPropertiesMouseCapture at all. captureOutsideClick itself
// (not dragPropertiesMouseCapture directly) is what's under test here,
// since the bug was specifically in the gate in front of it, not in the
// drag math itself.
func TestPropertiesDragCanMoveUpAndLeft(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	// A generous, fixed-margin canvas: Properties' own width depends on
	// its content (owner/group names included — see resizeProperties),
	// which vary by real system user, so a real, CI-only failure on
	// macOS came from a screen/offset combination that left too little
	// room on the left for that platform's own (longer) username to
	// still fit before hitting clampToScreen's own left edge — 300 wide
	// against a window moved to just past its own midpoint leaves well
	// over 100 columns of margin either way, regardless of platform.
	drawRoot(t, r, 300, 40)
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()

	// Reposition comfortably away from every screen edge first — clampToScreen
	// would otherwise clip the up/left move below and make it
	// indistinguishable from the very bug this test exists to catch.
	r.moveProperties(150, 20)
	startX, startY, width, height := r.properties.Pages.GetRect()

	// Press on the title bar — the window's own top row — to start the
	// drag, the same as a real click there does.
	// hashesMouseCapture, not captureOutsideClick, for the initial press:
	// this is the link Pages' own normal dispatch calls once it routes an
	// in-bounds press to properties itself — captureOutsideClick's own
	// primitiveContains gate lets an in-bounds press through unchanged
	// (properties.Dragging is still false at this point), so it never
	// starts the drag by itself; that always happens one level further
	// in, exactly like the real pipeline.
	r.hashesMouseCapture(tview.MouseLeftDown, tcell.NewEventMouse(startX+2, startY, tcell.ButtonPrimary, 0))
	if !r.properties.Dragging {
		t.Fatal("setup: pressing the title bar should have started a drag")
	}

	// Move up and left, past the window's own current top-left corner —
	// exactly the direction that used to never register at all.
	newX, newY := startX-5, startY-3
	r.captureOutsideClick(tview.MouseMove, tcell.NewEventMouse(newX+2, newY, tcell.ButtonPrimary, 0))
	r.captureOutsideClick(tview.MouseLeftUp, tcell.NewEventMouse(newX+2, newY, tcell.ButtonNone, 0))

	gotX, gotY, gotWidth, gotHeight := r.properties.Pages.GetRect()
	if gotX != newX || gotY != newY {
		t.Errorf("rect = (%d,%d), want (%d,%d) — dragging up/left should move the window exactly like dragging down/right does", gotX, gotY, newX, newY)
	}
	if gotWidth != width || gotHeight != height {
		t.Errorf("size changed during a pure move: (%d,%d) -> (%d,%d), want unchanged", width, height, gotWidth, gotHeight)
	}
	if r.properties.Dragging {
		t.Error("properties.Dragging should be false after MouseLeftUp")
	}
}

// TestPropertiesDragStopsOnStrayButtonRelease pins dragPropertiesMouseCapture's
// own guard against a MouseMove that arrives with the button no longer
// held (released somewhere this code's own MouseLeftUp case never saw,
// e.g. outside the terminal) — the same stray-release case toolWindow's
// own drag already guards against.
func TestPropertiesDragStopsOnStrayButtonRelease(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	drawRoot(t, r, 120, 30)
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()

	startX, startY, _, _ := r.properties.Pages.GetRect()
	r.hashesMouseCapture(tview.MouseLeftDown, tcell.NewEventMouse(startX+2, startY, tcell.ButtonPrimary, 0))

	r.captureOutsideClick(tview.MouseMove, tcell.NewEventMouse(startX-5, startY-3, tcell.ButtonNone, 0))

	if r.properties.Dragging {
		t.Error("properties.Dragging should be false once a move arrives with no button held")
	}
}

// TestPropertiesCloseGlyphActsLikeCancel pins the user's own explicit
// request for a mouse-clickable close button on Properties' own title
// bar that behaves exactly like Cancel: clicking it must close the
// dialog without starting a drag, even while a real, in-progress edit
// would otherwise keep the dialog open for anything but Cancel/Save
// (see properties.Dirty's own doc comment) — cancelPropertiesEdit itself
// has no such gate, and this must reach it directly, not the generic
// "click outside" path that does.
func TestPropertiesCloseGlyphActsLikeCancel(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	drawRoot(t, r, 120, 30)
	r.target = filepath.Join(dir, "apple.txt")
	r.openProperties()
	r.properties.Dirty = true // an in-progress edit — Cancel must still work

	wx, wy, width, _ := r.properties.Pages.GetRect()
	closeX := wx + toolWindowCloseButtonCol(0, width)

	captured, _, handled := r.dragPropertiesMouseCapture(tview.MouseLeftDown, tcell.NewEventMouse(closeX, wy, tcell.ButtonPrimary, 0))

	if !handled || captured != tview.MouseConsumed {
		t.Fatal("clicking the close glyph should be handled and consume the click")
	}
	if r.properties.Dragging {
		t.Error("clicking the close glyph should not start a drag")
	}
	if r.activePage == propertiesPage {
		t.Error("activePage is still Properties, want it closed")
	}
}

// drawRoot gives the whole UI a real screen and draws it once, so every
// widget below has a genuine rectangle. Several positioning questions
// can only be asked after that: an undrawn tview primitive reports
// whatever rectangle it was last assigned, or none at all.
func drawRoot(t *testing.T, r *Root, width, height int) {
	t.Helper()
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen.Init: %v", err)
	}
	t.Cleanup(screen.Fini)
	screen.SetSize(width, height)
	r.SetRect(0, 0, width, height)
	r.Draw(screen)
}

// TestPropertiesOpensOnTheRowItIsAbout is a regression test for a real
// report: the Properties window always appeared at the same, too-high
// position, over the panel's own header — and in split view over
// whichever pane happened to be active rather than the one holding the
// file.
//
// The cause was that openProperties anchored on r.menu.GetRect(), and
// nothing ever calls SetRect on r.menu: only menuLayout, the Flex around
// it, is positioned. So the anchor was (0,0) until the context menu had
// been drawn at least once, and stale afterwards, with clampToPanel
// turning the zero into "the top of the panel".
//
// Restoring that anchor makes this fail: y comes back as the panel's own
// first row instead of the target row's.
func TestPropertiesOpensOnTheRowItIsAbout(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	drawRoot(t, r, 120, 30)

	// A row well down the listing, so "anchored on the row" and
	// "anchored at the top" are far apart and can't be confused.
	targetRow := 3
	r.panel.focusRow(targetRow)
	r.propertiesCurrentEntry()

	if r.activePage != propertiesPage {
		t.Fatalf("activePage = %q, want Properties open", r.activePage)
	}

	wantX, wantY, _, ok := r.panel.nameCellRect(targetRow)
	if !ok {
		t.Fatal("the target row has no rectangle even after drawing")
	}
	gotX, gotY, _, _ := r.properties.Pages.GetRect()

	panelX, panelY, _, _ := r.panel.GetInnerRect()
	if gotY == panelY && wantY != panelY {
		t.Errorf("Properties opened at the panel's own top row (y=%d) instead of the target row's (y=%d) — the old bug", gotY, wantY)
	}
	if gotY != wantY {
		t.Errorf("Properties y = %d, want the target row's own %d", gotY, wantY)
	}
	// x is checked as a range, not an exact match: clampToPanel pulls the
	// window left when it would otherwise overflow the panel, and how
	// wide it is depends on the content — owner and group names differ
	// between machines, which is exactly how this first failed, on macOS
	// only. The regression this test exists for was y, which is exact
	// above.
	if gotX > wantX || gotX < panelX {
		t.Errorf("Properties x = %d, want between the panel's own %d and the target row's %d", gotX, panelX, wantX)
	}
}

// TestPropertiesAnchorIgnoresTheContextMenu pins the specific mistake
// rather than only its symptom: the anchor must not come from a widget
// that is never positioned.
func TestPropertiesAnchorIgnoresTheContextMenu(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	drawRoot(t, r, 120, 30)
	r.panel.focusRow(3)
	r.target, r.targetRow = filepath.Join(dir, "apple.txt"), 3

	// Move the context menu somewhere absurd. The anchor must not follow.
	r.menu.SetRect(99, 99, 10, 10)

	x, y := r.propertiesAnchor()
	if x == 99 || y == 99 {
		t.Errorf("anchor = (%d, %d) — it followed the context menu", x, y)
	}
}
