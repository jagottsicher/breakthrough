package ui

import (
	"bufio"
	"os"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/activitylog"
	"github.com/jagottsicher/breakthrough/internal/config"
	"github.com/jagottsicher/breakthrough/internal/filterexpr"
)

// The Activity Log screen ("jl"): a fifth full-screen, read-only catalog
// alongside Options/Toolbox/Mounts/Firewall — Stufe 3 of the activity
// log plan (see feature_ideas.txt), browsing the real log file
// internal/activitylog already writes rather than keeping a second,
// parallel record of it just for this screen. Reads it fresh via
// activitylog.ParseLine on every open and every "r", the same
// "reflect the real, current state" reasoning openMounts/openFirewall's
// own doc comments already give — a background Rsync/Compress job can
// still be logging while this screen is open.
//
// Keyword (full-text over the message) and time-range filtering narrow
// the listing live as you type, the same feel the panel's own filter
// dropdown already has — the time expression reuses filterexpr.ParseMtime
// verbatim (the same "before"/"after"/"between ... and ..."/relative
// syntax the panel's own Modified-time filter already accepts) rather
// than inventing a second date grammar for what is, structurally, the
// exact same kind of question.

const activityLogPage = "activitylog"

// activityLogState holds the Activity Log screen's widgets, last read
// entries, fallback-warning flag, and the startup fallback notice
// dialog's own widgets/state (see activitylog.go).
type activityLogState struct {
	Logger              *activitylog.Logger
	FallbackWarned      bool
	Layout              *tview.Flex
	TitleBar            *tview.TextView
	KeywordField        *tview.InputField
	TimeField           *tview.InputField
	Table               *tview.Table
	Scrollbar           *verticalScrollbar
	Hint                *tview.TextView
	HintSpans           []listHintSpan
	AllEntries          []activitylog.Entry
	ReadErr             error
	NoticeLayout        *tview.Flex
	NoticeTitleBar      *tview.TextView
	NoticeMessageView   *tview.TextView
	NoticeList          *tview.List
	NoticeCancelButton  *tview.Button
	NoticeOKButton      *tview.Button
	NoticeDontShowAgain bool
}

const (
	activityLogColTime = iota
	activityLogColLevel
	activityLogColCategory
	activityLogColMessage
)

// activityLogColumnWidth is each column's own padding floor — never a
// ceiling, the same reasoning mountsColumnWidth/firewallColumnWidth's
// own doc comments give. Message has no floor: nothing follows it.
func activityLogColumnWidth(col int) int {
	switch col {
	case activityLogColTime:
		return 19 // "2026-09-24 15:04:05" — see activityLogTimeText
	case activityLogColLevel:
		return 8 // "detailed" is the longest Level.String()
	case activityLogColCategory:
		return 11 // "permissions" is the longest Category
	default:
		return 0
	}
}

// activityLogHintEntries is this screen's own bottom hint bar (see
// buildListHint) — used both at construction and by applyTheme. A
// function, not a package-level var: a var whose own initializer
// closes over Root methods creates a real initialization cycle the
// moment any of those methods' own call graphs reaches back into this
// package (see optionCategories' own identical reasoning).
func activityLogHintEntries() []listHintEntry {
	return []listHintEntry{
		hintKey("Tab", "next field", simulateKeyOnFocused(tcell.KeyTab)),
		hintKey("r", "refresh (while the list has focus)", func(r *Root) { r.reloadActivityLog() }),
		hintKey("Esc", "close", func(r *Root) { r.closeActivityLog() }),
	}
}

