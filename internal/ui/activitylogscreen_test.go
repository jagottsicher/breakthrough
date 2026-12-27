package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/activitylog"
)

// activityLogFixture is three entries spanning both categories and
// every level this file's own tests need — Time strictly increasing so
// "newest first" (see readActivityLogEntries) has something real to
// pin against.
func activityLogFixture() []activitylog.Entry {
	base := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	return []activitylog.Entry{
		{Time: base, Level: activitylog.LevelActions, Category: activitylog.CategoryFileOps, Message: "copied a.txt to b.txt"},
		{Time: base.Add(time.Hour), Level: activitylog.LevelErrors, Category: activitylog.CategoryRsync, Message: "rsync failed: connection refused"},
		{Time: base.Add(2 * time.Hour), Level: activitylog.LevelActions, Category: activitylog.CategoryPermissions, Message: "chmod 644 report.pdf"},
	}
}

// TestFilterActivityLogEntriesKeyword pins the "full-text over the
// message" contract from feature_ideas.txt: a case-insensitive
// substring match against Message alone, nothing else.
func TestFilterActivityLogEntriesKeyword(t *testing.T) {
	entries := activityLogFixture()

	got := filterActivityLogEntries(entries, "RSYNC", "", time.Now())
	if len(got) != 1 || got[0].Message != "rsync failed: connection refused" {
		t.Errorf("filterActivityLogEntries(keyword=RSYNC) = %+v, want just the rsync entry", got)
	}

	if got := filterActivityLogEntries(entries, "", "", time.Now()); len(got) != len(entries) {
		t.Errorf("filterActivityLogEntries(keyword=\"\") = %d entries, want all %d", len(got), len(entries))
	}
}

// TestFilterActivityLogEntriesTimeRange pins that the time field reuses
// filterexpr.ParseMtime's own grammar verbatim — "after <moment>" here,
// the same expression the panel's own Modified-time filter already
// accepts.
func TestFilterActivityLogEntriesTimeRange(t *testing.T) {
	entries := activityLogFixture()
	now := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)

	got := filterActivityLogEntries(entries, "", "after 2026-09-01T13:00:00Z", now)
	if len(got) != 1 || got[0].Message != "chmod 644 report.pdf" {
		t.Errorf("filterActivityLogEntries(after 13:00) = %+v, want just the last (2026-09-01T14:00Z) entry", got)
	}
}

// TestFilterActivityLogEntriesInvalidTimeExprIsIgnored mirrors
// filterByMtime's own graceful-degradation contract (see panel.go): a
// time expression that fails to parse simply isn't applied, rather than
// this screen showing an error state a bare keyword filter never has to.
func TestFilterActivityLogEntriesInvalidTimeExprIsIgnored(t *testing.T) {
	entries := activityLogFixture()
	got := filterActivityLogEntries(entries, "", "not a real expression", time.Now())
	if len(got) != len(entries) {
		t.Errorf("filterActivityLogEntries with an unparseable time expr = %d entries, want all %d (filter ignored)", len(got), len(entries))
	}
}

// TestFilterActivityLogEntriesCombinesBothFilters pins that keyword and
// time apply together (AND, not OR) — an entry has to satisfy both once
// both fields hold something.
func TestFilterActivityLogEntriesCombinesBothFilters(t *testing.T) {
	entries := activityLogFixture()
	now := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)

	got := filterActivityLogEntries(entries, "chmod", "after 2026-09-01T13:00:00Z", now)
	if len(got) != 1 {
		t.Fatalf("combined filter = %d entries, want exactly 1", len(got))
	}

	got = filterActivityLogEntries(entries, "copied", "after 2026-09-01T13:00:00Z", now)
	if len(got) != 0 {
		t.Errorf("combined filter (keyword matches an entry the time filter excludes) = %d entries, want 0", len(got))
	}
}

