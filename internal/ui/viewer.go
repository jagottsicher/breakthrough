package ui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/remotefs"
	"github.com/jagottsicher/breakthrough/internal/viewer"
)

const viewerPage = "viewer"

// viewerMinWidth/Height are viewerSize's own floor — a tiny terminal
// still gets these numbers rather than something narrower still, the
// same floor helpSize uses, for the same reason (see its own doc
// comment).
const viewerMinWidth, viewerMinHeight = 60, 20

// newViewerView builds the Look overlay's built-in pager: a single,
// scrollable, read-only TextView — deliberately the same shape as
// newHelpView (see its own doc comment for why no span-tracking is
// needed here either). Escape/Enter/Tab/Backtab all dismiss it
// (TextView.SetDoneFunc fires for all four), as does a click outside or
// Ctrl+C.
//
// SetDynamicColors is on — that's what carries both the syntax colors
// (see syntax.go/renderSyntax) and the truncation footer's own muted
// color — which means the file's own raw content must be escaped before
// it's ever set as this view's text: an ordinary source file or log line
// containing a literal "[" (Go's "[]byte", a log line's "[ERROR]", ...)
// would otherwise be misparsed as one of tview's own style tags instead
// of shown as-is (renderSyntax escapes each token as it goes — see its
// own doc comment, and help.go's on the same mechanism).
//
// SetInputCapture adds one thing TextView doesn't already do on its
// own: while viewing a PDF page (r.viewerPDFPath != "" — see
// captureViewerKey), PageUp/PageDown turn the page instead of
// scrolling. Harmless to leave wired unconditionally: every other
// Kind (and TextView's own cursor/Home/End keys, even for a PDF) still
// falls straight through to TextView's own default handling, unchanged.
func (r *Root) newViewerView() *tview.TextView {
	v := tview.NewTextView()
	v.SetDynamicColors(true)
	v.SetWrap(true)
	v.SetBorderPadding(0, 0, 1, 1)
	v.SetDoneFunc(func(tcell.Key) { r.hideOverlay() })
	v.SetInputCapture(r.captureViewerKey)
	return v
}

// captureViewerKey intercepts PageUp/PageDown to turn a PDF's own page
// instead of letting TextView scroll — a rendered PDF page is already
// scaled to fit entirely within the overlay (see ScaleForTerminal), so
// there's nothing to scroll within one anyway; repurposing the keys
// this way costs nothing a PDF page actually needed — and 'g'/'t' to
// force graphic/text view for the current page (see setPDFViewMode):
// per the user's own explicit report, a text-heavy PDF rendered as a
// raster image downsamples into illegible half-block mush at any
// realistic terminal size, so which tier renders needs to be a choice
// the user can make, not just whatever viewer.PDFViewAuto happened to
// pick. Every other key, and all four of these themselves whenever
// r.viewerPDFPath is "" (not currently viewing a PDF at all — see
// showBuiltinLook's own reset at the top of every call), passes
// straight through unchanged — a plain text file's own content is
// real content, not something 'g'/'t' should ever intercept.
func (r *Root) captureViewerKey(event *tcell.EventKey) *tcell.EventKey {
	if r.viewerPDFPath == "" {
		return event
	}
	switch event.Key() {
	case tcell.KeyPgDn:
		r.turnPDFPage(1)
		return nil
	case tcell.KeyPgUp:
		r.turnPDFPage(-1)
		return nil
	case tcell.KeyRune:
		switch event.Rune() {
		case 'g', 'G':
			r.setPDFViewMode(viewer.PDFViewGraphic)
			return nil
		case 't', 'T':
			r.setPDFViewMode(viewer.PDFViewText)
			return nil
		}
	}
	return event
}

