package ui

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// The context menu: a single registry (contextMenuTree/trashMenuTree),
// the same "one place a menu entry is declared" discipline the keyboard
// layer's own registry already established (see keymap.go's own package
// doc) — rendered fresh every time it's opened or navigated, rather than
// ~40 unconditional AddItem calls at construction time with a handful of
// fragile fixed-index fields (hiddenToggleIdx and friends, in an earlier
// version of this file) mutated in place afterward to keep two or three
// labels honest.
//
// Built to replace a menu that showed the same roughly forty rows no
// matter what was actually selected or where — per the user's own
// explicit request for something genuinely context-sensitive and
// visibly shorter, not just reorganized: every entry below carries its
// own visibility rule instead of always being there, and the once-flat
// "Selection"/"Commands"/"Tabs"/"Tools"/"Globals" sections have become
// either an entry's own visibility check or a one-level submenu you
// drill into on demand (see menuEntry.submenu) — Windows Explorer's own
// cascading-menu convention, minus the actual cascade: a submenu
// replaces the current list in place rather than opening beside it,
// which needs no horizontal room a narrow terminal might not have.
//
// Three placeholder entries that only ever showed a "not implemented
// yet" notice (grep, zgrep, du, df — see the now-deleted
// placeholderMenuAction) are gone rather than moved into a submenu: a
// slimmer menu was the explicit goal, and a permanent placeholder is the
// opposite of that. The three "Globals" display toggles (hidden files,
// size format, time format) are gone too — they're panel-wide view
// settings, not an action on the selected file, and they already live in
// the Options screen and on their own keys ("." and the "z" chord).

// menuEntry is one row the context menu can show.
//
// Exactly one of action/submenu is set: a leaf runs action and closes
// nothing on its own (most actions open their own overlay, which
// replaces the menu the same way it always has); a group has submenu
// instead and, when chosen, drills into it (see enterMenuSubmenu)
// rather than running anything itself.
type menuEntry struct {
	label string

	// dynamicLabel overrides label when set — for the one or two entries
	// (Split on/off, its own orientation) that need to describe what
	// choosing them will do *next*, which depends on live state at
	// render time, the same convention buildButtonBar's own
	// hideUnhideLabel/splitButtonLabel already use for the button bar.
	dynamicLabel func(r *Root) string

	// visible reports whether this entry appears at all right now — nil
	// means always. Checked fresh on every render (renderContextMenu),
	// so it can never show a row that no longer applies, or hide one
	// state changed to make relevant, the way a menu built once at
	// startup and only ever relabelled in place could.
	visible func(r *Root) bool

	// mnemonic, if set, is a plain-letter shortcut for this entry while
	// the menu holding it is open (see captureContextMenuKey) — per the
	// user's own explicit request: "m" (Context menu) opens the menu
	// exactly as it always has, and once it's open, the same letter each
	// of these actions already has as its own single-key equivalent in
	// the primary keyboard layer (see plainCommands in keymap.go) fires
	// it directly, without needing to arrow down to it first. Deliberately
	// the plain-key layer's own letter for each action, not the entry's
	// own first letter — "Copy" and "Cut" would otherwise collide on "C",
	// and "Move to Trash" would misleadingly suggest "M" (already "m"
	// itself, the menu's own key) rather than its real letter, "d". 0
	// (the zero rune) for every entry with no such shortcut, which is
	// most of them — this is for the handful the user singled out
	// explicitly, not a rule every entry has to have an opinion on.
	//
	// "Multiply" is the one deliberate exception to "not the entry's own
	// first letter": it has no plain-key equivalent to mirror at all —
	// Duplicate only ever opens from inside this menu (see duplicate.go),
	// never from a bare letter of its own — so there is nothing else for
	// its mnemonic to agree with. Its own first letter happening to be
	// the same "m" that opens the menu is the whole point, per the user's
	// own explicit design: "m" opens the menu, "mm" duplicates.
	mnemonic rune

	action  func(r *Root)
	submenu []menuEntry
}

// resolvedLabel is what this entry actually shows, static or computed.
func (e menuEntry) resolvedLabel(r *Root) string {
	if e.dynamicLabel != nil {
		return e.dynamicLabel(r)
	}
	return e.label
}