// writeActivityLogLines writes raw, pre-formatted lines straight into
// the real, isolated log file (see isolateActivityLogPaths) — simpler
// than going through a real Logger/Writer when the test only cares
// about what readActivityLogEntries makes of already-written lines.
func writeActivityLogLines(t *testing.T, systemDir string, entries ...activitylog.Entry) {
	t.Helper()
	if err := os.MkdirAll(systemDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	var b []byte
	for _, e := range entries {
		b = append(b, e.Format()...)
	}
	if err := os.WriteFile(filepath.Join(systemDir, "breakthrough.log"), b, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

// TestReadActivityLogEntriesNewestFirst pins the deliberate reversal:
// written oldest-line-first (how the real Writer appends), read back
// newest-first (see readActivityLogEntries's own doc comment on why).
func TestReadActivityLogEntriesNewestFirst(t *testing.T) {
	systemDir := isolateActivityLogPaths(t)
	fixture := activityLogFixture()
	writeActivityLogLines(t, systemDir, fixture...)

	got, err := readActivityLogEntries()
	if err != nil {
		t.Fatalf("readActivityLogEntries: %v", err)
	}
	if len(got) != len(fixture) {
		t.Fatalf("got %d entries, want %d", len(got), len(fixture))
	}
	for i, e := range got {
		want := fixture[len(fixture)-1-i]
		if !e.Time.Equal(want.Time) || e.Message != want.Message {
			t.Errorf("entry %d = %+v, want %+v (newest first)", i, e, want)
		}
	}
}

// TestReadActivityLogEntriesMissingFileIsNotAnError pins that a log
// that simply doesn't exist yet (logging just enabled, or never used)
// reads as an empty result, not a failure — see the function's own doc
// comment.
func TestReadActivityLogEntriesMissingFileIsNotAnError(t *testing.T) {
	isolateActivityLogPaths(t)

	got, err := readActivityLogEntries()
	if err != nil {
		t.Errorf("readActivityLogEntries on a missing file: err = %v, want nil", err)
	}
	if len(got) != 0 {
		t.Errorf("readActivityLogEntries on a missing file = %d entries, want 0", len(got))
	}
}

// TestOpenActivityLogPopulatesTableFromRealFile is the end-to-end smoke
// test: a real log file, opened through openActivityLog, ends up
// rendered in the real table — not just readActivityLogEntries/
// filterActivityLogEntries individually.
func TestOpenActivityLogPopulatesTableFromRealFile(t *testing.T) {
	systemDir := isolateActivityLogPaths(t)
	writeActivityLogLines(t, systemDir, activityLogFixture()...)

	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.openActivityLog()

	if r.activePage != activityLogPage {
		t.Fatalf("activePage = %q, want the Activity Log screen", r.activePage)
	}
	// Header row (0) + 3 entries.
	if got, want := r.activity.Table.GetRowCount(), 4; got != want {
		t.Fatalf("table has %d rows, want %d (header + 3 entries)", got, want)
	}
	// Newest first (see readActivityLogEntries): row 1 is the fixture's
	// own last, latest-timestamped entry.
	if got, want := r.activity.Table.GetCell(1, activityLogColMessage).Text, "chmod 644 report.pdf"; got != want {
		t.Errorf("row 1 Message = %q, want %q (newest entry first)", got, want)
	}
}

// TestOpenActivityLogFocusesTable pins that opening the Activity Log
// screen (chord "jl") lands you ready to read/navigate entries right
// away, not typing into the keyword filter field first — the same fix
// openLogAuditViewer already applies (logaudit.go) for its own sibling
// screen (chord "jL"), just never carried over here until now.
func TestOpenActivityLogFocusesTable(t *testing.T) {
	systemDir := isolateActivityLogPaths(t)
	writeActivityLogLines(t, systemDir, activityLogFixture()...)

	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.openActivityLog()

	if !r.activity.Table.HasFocus() {
		t.Error("openActivityLog should focus the table, not activity.KeywordField")
	}
}

// TestGCReachesAIConsigliereFromActivityLog pins "gC" reachability
// from this screen's own table, the same shape
// TestGCReachesAIConsigliereFromFirewall already establishes —
// claimed only by the table (a *tview.Table), never by the Keyword/
// Time fields, where a bare "g" must still just type the letter.
func TestGCReachesAIConsigliereFromActivityLog(t *testing.T) {
	systemDir := isolateActivityLogPaths(t)
	writeActivityLogLines(t, systemDir, activityLogFixture()...)
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.openActivityLog()

	if got := r.captureActivityLogTableKey(tcell.NewEventKey(tcell.KeyRune, 'g', tcell.ModNone)); got != nil {
		t.Fatalf("capture('g') = %v, want nil (consumed, chord started)", got)
	}
	if r.pendingChord != 'g' {
		t.Fatalf("pendingChord = %q, want 'g'", string(r.pendingChord))
	}
	if !r.HandlePlainKey(tcell.NewEventKey(tcell.KeyRune, 'C', tcell.ModNone)) {
		t.Fatal("the resolving 'C' should have been consumed")
	}
	if !r.consigliere.Visible {
		t.Error("\"gC\" should have opened the AI Consigliere sidebar")
	}
}

// TestRenderActivityLogShowsPlaceholderWhenEmpty pins the "report it,
// don't leave it looking like a successful empty read" contract for the
// genuinely-nothing-logged-yet case.
func TestRenderActivityLogShowsPlaceholderWhenEmpty(t *testing.T) {
	isolateActivityLogPaths(t)
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.openActivityLog()

	if got := r.activity.Table.GetRowCount(); got != 2 {
		t.Fatalf("table has %d rows, want 2 (header + placeholder)", got)
	}
	placeholder, _ := r.activity.Table.GetCell(1, activityLogColTime).Text, ""
	if placeholder != "No activity logged yet." {
		t.Errorf("placeholder = %q, want %q", placeholder, "No activity logged yet.")
	}
}

// TestRenderActivityLogFiltersLiveAsYouType pins that typing into the
// keyword field re-renders immediately (SetChangedFunc), the same
// "narrows as you type" feel the panel's own filter dropdown already
// has — no separate "apply" step.
func TestRenderActivityLogFiltersLiveAsYouType(t *testing.T) {
	systemDir := isolateActivityLogPaths(t)
	writeActivityLogLines(t, systemDir, activityLogFixture()...)

	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.openActivityLog()

	r.activity.KeywordField.SetText("chmod")

	if got, want := r.activity.Table.GetRowCount(), 2; got != want {
		t.Fatalf("table has %d rows after typing a keyword, want %d (header + 1 matching entry)", got, want)
	}
}

// TestCaptureActivityLogTableKeyEscapeCloses mirrors the Mounts/Firewall
// screens' own equivalent test.
func TestCaptureActivityLogTableKeyEscapeCloses(t *testing.T) {
	isolateActivityLogPaths(t)
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.openActivityLog()

	if got := r.captureActivityLogTableKey(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)); got != nil {
		t.Error("captureActivityLogTableKey should consume Escape")
	}
	if r.activePage == activityLogPage {
		t.Error("Escape should have closed the Activity Log screen")
	}
}

// TestCaptureActivityLogTableKeyRReloads pins the manual-refresh key —
// a background job can still be logging while this screen sits open,
// the same reasoning Mounts/Firewall's own "r" already has.
func TestCaptureActivityLogTableKeyRReloads(t *testing.T) {
	systemDir := isolateActivityLogPaths(t)
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.openActivityLog()
	if got, want := r.activity.Table.GetRowCount(), 2; got != want {
		t.Fatalf("table has %d rows before logging anything, want %d (header + placeholder)", got, want)
	}

	writeActivityLogLines(t, systemDir, activityLogFixture()...)
	r.captureActivityLogTableKey(tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModNone))

	if got, want := r.activity.Table.GetRowCount(), 4; got != want {
		t.Errorf("table has %d rows after \"r\", want %d (header + 3 entries) — reload didn't pick up the new file content", got, want)
	}
}

// TestActivityLogReloadIntoAnErrorNeverHangsOnDown pins the same real,
// reported freeze TestFirewallReloadIntoAnErrorNeverHangsOnDown pins for
// the Firewall screen — see that test's own doc comment and
// renderActivityLog's own doc comment on its early returns' Select
// calls for the mechanism and the fix.
func TestActivityLogReloadIntoAnErrorNeverHangsOnDown(t *testing.T) {
	isolateActivityLogPaths(t)
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.openActivityLog()            // no file yet — the "No activity logged yet." placeholder
	r.activity.Table.Select(15, 0) // simulate a stale cursor from a much longer previous list

	r.reloadActivityLog() // still nothing to show — re-renders down to just 2 rows

	callWithTimeout(t, 2*time.Second, func() {
		r.activity.Table.InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone), func(tview.Primitive) {})
	})
}