// newActivityLogScreen builds the whole screen once, at startup — the
// same build-once/repopulate-on-open shape newMountsScreen/
// newFirewallScreen already establish.
func (r *Root) newActivityLogScreen() {
	r.activity.TitleBar = newPlainTitleBar("Activity Log")
	r.activity.TitleBar.SetMouseCapture(captureReloadCloseTitleBarMouse(r.activity.TitleBar, r.reloadActivityLog, r.closeActivityLog))

	r.activity.KeywordField = tview.NewInputField()
	r.activity.KeywordField.SetLabel("Keyword: ")
	r.activity.KeywordField.SetChangedFunc(func(string) { r.renderActivityLog() })
	r.activity.KeywordField.SetDoneFunc(func(key tcell.Key) { r.activityLogFieldDone(key, r.activity.TimeField, r.activity.Table) })
	r.activity.KeywordField.SetFocusFunc(func() { r.activityLogSetFieldStyle(r.activity.KeywordField, true) })
	r.activity.KeywordField.SetBlurFunc(func() { r.activityLogSetFieldStyle(r.activity.KeywordField, false) })

	r.activity.TimeField = tview.NewInputField()
	r.activity.TimeField.SetLabel("Time (e.g. \"last 7 days\", \"after 2026-09-01\"): ")
	r.activity.TimeField.SetChangedFunc(func(string) { r.renderActivityLog() })
	r.activity.TimeField.SetDoneFunc(func(key tcell.Key) { r.activityLogFieldDone(key, r.activity.Table, r.activity.KeywordField) })
	r.activity.TimeField.SetFocusFunc(func() { r.activityLogSetFieldStyle(r.activity.TimeField, true) })
	r.activity.TimeField.SetBlurFunc(func() { r.activityLogSetFieldStyle(r.activity.TimeField, false) })

	filterRow := tview.NewFlex().
		AddItem(r.activity.KeywordField, 0, 1, true).
		AddItem(r.activity.TimeField, 0, 2, false)

	r.activity.Table = tview.NewTable()
	r.activity.Table.SetBorders(false)
	r.activity.Table.SetBorderPadding(1, 0, 2, 1)
	r.activity.Table.SetSelectable(true, false)
	r.activity.Table.SetFixed(1, 0)
	r.activity.Table.SetInputCapture(r.captureActivityLogTableKey)

	r.activity.Hint = tview.NewTextView()
	r.activity.Hint.SetWrap(false)
	r.activity.Hint.SetDynamicColors(true)
	activityLogHintText, hintSpans := buildListHint(r.theme, activityLogHintEntries())
	r.activity.Hint.SetText(activityLogHintText)
	r.activity.HintSpans = hintSpans
	r.activity.Hint.SetMouseCapture(r.captureListHintMouse(r.activity.Hint, &r.activity.HintSpans))

	r.activity.Scrollbar = newVerticalScrollbarForTable(r, r.activity.Table)
	activityLogTableRow := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(r.activity.Table, 0, 1, true).
		AddItem(r.activity.Scrollbar, 1, 0, false)
	activityLogTableRow.SetMouseCapture(r.activity.Scrollbar.captureMouse)

	r.activity.Layout = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(r.activity.TitleBar, 1, 0, false).
		AddItem(filterRow, 1, 0, false).
		AddItem(activityLogTableRow, 0, 1, true).
		AddItem(r.activity.Hint, 1, 0, false)
}

// activityLogSetFieldStyle applies the shared normal/focused input
// contract (see styleInput) to one of this screen's own two filter
// fields — called once at build time and again on every focus/blur (see
// newActivityLogScreen's own SetFocusFunc/SetBlurFunc) and every theme
// change (see applyTheme), the same "which of several fields on one
// screen currently has focus" convention the filter menu's own checkbox
// rows already establish (see filterMenuRowStyle), rather than the
// fixed always-focused shape a single-field dialog like Toolbox's own
// input gets away with.
func (r *Root) activityLogSetFieldStyle(field *tview.InputField, focused bool) {
	styleInput(field, r.theme, focused)
}

