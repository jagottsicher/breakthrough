package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/config"
)

// The Options screen: a full-screen editor for every setting
// breakthrough actually acts on, with the categories down the left and
// the settings in the selected one on the right.
//
// Three deliberate choices, all per the user's own explicit design:
//
//   - No save button. Every change takes effect and is written to the
//     user's config file the moment it's made — a toggle on Enter, a
//     picked value on Enter, a typed number on Enter. There is no
//     "unsaved state" to lose, and nothing to confirm.
//   - Reset removes rather than overwrites. "Reset" (per category, or
//     everything at once) deletes the key from the user's config file
//     instead of writing the built-in default into it, so the value
//     falls back through the tiers — see config.UnsetKey and Origin.
//   - Origin is shown per setting. "default" / "system-wide" / "changed
//     by you", so the reset above has a visible meaning rather than
//     looking arbitrary.
//
// The settings themselves live in optioncatalog.go, not here: this file
// knows how to render and edit *a* setting, never which ones exist.

const (
	optionsInfoPage  = "options-info"
	optionsInputPage = "options-input"

	// optionsCategoryWidth is the fixed width of the left-hand category
	// list. Wide enough for the longest category name plus the list's
	// own padding, and deliberately fixed rather than proportional so
	// the settings pane's own column layout doesn't shift about as the
	// terminal is resized.
	optionsCategoryWidth = 20
)

// optionsState holds the Options screen's widgets and the currently
// selected category/explanation/editor overlays.
type optionsState struct {
	Layout                *tview.Flex
	TitleBar              *tview.TextView
	Hint                  *tview.TextView
	HintSpans             []listHintSpan
	Categories            *tview.List
	Table                 *tview.Table
	Buttons               *tview.Flex
	ResetCategoryBtn      *tview.Button
	ResetAllBtn           *tview.Button
	EditFileBtn           *tview.Button
	NewSchemeBtn          *tview.Button
	RemoveOrphanLabelsBtn *tview.Button
	EditSystemPromptBtn   *tview.Button
	ResetSystemPromptBtn  *tview.Button
	Category              int
	Info                  *tview.TextView
	Input                 *tview.InputField
}

// Column indices within options.Table. Named rather than inline literals
// because captureOptionsTableMouse maps a click's column back to an
// action through exactly these.
// The info button deliberately comes before the default hint, even
// though the hint reads more naturally right after the value: on a
// terminal too narrow for the whole row, the rightmost column is the
// one that gets clipped, and losing a dim "default: ..." note costs far
// less than losing the button that explains the setting.
const (
	optionsColLabel = iota
	optionsColValue
	optionsColInfo
	optionsColDefault
)

// optionsInfoGlyph marks the per-setting info button at the end of each
// row. Clicking it, or pressing "?" with the row selected, opens that
// setting's own explanation (see showOptionInfo).
const optionsInfoGlyph = "[?]"

// Column widths for the settings table. Fixed rather than
// self-sizing so the columns line up across categories — a table that
// re-flowed every time the category changed would make the whole right
// pane appear to jump sideways.
const (
	optionsLabelWidth   = 30
	optionsValueWidth   = 34
	optionsDefaultWidth = 16
)

// padRight pads s with spaces to at least width display columns.
//
// Measured with tview's own tag-aware width function, so a value
// carrying color tags (none do today, but the value cells render
// whatever a setting's own display function returns) still lines up.
// Never truncates: a value longer than its column pushes the ones after
// it rather than being silently cut off, which is the better failure for
// a settings screen where the value is the point.
//
// Also reused by setRowCells/buildColumnHeader (panel.go) for the file
// listing's own Name column, for a very different reason than either of
// those two: it's what keeps columnHeader's own Name cell and the data
// table's own Name cells the exact same rendered width, rather than
// leaving that to tview.Table's own per-table Expansion/leftover-
// distribution math — see their own call sites' doc comments for the
// real, user-reported bug this closes.
func padRight(s string, width int) string {
	if pad := width - tview.TaggedStringWidth(s); pad > 0 {
		return s + strings.Repeat(" ", pad)
	}
	return s
}

// optionsHintEntries is this screen's own bottom hint bar (see
// buildListHint) — a function, not a var, per activityLogHintEntries'
// own doc comment.
func optionsHintEntries() []listHintEntry {
	change := func(r *Root) {
		row, _ := r.options.Table.GetSelection()
		r.activateOptionRow(row)
	}
	return []listHintEntry{
		{keys: []listHintKey{
			{"←", simulateKeyOnFocused(tcell.KeyLeft)},
			{"→", simulateKeyOnFocused(tcell.KeyRight)},
		}, label: "pane"},
		{keys: []listHintKey{
			{"↑", simulateKeyOnFocused(tcell.KeyUp)},
			{"↓", simulateKeyOnFocused(tcell.KeyDown)},
		}, label: "move"},
		{keys: []listHintKey{
			{"Enter", change},
			{"Space", change},
		}, label: "change"},
		hintKey("?", "explain", func(r *Root) {
			row, _ := r.options.Table.GetSelection()
			if opt, ok := r.optionAtRow(row); ok {
				r.showOptionInfo(opt)
			}
		}),
		hintKey("Tab", "buttons", simulateKeyOnFocused(tcell.KeyTab)),
		hintKey("Esc", "close", func(r *Root) { r.closeOptions() }),
	}
}

