package ui

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/activitylog"
	"github.com/jagottsicher/breakthrough/internal/config"
	"github.com/jagottsicher/breakthrough/internal/fsops"
	"github.com/jagottsicher/breakthrough/internal/remotefs"
)

// buttonBarSpan is one clickable region within the button bar's text —
// the same half-open [start,end) column-range idea as headerSpan, for a
// single-line display so no row is needed.
//
// Runs the same closure a keypress would (see keymap.go's own
// plainCommand.action/chordFamily), rather than switching on a separate,
// hand-maintained action enum: the button bar is a view onto the same
// registry the keyboard layer already reads, so a button and its key
// can never drift apart from each other the way two independently
// maintained lists eventually do. key identifies which registry entry a
// span came from — 0 for one that isn't tied to a single plain key
// (there is currently no such span, but the field costs nothing to keep
// available) — for the rare caller that needs to recognize one
// particular button rather than just click it (see
// Root.captureOutsideClick's own Details carve-out).
type buttonBarSpan struct {
	startCol, endCol int
	key              rune
	run              func(r *Root)
}

// newBottomBar builds the three rows below the panel: bashConsole (see
// newBashConsole, in bashconsole.go — bashLine, a multi-line shell
// command/script editor, plus bashHistoryView, its scrollable output
// transcript), buttonBar, a hand-built single line of quick-action
// buttons (see buildButtonBar), and statusBar, a purely informational
// line (see refreshStatusBar/buildStatusBar). NewRoot adds all three to
// mainLayout beneath the panel.
//
// buttonBar's initial text is built here (see buildButtonBar), but —
// unlike when this was first written — it's no longer fixed for the
// run of the program: refreshButtonBar rebuilds it on the same
// Panel.onLoad wiring statusBar already uses below, since which
// buttons even appear now depends on the panel's current directory
// (see buildButtonBar's own doc comment). statusBar starts blank;
// NewRoot's caller is expected to call refreshStatusBar once real data
// (the panel's own directory) is available, the same as it always has.
func (r *Root) newBottomBar() {
	r.newBashConsole()

	r.buttonBar = tview.NewTextView()
	r.buttonBar.SetDynamicColors(true)
	r.buttonBar.SetMouseCapture(r.captureButtonBarMouse)
	text, spans := r.buildButtonBar()
	r.buttonBarSpans = spans
	r.buttonBar.SetText(text)

	r.statusBar = tview.NewTextView()
	r.statusBar.SetDynamicColors(true)
	// SetMouseCapture routes a click on the notify badge to openMessages
	// (see captureStatusBarMouse) — this bar's one real exception to
	// "purely informational, nothing in it is clickable" now (see
	// notifyBadgeSpan's own doc comment on Root).
	r.statusBar.SetMouseCapture(r.captureStatusBarMouse)

	r.currentUser = currentUsername()
}

// currentUsername resolves the running process's own username, the same
// way fsops.Stat's Owner field would report it for a file this user
// owns — falls back to $USER if user.Current() itself fails for some
// reason (e.g. no matching /etc/passwd entry), rather than showing
// nothing at all.
func currentUsername() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return os.Getenv("USER")
}

// isRoot reports whether this process is running as root — a var,
// not a plain func, so a test can substitute it rather than actually
// needing to run as root or in a container that fakes it (the same
// substitution shape hashFile already uses for the same reason).
// Checked via the effective UID rather than currentUsername() ==
// "root": what actually governs whether a stray Remove or Move to
// Trash can touch files you don't own is the UID, not whatever name
// happens to be attached to it.
var isRoot = func() bool { return os.Geteuid() == 0 }

// usernameText colors name green — the same "healthy/normal" role
// theme.EntryExecutable already carries elsewhere in this app — or,
// while running as root, red (theme.EntryError): a highlighted
// reminder that everything the current session does runs with no
// permission checks at all, the one username value where that's
// worth calling out at a glance rather than leaving it to blend in
// with the rest of the status bar.
func usernameText(name string, theme config.ResolvedTheme) string {
	color := theme.EntryExecutable
	if isRoot() {
		color = theme.EntryError
	}
	return wrapColor(color, name)
}

// refreshStatusBar rebuilds and redraws the (purely informational, no
// buttons — see buildButtonBar for those) status bar's text — called
// whenever anything it shows might have changed: the panel navigating
// (disk usage depends on the current directory — see Panel.onLoad,
// wired in NewRoot), and once a second from StartClock's ticker (the
// clock itself).
func (r *Root) refreshStatusBar() {
	r.statusBar.SetText(r.buildStatusBar())
}

// refreshButtonBar rebuilds and redraws the button bar's text — called
// from the same Panel.onLoad wiring refreshStatusBar uses (see NewRoot),
// since buildButtonBar's own output now depends on the panel's current
// directory (in/out of the trash — see inTrash) as well as its
// showHidden flag, both of which a navigation, toggleHidden's own
// reload, or a trash operation's reloadPanel can change. Also called
// from switchToShell/remountPanels (shells.go/split.go) whenever
// r.viewingShells flips, since that's what actually picks between this
// and buildTerminalButtonBar below — the file-browsing legend makes no
// sense once a Terminal has focus.
func (r *Root) refreshButtonBar() {
	build := r.buildButtonBar
	if r.viewingShells {
		build = r.buildTerminalButtonBar
	}
	text, spans := build()
	r.buttonBarSpans = spans
	r.buttonBar.SetText(text)
}

// buildButtonBar renders the button bar's text: the always-visible
// legend for the keyboard layer's own "quick" subset (see
// plainCommand.quick/chordFamily.quick in keymap.go) — every entry a
// registry lookup away from the key that also runs it, so this can
// never say something the keyboard itself no longer does. A chord
// family renders as "prefix… name" (the same ellipsis
// resolveChord/chordHintBar use for "there's more here"), marking it as
// a cascade rather than a single keystroke.
//
// Two labels are computed rather than read straight from the registry,
// since they name what pressing the key does *next*, which depends on
// state buildButtonBar's own caller already knows to refresh on: hidden
// files reads "Hide" or "Unhide" depending on r.panel.showHidden (see
// hideUnhideLabel), and split reads "Split" or "Unsplit" depending on
// r.splitActive (see splitButtonLabel) — refreshButtonBar re-renders
// this whole bar whenever either one changes.
func (r *Root) buildButtonBar() (text string, spans []buttonBarSpan) {
	type buttonSpec struct {
		label string
		key   rune
		run   func(r *Root)
		chord bool // a chord-family cascade cell, not a plain command — see the block separator below
	}

	// keyBG highlights the actual key to press within a cell's own label
	// — one space either side of the letter, colored with the same
	// ButtonBackground every real button in this app already uses (see
	// styleButton) — the same treatment chordHintBar gives a chord's own
	// second key, applied here to this row's own top-level keys too, per
	// the user's own explicit request that both read the same way. The
	// label immediately follows highlightKey's own trailing space with
	// no space of its own added — per the user's own later explicit
	// request to close the gap between key and label to exactly one
	// space, not two, while keeping the highlight itself untouched.
	keyBG := colorTag(r.theme.ButtonBackground)
	highlightKey := func(key rune) string {
		return fmt.Sprintf("[:%s:] %c [-:-:-]", keyBG, key)
	}

	var buttons []buttonSpec
	for _, c := range plainCommands() {
		if !c.quick {
			continue
		}
		label := c.short
		switch c.key {
		case '.':
			label = hideUnhideLabel(r.panel.showHidden)
		case 's':
			label = splitButtonLabel(r.splitActive)
		}
		buttons = append(buttons, buttonSpec{
			label: highlightKey(c.key) + label,
			key:   c.key,
			run:   c.action,
		})
	}
	for _, f := range chordFamilies() {
		if !f.quick {
			continue
		}
		family := f // capture per iteration, not the loop variable
		buttons = append(buttons, buttonSpec{
			label: highlightKey(family.prefix) + "…" + family.name,
			key:   family.prefix,
			run:   func(r *Root) { r.startChord(family) },
			chord: true,
		})
	}

	// A single plain space between two ordinary buttons — per the user's
	// own explicit clarification, this is deliberately its own separator,
	// not the same thing as highlightKey's own leading space (which the
	// user considers part of that next button's own highlight, not
	// inter-button spacing at all): each button gets one space after it,
	// full stop, regardless of what the next button's own label happens
	// to start with. " │ " (U+2502, the same box-drawing vertical bar
	// buildStatusBar's own sep already uses one row below this) replaces
	// that plain space for one specific transition: right before the
	// chord-family cascades (g/m/j/p/z/o — always last, appended as their own
	// block just above) start, setting that whole block apart from the
	// plain commands before it — unlike an ordinary button, one of these
	// doesn't run its own action directly, it starts a whole second
	// keystroke instead, and the heavier separator marks that "this group
	// behaves differently" the same way chordHintBar's own trailing
	// " │ " sets "Esccancel" apart from its members below.
	const sep = " "
	const blockSep = " │ "

	var b strings.Builder
	col := 0

	// col advances by s's display width (tview.TaggedStringWidth), not a
	// plain rune count — a button label could in principle contain
	// double-width (e.g. CJK) characters some day, and a rune count
	// would misalign every buttonBarSpan after it (see buildHeaderSpans/
	// propertiesBuilder.text for the same fix elsewhere).
	write := func(s string) {
		b.WriteString(s)
		col += tview.TaggedStringWidth(s)
	}
	for i, bt := range buttons {
		if i > 0 {
			if bt.chord && !buttons[i-1].chord {
				write(blockSep)
			} else {
				write(sep)
			}
		}
		start := col
		write(bt.label)
		spans = append(spans, buttonBarSpan{startCol: start, endCol: col, key: bt.key, run: bt.run})
	}

	return b.String(), spans
}

