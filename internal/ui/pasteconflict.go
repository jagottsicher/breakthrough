package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/activitylog"
	"github.com/jagottsicher/breakthrough/internal/fsops"
	"github.com/jagottsicher/breakthrough/internal/notify"
	"github.com/jagottsicher/breakthrough/internal/operations"
	"github.com/jagottsicher/breakthrough/internal/remotefs"
)

// fsCopy/fsMove are fsops.Copy/fsops.Move, indirected through package
// vars the same way dirSize/hashFile already are in detailssidebar.go/
// properties.go — so a test can substitute a controllable fake instead
// of touching a real filesystem, and can synchronize with pasteWalk's
// own background goroutine (see isolatePaste in pasteconflict_test.go).
var (
	fsCopy                  = fsops.Copy
	fsMove                  = fsops.Move
	fsMoveFollowingSymlinks = fsops.MoveFollowingSymlinks
)

// conflictResolution is one way to handle a single paste conflict — the
// destination already has something at the path a clipboard item would
// otherwise land on. Only resolveOverwrite/resolveMerge/resolveSkip
// make sense as a one-off, single-conflict answer; the other two are
// conditional rules, meant to be picked once and then applied to every
// conflict a paste runs into, not asked about individually (see
// chooseConflictResolution's own "forAll" parameter).
//
// resolveOverwrite and resolveMerge differ only for a directory
// conflict — see fsops.OverwriteMode's own doc comment for the two
// choices in full; for a plain file conflict, fsops.Copy/Move ignore
// the distinction entirely, and either resolves the same way. Both
// still get their own dialog options (see newPasteConflictDialog)
// rather than folding one into the other, or hiding whichever doesn't
// apply: knowing in advance whether a given conflict is a file or a
// directory would need this dialog to rebuild its own item list per
// conflict, and the label alone ("... into existing folder") already
// says plainly enough when Merge's own choice actually matters.
type conflictResolution int

const (
	resolveOverwrite conflictResolution = iota
	resolveMerge
	resolveSkip
	resolveOverwriteIfNewer
	resolveOverwriteIfSourceNotEmpty
)

// pasteConflict is one paste target whose own destination already had
// something at it by the time pasteWalk got to it — discovered there,
// and now either shown in r.pasteConflictDialog, or queued behind
// whichever one already is (see pasteJob.pending).
type pasteConflict struct {
	src, dst string
	srcInfo  os.FileInfo
	dstInfo  os.FileInfo
}

// queuedPaste is one Paste startPaste had to defer because another was
// already running when it was asked for — see startPaste/
// advancePasteQueue's own doc comments for the queue this becomes one
// entry of. Just the arguments startPaste itself takes, held until
// it's this one's turn.
type queuedPaste struct {
	items          []string
	cut            bool
	destDir        string
	followSymlinks bool

	// restoreDests/restoreTrashDir are Restore-from-Trash's own two
	// extra arguments (see startPaste's own doc comment on why Restore
	// reuses this whole machinery) — nil/"" for an ordinary Paste,
	// exactly like on pasteJob itself.
	restoreDests    []string
	restoreTrashDir string

	// srcClient/destClient mirror pasteJob's own identically-named
	// fields — nil/nil for an ordinary local Paste or a Restore (Trash
	// is always local).
	srcClient  remotefs.Client
	destClient remotefs.Client
}