// newOptionsScreen builds the whole screen once, at startup — the same
// build-once/repopulate-on-open shape every other overlay in this
// package uses (see newPropertiesView, r.picker). Only the contents are
// rebuilt per open (see openOptions/renderOptions); the widgets
// themselves live for the application's lifetime.
func (r *Root) newOptionsScreen() {
	r.options.Categories = tview.NewList().ShowSecondaryText(false)
	r.options.Categories.SetHighlightFullLine(true)
	r.options.Categories.SetBorderPadding(1, 0, 1, 1)
	// Selecting a category is a pure navigation act, so it happens on
	// mere cursor movement rather than needing Enter — moving down the
	// list walks through the categories, which is what someone
	// exploring the settings expects.
	r.options.Categories.SetChangedFunc(func(index int, _, _ string, _ rune) {
		r.options.Category = index
		r.renderOptions()
		r.refreshConsigliereModelCacheIfSelected()
	})

	r.options.Table = tview.NewTable()
	r.options.Table.SetBorders(false)
	// Top padding of 1 to line the first setting up with the first
	// category across the divider, and 2 columns of left padding so the
	// labels don't hug it.
	r.options.Table.SetBorderPadding(1, 0, 2, 1)
	r.options.Table.SetSelectable(true, false) // whole rows: one setting per row
	r.options.Table.SetSelectedFunc(func(row, _ int) { r.activateOptionRow(row) })
	r.options.Table.SetMouseCapture(r.captureOptionsTableMouse)

	r.options.TitleBar = tview.NewTextView()
	r.options.TitleBar.SetWrap(false)
	r.options.TitleBar.SetText(" Options ")

	r.options.Hint = tview.NewTextView()
	r.options.Hint.SetWrap(false)
	r.options.Hint.SetDynamicColors(true)
	optionsHintText, hintSpans := buildListHint(r.theme, optionsHintEntries())
	r.options.Hint.SetText(optionsHintText)
	r.options.HintSpans = hintSpans
	r.options.Hint.SetMouseCapture(r.captureListHintMouse(r.options.Hint, &r.options.HintSpans))

	r.options.Buttons = r.newOptionsButtons()

	// The right-hand pane: the settings of the selected category, with
	// the action buttons pinned underneath them.
	rightPane := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(r.options.Table, 0, 1, true).
		AddItem(r.options.Buttons, 1, 0, false)

	body := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(r.options.Categories, optionsCategoryWidth, 0, false).
		AddItem(rightPane, 0, 1, true)

	r.options.Layout = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(r.options.TitleBar, 1, 0, false).
		AddItem(body, 0, 1, true).
		AddItem(r.options.Hint, 1, 0, false)

	// The info popup (see showOptionInfo) — a small centered window on
	// top of the screen, closed by Escape or a click outside it, exactly
	// like every other overlay layered on another.
	r.options.Info = tview.NewTextView()
	r.options.Info.SetWrap(true)
	r.options.Info.SetWordWrap(true)
	r.options.Info.SetBorderPadding(1, 1, 2, 2)
	// A real, reported gap: the comment above (and the popup's own
	// "Escape or a click outside closes this" footer — see
	// showOptionInfo) claimed Escape already worked, but
	// tview.TextView.InputHandler only ever calls its own done func on
	// Escape/Enter/Tab/Backtab if one was actually set (verified
	// directly against its source) — with none bound here, Escape did
	// nothing at all, leaving no keyboard way out of this popup
	// whatsoever (only the mouse-only captureOutsideClick). The same
	// SetDoneFunc newHelpView/the error popup already have.
	r.options.Info.SetDoneFunc(func(tcell.Key) { r.hideOverlay() })

	// One shared input field for a typed value, repopulated per use —
	// the same "one widget, reused" pattern r.prompt already follows.
	// Enum settings need no widget of their own: activating the row
	// cycles them in place (see cycleOptionChoice).
	r.options.Input = tview.NewInputField()

	// The shared Tab/Escape handling (see captureOptionsKey) goes on the
	// two list-like stops here; the buttons get theirs in
	// newOptionsButtons, where their own actions are already in scope.
	// Both panes additionally get the left/right arrow keys that move
	// between them (see captureOptionsPaneArrows).
	r.options.Categories.SetInputCapture(chainKeyCaptures(r.captureOptionsKey, r.captureOptionsPaneArrows))

	// Which pane has keyboard focus has to be visible — without it the
	// two selected rows look identical and there's no telling which one
	// the arrow keys will move (a real report).
	//
	// Driven by the focus events themselves, not re-derived during Draw:
	// a style set from inside a draw callback only takes effect on the
	// *next* draw, so the highlight lagged a frame behind the focus (a
	// real bug, caught by reading the colors off an actually-drawn
	// screen rather than trusting the widgets). Neither callback queries
	// HasFocus() either — tview's own Box.Blur runs its callback before
	// clearing the focus flag, so the answer there is wrong, the same
	// trap Panel.setSelectionStyle documents. Each pane simply states
	// its own new state, which is never ambiguous.
	r.options.Categories.SetFocusFunc(func() { r.setOptionsPaneFocused(r.options.Categories, true) })
	r.options.Categories.SetBlurFunc(func() { r.setOptionsPaneFocused(r.options.Categories, false) })
	r.options.Table.SetFocusFunc(func() { r.setOptionsPaneFocused(r.options.Table, true) })
	r.options.Table.SetBlurFunc(func() { r.setOptionsPaneFocused(r.options.Table, false) })
	// Neither pane has been focused yet, so start both in the unfocused
	// look; the first real focus event corrects whichever one gains it.
	r.setOptionsPaneFocused(r.options.Categories, false)
	r.setOptionsPaneFocused(r.options.Table, false)
	r.options.Table.SetInputCapture(chainKeyCaptures(r.captureOptionsKey,
		chainKeyCaptures(r.captureOptionsPaneArrows, r.captureOptionsTableKey)))
}

// chainKeyCaptures runs first, then second for any event first didn't
// consume — tview allows only one InputCapture per primitive, so a
// widget that needs both the screen's shared keys and its own specific
// ones has to combine them explicitly.
func chainKeyCaptures(first, second func(*tcell.EventKey) *tcell.EventKey) func(*tcell.EventKey) *tcell.EventKey {
	return func(event *tcell.EventKey) *tcell.EventKey {
		if event = first(event); event == nil {
			return nil
		}
		return second(event)
	}
}

// optionsButtonSpec is one button under the settings table — category
// "" means it's a true screen-wide action, always shown regardless of
// which category is selected (Reset all, Edit config file, and Reset
// category itself, which acts on "whichever category is currently
// selected" rather than naming one of its own). A non-empty category
// means the button only makes sense for that one category and is
// hidden everywhere else — see renderOptionsButtons/
// visibleOptionsButtons, both of which read this field, so the two can
// never disagree about which buttons exist right now.
type optionsButtonSpec struct {
	button **tview.Button
	label  string
	action func()
	// category, if non-empty, is the one optionCategory.name this
	// button is shown for. Per the user's own explicit request
	// (2026-11-08): a button that only ever does something useful on
	// one specific category used to sit in the row on every other one
	// too, with no way to tell it apart from a genuinely global action
	// until you tried it. "Reset category" deliberately keeps "" even
	// though it only ever touches one category at a time — unlike the
	// four below, it's useful from every category, not just one named
	// one, so hiding it anywhere would remove real functionality, not
	// just a confusing label — renderOptionsButtons instead rewrites
	// its own text each render to name the category it would actually
	// reset (e.g. "Reset Behavior"), resolving that ambiguity without
	// hiding it.
	category string
}

// optionsButtonSpecs is the button row's own fixed order and category
// scoping — shared by newOptionsButtons (which only ever needs to
// build each widget once), renderOptionsButtons (which decides which
// of them are actually in the row right now), and optionsButtonList
// (styling, which still needs every one of them regardless of
// visibility), so none of the three can drift out of sync about which
// buttons exist.
//
// Reset is offered twice, deliberately: per category (what someone who
// changed one thing and regretted it wants) and for everything at once
// (what someone who wants a clean slate wants). Both go through
// resetSetting, so both mean "stop overriding" rather than "write the
// default".
func (r *Root) optionsButtonSpecs() []optionsButtonSpec {
	return []optionsButtonSpec{
		{&r.options.ResetCategoryBtn, "Reset category", r.resetCurrentOptionCategory, ""},
		{&r.options.ResetAllBtn, "Reset all", r.resetAllOptions, ""},
		{&r.options.EditFileBtn, "Edit config file", r.editConfigFile, ""},
		{&r.options.NewSchemeBtn, "New color scheme", r.duplicateColorScheme, "Appearance"},
		// Placed here rather than inside the "Label" category's own
		// options table, since every row there is a typed get/set
		// setting (see optionSpec) and this is an action, not a value —
		// only actually shown while "Label" is the selected category
		// (see renderOptionsButtons), not screen-wide the way it used
		// to read before this field existed.
		{&r.options.RemoveOrphanLabelsBtn, "Remove orphaned labels", r.startOrphanLabelScan, "Label"},
		// Same "acts on one specific category" reasoning as "New color
		// scheme" above — the AI Consigliere's own system prompt is a
		// whole file (see config.UserConsigliereSystemPromptFile), not
		// a single-line setting editOptionValue's own input field could
		// edit, so it gets its own editor-opening action here instead
		// of a row in the settings table.
		{&r.options.EditSystemPromptBtn, "Edit system prompt", r.editConsigliereSystemPrompt, "AI Consigliere"},
		{&r.options.ResetSystemPromptBtn, "Reset system prompt", r.resetConsigliereSystemPrompt, "AI Consigliere"},
	}
}

// newOptionsButtons builds every button widget once, at startup — the
// same build-once shape every other widget in this screen already
// follows. Which of them actually sit in the row at any given moment
// is decided afresh by renderOptionsButtons on every category change,
// not here.
func (r *Root) newOptionsButtons() *tview.Flex {
	for _, spec := range r.optionsButtonSpecs() {
		b := tview.NewButton(spec.label)
		b.SetSelectedFunc(spec.action)
		// The screen's shared Tab/Escape handling first, then Space as
		// a second way to activate the focused button — matching every
		// other button in this app (see spaceAlsoActivates).
		b.SetInputCapture(chainKeyCaptures(r.captureOptionsKey, spaceAlsoActivates(spec.action)))
		*spec.button = b
	}
	return tview.NewFlex().SetDirection(tview.FlexColumn)
}