// menuGroupGlyph/menuBackGlyph mark a drill-in and a step back the same
// geometric-Unicode way this app's own close/split/resize buttons
// already do (✕, ◫, ◢) — a visual vocabulary already established rather
// than a new one invented just for this.
const (
	menuGroupGlyph = "▸ "
	menuBackGlyph  = "◂ Back"
)

// contextMenuTree is the top-level menu — see this file's own package
// doc for why it looks the way it does. Everything actually shown is a
// registry lookup away from what runs it, the same "can't drift apart"
// property the keyboard layer's own plainCommands/chordFamilies already
// have.
func contextMenuTree() []menuEntry {
	return []menuEntry{
		// Look first and default-selected (see showMenu's own
		// SetCurrentItem(0)), per the user's own explicit request — the
		// same read-only, no-side-effects action Enter on a plain file
		// already tries too (see Panel.activateRow), so it's also this
		// menu's own most-likely-wanted default.
		{label: "Look", mnemonic: 'l', action: func(r *Root) { r.lookCurrentEntry() }},
		{label: "Edit", visible: menuTargetIsFile, mnemonic: 'e', action: func(r *Root) { r.editCurrentEntry() }},
		// Mirrors the plain-letter layer's own "E" (see keymap.go) — same
		// visibility gate as Edit just above: a directory has nothing to
		// execute.
		{label: "Execute", visible: menuTargetIsFile, mnemonic: 'E', action: func(r *Root) { r.executeCurrentEntry() }},
		// Mnemonic is its own first letter, like "Multiply", rather than
		// the plain-letter layer's own matching key for this same action
		// ('W' — see keymap.go): lowercase 'o' is already the global
		// "options" chord prefix, so the two layers deliberately disagree
		// on which letter this is, just this once. Works for a remote
		// file exactly like Edit does: download, run the typed command
		// against the local copy, upload back only if it changed (see
		// openCurrentEntryWith).
		{label: "Open with…", visible: menuTargetIsFile, mnemonic: 'o', action: func(r *Root) { r.openCurrentEntryWith() }},
		{label: "Rename", mnemonic: 'r', action: func(r *Root) { r.openRename() }},
		{label: "Copy", mnemonic: 'c', action: func(r *Root) { r.copyToClipboard() }},
		{label: "Cut", mnemonic: 'x', action: func(r *Root) { r.cutToClipboard() }},
		{label: "Multiply", mnemonic: 'm', action: func(r *Root) { r.openDuplicate() }},
		// Only once there's actually something to paste — per the user's
		// own explicit request that the menu stop always showing every
		// action regardless of whether it currently means anything.
		{label: "Paste", visible: menuClipboardHasContent, action: func(r *Root) { r.pasteClipboard() }},
		{label: "Move to Trash", mnemonic: 'd', action: func(r *Root) { r.moveSelectionToTrash() }},
		{label: "Properties", mnemonic: 'i', action: func(r *Root) { r.openProperties() }},
		// Its own area, per the user's own explicit request, the same
		// shape "More actions"/"Selection"/"Tabs & Split" already are —
		// not folded into any of those three, since it isn't an action
		// on the target at all (the way Rename/Copy/Cut/Move to Trash
		// above are) nor a selection/tab operation, just a separate kind
		// of per-path state. Hidden entirely rather than shown-but-
		// broken wherever labeling isn't available at all right now
		// (see menuLabelAvailable's own doc comment).
		{label: "Label", visible: menuLabelAvailable, submenu: labelSubmenuEntries()},
		{label: "More actions", submenu: []menuEntry{
			// "f"/"d" match the "mf"/"md" chord that reaches these same
			// two actions directly from plain browsing (see keymap.go's
			// own "m" family) — act on the active panel's own current
			// directory, not on whatever's selected, so unlike most of
			// this submenu they need no visibility check tied to the
			// target row at all.
			{label: "New file", mnemonic: 'f', action: func(r *Root) { r.openNewFile() }},
			{label: "New dir", mnemonic: 'd', action: func(r *Root) { r.openNewDir() }},
			// mnemonic 't', added alongside the "m" chord's own new "mt"
			// member (see keymap.go) — matches this action's own new
			// keyboard-only route rather than an unrelated letter.
			{label: "tail -f", visible: menuTargetIsFile, mnemonic: 't', action: func(r *Root) { r.tailCurrentEntry() }},
			// Every mnemonic from here down (per the user's own explicit
			// report that the menu's own status-line legend — see
			// contextMenuHintBar — looked incomplete once drilled into
			// this submenu: most entries here never had one at all, so
			// they silently dropped out of that legend even though
			// arrowing to them and pressing Enter always worked)
			// deliberately reuses whatever letter/case that same action
			// already answers to elsewhere in this app — the "po"/"pm"
			// chord for chown/chmod, the plain "S"/"B"/"u"/"C"/"R" keys,
			// the "jc"/"je"/"jE" chord for Compress/Extract — rather than
			// an unrelated free letter, so one already-learned shortcut
			// means the same thing here too.
			{label: "chown", mnemonic: 'o', action: func(r *Root) { r.openChown() }},
			{label: "chmod", mnemonic: 'm', action: func(r *Root) { r.openChmod() }},
			{label: "sed", mnemonic: 'S', action: func(r *Root) { r.openSedReplace() }},
			// A submenu, not two top-level rows: per this file's own
			// doc comment above, a slimmer menu was the explicit goal
			// — "Prefix…" (the one quick action Jens chose, 2026-11-07)
			// stays tucked under the full wizard rather than widening
			// "More actions" itself.
			{label: "Batch rename", submenu: []menuEntry{
				{label: "Rename...", mnemonic: 'B', action: func(r *Root) { r.openBatchRename() }},
				{label: "Prefix...", mnemonic: 'p', action: func(r *Root) { r.openBatchRenamePrefix() }},
			}},
			{label: "Undo last rename", mnemonic: 'u', action: func(r *Root) { r.undoLastBatchRename() }},
			{label: "Compare Faultline", mnemonic: 'C', action: func(r *Root) { r.openCompare() }},
			{label: "Rsync", mnemonic: 'R', action: func(r *Root) { r.openRsync() }},
			// Compress works on any selection (a file, several files, or a
			// whole directory tree) — no visibility gate of its own, the
			// same as Rsync/sed/chmod/chown just above.
			{label: "Compress…", mnemonic: 'c', action: func(r *Root) { r.openCompress() }},
			// Extract only makes sense once the target is actually a
			// recognized archive (see menuTargetIsArchive) — the same
			// "hide what doesn't apply" reasoning menuTargetIsFile already
			// follows for Edit/Open with… above.
			{label: "Extract", visible: menuTargetIsArchive, mnemonic: 'e', action: func(r *Root) { r.extractCurrentArchive(false) }},
			// The dangerous sibling of "Extract" just above — kept right
			// next to it rather than a further step away, since the real
			// safety net here is deleteExtractedArchive's own Trash-first
			// behavior (see its own doc comment), not physical distance in
			// the menu.
			{label: "Extract, del org", visible: menuTargetIsArchive, mnemonic: 'E', action: func(r *Root) { r.extractCurrentArchive(true) }},
			// The dangerous sibling of "Move to Trash" above — kept out
			// of the top level on purpose, the same "punctual action up
			// top, consequential one a step further away" shape the
			// plain-letter keyboard layer's own d/D pair already uses.
			{label: "Remove", mnemonic: 'D', action: func(r *Root) { r.openRemoveConfirm() }},
			// The dereferencing sibling of "Paste" above, kept out of the
			// top level for the same reason — the keyboard layer's own
			// v/V pair uses this exact placement too (see keymap.go).
			// Same visibility gate as plain Paste: nothing to offer once
			// the clipboard is empty either way.
			{label: "Paste, following symlinks", visible: menuClipboardHasContent, mnemonic: 'V', action: func(r *Root) { r.pasteClipboardFollowingSymlinks() }},
		}},
		{label: "Selection", submenu: []menuEntry{
			// mnemonic 'a', matching the plain-letter layer's own key for
			// this exact action (see plainCommands) — the same reasoning
			// "More actions"'s own entries just above now follow too.
			{label: "Select all", mnemonic: 'a', action: func(r *Root) { r.panel.selectAll() }},
			// mnemonic 'A', added alongside the "m" chord's own new "mA"
			// member (see keymap.go) — capital, matching that member's
			// own reasoning: plain "a" already means "Select all"
			// itself, both outside this menu and as this very entry's
			// own sibling just above.
			{label: "Deselect all", mnemonic: 'A', action: func(r *Root) { r.panel.deselectAll() }},
			// '+'/'-' match the plain-letter layer's own keys for these
			// two (see plainCommands) exactly, punctuation and all.
			{label: "Select +", mnemonic: '+', action: func(r *Root) { r.openSelectPlus() }},
			{label: "Select -", mnemonic: '-', action: func(r *Root) { r.openSelectMinus() }},
		}},
		{label: "Tabs & Split", submenu: []menuEntry{
			// Every mnemonic here matches its own equivalent elsewhere —
			// see "More actions"'s own doc comment above for why — except
			// "Swap panes": its usual chord equivalent ("zw") would
			// collide with "Close tab" just below reusing the plain-
			// letter layer's own 'w', so it gets the capital instead,
			// the only letter left unclaimed in this one submenu.
			{label: "New tab", mnemonic: 'n', action: func(r *Root) { r.newTabHere() }},
			{label: "Close tab", mnemonic: 'w', action: func(r *Root) { r.closeCurrentTab() }},
			{label: "Switch tab...", mnemonic: 't', action: func(r *Root) { r.openTabSwitcher(r.activeTab) }},
			{dynamicLabel: func(r *Root) string { return splitToggleLabel(r.splitActive) }, mnemonic: 's', action: func(r *Root) { r.toggleSplit() }},
			// Only once there's an actual split to orient/swap — before
			// that, neither means anything (see splitIsActive).
			{dynamicLabel: func(r *Root) string { return splitOrientationLabel(r.settings.SplitStacked) }, visible: menuSplitIsActive, mnemonic: 'o', action: func(r *Root) { r.toggleSplitStacked() }},
			{label: "Swap panes", visible: menuSplitIsActive, mnemonic: 'W', action: func(r *Root) { r.swapPanesOrExplain() }},
		}},
	}
}

