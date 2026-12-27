package ui

import (
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

const errorPage = "error"

// errorAutoHideDelay is how long a "transient" notice (see
// showTransientError) stays up before disappearing on its own.
const errorAutoHideDelay = 3 * time.Second

// errorViewMaxWidth caps how wide an error overlay grows before its text
// starts wrapping instead. Filesystem errors embed full paths, which are
// easily wider than the terminal and read badly as one long line.
const errorViewMaxWidth = 60

// newErrorView creates the overlay used to report failures the user
// needs to know about — a rename that was refused, a directory that
// can't be read. Escape, Enter, Tab, and Backtab all dismiss it
// (TextView.SetDoneFunc fires for all four), as does a click outside or
// Ctrl+C (see Root.RequestCancel).
func (r *Root) newErrorView() *tview.TextView {
	v := tview.NewTextView()
	v.SetBorderPadding(0, 0, 1, 1)
	v.SetDoneFunc(func(tcell.Key) { r.hideOverlay() })
	return v
}

// showError displays err in a centered overlay, sized against the whole
// screen — clampToScreen, not clampToPanel: an error is "genuinely meant
// to sit in the middle of the whole terminal" (see clampToScreen's own
// doc comment), the same as Help/Options/BatchRename, not an overlay
// anchored to the active panel. Using the panel's own rect here was a
// real, reported bug with two visible symptoms: in split view, a wide
// error was squeezed into (and shoved to one edge of) whichever pane
// happened to be active instead of reading as centered on the whole
// screen; and a startup notice shown before Root's first real Draw
// pass — the panel's own rect still tview.Box's uninitialized 15x10
// default at that point, since nothing has laid it out yet — landed
// wrapped to a handful of columns in the terminal's top-left corner.
// Root's own rect (see clampToScreen) is already correct that early,
// because it's set explicitly once by NewRoot from the real terminal
// size, not left for a parent Flex layout's own Draw to fill in.
//
// It is the single place errors surface in the UI: Panel reports its
// own failures through the callback Root installs (see Panel.onError),
// and Root's own actions call this directly. A nil error is ignored, so
// callers can pass a result straight through without checking first.
func (r *Root) showError(err error) {
	if !r.layoutErrorView(err) {
		return
	}
	r.showOverlay(errorPage, r.errorView)
	r.errorGeneration++
}

// showBackgroundError is showError for a failure the user didn't just
// cause: something running in the background went wrong while a dialog may
// be open. It appears on top of that dialog instead of closing it —
// typed text would be lost, and a paste waiting in its conflict dialog
// would be left without an answer.
func (r *Root) showBackgroundError(err error) {
	if !r.layoutErrorView(err) {
		return
	}
	r.pushOverlay(errorPage, r.errorView, nil)
	r.errorGeneration++
}

// layoutErrorView sets errorView's own text and rect from err — the
// shared body showError and showTransientErrorOverOverlay both need
// before deciding, each its own way, how to actually display it
// (showOverlay replacing whatever's open vs. pushOverlay layering on
// top of it). Reports false for a nil err, same as showError's own
// former early return, so both callers can still just forward it.
func (r *Root) layoutErrorView(err error) bool {
	if err == nil {
		return false
	}

	text := strings.Join(wrapText(err.Error(), r.errorWidth()), "\n")
	r.errorView.SetText(text)

	width, height := textSize(text)
	_, _, screenWidth, screenHeight := r.GetRect() // Root fills the whole screen
	x, y, width, height := r.clampToScreen((screenWidth-width)/2, (screenHeight-height)/2, width, height)

	r.errorView.SetRect(x, y, width, height)
	return true
}

// showTransientError is showError, plus an automatic dismiss after
// errorAutoHideDelay — for a notice that's genuinely minor and would
// otherwise sit blocking the workflow until explicitly dismissed for
// no real reason (see resolveChord's own "not a command" case, this
// function's first caller: a mistyped chord is common, forgettable,
// and reading it takes a moment, not a deliberate stop). Every
// existing way to dismiss an error early — Escape, a click outside,
// Ctrl+C (RequestCancel) — keeps working exactly as it does for an
// ordinary showError; this only adds a ceiling on how long it can sit
// there unattended.
//
// errorGeneration guards against a real, if unlikely, race: dismissing
// this notice early and then triggering a second, unrelated showError
// before this one's own timer fires must never have the timer close
// that second, still-relevant notice just because it also happens to
// be showing on errorPage — comparing the generation showError itself
// bumped on open is what tells the two apart.
func (r *Root) showTransientError(err error) {
	if err == nil {
		return
	}
	r.showError(err)
	generation := r.errorGeneration
	time.AfterFunc(errorAutoHideDelay, func() {
		r.app.QueueUpdateDraw(func() { r.autoHideError(generation) })
	})
}

// showTransientErrorOverOverlay is showTransientError, except it
// layers the notice on top of whatever's already open (pushOverlay)
// instead of replacing it (showOverlay, which closeAllOverlays first —
// see showOverlay's own doc comment). resolveChord's own fallback for
// an unrecognized second key (see keymap.go) is the one caller that
// needs this specifically: a chord started from inside a full-screen
// catalog (Log Audit, Git Breach, ...) on a key that only means
// something there (see startConsigliereChord in consigliere.go) must
// still be able to report "not a command" without that notice itself
// closing the very screen the chord was pressed from — a real,
// reported bug (showOverlay's own closeAllOverlays silently discarding
// that screen's own overlayFrame, not just hiding it, so dismissing
// the notice afterwards left the panel showing instead of restoring
// it). Every other showTransientError caller is unaffected: this is a
// new, separate entry point, not a change to the existing one.
func (r *Root) showTransientErrorOverOverlay(err error) {
	if !r.layoutErrorView(err) {
		return
	}
	r.pushOverlay(errorPage, r.errorView, nil)
	r.errorGeneration++

	generation := r.errorGeneration
	time.AfterFunc(errorAutoHideDelay, func() {
		r.app.QueueUpdateDraw(func() { r.autoHideError(generation) })
	})
}

// autoHideError is showTransientError's own timer callback, split out
// so a test can call it directly instead of waiting on a real
// errorAutoHideDelay — see showTransientError's own doc comment for
// why generation is checked before hiding anything.
func (r *Root) autoHideError(generation int) {
	if r.activePage == errorPage && r.errorGeneration == generation {
		r.hideOverlay()
	}
}

// errorWidth returns the column width error text is wrapped to: the
// configured maximum, or less if the whole screen itself is narrower —
// the whole screen, not just the active panel (see showError's own doc
// comment for why: a split view's own narrower single pane must never
// needlessly squeeze a message that's centered on the whole terminal
// anyway).
func (r *Root) errorWidth() int {
	width := errorViewMaxWidth

	// Leave room for the overlay's own 1-column padding on each side.
	if _, _, screenWidth, _ := r.GetRect(); screenWidth > 2 && width > screenWidth-2 {
		width = screenWidth - 2
	}
	if width < 1 {
		width = 1
	}
	return width
}

// wrapText breaks text into lines of at most width columns, preferring to
// break at spaces. A single word longer than the whole line — a long path
// in an error message, typically — is hard-split rather than allowed to
// overflow. Widths are counted in runes, so a multi-byte character is
// never cut in half.
func wrapText(text string, width int) []string {
	if width < 1 {
		width = 1
	}

	var lines []string
	for _, paragraph := range strings.Split(text, "\n") {
		line := ""
		flush := func() {
			// Hard-split anything still too long for one line.
			for len([]rune(line)) > width {
				runes := []rune(line)
				lines = append(lines, string(runes[:width]))
				line = string(runes[width:])
			}
		}

		for _, word := range strings.Fields(paragraph) {
			switch {
			case line == "":
				line = word
			case len([]rune(line))+1+len([]rune(word)) <= width:
				line += " " + word
			default:
				flush()
				lines = append(lines, line)
				line = word
			}
		}

		flush()
		lines = append(lines, line)
	}

	return lines
}