// buildTerminalButtonBar replaces buildButtonBar's own file-browsing
// legend (c Copy, x Cut, t Tabs, g… goto, ...) while a Terminal has
// focus — every one of those keys goes straight to the remote side
// instead once a Terminal is on screen (see ui.TerminalReservedKey,
// cmd/breakthrough's own dispatch), so showing it unconditionally was
// actively misleading about what pressing any of those letters
// actually does — a real user report, not a cosmetic nitpick ("das
// Menü für Tabs ist im Terminal Mode total falsch"). Shows only the
// small, fixed set of keys that still reach breakthrough itself from
// inside a Terminal, plus a reminder that the terminal strip's own
// numbers (mouse only — there's no keyboard equivalent while a
// Terminal has focus, see terminalstrip.go) still switch between open
// Terminals. refreshButtonBar is what actually picks between this and
// buildButtonBar, based on r.viewingShells.
func (r *Root) buildTerminalButtonBar() (text string, spans []buttonBarSpan) {
	keyBG := colorTag(r.theme.ButtonBackground)
	highlightKey := func(label string) string {
		return fmt.Sprintf("[:%s:] %s [-:-:-]", keyBG, label)
	}

	type buttonSpec struct {
		label string
		run   func(r *Root)
	}
	// Alt+T reads "Switcher" here, not "Leave": per the user's own
	// explicit request, it always opens the Terminal switcher, even
	// from inside an open Terminal (see OpenTerminalSwitcherShortcut's
	// own doc comment for why — a dedicated single key to reach it
	// from there, since Ctrl+\ already covers "one key to leave"
	// outright). Clicking it runs the exact same global shortcut
	// method the real key does, not a direct openTerminalSwitcher
	// call, so a click can never do something the key itself wouldn't.
	buttons := []buttonSpec{
		{highlightKey("Alt+T") + "Switcher", func(r *Root) { r.OpenTerminalSwitcherShortcut() }},
		{highlightKey("Ctrl+\\") + "Leave", func(r *Root) { r.ExitTerminalViewShortcut() }},
		{highlightKey("Ctrl+C") + "Forward / Leave once exited", nil},
		{highlightKey("Ctrl+Q") + "Quit", func(r *Root) { r.RequestQuit() }},
	}

	const sep = " "
	var b strings.Builder
	col := 0
	write := func(s string) {
		b.WriteString(s)
		col += tview.TaggedStringWidth(s)
	}
	for i, bt := range buttons {
		if i > 0 {
			write(sep)
		}
		start := col
		write(bt.label)
		spans = append(spans, buttonBarSpan{startCol: start, endCol: col, run: bt.run})
	}
	write(sep + "— strip numbers (mouse) switch between open Terminals")

	return b.String(), spans
}

// hideUnhideLabel is buildButtonBar's own computed label for the "."
// entry — see that func's doc comment for why this one specifically
// can't be a static field on the registry entry.
func hideUnhideLabel(showHidden bool) string {
	if showHidden {
		return "Hide"
	}
	return "Unhide"
}

// buildStatusBar renders the status bar's text: the current user,
// whether mouse reporting is currently on or off (see mouseStatusText/
// toggleMouseReporting), disk and inode usage for the panel's
// current directory (see fsops.FetchDiskUsage), the running kernel
// release (see kernelVersionText), uptime and load average where
// available (see uptimeText/loadAverageText — Linux only, gracefully
// omitted elsewhere, the same "just show one less segment" degradation
// fsops.FetchDiskUsage itself already has), and the clock. No buttons
// here any more — see buildButtonBar.
func (r *Root) buildStatusBar() string {
	var b strings.Builder
	col := 0
	// col advances by s's display width, not a plain byte/rune count —
	// the same reasoning buildButtonBar's own write closure already
	// follows, needed here too now that notifyBadgeSpan (below) has to
	// locate a real click target within this bar's own text.
	write := func(s string) { b.WriteString(s); col += tview.TaggedStringWidth(s) }
	sep := func() { write(" │ ") }

	// The cursor row's own color label — per the user's own explicit
	// request, the very first segment on the whole line normally, but
	// pushed to second place (right after the clipboard's own
	// indicator/the Paste progress that occupies the same leading slot)
	// whenever there's actually something on the clipboard: Copy/Cut's
	// own staged selection is more urgent to see unmissably first than
	// whatever's merely under the cursor right now. clipboardActive
	// mirrors clipboardIndicatorText's own "nothing to show" condition
	// (dirs and files both zero) rather than re-deriving it, so the two
	// never disagree about what counts as "the clipboard has
	// something".
	clipboardActive := r.clipboardDirs != 0 || r.clipboardFiles != 0
	writeLabelSegment := func() {
		if !r.settings.StatusBarShowLabel {
			return
		}
		if label, ok := labelStatusBarText(r.panel, r.theme, r.settings); ok {
			write(label)
			sep()
		}
	}
	if !clipboardActive {
		writeLabelSegment()
	}

	// A pending chord's own countdown used to get its own leading
	// segment here (see chordIndicatorText) — folded into the button
	// bar's own chord legend instead (see chordHintBar/
	// refreshChordHintBar), since the prefix letter it names was
	// already showing there and nowhere else, and repeating it a second
	// time one row down was needless per the user's own explicit
	// request.

	// A running Paste's own progress takes this same leading spot instead
	// of the clipboard indicator below while one is actually in flight —
	// "what's copying right now" is more specific and more time-sensitive
	// than "what's staged to paste", so it wins for however long there's
	// something to say. Reverts to the clipboard indicator the moment
	// r.pasteJob clears (see finishPasteJob), the same instant the two
	// would otherwise have said contradictory things (a Cut's own
	// clipboard normally empties out right as its Paste finishes).
	switch {
	case r.pasteJob != nil:
		// The "✕" sits right after pasteProgressPrefix's own relatively
		// stable text and before pasteProgressSuffix's own current-file
		// name — never after it — per the user's own explicit,
		// real-world report: a click target placed after a name that
		// changes completely, for every single file, throughout the
		// whole job is one nobody can reliably hit at all. See
		// pasteProgressText's own doc comment for the full reasoning,
		// and rsyncProgressText/compressProgressText just below for why
		// their own two segments didn't need the identical split (no
		// per-file name of their own to begin with).
		write(pasteProgressPrefix(r.pasteJob))
		write(" ")
		// The cancel button — Sessions' own Close glyph ("✕"), the same
		// mouse-first, discoverable shape clipboardClearSpan already has
		// just below, per the user's own explicit request that all
		// three background-job segments get one. Always means "stop
		// just the current job", never the queue behind it (see
		// confirmCancelCurrentPaste in bgjobcancel.go) — asks first
		// rather than acting immediately.
		pasteCancelStart := col
		write(wrapColor(r.theme.MutedTextColor, sessionsCloseGlyph))
		r.pasteCancelSpan = buttonBarSpan{startCol: pasteCancelStart, endCol: col, run: func(r *Root) { r.confirmCancelCurrentPaste() }}
		if suffix := pasteProgressSuffix(r.pasteJob, len(r.pasteQueue)); suffix != "" {
			write(" ")
			write(suffix)
		}
		sep()
	default:
		// Stale otherwise — no Paste running, so nothing for a leftover
		// span to still match a click against.
		r.pasteCancelSpan = buttonBarSpan{}
		// The clipboard's own contents, if anything — right after the
		// chord indicator and before the username, the same leading,
		// fixed position and the same reasoning: it needs to be seen
		// without hunting for it, and everything after the username is
		// each already optional on its own platform, so a fixed spot
		// ahead of all of that is the one place adding or removing this
		// segment never shifts something else around. Empty (no leading
		// text, no separator) once the clipboard itself is empty again,
		// the same "just show one less segment" shape as disk usage/
		// uptime/load below.
		if clip := clipboardIndicatorText(r.clipboardCut, r.clipboardDirs, r.clipboardFiles, r.theme); clip != "" {
			write(clip)
			write(" ")
			// The clear button — Sessions' own Close glyph/meaning
			// (sessionsCloseGlyph, "✕"), per the user's own explicit
			// request: a discoverable, mouse-first way to drop the
			// clipboard outright, alongside the keyboard equivalent
			// pressing "c"/"x" again on the exact same selection already
			// gives (see copyToClipboard/cutToClipboard), and "mc" for
			// clearing regardless of whatever's currently selected (see
			// keymap.go's own "m" family).
			clearStart := col
			write(wrapColor(r.theme.MutedTextColor, sessionsCloseGlyph))
			r.clipboardClearSpan = buttonBarSpan{startCol: clearStart, endCol: col, run: func(r *Root) { r.setClipboard(nil, false) }}
			sep()
		} else {
			// Nothing on the clipboard — zero-value, so a stale span from
			// the last time it wasn't empty can never still match a click.
			r.clipboardClearSpan = buttonBarSpan{}
		}
	}
	if clipboardActive {
		writeLabelSegment()
	}

	// A backgrounded rsync's own progress -- entirely independent of the
	// paste/clipboard segment just above, since the two can genuinely be
	// running at the same time (see rsyncjob.go's own package doc
	// comment): both get their own segment rather than one having to
	// yield to the other the way paste and the clipboard indicator do.
	r.rsync.CancelSpan = buttonBarSpan{}
	if r.rsync.Job != nil {
		write(rsyncProgressText(r.rsync.Job, len(r.rsync.Queue)))
		write(" ")
		rsyncCancelStart := col
		write(wrapColor(r.theme.MutedTextColor, sessionsCloseGlyph))
		r.rsync.CancelSpan = buttonBarSpan{startCol: rsyncCancelStart, endCol: col, run: func(r *Root) { r.confirmCancelCurrentRsync() }}
		sep()
	}

	// A backgrounded Compress/Extract's own progress — the same
	// independent-segment treatment as rsync just above, and for the
	// same reason: a separate process tree, free to run alongside
	// either of the other two (see compressjob.go's own package doc
	// comment).
	r.compress.CancelSpan = buttonBarSpan{}
	if r.compress.Job != nil {
		write(compressProgressText(r.compress.Job, len(r.compress.Queue)))
		write(" ")
		compressCancelStart := col
		write(wrapColor(r.theme.MutedTextColor, sessionsCloseGlyph))
		r.compress.CancelSpan = buttonBarSpan{startCol: compressCancelStart, endCol: col, run: func(r *Root) { r.confirmCancelCurrentCompress() }}
		sep()
	}

	// A remote panel's own in-flight directory load (see Panel.loading's
	// own doc comment, panel.go) — no cancel of its own (see loadAsync's
	// own doc comment: cancelling the UI side of a navigation mid-flight
	// has nowhere sensible to land the user back on), just a plain
	// "something's happening" notice so a real network round trip never
	// reads as a dropped keypress the way it would with no indicator at
	// all — the table itself stays showing whatever it already had the
	// whole time (see loadAsync's own doc comment on why that's free).
	if r.panel.loading {
		write(fmt.Sprintf("Loading %s…", tview.Escape(path.Base(r.panel.loadingPath))))
		sep()
	}

	// A remote archive's own in-flight download (see
	// startRemoteArchiveDownload/remotearchive.go) — the same
	// independent-segment treatment as rsync/Compress just above, for
	// the same reason: nothing here shares state with either. Unlike
	// those two, cancelling this one doesn't ask first (see
	// archiveDownloadCancelSpan's own run func) — a download has
	// nothing destructive riding on it the way a running rsync/Compress
	// does, just a local temp file this app discards either way.
	r.archiveDownloadCancelSpan = buttonBarSpan{}
	if r.archiveDownloadCancel != nil {
		write(fmt.Sprintf("Downloading %s…", tview.Escape(path.Base(r.archiveDownloadPath))))
		write(" ")
		archiveDownloadCancelStart := col
		write(wrapColor(r.theme.MutedTextColor, sessionsCloseGlyph))
		r.archiveDownloadCancelSpan = buttonBarSpan{startCol: archiveDownloadCancelStart, endCol: col, run: func(r *Root) { r.cancelRemoteArchiveDownload() }}
		sep()
	}

	// The Options screen's own "Remove orphaned labels" background
	// scan (see labelorphans.go) — independent of every segment above
	// for the same reason rsync/Compress are independent of each
	// other: nothing here shares state with a filesystem scan either.
	// No queue of its own (unlike paste/rsync/Compress): starting a
	// second scan while one is already running is simply a no-op (see
	// startOrphanLabelScan), so there's nothing to report beyond "N
	// queued" the way those three do.
	r.labelScanCancelSpan = buttonBarSpan{}
	if r.labelScanCancel != nil {
		write("Scanning for orphaned labels… ")
		labelScanCancelStart := col
		write(wrapColor(r.theme.MutedTextColor, sessionsCloseGlyph))
		r.labelScanCancelSpan = buttonBarSpan{startCol: labelScanCancelStart, endCol: col, run: func(r *Root) { r.cancelOrphanLabelScan() }}
		sep()
	}

	// Every segment from here on is independently toggle-able (Options
	// → Status bar — see optioncatalog.go), per the user's own explicit
	// request: someone who never looks at load average, say, gets to
	// stop it taking up room on an already busy line without losing
	// anything else here.
	if r.settings.StatusBarShowUsername {
		write(usernameText(r.currentUser, r.theme))
		sep()
	}

	// The notify badge — a permanent segment, unlike every other one in
	// this loop, per feature_ideas.txt's own "neues, dauerhaftes
	// Segment" wording (Stufe 3): it's the Messages screen's own status-
	// bar entry point (its click target, tracked in r.notifyBadgeSpan —
	// see captureStatusBarMouse), so it stays even at zero unread rather
	// than disappearing along with the segments Options can toggle off.
	badgeStart := col
	write(notifyBadgeText(r.notify.UnreadCount(), r.theme))
	r.notifyBadgeSpan = buttonBarSpan{startCol: badgeStart, endCol: col, run: func(r *Root) { r.openMessages() }}
	sep()

	// The mail badge — shown once a mailbox actually resolves (see
	// mailBadgeCount: an explicit Maildir or mbox path, or the
	// auto-detected system mailbox), silently omitted otherwise or on
	// any read error, the same "just show one less segment"
	// degradation kernel version/uptime/load already have. Clicking it
	// launches the configured mail client, the same action "ge"
	// already reaches.
	r.mailBadgeSpan = buttonBarSpan{}
	if count, ok := r.mailBadgeCount(); ok {
		mailBadgeStart := col
		write(mailBadgeText(count, r.theme))
		r.mailBadgeSpan = buttonBarSpan{startCol: mailBadgeStart, endCol: col, run: func(r *Root) { r.openMail() }}
		sep()
	}

	if r.settings.StatusBarShowMouse {
		write(mouseStatusText(r.mouseEnabled))
		sep()
	}
	if r.settings.StatusBarShowDisk || r.settings.StatusBarShowInodes {
		if u, ok := diskUsageFor(r.panel); ok {
			if r.settings.StatusBarShowDisk {
				write(diskUsageText(u, r.theme))
				sep()
			}
			// u.HasInodes is false on a filesystem df -i genuinely can't
			// report a count for (see DiskUsage's own doc comment) —
			// left off entirely rather than showing a misleading 0/0.
			if r.settings.StatusBarShowInodes && u.HasInodes {
				write(inodeUsageText(u, r.theme))
				sep()
			}
		}
	}
	// Stale otherwise — same "zero-value, never matches a click" shape
	// every other optional segment's own span already follows (see
	// pasteCancelSpan/rsync.CancelSpan/compress.CancelSpan/
	// labelScanCancelSpan just above): without this, a click at this
	// segment's last-known column could still fire after Git Status
	// itself is toggled off or the panel leaves a repo.
	r.gitStatusSpan = buttonBarSpan{}
	if r.settings.ShowGitStatus {
		if git, ok := gitStatusForStatusBar(r.theme, r.panel.path); ok {
			gitStatusStart := col
			write(git)
			// Clicking it opens Git Breach — the full dashboard for the
			// same repo this summary is already about, per the user's own
			// explicit request. Mirrors notifyBadgeSpan's own click-opens-
			// the-full-screen shape just above, not a toggle or a cancel.
			r.gitStatusSpan = buttonBarSpan{startCol: gitStatusStart, endCol: col, run: func(r *Root) { r.openGitBreach() }}
			sep()
		}
	}
	if r.settings.StatusBarShowKernel {
		if k := kernelVersionText(); k != "" {
			write(wrapColor(statusKernelColor, k))
			sep()
		}
	}
	if r.settings.StatusBarShowUptime {
		if up, ok := uptimeText(); ok {
			write(wrapColor(statusUptimeColor, up))
			sep()
		}
	}
	if r.settings.StatusBarShowLoad {
		if load, ok := loadAverageText(r.theme); ok {
			write(load)
			sep()
		}
	}
	write(clockText())

	return b.String()
}