// trashMenuTree replaces contextMenuTree entirely while browsing the
// Trash (see Root.inTrash) — a deliberately different, much shorter
// list rather than the same one with items conditionally hidden: almost
// nothing above still applies to an already-trashed item (there's
// nowhere to Cut/Paste/chmod/sed it to, Move to Trash makes no sense on
// something already there), so starting over with only what does apply
// reads more clearly than a heavily-pruned copy of the ordinary menu
// would. Flat, no submenu — three items needs no further grouping.
func trashMenuTree() []menuEntry {
	return []menuEntry{
		{label: "Restore from Trash", action: func(r *Root) { r.restoreSelectionFromTrash() }},
		{label: "Empty Trash", action: func(r *Root) { r.openEmptyTrashConfirm() }},
		{label: "Properties", mnemonic: 'i', action: func(r *Root) { r.openProperties() }},
	}
}

// menuTargetIsFile reports whether the row this menu was opened for
// (r.target/r.targetRow — set by the right-click that opened it, or by
// MenuShortcut for the keyboard path) is a plain file rather than a
// directory. False (hiding Edit/tail -f) for a directory, and
// defensively for a target that can no longer be found at all — editing
// or tailing something that isn't there either way.
func menuTargetIsFile(r *Root) bool {
	ref, ok := r.panel.rowRef(r.targetRow)
	return ok && !ref.isDir
}