// renderOptionsButtons rebuilds r.options.Buttons' own children to
// whichever subset of optionsButtonSpecs applies to the currently
// selected category (see visibleOptionsButtons) — called from
// renderOptions, so every category change (arrow keys, mouse click, or
// the initial openOptions) re-decides the row fresh, the same
// "rebuilt rather than kept in sync" shape renderOptionCategories'
// own doc comment already establishes for this screen's other list.
func (r *Root) renderOptionsButtons() {
	r.options.Buttons.Clear()
	if cat, ok := r.currentOptionCategory(); ok {
		r.options.ResetCategoryBtn.SetLabel("Reset " + cat.name)
	} else {
		r.options.ResetCategoryBtn.SetLabel("Reset category")
	}
	for _, b := range r.visibleOptionsButtons() {
		// By label length: equal shares cut the long ones off on an
		// 80-column terminal while the short ones had room to spare.
		r.options.Buttons.AddItem(b, 0, tview.TaggedStringWidth(b.GetLabel()), false)
	}
}

// visibleOptionsButtons is optionsButtonSpecs filtered down to
// whichever ones actually belong in the row for the currently selected
// category — every spec with category == "", plus whichever one
// spec.category matches r.currentOptionCategory's own name. Shared by
// renderOptionsButtons (what's actually in the row) and
// optionsFocusRing (what Tab can actually reach), so the two can never
// disagree about which buttons exist right now.
func (r *Root) visibleOptionsButtons() []*tview.Button {
	catName := ""
	if cat, ok := r.currentOptionCategory(); ok {
		catName = cat.name
	}
	var out []*tview.Button
	for _, spec := range r.optionsButtonSpecs() {
		if spec.category != "" && spec.category != catName {
			continue
		}
		out = append(out, *spec.button)
	}
	return out
}

// optionsButtonList is every button this screen has, regardless of
// whether it's currently shown — applyOptionsTheme styles all of them
// unconditionally (a hidden button still needs to be themed correctly
// for the moment it reappears), unlike optionsFocusRing/
// visibleOptionsButtons, which only care about the ones Tab can
// actually reach right now.
func (r *Root) optionsButtonList() []*tview.Button {
	specs := r.optionsButtonSpecs()
	out := make([]*tview.Button, len(specs))
	for i, spec := range specs {
		out[i] = *spec.button
	}
	return out
}

// optionsFocusRing is Tab's own stop order within the Options screen:
// the category list, the settings table, then each action button.
//
// A ring of its own rather than tview's built-in Flex focus handling,
// for the same reason CycleFocusShortcut exists for the main window:
// the order has to be deliberate and stable, and Tab has to wrap rather
// than dead-end on the last button.
func (r *Root) optionsFocusRing() []tview.Primitive {
	ring := []tview.Primitive{r.options.Categories, r.options.Table}
	for _, b := range r.visibleOptionsButtons() {
		ring = append(ring, b)
	}
	return ring
}

// cycleOptionsFocus moves focus one step around optionsFocusRing —
// forward for Tab, backward for Shift+Tab.
//
// Returns false when nothing in the ring currently has focus, which
// means the keystroke wasn't ours to consume (the Options screen isn't
// what's focused right now) and the caller should let it through
// untouched.
func (r *Root) cycleOptionsFocus(delta int) bool {
	ring := r.optionsFocusRing()
	for i, stop := range ring {
		if !stop.HasFocus() {
			continue
		}
		next := (i + delta) % len(ring)
		if next < 0 {
			next += len(ring) // Go's own % keeps the dividend's sign
		}
		r.app.SetFocus(ring[next])
		return true
	}
	return false
}

// captureOptionsKey is the Options screen's own shared key handling,
// installed on every widget in the focus ring: Tab/Shift+Tab move
// between them, Escape closes the screen.
//
// Escape here rather than relying on each widget's own DoneFunc because
// only some of them have one — a Button and a Table don't — and a
// screen where Escape works from three places out of six would be
// worse than one where it doesn't work at all.
func (r *Root) captureOptionsKey(event *tcell.EventKey) *tcell.EventKey {
	switch event.Key() {
	case tcell.KeyTab:
		if r.cycleOptionsFocus(1) {
			return nil
		}
	case tcell.KeyBacktab:
		if r.cycleOptionsFocus(-1) {
			return nil
		}
	case tcell.KeyEscape:
		r.closeOptions()
		return nil
	}
	return event
}

// captureOptionsPaneArrows moves between the two panes with the left and
// right arrow keys: Right from the categories into the settings, Left
// from the settings back to the categories.
//
// Tab already cycles the whole focus ring, but a two-pane screen with
// the categories physically to the left of the settings invites moving
// between them by pointing at them — per the user's own explicit
// request for cursor-key navigation of the categories. Up/Down keep
// their usual meaning inside whichever pane has focus, so this adds a
// way through the screen without taking one away.
//
// Left is deliberately inert on the categories pane (there's nothing
// further left) rather than wrapping around to the settings: an arrow
// key that jumps to the opposite side of the screen reads as a glitch,
// not a feature. Tab is the one that wraps.
func (r *Root) captureOptionsPaneArrows(event *tcell.EventKey) *tcell.EventKey {
	switch event.Key() {
	case tcell.KeyRight:
		if r.options.Categories.HasFocus() {
			r.app.SetFocus(r.options.Table)
			return nil
		}
	case tcell.KeyLeft:
		if r.options.Table.HasFocus() {
			r.app.SetFocus(r.options.Categories)
			return nil
		}
	}
	return event
}

// openOptions shows the Options screen, rebuilt from the settings
// currently in force.
func (r *Root) openOptions() {
	if r.options.Category < 0 || r.options.Category >= len(optionCategories()) {
		r.options.Category = 0
	}
	r.renderOptionCategories()
	r.renderOptions()
	// The whole layout is the overlay, not just the settings table:
	// captureOutsideClick closes an overlay on any click outside the
	// widget it was shown with, so registering only the table made a
	// click on the categories — or the buttons, or the title bar — count
	// as "outside" and shut the screen (a real report). Focus starts on
	// the category list, via the restore callback, exactly the way
	// Properties already registers its own full layout and then focuses
	// a field inside it — per the user's own explicit request: opening
	// the screen should land on "Appearance" selected on the left, not
	// already inside its settings on the right, so Right/Tab is what
	// actually moves you in rather than starting there automatically.
	r.showOverlayWithRestore(optionsPage, r.options.Layout, func() {
		r.app.SetFocus(r.options.Categories)
	})
	r.refreshConsigliereModelCacheIfSelected()
}

// refreshConsigliereModelCacheIfSelected triggers
// refreshConsigliereModelCache only when the "AI Consigliere" category
// is the one actually showing right now — called from openOptions
// (covers opening Options already positioned there, e.g. from a
// previous session in this same run) and from
// renderOptionCategories' own SetChangedFunc (covers navigating to it
// after Options is already open). Never unconditional: fetching a
// provider's model list because someone opened Options to change the
// color scheme would be a real, surprising network call for no reason
// the user could see.
func (r *Root) refreshConsigliereModelCacheIfSelected() {
	if cat, ok := r.currentOptionCategory(); ok && cat.name == "AI Consigliere" {
		r.refreshConsigliereModelCache()
	}
}

// closeOptions hides the Options screen. Nothing to save or discard —
// every change already took effect when it was made (see this file's
// own doc comment).
func (r *Root) closeOptions() {
	r.hideOverlay()
}