// clipboardIndicatorText renders buildStatusBar's own clipboard segment
// — "" once dirs and files are both 0 (nothing on the clipboard, the
// overwhelmingly common case), otherwise "Copy: N files, M dirs" or
// "Cut: N files, M dirs" (whichever of dirs/files is 0 dropped
// entirely, rather than shown as "0 dirs" — noise, not information).
// "Copy"/"Cut" name the pending operation itself, not "Copying"/
// "Cutting": nothing is actually in flight yet at this point — Paste
// hasn't been pressed — and this same text keeps showing, unchanged,
// for as long as the clipboard holds these paths, including through a
// Copy+Paste that leaves them there for a possible second Paste
// elsewhere. The verb itself carries the exact same background tint
// (ClipboardCopyBackground/ClipboardCutBackground) a held file's own
// row gets in the panel — per the user's own explicit request, so this
// segment doubles as a small legend explaining what that row tint
// means, rather than the two only ever agreeing on color by
// coincidence. Only the verb, not the colon or the counts after it —
// the panel's own row tint is whole-row, but this is a compact status
// line, not a second copy of that row; the word alone is enough to
// read as "this is the same color as that".
func clipboardIndicatorText(cut bool, dirs, files int, theme config.ResolvedTheme) string {
	if dirs == 0 && files == 0 {
		return ""
	}
	verb := "Copy"
	bg := theme.ClipboardCopyBackground
	if cut {
		verb = "Cut"
		bg = theme.ClipboardCutBackground
	}
	var parts []string
	if files > 0 {
		parts = append(parts, pluralCount(files, "file", "files"))
	}
	if dirs > 0 {
		parts = append(parts, pluralCount(dirs, "dir", "dirs"))
	}
	return fmt.Sprintf("[%s:%s]%s[-:-:-]: %s", colorTag(theme.Text), colorTag(bg), verb, strings.Join(parts, ", "))
}

// pluralCount renders n paired with singular or plural, whichever n
// itself calls for ("1 file", "2 files") — used wherever this bar
// counts something instead of just naming it, starting with
// clipboardIndicatorText above.
func pluralCount(n int, singular, plural string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, singular)
	}
	return fmt.Sprintf("%d %s", n, plural)
}

// pasteProgressBarWidth is how many characters wide pasteProgressText's
// own dual bar (see pasteDualBar) is — narrow enough to leave room for
// the segments after it (username, disk usage, uptime, ...), wide
// enough to actually read as a bar rather than a handful of ambiguous
// pixels.
const pasteProgressBarWidth = 10

// pasteDualBarLit/pasteDualBarDim are the two colors pasteDualBar fills
// each half-block character with — this bar's own fixed look,
// deliberately not part of the theme system config.Theme's other
// colors go through: a status-bar progress indicator, like the chord
// countdown's own block glyphs (see chordCountdownBlocks) or the
// spinner (see hashAnimationFrames), has never been a themed element
// in this app.
const (
	pasteDualBarLit = "green"
	pasteDualBarDim = "gray"
)

// pasteDualBar renders a width-wide row of upper-half-block characters
// (▀), each one's own foreground painting that column's top half and
// background painting its bottom half — a real terminal rendering
// behavior of that specific glyph, not a tview trick, which is what
// lets a single row of characters carry two independent fractions at
// once, per the user's own explicit request: topFrac (the same
// item-level "how much of the clipboard has a final outcome" fraction
// the old single bar showed) above, fileFrac (the file currently being
// streamed's own byte progress) below. Both clamped to [0,1] first — a
// fraction exceeding 1 (shouldn't happen, but cheap to guard, the same
// reasoning the old bar's own done>total clamp already followed) would
// otherwise overfill past width. Ends with a reset tag so whatever
// pasteProgressText appends after it (the ETA, the current file's own
// name) isn't left drawn in this bar's own last column's colors.
func pasteDualBar(topFrac, fileFrac float64, width int) string {
	topLit := int(clampFrac(topFrac) * float64(width))
	fileLit := int(clampFrac(fileFrac) * float64(width))

	var b strings.Builder
	for i := 0; i < width; i++ {
		fg, bg := pasteDualBarDim, pasteDualBarDim
		if i < topLit {
			fg = pasteDualBarLit
		}
		if i < fileLit {
			bg = pasteDualBarLit
		}
		fmt.Fprintf(&b, "[%s:%s]▀", fg, bg)
	}
	b.WriteString("[-:-]")
	return b.String()
}

// clampFrac clamps f to [0,1] — shared by every fraction this file
// turns into a glyph or a bar column, so a value that briefly strays
// outside that range (a size read mid-write growing past what an
// earlier stat reported, say) can never overfill or index out of
// bounds anywhere that happens.
func clampFrac(f float64) float64 {
	if f < 0 {
		return 0
	}
	if f > 1 {
		return 1
	}
	return f
}

// pasteBytesColumn renders bytesDone/bytesTotal as a single character
// from chordCountdownBlocks' own eight-level glyph set — the same "one
// lone character stands in for a fraction, no color needed" idea the
// chord countdown (see chordIndicatorText) already uses, per the
// user's own explicit request to style this the same way, just filling
// upward (0% is the thinnest sliver, 100% is a full block) instead of
// that one's own draining-downward direction, since this represents
// progress accumulating rather than time running out. Callers check
// bytesTotal > 0 themselves before calling this at all (see
// pasteProgressText and pasteJob.bytesTotal's own doc comment on what
// <= 0 means), so this only ever has to handle an already-known,
// positive total.
func pasteBytesColumn(bytesDone, bytesTotal int64) string {
	frac := clampFrac(float64(bytesDone) / float64(bytesTotal))
	idx := int(frac * float64(len(chordCountdownBlocks)-1))
	return string(chordCountdownBlocks[len(chordCountdownBlocks)-1-idx])
}

// pasteETA estimates a paste job's own remaining time from the average
// throughput observed since it started (bytesDone/elapsed) rather than
// an instantaneous rate sampled between two ticks — inherently
// smoother, since the denominator only ever grows, and needs no state
// of its own beyond the job's own start time (see pasteJob.startedAt),
// already recorded for exactly this. ok is false whenever an estimate
// wouldn't mean anything yet — no time has passed, nothing has copied
// yet, or the total is already reached — so the caller
// (pasteProgressText) simply omits the segment rather than showing a
// division-by-zero result or a stale "0s left" once the job is already
// wrapping up.
func pasteETA(startedAt time.Time, bytesDone, bytesTotal int64) (string, bool) {
	elapsed := time.Since(startedAt)
	if bytesDone <= 0 || elapsed <= 0 || bytesTotal <= bytesDone {
		return "", false
	}
	rate := float64(bytesDone) / elapsed.Seconds()
	remainingSeconds := float64(bytesTotal-bytesDone) / rate
	return formatETA(time.Duration(remainingSeconds * float64(time.Second))), true
}

