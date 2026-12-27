package ui

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/activitylog"
	"github.com/jagottsicher/breakthrough/internal/fsops"
	"github.com/jagottsicher/breakthrough/internal/notify"
	"github.com/jagottsicher/breakthrough/internal/remotefs"
	"github.com/jagottsicher/breakthrough/internal/session"
)

// trashDir resolves the trash directory to use right now, honoring the
// user's trash_persistent setting (see internal/config.Settings) — see
// session.TrashDir for what each mode actually means.
func (r *Root) trashDir() (string, error) {
	return session.TrashDir(r.settings.TrashPersistent)
}

// reloadPanel reloads the panel's current directory (the same pasteInto
// already does after Copy/Cut/Paste) and, if precedingErr is non-nil,
// surfaces it — precedingErr takes priority since a reload failure is
// rarer and less actionable than whatever fsops call actually failed.
func (r *Root) reloadPanel(precedingErr error) {
	if err := r.panel.load(r.panel.path); err != nil && precedingErr == nil {
		precedingErr = err
	}
	if precedingErr != nil {
		r.showError(precedingErr)
	}
}

// inTrash reports whether the panel is currently browsing the current
// trash's own files/ subdirectory (see openTrash) — the one place
// Restore actually makes sense. Used by buildButtonBar to swap Trashbin
// for Restore and hide Trash entirely, and by moveSelectionToTrash to
// redirect an already-trashed selection to Remove instead of trying to
// trash it a second time. False, not an error to report, if the trash
// directory can't be resolved at all — the same "nothing special going
// on" reading buildButtonBar's own no-error-surfacing callers need.
func (r *Root) inTrash() bool {
	dir, err := r.trashDir()
	if err != nil {
		return false
	}
	return r.panel.path == fsops.FilesDir(dir)
}

// moveSelectionToTrash is the context menu's "Move to Trash", and
// (through TrashShortcut) Entf's action. No confirmation by default —
// per this project's own feature notes, moving to the trash is the
// reversible action by design, unlike Remove/Empty Trash below — but
// settings.TrashConfirm (off unless turned on under Options) asks first
// anyway, for anyone who wants that extra safety net regardless. A
// directory goes in whole, recursively, the same way a plain move
// always has — there is nothing to warn about since nothing is actually
// being destroyed yet, confirmed or not.
//
// Redirects to openRemoveConfirm instead when r.inTrash(): an item
// that's already in the trash has nowhere sensible left to be "moved to
// trash" a second time, so this is the one case where Entf (and this
// same context menu entry, still wired here) means Remove instead — its
// own confirmation dialog is exactly the "are you sure" a second,
// otherwise-silent send-to-trash would need of its own anyway. The
// button bar hides its own "Trash" button entirely in this state
// instead of relabeling it (see buildButtonBar) — this redirect is what
// still fires if Entf gets pressed out of habit regardless.
func (r *Root) moveSelectionToTrash() {
	if r.panel.inArchiveView() {
		r.showError(errNotSupportedInArchive)
		return
	}
	if remote := r.panel.remote; remote != nil {
		// A remote session has no trash of its own to move into — no
		// hidden per-session directory on that host, no restore
		// mechanism to browse it back out of. Remove ("D") is the only
		// deletion this project offers for a remote panel; redirect
		// there instead of just refusing outright, the same redirect
		// r.inTrash() already does just below for the local, already-
		// in-the-trash case.
		//
		// Called directly here, with explainNoTrash set, rather than
		// going through the shared openRemoveConfirm() — unlike "D",
		// which already asks to permanently delete and needs no further
		// explanation, "d" is the one key whose whole point elsewhere in
		// this app is "reversible, no need to think twice"; silently
		// switching that same key to something irreversible without
		// saying why would be a real, easy-to-miss trap for exactly the
		// muscle memory this project otherwise goes out of its way to
		// support (see this method's own doc comment above).
		targets := r.selectedOrCurrentPaths()
		if len(targets) == 0 {
			return
		}
		r.openRemoveConfirmRemote(remote, targets, true)
		return
	}
	if r.inTrash() {
		r.openRemoveConfirm()
		return
	}

	targets := r.selectedOrCurrentPaths()
	if len(targets) == 0 {
		return
	}

	if r.isCurrentFolder(targets) {
		if r.refuseFilesystemRoot(targets[0]) {
			return
		}
		// Asked even with settings.TrashConfirm off: the cursor starts on
		// ".." in every directory and ends there once the last file is
		// gone, so one "d" too many would take the whole folder.
		r.openConfirm(r.currentFolderMessage("Move the current folder ", targets[0], " to Trash?"), "Yes, move this folder to Trash", func() {
			r.reallyMoveToTrash(targets)
		})
		return
	}

	if r.settings.TrashConfirm {
		r.openConfirm(moveToTrashConfirmMessage(targets), "Yes, move to Trash", func() {
			r.reallyMoveToTrash(targets)
		})
		return
	}
	r.reallyMoveToTrash(targets)
}