// renderOptionCategories fills the left-hand list. Rebuilt rather than
// kept in sync, the same as every other list in this package.
func (r *Root) renderOptionCategories() {
	// SetChangedFunc fires on Clear/AddItem too, which would re-enter
	// renderOptions mid-rebuild against a half-populated list — detach
	// it for the rebuild and restore it after, then set the selection
	// deliberately.
	r.options.Categories.SetChangedFunc(nil)
	r.options.Categories.Clear()
	for _, cat := range optionCategories() {
		r.options.Categories.AddItem(cat.name, "", 0, nil)
	}
	r.options.Categories.SetCurrentItem(r.options.Category)
	r.options.Categories.SetChangedFunc(func(index int, _, _ string, _ rune) {
		r.options.Category = index
		r.renderOptions()
		r.refreshConsigliereModelCacheIfSelected()
	})
}

// optionDisplayRow is one row of the settings table for a category —
// a real, editable setting, a subsection header separating a labeled
// group of settings from the ones before it, or a blank spacer row
// between two such sections (see optionSpec.section's own doc
// comment). Exactly one of blank/header is set for a non-option row;
// opt/optIndex are only meaningful when both are false/empty.
type optionDisplayRow struct {
	blank    bool
	header   string
	opt      optionSpec
	optIndex int
}

// isOption reports whether this row is a real, selectable setting
// rather than a header or a blank spacer — the one check optionAtRow
// and firstSelectableOptionsRow both need, kept in one place so they
// can't drift into checking different fields as more non-option row
// kinds are added.
func (dr optionDisplayRow) isOption() bool {
	return !dr.blank && dr.header == ""
}

// optionCategoryDisplayRows expands cat.options into the settings
// table's own row list: one header row wherever a run of options' own
// section differs from the option right before it — exactly once per
// contiguous run of the same non-empty section, not once per option in
// it — plus one blank spacer row between two consecutive sections (per
// the user's own explicit request), never before the first section in
// the category, since there's nothing above it there to separate from.
// A category with no sectioned options at all (every option.section ==
// "") produces exactly one display row per option, the original,
// header-and-spacer-free shape.
//
// r filters out any option whose own visible func reports false for the
// application's current state (see optionSpec.visible's own doc
// comment) — a row an option.section run skips this way is treated
// exactly as if it weren't in cat.options at all, so a whole section
// whose every option is currently hidden produces no header for it
// either. r == nil deliberately disables this filtering entirely
// (every option shown, regardless of visible) — used by the test-only
// optionRowByKey, which has to keep resolving against the complete,
// unfiltered catalog even for a row the live application state would
// currently hide.
func optionCategoryDisplayRows(r *Root, cat optionCategory) []optionDisplayRow {
	rows := make([]optionDisplayRow, 0, len(cat.options))
	sawSection := false
	for i, opt := range cat.options {
		if opt.visible != nil && r != nil && !opt.visible(r) {
			continue
		}
		if opt.section != "" && (i == 0 || cat.options[i-1].section != opt.section) {
			if sawSection {
				rows = append(rows, optionDisplayRow{blank: true})
			}
			rows = append(rows, optionDisplayRow{header: opt.section})
			sawSection = true
		}
		rows = append(rows, optionDisplayRow{opt: opt, optIndex: i})
	}
	return rows
}

// renderOptions fills the right-hand table with the selected category's
// settings: label, current value, where that value came from, and the
// info button — plus, wherever optionCategoryDisplayRows calls for one,
// a subsection header row (and, between two of them, a blank spacer
// row) of its own.
//
// A header or blank row's own cells are all explicitly
// SetSelectable(false): tview.Table's own arrow-key movement (see its
// own forward/backwards helpers, verified directly against tview's
// source rather than assumed) already skips a NotSelectable cell
// entirely on its own, so Up/Down never lands the cursor on either kind
// without any extra navigation logic needed here. Select(0, 0), used
// just below to recover from an out-of-range cursor, sets the cursor
// directly rather than skipping a non-selectable cell the way the arrow
// keys do — since a category's first row is a header whenever its very
// first option carries a section (see optionSpec.section's own doc
// comment, and the "General" section this app's own Behavior category
// uses), that fallback goes through firstSelectableOptionsRow instead
// of a bare Select(0, 0), rather than risk landing the cursor on a
// header it can never move off of with the arrow keys alone.
func (r *Root) renderOptions() {
	r.options.Table.Clear()
	r.renderOptionsButtons()

	categories := optionCategories()
	if r.options.Category < 0 || r.options.Category >= len(categories) {
		return
	}

	for row, dr := range optionCategoryDisplayRows(r, categories[r.options.Category]) {
		if dr.blank {
			r.options.Table.SetCell(row, optionsColLabel, tview.NewTableCell("").SetSelectable(false))
			r.options.Table.SetCell(row, optionsColValue, tview.NewTableCell("").SetSelectable(false))
			r.options.Table.SetCell(row, optionsColDefault, tview.NewTableCell("").SetSelectable(false))
			r.options.Table.SetCell(row, optionsColInfo, tview.NewTableCell("").SetSelectable(false))
			continue
		}
		if dr.header != "" {
			r.options.Table.SetCell(row, optionsColLabel,
				tview.NewTableCell(padRight(dr.header, optionsLabelWidth)).
					SetTextColor(r.theme.PlaceholderText).
					SetAttributes(tcell.AttrBold).
					SetSelectable(false))
			r.options.Table.SetCell(row, optionsColValue, tview.NewTableCell("").SetSelectable(false))
			r.options.Table.SetCell(row, optionsColDefault, tview.NewTableCell("").SetSelectable(false))
			r.options.Table.SetCell(row, optionsColInfo, tview.NewTableCell("").SetSelectable(false))
			continue
		}

		opt := dr.opt
		// The label column is given a generous fixed width rather than
		// being left to size itself: without it the value column starts
		// at a different place in every category, and switching
		// categories visibly jumps the whole layout sideways.
		labelCell := tview.NewTableCell(padRight(opt.label, optionsLabelWidth)).
			SetTextColor(r.theme.Text).
			SetSelectable(true)
		if opt.labelBackground != nil {
			bg := opt.labelBackground(r)
			labelCell.SetBackgroundColor(bg)
			// Its own SelectedStyle, so the cursor landing on this row
			// doesn't blank out the very color swatch the cell exists
			// to show — the one time it matters most, since renaming a
			// label only ever happens while its own row is selected.
			// The other three columns still take the table-wide
			// SetSelectedStyle normally (see setOptionsPaneFocused), so
			// the row is still visibly the cursor's.
			labelCell.SetSelectedStyle(tcell.StyleDefault.Background(bg).Foreground(r.theme.Text))
		}
		r.options.Table.SetCell(row, optionsColLabel, labelCell)

		display := r.optionValueDisplay(opt)
		if opt.restartHint {
			display += "  (on next start)"
		}
		r.options.Table.SetCell(row, optionsColValue,
			tview.NewTableCell(padRight(display, optionsValueWidth)).
				SetTextColor(r.theme.Text).
				SetSelectable(true))

		// Dimmed, and empty whenever the value already is the default:
		// this is context for the value beside it, not a value in its
		// own right, and a permanent marker on every row would be
		// noise. See optionDefaultHint.
		r.options.Table.SetCell(row, optionsColDefault,
			tview.NewTableCell(padRight(r.optionDefaultHint(opt), optionsDefaultWidth)).
				SetTextColor(r.theme.PlaceholderText).
				SetSelectable(true))

		r.options.Table.SetCell(row, optionsColInfo,
			tview.NewTableCell(optionsInfoGlyph).
				SetTextColor(r.theme.PlaceholderText).
				SetSelectable(true))
	}

	// Keep the cursor in range after a category switch shortened the
	// list under it.
	if row, _ := r.options.Table.GetSelection(); row >= r.options.Table.GetRowCount() {
		r.options.Table.Select(r.firstSelectableOptionsRow(), 0)
	}
}