// formatETA renders d as a compact "~Ns"/"~Mm Ns"/"~Hh Mm" — never more
// than two units, rounded to the nearest whole second. Prefixed with
// "~" throughout: this is always an extrapolation from an average
// rate observed so far, never a guarantee.
func formatETA(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalSeconds := int(d.Round(time.Second).Seconds())
	hours := totalSeconds / 3600
	minutes := (totalSeconds / 60) % 60
	seconds := totalSeconds % 60
	switch {
	case hours > 0:
		return fmt.Sprintf("~%dh %dm left", hours, minutes)
	case minutes > 0:
		return fmt.Sprintf("~%dm %ds left", minutes, seconds)
	default:
		return fmt.Sprintf("~%ds left", seconds)
	}
}

// pasteProgressText renders buildStatusBar's own "a Paste is running"
// segment in full, composed from pasteProgressPrefix/pasteProgressSuffix
// below (see their own doc comments for what each half actually shows)
// — kept as one function for callers (and tests) that just want the
// whole line; buildStatusBar itself calls the two halves separately
// instead, with the "✕" cancel button sandwiched between them (see its
// own doc comment there for why: the suffix's own current-file name
// changes length on every single file, which would otherwise carry the
// button's own column position along with it, making it effectively
// unclickable on anything but the smallest paste — a real, user-reported
// problem, not a hypothetical one).
func pasteProgressText(job *pasteJob, queued int) string {
	prefix := pasteProgressPrefix(job)
	if suffix := pasteProgressSuffix(job, queued); suffix != "" {
		return prefix + " " + suffix
	}
	return prefix
}

// pasteProgressPrefix is pasteProgressText's own stable half: a spinner
// (reusing hashAnimationFrames — the same visual language as every
// other "in progress" indicator this app already has, driven by
// animatePasteProgress's own ticker), "Copying"/"Moving" naming which
// of the two this actually is, how many of the clipboard's own
// top-level items have a final outcome so far, a leading
// byte-percentage column and a dual progress bar once the job's own
// byte total is known (see pasteBytesColumn/pasteDualBar and
// pasteJob.bytesTotal's own doc comment for what "known" means and why
// it isn't known from the very first tick), and an estimated remaining
// duration once that same total makes one possible (see pasteETA).
// "Stable" only relative to pasteProgressSuffix's own current-file name
// — the byte column/ETA's own digits still grow/shrink somewhat as a
// paste progresses, just nowhere near as unpredictably as a filename
// that changes completely, for every single file, throughout the whole
// job.
//
// The N/total count and the dual bar's own top half are per top-level
// clipboard item, not per file: a directory only advances either one
// once, when the whole thing finishes, no matter how many files it
// contains — currentFile (see pasteProgressSuffix) and the bar's own
// bottom half are what actually move during that stretch, updating per
// real file underneath it even while the top half sits still.
func pasteProgressPrefix(job *pasteJob) string {
	verb := "Copying"
	if job.cut {
		verb = "Moving"
	}
	done := job.total - job.remaining
	if done < 0 {
		done = 0
	}
	spinner := hashAnimationFrames[job.animFrame%len(hashAnimationFrames)]

	var b strings.Builder
	fmt.Fprintf(&b, "%s %s %d/%d ", spinner, verb, done, job.total)

	bytesTotal := job.bytesTotal.Load()
	bytesDone := job.bytesBase.Load() + job.currentFileBytes.Load()
	if bytesTotal > 0 {
		b.WriteString(pasteBytesColumn(bytesDone, bytesTotal))
		b.WriteByte(' ')
	}

	itemFrac := 0.0
	if job.total > 0 {
		itemFrac = float64(done) / float64(job.total)
	}
	fileFrac := 0.0
	if size := job.currentFileSize.Load(); size > 0 {
		fileFrac = float64(job.currentFileBytes.Load()) / float64(size)
	}
	b.WriteString(pasteDualBar(itemFrac, fileFrac, pasteProgressBarWidth))

	if bytesTotal > 0 {
		if eta, ok := pasteETA(job.startedAt, bytesDone, bytesTotal); ok {
			b.WriteByte(' ')
			b.WriteString(eta)
		}
	}

	return b.String()
}

// pasteProgressSuffix is pasteProgressText's own volatile half: the
// real file fsCopy/fsMove most recently reported touching (see
// pasteJob.currentFile) — its bare name, not the full path: the path is
// wherever the paste's own destination already says it's going, and a
// long one would crowd out every segment after it — followed by
// queued's own trailing "(+N queued)" once a further Paste is waiting
// behind this one (see startPaste/advancePasteQueue), omitted entirely
// at zero rather than shown as "(+0 queued)": the whole point is to say
// something is waiting, not to always report a count that's usually
// zero. Placed *after* the status bar's own "✕" cancel button rather
// than before it (see pasteProgressText's own doc comment) — this is
// the one part of the whole segment that changes length on every real
// file, for as long as the job runs.
func pasteProgressSuffix(job *pasteJob, queued int) string {
	var b strings.Builder
	if current := job.currentFile.Load(); current != nil && *current != "" {
		b.WriteString(tview.Escape(filepath.Base(*current)))
	}
	if queued > 0 {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "(+%d queued)", queued)
	}
	return b.String()
}

// rsyncProgressText renders buildStatusBar's own backgrounded-rsync
// segment (see rsyncjob.go's own package doc comment) — a spinner-free
// counterpart to pasteProgressText, since rsync's own --info=progress2
// output already supplies a discrete update signal (each parsed line —
// see watchRsyncProgress) instead of needing a separate ticker just to
// look alive between updates the way byte-copy progress does. "starting
// ..." for job.percent's own -1 sentinel (rsync is still connecting or
// building its file list, before its first progress line has arrived
// at all); once a real percentage exists, job.detail carries whatever
// rsync itself already printed after it (rate, elapsed time, and its
// own "(xfr#i, to-chk=j/k)" transfer count) completely verbatim, the
// same "show exactly what the real tool says" principle the dialog's
// own live preview line already follows.
func rsyncProgressText(job *rsyncJob, queued int) string {
	var b strings.Builder
	b.WriteString("rsync ")

	percent := job.percent.Load()
	if percent < 0 {
		b.WriteString("starting… ")
	} else {
		frac := float64(percent) / 100
		fmt.Fprintf(&b, "%d%% ", percent)
		b.WriteString(pasteDualBar(frac, frac, pasteProgressBarWidth))
		b.WriteByte(' ')
		if detail := job.detail.Load(); detail != nil && *detail != "" {
			b.WriteString(*detail)
			b.WriteByte(' ')
		}
	}
	b.WriteString(tview.Escape(job.label))

	if queued > 0 {
		fmt.Fprintf(&b, " (+%d queued)", queued)
	}
	return b.String()
}

// compressProgressText renders buildStatusBar's own backgrounded
// Compress/Extract segment (see compressjob.go's own package doc
// comment) — a spinner (reusing hashAnimationFrames, the same visual
// language pasteProgressText's own uses), since none of zip/tar/gzip/
// bzip2/xz/zstd offer a percentage to show the way rsync's own
// --info=progress2 does, the elapsed time, and the archive's own base
// name.
func compressProgressText(job *compressJob, queued int) string {
	spinner := hashAnimationFrames[job.animFrame%len(hashAnimationFrames)]
	elapsed := time.Since(job.startedAt).Round(time.Second)
	text := fmt.Sprintf("%s %s %s (%s)", spinner, job.verb, tview.Escape(job.label), elapsed)
	if queued > 0 {
		text += fmt.Sprintf(" (+%d queued)", queued)
	}
	return text
}

// mouseStatusText renders buildStatusBar's own "Mouse on"/"Mouse off"
// segment — per a real user report: enabling mouse reporting at all
// (needed for this app's own clicks/drags) hands every mouse event to
// breakthrough instead of the terminal emulator, which breaks that
// terminal's own native text selection/copy for anyone who doesn't
// already know its own override gesture (Shift-drag, on most
// xterm-derived emulators). The "om" chord (see toggleMouseReporting)
// is a plain, memorable way to turn reporting off (and back on) without
// needing to know that gesture at all — this is what lets the status
// bar answer "is it currently on" at a glance, the same way the
// Hide/Unhide button already names what its own next click will do
// rather than leaving the current state to be inferred.
func mouseStatusText(enabled bool) string {
	if enabled {
		return "Mouse on"
	}
	return "Mouse off"
}

// kernelVersionText returns `uname -r`'s own output, trimmed — the same
// "shell out to a real system tool" approach fsops.FetchDiskUsage's own
// df already uses, rather than a syscall wrapper needing per-platform
// struct handling for what's ultimately just one string. Returns "" if
// uname isn't available (e.g. some minimal containers) — the status bar
// just shows one less segment then.
func kernelVersionText() string {
	return unameField("-r")
}

// unameField runs `uname flag` and returns its trimmed output, "" if
// uname itself isn't available — kernelVersionText's own shape,
// generalized once systeminfo.go needed a second field ("-m", the
// machine architecture) from the exact same tool.
func unameField(flag string) string {
	out, err := exec.Command("uname", flag).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// uptimeText and loadAverageText read Linux's /proc/uptime and
// /proc/loadavg directly rather than shelling out to and parsing
// `uptime`'s own output, whose format differs enough between GNU/Linux
// and BSD/macOS (singular/plural "load average(s)", comma- vs.
// space-separated numbers, different time formats — verified by actually
// comparing sample output from both, not guessed) to make reliable
// cross-platform parsing more fragile than it's worth for a status line.
// Both simply return ok=false where /proc/... doesn't exist at all (e.g.
// macOS, most BSDs) — no build tag needed, os.ReadFile's own error
// already tells the two cases apart.
func uptimeText() (string, bool) {
	data, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return "", false
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return "", false
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return "", false
	}
	return "up " + formatUptime(time.Duration(seconds*float64(time.Second))), true
}

// formatUptime renders d as "NdHH:MM" once it's reached a full day, or
// just "HH:MM" before that — the same shape `uptime`'s own "N days,
// HH:MM" takes, just compact enough for a status line already showing
// several other segments.
func formatUptime(d time.Duration) string {
	totalMinutes := int(d.Minutes())
	days := totalMinutes / (24 * 60)
	hours := (totalMinutes / 60) % 24
	minutes := totalMinutes % 60
	if days > 0 {
		return fmt.Sprintf("%dd %02d:%02d", days, hours, minutes)
	}
	return fmt.Sprintf("%02d:%02d", hours, minutes)
}