// reallyMoveToTrash is moveSelectionToTrash's own actual work, split out
// so the confirmation path (settings.TrashConfirm on) and the direct
// path (off, the default) both funnel through exactly the same logic —
// targets is computed once, by the caller, so a confirmed action always
// still acts on the exact selection that was current when "d" was
// pressed, not whatever happens to be selected once the dialog is
// answered.
func (r *Root) reallyMoveToTrash(targets []string) {
	dir, err := r.trashDir()
	if err != nil {
		r.showError(err)
		return
	}

	var firstErr error
	moved := 0
	for _, src := range targets {
		if target, err := fsops.MoveToTrash(src, dir); err != nil {
			r.activity.Logger.Error(activitylog.CategoryFileOps, fmt.Sprintf("move to trash %q: %v", src, err))
			if firstErr == nil {
				firstErr = err
			}
		} else {
			moved++
			r.activity.Logger.Detail(activitylog.CategoryFileOps, fmt.Sprintf("moved %q to trash", src))
			// A color label follows the file to its real new location
			// inside the trash directory — see internal/filelabels'
			// own doc comment on why Rehome, not some separate
			// trash-specific mechanism, is exactly right for this too.
			// Best-effort: a failure here leaves the label orphaned on
			// the now-gone original path rather than following the
			// file, not worth surfacing over the move itself having
			// already succeeded.
			_ = r.labels.Rehome(src, target)
			// Cleared ("") rather than followed to its real new location:
			// that's an obscure, hash-named path under trashDir, not
			// somewhere worth showing Details pointed at — "(nothing
			// selected)" (see refreshDetailsIfShowing's own doc comment)
			// is the more honest answer once the entry Details was
			// showing simply isn't at src any more.
			r.refreshDetailsIfShowing(src, "")
		}
	}
	if moved > 0 {
		r.activity.Logger.Action(activitylog.CategoryFileOps, fmt.Sprintf("moved %d item(s) to trash", moved))
	}
	r.panel.deselectAll()
	r.reloadAfterDelete(targets, moved, firstErr)
}

// isCurrentFolder reports whether targets is just the folder on screen —
// what the ".." row stands for (see Panel.CurrentRowPath).
func (r *Root) isCurrentFolder(targets []string) bool {
	return len(targets) == 1 && targets[0] == r.panel.path
}

// refuseFilesystemRoot reports (and explains) that path is "/", the one
// folder no answer to a confirmation can make sensible to delete.
func (r *Root) refuseFilesystemRoot(path string) bool {
	if path != "/" {
		return false
	}
	r.closeAllOverlays()
	r.showError(fmt.Errorf("the filesystem root / can't be deleted"))
	return true
}

// currentFolderMessage words a confirmation about the folder on screen
// with its full path, cut at the front if the screen is too narrow for
// it: the title is a single row, and the end of the path is what tells
// two folders apart.
func (r *Root) currentFolderMessage(before, folder, after string) string {
	if _, _, width, _ := r.GetRect(); width > 0 {
		room := width - tview.TaggedStringWidth(before+after) - 2 // the title's own padding
		folder = shortenPathLeft(folder, max(room, 10))
	}
	return before + folder + after
}

// reloadAfterDelete is reloadPanel after a Trash or Remove of targets, or
// the parent directory if the folder on screen itself is what went away.
func (r *Root) reloadAfterDelete(targets []string, removed int, precedingErr error) {
	if removed == 0 || !r.isCurrentFolder(targets) {
		r.reloadPanel(precedingErr)
		return
	}
	r.panel.navigate(filepath.Dir(r.panel.path), r.showError)
	if precedingErr != nil {
		r.showError(precedingErr)
	}
}