// viewerSize is Look's own full screen, not the 90%/80% share Help
// gets: full width so SetWrap's own line-wrapping never breaks a real
// line any narrower than the terminal itself already forces, full
// height so the fewest possible lines are ever scrolled out of view at
// once. viewerMinWidth/Height only matter on a terminal already smaller
// than them — GetRect never returns less than the real terminal size,
// so this is a floor for the pathological case, not a ceiling on an
// ordinary one.
func (r *Root) viewerSize() (width, height int) {
	_, _, screenWidth, screenHeight := r.GetRect()
	width, height = screenWidth, screenHeight
	if width < viewerMinWidth {
		width = viewerMinWidth
	}
	if height < viewerMinHeight {
		height = viewerMinHeight
	}
	return width, height
}

// openLook is the Look button/context-menu entry/"l" key's actual action
// — read-only, unlike Edit (see runEditor): it never lets the file be
// modified, and (in its default "builtin" path — see
// config.Settings.Pager) works without $VISUAL/$EDITOR being set to
// anything at all. Looks at the panel's own current directory while the
// cursor sits on ".." (see Panel.CurrentRowPath), the same as editCurrentEntry;
// a no-op only for a genuinely empty panel.
func (r *Root) openLook() {
	_, path, ok := r.panel.CurrentRowPath()
	if !ok {
		return
	}

	if path == easterEggSentinelPath {
		r.openEasterEgg()
		return
	}

	if remote := r.panel.remote; remote != nil {
		r.openRemoteLook(remote, path)
		return
	}
	if viewer.LooksLikeVideoPath(path) {
		r.playVideoFullscreen(path)
		return
	}
	if viewer.LooksLikeBareCompressedPath(path) {
		r.openDecompressedLook(path)
		return
	}
	if r.settings.Pager == "external" {
		r.runExternalPager(path)
		return
	}
	r.showBuiltinLook(path)
}

// openDecompressedLook is openLook's own bare-.gz/.xz half (see
// viewer.LooksLikeBareCompressedPath/DecompressForLook) — decompresses
// path into a local temp file and hands that off to whichever of the
// two ordinary, unmodified local Look paths is configured, exactly the
// same shape openRemoteLook already uses for a remote file (see its
// own doc comment on the temp file's lifetime, including the PDF
// exception), just with viewer.DecompressForLook standing in for
// downloadRemoteToTemp. Per the user's own explicit request: this is
// what makes Look on a rotated, gzip/xz-compressed log (syslog.1.gz,
// kern.log.4.gz, ...) behave exactly like Look on the same file before
// it was ever compressed — content Load still can't show (a real
// binary inside the .gz, say) reaches Look's own ordinary "no viewer
// for this file type" response from there, same as any other file.
func (r *Root) openDecompressedLook(path string) {
	tmpPath, cleanup, err := viewer.DecompressForLook(path, viewer.DefaultPreviewLimit)
	if err != nil {
		r.showError(fmt.Errorf("look %s: %w", path, err))
		return
	}

	if r.settings.Pager == "external" {
		defer cleanup()
		r.runExternalPager(tmpPath)
		return
	}

	opened := r.showBuiltinLook(tmpPath)
	if !opened || r.viewerPDFPath != tmpPath {
		cleanup()
		return
	}
	r.viewerLookTempFile = tmpPath
}

// openRemoteLook is openLook's own remote-panel half: stages
// remotePath into a local temp file (see downloadRemoteToTemp) and
// hands that off to whichever of the two ordinary, unmodified local
// Look paths is configured — external pager or the builtin viewer —
// exactly as if it had always been a real local file.
//
// The download itself runs in the background (see safeGo) — before
// this, it ran synchronously right here, on the UI goroutine, blocking
// the whole app for however long the transfer took, with nothing shown
// until it finished. showRemoteLookPlaceholder opens the Look overlay
// immediately instead, with a "Downloading…" notice standing in for
// real content, the same "paint what you have, fill in behind" shape
// Log Holepunch's own progressive load established — here there's
// nothing real to paint yet, so the placeholder is the whole of what
// "what you have" means. applyRemoteLookDownload (its own apply half,
// called from the background goroutine's QueueUpdateDraw callback)
// fills the overlay in once the real content lands, exactly the way
// showBuiltinLook already would have for a local file.
func (r *Root) openRemoteLook(remote remotefs.Client, remotePath string) {
	r.viewerLookDownloadPath = remotePath
	r.showRemoteLookPlaceholder(remotePath)
	r.safeGo("remote look download", nil, func() {
		localPath, cleanup, err := downloadRemoteToTemp(remote, remotePath)
		r.app.QueueUpdateDraw(func() {
			r.applyRemoteLookDownload(remotePath, localPath, cleanup, err)
		})
	})
}