// loadAverageText renders /proc/loadavg's own 1/5/15-minute figures,
// each individually colored against this machine's own core count
// (runtime.NumCPU) via the same green/orange/red scale
// percentStatusColor uses for a plain percentage — a load of "2.0" is
// idle on 16 cores and badly overloaded on 2, so the raw number alone
// (this bar's previous behavior) told a sysadmin nothing without
// mentally dividing by nproc themselves first. "load" itself is
// wrapped in statusLoadColor throughout, same as every other
// segment's own fixed base color.
func loadAverageText(theme config.ResolvedTheme) (string, bool) {
	numbers, ok := coloredLoadNumbers(theme)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("%s %s", wrapColor(statusLoadColor, "load"), numbers), true
}

// coloredLoadNumbers reads /proc/loadavg's own three figures, each
// individually colored via loadNumberColor against this machine's own
// core count — the shared core of loadAverageText above (which adds
// its own leading "load" label, for the status bar) and System Info's
// own load line (systeminfo.go, which has a "Load:" label of its own
// already — repeating the word there too would just read as "Load:
// load 1.32 ...").
func coloredLoadNumbers(theme config.ResolvedTheme) (string, bool) {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return "", false
	}
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return "", false
	}
	cores := runtime.NumCPU()
	numbers := make([]string, 3)
	for i := 0; i < 3; i++ {
		v, err := strconv.ParseFloat(fields[i], 64)
		if err != nil {
			return "", false
		}
		numbers[i] = wrapColor(loadNumberColor(v, cores, theme), fields[i])
	}
	return strings.Join(numbers, " "), true
}

// loadNumberColor is percentStatusColor's own three-band scale, just
// against a load-average-relative-to-core-count ratio instead of a
// plain percentage: at or above 1 core's worth of load per core is
// treated the same as 90%+ (theme.CriticalText — every core's already
// fully busy), 70% of that as the 80%+ warning band, below that as
// healthy. cores below 1 (shouldn't happen, but division needs a
// floor) is treated as 1.
func loadNumberColor(load float64, cores int, theme config.ResolvedTheme) tcell.Color {
	if cores < 1 {
		cores = 1
	}
	ratio := load / float64(cores)
	switch {
	case ratio >= 1.0:
		return theme.CriticalText
	case ratio >= 0.7:
		return theme.WarningText
	default:
		return theme.EntryExecutable
	}
}

// statusDiskColor/statusInodeColor/statusKernelColor/statusUptimeColor/
// statusLoadColor are each status-bar segment's own distinguishing
// color — the user's own explicit request that every segment stand
// apart from its neighbors at a glance, "in a color of your choosing"
// rather than a configurable one: fixed literals, not new theme roles,
// since nothing here needs to vary by color scheme the way a warning
// or a file-type color does. Chosen to read clearly against this
// app's own dark default panel background while staying visually
// distinct from the semantic green/orange/red scale below (warn/
// critical/healthy), which every one of these segments still layers
// on top of for its own numbers.
var (
	statusDiskColor   = tcell.GetColor("#4da6ff") // a clear blue: storage
	statusInodeColor  = tcell.GetColor("#b285f0") // violet: a related but distinct filesystem stat
	statusKernelColor = tcell.GetColor("#d8c06a") // muted gold: static system info
	statusUptimeColor = tcell.GetColor("#4fd6b5") // teal: time-since-boot
	statusLoadColor   = tcell.GetColor("#7a9cc6") // slate blue: the "load" label itself, its own three numbers colored by the scheme below
)

// yamlColor is .yaml/.yml/.toml's own name color (see entryColor in
// panel.go) — not one of the five status-bar segment colors above:
// those are each already spoken for by a different file-type case
// there (image/PDF/config-tool/text/disk-image), and the user's own
// explicit request was for .yaml/.yml/.toml to read as visually
// distinct from .conf's own statusKernelColor despite sharing its gear
// icon (see internal/fileicons' own extensionIcons doc comment on why
// the icon itself stays shared). A warm terracotta, picked to stay
// clearly apart in hue from every statusXColor above (blue/violet/
// gold/teal/slate-blue) on this app's own dark default panel
// background.
var yamlColor = tcell.GetColor("#e0875f")

// notifyBadgeCount pads unread's own display text to a fixed 3 columns
// — "123" as-is, " 23" right-aligned, " 3 " centered — per the user's
// own explicit choice, so the badge's own width barely shifts as the
// count changes digit count, the same steadiness a real button's fixed
// size already gives every other clickable segment in this app.
// "999+" (see notify.Store's own doc comment on why the real count can
// never actually reach it) is left unpadded — already the widest
// value this can ever show, nothing to align it against.
func notifyBadgeCount(unread int) string {
	if unread > 999 {
		return "999+"
	}
	count := strconv.Itoa(unread)
	switch len(count) {
	case 1:
		return " " + count + " "
	case 2:
		return " " + count
	default:
		return count
	}
}

// notifyBadgeText renders the status bar's own unread-messages badge:
// a plain "Msgs" label — deliberately no glyph of its own (an envelope
// was tried first and reverted: that icon is reserved for
// feature_ideas.txt's own planned "0f. E-Mail-Client-Integration"
// instead, and the two must never be confused for one another) —
// followed by notifyBadgeCount in its own real button chrome
// (theme.ButtonBackground, the same background every clickable key
// highlight in this app already uses — see highlightKey/renderHintKey),
// so the count itself reads as the actual click target, not just
// colored text. theme.MutedTextColor at zero, so it doesn't compete
// for attention with the segments around it when there's nothing to
// see, theme.WarningText once there's at least one unread Message, the
// same "something here wants a look" role WarningText already carries
// everywhere else in this app.
func notifyBadgeText(unread int, theme config.ResolvedTheme) string {
	fg := theme.MutedTextColor
	if unread > 0 {
		fg = theme.WarningText
	}
	return fmt.Sprintf("Msgs [%s:%s]%s[-:-:-]", colorTag(fg), colorTag(theme.ButtonBackground), notifyBadgeCount(unread))
}

// mailBadgeText renders the status bar's own mail-unread badge — a
// plain "Email" label (an earlier draft used an envelope glyph, but
// this app's own status bar has no other glyph-only badge and the
// glyph did not render reliably on every terminal it was checked
// against, so it was dropped in favor of a text label matching
// notifyBadgeText's own "Msgs" shape) plus notifyBadgeCount's own
// fixed-width, button-styled count (reused directly: the padding logic
// is generic, not specific to notify's own Message type), the same
// "button chrome, muted at zero, warning-colored once there's
// something to see" shape notifyBadgeText already establishes, not a
// fresh visual language for what's conceptually the same kind of
// badge.
func mailBadgeText(count int, theme config.ResolvedTheme) string {
	fg := theme.MutedTextColor
	if count > 0 {
		fg = theme.WarningText
	}
	return fmt.Sprintf("Email [%s:%s]%s[-:-:-]", colorTag(fg), colorTag(theme.ButtonBackground), notifyBadgeCount(count))
}

// captureStatusBarMouse routes a click on the notify badge (see
// notifyBadgeSpan) to openMessages — the same InRect-gated, everything-
// else-consumed shape captureButtonBarMouse already establishes, scoped
// to this bar's own single clickable span instead of buttonBar's many.
func (r *Root) captureStatusBarMouse(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
	if !r.statusBar.InRect(event.Position()) {
		return action, event
	}
	if action != tview.MouseLeftClick {
		return tview.MouseConsumed, nil
	}

	x, _ := event.Position()
	rectX, _, _, _ := r.statusBar.GetInnerRect()
	col := x - rectX
	for _, span := range []buttonBarSpan{r.notifyBadgeSpan, r.clipboardClearSpan, r.mailBadgeSpan, r.pasteCancelSpan, r.rsync.CancelSpan, r.compress.CancelSpan, r.archiveDownloadCancelSpan, r.labelScanCancelSpan, r.gitStatusSpan} {
		if span.run != nil && col >= span.startCol && col < span.endCol {
			span.run(r)
			break
		}
	}
	return tview.MouseConsumed, nil
}

// wrapColor renders text in color as a self-contained tview markup
// span — starts with an explicit foreground tag, ends by resetting to
// the widget's own configured text color ("[-]", not a second
// explicit color, so this keeps looking right under every color
// scheme — see Root.applyTheme). Used wherever a whole segment gets
// one fixed color with nothing color-sensitive immediately following
// it in the same breath; coloredPercentIn below is the one case that
// specifically needs to NOT reset to the widget default partway
// through a segment.
func wrapColor(color tcell.Color, text string) string {
	return fmt.Sprintf("[%s]%s[-]", colorTag(color), text)
}

// coloredPercentIn renders "N%" in warnColor, then switches straight
// back to base rather than resetting to the widget's own default
// color the way wrapColor's trailing "[-]" would — base is whatever
// color the rest of that segment (the text on either side of the
// percentage, e.g. diskUsageText's own closing parenthesis) is
// already in, so the percentage is the only part of the segment that
// ever visibly changes color.
func coloredPercentIn(percent int, warnColor, base tcell.Color) string {
	return fmt.Sprintf("[%s]%d%%[%s]", colorTag(warnColor), percent, colorTag(base))
}

// percentStatusColor is the color a usage percentage should stand out
// in: theme.CriticalText at 90% or more, theme.WarningText at 80% or
// more, theme.EntryExecutable (this app's own established "healthy"
// green, the same role a file's executable bit already renders in)
// below that — three explicit bands, per the user's own explicit
// request, rather than the "elevated only" two this used to have.
// Reads its colors from the active theme (see
// config.Theme.WarningText/CriticalText/EntryExecutable's own doc
// comments) rather than hardcoded tcell constants, so a scheme that
// already leans orange, red, or green elsewhere still stays legible
// against this specific warning.
func percentStatusColor(percent int, theme config.ResolvedTheme) tcell.Color {
	switch {
	case percent >= 90:
		return theme.CriticalText
	case percent >= 80:
		return theme.WarningText
	default:
		return theme.EntryExecutable
	}
}

// diskUsageFor is fsops.FetchDiskUsage's own dispatch point: the local
// `df`-based fetcher for a local panel, or the connected Client's own
// DiskUsage (see remotefs.Client's own doc comment — the
// statvfs@openssh.com SFTP extension) for a remote one. Used by both
// the status bar's own Disk/Inodes segment here and System Info's
// identical figures for "/" (see systeminfo.go) — before this, both
// always called fsops.FetchDiskUsage directly regardless of which
// panel was showing, so a remote panel's status bar silently dropped
// the segment entirely (df run locally against a path that only
// exists on the other end always fails) and System Info showed this
// machine's own disk, mislabeled as the remote one.
//
// Local: unchanged, a direct, cheap fsops.FetchDiskUsage call — no
// network, nothing worth caching. Remote: a pure cache read, never
// blocks and never itself starts a fetch — returns whatever
// refreshPanelDiskUsage last cached for panel's own current path
// (ok=false until the first background fetch for it has landed).
// Deliberately never triggers that fetch itself (see
// refreshPanelDiskUsage's own doc comment on why only StartClock's
// ticker is allowed to) — before this split, a remote panel's own
// DiskUsage round trip ran synchronously right here, on the UI
// goroutine, every single time this was called.
func diskUsageFor(panel *Panel) (fsops.DiskUsage, bool) {
	if panel.remote == nil {
		return fsops.FetchDiskUsage(panel.path)
	}
	if panel.diskUsageForPath != panel.path {
		return fsops.DiskUsage{}, false
	}
	return panel.diskUsage, panel.diskUsageOK
}