// menuTargetIsArchive reports whether the row this menu was opened for
// is a file this app can extract (see archiveFormatFor) — false for a
// directory, or for a file whose extension none of the compress/extract
// formats recognize.
func menuTargetIsArchive(r *Root) bool {
	ref, ok := r.panel.rowRef(r.targetRow)
	if !ok || ref.isDir {
		return false
	}
	_, ok = archiveFormatFor(ref.path)
	return ok
}

// menuClipboardHasContent reports whether Paste currently has anything
// to do — see Root.clipboard, filled by Copy/Cut.
func menuClipboardHasContent(r *Root) bool {
	return len(r.clipboard) > 0
}

// menuSplitIsActive reports whether split view is currently showing —
// the precondition for "Split orientation"/"Swap panes" meaning
// anything at all.
func menuSplitIsActive(r *Root) bool {
	return r.splitActive
}

// currentMenuTree is whichever list renderContextMenu should actually
// draw right now: the Trash's own short list takes over unconditionally
// (see trashMenuTree's own doc comment), then whichever submenu is
// drilled into, then the ordinary top level.
func (r *Root) currentMenuTree() []menuEntry {
	if r.inTrash() {
		return trashMenuTree()
	}
	if r.menuInSubmenu != nil {
		return r.menuInSubmenu.submenu
	}
	return contextMenuTree()
}