// pasteJob is one Paste's own asynchronous, resumable state — see
// startPaste's own doc comment for the full shape end to end. Exactly
// one lives on Root at a time (r.pasteJob); a further Paste asked for
// while one is still running queues behind it instead (see
// r.pasteQueue/advancePasteQueue) rather than either racing two
// independent walks on the same destination directory or silently
// discarding whatever this one hadn't gotten to yet — see startPaste's
// own doc comment for why it used to do exactly that, and why it no
// longer does.
type pasteJob struct {
	ctx    context.Context
	cancel context.CancelFunc

	// opID is this job's own internal/operations.Tracker entry — set
	// once, right after r.operations.Start in reallyStartPaste, read by
	// finishPasteJob/cancelPasteJob/cancelPastePauseKeepQueue (Finish)
	// and requestPastePause/resumePastePause (SetState) — see root.go's
	// own operations field doc comment for why this exists alongside
	// activity.Logger/notify rather than instead of either.
	opID uint64

	// pauseMu guards resumeCh below — pause/resume (see their own doc
	// comments) are always called from the UI thread (Root.
	// requestPastePause/resumePasteJob), resumeCh itself is read from
	// pasteWalk's own background goroutine (see waitWhilePaused): the
	// one piece of job state genuinely shared between the two that
	// isn't already an atomic or a context, so the only one that needs
	// a lock of its own at all.
	pauseMu sync.Mutex
	// resumeCh is non-nil exactly while this job is paused — closed by
	// resume to release every waitWhilePaused call currently blocked on
	// it, then set back to nil so a further pause starts a fresh one
	// rather than trying to close an already-closed channel a second
	// time.
	resumeCh chan struct{}

	cut     bool
	destDir string

	// items is what this job was started with — finishPasteJob compares
	// it with the clipboard before clearing that.
	items []string

	// mergedDirs are the source folders of a Cut that mergeFolder split
	// into their children, outermost first. finishPasteJob removes the
	// ones that ended up empty.
	mergedDirs []string

	// sameServer: srcClient and destClient are two connections to the same
	// account on the same machine (one server open in two tabs).
	sameServer bool

	// srcClient/destClient are nil for an ordinary local Paste — the
	// same "nil means local" convention remotepaste.go's own
	// transferSide/clipboardSourceClient/Panel.remote already use
	// throughout. Set whenever either end of this job is a remote
	// connection, so pasteWalk/pasteOne/scanPasteBytes/pasteOverlaps can
	// each pick the right side of transferSide's own local/remote split
	// without this job needing a second, parallel type — see
	// remotepaste.go's own package doc comment for the phased rollout
	// this folds into (conflict resolution now shares the exact same
	// dialog/queue machinery a local Paste always has; byte-accurate
	// progress and attribute preservation stay local-only for now, both
	// clearly called out at their own call sites below).
	srcClient  remotefs.Client
	destClient remotefs.Client

	// skippedSymlinks collects a remote-involving job's own symlinks
	// left untouched (see pasteTransferItem's own doc comment for why —
	// unlike a local Paste, which always recreates one as a symlink,
	// there's no single right way to recreate one across two different
	// machines yet). Always empty for a purely local job. Reported
	// alongside job.errors in the same end-of-job summary (see
	// pasteSummaryError) rather than as a silent skip — the same
	// "explain rather than hide" choice remotePasteSummaryError already
	// made for the now-superseded remote-only engine this job type
	// replaces.
	skippedSymlinks []string

	// succeeded counts items actually copied/moved/restored so far —
	// incremented once per applyPasteOneResult's own success path.
	// Distinct from remaining (counts down regardless of outcome) and
	// errors (only genuine failures): a conflict resolved as Skip, or
	// as a no-op "if newer"/"if not empty" (see resolveConflictAsync),
	// settles the item via pasteItemDone directly without ever landing
	// here, so neither of those already-existing counters alone can
	// tell finishPasteJob how many items to report as a real state
	// change in the activity log.
	succeeded int

	// restoreDests, when non-nil, is Restore-from-Trash's own per-item
	// destination list, parallel to items (see Root.restoreSelectionFromTrash):
	// each trashed item's own original path, rather than the one shared
	// destDir every ordinary Paste has. destDir/destDirs both still get
	// set for a restore job (destDirs to the distinct set of
	// restoreDests' own parent directories — see reallyStartPaste), but
	// destDir itself is meaningless there and never actually read; only
	// pasteWalk's own per-item dst computation ever consults
	// restoreDests, and only when it's non-nil.
	//
	// Reusing this whole asynchronous, conflict-resolving machinery for
	// Restore rather than building a second, parallel one was a
	// deliberate design choice: Restore is architecturally the same
	// shape as Paste (move item(s) from one place to another), it needs
	// exactly the same six-option conflict dialog a destination that
	// already exists should raise, and duplicating that dialog and its
	// resolution logic a second time would just be a second place for
	// "no data loss, no silent overwrite" to be got wrong.
	//
	// restoreTrashDir is the trash directory every item in a restore job
	// came from — needed only to remove each item's own .trashinfo
	// sidecar (see fsops.RemoveTrashSidecar) once its real payload has
	// safely landed at its own restoreDests entry; "" for an ordinary
	// Paste, where there is no sidecar at all.
	restoreDests    []string
	restoreTrashDir string

	// destDirs is the set of directories a completed item should be
	// visible in — the destination-side counterpart to sourceDirs just
	// below, generalized so reloadPasteAffectedTabs never has to
	// special-case Restore's own per-item destinations against an
	// ordinary Paste's one shared destDir: for an ordinary Paste this is
	// simply {destDir: true}; for a Restore it's every distinct parent
	// directory across restoreDests (see reallyStartPaste, which fills
	// this in identically to how it already fills in sourceDirs).
	destDirs map[string]bool

	// followSymlinks is Shift+V's own flag (see
	// Root.pasteClipboardFollowingSymlinks) — plain Paste ('v') always
	// leaves this false, and every field/behavior below this comment is
	// completely unaffected by it either way. When true, every clipboard
	// item's own symlinks — its own top-level entry, if it is one, or
	// any found nested inside a directory being pasted — are replaced at
	// dst with a real copy of whatever they resolve to, instead of being
	// recreated as symlinks (see fsops.CopyOptions.FollowSymlinks, which
	// this flag maps straight onto for a Copy). For a Cut (job.cut also
	// true), pasteOne routes the item through fsops.MoveFollowingSymlinks
	// instead of fsops.Move — see that function's own doc comment for
	// the one property that matters most here: only the original link
	// itself is ever removed afterward, never whatever it points to,
	// however far away that actually lives (a different filesystem, a
	// network mount, ...).
	followSymlinks bool

	// skipAttributes/stableSymlinks/autoMergeDirectories are the Options
	// screen's own Copy/Move settings (settings.Copy*/settings.Move*, see
	// their own doc comments in config/settings.go), resolved exactly
	// once by reallyStartPaste — from settings.Copy* if !cut, from
	// settings.Move* if cut — and never re-read from r.settings again for
	// the rest of this job's own lifetime. Resolved once up front rather
	// than read live at each call site for the same reason destDirs/
	// sourceDirs already are (see their own doc comments): a long-running
	// paste job's own behavior has to stay consistent from item to item,
	// even if the user opens Options and changes one of these mid-job.
	//
	// skipAttributes is the negation of the user-facing
	// CopyPreserveAttributes/MovePreserveAttributes setting (see
	// fsops.CopyOptions.SkipAttributes' own doc comment for why the
	// opt-out itself, not the user-facing setting, is the field named to
	// match a zero-value-safe fsops API); stableSymlinks and
	// autoMergeDirectories map straight onto the identically-named
	// concepts.
	skipAttributes       bool
	stableSymlinks       bool
	autoMergeDirectories bool

	// sourceDirs is the set of directories every clipboard item's own
	// src lives in — computed once, up front, alongside job itself (see
	// reallyStartPaste). Only ever consulted for a Cut (see
	// reloadPasteAffectedTabs): once a Move actually lands, whatever tab
	// was showing that item's own source directory is stale — the row
	// is genuinely gone from there, not just newly arrived wherever it
	// landed. A plain Copy never touches its own source at all, so this
	// is simply never consulted there, even though it's computed
	// regardless (a handful of filepath.Dir calls — cheap enough not to
	// bother gating on job.cut at the one call site that fills it in).
	//
	// Almost always a single directory in practice — an ordinary Cut
	// only ever selects rows out of one panel's own current directory
	// (see clipboardTargets) — but computed generally off every item's
	// own actual parent rather than assumed to be a single directory: a
	// Cut made from search results (see Panel.searchMode) can hold rows
	// scattered across more than one real directory.
	sourceDirs map[string]bool

	// lastReloadedRemaining is the value of remaining (see its own doc
	// comment) as of the most recent reloadPasteAffectedTabs call —
	// initialized to len(items) in reallyStartPaste, the same starting
	// value remaining itself gets, so the very first tick with nothing
	// yet done correctly counts as "no change" too. animatePasteProgress's
	// own ticker compares this against the current remaining on every
	// tick and only actually reloads (updating this to match) when
	// they differ — i.e., when at least one more item has reached a
	// final outcome since the last reload, whether or not that outcome
	// changed anything a listing would show (a skip or an error changes
	// nothing on disk, but is cheap enough not to bother distinguishing
	// from a real copy/move here). Skipping the reload otherwise matters
	// for more than performance: Panel.load unconditionally clears
	// p.selected on every call, even for the exact same path (see its
	// own doc comment) — an unconditional reload on every tick would
	// otherwise keep wiping out a checkbox selection made in an
	// unrelated tab that just happens to be showing destDir/a
	// sourceDir, for the entire duration of a Paste, even on ticks
	// where nothing on disk changed at all.
	lastReloadedRemaining int

	// startedAt is when this job was created (see startPaste) — never
	// touched again. animatePasteProgress's own ticker uses it purely
	// to average an ETA over the whole run so far (see pasteETA), not
	// for anything correctness-sensitive.
	startedAt time.Time

	total int // clipboard items this job started with — never decremented, just for "N of M" reporting

	// remaining is decremented once for every clipboard item whose final
	// outcome (copied/moved, skipped, or errored) has been recorded —
	// see pasteItemDone. The job is finished once this reaches 0 *and*
	// no conflict is still pending or on screen (current/pending below).
	remaining int

	// ioMu serializes every pasteOne call's own real fsCopy/fsMove work
	// across however many goroutines this job spawns (still one per
	// item — see pasteWalk/resolveConflictAsync — not a bounded worker
	// pool): only one file actually copies/moves at a time, held for the
	// I/O itself only, released again before that same call's own
	// QueueUpdateDraw hand-off (which always blocks its caller until an
	// Application.Run() loop actually services it — verified directly
	// against tview's own application.go, not assumed — so holding this
	// through it would let one item's stuck hand-off (there's no such
	// loop in most of this package's own tests) starve every other
	// item's turn at the lock forever). This is what makes "which file
	// is this Paste working on right now" (see currentFile) a single,
	// well-defined answer instead of however many concurrent copies used
	// to race over it, and bounds a very large paste to one file's worth
	// of actual disk I/O in flight at a time — accepting, as a
	// deliberate trade-off, that a huge paste still starts one goroutine
	// per item up front, all but one of them just waiting on this lock;
	// a real bounded worker pool would be the next step if that count
	// ever became the actual bottleneck rather than the disk itself.
	ioMu sync.Mutex

	// currentFile is pasteOne's own "on it right now" — the absolute
	// path fsCopy/fsMove most recently reported via onFile, read by
	// animatePasteProgress's own ticker to render the status bar's
	// progress segment (see pasteProgressText). A plain atomic, not
	// funneled through QueueUpdateDraw: written directly from whichever
	// goroutine currently holds ioMu, the same "cheap, synchronous,
	// sampled on the reader's own schedule" contract Properties' own
	// hashBytesRead already follows, for the same reason (see
	// fsops.Hash's onProgress doc comment).
	currentFile atomic.Pointer[string]

	// bytesTotal is the sum of every real file's size across the whole
	// job's own clipboard selection (see fsops.TotalBytes — a symlink
	// contributes 0, a path this can't read contributes 0 rather than
	// failing the scan outright) — computed once, in its own
	// background goroutine started alongside pasteWalk itself (see
	// scanPasteBytes), rather than blocking Paste on it: a very large
	// selection's own scan could otherwise noticeably delay the very
	// first file actually starting to copy, exactly the kind of
	// upfront cost byte-accurate progress has always cost (see
	// pasteProgressText's own doc comment on this same trade-off before
	// this existed at all). 0 both before the scan finishes and for a
	// genuinely empty-of-bytes selection (all zero-byte files, say) —
	// deliberately not distinguished from each other with a separate
	// "scan done" flag, since every reader already treats "nothing to
	// show yet" and "nothing to show, full stop" exactly the same way:
	// skip the byte-based parts of the display, item-count progress and
	// the current file name keep working regardless either way.
	bytesTotal atomic.Int64

	// bytesBase, currentFileSize, and currentFileBytes together let
	// animatePasteProgress's own ticker compute a live "bytes done so
	// far, job-wide" total (see pasteProgressText) without pasteOne
	// ever having to report one directly itself. onFile (see pasteOne)
	// updates all three every time it reports a new path: the file that
	// was current a moment ago, if any, is guaranteed to be fully done
	// by then — only one file's content is ever being streamed at a
	// time across the whole job (see ioMu's own doc comment) — so its
	// own size folds into bytesBase right there, and
	// currentFileSize/currentFileBytes reset for the one now starting.
	// onBytes then only ever has to update currentFileBytes as that
	// one's own copy actually progresses. All three are plain atomics
	// for the same "single writer (whichever goroutine currently holds
	// ioMu), sampled reader (this ticker, on a different goroutine)"
	// reason currentFile above already is one.
	bytesBase        atomic.Int64
	currentFileSize  atomic.Int64
	currentFileBytes atomic.Int64

	// animFrame advances once per animatePasteProgress tick — purely
	// decorative (see hashAnimationFrames, reused here for the same
	// visual language), a "still alive" cue for a single very large file
	// where currentFile/remaining might otherwise sit unchanged a while.
	animFrame int

	pending []pasteConflict // discovered, not yet shown or resolved
	current *pasteConflict  // the one currently in r.pasteConflictDialog, if any

	// forAll is set the moment a "for all remaining" choice is made —
	// every conflict discovered from then on (already queued in pending,
	// or found later by pasteWalk, which keeps running regardless)
	// resolves against it immediately, with no further dialog at all.
	forAll *conflictResolution

	errors []error // genuine failures (permission, I/O, a full disk, ...) — never conflicts, which are expected and always resolved one way or another
}