// diskUsageRefreshInterval is refreshPanelDiskUsage's own cooldown
// between two real remote.DiskUsage round trips for the same path —
// matches the status bar's own pre-existing once-a-second cadence
// (StartClock), just no longer paid for on the UI goroutine.
const diskUsageRefreshInterval = time.Second

// refreshPanelDiskUsage kicks off a background remote.DiskUsage call
// for panel's own current path if one isn't already running and the
// last one that actually landed was at least diskUsageRefreshInterval
// ago. Called only from StartClock's own once-a-second ticker — never
// from diskUsageFor itself, and in particular never from
// refreshStatusBar's own other caller, Panel.onLoad (wired in
// NewRoot): triggering this from there too would mean the very first
// refreshStatusBar a remote connectRemote call makes (before the
// caller has finished setting up its own fake Client in a test, or
// pointed livePath anywhere real) already spawns a real goroutine
// reading that Client concurrently with whatever the caller does
// to it next — confirmed as a genuine, reproducible data race via
// TestRemoteSystemInfoHealthLinesReadsUptimeLoadMemorySwapAndDisk
// before this comment existed. StartClock is deliberately never
// started in tests (see its own doc comment), so keying the only
// trigger point to it means no test ever spawns this goroutine by
// surprise, while production still gets an effectively real-time
// refresh (StartClock's own 1s cadence). Wrapped in safeGo (see its
// own doc comment) like every other background goroutine in this app.
func (r *Root) refreshPanelDiskUsage(panel *Panel) {
	// A real, reported crash without this: called unconditionally from
	// StartClock's own ticker (see its own call site below) regardless
	// of which kind of panel is active — a local panel's own
	// panel.remote is nil, and the background goroutine below used to
	// call remote.DiskUsage on it completely unguarded, a nil pointer
	// dereference on the very first tick after opening breakthrough on
	// nothing but a local directory. diskUsageFor's own local branch
	// (fsops.FetchDiskUsage, a direct local call) needs no fetch at
	// all — there's nothing for this function's own remote-only
	// background refresh to ever do for it.
	if panel.remote == nil || panel.diskUsageFetching || time.Since(panel.diskUsageFetchedAt) < diskUsageRefreshInterval {
		return
	}
	remote := panel.remote
	path := panel.path
	panel.diskUsageFetching = true
	r.safeGo("remote disk usage refresh", nil, func() {
		u, err := remote.DiskUsage(path)
		r.app.QueueUpdateDraw(func() {
			r.applyPanelDiskUsage(panel, remote, path, u, err)
		})
	})
}

// applyPanelDiskUsage is refreshPanelDiskUsage's own apply half, split
// out so a test can call it directly with an already-known result
// instead of draining QueueUpdateDraw (which blocks forever without a
// running Application.Run — see this package's own established
// convention, e.g. applyLogAuditRotatedFile in logaudit.go). Discards
// a stale answer exactly like that same function does: panel may have
// navigated away, reconnected, or disconnected entirely while the
// real I/O was in flight — deliberately leaves diskUsageFetchedAt
// untouched in that case, so whichever path the panel is actually on
// now gets its own refresh right away rather than waiting out this
// now-irrelevant answer's own cooldown.
func (r *Root) applyPanelDiskUsage(panel *Panel, remote remotefs.Client, path string, u fsops.DiskUsage, err error) {
	panel.diskUsageFetching = false
	if panel.remote != remote || panel.path != path {
		return
	}
	panel.diskUsageFetchedAt = time.Now()
	panel.diskUsageForPath = path
	panel.diskUsage = u
	panel.diskUsageOK = err == nil
	r.refreshStatusBar()
	if r.detailsSidebarVisible && r.showingSystemInfo() {
		r.renderDetailsSidebar()
	}
}

// diskUsageText and inodeUsageText render one status-bar segment each,
// its own base color throughout except for the percentage — which
// always stands out via percentStatusColor's three-band scheme, on
// top of whichever base color surrounds it (see coloredPercentIn).
//
// Disk asks "how much room is left" (free/total — the number a
// sysadmin checks before starting something large); Inodes asks "how
// many have I used up" (used/total — inode exhaustion is the failure
// mode that actually matters, and it creeps up from zero, not down
// from the total) — deliberately the opposite direction from each
// other, per the user's own explicit examples, not an inconsistency
// to "fix".
func diskUsageText(u fsops.DiskUsage, theme config.ResolvedTheme) string {
	total := u.UsedBytes + u.AvailBytes
	percent := coloredPercentIn(u.UsePercent, percentStatusColor(u.UsePercent, theme), statusDiskColor)
	label := "Disk"
	if u.Fstype != "" {
		// Uppercased, not a hand-maintained lookup table keyed by fstype
		// name: whatever findmnt reports (cifs, nfs4, ecryptfs, btrfs,
		// ...) already reads fine in caps, the same way the Mounts
		// screen's own Type column already shows it verbatim — and per
		// the user's own explicit example, this is exactly what makes an
		// EncryptFS mounted over an ordinary-looking path visible here
		// too, without this app needing to know ecryptfs exists at all.
		label = strings.ToUpper(u.Fstype)
	}
	return fmt.Sprintf("[%s]%s free %s/%s (%s)[-]", colorTag(statusDiskColor), label, humanSize(u.AvailBytes), humanSize(total), percent)
}

func inodeUsageText(u fsops.DiskUsage, theme config.ResolvedTheme) string {
	total := u.UsedInodes + u.AvailInodes
	percent := coloredPercentIn(u.InodePercent, percentStatusColor(u.InodePercent, theme), statusInodeColor)
	return fmt.Sprintf("[%s]Inodes used %s/%s (%s)[-]", colorTag(statusInodeColor), humanCount(u.UsedInodes), humanCount(total), percent)
}