// TestActivityLogErrorScreenNeverHangsOnDownAfterARealDraw pins the
// actual mechanism behind TestActivityLogReloadIntoAnErrorNeverHangsOnDown
// — see TestFirewallErrorScreenNeverHangsOnDownAfterARealDraw's own doc
// comment for the full explanation. No prior big list or stale Select()
// needed at all here either: just one ordinary redraw between opening
// the screen and the very first arrow key.
func TestActivityLogErrorScreenNeverHangsOnDownAfterARealDraw(t *testing.T) {
	isolateActivityLogPaths(t)
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.openActivityLog() // no file yet — the "No activity logged yet." placeholder

	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen.Init: %v", err)
	}
	defer screen.Fini()
	screen.SetSize(100, 40)
	r.activity.Table.SetRect(0, 0, 100, 40)
	r.activity.Table.Draw(screen) // the real app's own ordinary redraw

	callWithTimeout(t, 2*time.Second, func() {
		r.activity.Table.InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone), func(tview.Primitive) {})
	})
}

// TestCaptureActivityLogTableKeyTabFocusesKeywordField pins the focus
// cycle's table-to-field leg — the fields' own activityLogFieldDone
// covers the other two legs.
func TestCaptureActivityLogTableKeyTabFocusesKeywordField(t *testing.T) {
	isolateActivityLogPaths(t)
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.openActivityLog()

	r.captureActivityLogTableKey(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))

	if !r.activity.KeywordField.HasFocus() {
		t.Error("Tab from the table should focus the keyword field")
	}
}