// firstSelectableOptionsRow is the first row in the currently selected
// category that isn't a header or a blank spacer row — 0 for the common
// case (a category whose first option carries no section at all), the
// row right after a leading header for one that does (see
// optionCategoryDisplayRows).
func (r *Root) firstSelectableOptionsRow() int {
	cat, ok := r.currentOptionCategory()
	if !ok {
		return 0
	}
	for row, dr := range optionCategoryDisplayRows(r, cat) {
		if dr.isOption() {
			return row
		}
	}
	return 0
}

// setOptionsPaneFocused paints one pane's own selected-row highlight for
// the focus state it has just entered: FocusedBackground when it has
// keyboard focus, EditableBackground when it doesn't.
//
// The same "petrol means this is where keystrokes go right now"
// convention the rest of this app already follows — the main panel's own
// current row, every overlay title bar, every focused button. Without
// it, both panes highlight a row identically and nothing says which of
// them the arrow keys are actually driving.
//
// Takes the state explicitly rather than asking the widget, and takes
// the widget explicitly rather than checking both: see the wiring in
// newOptionsScreen for why either shortcut would be wrong.
func (r *Root) setOptionsPaneFocused(pane tview.Primitive, focused bool) {
	background := r.theme.InputBackground
	if focused {
		background = r.theme.SelectionBackground
	}
	style := tcell.StyleDefault.Background(background).Foreground(r.theme.TextColor)

	switch p := pane.(type) {
	case *tview.List:
		p.SetSelectedStyle(style)
	case *tview.Table:
		p.SetSelectedStyle(style)
	}
}

// optionValueDisplay renders one setting's current value for the table:
// a readable Yes/No for a boolean, an enum choice's own label rather
// than its config literal, and the raw value for everything else.
func (r *Root) optionValueDisplay(opt optionSpec) string {
	return r.renderOptionValue(opt, opt.value(r))
}

// renderOptionValue renders one literal value for opt the way the screen
// shows it — the radio glyph for a boolean, an enum choice's own label
// rather than its config literal, the raw text otherwise.
//
// Takes the value rather than reading the current one, so the default
// hint beside a changed setting is rendered in exactly the same
// vocabulary as the value it's being compared against (see
// optionDefaultHint) — a hint reading "default: false" next to a value
// reading "○" would make the reader do the translation themselves.
func (r *Root) renderOptionValue(opt optionSpec, value string) string {
	doc, ok := opt.doc()
	if ok && doc.Kind == config.KindBool {
		// The same filled/outline circle this app already uses for a
		// boolean everywhere else — the panel's own checkbox column and
		// the sed dialog's flag toggles (see checkboxText) — rather than
		// the words Yes/No, per the user's own explicit request that
		// every such toggle look identical throughout.
		return checkboxText(value == "true")
	}
	if opt.choices != nil {
		for _, c := range opt.choices(r) {
			if c.value == value {
				return c.label
			}
		}
	}
	return tview.Escape(value)
}

// optionDefaultHint is what the table shows beside a value: nothing at
// all while the value is the default, and "default: <value>" once it
// isn't.
//
// Replaces an earlier column that named where the value came from
// ("default" / "system-wide" / "changed by you"), which a real report
// rightly called out as both noise and misleading: toggling a setting
// twice puts the default value back, but the key stays in the config
// file, so that column went on claiming "changed by you" about a value
// that plainly wasn't changed any more. Comparing against the default
// can't drift that way — it describes the value on screen rather than
// the history behind it.
//
// The provenance itself is still worth knowing occasionally, and still
// shown, in the one place with room to explain it properly: the info
// window (see showOptionInfo).
// isConsigliereModelOrEffortKey reports whether key is one of the
// twelve per-provider "Model"/"Effort" rows (see
// consigliereModelOptionFor/consigliereEffortOptionFor in
// optioncatalog.go) — optionDefaultHint/showOptionInfo both need to
// single these out, regardless of which provider's own copy a given
// row is, to surface consigliere.ModelFetchErr.
func isConsigliereModelOrEffortKey(key string) bool {
	for _, provider := range []string{"anthropic", "openai", "deepseek", "gemini", "ollama", "custom"} {
		if key == consigliereModelEffortKeyFor(provider, "model") || key == consigliereModelEffortKeyFor(provider, "effort") {
			return true
		}
	}
	return false
}

func (r *Root) optionDefaultHint(opt optionSpec) string {
	// The Model/Effort rows' own live choices come from a background
	// fetch that can fail for reasons entirely outside this screen
	// (a key good enough for Reply but not for listing models, a rate
	// limit, a provider outage) — surfaced here rather than left
	// silent, since a failed fetch otherwise looks identical to a
	// provider that genuinely has nothing beyond its own default: both
	// show just "(default: ...)"/"(model default)", and nothing else
	// in this screen ever reads consigliere.ModelFetchErr (a real,
	// reported case of exactly that silent failure).
	if isConsigliereModelOrEffortKey(opt.key) {
		provider := r.settings.ConsigliereProvider
		if err, ok := r.consigliere.ModelFetchErr[provider]; ok {
			// Capped — a real provider error can run well past a
			// normal "default: ..." hint's own length (a real,
			// reported case: the Default column's own overflow pushed
			// the Info column, and everything after it, well past
			// where it's meant to sit). showOptionInfo's own "?"
			// popup has room for the rest; this is just the heads-up
			// that something needs it.
			return "model list fetch failed: " + tview.Escape(truncateRunes(err.Error(), 40))
		}
		// A fetch that returned no error but also no models is just as
		// silent otherwise: the provider's own response parsed fine
		// and simply listed nothing, which still leaves Model/Effort
		// stuck on just their own default with no visible reason why.
		if cached, ok := r.consigliere.ModelCache[provider]; ok && len(cached) == 0 {
			return "model list came back empty"
		}
	}
	doc, ok := opt.doc()
	if !ok || doc.Default == opt.value(r) {
		return ""
	}
	return "default: " + r.renderOptionValue(opt, doc.Default)
}

// settingOriginLabel renders where a setting's current value came from,
// for the info window (see optionDefaultHint on why it left the table).
func (r *Root) settingOriginLabel(key string) string {
	origin, ok := r.settingOrigins[key]
	if !ok {
		return config.OriginDefault.String()
	}
	return origin.String()
}

// currentOptionCategory is the category the left-hand list currently
// has selected.
func (r *Root) currentOptionCategory() (optionCategory, bool) {
	categories := optionCategories()
	if r.options.Category < 0 || r.options.Category >= len(categories) {
		return optionCategory{}, false
	}
	return categories[r.options.Category], true
}

// optionAtRow is the setting shown on one row of the settings table —
// false for a row out of range, or a subsection header/blank spacer row
// (see optionCategoryDisplayRows), neither of which has a setting of
// its own to activate or explain.
func (r *Root) optionAtRow(row int) (optionSpec, bool) {
	cat, ok := r.currentOptionCategory()
	if !ok {
		return optionSpec{}, false
	}
	rows := optionCategoryDisplayRows(r, cat)
	if row < 0 || row >= len(rows) || !rows[row].isOption() {
		return optionSpec{}, false
	}
	return rows[row].opt, true
}