// startPaste replaces the old, fully synchronous "copy every clipboard
// item in a plain for loop" with an async, resumable one — per the
// user's own explicit request: a conflict (something already at dst)
// must not block the rest of the list from being copied/moved in the
// background while its own dialog is open, and a second conflict
// discovered before the first is resolved queues behind it instead of
// stacking a second dialog on top (see pasteConflictFound).
//
// A Paste asked for while another is still running queues behind it
// (see r.pasteQueue/advancePasteQueue) rather than starting immediately
// — the user's own explicit report on what this used to do instead:
// startPaste unconditionally cancelled whatever was already running
// first, which meant every item that first job hadn't gotten to yet
// was simply abandoned, silently, with no error and no way to tell it
// had happened. A real queue runs every requested Paste to completion,
// in the order they were asked for, one at a time — matching the fact
// that every job's own real disk I/O was already serialized to one
// file at a time regardless (see pasteJob.ioMu's own doc comment);
// queueing the *next job* the same way just extends that one step
// further out, rather than pretending two independent jobs could ever
// usefully run at once on top of it.
func (r *Root) startPaste(items []string, cut bool, destDir string, followSymlinks bool, restoreDests []string, restoreTrashDir string, srcClient, destClient remotefs.Client) {
	if len(items) == 0 {
		return
	}
	if r.pasteJob != nil {
		r.pasteQueue = append(r.pasteQueue, queuedPaste{items: items, cut: cut, destDir: destDir, followSymlinks: followSymlinks, restoreDests: restoreDests, restoreTrashDir: restoreTrashDir, srcClient: srcClient, destClient: destClient})
		r.refreshStatusBar() // the "+N queued" suffix should update immediately, not wait for the next tick
		return
	}
	r.reallyStartPaste(items, cut, destDir, followSymlinks, restoreDests, restoreTrashDir, srcClient, destClient)
}

// reallyStartPaste is startPaste's own "actually begin" body, split out
// so advancePasteQueue can start the next queued Paste through exactly
// the same path once the current one is out of the way, rather than a
// second, drifting copy of the same setup.
func (r *Root) reallyStartPaste(items []string, cut bool, destDir string, followSymlinks bool, restoreDests []string, restoreTrashDir string, srcClient, destClient remotefs.Client) {
	ctx, cancel := context.WithCancel(context.Background())
	destDirs := map[string]bool{destDir: true}
	if restoreDests != nil {
		destDirs = distinctParentDirs(restoreDests)
	}
	var skipAttributes, stableSymlinks, autoMergeDirectories bool
	if cut {
		skipAttributes = !r.settings.MovePreserveAttributes
		stableSymlinks = r.settings.MoveStableSymlinks
		autoMergeDirectories = r.settings.MoveAutoMergeDirectories
	} else {
		skipAttributes = !r.settings.CopyPreserveAttributes
		stableSymlinks = r.settings.CopyStableSymlinks
		autoMergeDirectories = r.settings.CopyAutoMergeDirectories
	}
	job := &pasteJob{
		ctx: ctx, cancel: cancel, cut: cut, destDir: destDir, followSymlinks: followSymlinks,
		restoreDests: restoreDests, restoreTrashDir: restoreTrashDir, destDirs: destDirs,
		items: items, total: len(items), remaining: len(items), startedAt: time.Now(),
		sourceDirs:            distinctParentDirs(items),
		lastReloadedRemaining: len(items),
		skipAttributes:        skipAttributes,
		stableSymlinks:        stableSymlinks,
		autoMergeDirectories:  autoMergeDirectories,
		srcClient:             srcClient,
		destClient:            destClient,
		sameServer:            r.sameServer(srcClient, destClient),
	}
	source := destDir // Restore-from-Trash has no single meaningful "source" dir of its own (see restoreDests); an ordinary Paste's real source(s) are items themselves
	if len(items) == 1 {
		source = items[0]
	} else if len(items) > 1 {
		source = fmt.Sprintf("%d items", len(items))
	}
	job.opID = r.operations.Start(string(notify.CategoryPaste), source, destDir)
	r.pasteJob = job

	// Guarded the same way finishPasteJob is, not a bare "r.pasteJob =
	// nil": this same closure is shared across all three of this job's
	// own goroutines below, so a second one panicking right after the
	// first already recovered here would otherwise clear (and advance
	// the queue past) whatever job had *already* started next, rather
	// than this one's own already-settled state.
	onPanic := func() {
		if r.pasteJob != job {
			return
		}
		r.pasteJob = nil
		r.advancePasteQueue()
	}
	r.safeGo("paste", onPanic, func() { r.pasteWalk(job, items) })
	r.safeGo("paste progress animation", onPanic, func() { r.animatePasteProgress(job) })
	r.safeGo("paste byte scan", onPanic, func() { r.scanPasteBytes(job, items) })
	r.refreshStatusBar() // show the progress segment immediately, not just once the first tick lands
}

// distinctParentDirs returns the set of directories items themselves
// live in — filepath.Dir of each, deduplicated — see pasteJob.sourceDirs'
// own doc comment for what this is used for.
func distinctParentDirs(items []string) map[string]bool {
	dirs := make(map[string]bool, len(items))
	for _, item := range items {
		dirs[filepath.Dir(item)] = true
	}
	return dirs
}

// reloadPasteAffectedTabs reloads every open tab currently showing one
// of job.destDirs, not just r.panel — the same directory can be open in
// more than one tab (see syncClipboardHighlight's own doc comment for
// the same "one Root-level event, every matching tab needs to know"
// reasoning). destDirs is a single {destDir: true} set for an ordinary
// Paste, and every distinct parent directory across a Restore's own
// per-item restoreDests otherwise (see reallyStartPaste) — this never
// needs to know which shape it's looking at. For a Cut, a tab showing
// one of job.sourceDirs gets the
// same treatment: a Move that actually lands removes that row from
// there for real, not just wherever it landed — a real, user-reported
// gap (a tab left listing files already gone, sometimes for the whole
// rest of the job's own run if a conflict dialog was blocking
// finishPasteJob from ever running its own reload — see
// animatePasteProgress's own call site for why this no longer waits
// that long). Copy is deliberately left out of that half: its own
// source is never touched at all, nothing there could possibly be
// stale. A tab showing something else entirely — a search result's own
// directory, or any other unrelated path — is left exactly as it was;
// pasting shouldn't force-navigate or otherwise disturb it (see
// pasteClipboard's own doc comment). Any load failure is recorded the
// same way regardless of which call site (the periodic one below, or
// finishPasteJob's own final pass) actually hit it, so it surfaces in
// the one end-of-job summary either way.
func (r *Root) reloadPasteAffectedTabs(job *pasteJob) {
	r.forEachTab(func(p *Panel) {
		reload := job.destDirs[p.path] || (job.cut && job.sourceDirs[p.path])
		if !reload {
			return
		}
		if err := p.load(p.path); err != nil {
			job.errors = append(job.errors, err)
		}
	})
}

// advancePasteQueue starts the next queued Paste, if any, once
// r.pasteJob has just gone back to nil — called from both
// finishPasteJob (the current job ran to completion) and cancelPasteJob
// (it was cancelled outright) after each has settled its own job's
// wrap-up, so the two never race over who starts the next one.
func (r *Root) advancePasteQueue() {
	if len(r.pasteQueue) == 0 {
		return
	}
	next := r.pasteQueue[0]
	r.pasteQueue = r.pasteQueue[1:]
	r.reallyStartPaste(next.items, next.cut, next.destDir, next.followSymlinks, next.restoreDests, next.restoreTrashDir, next.srcClient, next.destClient)
}

// scanPasteBytes runs once per job, in its own goroutine started
// alongside pasteWalk itself (see startPaste) rather than before it:
// walking the whole selection to size it exactly is the one real cost
// of showing byte-accurate progress at all (see
// pasteJob.bytesTotal's own doc comment), and paying it up front,
// blocking, would delay the very first file actually starting to copy
// for however long a very large selection takes to size — this way the
// two run fully concurrently, and the byte-based parts of the display
// simply switch on once this finishes, whenever that happens to be,
// with the item-count progress and current file name working from the
// very first tick regardless.
//
// A no-op once either end of job is remote: fsops.TotalBytes only
// knows how to walk a real local tree. bytesTotal simply stays 0 for
// the rest of such a job's own run, which every reader already treats
// exactly the same as "the scan hasn't finished yet" (see
// pasteJob.bytesTotal's own doc comment) — item-count progress and the
// current file name keep working regardless; only the byte-based
// portion of the display is unavailable. A real remote byte-total scan
// (recursively listing the remote side, summing Size across every
// entry) is real, deliberately out-of-scope-for-now work, the same
// class of gap this project already calls out elsewhere for a
// remote-involving Paste (see remotepaste.go's own package doc
// comment) rather than something silently forgotten.
func (r *Root) scanPasteBytes(job *pasteJob, items []string) {
	if job.srcClient != nil || job.destClient != nil {
		return
	}
	total := fsops.TotalBytes(job.ctx, items)
	if job.ctx.Err() != nil {
		return // cancelled or superseded before the scan finished — nothing left to report this to
	}
	job.bytesTotal.Store(total)
	r.app.QueueUpdateDraw(func() {
		if job.ctx.Err() != nil {
			return
		}
		r.refreshStatusBar()
	})
}

// cancelPasteJob stops whatever paste is currently running, if any — the
// pause dialog's own "Cancel everything" answer (see
// cancelPastePauseEverything in pastepause.go), or the confirmed
// "cancel it and quit" answer (see confirmQuitWhilePasting). pasteWalk
// itself checks job.ctx.Err() between every item and stops there;
// whichever single item was already handed off to its own pasteOne
// goroutine either finishes that one last file (a Copy — see
// pasteOne's own doc comment on why job.ctx is deliberately kept out of
// CopyOptions) or is interrupted mid-write, its source left untouched
// (a Cut — job.ctx is passed to MoveOptions.Ctx precisely so cancelling
// here reaches it too). Either way its own result is discarded once it
// does report back (see pasteOne's own job-identity check).
//
// Also drops the whole queue behind it (see r.pasteQueue), not just
// this one job: both callers are a deliberate, explicit "stop
// everything" — see cancelPastePauseKeepQueue in pastepause.go for the
// narrower answer that cancels only the current job and lets the rest
// of the queue proceed — and continuing on to whatever was queued right
// after either one would be a new surprise of exactly the kind this
// whole queue exists to prevent (see startPaste's own doc comment).
// Unlike finishPasteJob, this deliberately does not call
// advancePasteQueue.
func (r *Root) cancelPasteJob() {
	if r.pasteJob == nil {
		return
	}
	r.finishPasteOperation(r.pasteJob, operations.OutcomeCancelled)
	r.pasteJob.cancel()
	if r.pasteJob.current != nil && r.activePage == pasteConflictPage {
		r.hideOverlay()
	}
	r.pasteJob = nil
	r.pasteQueue = nil
}