// TestActivityLogFieldDoneEscapeClosesFromEitherField pins that Escape
// closes the whole screen regardless of which of the two filter fields
// it was pressed in — not just from the table (see
// TestCaptureActivityLogTableKeyEscapeCloses).
func TestActivityLogFieldDoneEscapeClosesFromEitherField(t *testing.T) {
	isolateActivityLogPaths(t)
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.openActivityLog()

	r.activityLogFieldDone(tcell.KeyEscape, r.activity.TimeField, r.activity.Table)

	if r.activePage == activityLogPage {
		t.Error("Escape from the keyword field should have closed the Activity Log screen")
	}
}

// TestActivityLogHintUsesButtonColoredKeys pins the user's own explicit
// request that this screen's own bottom hint bar read the same way the
// button bar/a chord's own second-level legend already do (see
// buildListHint), not as plain, uncolored text.
func TestActivityLogHintUsesButtonColoredKeys(t *testing.T) {
	isolateActivityLogPaths(t)
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	got := r.activity.Hint.GetText(false)
	keyBG := colorTag(r.theme.ButtonBackground)
	for _, want := range []string{
		fmt.Sprintf("[:%s:]Tab[-:-:-]next field", keyBG),
		fmt.Sprintf("[:%s:] r [-:-:-]refresh", keyBG),
		fmt.Sprintf("[:%s:]Esc[-:-:-]close", keyBG),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("activity.Hint text = %q, want it to contain %q", got, want)
		}
	}
}

// TestApplyThemeRecolorsActivityLogHint pins that a live scheme switch
// (see Root.applyTheme) rebuilds this hint's own colored keys too, not
// just its background/foreground — the same correctness buildButtonBar/
// chordHintBar already have via refreshButtonBar, generalized here.
func TestApplyThemeRecolorsActivityLogHint(t *testing.T) {
	isolateActivityLogPaths(t)
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	newTheme := r.theme
	newTheme.ButtonBackground = 0x123456
	r.applyTheme(newTheme)

	got := r.activity.Hint.GetText(false)
	if !strings.Contains(got, colorTag(0x123456)) {
		t.Errorf("activity.Hint text = %q, want it recolored with the new theme's own ButtonBackground", got)
	}
}

// TestActivityLogHintEscButtonClickClosesTheScreen pins the user's own
// explicit further request: these colored keys aren't just colored,
// they're real, clickable buttons — clicking "Esc" has to actually
// close the screen, the same as pressing the real key already does.
func TestActivityLogHintEscButtonClickClosesTheScreen(t *testing.T) {
	isolateActivityLogPaths(t)
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.openActivityLog()

	escSpan := r.activity.HintSpans[len(r.activity.HintSpans)-1] // Esc is always last
	clickListHint(t, r, r.activity.Hint, &r.activity.HintSpans, escSpan.startCol)

	if r.activePage == activityLogPage {
		t.Error("clicking the Esc button should have closed the Activity Log screen")
	}
}

// TestActivityLogHintRButtonClickReloadsTheLog pins the same real-click
// contract for "r": clicking it has to actually re-read the log file,
// not just look like a button.
func TestActivityLogHintRButtonClickReloadsTheLog(t *testing.T) {
	systemDir := isolateActivityLogPaths(t)
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.openActivityLog()
	if got := r.activity.Table.GetRowCount(); got != 2 {
		t.Fatalf("setup: table has %d rows, want 2 (header + placeholder, no log file yet)", got)
	}

	writeActivityLogLines(t, systemDir, activityLogFixture()...)
	rSpan := r.activity.HintSpans[1] // Tab, r, Esc, in that order
	clickListHint(t, r, r.activity.Hint, &r.activity.HintSpans, rSpan.startCol)

	if got, want := r.activity.Table.GetRowCount(), 4; got != want {
		t.Errorf("table has %d rows after clicking r, want %d (header + 3 entries) — the click should have reloaded", got, want)
	}
}

// TestActivityLogShowsBracketsLiterally: "[red]" in a file name is part of
// the name, not a color tag.
func TestActivityLogShowsBracketsLiterally(t *testing.T) {
	systemDir := isolateActivityLogPaths(t)
	const message = "copied photo[red].jpg"
	entry := activityLogFixture()[0]
	entry.Message = message
	writeActivityLogLines(t, systemDir, entry)
	r, err := NewRoot(tview.NewApplication(), t.TempDir())
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.openActivityLog()
	if got, want := r.activity.Table.GetCell(1, activityLogColMessage).Text, tview.Escape(message); got != want {
		t.Errorf("Message cell = %q, want %q", got, want)
	}
}