// humanCount renders n the same way humanSize renders a byte count
// (1024-based grouping, one decimal above the smallest unit) but
// without humanSize's own "B" suffix — appropriate for a plain count
// (inodes) rather than a size in bytes, which "512B" would misleadingly
// suggest this was.
func humanCount(n int64) string {
	const unit = 1024
	if n < unit {
		return strconv.FormatInt(n, 10)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f%c", float64(n)/float64(div), "KMGTPE"[exp])
}

// clockText renders the current date, time, and the local timezone's
// abbreviation (e.g. "CEST", "UTC") — whatever the OS's own timezone
// database reports, via Go's "MST" format verb.
func clockText() string {
	return time.Now().Format("2006-01-02 15:04:05 MST")
}

// buttonBarActionAt returns the buttonBarAction at screen position
// (x, y), if any — the column lookup captureButtonBarMouse itself needs
// to actually run one, factored out so captureOutsideClick can also ask
// "what would a click here do" without running it (see its own
// buttonActionDetails carve-out, letting a Details click through while
// Properties is open instead of treating it as a click outside the
// overlay).
func (r *Root) buttonBarActionAt(x, y int) (buttonBarSpan, bool) {
	if !r.buttonBar.InRect(x, y) {
		return buttonBarSpan{}, false
	}
	rectX, _, _, _ := r.buttonBar.GetInnerRect()
	col := x - rectX
	for _, s := range r.buttonBarSpans {
		if col >= s.startCol && col < s.endCol {
			return s, true
		}
	}
	return buttonBarSpan{}, false
}

// captureButtonBarMouse routes a click on one of the button bar's
// buttons (see buildButtonBar/buttonBarSpan) to its action. A click
// elsewhere on the row (the gaps between buttons, or empty space) just
// does nothing.
//
// InRect is checked before the action-type gate, not folded into the
// same condition — a real, user-reported regression otherwise:
// combining them (as this used to) let a MouseLeftDown that landed
// inside buttonBar's own rect fall through to its default TextView
// MouseHandler unsuppressed (verified directly against tview's own
// textview.go — its MouseLeftDown case unconditionally calls setFocus),
// stealing real keyboard focus onto the button bar itself and leaving
// c/x/v/d and every other plain-key shortcut dead afterward, exactly
// the same class of bug captureColumnHeaderMouse's own doc comment
// describes. Checking InRect first and unconditionally suppressing
// anything that isn't MouseLeftClick — the same shape
// captureHeaderMouse/captureTabStripMouse already use — closes it: a
// button bar click is never anything more than a one-shot trigger, so
// there is nothing for it to hold focus for afterward.
func (r *Root) captureButtonBarMouse(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
	if !r.buttonBar.InRect(event.Position()) {
		return action, event
	}
	if action != tview.MouseLeftClick {
		return tview.MouseConsumed, nil
	}

	x, y := event.Position()
	if span, ok := r.buttonBarActionAt(x, y); ok && span.run != nil {
		// Called directly, unguarded, unlike the keyboard equivalent of
		// most of these (see acceptsPlainKeyCommand): a click is always a
		// deliberate, explicit action on whatever it landed on, with none
		// of the "is something else currently typing" ambiguity a global
		// keystroke has to rule out first.
		span.run(r)
	}
	return tview.MouseConsumed, nil
}

// editCurrentEntry is the Edit button/'e' key's actual action, also
// reused directly as the context menu's own "Edit" item (see NewRoot):
// a right-click already moves the table's cursor to the clicked row
// before the menu opens (see captureMouse's MouseRightClick case), so
// reading it here targets the same entry either way. Runs the
// configured editor (see editorCommand) on whichever entry the table's
// cursor is currently on — the panel's own current directory while it
// sits on ".." (see Panel.CurrentRowPath), the same as any other
// directory row already does; a no-op only for a genuinely empty panel
// (Panel.CurrentRowPath's ok=false).
func (r *Root) editCurrentEntry() {
	if r.panel.inArchiveView() {
		r.showError(errNotSupportedInArchive)
		return
	}
	_, path, ok := r.panel.CurrentRowPath()
	if !ok {
		return
	}
	if remote := r.panel.remote; remote != nil {
		r.editRemoteEntry(remote, path)
		return
	}
	r.runEditor(path, 0)
}

// openCurrentEntryWith is the context menu's own "Open with…" action —
// the same target-selection shape editCurrentEntry already uses (a
// right-click's own cursor move makes CurrentRowPath correct either
// way), but for an arbitrary program typed on the spot instead of the
// one fixed, configured editor. Prompts for it (prefilled with whatever
// was typed last time, see lastOpenWithCommand) rather than offering a
// picker: this app has no dependency on desktop .desktop-file/MIME
// machinery anywhere else, and a typed command is the one thing that
// works identically on every POSIX system this app targets, matching
// Rsync's own "Extra flags" field and Edit's own $VISUAL/$EDITOR
// invocation.
//
// Reuses runCommandOnFileAndReload/openRemoteEntryWithCommand — the
// exact same local-vs-remote dispatch, and the exact same
// download/run/upload-if-changed mechanics for a remote file, Edit
// already established. A GUI program blocks this app until it's closed
// the same way a terminal editor does (app.Suspend hands the real
// terminal to whatever command runs); appending "&" to the typed
// command backgrounds it instead, exactly as it would at a real shell
// prompt — there is no separate "run detached" mode to reason about on
// top of that.
func (r *Root) openCurrentEntryWith() {
	if r.panel.inArchiveView() {
		r.showError(errNotSupportedInArchive)
		return
	}
	_, path, ok := r.panel.CurrentRowPath()
	if !ok {
		return
	}

	r.openPrompt("Open with:", r.lastOpenWithCommand, func(command string) {
		command = strings.TrimSpace(command)
		if command == "" {
			return
		}
		r.lastOpenWithCommand = command
		// Self-adapting, the same "whatever gets used becomes the new
		// sticky default" shape Duplicate's own settings already have —
		// see settings.go's own doc comment on open_with_command: this is
		// what makes the prefill above survive a restart, not just the
		// rest of one session.
		r.settings.OpenWithCommand = command
		r.persistSetting("open_with_command", command)

		if remote := r.panel.remote; remote != nil {
			r.openRemoteEntryWithCommand(remote, path, command)
			return
		}
		r.runCommandOnFileAndReload(command, path, 0)
	})
}

// renameCurrentEntry is the "r" key's actual action — the
// keyboard/status-bar equivalent of the context menu's "Rename" (see
// Root.openRename, which is also where the archive-view refusal now
// lives — see its own doc comment — rather than duplicated here too),
// targeting whichever entry the table's cursor is currently on instead
// of a right-clicked one.
func (r *Root) renameCurrentEntry() {
	row, path, ok := r.panel.CurrentRowPath()
	if !ok {
		return
	}
	r.target = path
	r.targetRow = row
	r.openRename()
}

// renameRow is the click-pause-click rename gesture's own action (see
// Panel.onRenameGesture/handleNameClick) — renameCurrentEntry's own
// shape, for a row given directly rather than read from the panel's
// current cursor, since the gesture already knows exactly which row it
// fired on. Excludes ".." (rowRef.checkable is false for it) the same
// way CurrentRowPath already does for the keyboard path — not a real
// rename target either way.
func (r *Root) renameRow(row int) {
	ref, ok := r.panel.rowRef(row)
	if !ok || !ref.checkable {
		return
	}
	r.target = ref.path
	r.targetRow = row
	r.openRename()
}

// acceptsGlobalShortcut reports whether one of this group's Shortcut
// methods (EditShortcut/ToggleHiddenShortcut/OptionsShortcut/
// SearchShortcut/PurgeShortcut) should act right now: no overlay is
// open, and the bash command line doesn't have keyboard focus. Of the
// five, only PurgeShortcut (Ctrl+Delete — see its own doc comment) is
// still wired up in cmd/breakthrough today; Edit, ToggleHidden, Search,
// and (most recently) Options all moved to the primary keyboard layer
// instead ('e'/'.'/'f', and the "o" chord's own "oo" — see keymap.go),
// which need no guard of their own (acceptsPlainKeyCommand already
// covers the same ground more precisely — see RenameShortcut's own doc
// comment for another Shortcut method in exactly that boat already).
// Their own Shortcut wrappers are kept anyway, not deleted, as the same
// exported-building-block shape RenameShortcut already established.
//
// Unlike RequestQuit/RequestCancel (Ctrl+Q/Ctrl+C), which are meant to
// work from literally anywhere, this group operates on "the currently
// selected file", the hidden-files display, or opens an overlay of its
// own — actions that only make sense while the panel itself is what's
// focused, or (Options, Search) that would otherwise layer confusingly
// on top of whatever's already open. Critically, this also keeps them
// out of the bash line's way: tview's TextArea already implements
// several readline-style keybindings of its own (Ctrl+A/Home,
// Ctrl+E/End, Ctrl+B/PgUp, Ctrl+F/PgDn) — a global, Application-level
// capture (see cmd/breakthrough) would otherwise reach and consume the
// keystroke before bashLine's own InputCapture or TextArea's own
// default handling ever saw it, silently defeating both that and the
// muscle memory this line is explicitly meant to feel like bash — hence
// checking this first and no-op'ing instead.
//
// !r.viewingShells is the second line of defense against the same bug
// class ui.TerminalReservedKey exists to fix at its one real call site
// (cmd/breakthrough's own SetInputCapture, which already falls through
// before ever reaching a Shortcut method that checks this): a Terminal
// view is neither an overlay (activePage stays "") nor bashLine, so
// without this, Delete reaching a live Terminal still opened the Trash
// confirm instead — a real, reported bug — for any caller that reaches
// a Shortcut method some other way than that one switch.
func (r *Root) acceptsGlobalShortcut() bool {
	return r.activePage == "" && !r.bashLine.HasFocus() && !r.viewingShells
}

// acceptsGlobalShortcutEvenInATerminal is acceptsGlobalShortcut minus
// its own !viewingShells exclusion just above — OpenTerminalSwitcherShortcut's
// own gate (terminalswitcher.go), the one caller that must keep firing
// from inside an open Terminal: reaching the switcher from there is
// exactly what Alt+T's own "regardless of focus" promise means (see
// its own doc comment), not a case this file's usual "a Terminal view
// isn't a real overlay or bashLine, so it needs its own exclusion"
// reasoning applies to.
func (r *Root) acceptsGlobalShortcutEvenInATerminal() bool {
	return r.activePage == "" && !r.bashLine.HasFocus()
}

// AcceptsGlobalShortcut is acceptsGlobalShortcut, exported for
// cmd/breakthrough: Entf/Ctrl+Delete (see TrashShortcut/PurgeShortcut in
// trash.go) and Ctrl+T (see TabSwitcherShortcut in tabs.go) need to
// decide, before even calling their own Shortcut method, whether to
// consume the key at all — unlike Ctrl+Q/Ctrl+C, which always return nil
// regardless, each of these collides with a real, explicit feature of
// this same codebase: bashLine's own captureBashLineKey binds Ctrl+P to
// command-history recall, for instance, one reason Properties moved off
// Ctrl+P entirely onto the plain-letter layer's own 'i' instead of
// joining this group. Consuming one of them unconditionally at the
// Application level would silently break that native behavior every
// time the bash line has focus, not just fail to fire the intended
// action — so cmd/breakthrough falls through to bashLine's own handling
// (returns the event, not nil) whenever this reports false, rather than
// swallowing it either way.
func (r *Root) AcceptsGlobalShortcut() bool {
	return r.acceptsGlobalShortcut()
}

// BashLineHasFocus is acceptsGlobalShortcut's own bashLine.HasFocus()
// half, exported on its own for cmd/breakthrough's Ctrl+T case: unlike
// every AcceptsGlobalShortcut-gated shortcut above, walking to the next
// tab while the switcher itself is already the open overlay (see
// TabSwitcherShortcut's own doc comment) must NOT also require
// activePage == "" — the switcher being open is exactly the state it
// needs to keep working in, which AcceptsGlobalShortcut's coarser,
// combined check would otherwise block outright. Still needs to fall
// through instead of consuming the key while bashLine has focus, same
// as everything else in this file, which is the one piece of
// acceptsGlobalShortcut this still needs on its own.
func (r *Root) BashLineHasFocus() bool {
	return r.bashLine.HasFocus()
}

// EditShortcut, ToggleHiddenShortcut, OptionsShortcut, RenameShortcut,
// and SearchShortcut are acceptsGlobalShortcut's own remaining group —
// none of which cmd/breakthrough calls any more (see acceptsGlobalShortcut's
// own doc comment on where each one's real keyboard path lives instead).
// Kept rather than deleted as exported building blocks regardless, the
// shape RenameShortcut — the first to end up in this position — already
// established, for whatever future caller wants the guarded form.
// LookShortcut and PurgeShortcut (Remove) are the same shape, defined
// alongside the rest of Look/Trash in viewer.go/trash.go instead of
// here (PurgeShortcut is the one exception still actually wired up —
// see its own doc comment).
func (r *Root) EditShortcut() {
	if r.acceptsGlobalShortcut() {
		r.editCurrentEntry()
	}
}

func (r *Root) RenameShortcut() {
	if r.acceptsGlobalShortcut() {
		r.renameCurrentEntry()
	}
}

func (r *Root) ToggleHiddenShortcut() {
	if r.acceptsGlobalShortcut() {
		r.toggleHidden()
	}
}

func (r *Root) OptionsShortcut() {
	if r.acceptsGlobalShortcut() {
		r.openOptions()
	}
}

func (r *Root) SearchShortcut() {
	if r.acceptsGlobalShortcut() {
		r.openSearch()
	}
}

// editorCommand returns the editor to run for Edit — $VISUAL first (the
// POSIX convention for a screen-oriented editor, which is exactly this
// context: a full-screen program taking over the whole terminal), then
// $EDITOR, then Debian/Ubuntu's own select-editor(1) preference (see
// selectedEditor — a real system-level "which editor should command-line
// tools use" mechanism, unrelated to any particular tool, not this
// project's own convention), then "vi" as a last resort (POSIX-
// guaranteed to exist). This is select-editor(1)'s own documented
// precedence exactly: "Die Variable SELECTED_EDITOR wird durch die
// Umgebungsvariablen VISUAL und EDITOR außer Kraft gesetzt" (verified
// against the installed man page, not guessed).
func editorCommand() string {
	if v := os.Getenv("VISUAL"); v != "" {
		return v
	}
	if e := os.Getenv("EDITOR"); e != "" {
		return e
	}
	if s := selectedEditor(); s != "" {
		return s
	}
	return "vi"
}

// selectedEditor reads ~/.selected_editor — select-editor(1)'s own
// preference file (part of Debian/Ubuntu's sensible-utils package,
// installed independently of any particular editor or file manager;
// crontab -e and many other tools already honor it the same way this
// does) — and returns its SELECTED_EDITOR value, or "" if the file
// doesn't exist, can't be read, or doesn't contain a recognizable
// assignment. select-editor's own real, observed output (see its own
// source, and a live example file) is exactly:
//
//	# Generated by /usr/bin/select-editor
//	SELECTED_EDITOR="/usr/bin/vim.basic"
//
// This mechanism is Debian/Ubuntu-specific — simply absent on macOS and
// FreeBSD, which this app also targets — so a missing file is never an
// error, the same as an unset environment variable.
func selectedEditor() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(home, ".selected_editor"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), "SELECTED_EDITOR=")
		if !ok {
			continue
		}
		return strings.Trim(rest, `"`)
	}
	return ""
}

// runEditor suspends the TUI and runs editorCommand on path, at line if
// it's > 0 — the configured-editor special case of the more general
// runCommandOnFileAndReload, which "Open with…" (see
// openCurrentEntryWith) also goes through for an arbitrary typed
// command instead.
func (r *Root) runEditor(path string, line int) {
	r.runCommandOnFileAndReload(editorCommand(), path, line)
}