// finishPasteOperation closes out job's own internal/operations.
// Tracker entry — outcome supplied by the caller (finishPasteJob's own
// succeeded/errors counters decide it for a normal completion;
// cancelPasteJob/cancelPastePauseKeepQueue always pass
// operations.OutcomeCancelled, since neither of those ever reaches
// finishPasteJob at all — see its own "already superseded/cancelled"
// early return). Without this at both of those call sites too, a
// cancelled job's own Operation would sit stuck in StateRunning
// forever, visible as still "in progress" to anything reading the
// Tracker.
func (r *Root) finishPasteOperation(job *pasteJob, outcome operations.Outcome) {
	errs := make([]string, len(job.errors))
	for i, err := range job.errors {
		errs[i] = err.Error()
	}
	r.operations.Finish(job.opID, outcome, job.succeeded, len(job.errors), len(job.skippedSymlinks), errs)
}

// pasteWalk is startPaste's own background body — walks items in order,
// copying/moving each one immediately unless its own destination
// already exists, in which case it hands the conflict to the UI thread
// (see pasteConflictFound) and moves straight on to the next item
// without waiting for it to be resolved. Every item gets its own
// freshly-spawned goroutine (see pasteOne/pasteConflictFound) rather
// than running in this one, in order, one after another: tview's own
// Application.QueueUpdateDraw always blocks its caller until the event
// loop actually gets to it (verified directly against tview's own
// application.go, not assumed), so a plain, sequential loop calling it
// directly would have this whole walk stall on the very first item's
// own hand-off, defeating the entire point of any of this running in
// the background at all. This loop itself, then, only ever does a fast
// os.Lstat per item and immediately moves on — never anything that
// could itself block waiting on the UI thread. The real disk I/O each
// of those goroutines eventually does is still serialized to one at a
// time (see pasteJob.ioMu's own doc comment) — this loop just starts
// them all without waiting for that turn.
//
// A real, accepted trade-off from spawning one goroutine per item
// rather than working through them one at a time: a very large paste
// (many hundreds of files at once) starts that many goroutines
// concurrently — mostly just waiting on ioMu, not actually touching the
// disk at once, but still that many live goroutines — instead of
// bounding how many exist at all. Fine for the sizes this app's own
// target use actually pastes at once; a real bounded worker pool would
// be the next step if that ever stopped being true.
// pause marks job as paused — see resumeCh's own doc comment.
// waitWhilePaused (called from pasteWalk's own background goroutine) is
// what actually blocks on it; pause itself only ever runs on the UI
// thread (Root.requestPastePause) and returns immediately either way.
// Idempotent: pausing an already-paused job (Ctrl+C pressed twice
// before a decision is made, say) reuses the existing resumeCh rather
// than leaking a second one nothing would ever close.
func (job *pasteJob) pause() {
	job.pauseMu.Lock()
	defer job.pauseMu.Unlock()
	if job.resumeCh == nil {
		job.resumeCh = make(chan struct{})
	}
}

// resume releases every waitWhilePaused call currently blocked on this
// job's own resumeCh, and clears it so a further pause starts a fresh
// one. A no-op if the job isn't actually paused (resumeCh already nil)
// — safe to call unconditionally from whichever of the pause dialog's
// own answers ends up continuing the walk (see resumePasteJob).
func (job *pasteJob) resume() {
	job.pauseMu.Lock()
	defer job.pauseMu.Unlock()
	if job.resumeCh != nil {
		close(job.resumeCh)
		job.resumeCh = nil
	}
}

// waitWhilePaused blocks pasteWalk's own loop, between items, for as
// long as job is paused — released either by resume (a fresh iteration
// then finds resumeCh nil and returns immediately) or by the job being
// cancelled out from under it while waiting (job.ctx.Done()), so a
// paste paused and then cancelled outright, rather than resumed, still
// unblocks and winds down instead of hanging forever. Called before
// every item, the same place job.ctx.Err() is already checked — a paste
// currently paused when the very last already-in-flight item finishes
// simply stops there, reporting nothing further, until resumed or
// cancelled.
func (job *pasteJob) waitWhilePaused() {
	for {
		job.pauseMu.Lock()
		ch := job.resumeCh
		job.pauseMu.Unlock()
		if ch == nil {
			return
		}
		select {
		case <-ch:
		case <-job.ctx.Done():
			return
		}
	}
}

func (r *Root) pasteWalk(job *pasteJob, items []string) {
	for i, src := range items {
		if job.ctx.Err() != nil {
			return // superseded by a newer paste, or cancelled outright — see cancelPasteJob
		}
		job.waitWhilePaused()
		if job.ctx.Err() != nil {
			return // cancelled while paused — see waitWhilePaused
		}
		src := src
		// restoreDests[i], when set, is this item's own real destination
		// (a trashed item's own original path — see
		// Root.restoreSelectionFromTrash) — every item in a Restore job
		// has its own, rather than sharing job.destDir the way an
		// ordinary Paste's items all do.
		dst := filepath.Join(job.destDir, filepath.Base(src))
		if job.restoreDests != nil {
			dst = job.restoreDests[i]
		}

		// Checked before anything else, including the conflict scan just
		// below: pasting a file back into the very directory it's already
		// in, or a directory into one of its own subdirectories, must
		// never even reach fsCopy/fsMove, let alone a conflict dialog that
		// would offer "Overwrite" as if this were an ordinary collision —
		// choosing it here would destroy the only copy there ever was (a
		// real bug found and fixed at fsops.Copy/Move's own level too, see
		// fsops.Overlaps' own doc comment for the full reasoning); this is
		// what makes the item never start at all instead, reported as a
		// genuine error like any other real failure. pasteOverlaps folds
		// in the identical check for a same-connection remote job too —
		// see its own doc comment.
		if pasteOverlaps(job, src, dst) || overlapsThroughAlias(job, src, dst) {
			r.reportPasteOutcome(job, func() {
				r.recordPasteError(job, fmt.Errorf("%s: source and destination are the same, or one is inside the other", filepath.Base(src)))
			})
			continue
		}

		destSide := transferSide{client: job.destClient}
		srcSide := transferSide{client: job.srcClient}

		dstInfo, notExist, err := destSide.statOrNotExist(dst)
		switch {
		case err != nil:
			r.reportPasteOutcome(job, func() { r.recordPasteError(job, err) })
		case notExist:
			r.safeGo("paste", func() { r.pasteItemDone(job) }, func() {
				// force is false — no conflict here at all — so mode is
				// never actually consulted; ReplaceEntirely is just the
				// harmless, arbitrary placeholder for that.
				r.pasteOne(job, src, dst, false, fsops.ReplaceEntirely)
			})
		default:
			srcInfo, err := srcSide.lstat(src)
			if err != nil {
				r.reportPasteOutcome(job, func() { r.recordPasteError(job, err) })
				continue
			}
			// "Dive into subdir if exists": when both sides of the
			// conflict are directories and the relevant Copy/Move setting
			// is on, resolve it as a merge immediately, the same outcome
			// the conflict dialog's own "Merge" answer would give,
			// without ever showing that dialog at all. A file-vs-file or
			// file-vs-directory conflict always still goes to the dialog
			// below, regardless of this setting — "merge" has no meaning
			// for either shape.
			if job.autoMergeDirectories && srcInfo.IsDir() && dstInfo.IsDir() {
				r.safeGo("paste", func() { r.pasteItemDone(job) }, func() {
					r.pasteOne(job, src, dst, true, fsops.MergeInto)
				})
				continue
			}
			conflict := pasteConflict{src: src, dst: dst, srcInfo: srcInfo, dstInfo: dstInfo}
			r.reportPasteOutcome(job, func() { r.pasteConflictFound(job, conflict) })
		}
	}
}

// maybeReloadPasteAffectedTabs calls reloadPasteAffectedTabs only if at
// least one more item has reached a final outcome since the last such
// reload (see job.lastReloadedRemaining's own doc comment) — the guard
// animatePasteProgress's own ticker applies on every tick, split out on
// its own so a test can drive it directly without a real ticker or an
// Application.Run() loop.
//
// This is the one place reloadPasteAffectedTabs runs *before* the whole
// job is done — a real, user-reported gap: everything that doesn't
// conflict already keeps copying/moving in the background while a
// conflict dialog sits open (see pasteWalk's own doc comment), but
// finishPasteJob's own reload only ever ran once every single item,
// conflicts included, had a final outcome — so a destination (or, for
// a Cut, source) tab stayed showing exactly what it did before Paste
// even started for as long as one open dialog took to answer, even
// once every non-conflicting item had already long finished landing or
// leaving for real, on disk. job.current being non-nil (a dialog is
// currently shown) plays no part in this decision at all — only
// whether an item's own outcome actually changed since the last look.
//
// Skipped entirely when nothing changed — mid-copy on one large file,
// say, or every tick before the very first item finishes — not just as
// a performance nicety: a same-path Panel.load unconditionally clears
// the checkbox selection even when nothing else changes, which an
// unconditional reload here would otherwise do, repeatedly, to an
// unrelated selection in any tab that happens to be showing destDir or
// a sourceDir, for the entire span of a long Paste.
func (r *Root) maybeReloadPasteAffectedTabs(job *pasteJob) {
	if job.remaining == job.lastReloadedRemaining {
		return
	}
	job.lastReloadedRemaining = job.remaining
	r.reloadPasteAffectedTabs(job)
}