// moveToTrashConfirmMessage words the optional "Move to Trash"
// confirmation (settings.TrashConfirm) for one file, one directory
// (with its own real item count, the same as removeConfirmMessage
// already does for Remove), or several targets at once — phrased for a
// reversible move, not removeConfirmMessage's own "permanently delete"
// wording, since nothing is actually being destroyed here.
func moveToTrashConfirmMessage(targets []string) string {
	if len(targets) == 1 {
		return moveToTrashConfirmSingleMessage(targets[0])
	}
	return fmt.Sprintf("Move %d selected items to Trash?", len(targets))
}

func moveToTrashConfirmSingleMessage(target string) string {
	name := filepath.Base(target)
	if count, err := fsops.CountEntries(target); err == nil && count > 0 {
		return fmt.Sprintf("Move \"%s\" and %d items inside it to Trash?", name, count)
	}
	return fmt.Sprintf("Move \"%s\" to Trash?", name)
}

// openTrash is the context menu's "Go to Trash", and (through the "gb"
// chord — see chordFamilies in keymap.go) the keyboard's action:
// navigates the panel straight to
// the current trash's files/ subdirectory (see fsops.FilesDir) — the
// one place browsing/Restore actually works (see
// restoreSelectionFromTrash) — without the user needing to know or type
// its path, which for the session-scoped (opt-in, trash_persistent =
// false) mode includes a random per-run session ID buried under
// $XDG_RUNTIME_DIR. Goes through Panel.navigate, not a plain load, so
// this excursion is a real history entry too — per the user's own
// explicit request that visiting the trash not be invisible to
// Back/Forward the way it used to be, unlike a real directory.
func (r *Root) openTrash() {
	dir, err := r.trashDir()
	if err != nil {
		r.showError(err)
		return
	}
	r.panel.navigate(fsops.FilesDir(dir), r.showError)
}

// openRemoveConfirm is the context menu's "Remove", the plain-letter
// layer's "D" (see keymap.go), and (through PurgeShortcut) Ctrl+Entf's
// action: always asks first (Cancel preselected — see newPurgeConfirm),
// wording the message concretely for one file, one directory (with its
// real item count), or several targets at once.
func (r *Root) openRemoveConfirm() {
	if r.panel.inArchiveView() {
		r.showError(errNotSupportedInArchive)
		return
	}
	targets := r.selectedOrCurrentPaths()
	if len(targets) == 0 {
		return
	}
	if remote := r.panel.remote; remote != nil {
		// explainNoTrash false: "D" already means "permanently delete",
		// nothing here to explain away — unlike "d"'s own redirect (see
		// moveSelectionToTrash), which passes true instead.
		r.openRemoveConfirmRemote(remote, targets, false)
		return
	}
	message := removeConfirmMessage(targets)
	if r.isCurrentFolder(targets) {
		if r.refuseFilesystemRoot(targets[0]) {
			return
		}
		message = r.currentFolderMessage("Permanently delete the current folder ", targets[0], " and everything in it?")
	}
	r.openPurgeConfirm(message, func() {
		var firstErr error
		removed := 0
		for _, target := range targets {
			if err := fsops.PurgeCompletely(target); err != nil {
				r.activity.Logger.Error(activitylog.CategoryFileOps, fmt.Sprintf("remove %q: %v", target, err))
				if firstErr == nil {
					firstErr = err
				}
			} else {
				removed++
				_ = r.labels.Delete(target) // a permanently deleted path's label is gone too, not rehomed anywhere
				r.activity.Logger.Detail(activitylog.CategoryFileOps, fmt.Sprintf("permanently removed %q", target))
				r.refreshDetailsIfShowing(target, "") // permanently gone — see refreshDetailsIfShowing's own doc comment
			}
		}
		if removed > 0 {
			r.activity.Logger.Action(activitylog.CategoryFileOps, fmt.Sprintf("permanently removed %d item(s)", removed))
		}
		r.panel.deselectAll()
		r.reloadAfterDelete(targets, removed, firstErr)
	})
}