// activateOptionRow is Enter (or a click) on a setting: change its
// value, by whichever means suits its kind.
func (r *Root) activateOptionRow(row int) {
	opt, ok := r.optionAtRow(row)
	if !ok {
		return
	}
	doc, _ := opt.doc()

	switch {
	case opt.secretAction != nil:
		opt.secretAction(r)
	case opt.action != nil:
		opt.action(r)
	case doc.Kind == config.KindBool:
		next := opt.value(r) != "true"
		if next && opt.confirmEnable != "" {
			// Only the false->true direction asks — turning a risk
			// back off needs no ceremony, only turning it on does
			// (see optionSpec.confirmEnable's own doc comment). A
			// scroll-to-acknowledge notice, not a one-line openConfirm
			// question — per the user's own explicit request that a
			// warning this real actually has to be read, not just
			// reflexively accepted.
			r.openScrollAcknowledgeNotice(opt.label, opt.confirmEnable, "Yes, I've read this — enable", func() {
				opt.apply(r, "true")
				r.renderOptions()
			})
			return
		}
		// Toggled in place — no dialog for a two-state value, since
		// picking from a list of exactly "Yes" and "No" is pure
		// ceremony.
		opt.apply(r, strconv.FormatBool(next))
		r.renderOptions()
	case opt.choices != nil:
		r.cycleOptionChoice(opt)
	default:
		r.editOptionValue(opt)
	}
}

// cycleOptionChoice advances an enum setting to its next value and
// applies it there and then.
//
// No intermediate picker dialog, per the user's own explicit request
// that every option be set immediately: activating the row *is* the
// change, exactly as it already is for a boolean, rather than opening a
// list to choose from and then confirming. For a color scheme that also
// means each step is visible at once, which is the only honest way to
// pick one — a scheme name says very little about what it looks like.
//
// Wraps around, so the list is reachable in either direction by going
// far enough, and an unrecognized current value (a hand-edited config
// naming a scheme that no longer exists) starts from the first choice
// rather than sticking.
func (r *Root) cycleOptionChoice(opt optionSpec) {
	choices := opt.choices(r)
	if len(choices) == 0 {
		return
	}

	next := 0
	current := opt.value(r)
	for i, c := range choices {
		if c.value == current {
			next = (i + 1) % len(choices)
			break
		}
	}

	// consigliereTypedEntrySentinel (consiglieremodels.go) never gets
	// applied by cycling through it — skipped straight past, wrapping
	// the same way the real carousel the user asked for would, rather
	// than popping the free-text input dialog mid-cycle. A real,
	// reported regression that was: cycling fast through several
	// values in a row landed on it unpredictably, and the dialog
	// opening right under a still-incoming burst of clicks/keypresses
	// was a real, reported freeze. Reaching it is now a deliberate,
	// separate action — see enterConsigliereModelOrEffortManually,
	// bound to its own key on this table — not a side effect of
	// cycling past it.
	for choices[next].value == consigliereTypedEntrySentinel {
		next = (next + 1) % len(choices)
	}

	opt.apply(r, choices[next].value)
	r.renderOptions()
}

// editOptionValue opens a one-line input for a setting typed rather than
// picked — currently the two integer trash limits.
//
// Enter commits, Escape discards: the one place in this screen where a
// value isn't applied the instant it changes, because applying every
// intermediate keystroke would mean typing "30" briefly sets 3.
func (r *Root) editOptionValue(opt optionSpec) {
	doc, _ := opt.doc()

	r.options.Input.SetLabel(" " + opt.label + ": ")
	r.options.Input.SetText(opt.value(r))
	if doc.Kind == config.KindInt {
		// Rejects a non-digit as it's typed, rather than accepting it
		// and reporting a parse failure on Enter.
		r.options.Input.SetAcceptanceFunc(tview.InputFieldInteger)
	} else {
		r.options.Input.SetAcceptanceFunc(nil)
	}

	r.options.Input.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyTab && opt.pathCompletion {
			// Tab's own usual meaning in this dialog — cancel without
			// applying, same as Escape — is suspended just for the
			// rows that opt in (see optionSpec.pathCompletion's own
			// doc comment); every other row keeps it.
			r.completeOptionsInputPath()
			return
		}
		if key == tcell.KeyEnter {
			value := strings.TrimSpace(r.options.Input.GetText())
			if opt.pathCompletion {
				resolved, ok := r.validateOptionsInputPath(value)
				if !ok {
					return // the rejection's own error is already shown; stay open to fix it
				}
				opt.apply(r, resolved)
				r.hideOverlay()
				r.renderOptions()
				return
			}
			if value != "" || opt.emptyMeansDefault {
				opt.apply(r, value)
			}
		}
		r.hideOverlay()
		r.renderOptions()
	})

	width := 48
	height := 1
	x, y := r.centeredOnScreen(width, height)
	x, y, width, height = r.clampToScreen(x, y, width, height)
	r.options.Input.SetRect(x, y, width, height)

	r.pushOverlay(optionsInputPage, r.options.Input, nil)
}

// validateOptionsInputPath validates value for a pathCompletion row's
// own commit: "" is always valid — it's how the file tier gets
// unset — anything else must resolve (via r.panel.resolvePath, so "~"
// and a path relative to the panel's own current directory both work
// the same way typing them into the panel's own path bar would) to a
// real, existing regular file. Returns the resolved, absolute path to
// persist on success, deliberately never the raw typed text: a
// relative value would otherwise keep meaning "whatever's at this
// name relative to wherever the panel happens to be" rather than one
// fixed file, and silently resolve to something different the next
// time the panel's own directory differs.
//
// On failure, shows the rejection itself (layered on top via
// showTransientErrorOverOverlay, not showError — see that function's
// own doc comment on why: showError's plain showOverlay would close
// this dialog, and Options underneath it, the exact overlay-stack bug
// already fixed once for the encrypted-key dialog) and returns
// ok=false, leaving this one open so the user can fix it rather than
// having a wrong value silently closed over.
func (r *Root) validateOptionsInputPath(value string) (resolved string, ok bool) {
	if value == "" {
		return "", true
	}
	resolved = r.panel.resolvePath(value)
	info, err := os.Stat(resolved)
	switch {
	case err != nil:
		r.showTransientErrorOverOverlay(fmt.Errorf("%s: %w", resolved, err))
		return "", false
	case info.IsDir():
		r.showTransientErrorOverOverlay(fmt.Errorf("%s is a directory, not a file", resolved))
		return "", false
	case !info.Mode().IsRegular():
		r.showTransientErrorOverOverlay(fmt.Errorf("%s is not a regular file", resolved))
		return "", false
	}
	return resolved, true
}

// completeOptionsInputPath is Tab's own action for a pathCompletion
// row's edit dialog — Panel.completions' own single-field shape (no
// row/col cursor math, unlike completeBashLine's multi-line case)
// needs nothing more than the field's current text.
func (r *Root) completeOptionsInputPath() {
	word := r.options.Input.GetText()
	matches := r.panel.completions(word)
	if len(matches) == 0 {
		return
	}
	completed := longestCommonPrefix(matches)
	if completed != word {
		r.options.Input.SetText(completed)
		return
	}
	if len(matches) == 1 {
		return // the one match is already exactly what's typed
	}
	r.openOptionsInputCompletionPicker(matches)
}

// openOptionsInputCompletionPicker is completeOptionsInputPath's own
// ambiguous-match case — openCompletionPicker's identical shape for
// r.options.Input instead of r.bashLine, anchored under the input
// field rather than bashLine's own cursor position. A plain
// pushOverlay, not pushOverlayReturningFocusTo: that one exists for
// the empty-stack case (see its own doc comment), which doesn't apply
// here — closing the picker reveals r.options.Input's own still-open
// pushOverlay frame underneath, whose default restore already
// refocuses it without any extra help.
func (r *Root) openOptionsInputCompletionPicker(matches []string) {
	r.picker.Clear()
	for _, m := range matches {
		match := m
		r.picker.AddItem(tview.Escape(completionBasename(match)), "", 0, func() {
			r.hideOverlay()
			r.options.Input.SetText(match)
		})
	}
	r.picker.SetDoneFunc(func() {
		r.hideOverlay()
	})

	width, height := listSize(r.picker)
	inputX, inputY, _, inputHeight := r.options.Input.GetRect()
	x, y, width, height := r.clampToScreen(inputX, inputY+inputHeight, width, height)
	r.picker.SetRect(x, y, width, height)
	r.picker.SetCurrentItem(0)
	r.picker.SetOffset(0, 0)

	r.pushOverlay(pickerPage, r.picker, nil)
}