// animatePasteProgress advances job.animFrame and redraws the status
// bar every hashAnimationInterval until job.ctx is done — mirrors
// Properties' own animateHashProgress (same interval, same idea: keep a
// "something is happening" cue moving smoothly regardless of how bursty
// the actual I/O is, decoupled from it on its own goroutine), reusing
// hashAnimationFrames' own glyph set for visual consistency with every
// other "in progress" indicator this app already shows. Also drives
// maybeReloadPasteAffectedTabs on the same cadence — see its own doc
// comment for what that actually does and why.
func (r *Root) animatePasteProgress(job *pasteJob) {
	ticker := time.NewTicker(hashAnimationInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if job.ctx.Err() != nil {
				return
			}
			r.app.QueueUpdateDraw(func() {
				if job.ctx.Err() != nil {
					return
				}
				job.animFrame++
				r.refreshStatusBar()
				r.maybeReloadPasteAffectedTabs(job)
			})
		case <-job.ctx.Done():
			return
		}
	}
}

// reportPasteOutcome runs fn on the UI thread via QueueUpdateDraw, from
// its own freshly-spawned goroutine rather than inline — see
// pasteWalk's own doc comment on why calling QueueUpdateDraw directly
// from that loop would stall it. Used for the two paths that need to
// reach the UI thread without also going through pasteOne's own I/O
// first: recording a stat failure, and handing a freshly-found conflict
// to pasteConflictFound.
func (r *Root) reportPasteOutcome(job *pasteJob, fn func()) {
	r.safeGo("paste", func() { r.pasteItemDone(job) }, func() {
		r.app.QueueUpdateDraw(fn)
	})
}

// pasteOne does one item's real Copy/Move — called from its own
// freshly-spawned goroutine either way, whether pasteWalk found no
// conflict at all or a conflict resolved to something other than "skip"
// (see resolveConflictAsync) — always off the UI thread, reporting back
// through QueueUpdateDraw once it's done either way. Which of the three
// (fsMove, fsMoveFollowingSymlinks, or fsCopy) actually runs depends on
// job.cut and job.followSymlinks together — see pasteJob.followSymlinks'
// own doc comment for what changes and why a dereferencing Cut needs a
// genuinely different function rather than just another CopyOptions
// field passed to fsMove.
//
// Checks job.ctx.Err() before touching the filesystem at all: a
// conflict resolved just as (or after) the job itself was cancelled —
// superseded by a newer Paste — shouldn't still write anything.
//
// job.ioMu (see its own doc comment) is held for the real fsCopy/fsMove
// call only — acquired right before, released again right after,
// deliberately before the QueueUpdateDraw hand-off below, which always
// blocks its own caller until serviced and must never hold up whichever
// other goroutine is waiting its own turn at the lock. onFile stores
// each real file/symlink fsCopy/fsMove is about to touch into
// job.currentFile as it goes (see its own doc comment) — a plain atomic
// write, not routed through QueueUpdateDraw itself: animatePasteProgress
// samples it on its own schedule, the same "no rate-limiting done at
// the source" contract fsops.Hash's own onProgress already follows.
// onFile also folds the *previous* file's own size into job.bytesBase
// and resets currentFileSize/currentFileBytes for the one now starting
// (see their own doc comment for why that inference is safe here); the
// os.Lstat it does for the new file's size is a small, synchronous cost
// paid once per file, on the same goroutine already about to do that
// file's own real I/O, not on the UI thread. onBytes then only updates
// currentFileBytes as that copy actually streams.
//
// mode is fsops.OverwriteMode — meaningless (see its own doc comment)
// unless force is true and the conflict turns out to be a directory,
// which is exactly why pasteWalk's own non-conflict call site can pass
// either value without it mattering at all: force is false there, so
// mode is never even consulted.
func (r *Root) pasteOne(job *pasteJob, src, dst string, force bool, mode fsops.OverwriteMode) {
	if job.ctx.Err() != nil {
		return
	}
	if job.srcClient != nil || job.destClient != nil {
		r.pasteOneRemote(job, src, dst, force, mode)
		return
	}
	onFile := func(path string) {
		job.currentFile.Store(&path)
		job.bytesBase.Add(job.currentFileSize.Load())
		var size int64
		if fi, err := os.Lstat(path); err == nil {
			size = fi.Size()
		}
		job.currentFileSize.Store(size)
		job.currentFileBytes.Store(0)
	}
	onBytes := func(copiedBytes int64) { job.currentFileBytes.Store(copiedBytes) }
	job.ioMu.Lock()
	// waitWhilePaused here, not (only) in pasteWalk's own per-item loop,
	// is what actually makes a pause take effect: pasteWalk itself
	// dispatches every item's own goroutine near-instantly (see its own
	// doc comment — no real I/O happens there at all, just an os.Lstat
	// per item), so for anything short of a very large job, every item
	// is typically already spawned and queued on job.ioMu well before a
	// user could react and press Ctrl+C at all — a pause check only in
	// that dispatch loop would then find nothing left to gate. ioMu
	// itself is the one genuine serialization point (see its own doc
	// comment: only one item's real I/O ever runs at a time, regardless
	// of how many goroutines are already alive), so checking here,
	// already holding it, is what actually guarantees "the current file
	// finishes, then nothing further starts, regardless of dispatch
	// order": whichever goroutine holds ioMu when a pause lands simply
	// finishes its own real Copy/Move normally; every other one already
	// queued behind Lock above only reaches this point, and blocks here,
	// once it's actually its own turn — never racing ahead of the pause
	// the way a check only before Lock could.
	job.waitWhilePaused()
	if job.ctx.Err() != nil {
		job.ioMu.Unlock()
		return
	}
	var err error
	if job.restoreTrashDir != "" {
		// The directory something was trashed from may be gone by now, and
		// without it there would be no way to get the item back at all.
		err = os.MkdirAll(filepath.Dir(dst), 0o755)
	}
	switch {
	case err != nil:
	case job.cut && job.followSymlinks:
		// See fsops.MoveFollowingSymlinks' own doc comment for the one
		// guarantee that matters most here: only the original link
		// itself is ever removed, never whatever it points to.
		// StableSymlinks is passed for documentation's sake only: with
		// FollowSymlinks always true here, nothing ever survives as a
		// link for it to rewrite (see MoveFollowingSymlinks' own doc
		// comment on why it doesn't even forward this field internally).
		err = fsMoveFollowingSymlinks(src, dst, fsops.MoveOptions{Force: force, Mode: mode, OnFile: onFile, OnBytes: onBytes, SkipAttributes: job.skipAttributes, StableSymlinks: job.stableSymlinks, Ctx: job.ctx})
	case job.cut:
		// Ctx: job.ctx — unlike the plain Copy default case just below,
		// a Cut is given the job's own cancellation context, so
		// cancelling this job interrupts whichever file is currently
		// streaming immediately rather than letting it finish, and,
		// critically, leaves its source untouched (see fsops.Move's own
		// doc comment: src is never removed until a successful copy has
		// already landed) — the user's own explicit requirement for a
		// cancelled Move, in contrast to a cancelled Copy, which keeps
		// job.ctx out of CopyOptions entirely for exactly the opposite
		// reason (see the default case below).
		err = fsMove(src, dst, fsops.MoveOptions{Force: force, Mode: mode, OnFile: onFile, OnBytes: onBytes, SkipAttributes: job.skipAttributes, StableSymlinks: job.stableSymlinks, Ctx: job.ctx})
	default:
		// Deliberately no Ctx here: a Copy in flight when this job is
		// cancelled always finishes writing the file it already started
		// rather than being interrupted mid-stream — the same "current
		// file always completes" contract this app has always had for
		// Copy, unaffected by adding cancellation support at all (see
		// job.cut's own Ctx above for the one case that now does
		// respect it, and why).
		err = fsCopy(src, dst, fsops.CopyOptions{Force: force, Mode: mode, FollowSymlinks: job.followSymlinks, OnFile: onFile, OnBytes: onBytes, SkipAttributes: job.skipAttributes, StableSymlinks: job.stableSymlinks})
	}
	job.ioMu.Unlock()
	r.app.QueueUpdateDraw(func() { r.applyPasteOneResult(job, src, dst, err) })
}