// showRemoteLookPlaceholder opens the Look overlay with a transient
// "Downloading…" notice instead of real content — openRemoteLook's own
// immediate half (see its own doc comment), mirroring just enough of
// showBuiltinLook's own end (reset, centeredOnScreen/clampToScreen,
// pushOverlay) to make a real, on-screen overlay rather than leaving
// the app looking like nothing happened at all while the download
// runs. pushOverlay itself is a no-op if the viewer is already the
// topmost overlay (see its own doc comment) — harmless if Look was
// already open on a previous file when this one was requested.
func (r *Root) showRemoteLookPlaceholder(remotePath string) {
	r.viewerPDFPath = ""
	r.viewerPDFMode = viewer.PDFViewAuto
	r.cleanupViewerLookTempFile()

	r.viewerView.SetText(fmt.Sprintf(" Downloading %s…", path.Base(remotePath)))
	r.viewerView.ScrollToBeginning()

	width, height := r.viewerSize()
	x, y := r.centeredOnScreen(width, height)
	x, y, width, height = r.clampToScreen(x, y, width, height)
	r.viewerLayout.SetRect(x, y, width, height)
	r.pushOverlay(viewerPage, r.viewerLayout, nil)
}

// applyRemoteLookDownload is openRemoteLook's own apply half, split out
// so a test can call it directly with an already-known result instead
// of draining QueueUpdateDraw (which blocks forever without a running
// Application.Run — see this package's own established convention,
// e.g. applyLogAuditRotatedFile in logaudit.go). Discards a stale
// result exactly like that same function does: Look may have been
// opened again, on this file or a different one, while this download
// was still in flight (see viewerLookDownloadPath's own doc comment).
//
// Once past that check, this is exactly openRemoteLook's own former
// body once the download itself had landed: video/external pager never
// touch the overlay at all (the placeholder closes first), otherwise
// showBuiltinLook fills the still-open placeholder in with the real
// content — same temp-file lifetime rules as before (immediate cleanup
// except for a builtin PDF Look, kept until the overlay actually
// closes).
func (r *Root) applyRemoteLookDownload(remotePath, localPath string, cleanup func(), err error) {
	if remotePath != r.viewerLookDownloadPath {
		if cleanup != nil {
			cleanup()
		}
		return
	}

	if err != nil {
		r.hideOverlay()
		r.showError(fmt.Errorf("look %s: %w", remotePath, err))
		return
	}

	if viewer.LooksLikeVideoPath(localPath) { // keeps remotePath's own extension, and can be looked into
		r.hideOverlay()
		defer cleanup()
		r.playVideoFullscreen(localPath)
		return
	}
	if r.settings.Pager == "external" {
		r.hideOverlay()
		defer cleanup()
		r.runExternalPager(localPath)
		return
	}

	opened := r.showBuiltinLook(localPath)
	if !opened || r.viewerPDFPath != localPath {
		cleanup()
		return
	}
	r.viewerLookTempFile = localPath
}

// lookCurrentEntry is openLook under the name the context menu's own
// "Look" item and the status bar's Look button call it by — kept as a
// distinct, addressable method for the same reason editCurrentEntry is:
// a right-click already moves the table's cursor to the clicked row
// before the menu opens, so openLook's own CurrentRowPath read targets
// the same entry either way.
func (r *Root) lookCurrentEntry() {
	r.openLook()
}