// showOptionInfo opens the small centered window explaining one setting
// — the info button's own action.
//
// A real, focusable window rather than a hover tooltip, per the user's
// own explicit design: it's reachable without a mouse, it can hold more
// than a line, and it closes the same way everything else does (Escape,
// or a click outside it).
func (r *Root) showOptionInfo(opt optionSpec) {
	doc, _ := opt.doc()

	var b strings.Builder
	fmt.Fprintf(&b, "[::b]%s[::-]\n\n", opt.label)
	b.WriteString(opt.help)
	if opt.action != nil {
		// A one-off triggered action has no current value and no
		// config key at all (see optionSpec.action's own doc comment)
		// — the help text above is the whole explanation.
	} else if opt.secretAction != nil {
		// Never stored in the config file at all (see optionSpec's own
		// doc comment on secretAction) — "Config key"/"Default" would
		// both be misleading here, so this just shows where the live
		// value currently comes from.
		fmt.Fprintf(&b, "\n\n[::d]Currently:[::-] %s", tview.Escape(opt.value(r)))
	} else {
		fmt.Fprintf(&b, "\n\n[::d]Config key:[::-] %s", opt.key)
		fmt.Fprintf(&b, "\n[::d]Default:[::-] %s", doc.Default)
		fmt.Fprintf(&b, "\n[::d]Currently:[::-] %s (%s)", tview.Escape(opt.value(r)), r.settingOriginLabel(opt.key))
	}
	// The Default column's own hint truncates a model-list fetch
	// failure (see optionDefaultHint) — the full error belongs here
	// instead, the one place in this screen that already has room for
	// a long explanation.
	if isConsigliereModelOrEffortKey(opt.key) {
		if err, ok := r.consigliere.ModelFetchErr[r.settings.ConsigliereProvider]; ok {
			fmt.Fprintf(&b, "\n\n[::d]Model list fetch failed:[::-] %s", tview.Escape(err.Error()))
		}
	}
	b.WriteString("\n\n[::d]Escape or a click outside closes this.[::-]")

	r.options.Info.SetText(b.String())
	r.options.Info.SetDynamicColors(true)

	width, height := r.optionsInfoSize(b.String())
	x, y := r.centeredOnScreen(width, height)
	x, y, width, height = r.clampToScreen(x, y, width, height)
	r.options.Info.SetRect(x, y, width, height)

	r.pushOverlay(optionsInfoPage, r.options.Info, nil)
}

// optionsInfoSize picks the info window's own size: a fixed, readable
// column width, and a height derived from how many lines the text
// actually wraps to at that width.
//
// Measured rather than guessed — the help texts differ a lot in length,
// and a fixed height would either clip the long ones or leave the short
// ones mostly empty.
func (r *Root) optionsInfoSize(text string) (width, height int) {
	const contentWidth = 56
	const padding = 4 // SetBorderPadding's own 2 columns either side

	lines := 0
	for _, paragraph := range strings.Split(tview.Escape(text), "\n") {
		// Tag-aware, since the text carries [::b]/[::d] style tags that
		// occupy no columns on screen.
		w := tview.TaggedStringWidth(paragraph)
		lines += max(1, (w+contentWidth-1)/contentWidth)
	}
	return contentWidth + padding, lines + 2 // +2 for the top/bottom padding rows
}

// captureOptionsTableKey adds the settings table's own extra key: "?"
// opens the selected setting's explanation — the conventional
// "explain this" key in a list like this, and costs nothing the table
// itself was using.
func (r *Root) captureOptionsTableKey(event *tcell.EventKey) *tcell.EventKey {
	row, _ := r.options.Table.GetSelection()

	// Space changes the selected setting, the same as Enter — per the
	// user's own explicit request, and matching every other toggle in
	// this app, where Space has always been the second way to flip the
	// thing under the cursor (the panel's own checkbox column, every
	// button here — see spaceAlsoActivates).
	if event.Key() == tcell.KeyRune && event.Rune() == ' ' {
		r.activateOptionRow(row)
		return nil
	}

	// "m" opens the free-text entry directly on a row that offers one
	// (currently only Model/Effort — see
	// consigliereTypedEntrySentinel's own doc comment) — the
	// deliberate, separate action cycleOptionChoice's own doc comment
	// points to, now that reaching the sentinel by cycling just skips
	// past it instead. A no-op on any other row, same as "?" already
	// is on one with no help text.
	if event.Key() == tcell.KeyRune && event.Rune() == 'm' {
		if opt, ok := r.optionAtRow(row); ok && opt.choices != nil {
			for _, c := range opt.choices(r) {
				if c.value == consigliereTypedEntrySentinel {
					r.editOptionValue(opt)
					return nil
				}
			}
		}
		return event
	}

	if event.Rune() != '?' {
		return event
	}
	if opt, ok := r.optionAtRow(row); ok {
		r.showOptionInfo(opt)
	}
	return nil
}

// captureOptionsTableMouse routes a click on the info column to that
// setting's explanation, and a click anywhere else on a row to changing
// its value.
func (r *Root) captureOptionsTableMouse(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
	if action != tview.MouseLeftClick {
		return action, event
	}
	x, y := event.Position()
	if !r.options.Table.InRect(x, y) {
		return action, event
	}

	row, column := r.options.Table.CellAt(x, y)
	opt, ok := r.optionAtRow(row)
	if !ok {
		return action, event
	}
	// Select the clicked row first either way, so the cursor follows the
	// mouse the same as it does in the file panel.
	r.options.Table.Select(row, 0)

	if column == optionsColInfo {
		r.showOptionInfo(opt)
	} else {
		r.activateOptionRow(row)
	}
	return tview.MouseConsumed, nil
}

// Both resets ask first, through the same shared confirmation every
// other hard-to-undo action in this app goes through (see openConfirm in
// trash.go) rather than a dialog of their own: a reset discards work —
// possibly a long-tuned set of preferences — and, unlike every single
// setting change on this screen, there is no equally quick way back.
// Cancel is preselected, so a stray Enter can never trigger one.

// resetCurrentOptionCategory resets every setting in the category
// currently shown — "Reset category".
func (r *Root) resetCurrentOptionCategory() {
	cat, ok := r.currentOptionCategory()
	if !ok {
		return
	}
	// Named rather than "this category": the button sits under a pane
	// that may not be the one the reader is looking at.
	r.openConfirm(
		fmt.Sprintf("Reset every setting under %q to its default?", cat.name),
		"Yes, reset "+cat.name,
		func() { r.resetOptions(cat.options) },
	)
}

// resetAllOptions resets every setting in every category — "Reset all".
func (r *Root) resetAllOptions() {
	var all []optionSpec
	for _, cat := range optionCategories() {
		all = append(all, cat.options...)
	}
	r.openConfirm(
		fmt.Sprintf("Reset all %d settings, in every category, to their defaults?", len(all)),
		"Yes, reset everything",
		func() { r.resetOptions(all) },
	)
}