// pasteOneRemote is pasteOne's own branch once either end of job is
// remote — the same Force/Mode contract and job.ioMu/currentFile/
// bytesBase progress wiring, built on pasteTransferItem instead of
// fsCopy/fsMove (see its own doc comment for exactly how far that
// parity goes and where it doesn't yet: no byte-accurate size lookup
// per file — a remote Stat per file, on top of the one Lstat
// pasteWalk's own conflict check already paid for it, is real,
// deliberately out-of-scope-for-now cost this first version doesn't
// spend — so currentFileSize simply stays 0 here, same graceful
// degrade scanPasteBytes' own doc comment already describes for
// bytesTotal; no attribute preservation, since neither transferSide nor
// the Client interface exposes a "set mtime" call yet, only Chmod, and
// no followSymlinks — a symlink anywhere in the tree is always skipped,
// recorded in job.skippedSymlinks, never followed or recreated, the
// same as remotepaste.go's own now-superseded engine always did.
//
// For a Cut, the top-level source is removed only after its own copy
// genuinely succeeded — removeTransferSource's own Lstat-based,
// recurse-then-remove shape, exactly what the superseded
// runRemotePaste already used for the identical reason.
func (r *Root) pasteOneRemote(job *pasteJob, src, dst string, force bool, mode fsops.OverwriteMode) {
	srcSide := transferSide{client: job.srcClient}
	destSide := transferSide{client: job.destClient}
	onFile := func(path string) {
		job.currentFile.Store(&path)
		job.bytesBase.Add(job.currentFileSize.Load())
		// A real Lstat per file, not job-wide TotalBytes' own full
		// tree walk up front (see scanPasteBytes' own doc comment on
		// why that stays local-only): still one real network round
		// trip per file, but a single one, already paid for by
		// pasteTransferItem's own srcType lookup moments before this
		// same call — the one real, live-reported gap this closes is
		// a large single file (a video, say) that used to show a
		// permanently empty progress bar and a static filename for its
		// entire transfer, reading as "stuck" even while genuinely
		// still copying; the file name alone changing per item was
		// never enough of a live signal for anyone glancing at the bar
		// itself rather than reading the text next to it. Best-effort:
		// a failed lookup leaves size at 0, exactly the previous
		// always-0 behavior, rather than failing the transfer over a
		// cosmetic progress detail.
		var size int64
		if info, err := srcSide.lstat(path); err == nil {
			size = info.Size()
		}
		job.currentFileSize.Store(size)
		job.currentFileBytes.Store(0)
	}
	onBytes := func(copiedBytes int64) { job.currentFileBytes.Store(copiedBytes) }

	job.ioMu.Lock()
	// See pasteOne's own doc comment on why this has to be checked here,
	// already holding ioMu, rather than only in pasteWalk's own dispatch
	// loop.
	job.waitWhilePaused()
	if job.ctx.Err() != nil {
		job.ioMu.Unlock()
		return
	}
	skippedBefore := len(job.skippedSymlinks)
	var skipped bool
	var err error
	if force && mode == fsops.ReplaceEntirely && pasteOverlaps(job, dst, src) {
		// The other way round from pasteWalk's own check: dst contains
		// src, so making room for the copy would delete what is to be
		// copied. fsops.Copy/Move refuse the same thing locally.
		err = fmt.Errorf("%s contains %s — replacing it would delete the source", dst, src)
	} else {
		skipped, err = runPasteTransferItem(srcSide, destSide, src, dst, force, mode, onFile, onBytes, &job.skippedSymlinks)
	}
	if err == nil && job.cut && !skipped && job.ctx.Err() == nil {
		// ctx: a transfer can't be interrupted (see remotefs.Client), so a
		// cancelled Cut still gets here, and must keep its source.
		//
		// !skipped: src itself was a symlink, left untouched — nothing
		// was actually copied anywhere, so the original must survive
		// (the same guard runRemotePaste, this engine's now-superseded
		// predecessor, already applied for the identical reason).
		if n := len(job.skippedSymlinks) - skippedBefore; n > 0 {
			// Removing src now would delete those links for good: they
			// exist nowhere on the destination.
			err = fmt.Errorf("copied, but kept the original %s: %d symlink(s) inside it could not be transferred", src, n)
		} else if err = removeTransferSource(job.srcClient, src); err != nil {
			err = fmt.Errorf("copied, but could not remove the original %s: %w", src, err)
		}
	}
	job.ioMu.Unlock()
	r.app.QueueUpdateDraw(func() { r.applyPasteOneResult(job, src, dst, err) })
}

// applyPasteOneResult is pasteOne's own completion handling, split out
// on its own so a test can call it directly — bypassing the
// QueueUpdateDraw hop pasteOne itself needs in production (to stay
// thread-safe: it runs after real file I/O on a background goroutine)
// but which never fires in a test lacking a running Application.Run()
// loop, the same reason detailssidebar.go's own computeDetailsDirSize
// leaves its result-handling untestable through the goroutine and pins
// it directly instead (see TestComputeDetailsDirSizeStoresResult).
// pasteLogCategory is the activity log category a job's own items log
// under: CategoryRemote whenever either side is a remote connection
// (an SFTP transfer, regardless of direction), CategoryFileOps for a
// purely local job — matching srcClient/destClient's own "nil means
// local" convention (see pasteJob's own doc comment).
func pasteLogCategory(job *pasteJob) activitylog.Category {
	if job.srcClient != nil || job.destClient != nil {
		return activitylog.CategoryRemote
	}
	return activitylog.CategoryFileOps
}

// pasteLogVerb is the past-tense verb a job's own activity log lines
// use — Restore-from-Trash and Cut both also set job.cut (see
// restoreDests' own doc comment), so restoreDests is checked first.
func pasteLogVerb(job *pasteJob) string {
	switch {
	case job.restoreDests != nil:
		return "restored"
	case job.cut:
		return "moved"
	default:
		return "copied"
	}
}

func (r *Root) applyPasteOneResult(job *pasteJob, src, dst string, err error) {
	if job.ctx.Err() != nil {
		return
	}
	if err != nil {
		r.recordPasteError(job, err)
		return
	}
	job.succeeded++
	r.activity.Logger.Detail(pasteLogCategory(job), fmt.Sprintf("%s %q -> %q", pasteLogVerb(job), src, dst))
	if job.cut {
		// Only for a successful Move, not Copy: src is untouched by a
		// copy (still exactly what Details would already be showing, if
		// anything), and dst is a brand new path a copy could never
		// already have been the target of. A move, like a rename,
		// genuinely relocates the same real entry — Details needs to
		// keep following it under its new path.
		r.refreshDetailsIfShowing(src, dst)
		// A color label follows a genuine move the same way it follows
		// a rename (see root.go's own finishRename) or a Move-to-Trash
		// (see reallyMoveToTrash) — but only once both ends are real
		// local filesystem paths: job.srcClient/destClient non-nil means
		// one end is a remote connection, whose paths filelabels' own
		// local, path-keyed store was never meant to track (the same
		// Panel.isRemote() exclusion rowLabelBackground already applies
		// while browsing one). This one call covers both an ordinary
		// Cut+Paste move and Restore-from-Trash in one go (see
		// job.restoreDests' own doc comment on why Restore reuses this
		// exact same machinery) — src/dst are real paths either way, so
		// Rehome needed nothing special-cased for either.
		if job.srcClient == nil && job.destClient == nil {
			_ = r.labels.Rehome(src, dst)
		}
	}
	if job.restoreDests != nil {
		// The payload itself already landed safely at dst — this is
		// just removing the now-stale .trashinfo sidecar behind it.
		// Best-effort, its error deliberately discarded rather than
		// added to job.errors: an orphaned sidecar left behind here
		// isn't lost data, and ListTrash's own self-healing (see its
		// own doc comment: a sidecar whose files/ entry is already gone
		// no longer matches anything real) quietly cleans it up on the
		// next call regardless — not worth surfacing a scary "N of M
		// items failed" summary over something that fixes itself.
		_ = fsops.RemoveTrashSidecar(job.restoreTrashDir, filepath.Base(src))
	}
	r.pasteItemDone(job)
}

// recordPasteError records a genuine failure (not a conflict — those
// are never errors, only ever resolved one way or another) and marks
// this item's outcome as final.
func (r *Root) recordPasteError(job *pasteJob, err error) {
	job.errors = append(job.errors, err)
	r.activity.Logger.Error(pasteLogCategory(job), fmt.Sprintf("%s: %v", pasteLogVerb(job), err))
	r.pasteItemDone(job)
}

// pasteItemDone marks one clipboard item's outcome as final (copied/
// moved, skipped, or errored) — see pasteJob.remaining's own doc
// comment — and finishes the whole job once every item has one and no
// conflict is still pending or on screen.
func (r *Root) pasteItemDone(job *pasteJob) {
	job.remaining--
	if job.remaining <= 0 && job.current == nil && len(job.pending) == 0 {
		r.finishPasteJob(job)
	}
}