// showBuiltinLook is openLook's default path: reads path through
// viewer.Load (see internal/viewer — a bounded, in-process read, no
// external tool involved) and shows the result in r.viewerView. A file
// viewer.Load can't even open (permission denied, path vanished between
// the row being drawn and Look being triggered) is reported via
// showError instead of ever reaching the overlay — the same "decline
// clearly rather than render garbage" approach the rest of this app
// takes for a filesystem operation that can't proceed. Content Load
// read but couldn't turn into anything showable goes through
// showUnsupportedLook instead (see its own doc comment) — sometimes
// still the overlay, sometimes still a plain showError, depending on
// what's actually known about the file.
//
// Reports whether the overlay actually opened — false on every early
// return below, true only once pushOverlay has actually run. Read by
// openRemoteLook to decide whether path's own temp file (if this call
// came from there) is safe to remove immediately, since a failed Look
// never leaves anything on screen still referencing it.
func (r *Root) showBuiltinLook(path string) bool {
	// Reset unconditionally, before Load even runs: whatever Kind this
	// turns out to be, it isn't "still showing the previous Look's own
	// PDF" — see captureViewerKey's own doc comment on why a stale,
	// un-reset path here would misroute PageUp/PageDown/'g'/'t' on the
	// very next, unrelated file opened afterward. viewerPDFMode resets
	// alongside it: a 'g'/'t' choice made on one PDF never carries over
	// to the next one opened — each PDF starts back at
	// viewer.PDFViewAuto. cleanupViewerLookTempFile alongside both:
	// a remote PDF's own staged temp file (see openRemoteLook) is just
	// as stale as viewerPDFPath itself the moment a new Look — remote
	// or local — starts, whether or not the previous overlay was ever
	// actually closed first.
	r.viewerPDFPath = ""
	r.viewerPDFMode = viewer.PDFViewAuto
	r.cleanupViewerLookTempFile()

	result, err := viewer.Load(path, viewer.DefaultPreviewLimit)
	if err != nil {
		r.showError(fmt.Errorf("look %s: %w", path, err))
		return false
	}

	// Inner width/height account for newViewerView's own 1-column left/
	// right border padding (0 top/bottom) plus viewerLayout's own
	// 1-column scrollbar (see root.go/viewerLayout) — computed once, up
	// front, since both the image path (ScaleForTerminal) and the
	// unsupported-image-message path (centeredMessage) need the real
	// drawable area, not the overlay's own outer rect.
	width, height := r.viewerSize()
	innerWidth, innerHeight := r.viewerInnerWidth(width), height

	switch result.Kind {
	case viewer.KindPDF:
		if !r.showPDFPage(path, 1, innerWidth, innerHeight) {
			return false // showPDFPage already reported it via showError
		}

	case viewer.KindText:
		// A .csv/.tsv/.tab file gets rendered as an aligned table instead
		// of syntax-colored raw text (see viewer.FormatCSVTable) — a
		// table's own comma/tab-separated content is real content, not
		// source code, so nothing here runs it through a language lexer
		// at all; tview.Escape alone is enough, the same escaping
		// centeredMessage's own doc comment already explains the need
		// for. Falls through to the ordinary syntax-highlighted path
		// below if FormatCSVTable itself fails (a file merely *named*
		// .csv that isn't actually delimited data at all) rather than
		// showing an error for what's still perfectly readable as plain
		// text.
		var text string
		var tableRendered bool
		if delim, ok := viewer.CSVDelimiterFor(path); ok {
			if table, err := viewer.FormatCSVTable(result.Content, delim); err == nil {
				text, tableRendered = tview.Escape(table), true
			}
		}
		if !tableRendered {
			// Syntax coloring happens here rather than in internal/viewer:
			// that package deliberately stays tview-free (see its own doc
			// comment), classifying content into TokenKinds without
			// knowing anything about how they're painted. renderSyntax
			// does the escaping every token needs — see its own doc
			// comment on why this can't just escape result.Content
			// wholesale any more.
			text = renderSyntax(viewer.Highlight(path, result.Content), paletteFor(r.theme.AccentBackground))
		}
		if result.Truncated {
			text += fmt.Sprintf("\n\n[%s]— showing only the first part of this file (larger than Look's own preview limit) — use Tail -f to follow it live instead[-]", colorTag(r.theme.MutedTextColor))
		}
		r.viewerView.SetText(text)

	case viewer.KindImage:
		// internal/viewer stays tview-free the same way it does for
		// text (see above) — ScaleForTerminal only ever hands back
		// pixels, renderImageHalfBlocks (syntax.go's own neighbor,
		// image.go) is what knows how to turn those into tview markup,
		// centered within the same innerWidth×innerHeight box it was
		// scaled to fit inside.
		scaled := viewer.ScaleForTerminal(result.Image, innerWidth, innerHeight)
		r.viewerView.SetText(renderImageHalfBlocks(scaled, innerWidth, innerHeight))

	default: // viewer.KindUnsupported
		if !r.showUnsupportedLook(path, result, innerWidth, innerHeight) {
			return false // showUnsupportedLook already reported it via showError
		}
	}
	r.viewerView.ScrollToBeginning()

	x, y := r.centeredOnScreen(width, height)
	x, y, width, height = r.clampToScreen(x, y, width, height)
	r.viewerLayout.SetRect(x, y, width, height)

	// pushOverlay, not showOverlay: per the user's own explicit request,
	// "l" now also works while Properties is open (see the "l" key's own
	// alsoOverProperties flag in keymap.go and acceptsPropertiesAwareKey),
	// and Properties may have unsaved edits in progress — showOverlay's
	// own closeAllOverlays would have discarded it outright the same way
	// it always has for every other overlay, exactly the silent data loss
	// this app's own confirmation dialogs elsewhere go out of their way to
	// prevent. Stacking on top instead (the same shape openHelp already
	// uses over anything) leaves Properties intact underneath; Escape
	// returns to it exactly as it was.
	r.pushOverlay(viewerPage, r.viewerLayout, nil)
	return true
}