// runCommandOnFileAndReload runs command on path (see runCommandOnFile
// for the actual subprocess mechanics), then reloads the current
// directory — runEditor's own shape, generalized so "Open with…" can
// share it for a typed command instead of always the configured editor.
//
// Skips its own usual post-run reload if search results are currently
// showing (see Panel.searchMode): r.panel.path stays whatever real
// directory was current before the search that produced them ran (see
// Panel.showSearchResults' own doc comment), completely unrelated to
// path here, so reloading it would be both useless (refreshing a
// directory the file isn't even in) and would silently discard the
// results themselves (Panel.load always exits search mode — see its
// own doc comment) the moment the command exits — the opposite of the
// "stay in the results, jump straight back in for the next match" flow
// this exists for. Acting on a real row still refreshes the real
// directory afterward, unchanged.
func (r *Root) runCommandOnFileAndReload(command, path string, line int) {
	if err := r.runCommandOnFile(command, path, line); err != nil {
		r.activity.Logger.Error(activitylog.CategoryShell, fmt.Sprintf("run %s on %s: %v", command, path, err))
		r.showError(fmt.Errorf("run %s on %s: %w", command, path, err))
		return
	}
	r.activity.Logger.Action(activitylog.CategoryShell, fmt.Sprintf("ran %s on %s", command, path))
	if r.panel.searchMode {
		return
	}
	r.showError(r.panel.load(r.panel.path))
}

// runCommandOnFile is runEditor/"Open with…"'s own shared subprocess
// mechanics: suspends the TUI (see runShellCommand's own doc comment
// for why) and runs command against path, at line if it's > 0 (see
// Panel.activateRow's own searchMode branch — a content-search match's
// own line number, 0 for every other caller). Run through the shell
// (via "$@", not a literal exec argument) rather than exec'd directly:
// command can legitimately be more than one word (e.g. "emacsclient
// -t", or a typed "Open with…" command carrying its own flags), and
// only the shell can be trusted to split that the way the user intended
// while still passing each of its own remaining arguments through
// exactly as given, spaces and all — the same "hand it to a real shell,
// don't re-parse shell syntax by hand" principle Rsync's own "Extra
// flags" field already follows.
//
// A line is passed as a leading "+N" argument, vi/vim/nvim/nano/
// emacs' own shared convention for "open already positioned at line
// N" — the overwhelming majority of terminal $EDITOR values in this
// app's own POSIX-focused audience already understand it; there's no
// attempt at a per-editor lookup table for anything fancier (e.g. VS
// Code's own "-g file:N") — a command that doesn't recognize "+N" is no
// worse off than not jumping to a line at all, just a leading argument
// it happens to ignore or, at worst, visibly complain about once,
// on-screen, exactly where the user would see and understand why. Only
// ever non-zero for the configured editor today — "Open with…" always
// passes 0.
func (r *Root) runCommandOnFile(command, path string, line int) error {
	var runErr error
	r.suspend(func() {
		script := command + ` "$@"`
		args := []string{"-c", script, "sh"}
		if line > 0 {
			args = append(args, fmt.Sprintf("+%d", line))
		}
		args = append(args, path)
		cmd := exec.Command(userShell(), args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		runErr = cmd.Run()
	})
	return runErr
}

// editRemoteEntry is editCurrentEntry's own remote-panel half — the
// configured-editor special case of the more general
// openRemoteEntryWithCommand, which "Open with…" also goes through for
// an arbitrary typed command instead.
func (r *Root) editRemoteEntry(remote remotefs.Client, remotePath string) {
	r.openRemoteEntryWithCommand(remote, remotePath, editorCommand())
}

// openRemoteEntryWithCommand stages remotePath into a local temp file
// (see downloadRemoteToTemp — the same staging openRemoteLook already
// uses for Look), runs command against that local copy exactly like
// runCommandOnFile already does for a real local file, and uploads the
// result back over the connection only if command actually changed it.
// This is what makes "Open with…" (see openCurrentEntryWith) work for a
// remote file exactly the same way Edit already does: download, run
// the chosen program against the local copy, upload back only if it
// changed — never a special remote-only code path for either.
//
// "Changed" is decided by the temp file's own mtime and size before vs.
// after command ran, not by re-reading and hashing both copies: an
// editor that rewrites a file unchanged still updates its own mtime on
// save (even vim's :wq does, with no edits made at all), the same
// signal a real sync tool already keys off — and it costs one os.Stat
// each time rather than a second full read of a file that might be
// large. Nothing is ever uploaded, and the remote copy is never
// touched at all, if command made no change or exited with an error.
func (r *Root) openRemoteEntryWithCommand(remote remotefs.Client, remotePath, command string) {
	localPath, cleanup, err := downloadRemoteToTemp(remote, remotePath)
	if err != nil {
		r.showError(fmt.Errorf("open %s: %w", remotePath, err))
		return
	}

	before, err := os.Stat(localPath)
	if err != nil {
		cleanup()
		r.showError(fmt.Errorf("open %s: %w", remotePath, err))
		return
	}

	runErr := r.runCommandOnFile(command, localPath, 0)
	if runErr != nil {
		r.activity.Logger.Error(activitylog.CategoryShell, fmt.Sprintf("run %s on %s: %v", command, remotePath, runErr))
		runErr = fmt.Errorf("open %s: %w", remotePath, runErr)
	} else {
		r.activity.Logger.Action(activitylog.CategoryShell, fmt.Sprintf("ran %s on %s", command, remotePath))
	}

	r.showError(r.completeRemoteEdit(remote, remotePath, localPath, before, cleanup, runErr))
}

// completeRemoteEdit is what happens after the program has exited: upload
// the staged copy if it changed (never after runErr, the program's own
// failure), then remove it. Except when something failed and that copy
// holds changes: it is then the only place the user's work still exists —
// a failed upload may even have cut the remote file short — so it stays,
// and the returned error says where.
func (r *Root) completeRemoteEdit(remote remotefs.Client, remotePath, localPath string, before os.FileInfo, cleanup func(), runErr error) error {
	after, err := os.Stat(localPath)
	changed := err == nil && fileChanged(before, after)

	if runErr != nil {
		err = runErr
	} else if err == nil {
		err = r.finishRemoteEdit(remote, remotePath, localPath, before)
	}
	if err != nil && changed {
		return fmt.Errorf("%w\nYour edited copy is kept at %s", err, localPath)
	}
	cleanup()
	if err != nil || !changed {
		return err
	}
	return r.panel.load(r.panel.path)
}

// fileChanged is finishRemoteEdit's own mtime/size compare — see
// openRemoteEntryWithCommand's doc comment for why not a hash.
func fileChanged(before, after os.FileInfo) bool {
	return !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size()
}

// finishRemoteEdit is editRemoteEntry's own upload-if-changed decision
// — split out from it so a test can drive the "did the editor actually
// change anything" compare directly against a real temp file it
// controls, without needing runEditorProcess's own app.Suspend (a
// deliberate no-op outside a real, already-Run() terminal session —
// see tview's own Application.Suspend, which bails out before ever
// invoking its callback when a.screen is still nil) to have done
// anything at all.
func (r *Root) finishRemoteEdit(remote remotefs.Client, remotePath, localPath string, before os.FileInfo) error {
	after, err := os.Stat(localPath)
	if err != nil {
		return err
	}
	if !fileChanged(before, after) {
		return nil // the editor made no change — nothing to upload, remote copy untouched
	}

	if err := copyTransferFile(transferSide{}, transferSide{client: remote}, localPath, remotePath); err != nil {
		r.activity.Logger.Error(activitylog.CategoryRemote, fmt.Sprintf("upload changes to %s: %v", remotePath, err))
		return fmt.Errorf("uploading changes back to %s: %w", remotePath, err)
	}
	r.activity.Logger.Action(activitylog.CategoryRemote, fmt.Sprintf("uploaded changes to %s", remotePath))
	return nil
}

// StartClock begins refreshing the status bar's clock display once a
// second, via a background goroutine and Application.QueueUpdateDraw.
// Deliberately not started automatically by NewRoot: many tests
// construct a Root directly without ever calling Application.Run, and
// QueueUpdateDraw blocks forever if nothing's actually running the event
// loop to drain it — cmd/breakthrough calls this itself, once, right
// before Run. Returns a function that stops the ticker.
//
// Wrapped in safeGo (see its own doc comment) like every other
// background goroutine in this app: a panic in this one specifically
// would just stop the clock ticking (no "in progress" state of its own
// to reset — onPanic is nil), not the whole process.
func (r *Root) StartClock() (stop func()) {
	ticker := time.NewTicker(time.Second)
	done := make(chan struct{})
	r.safeGo("status clock", nil, func() {
		for {
			select {
			case <-ticker.C:
				r.app.QueueUpdateDraw(func() {
					// refreshPanelDiskUsage only ever starts a remote
					// panel's own background fetch here — see its own
					// doc comment for why no other call site is
					// allowed to. Its result lands later, through its
					// own separate QueueUpdateDraw call, which is what
					// actually repaints the Disk/Inodes segment once
					// the real round trip finishes — this tick's own
					// refreshStatusBar call right after still paints
					// everything else (clock, uptime, load, ...) on
					// time regardless.
					r.refreshPanelDiskUsage(r.panel)
					r.refreshStatusBar()
					// System Info (see systeminfo.go) shows the same
					// kind of live figures (uptime, load, memory, ...)
					// the status bar itself does — same ticker, same
					// reasoning, so it never sits there showing a
					// minute-old load average while Details stays open
					// at "/".
					if r.detailsSidebarVisible && r.showingSystemInfo() {
						r.renderDetailsSidebar()
					}
					r.refreshActivePanelHeaderGlow()
				})
			case <-done:
				ticker.Stop()
				return
			}
		}
	})
	return func() { close(done) }
}

// refreshActivePanelHeaderGlow re-renders the active panel's own
// header text so the "@" button's breathing glow (see
// connectionGlowColor) actually advances while sitting idle in a
// remote-connected directory, not just on the next real navigation —
// called from StartClock's own once-a-second ticker. A no-op for a
// local panel: there's no animation running to advance, so no reason
// to force a redraw a plain, unconnected header never needs.
func (r *Root) refreshActivePanelHeaderGlow() {
	p := r.panel
	if p == nil {
		return
	}
	if p.remote != nil {
		if p.searchMode {
			// setSearchStatus rebuilds the breadcrumb half of the
			// combined text via buildHeaderSpans itself, the same as
			// the plain branch below — reusing it here rather than
			// duplicating that call keeps the two paths from ever
			// drifting apart.
			p.setSearchStatus(p.searchStatusText)
		} else {
			text, spans := buildHeaderSpans(p.path, p.theme, true, p.fileIcons)
			p.header.SetText(text)
			p.headerSpans = spans
		}
	}
	// The filter-menu button's own "Nx" glow (see renderFilterMenuBtn)
	// needs the exact same once-a-second nudge to keep advancing while
	// sitting idle with a filter active, for the same reason the "@"
	// button above does — independent of it, since a panel can have both
	// a remote connection and an active filter at once. This also covers
	// filterMatchesNothing now: that state pulses too (see
	// renderFilterMenuBtn's own doc comment), not just the "genuinely
	// narrowing the listing" case.
	if p.activeFilterCount() > 0 {
		p.renderFilterMenuBtn()
	}
}