// visibleMenuEntries returns currentMenuTree's entries actually visible
// right now, in render order — the single source both renderContextMenu's
// own AddItem loop and currentMenuEntryAtCursor's own row-index lookup
// draw from, so a row index can never mean two different entries to the
// two of them.
func (r *Root) visibleMenuEntries() []menuEntry {
	tree := r.currentMenuTree()
	entries := make([]menuEntry, 0, len(tree))
	for _, entry := range tree {
		if entry.visible != nil && !entry.visible(r) {
			continue
		}
		entries = append(entries, entry)
	}
	return entries
}

// renderContextMenu rebuilds r.menu's rows from currentMenuTree — called
// on every open and every drill in/out, never mutated in place
// afterward. A "◂ Back" row leads the list whenever a submenu is showing
// (never for the Trash's own flat list, which has nothing to go back to
// beyond closing the menu outright).
func (r *Root) renderContextMenu() {
	r.menu.Clear()

	if r.menuInSubmenu != nil {
		r.menu.AddItem(menuBackGlyph, "", 0, r.closeMenuOrGoBack)
	}

	for _, entry := range r.visibleMenuEntries() {
		if entry.submenu != nil {
			r.menu.AddItem(menuGroupGlyph+entry.resolvedLabel(r), "", 0, func() { r.enterMenuSubmenu(entry) })
			continue
		}
		r.menu.AddItem(entry.resolvedLabel(r), "", 0, func() { r.runMenuEntry(entry) })
	}

	r.renderContextMenuTitle()
	if r.activePage == contextMenuPage {
		r.refreshContextMenuHint()
	}
}

// contextMenuHintBar renders the visible menu mnemonics in the button bar.
// It is only a legend: opening the context menu never enters chord mode, so
// there is no pending key, deadline, or countdown to expire while the menu is
// being navigated with arrows and Enter.
func (r *Root) contextMenuHintBar() (text string, spans []buttonBarSpan) {
	var b strings.Builder
	col := 0
	write := func(s string) {
		b.WriteString(s)
		col += tview.TaggedStringWidth(s)
	}

	write("Menu: ")
	keyBG := colorTag(r.theme.ButtonBackground)
	// "◂ Back" — a clickable mirror of the list's own leading row (see
	// renderContextMenu), per the user's own explicit request: the
	// legend already lets every other menu action fire without touching
	// the list itself, so going back out of a submenu should too, not
	// just Escape/Left-arrow/clicking the row inside the list.
	if r.menuInSubmenu != nil {
		start := col
		write(fmt.Sprintf("[:%s:] ◂ [-:-:-]Back", keyBG))
		spans = append(spans, buttonBarSpan{
			startCol: start,
			endCol:   col,
			run:      func(r *Root) { r.closeMenuOrGoBack() },
		})
		write(" ")
	}
	first := true
	for _, entry := range r.currentMenuTree() {
		if entry.mnemonic == 0 || entry.action == nil {
			continue
		}
		if entry.visible != nil && !entry.visible(r) {
			continue
		}
		if !first {
			write(" ")
		}
		first = false
		start := col
		write(fmt.Sprintf("[:%s:] %c [-:-:-]%s", keyBG, entry.mnemonic, entry.resolvedLabel(r)))
		menuEntry := entry
		spans = append(spans, buttonBarSpan{
			startCol: start,
			endCol:   col,
			key:      menuEntry.mnemonic,
			run: func(r *Root) {
				r.runMenuEntry(menuEntry)
			},
		})
	}

	return b.String(), spans
}