// resetOptions is the shared body of both reset buttons: stop
// overriding each of these settings, then apply whatever value that
// leaves in force.
//
// Applying afterwards matters — removing the key from the config file
// only changes what the *next* start would read. Feeding the resulting
// value back through the setting's own apply is what makes the reset
// visible immediately, on the same no-save-button terms as every other
// change here.
func (r *Root) resetOptions(options []optionSpec) {
	for _, opt := range options {
		if opt.secretAction != nil || opt.action != nil {
			// Not config-backed at all (see optionSpec.secretAction's
			// and optionSpec.action's own doc comments) — nothing for
			// "reset" to do.
			continue
		}
		value := r.resetSetting(opt.key)
		// Without persistence: the value being applied is precisely the
		// one that resetting produced, and writing it back would
		// re-create the key the reset just removed (see
		// applyWithoutPersisting).
		r.applyWithoutPersisting(func() { opt.apply(r, value) })
	}
	r.refreshSettingOrigins()
	r.renderOptions()
}

// refreshSettingOrigins re-reads which tier each setting's value
// currently comes from. Called after a reset, and after the config file
// has been edited externally (see editConfigFile).
func (r *Root) refreshSettingOrigins() {
	_, origins, _, _ := loadInitialSettings()
	r.settingOrigins = origins
}

// editConfigFile hands the user's own config file to their editor —
// the escape hatch for everything this screen doesn't offer.
//
// Creates the file first if it doesn't exist yet (see
// config.EnsureUserFile), so a first-time reader gets the full,
// commented-out listing of every available setting rather than an empty
// buffer. Re-reads everything afterwards, since an external edit can
// have changed anything.
func (r *Root) editConfigFile() {
	path := userConfigFilePath()
	if path == "" {
		r.showError(fmt.Errorf("no user config directory available to write a config file to"))
		return
	}
	if err := config.EnsureUserFile(path); err != nil {
		r.showError(fmt.Errorf("creating %s: %w", path, err))
		return
	}

	r.runEditor(path, 0)
	r.reloadSettingsFromDisk()
}

// reloadSettingsFromDisk re-reads both config tiers and puts whatever
// they now say into effect — after an external edit of the config file.
//
// Applies through the same per-setting apply functions a normal change
// goes through (see optioncatalog.go), rather than reaching into the
// application's state directly: an externally edited setting has to end
// up exactly as applied as one changed here.
func (r *Root) reloadSettingsFromDisk() {
	settings, origins, schemes, warnings := loadInitialSettings()
	r.settings = settings
	r.settingOrigins = origins
	r.colorSchemes = schemes

	r.applyWithoutPersisting(func() {
		for _, cat := range optionCategories() {
			for _, opt := range cat.options {
				if value, ok := settingValueByKey(settings, opt.key); ok {
					opt.apply(r, value)
				}
			}
		}
	})

	if len(warnings) > 0 {
		r.showError(fmt.Errorf("config: %s", strings.Join(warnings, "; ")))
	}
	r.renderOptions()
}

// duplicateColorScheme copies the active color scheme into the user's
// own colorschemes directory under a fresh name and opens it in their
// editor — "New color scheme".
//
// A copy rather than a blank file: a scheme has a lot of fields, and
// starting from the one currently on screen means every edit is a
// visible change to something already working, instead of a guess at
// what the field names are.
//
// This is also where hand-edited JSON genuinely belongs, as opposed to
// the settings themselves: schemes already are JSON files, and editing
// them in a real editor beats any control this screen could offer.
func (r *Root) duplicateColorScheme() {
	dir := config.UserColorSchemeDir()
	if dir == "" {
		r.showError(fmt.Errorf("no user config directory available to write a color scheme to"))
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		r.showError(fmt.Errorf("creating %s: %w", dir, err))
		return
	}

	source := config.FindColorScheme(r.colorSchemes, r.settings.ColorScheme)
	slug := r.freeColorSchemeSlug(dir, r.settings.ColorScheme)
	source.Name = source.Name + " (copy)"

	data, err := json.MarshalIndent(source, "", "  ")
	if err != nil {
		r.showError(fmt.Errorf("rendering the color scheme: %w", err))
		return
	}
	path := filepath.Join(dir, slug+".json")
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		r.showError(fmt.Errorf("writing %s: %w", path, err))
		return
	}

	r.runEditor(path, 0)
	r.reloadColorSchemes()
}

// freeColorSchemeSlug picks a filename stem in dir that isn't taken yet,
// starting from "<base>-copy" and counting up — so duplicating the same
// scheme twice produces two files rather than silently overwriting the
// first.
func (r *Root) freeColorSchemeSlug(dir, base string) string {
	if base == "" {
		base = "scheme"
	}
	candidate := base + "-copy"
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(dir, candidate+".json")); os.IsNotExist(err) {
			return candidate
		}
		candidate = fmt.Sprintf("%s-copy-%d", base, i)
	}
}

// reloadColorSchemes re-scans both colorschemes directories, so a scheme
// created or edited during this run shows up without a restart.
//
// Needed because schemes are otherwise only read once at startup (see
// loadInitialSettings) — which was fine when there was no way to create
// one from inside the application, and stopped being fine the moment
// duplicateColorScheme existed.
func (r *Root) reloadColorSchemes() {
	_, _, schemes, _ := loadInitialSettings()
	r.colorSchemes = schemes
	// Re-apply the active one: if it was the scheme just edited, its
	// colors have changed on disk and the running application is still
	// showing the old ones.
	r.applyThemeOnly(r.settings.ColorScheme)
	r.renderOptions()
}

// applyThemeOnly switches the running application to a color scheme
// without persisting the choice — the live-preview half of
// applyColorScheme (see its own doc comment for the persisting
// version).
//
// Split out for two callers that both need exactly this: the scheme
// picker's own preview-as-you-browse, and reloadColorSchemes repainting
// after an edit. Neither is a decision the user made about which scheme
// to use, so neither should touch the config file.
func (r *Root) applyThemeOnly(slug string) {
	r.applyTheme(config.FindColorScheme(r.colorSchemes, slug).Resolve())
}

// applyOptionsTheme themes the Options screen — split out of applyTheme
// (see its own doc comment) so this screen owns its own theming code
// the same way it owns everything else about its own widgets. Guarded:
// applyTheme also runs from NewRoot, before newOptionsScreen has built
// any of these.
func (r *Root) applyOptionsTheme(theme config.ResolvedTheme) {
	if r.options.Categories == nil {
		return
	}
	styleList(r.options.Categories, theme)

	r.options.Layout.SetBackgroundColor(theme.SurfaceBackground)
	r.options.Buttons.SetBackgroundColor(theme.SurfaceBackground)

	r.options.TitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.options.TitleBar.SetTextColor(theme.TextColor)
	r.options.Hint.SetBackgroundColor(theme.InputBackground)
	r.options.Hint.SetTextColor(theme.MutedTextColor)
	optionsHintText, hintSpans := buildListHint(theme, optionsHintEntries())
	r.options.Hint.SetText(optionsHintText)
	r.options.HintSpans = hintSpans

	r.options.Table.SetBackgroundColor(theme.SurfaceBackground)

	r.options.Info.SetBackgroundColor(theme.InputBackground)
	r.options.Info.SetTextColor(theme.TextColor)

	styleInput(r.options.Input, theme, true)
	r.options.Input.SetLabelColor(theme.TextColor)

	for _, b := range r.optionsButtonList() {
		styleButton(b, theme)
	}

	// Last, and deliberately after styleList above: that sets one
	// fixed FocusedBackground selection color, which is right for
	// every other list in this app but would erase the two panes'
	// own focus-dependent highlight (see setOptionsPaneFocused) —
	// a real bug, caught by reading the drawn colors back off a
	// screen. Re-derived from each pane's actual focus, which is
	// trustworthy here: applyTheme is never called from inside a
	// blur callback, the one place HasFocus lies.
	r.setOptionsPaneFocused(r.options.Categories, r.options.Categories.HasFocus())
	r.setOptionsPaneFocused(r.options.Table, r.options.Table.HasFocus())

	// Re-render: the table's own cell colors are baked in per cell
	// (see renderOptions), not looked up live at draw time.
	r.renderOptions()
}