// finishPasteJob runs once every clipboard item has a final outcome and
// no conflict is left pending or on screen — reports every genuine
// failure collected along the way, not just the first the way the old
// synchronous pasteInto did (per the user's own explicit request — see
// feature_ideas.txt's own note on this being step one, before any real
// notification channel exists to send them to instead), reloads every
// open tab showing the destination or, for a Cut, one of the sources
// (per the user's own explicit request for an auto-reload there —
// initially only for the destination, then again once reported that a
// Cut's own source tab was left showing files no longer actually there),
// clears the clipboard once a clean (no errors) Cut has fully landed,
// and starts the next queued Paste, if any (see advancePasteQueue).
func (r *Root) finishPasteJob(job *pasteJob) {
	if r.pasteJob != job {
		return // already superseded/cancelled — see cancelPasteJob
	}
	if dirs := job.mergedDirs; len(dirs) > 0 {
		// Possibly remote, so not here on the UI goroutine; then back here.
		job.mergedDirs = nil
		r.safeGo("paste (emptied folders)", func() { r.finishPasteJob(job) }, func() {
			errs := removeEmptiedDirs(transferSide{client: job.srcClient}, dirs)
			r.app.QueueUpdateDraw(func() {
				job.errors = append(job.errors, errs...)
				r.finishPasteJob(job)
			})
		})
		return
	}
	r.pasteJob = nil
	if job.succeeded > 0 {
		r.activity.Logger.Action(pasteLogCategory(job), fmt.Sprintf("%s %d item(s)", pasteLogVerb(job), job.succeeded))
	}
	// Stops pasteWorker/animatePasteProgress (both select on job.ctx.Done()
	// — see their own doc comments): there's nothing left in job.work by
	// this point (every item already has a final outcome, or this
	// wouldn't have run at all — see pasteItemDone), so both goroutines
	// would otherwise sit blocked forever, doing nothing, until the
	// process exits.
	job.cancel()

	if job.cut && job.restoreDests == nil && len(job.errors) == 0 && len(job.skippedSymlinks) == 0 &&
		r.clipboardMatches(job.items, job.srcClient, true) {
		// clipboardMatches: whatever the user copied or cut while this
		// job was still running is not this job's to clear.
		//
		// job.restoreDests == nil excludes Restore-from-Trash: it also
		// sets job.cut (it genuinely is a move), but was never sourced
		// from r.clipboard in the first place — clearing it here would
		// silently discard an unrelated Copy/Cut the user still has
		// pending from a completely different action, just because a
		// Restore happened to finish while it was sitting there.
		//
		// len(job.skippedSymlinks) == 0: a skipped symlink was never
		// actually moved (see pasteOneRemote's own guard) — its original
		// is still sitting right there, so clearing the clipboard here
		// would leave it with nothing to paste it anywhere else with.
		//
		// Moved away cleanly; nothing left to paste again — goes through
		// setClipboard (not a bare "r.clipboard = nil"), the same as
		// Copy/Cut themselves, so every open tab's own row highlighting
		// and the status bar's own indicator clear along with it instead
		// of drifting stale.
		r.setClipboard(nil, false)
	}

	// One final reload, guaranteed correct regardless of how the
	// periodic ones during the job happened to land relative to the
	// very last item (see reloadPasteAffectedTabs' own doc comment for
	// what this actually touches and why).
	r.reloadPasteAffectedTabs(job)

	if len(job.errors) > 0 || len(job.skippedSymlinks) > 0 {
		summary := pasteSummaryError(job)
		r.showError(summary)
		r.notify.Push(notify.LevelError, notify.CategoryPaste, summary.Error())
	} else if job.succeeded > 0 {
		r.notify.Push(notify.LevelSuccess, notify.CategoryPaste,
			fmt.Sprintf("%s %d item(s)", pasteLogVerb(job), job.succeeded))
	}
	outcome := operations.OutcomeSucceeded
	if len(job.errors) > 0 {
		if job.succeeded > 0 {
			outcome = operations.OutcomePartial
		} else {
			outcome = operations.OutcomeFailed
		}
	}
	r.finishPasteOperation(job, outcome)

	// Once this job's own wrap-up above is fully settled, not before —
	// the next queued Paste (if any) starting mid-cleanup here could
	// otherwise interleave its own very first status-bar refresh with
	// this one's.
	r.advancePasteQueue()
}

// pasteSummaryError collects every genuine failure a job ran into into
// one message — a single error reports as itself, unchanged; more than
// one reports as "N of M items failed:" followed by each on its own
// line, the same "don't stack one overlay per failure" shape
// batchrename's/sedreplace's own multi-file summaries already use.
func pasteSummaryError(job *pasteJob) error {
	if len(job.errors) == 1 && len(job.skippedSymlinks) == 0 {
		return job.errors[0]
	}
	var b strings.Builder
	if len(job.errors) > 0 {
		fmt.Fprintf(&b, "%d of %d items failed:", len(job.errors), job.total)
		for _, err := range job.errors {
			fmt.Fprintf(&b, "\n  %s", err)
		}
	}
	if n := len(job.skippedSymlinks); n > 0 {
		if b.Len() > 0 {
			b.WriteString("; ")
		}
		// Recreating a symlink meaningfully across two different
		// machines has no single right answer this project has picked
		// yet — see pasteTransferItem's own doc comment.
		fmt.Fprintf(&b, "%d symlink(s) skipped (not supported yet for a remote connection)", n)
	}
	return fmt.Errorf("%s", b.String())
}

// pasteConflictFound is pasteWalk's own handoff to the UI thread for one
// discovered conflict — the one place a job's shared state
// (forAll/current/pending) is ever read or written, so it's the only
// thing that needs to be safe against pasteWalk's own concurrent
// progress through the rest of the list: this always runs via
// QueueUpdateDraw, serialized onto the same goroutine as every dialog
// button's own callback, so nothing here needs a mutex of its own.
func (r *Root) pasteConflictFound(job *pasteJob, c pasteConflict) {
	if job.ctx.Err() != nil {
		return
	}
	if job.forAll != nil {
		r.resolveConflictAsync(job, c, *job.forAll)
		return
	}
	if job.current != nil {
		job.pending = append(job.pending, c)
		r.refreshPasteConflictDialog(job)
		return
	}
	r.showPasteConflictDialog(job, c)
}

// resolveConflictAsync applies resolution to c. The two conditional
// rules (resolveOverwriteIfNewer/resolveOverwriteIfSourceNotEmpty) are
// decided right here, synchronously, from the stat info already
// gathered when the conflict was first found — no further disk access
// needed to know the answer. Whatever the outcome, the real work (if
// any) always happens in its own freshly-spawned goroutine, never on
// this one: this runs on the UI thread (a dialog button's own callback,
// or pasteConflictFound above finding forAll already set), which must
// never block on file I/O itself. pasteOne itself still serializes the
// actual fsCopy/fsMove call against every other item's own goroutine
// (see job.ioMu's own doc comment) — this just starts it without
// waiting for that turn, the same as pasteWalk's own non-conflicting
// items already do.
//
// For two folders the conditional rules can't be answered from the
// folders themselves (a directory's own size and mtime say nothing about
// the files in it), so those are applied file by file — see mergeFolder.
func (r *Root) resolveConflictAsync(job *pasteJob, c pasteConflict, resolution conflictResolution) {
	conditional := resolution == resolveOverwriteIfNewer || resolution == resolveOverwriteIfSourceNotEmpty
	if conditional && c.srcInfo.IsDir() && c.dstInfo.IsDir() {
		r.mergeFolder(job, c, resolution)
		return
	}

	mode := fsops.ReplaceEntirely
	switch resolution {
	case resolveSkip:
		r.pasteItemDone(job)
		return
	case resolveMerge:
		mode = fsops.MergeInto
	case resolveOverwriteIfNewer:
		if !c.srcInfo.ModTime().After(c.dstInfo.ModTime()) {
			r.pasteItemDone(job)
			return
		}
	case resolveOverwriteIfSourceNotEmpty:
		if !c.srcInfo.IsDir() && c.srcInfo.Size() == 0 {
			r.pasteItemDone(job)
			return
		}
	}
	r.safeGo("paste (conflict)", func() { r.pasteItemDone(job) }, func() {
		r.pasteOne(job, c.src, c.dst, true, mode)
	})
}

// folderChild is one entry of a source folder mergeFolder is working
// through: a conflict if the destination folder has the same name, a
// plain paste otherwise.
type folderChild struct {
	pasteConflict
	isNew bool // nothing at dst yet, dstInfo is nil
}

// mergeFolder applies a conditional rule to a folder that exists on both
// sides, one level at a time: every child becomes an item of job in its
// own right, so a file only one side has is always kept, and a file both
// have is replaced only if the rule holds for that file.
func (r *Root) mergeFolder(job *pasteJob, c pasteConflict, resolution conflictResolution) {
	r.safeGo("paste (folder conflict)", func() { r.pasteItemDone(job) }, func() {
		children, err := listFolderChildren(transferSide{client: job.srcClient}, transferSide{client: job.destClient}, c.src, c.dst)
		r.app.QueueUpdateDraw(func() { r.applyFolderChildren(job, c.src, children, err, resolution) })
	})
}

func listFolderChildren(srcSide, destSide transferSide, src, dst string) ([]folderChild, error) {
	entries, err := srcSide.list(src)
	if err != nil {
		return nil, err
	}
	children := make([]folderChild, 0, len(entries))
	for _, entry := range entries {
		child := folderChild{pasteConflict: pasteConflict{src: srcSide.join(src, entry.Name), dst: destSide.join(dst, entry.Name)}}
		if child.srcInfo, err = srcSide.lstat(child.src); err != nil {
			return nil, err
		}
		if child.dstInfo, child.isNew, err = destSide.statOrNotExist(child.dst); err != nil {
			return nil, err
		}
		children = append(children, child)
	}
	return children, nil
}

// applyFolderChildren is mergeFolder's own second half, on the UI
// goroutine. The children are counted before the folder itself is marked
// done, so job can't reach zero remaining items in between.
func (r *Root) applyFolderChildren(job *pasteJob, src string, children []folderChild, err error, resolution conflictResolution) {
	if job.ctx.Err() != nil {
		return
	}
	if err != nil {
		r.recordPasteError(job, err)
		return
	}
	job.total += len(children)
	job.remaining += len(children)
	if job.cut {
		job.mergedDirs = append(job.mergedDirs, src)
	}
	for _, child := range children {
		if child.isNew {
			r.safeGo("paste", func() { r.pasteItemDone(job) }, func() {
				r.pasteOne(job, child.src, child.dst, false, fsops.ReplaceEntirely)
			})
			continue
		}
		r.resolveConflictAsync(job, child.pasteConflict, resolution)
	}
	r.pasteItemDone(job)
}