// runMenuEntry closes the menu and runs entry's own action. Closing first
// matters: a menu still open after "d" would send the next "d" to
// whatever file moved up into its place.
//
// The panel can reload while the menu is open (a paste running in the
// background). Most actions work on the row under the cursor, so if the
// file the menu was opened for is gone, and nothing is marked, the action
// is refused rather than run on its neighbour.
func (r *Root) runMenuEntry(entry menuEntry) {
	if r.activePage == contextMenuPage {
		r.closeMenu()
		_, listed := r.panel.rowRefForPath(r.target)
		gone := r.target != "" && !listed && r.target != r.panel.path // the ".." row stands for the panel's own path
		if gone && len(r.panel.selected) == 0 {
			r.showError(fmt.Errorf("%s is no longer listed here", r.target))
			return
		}
	}
	entry.action(r)
}

// refreshContextMenuHint replaces the ordinary button bar with the current
// menu level's mnemonic legend. The menu itself remains the focus target, so
// arrow-key navigation is unaffected.
func (r *Root) refreshContextMenuHint() {
	text, spans := r.contextMenuHintBar()
	r.buttonBarSpans = spans
	r.buttonBar.SetText(text)
}

// renderContextMenuTitle keeps the menu's own title bar naming where you
// are — "Menu" at the top level, "Menu › Tabs & Split" one level in —
// the same breadcrumb idea a drill-down file picker already gives for
// free, applied here since a submenu otherwise looks identical to a
// second, unrelated menu once you're inside it.
func (r *Root) renderContextMenuTitle() {
	if r.menuInSubmenu != nil {
		r.menuTitleBar.SetText(" Menu › " + r.menuInSubmenu.label + " ")
		return
	}
	r.menuTitleBar.SetText(" Menu ")
}

// enterMenuSubmenu drills into entry's own submenu, keeping the menu's
// current top-left corner rather than jumping to a new position — only
// its size changes to fit whatever the submenu actually holds.
func (r *Root) enterMenuSubmenu(entry menuEntry) {
	r.menuInSubmenu = &entry
	r.renderContextMenu()
	x, y, _, _ := r.menuLayout.GetRect()
	r.resizeContextMenu(x, y)
	r.menu.SetCurrentItem(0)
}

// closeMenuOrGoBack is the menu's own Escape/Left-arrow/Backspace
// action (see captureContextMenuKey and the SetDoneFunc wiring in
// NewRoot): one level back out of a submenu, or closes the menu
// entirely once already at the top — the same "Escape backs out one
// step at a time" shape a chord's own resolveChord already has for the
// keyboard layer, applied here to the mouse-driven menu's own drill-down.
func (r *Root) closeMenuOrGoBack() {
	if r.menuInSubmenu == nil {
		r.closeMenu()
		return
	}
	r.menuInSubmenu = nil
	r.renderContextMenu()
	x, y, _, _ := r.menuLayout.GetRect()
	r.resizeContextMenu(x, y)
	r.menu.SetCurrentItem(0)
}

// captureContextMenuKey adds Left/Backspace as a second way back out of
// a submenu, Right as a second way to drill into one, alongside Escape/
// Enter and clicking/selecting "◂ Back"/a "▸ Group" row, and — at any
// level — a plain letter matching one of the currently visible entries'
// own mnemonic (see menuEntry.mnemonic) fires that entry directly, the
// same as arrowing to it and pressing Enter would. Per the user's own
// explicit report: moving in or out of a submenu shouldn't need an
// Enter to confirm the arrow key that already got you there.
//
// Left/Backspace: tview's own List binds Left to shifting its
// horizontal scroll offset, harmless and unused for labels this short,
// so intercepting it here only changes behavior while a submenu is
// actually showing; at the top level (where there's nothing to go back
// to) it reaches List's own default handling exactly as before. Right
// is similarly unbound by List itself, so leaving it unhandled — the
// cursor isn't on a submenu row, or there's no visible entry at all
// (the "◂ Back" row) — is just as harmless.
func (r *Root) captureContextMenuKey(event *tcell.EventKey) *tcell.EventKey {
	if entry, ok := r.menuMnemonicEntry(event); ok {
		r.runMenuEntry(entry)
		return nil
	}

	switch event.Key() {
	case tcell.KeyLeft, tcell.KeyBackspace, tcell.KeyBackspace2:
		if r.menuInSubmenu != nil {
			r.closeMenuOrGoBack()
			return nil
		}
	case tcell.KeyRight:
		if entry, ok := r.currentMenuEntryAtCursor(); ok && entry.submenu != nil {
			r.enterMenuSubmenu(entry)
			return nil
		}
	}
	return event
}