// openActivityLog shows the Activity Log screen, freshly read every
// time — the same reasoning openMounts/openFirewall's own doc comments
// give — with the table focused first, not activity.KeywordField: the
// same "land ready to read/navigate entries right away, not typing into
// a filter first" fix openLogAuditViewer already applies (logaudit.go),
// just never carried over to this sibling screen.
func (r *Root) openActivityLog() {
	r.reloadActivityLog()
	r.showOverlay(activityLogPage, r.activity.Layout)
	r.app.SetFocus(r.activity.Table)
}

// closeActivityLog hides the Activity Log screen. Nothing to save — a
// pure read-only view, same as Mounts/Firewall.
func (r *Root) closeActivityLog() {
	r.hideOverlay()
}

// reloadActivityLog re-reads the real log file and re-renders — the
// screen's own initial population, and "r"'s own manual refresh.
func (r *Root) reloadActivityLog() {
	entries, err := readActivityLogEntries()
	r.activity.AllEntries = entries
	r.activity.ReadErr = err
	r.renderActivityLog()
}

// readActivityLogEntries reads the real activity log file back into
// Entry values via activitylog.ParseLine, newest first — a log is read
// chronologically as it's written, but browsed the other way around:
// "what did I just do" matters far more often here than reading from
// the beginning, the same reason `tail` rather than `head` is the usual
// tool for a live log. A log that doesn't exist yet (logging just
// enabled, or never used) is not an error — an empty result, same as a
// directory with nothing in it — only a genuine read failure (a
// permissions problem, ResolvePath itself failing) is.
func readActivityLogEntries() ([]activitylog.Entry, error) {
	path, _, err := activitylog.ResolvePath()
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer func() { _ = f.Close() }()

	var entries []activitylog.Entry
	scanner := bufio.NewScanner(f)
	// A one-off long Message (a batch Paste's own full source/destination
	// pair, say) can run past bufio.Scanner's default 64KiB token limit —
	// raised here, once, rather than have this screen silently drop the
	// rest of the file the moment it hits one.
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		if e, ok := activitylog.ParseLine(scanner.Text()); ok {
			entries = append(entries, e)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}

	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	return entries, nil
}