// removeEmptiedDirs finishes the Cut of every folder mergeFolder split up
// (dirs, outermost first): innermost first, and only if nothing was left
// behind in it.
func removeEmptiedDirs(side transferSide, dirs []string) (errs []error) {
	for i := len(dirs) - 1; i >= 0; i-- {
		if left, err := side.list(dirs[i]); err != nil || len(left) > 0 {
			continue
		}
		if err := side.removeEmptyDir(dirs[i]); err != nil {
			errs = append(errs, fmt.Errorf("moved, but could not remove the empty folder %s: %w", dirs[i], err))
		}
	}
	return errs
}

// showPasteConflictDialog shows c (already resolved to be the one to
// ask about) in r.pasteConflictDialog — the one dialog every paste
// conflict shares, built once in NewRoot the same way newConfirmDialog
// is.
func (r *Root) showPasteConflictDialog(job *pasteJob, c pasteConflict) {
	job.current = &c
	r.renderPasteConflictDialog(job)
	r.resizePasteConflictDialog()
	r.pasteConflictDialog.SetCurrentItem(pasteConflictSkipItem) // "Skip" preselected — the safe default, the same "Cancel preselected" reasoning every other irreversible-leaning choice in this app already follows
	r.showOverlay(pasteConflictPage, r.pasteConflictDialog)
}

// refreshPasteConflictDialog re-renders the already-open dialog's own
// message — called when a further conflict queues up behind the one
// currently shown, so its own "(N more waiting)" count stays live
// rather than only being accurate the moment the dialog first opened.
// Also re-sizes it (see resizePasteConflictDialog): unlike this app's
// other dialogs, this one's own message can grow while it's already on
// screen, and its box was only ever sized for whatever the message
// said at the moment it first opened — without this, a longer "(N more
// waiting)" suffix gets silently clipped by the unchanged-width List
// box instead of ever becoming visible, no matter how long it waits.
func (r *Root) refreshPasteConflictDialog(job *pasteJob) {
	if job.current != nil {
		r.renderPasteConflictDialog(job)
		r.resizePasteConflictDialog()
	}
}

// resizePasteConflictDialog sizes and re-centers r.pasteConflictDialog
// for whatever its message currently says — shared by
// showPasteConflictDialog (first open) and refreshPasteConflictDialog
// (message changed while already open) rather than duplicated, since
// both need the exact same listSize/centeredOnScreen/SetRect sequence.
func (r *Root) resizePasteConflictDialog() {
	// Width has to cover whichever of the header (the conflict message,
	// which grows with "(N more waiting)" — see refreshPasteConflictDialog)
	// or the list itself (the eight resolution buttons) is wider — the
	// same reasoning openConfirm's own width calc gives, now that the
	// message lives in the header rather than as a list item.
	width, height := listSize(r.pasteConflictDialog)
	if headerWidth := tview.TaggedStringWidth(r.pasteConflictDialogTitleBar.GetText(false)); headerWidth > width {
		width = headerWidth
	}
	height++ // reserved title bar row (see pasteConflictDialogLayout)
	x, y := r.centeredOnScreen(width, height)
	r.pasteConflictDialogLayout.SetRect(x, y, width, height)
	// r.pasteConflictDialog's own rect is also set, to the same full
	// area — captureOutsideClick's own "did this click land on the open
	// overlay" check reads r.activeWidget.GetRect() directly, and
	// r.activeWidget stays r.pasteConflictDialog (the real focus target
	// — see showPasteConflictDialog), not pasteConflictDialogLayout. Left
	// unset, its rect would stay at whatever tview.NewBox's own
	// uninitialized default (0, 0, 15, 10) happens to be — which
	// overlaps the panel itself — the exact same live-confirmed gap
	// confirmDialog/quitConfirm/the context menu all had (see their own
	// doc comments).
	r.pasteConflictDialog.SetRect(x, y, width, height)
}

// pasteConflictSkipItem/pasteConflictOverwriteItem are r.pasteConflictDialog's
// own item indices, named rather than left as bare numbers since
// SetCurrentItem/SetItemText both need them and a reordering of
// newPasteConflictDialog's own AddItem calls would otherwise have to be
// mirrored by hand everywhere they're used.
const (
	pasteConflictOverwriteItem = iota
	pasteConflictOverwriteAllItem
	pasteConflictMergeItem
	pasteConflictMergeAllItem
	pasteConflictSkipItem
	pasteConflictSkipAllItem
	pasteConflictIfNewerItem
	pasteConflictIfNotEmptyItem
)

// renderPasteConflictDialog fills in job.current's own message —
// pasteConflictDialogTitleBar's own text now (the question IS the
// header — the same treatment confirmDialog's openConfirm gives its own
// question, per the user's own explicit request that both dialogs work
// the same way), the only part of the dialog that ever changes between
// one conflict and the next; every button's own label is fixed, set
// once in newPasteConflictDialog.
func (r *Root) renderPasteConflictDialog(job *pasteJob) {
	c := *job.current
	msg := fmt.Sprintf("%q already exists in this folder.", filepath.Base(c.dst))
	if n := len(job.pending); n > 0 {
		msg += fmt.Sprintf(" (%d more waiting)", n)
	}
	r.pasteConflictDialogTitleBar.SetText(" " + msg + " ")
}

// newPasteConflictDialog builds r.pasteConflictDialog once, called from
// NewRoot the same way newConfirmDialog is — a List rather than a
// Modal, the same reasoning every other dialog in this app already
// follows (keyboard navigation, a clickable legend, consistent with
// everything else here).
//
// "Overwrite"/"Overwrite all" mean fsops.ReplaceEntirely (see its own
// doc comment) — for a directory conflict, the destination ends up
// *exactly* the source's own tree afterward, nothing left over from
// whatever was already there; "Merge into existing folder"/"Merge all
// into existing folders" are the explicit alternative, keeping
// whatever the source doesn't also have. Both pairs are always shown,
// even though the distinction is only real for a directory conflict —
// see conflictResolution's own doc comment on why this doesn't rebuild
// the item list per conflict to hide whichever doesn't apply.
func (r *Root) newPasteConflictDialog() *tview.List {
	l := tview.NewList().ShowSecondaryText(false)
	l.SetHighlightFullLine(true)
	l.SetBorderPadding(0, 0, 1, 1)
	// The conflict message itself lives in pasteConflictDialogTitleBar,
	// not as a list item — see renderPasteConflictDialog's own doc
	// comment.
	l.AddItem("Overwrite", "", 0, func() { r.chooseConflictResolution(resolveOverwrite, false) })
	l.AddItem("Overwrite all", "", 0, func() { r.chooseConflictResolution(resolveOverwrite, true) })
	l.AddItem("Merge into existing folder", "", 0, func() { r.chooseConflictResolution(resolveMerge, false) })
	l.AddItem("Merge all into existing folders", "", 0, func() { r.chooseConflictResolution(resolveMerge, true) })
	l.AddItem("Skip", "", 0, func() { r.chooseConflictResolution(resolveSkip, false) })
	l.AddItem("Skip all", "", 0, func() { r.chooseConflictResolution(resolveSkip, true) })
	l.AddItem("Overwrite all if source is newer", "", 0, func() { r.chooseConflictResolution(resolveOverwriteIfNewer, true) })
	l.AddItem("Overwrite all if source is not empty", "", 0, func() { r.chooseConflictResolution(resolveOverwriteIfSourceNotEmpty, true) })
	l.SetDoneFunc(func() { r.chooseConflictResolution(resolveSkip, false) }) // Escape - same safe default as the preselected item
	return l
}

// chooseConflictResolution is every r.pasteConflictDialog button's own
// action — resolves whichever conflict is currently shown, remembers
// the choice for everything still pending/to come if forAll is true,
// closes the dialog, and moves on to whatever's next (see
// advancePasteConflicts).
func (r *Root) chooseConflictResolution(resolution conflictResolution, forAll bool) {
	job := r.pasteJob
	if job == nil || job.current == nil {
		return
	}
	c := *job.current
	job.current = nil
	if forAll {
		res := resolution
		job.forAll = &res
	}
	r.hideOverlay()
	r.resolveConflictAsync(job, c, resolution)
	r.advancePasteConflicts(job)
}

// advancePasteConflicts runs right after one conflict is answered —
// shows the next queued one, if any, unless a "for all" policy was just
// set, in which case every one of them (and anything pasteWalk still
// finds afterward — see pasteConflictFound) resolves against it
// immediately instead, with no further dialog at all.
func (r *Root) advancePasteConflicts(job *pasteJob) {
	pending := job.pending
	job.pending = nil
	for _, c := range pending {
		switch {
		case job.forAll != nil:
			r.resolveConflictAsync(job, c, *job.forAll)
		case job.current == nil:
			r.showPasteConflictDialog(job, c)
		default:
			job.pending = append(job.pending, c)
		}
	}
	// The loop above can both show a new dialog (with job.pending still 0
	// at that moment) and then, for anything after it, re-queue straight
	// back into job.pending — leaving the dialog just shown with a stale
	// "(N more waiting)" count (or none at all) unless refreshed again
	// now that job.pending has its final count for this round. Same
	// no-op-when-nothing-is-open guard as everywhere else this is called.
	r.refreshPasteConflictDialog(job)
	if job.current == nil && len(job.pending) == 0 && job.remaining <= 0 {
		r.finishPasteJob(job)
	}
}