// openRemoveConfirmRemote is openRemoveConfirm's own remote-panel half
// — a remote session has no trash to move into (see
// moveSelectionToTrash's own doc comment on why "d" redirects here
// too), so Remove is the only deletion this project offers for it, and
// it's exactly as irreversible here as it already is locally.
//
// explainNoTrash prepends a short "why" clause to the question — set
// by moveSelectionToTrash's own redirect (where landing here at all is
// the surprise worth explaining, since "d" means something reversible
// everywhere else in this app), left off by openRemoveConfirm's own
// remote branch (where "D" already means "permanently delete" and
// needs no further explanation).
//
// The confirmation message deliberately skips removeConfirmMessage's
// own "and N items inside it" item count for a directory: that count
// comes from fsops.CountEntries, a local filesystem walk that has no
// way to answer for a remote path — asking it here would either error
// out (harmless, just a plainer message) or, worse, silently count
// whatever happens to exist at the same path string on this machine
// instead, a wrong number in the one place a wrong number matters most.
func (r *Root) openRemoveConfirmRemote(remote remotefs.Client, targets []string, explainNoTrash bool) {
	what := fmt.Sprintf("%d selected items", len(targets))
	if len(targets) == 1 {
		what = fmt.Sprintf("%q", path.Base(targets[0]))
	}
	message := fmt.Sprintf("Permanently delete %s?", what)
	if explainNoTrash {
		message = fmt.Sprintf("A remote connection has no trash to move %s into — permanently delete instead?", what)
	}
	if r.isCurrentFolder(targets) {
		if r.refuseFilesystemRoot(targets[0]) {
			return
		}
		after := " and everything in it?"
		if explainNoTrash {
			after = " and everything in it? (no trash on a remote connection)"
		}
		message = r.currentFolderMessage("Permanently delete the current folder ", targets[0], after)
	}
	r.openPurgeConfirm(message, func() {
		var firstErr error
		removed := 0
		for _, target := range targets {
			entry, err := remote.Lstat(target)
			if err != nil {
				r.activity.Logger.Error(activitylog.CategoryFileOps, fmt.Sprintf("remove remote %q: %v", target, err))
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if err := removeRemoteRecursive(remote, target, entry.Type == fsops.TypeDir); err != nil {
				r.activity.Logger.Error(activitylog.CategoryFileOps, fmt.Sprintf("remove remote %q: %v", target, err))
				if firstErr == nil {
					firstErr = err
				}
			} else {
				removed++
				r.activity.Logger.Detail(activitylog.CategoryFileOps, fmt.Sprintf("permanently removed remote %q", target))
				r.refreshDetailsIfShowing(target, "")
			}
		}
		if removed > 0 {
			r.activity.Logger.Action(activitylog.CategoryFileOps, fmt.Sprintf("permanently removed %d remote item(s)", removed))
		}
		r.panel.deselectAll()
		r.reloadAfterDelete(targets, removed, firstErr)
	})
}

// removeConfirmMessage words the Remove confirmation for exactly what's
// about to happen: irreversible, and — for a single directory — with a
// real count instead of a vague "and its contents".
func removeConfirmMessage(targets []string) string {
	if len(targets) == 1 {
		return removeConfirmSingleMessage(targets[0])
	}
	return fmt.Sprintf("Permanently delete %d selected items?", len(targets))
}

func removeConfirmSingleMessage(target string) string {
	name := filepath.Base(target)
	if count, err := fsops.CountEntries(target); err == nil && count > 0 {
		return fmt.Sprintf("Permanently delete \"%s\" and %d items inside it?", name, count)
	}
	return fmt.Sprintf("Permanently delete \"%s\"?", name)
}

// restoreSelectionFromTrash is the context menu's "Restore from Trash":
// only meaningful while the panel is actually showing the trash's own
// files/ subdirectory (see fsops.FilesDir — trashDir itself only ever
// contains files/ and info/, never a trashed item directly) — anywhere
// else this reports a plain error via the same overlay every other fsops
// failure already uses, rather than silently doing nothing.
//
// Routes through the same asynchronous, conflict-resolving Paste
// machinery an ordinary Paste already uses (see startPaste in
// pasteconflict.go), rather than fsops.RestoreFromTrash's own simpler,
// refuse-outright-on-conflict behavior: restoring something whose
// original path now has an unrelated file sitting on it — because it
// was recreated after the original was trashed, say — deserves the
// exact same Overwrite/Skip/"if newer"/"if not empty" choice a Paste
// conflict already offers, not a silent refusal with nothing but an
// error message to explain why. job.restoreDests carries each item's
// own OriginalPath — pasteWalk's own per-item dst computation uses it
// directly instead of the one shared destDir an ordinary Paste's items
// all join a common basename onto (see pasteJob.restoreDests' own doc
// comment) — and job.restoreTrashDir is what applyPasteOneResult needs
// afterward to remove each item's own now-stale .trashinfo sidecar
// (see fsops.RemoveTrashSidecar) once its payload has safely landed.
//
// Deliberately does not call r.panel.deselectAll() itself, unlike the
// old synchronous version: reloadPasteAffectedTabs already reloads the
// trash listing (job.sourceDirs, gated on job.cut, which this job always
// sets) as items actually finish landing, and Panel.load unconditionally
// clears its own selection on every call regardless of path (see its own
// doc comment) — the exact same mechanism an ordinary Cut+Paste already
// relies on for this, not a gap specific to Restore.
func (r *Root) restoreSelectionFromTrash() {
	dir, err := r.trashDir()
	if err != nil {
		r.showError(err)
		return
	}
	filesDir := fsops.FilesDir(dir)
	if filepath.Clean(r.panel.path) != filepath.Clean(filesDir) {
		r.showError(fmt.Errorf("restore only works while viewing the trash (%s)", filesDir))
		return
	}

	trashItems, err := fsops.ListTrash(dir)
	if err != nil {
		r.showError(err)
		return
	}
	targets := r.selectedOrCurrentPaths()
	if len(targets) == 0 {
		return
	}

	byPath := make(map[string]fsops.TrashItem, len(trashItems))
	for _, item := range trashItems {
		byPath[filepath.Clean(item.Path(dir))] = item
	}

	items := make([]string, 0, len(targets))
	dests := make([]string, 0, len(targets))
	for _, target := range targets {
		item, ok := byPath[filepath.Clean(target)]
		if !ok {
			continue
		}
		items = append(items, item.Path(dir))
		dests = append(dests, item.OriginalPath)
	}

	r.startPaste(items, true, "", false, dests, dir, nil, nil)
}

// openEmptyTrashConfirm is the context menu's "Empty Trash" — same
// Cancel-preselected confirmation as Remove, since it's equally
// irreversible.
func (r *Root) openEmptyTrashConfirm() {
	dir, err := r.trashDir()
	if err != nil {
		r.showError(err)
		return
	}
	count, err := fsops.CountTrash(dir)
	if err != nil {
		r.showError(err)
		return
	}
	if count == 0 {
		return
	}

	r.openPurgeConfirm(fmt.Sprintf("Permanently empty the trash (%d items)?", count), func() {
		n, err := fsops.EmptyTrash(dir)
		if err != nil {
			r.activity.Logger.Error(activitylog.CategoryFileOps, fmt.Sprintf("empty trash: %v", err))
		} else {
			r.activity.Logger.Action(activitylog.CategoryFileOps, fmt.Sprintf("emptied trash (%d item(s))", n))
		}
		r.reloadPanel(err)
	})
}

// TrashShortcut and PurgeShortcut are Entf and Ctrl+Entf's global
// actions (see cmd/breakthrough's own KeyDelete case and
// AcceptsGlobalShortcut). Entf deliberately triggers the safe action
// (Trash), not Purge, matching both the physical key's own label and the
// near-universal file-manager convention (Windows/macOS/GNOME/Total
// Commander: the bare Delete key is always the reversible one, a
// modifier is required for the permanent variant). Ctrl+Delete for Purge
// is best-effort — see cmd/breakthrough's own comment on tcell's
// modifier-detection caveat; the plain-letter layer's "D" (see
// openRemoveConfirm/keymap.go) is the reliable path regardless, and
// needs no fallthrough guard of its own at the cmd/breakthrough dispatch
// level the way Entf/Ctrl+Entf do — acceptsPlainKeyCommand already
// covers the same ground more precisely.
//
// Trash no longer has a Ctrl-letter binding of its own at all — Entf
// already covered it on its own, matching the physical key's own label,
// which freed Ctrl+T to become a second keyboard path to the tab
// switcher instead (see cmd/breakthrough's own KeyCtrlT case) per the
// user's own explicit request, rather than that binding sitting unused
// as a pure duplicate of a key that already existed.
func (r *Root) TrashShortcut() {
	if r.AcceptsDeleteShortcut() {
		r.moveSelectionToTrash()
	}
}

// AcceptsDeleteShortcut reports whether Entf/Ctrl+Delete may act on files:
// only while the file list has the focus. acceptsGlobalShortcut alone is
// not enough — the path field and the AI Consigliere input are no overlays,
// so Entf meant for a character there used to trash the file under the
// cursor.
func (r *Root) AcceptsDeleteShortcut() bool {
	return r.acceptsPlainKeyCommand()
}

func (r *Root) PurgeShortcut() {
	if r.AcceptsDeleteShortcut() {
		r.openRemoveConfirm()
	}
}

// TrashbinShortcut used to be Ctrl+B's global action ("B" for "Bin") —
// nothing in cmd/breakthrough calls it any more. Go to Trash's own real
// keyboard path is the "gb" chord (go » Trash — see chordFamilies in
// keymap.go, calling openTrash right above), which needs no guard of its
// own the way this one does (chords are already gated the same way
// every plain key is, via acceptsPlainKeyCommand, and never reach
// bashLine in the first place). Kept rather than deleted as an exported
// building block, the same shape bottombar.go's RenameShortcut/
// EditShortcut/etc. already have for exactly this reason.
func (r *Root) TrashbinShortcut() {
	if r.acceptsGlobalShortcut() {
		r.openTrash()
	}
}

// newConfirmDialog builds the one confirmation list every irreversible
// or hard-to-undo action in this app shares, called once from NewRoot
// the same way quitConfirm is.
//
// One dialog rather than one per action, deliberately: the wording of
// the question and of the confirming answer are the only things that
// ever differ, and both are parameters of openConfirm. A second
// hand-built confirmation would be a second place for the "Cancel is
// preselected" rule below to be got wrong.
//
// Item order matches quitConfirm's own, per the user's own explicit
// request: the confirming answer is always listed first (top), Cancel
// always last (bottom) — regardless of which one actually starts
// pre-selected. openConfirm still preselects Cancel here (now index 1,
// not index 0 — see its own doc comment), same as quitConfirm's own
// SetCurrentItem(1) does: Ctrl+Q is already a single, deliberate
// keypress toward quitting, and what comes through openConfirm —
// Remove, Empty Trash, resetting settings — is either unrecoverable or
// tedious to redo from a single stray Enter, so both dialogs default a
// plain Enter to Cancel regardless of which position that ends up at.
func (r *Root) newConfirmDialog() *tview.List {
	l := tview.NewList().ShowSecondaryText(false)
	l.SetHighlightFullLine(true)
	l.SetBorderPadding(0, 0, 1, 1)
	// The question itself lives in confirmDialogTitleBar, not as a list
	// item — per the user's own explicit request that the question BE
	// the header rather than sit under a generic "Confirm" caption. Only
	// index 0 (the confirming answer) is still set fresh by openConfirm
	// before every show.
	l.AddItem("", "", 0, r.acceptConfirm)
	l.AddItem("Cancel", "", 0, r.cancelConfirm)
	l.SetDoneFunc(r.cancelConfirm) // Escape
	return l
}

// openConfirm asks message, labels the confirming answer confirmLabel,
// and runs action only if the user explicitly moves focus to that answer
// and selects it — pressing Enter again without moving focus, or
// pressing Escape, always cancels instead, never action.
//
// The single entry point for every confirmation in this app: Remove and
// Empty Trash (see openPurgeConfirm just below, which is only a fixed
// wording for this) and the Options screen's own two resets.
//
// message becomes confirmDialogTitleBar's own text — the question IS
// the header, not a generic "Confirm" caption above a separate question
// line (per the user's own explicit request: "braucht nicht Confirm im
// header stehen, sondern einfach die Frage ist die Headerzeile").
//
// confirmLabel is the action itself, phrased as an answer ("Yes, delete
// permanently", "Yes, reset"), not a bare "OK" — at the moment of
// deciding, the button should say what it will do rather than make the
// reader remember the question above it.
func (r *Root) openConfirm(message, confirmLabel string, action func()) {
	r.pendingConfirm = action
	r.confirmDialogTitleBar.SetText(" " + message + " ")
	r.confirmDialog.SetItemText(0, confirmLabel, "")

	// Width has to cover whichever of the header (the question, which
	// can run long — "Reset all N settings, in every category, to their
	// defaults?") or the list itself (Cancel/confirmLabel) is wider; the
	// header no longer being a list item means listSize alone can no
	// longer see it.
	width, height := listSize(r.confirmDialog)
	if headerWidth := tview.TaggedStringWidth(r.confirmDialogTitleBar.GetText(false)); headerWidth > width {
		width = headerWidth
	}
	height++ // reserved title bar row (see confirmDialogLayout)
	_, _, screenWidth, screenHeight := r.GetRect()
	x := (screenWidth - width) / 2
	y := (screenHeight - height) / 2
	// A real, reported bug: a caller passing a message wider than the
	// screen (confirmDialogTitleBar is a single fixed-height row, so it
	// can't wrap to compensate) left x deeply negative and width past
	// the screen's own edge — tview drew that as corrupted, flickering
	// stripes rather than a readable dialog. message is always meant to
	// be a short question (see this function's own doc comment above),
	// but clamping here is a one-line guard against the next caller
	// that forgets, rather than trusting every call site to remember.
	x, y, width, height = r.clampToScreen(x, y, width, height)

	r.confirmDialogLayout.SetRect(x, y, width, height)
	// r.confirmDialog's own rect is also set, to the same full area —
	// see RequestQuit's own comment on why captureOutsideClick's bounds
	// check (which reads r.activeWidget.GetRect(), and r.activeWidget
	// stays r.confirmDialog, the real focus target) needs this even
	// though confirmDialogLayout is what's actually drawn/positioned.
	r.confirmDialog.SetRect(x, y, width, height)
	r.confirmDialog.SetCurrentItem(1) // "Cancel" - see newConfirmDialog's own comment
	// Layered on top of whatever asked, rather than replacing it:
	// answering a question is not a reason to close the thing that
	// raised it. The Options screen in particular has to still be there
	// afterwards — a real bug had confirming a reset close the whole
	// screen, because this used to replace the stack instead of pushing
	// onto it. Callers that genuinely should not survive their own
	// confirmation close themselves first (see openPurgeConfirm).
	r.pushOverlay(confirmPage, r.confirmDialog, nil)
}

// confirmPending reports whether openConfirm's dialog is waiting for an
// answer, possibly below something else. Whatever wants to ask a question
// out of the background has to check this first: a second openConfirm
// swaps the question and its action under the user's hands.
func (r *Root) confirmPending() bool {
	for _, frame := range r.overlayStack {
		if frame.page == confirmPage {
			return true
		}
	}
	return false
}

// openPurgeConfirm is openConfirm with the wording every permanent
// deletion shares — Remove and Empty Trash both ask their own question
// but give the same answer.
//
// Closes whatever is open first, unlike openConfirm's own layering:
// these are reached from the context menu, which has nothing left to
// offer once a deletion has been decided, and leaving it open behind
// the question would put the user back in it afterwards.
func (r *Root) openPurgeConfirm(message string, action func()) {
	r.closeAllOverlays()
	r.openConfirm(message, "Yes, delete permanently", action)
}

func (r *Root) acceptConfirm() {
	action := r.pendingConfirm
	r.pendingConfirm = nil
	r.hideOverlay()
	if action != nil {
		action()
	}
}

func (r *Root) cancelConfirm() {
	r.pendingConfirm = nil
	r.hideOverlay()
}

// pruneTrashAtStartup applies the user's own age/quota trash policy
// (see config.Settings' trash_max_age_days/trash_quota_percent, and
// fsops.PruneTrash's own doc comment for why once per run rather than
// on every trash operation) — called once from NewRoot. Pushes a
// notify.CategoryTrash notice (see trashPruneMessage) when anything was
// actually removed — per the user's own explicit request after the
// first version of this greeted a fresh run with an error-style dialog
// over routine, expected housekeeping: the notify toast/Messages screen
// is the "something happened while you weren't necessarily looking"
// channel this app already has for exactly this shape of event (a
// backgrounded Rsync run finishing, the paste queue completing, ...),
// not showError's own "something needs your attention right now".
//
// Best-effort like the rest of this file's own background bookkeeping
// (see appendBashHistory): a failure to even resolve or read the trash
// directory is silently ignored here rather than greeting a fresh run
// with an error dialog over something that hasn't actually happened
// yet. A partial removal failure (see PruneTrash's own return) is
// swallowed the same way — whatever it did manage to remove is still
// worth reporting, and there's no actionable fix a dialog could offer
// for e.g. one stuck file at startup anyway.
func (r *Root) pruneTrashAtStartup() {
	dir, err := r.trashDir()
	if err != nil {
		return
	}

	opts := fsops.PruneTrashOptions{
		MaxAge:       time.Duration(r.settings.TrashMaxAgeDays) * 24 * time.Hour,
		QuotaPercent: r.settings.TrashQuotaPercent,
	}
	result, _ := fsops.PruneTrash(dir, opts)
	if result.Removed() == 0 {
		return
	}
	// Deferred via QueueUpdateDraw, not pushed directly: this runs from
	// NewRoot, entirely before cmd/breakthrough ever calls
	// Application.Run, so pushNotifyToast's own r.statusBar.GetRect()
	// call would still read tview.Box's uninitialized zero-width
	// default here, not the real terminal size — the exact same "a
	// real, reported bug, not a hypothetical one" timing problem this
	// function's own caller already works around for showError (see
	// NewRoot's own startupNotices handling). safeGo, not a bare
	// goroutine: QueueUpdateDraw's own send blocks until
	// Application.Run's event loop actually starts servicing it, only
	// after Run's own first a.draw() call has already resized Root to
	// the real screen size.
	msg := trashPruneMessage(result)
	r.safeGo("trash prune notice", nil, func() {
		r.app.QueueUpdateDraw(func() { r.notify.Push(notify.LevelInfo, notify.CategoryTrash, msg) })
	})
}

// trashPruneMessage words pruneTrashAtStartup's own one-time notice —
// only ever called once Removed() > 0 has already confirmed there's
// something to report.
func trashPruneMessage(result fsops.PruneTrashResult) string {
	var parts []string
	if result.RemovedByAge > 0 {
		parts = append(parts, fmt.Sprintf("%d older than the configured age limit", result.RemovedByAge))
	}
	if result.RemovedByQuota > 0 {
		parts = append(parts, fmt.Sprintf("%d over the configured quota", result.RemovedByQuota))
	}
	return fmt.Sprintf("Trash cleanup removed %d item(s) on startup: %s", result.Removed(), strings.Join(parts, ", "))
}

// describeTrashRows is Root's own Panel.onDescribeRows (see its own doc
// comment) — wired once in NewRoot. Reports isTrashDir true exactly
// when dir is the current trash's own files/ subdirectory (the same
// check inTrash makes against r.panel.path, just against whatever
// directory load() is about to render instead — load() itself hasn't
// updated r.panel.path yet by the time this runs), regardless of
// whether ListTrash finds anything in it: a brand-new, empty trash is
// still "the trash" as far as the Modified column's own label is
// concerned.
//
// A ListTrash failure (or the trash directory failing to resolve at
// all) degrades to isTrashDir false, nil descriptions rather than an
// error: load() itself has no error-reporting path for what its own
// row-description hook thinks, and falling back to the raw on-disk
// name/mtime is no worse than what browsing the trash always showed
// before this existed.
func (r *Root) describeTrashRows(dir string) (map[string]rowDescription, bool) {
	trashDir, err := r.trashDir()
	if err != nil {
		return nil, false
	}
	if filepath.Clean(dir) != filepath.Clean(fsops.FilesDir(trashDir)) {
		return nil, false
	}

	items, err := fsops.ListTrash(trashDir)
	if err != nil {
		return nil, true // still the trash — just couldn't read its own contents
	}

	descriptions := make(map[string]rowDescription, len(items))
	for _, item := range items {
		descriptions[item.Path(trashDir)] = rowDescription{name: item.OriginalPath, modTime: item.DeletedAt.Local()} // recorded in UTC, shown like every other time
	}
	return descriptions, true
}