// viewerInnerWidth is the real drawable column count inside the Look
// overlay for outerWidth — its own 1-column left/right border padding
// (see newViewerView) plus viewerLayout's own 1-column scrollbar (see
// root.go/viewerLayout), not outerWidth itself. Shared by
// showBuiltinLook, turnPDFPage and setPDFViewMode so none of the three
// drifts from the others.
func (r *Root) viewerInnerWidth(outerWidth int) int {
	return outerWidth - 1 - 2
}

// showUnsupportedLook decides how to report content Load read but
// couldn't turn into anything showable. Content unmistakably shaped
// like an image — either Load itself recognized it as one but
// couldn't finish (result.Reason: a real decode failure, or one too
// large for viewer.ImagePreviewLimit), or its own extension is on
// probablyImageExtensions (a format this package has no decoder for at
// all, but is still unambiguously an image, not some other kind of
// binary — see its own doc comment) — sets r.viewerView to a centered
// message naming an external tool that could show it instead (see
// imageToolRecommendation), so Look still opens, per the user's own
// explicit request, rather than just an error over whatever was on
// screen before. Reports true so showBuiltinLook continues on to size
// and open the overlay.
//
// Everything else (a file this package has no reason at all to think
// is an image — a compiled binary, an unrecognized archive, ...) has
// no actionable tool to recommend, so this falls back to the plain
// "no built-in viewer" showError instead, unchanged from Phase 1, and
// reports false so showBuiltinLook returns without opening the
// overlay over it.
func (r *Root) showUnsupportedLook(path string, result viewer.Result, innerWidth, innerHeight int) bool {
	message := result.Reason
	if message == "" && !looksLikeImagePath(path) {
		r.showError(fmt.Errorf("%s: no built-in viewer yet for this file type — try configuring pager = external (see README), or check back in a later release", filepath.Base(path)))
		return false
	}
	if message != "" {
		message += ".\n\n" + imageToolRecommendation()
	} else {
		message = imageToolRecommendation()
	}
	r.viewerView.SetText(centeredMessage(message, innerWidth, innerHeight))
	return true
}