// currentMenuEntryAtCursor maps r.menu's own currently highlighted row
// back to the menuEntry it renders — used by captureContextMenuKey's own
// Right-arrow handling to tell whether the cursor actually sits on a
// submenu group. The "◂ Back" row (when present) has no entry of its
// own to report.
func (r *Root) currentMenuEntryAtCursor() (menuEntry, bool) {
	return r.menuEntryAtRow(r.menu.GetCurrentItem())
}

// menuEntryAtRow is currentMenuEntryAtCursor's own row-index-based
// half, factored out so captureContextMenuMouse can map an arbitrary
// clicked row the exact same way, not just the cursor's own current
// one.
func (r *Root) menuEntryAtRow(row int) (menuEntry, bool) {
	if r.menuInSubmenu != nil {
		if row == 0 {
			return menuEntry{}, false
		}
		row--
	}
	entries := r.visibleMenuEntries()
	if row < 0 || row >= len(entries) {
		return menuEntry{}, false
	}
	return entries[row], true
}

// menuRowAtPoint mirrors tview.List's own (unexported) indexAtPoint —
// the row index r.menu would resolve (x, y) to, or ok=false if that
// position is outside the list's own inner rect or past its last row.
// Reimplemented here (rather than called directly) only because it
// isn't exported; r.menu never shows secondary text or shortcuts, so
// this skips the parts of indexAtPoint's own math that exist only for
// those.
func (r *Root) menuRowAtPoint(x, y int) (row int, ok bool) {
	rectX, rectY, width, height := r.menu.GetInnerRect()
	if x < rectX || x >= rectX+width || y < rectY || y >= rectY+height {
		return 0, false
	}
	offset, _ := r.menu.GetOffset()
	row = y - rectY + offset
	if row >= r.menu.GetItemCount() {
		return 0, false
	}
	return row, true
}