// filterActivityLogEntries narrows entries to those matching keyword
// (a case-insensitive substring of the message — "full-text over the
// message", per feature_ideas.txt) and timeExpr (a filterexpr.ParseMtime
// expression matched against each entry's own Time). Either being
// blank, or timeExpr failing to parse, means that half of the filter is
// simply not applied — the same graceful-degradation contract the
// panel's own filterByMtime already has for exactly the same expression
// grammar, rather than this screen inventing a different error path for
// an invalid expression than the one already established.
func filterActivityLogEntries(entries []activitylog.Entry, keyword, timeExpr string, now time.Time) []activitylog.Entry {
	keyword = strings.ToLower(strings.TrimSpace(keyword))

	var timeFilter filterexpr.MtimeFilter
	hasTimeFilter := false
	if strings.TrimSpace(timeExpr) != "" {
		if f, err := filterexpr.ParseMtime(timeExpr, now); err == nil {
			timeFilter = f
			hasTimeFilter = true
		}
	}

	var out []activitylog.Entry
	for _, e := range entries {
		if keyword != "" && !strings.Contains(strings.ToLower(e.Message), keyword) {
			continue
		}
		if hasTimeFilter && !timeFilter.Match(e.Time) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// activityLogTimeText renders an Entry's own Time the same
// "2006-01-02 15:04:05" layout the panel's own full mtime display and
// the Properties overlay already use (see panel.go/properties.go) —
// one further place that would otherwise need to agree with those two
// by coincidence instead of by sharing the one literal.
func activityLogTimeText(t time.Time) string {
	return t.Local().Format("2006-01-02 15:04:05")
}

// activityLogLevelColor picks Errors' own red and Actions' own green —
// the same "stop sign"/"all clear" convention actionColor (firewall.go)
// and percentStatusColor already use elsewhere in this app — and a
// muted color for Detailed/Debug, which are finer-grained, expected
// noise rather than something worth the same visual weight.
func activityLogLevelColor(theme config.ResolvedTheme, level activitylog.Level) tcell.Color {
	switch level {
	case activitylog.LevelErrors:
		return theme.CriticalText
	case activitylog.LevelActions:
		return theme.EntryExecutable
	default:
		return theme.MutedTextColor
	}
}

// renderActivityLog fills the table: a bold header row, then one row
// per entry currently matching the keyword/time fields (see
// filterActivityLogEntries) — a read failure, or nothing matching,
// shows in place of any rows rather than leaving the screen looking
// like an empty, successful read, the same "report it, don't swallow
// it" principle renderMounts/renderFirewall already follow.
func (r *Root) renderActivityLog() {
	renderReloadCloseTitleBar(r.activity.TitleBar, " Activity Log ", r.lastScreenWidth)
	r.activity.Table.Clear()

	header := func(col int, text string) {
		r.activity.Table.SetCell(0, col,
			tview.NewTableCell(padRight(text, activityLogColumnWidth(col))).
				SetTextColor(r.theme.Text).
				SetAttributes(tcell.AttrBold).
				SetSelectable(false))
	}
	header(activityLogColTime, "Time")
	header(activityLogColLevel, "Level")
	header(activityLogColCategory, "Category")
	header(activityLogColMessage, "Message")

	// See showTablePlaceholder's own doc comment for why both early
	// returns below go through it rather than a bare SetCell — it's the
	// fix for a real, reported freeze, not just a message.
	if r.activity.ReadErr != nil {
		showTablePlaceholder(r.activity.Table, r.activity.ReadErr.Error(), r.theme.EntryError)
		return
	}

	entries := filterActivityLogEntries(r.activity.AllEntries, r.activity.KeywordField.GetText(), r.activity.TimeField.GetText(), time.Now())
	if len(entries) == 0 {
		placeholder := "No activity logged yet."
		if len(r.activity.AllEntries) > 0 {
			placeholder = "No entries match the current filter."
		}
		showTablePlaceholder(r.activity.Table, placeholder, r.theme.PlaceholderText)
		return
	}

	// Real, selectable rows exist again — see showTablePlaceholder's own
	// doc comment for why this isn't optional cosmetic tidiness.
	enableTableSelection(r.activity.Table)

	for i, e := range entries {
		row := i + 1
		levelColor := activityLogLevelColor(r.theme, e.Level)
		cell := func(col int, text string, color tcell.Color) {
			r.activity.Table.SetCell(row, col,
				tview.NewTableCell(padRight(text, activityLogColumnWidth(col))).
					SetTextColor(color).SetSelectable(true))
		}
		cell(activityLogColTime, activityLogTimeText(e.Time), r.theme.Text)
		cell(activityLogColLevel, e.Level.String(), levelColor)
		cell(activityLogColCategory, string(e.Category), r.theme.Text)
		cell(activityLogColMessage, tview.Escape(e.Message), r.theme.Text) // a file name may well contain "[...]"
	}

	// Keep the cursor in range after a refresh changed how many rows
	// there are — the same restraint renderMounts/renderFirewall's own
	// tail already shows.
	if cur, _ := r.activity.Table.GetSelection(); cur < 1 || cur > len(entries) {
		r.activity.Table.Select(1, 0)
	}
}

// activityLogFieldDone is the keyword/time fields' own shared
// SetDoneFunc: Tab moves focus to next, Backtab (Shift+Tab) to prev,
// Enter behaves like Tab (there's nothing to "submit" — filtering
// already happens live via SetChangedFunc), and Escape closes the whole
// screen regardless of which field it was pressed in.
func (r *Root) activityLogFieldDone(key tcell.Key, next, prev tview.Primitive) {
	switch key {
	case tcell.KeyEscape:
		r.closeActivityLog()
	case tcell.KeyTab, tcell.KeyEnter:
		r.app.SetFocus(next)
	case tcell.KeyBacktab:
		r.app.SetFocus(prev)
	}
}

// captureActivityLogTableKey is the table's own key handling: Escape
// closes the screen, Tab/Backtab cycle focus the same way the two
// fields' own activityLogFieldDone does, and "r" re-reads the real log
// file — bound here rather than globally, so typing an actual "r" into
// either filter field types the letter instead of triggering a reload
// (the same "never while typing in a filter box" principle keymap.go's
// own package doc comment establishes for the panel's plain-letter
// layer).
func (r *Root) captureActivityLogTableKey(event *tcell.EventKey) *tcell.EventKey {
	switch event.Key() {
	case tcell.KeyEscape:
		r.closeActivityLog()
		return nil
	case tcell.KeyTab:
		// The forward edge into the AI Consigliere sidebar — this
		// table is this screen's own last stop (Keyword -> Time ->
		// Table), so wrapping back to Keyword (the ordinary case) is
		// what gives way to it instead, the same shape
		// captureLogAuditViewerTableKey already establishes.
		if r.consigliere.Visible {
			r.app.SetFocus(r.consigliere.Input)
			return nil
		}
		r.app.SetFocus(r.activity.KeywordField)
		return nil
	case tcell.KeyBacktab:
		r.app.SetFocus(r.activity.TimeField)
		return nil
	}
	if event.Key() == tcell.KeyRune && event.Rune() == 'r' {
		r.reloadActivityLog()
		return nil
	}
	// "gC" reaches the AI Consigliere from here too — see
	// startConsigliereChord's own doc comment in consigliere.go.
	// activity.Table is a *tview.Table, which (unlike the Keyword/
	// Time fields) has no built-in meaning for a bare 'g' to begin
	// with, so nothing existing is lost by claiming it here.
	if event.Key() == tcell.KeyRune && event.Rune() == 'g' {
		r.startConsigliereChord(r.activity.KeywordField)
		return nil
	}
	return event
}

// applyActivityLogTheme themes the Activity Log screen — split out of
// applyTheme (see its own doc comment). Guarded the same way
// applyOptionsTheme is.
func (r *Root) applyActivityLogTheme(theme config.ResolvedTheme) {
	if r.activity.Table == nil {
		return
	}
	// PanelBackground, not SurfaceBackground — see mounts.Layout's own
	// identical comment (mounts.go) for the full reasoning.
	r.activity.Layout.SetBackgroundColor(theme.PanelBackground)
	r.activity.Table.SetBackgroundColor(theme.PanelBackground)
	// Without this, tview's own default selected-cell style just
	// reverses each cell's own foreground into a background instead of
	// using one consistent selection bar — the same fix already applied
	// to ssh.KeysTable/connectionMenuTable/sed.PreviewTable/tabSwitcher/
	// gitBreach's tables, for the identical reason.
	r.activity.Table.SetSelectedStyle(tcell.StyleDefault.
		Background(theme.SelectionBackground).
		Foreground(theme.TextColor))

	r.activity.TitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.activity.TitleBar.SetTextColor(theme.TextColor)
	// SurfaceBackground/TextColor, matching the main screen's own
	// buttonBar/statusBar — see mounts.Hint's own identical comment.
	r.activity.Hint.SetBackgroundColor(theme.SurfaceBackground)
	r.activity.Hint.SetTextColor(theme.TextColor)
	activityLogHintText, hintSpans := buildListHint(theme, activityLogHintEntries())
	r.activity.Hint.SetText(activityLogHintText)
	r.activity.HintSpans = hintSpans

	// Label color (and, as of this fix, background too) already comes
	// from styleInput itself, via activityLogSetFieldStyle below — see
	// its own doc comment on the background mismatch this used to
	// leave in place.
	r.activityLogSetFieldStyle(r.activity.KeywordField, r.activity.KeywordField.HasFocus())
	r.activityLogSetFieldStyle(r.activity.TimeField, r.activity.TimeField.HasFocus())

	r.renderActivityLog() // cell colors are baked in per cell, not looked up live at draw time
}