// probablyImageExtensions names file extensions Look recognizes as
// "this is almost certainly an image, even though nothing this
// package's own decoders can actually read" (see viewer.go's own
// registered formats) — used only to decide whether an unsupported
// file gets showUnsupportedLook's more specific, actionable
// recommendation instead of the plain "no built-in viewer" message.
// SVG is deliberately absent: it's plain XML text, which Look's own
// KindText path already shows perfectly honestly (the markup itself,
// not a picture) — nothing to apologize for or recommend a workaround
// to.
var probablyImageExtensions = []string{".heic", ".heif", ".avif", ".ico", ".psd", ".cr2", ".nef", ".raw", ".dng"}

// looksLikeImagePath reports whether path's own extension is on
// probablyImageExtensions, case-insensitively — the same convention
// internal/search's own classifyArchive uses for extension checks.
func looksLikeImagePath(path string) bool {
	lower := strings.ToLower(path)
	for _, ext := range probablyImageExtensions {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// showPDFPage looks up path's own total page count (see
// viewer.PDFPageCount) and renders page — the shared setup behind
// showBuiltinLook's own first open of a PDF: unlike every other Kind,
// a PDF needs r.viewerPDFPage/PageCount set before renderPDFPageContent
// even runs, since PageUp/PageDown (see turnPDFPage) need that state to
// already exist afterward. Reports false (having already called
// showError) if the page count itself can't even be determined — see
// viewer.PDFPageCount's own doc comment on when that happens; nothing
// else here has a page to render at all in that case.
func (r *Root) showPDFPage(path string, page, innerWidth, innerHeight int) bool {
	count, err := viewer.PDFPageCount(path)
	if err != nil {
		r.showError(fmt.Errorf("look %s: %w", path, err))
		return false
	}
	r.viewerPDFPath = path
	r.viewerPDFPage = page
	r.viewerPDFPageCount = count
	r.renderPDFPageContent(innerWidth, innerHeight)
	return true
}

// renderPDFPageContent sets r.viewerView's own text for
// r.viewerPDFPath's r.viewerPDFPage under r.viewerPDFMode, within an
// innerWidth×innerHeight box — the shared body behind showPDFPage's
// own initial open, turnPDFPage's page turns, and setPDFViewMode's own
// mode switches, so none of the three needs its own separate copy of
// this rendering logic. The bottom row is always reserved for a
// "Page N of M (g: graphic, t: text)" footer (pdfFooterHeight), muted
// the same way the text-truncation footer already is elsewhere in this
// file — page count and the mode keys are both genuinely useful
// context a lone rendered page or extracted page of text has no other
// way to convey, and are shown regardless of Kind/mode so they're
// always there to discover.
//
// viewer.LoadPDFPage's own three possible Kinds map onto the exact
// same rendering this func's caller already has for a real, standalone
// image or text file (see showBuiltinLook) — a rendered PDF page is
// just a PNG from here on, and extracted PDF text is just text.
// viewer.PDFTextFallbackNotice is shown alongside a KindText result
// only under viewer.PDFViewAuto specifically: there, and only there,
// KindText means the pdftoppm tier was tried and failed (see
// LoadPDFPage's own doc comment) — an explicit PDFViewText choice
// already knows it asked for text, so repeating "install poppler-utils"
// at someone who deliberately chose text would just be noise.
func (r *Root) renderPDFPageContent(innerWidth, innerHeight int) {
	const pdfFooterHeight = 1
	contentHeight := innerHeight - pdfFooterHeight
	if contentHeight < 1 {
		contentHeight = 1
	}

	result, err := viewer.LoadPDFPage(r.viewerPDFPath, r.viewerPDFPage, r.viewerPDFMode)
	var content string
	switch {
	case err != nil:
		content = centeredMessage(fmt.Sprintf("look %s (page %d): %v", filepath.Base(r.viewerPDFPath), r.viewerPDFPage, err), innerWidth, contentHeight)
	case result.Kind == viewer.KindImage:
		scaled := viewer.ScaleForTerminal(result.Image, innerWidth, contentHeight)
		content = renderImageHalfBlocks(scaled, innerWidth, contentHeight)
	case result.Kind == viewer.KindText:
		content = tview.Escape(result.Content)
		if r.viewerPDFMode == viewer.PDFViewAuto {
			content += fmt.Sprintf("\n\n[%s]— %s[-]", colorTag(r.theme.MutedTextColor), viewer.PDFTextFallbackNotice)
		}
	default: // viewer.KindUnsupported
		message := result.Reason
		if message == "" {
			message = "couldn't render or extract text from this PDF page"
		}
		content = centeredMessage(message, innerWidth, contentHeight)
	}

	footer := fmt.Sprintf("[%s]Page %d of %d   (g: graphic, t: text)[-]", colorTag(r.theme.PlaceholderText), r.viewerPDFPage, r.viewerPDFPageCount)
	r.viewerView.SetText(content + "\n" + footer)
	r.viewerView.ScrollToBeginning()
}

// turnPDFPage is PageUp/PageDown's own action while viewing a PDF (see
// captureViewerKey) — delta is +1/-1. A no-op at either end of the
// document (page 1 with delta -1, the last page with delta +1) rather
// than wrapping around: PageDown past the last page silently doing
// nothing reads as "you're done", not as a bug, the same way it would
// in a real document viewer.
//
// Deliberately doesn't touch r.viewerView's own SetRect or the overlay
// stack at all — Look is already open and focused; only the content
// changes, the same box it was already sized to.
func (r *Root) turnPDFPage(delta int) {
	next := r.viewerPDFPage + delta
	if next < 1 || next > r.viewerPDFPageCount {
		return
	}
	r.viewerPDFPage = next

	width, height := r.viewerSize()
	r.renderPDFPageContent(r.viewerInnerWidth(width), height)
}

// setPDFViewMode is 'g'/'t”s own action while viewing a PDF (see
// captureViewerKey) — re-renders the current page under mode. Setting
// the same mode it's already in is harmless: renderPDFPageContent
// re-runs viewer.LoadPDFPage regardless, so pressing 'g' twice in a
// row just re-renders the same page the same way, not a bug to guard
// against.
func (r *Root) setPDFViewMode(mode viewer.PDFViewMode) {
	r.viewerPDFMode = mode

	width, height := r.viewerSize()
	r.renderPDFPageContent(r.viewerInnerWidth(width), height)
}

// LookShortcut used to be Ctrl+L's global action — nothing in
// cmd/breakthrough calls it any more. Look's own real keyboard path is
// the plain-letter layer's "l" (see plainCommands in keymap.go, calling
// lookCurrentEntry), which needs no such guard of its own
// (acceptsPlainKeyCommand already covers the same ground more precisely,
// and the "l" key's own alsoOverProperties flag additionally reaches it
// while Properties is open — see acceptsPropertiesAwareKey). Kept rather than
// deleted as an exported building block, the same shape bottombar.go's
// RenameShortcut/EditShortcut/etc. already have for exactly this reason.
func (r *Root) LookShortcut() {
	if r.acceptsGlobalShortcut() {
		r.openLook()
	}
}

// batBinary returns "bat" or "batcat", whichever is actually on $PATH —
// "" if neither is. bat's own binary is named "batcat" on Debian/Ubuntu
// specifically, renamed there to avoid a clash with an unrelated,
// pre-existing "bat" package — the same class of platform-specific
// naming quirk editorCommand's own selectedEditor already documents for
// select-editor(1).
func batBinary() string {
	for _, name := range []string{"bat", "batcat"} {
		if _, err := exec.LookPath(name); err == nil {
			return name
		}
	}
	return ""
}

// externalPagerCommand returns the shell command Look runs when
// config.Settings.Pager is "external" (see runExternalPager) instead of
// the built-in overlay: bat/batcat first (see batBinary — its own
// internal pager, plus syntax highlighting), then $PAGER, then "less",
// falling back to "more" only if even less can't be found — less and
// more are both POSIX-guaranteed to exist on every platform this app
// targets, so this always resolves to something runnable, the same
// guarantee editorCommand's own final "vi" fallback gives Edit.
func externalPagerCommand() string {
	if bin := batBinary(); bin != "" {
		return bin + " --paging=always"
	}
	if p := os.Getenv("PAGER"); p != "" {
		return p
	}
	if _, err := exec.LookPath("less"); err == nil {
		return "less"
	}
	return "more"
}

// runExternalPager suspends the TUI (see runShellCommand's own doc
// comment for why) and runs externalPagerCommand on path — the same
// "run through the shell via a trailing '\"$@\"'" approach runEditor
// uses for $VISUAL/$EDITOR, and for the same reason: externalPagerCommand
// can legitimately be more than one word (e.g. a $PAGER of "less -R"),
// and only the shell can be trusted to split that as intended while
// still passing path through exactly as given.
func (r *Root) runExternalPager(path string) {
	var runErr error
	r.suspend(func() {
		script := externalPagerCommand() + ` "$@"`
		cmd := exec.Command(userShell(), "-c", script, "sh", path)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		runErr = cmd.Run()
	})
	if runErr != nil {
		r.showError(fmt.Errorf("look %s: %w", path, runErr))
	}
}

// playVideoFullscreen is openLook's own video branch (see
// viewer.LooksLikeVideoPath) — suspends the TUI and hands the real
// terminal to mpv, the same Suspend-based "give an external program
// the real terminal" mechanism runExternalPager/runTailFollow/runEditor
// already use, rather than anything this app's own built-in Look pager
// tries to render itself.
//
// --vo=gpu,tct is mpv's own video-output priority list — a documented
// mpv feature: a comma-separated --vo value is tried left to right
// until one actually works — not a fixed single choice: gpu first for
// a real local X11/Wayland session (full quality, its own window),
// falling back automatically to tct — mpv's own true-color *terminal*
// renderer, no window system needed at all — over SSH/tmux/screen,
// exactly this app's own primary audience (see this project's own
// documented focus on admin work over SSH/tmux/screen). --fullscreen
// only affects the windowed (gpu) case; tct already fills the whole
// terminal on its own and simply ignores it.
func (r *Root) playVideoFullscreen(path string) {
	if _, err := exec.LookPath("mpv"); err != nil {
		r.showError(fmt.Errorf("look %s: no built-in video preview — install mpv to play video files (%s)", filepath.Base(path), packageManagerInstallHint("mpv")))
		return
	}
	var runErr error
	r.suspend(func() {
		cmd := exec.Command("mpv", "--vo=gpu,tct", "--fullscreen", path)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		runErr = cmd.Run()
	})
	if runErr == nil {
		return
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) && exitErr.ExitCode() == -1 {
		return // stopped by a signal (Ctrl+C) — the expected way out, not a failure
	}
	r.showError(fmt.Errorf("look %s: %w", path, runErr))
}

// tailCurrentEntry is the context menu's "Tail -f" item — see
// runTailFollow.
func (r *Root) tailCurrentEntry() {
	_, path, ok := r.panel.CurrentRowPath()
	if !ok {
		return
	}
	r.runTailFollow(path)
}

// runTailFollow suspends the TUI and runs "tail -f" on path, live-
// following whatever's appended to it from here on — the same
// suspend-and-hand-over-the-real-terminal approach runShellCommand uses,
// so tail's own output streams straight to the screen exactly like it
// would in a real shell. Ctrl+C (SIGINT) is the expected, ordinary way
// to stop watching and return to breakthrough — that reports back as a
// non-zero exit from a killing signal, not a real failure worth
// surfacing as an error.
//
// Deliberately a separate action from Look/openLook (which reads a
// bounded snapshot up front — see viewer.ReadPreview) rather than
// something Look itself does automatically: only a log genuinely being
// appended to right now benefits from following it live, and suspending
// the whole TUI to babysit "tail -f" isn't something every Look should
// default to.
func (r *Root) runTailFollow(path string) {
	var runErr error
	r.suspend(func() {
		cmd := exec.Command("tail", "-f", path)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		runErr = cmd.Run()
	})
	if runErr == nil {
		return
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) && exitErr.ExitCode() == -1 {
		return // stopped by a signal (Ctrl+C) — the expected way out, not a failure
	}
	r.showError(fmt.Errorf("tail -f %s: %w", path, runErr))
}