// captureContextMenuMouse intercepts a left-click on a submenu group
// row or the "◂ Back" row before it ever reaches tview.List's own
// MouseHandler — working around a real, reproduced upstream quirk
// there, not a hypothetical one: our own Selected callback
// (enterMenuSubmenu/closeMenuOrGoBack) rebuilds r.menu synchronously —
// Clear, then fresh rows for whatever's being switched to, often a very
// different item count. List.MouseHandler's own left-click case calls
// that Selected callback, then — once it returns — unconditionally
// overwrites List's own currentItem with the row index it computed
// *before* the callback ran, with no bounds check against the list's
// new item count. Drilling into a submenu *shorter* than the top-level
// menu (Selection, Tabs & Split — unlike "More actions", which has
// more rows than the top level, so this never showed up there) leaves
// the list positioned on a row that no longer exists: List.Draw's own
// itemOffset math then skips every real row, so the submenu renders as
// if it were completely empty until an arrow key re-clamps currentItem
// back into range (see List.InputHandler's own end-of-switch clamp) —
// exactly the symptom reported: fine with the keyboard, blank on a
// mouse switch into either submenu, until the first arrow key.
//
// Reporting the click as fully consumed (a nil event) here means
// List's own buggy tail code for this one click never runs at all.
// Every other row (an ordinary leaf action, or any non-left-click
// action) is passed through completely unchanged, for List's own
// ordinary, already-correct handling.
func (r *Root) captureContextMenuMouse(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
	// Suppresses a second, real bug found alongside the one this
	// function was first written for (see its own doc comment above) —
	// the same class suppressButtonFocusSteal/captureColumnHeaderMouse
	// already guard their own widgets against: tview.List's own
	// MouseHandler has no case at all for MouseLeftDown (only
	// MouseLeftClick and the four scroll actions), so an unconsumed one
	// here fell straight through to whatever's drawn underneath the
	// menu — the panel's own table — whose default, Box-inherited mouse
	// handling grabs real keyboard focus on exactly that action. Once
	// that happened, every mnemonic letter (and every other key this
	// menu answers to) silently stopped reaching it at all, even though
	// the click itself still correctly fired or drilled into a submenu
	// — per the user's own explicit report that "a"/"A" and every other
	// shortcut stopped working the moment a submenu was entered with the
	// mouse rather than the keyboard. MouseLeftClick itself is left
	// alone here (handled below, or passed through to List's own
	// correct default handling), and so are the four scroll actions —
	// consuming those too would silently break the menu's own
	// mouse-wheel scrolling instead of fixing anything.
	if action == tview.MouseLeftDown && r.menu.InRect(event.Position()) {
		return tview.MouseConsumed, nil
	}
	if action != tview.MouseLeftClick {
		return action, event
	}
	x, y := event.Position()
	row, ok := r.menuRowAtPoint(x, y)
	if !ok {
		return action, event
	}
	if r.menuInSubmenu != nil && row == 0 {
		r.closeMenuOrGoBack()
		return tview.MouseConsumed, nil
	}
	entry, ok := r.menuEntryAtRow(row)
	if !ok || entry.submenu == nil {
		return action, event // a leaf row — List's own handling already does the right thing
	}
	r.enterMenuSubmenu(entry)
	return tview.MouseConsumed, nil
}

// menuMnemonicEntry finds the currently visible entry, in whichever
// menu (top level or a drilled-into submenu) is showing right now,
// whose own mnemonic matches event — a plain, unmodified rune key, and
// only ever a leaf (menuEntry.action set): none of the entries this
// exists for today have a submenu of their own, and a mnemonic firing a
// submenu's own action field (nil, for a group) would do nothing
// useful anyway.
func (r *Root) menuMnemonicEntry(event *tcell.EventKey) (menuEntry, bool) {
	if event.Key() != tcell.KeyRune || event.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) != 0 {
		return menuEntry{}, false
	}
	key := event.Rune()
	for _, entry := range r.currentMenuTree() {
		if entry.mnemonic != key || entry.action == nil {
			continue
		}
		if entry.visible != nil && !entry.visible(r) {
			continue
		}
		return entry, true
	}
	return menuEntry{}, false
}

// resizeContextMenu sizes and positions menuLayout for whatever r.menu
// currently holds (see listSize) — called on the initial open and again
// every time drilling in or backing out changes the row count, always
// anchored at (x, y), the menu's own existing top-left corner once
// already open. Width is whichever is wider: the widest visible row, or
// the title bar's own text (" Menu › Tabs & Split ", say) plus a small
// margin — per the user's own explicit report that a long submenu title
// used to overflow a box sized only to fit the (possibly much shorter)
// items inside it.
func (r *Root) resizeContextMenu(x, y int) {
	width, height := listSize(r.menu)
	if titleWidth := tview.TaggedStringWidth(r.menuTitleBar.GetText(false)) + 2; titleWidth > width {
		width = titleWidth
	}
	height++ // reserved title bar row (see menuLayout)
	x, y, width, height = r.clampToPanel(x, y, width, height)
	r.menuLayout.SetRect(x, y, width, height)
	// r.menu's own rect is also set, to the same full area — a real,
	// live-confirmed gap otherwise (see
	// TestContextMenuBlocksRightDragSelection): captureOutsideClick's
	// own "did this click land on the open overlay" check reads
	// r.activeWidget.GetRect() directly, and r.activeWidget stays r.menu
	// (the real focus target — see showMenu), not menuLayout. Left
	// unset, r.menu's rect would stay at whatever tview.NewBox's own
	// uninitialized default (0, 0, 15, 10) happens to be — which
	// overlaps the panel itself — letting a click meant for the panel
	// underneath be treated as if it had landed on the menu instead.
	r.menu.SetRect(x, y, width, height)
}
