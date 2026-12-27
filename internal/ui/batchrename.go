package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/activitylog"
	"github.com/jagottsicher/breakthrough/internal/batchrename"
	"github.com/jagottsicher/breakthrough/internal/config"
	"github.com/jagottsicher/breakthrough/internal/fsops"
)

// The Batch Rename screen: a full-screen editor, replacing the context
// menu's old "Mass rename" placeholder — same overall shape as the
// Options screen (see optionsscreen.go), reused deliberately rather
// than invented fresh: a list of "steps" down the left plays the same
// role options.Categories does, and the selected step's own settings
// table on the right is rendered and driven exactly the same way
// options.Table is (see batchRenameField/batchRenameStep in
// batchrenamecatalog.go, the direct counterpart of optionSpec/
// optionCategory). Someone who has already used the Options screen
// needs to learn nothing new here.
//
// What's different from Options: there's no config file underneath, so
// nothing is written until "Rename" is actually pressed (and confirmed
// — see confirmApplyBatchRename), and the settings drive a live,
// always-visible preview table instead (see renderBatchRenamePreview) —
// this screen's whole reason to exist, per the user's own explicit
// request for "ordentliche previews".
//
// The actual name-transform/collision/apply logic lives in
// internal/batchrename, not here — this file only ever renders a
// batchrename.Rules and reads back what the widgets say to change on
// it, the same fsops-vs-ui split this project keeps everywhere else.

const (
	batchRenamePage       = "batch-rename"
	batchRenameInputPage  = "batch-rename-input"
	batchRenamePresetPage = "batch-rename-preset"

	// batchRenameFieldsHeight fits the widest step's own field count
	// (Numbering, at 6 rows) plus SetBorderPadding's top row and one
	// blank row before the help line — checked against a real render,
	// the same way sed.Layout's own fixed height was (see openSedReplace).
	batchRenameFieldsHeight = 8

	// batchRenamePresetSubdir is where presets live under the user's
	// own config directory (see config.UserDir) — its own subdirectory,
	// the same as colorschemes/, so the config directory's top level
	// stays one file per concern.
	batchRenamePresetSubdir = "rename-presets"

	// batchRenameFieldHelpHeight is the live per-field help line under
	// the fields table (see batchRenameField.help): three rows, so the
	// longest help text (the Template step's token cheat sheet) still
	// fits at the narrower widths the preview pane gets on a small
	// terminal, plus one blank row separating it from the preview
	// table's own header.
	batchRenameFieldHelpHeight = 4

	// batchRenameActiveMark/batchRenameInactiveMark prefix each step in
	// the left-hand list (see renderBatchRenameStepsList) — a filled
	// glyph for a step that currently changes something, the same width
	// in blanks otherwise, so the names stay aligned either way.
	batchRenameActiveMark   = "● "
	batchRenameInactiveMark = "  "
)

// batchRenameState holds the Batch Rename screen's widgets, the Preset
// overlay's own widgets, and this open's working state (steps,
// targets, pending/undo changes).
type batchRenameState struct {
	Layout         *tview.Flex
	TitleBar       *tview.TextView
	Hint           *tview.TextView
	StepsList      *tview.List
	FieldsTable    *tview.Table
	FieldHelp      *tview.TextView
	PreviewTable   *tview.Table
	Status         *tview.TextView
	Buttons        *tview.Flex
	ApplyBtn       *tview.Button
	SavePresetBtn  *tview.Button
	LoadPresetBtn  *tview.Button
	ResetBtn       *tview.Button
	CancelBtn      *tview.Button
	Input          *tview.InputField
	PresetList     *tview.List
	PresetTitleBar *tview.TextView
	PresetLayout   *tview.Flex
	PresetDir      string
	Step           int
	Rules          batchrename.Rules
	Targets        []string
	Excluded       map[string]bool
	PendingChanges []batchrename.Change
	Undo           []batchrename.Change
}

// newBatchRenameScreen builds the whole screen once, at startup — the
// same build-once/repopulate-on-open shape newOptionsScreen already
// uses.
func (r *Root) newBatchRenameScreen() {
	r.batch.StepsList = tview.NewList().ShowSecondaryText(false)
	r.batch.StepsList.SetHighlightFullLine(true)
	r.batch.StepsList.SetBorderPadding(1, 0, 1, 1)
	r.batch.StepsList.SetChangedFunc(func(index int, _, _ string, _ rune) {
		r.batch.Step = index
		r.renderBatchRenameFields()
	})

	r.batch.FieldsTable = tview.NewTable()
	r.batch.FieldsTable.SetBorders(false)
	r.batch.FieldsTable.SetBorderPadding(1, 0, 2, 1)
	r.batch.FieldsTable.SetSelectable(true, false) // whole rows: one field per row
	r.batch.FieldsTable.SetSelectedFunc(func(row, _ int) { r.activateBatchRenameFieldRow(row) })
	r.batch.FieldsTable.SetMouseCapture(r.captureBatchRenameFieldsMouse)
	r.batch.FieldsTable.SetSelectionChangedFunc(func(row, _ int) { r.renderBatchRenameFieldHelp(row) })

	// The live help line for whichever field is selected above (see
	// batchRenameField.help) — a TextView so a longer sentence wraps
	// instead of being cut off at the pane's width.
	r.batch.FieldHelp = tview.NewTextView()
	r.batch.FieldHelp.SetWrap(true)
	r.batch.FieldHelp.SetWordWrap(true)
	r.batch.FieldHelp.SetBorderPadding(0, 0, 2, 1)

	r.batch.PreviewTable = tview.NewTable()
	r.batch.PreviewTable.SetBorders(false)
	r.batch.PreviewTable.SetBorderPadding(1, 0, 2, 1)
	r.batch.PreviewTable.SetSelectable(true, false)
	r.batch.PreviewTable.SetMouseCapture(r.captureBatchRenamePreviewMouse)

	r.batch.Status = tview.NewTextView()
	r.batch.Status.SetWrap(false)

	r.batch.Buttons = r.newBatchRenameButtons()

	rightPane := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(r.batch.FieldsTable, batchRenameFieldsHeight, 0, true).
		AddItem(r.batch.FieldHelp, batchRenameFieldHelpHeight, 0, false).
		AddItem(r.batch.PreviewTable, 0, 1, false).
		AddItem(r.batch.Status, 1, 0, false).
		AddItem(r.batch.Buttons, 1, 0, false)

	body := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(r.batch.StepsList, optionsCategoryWidth, 0, false).
		AddItem(rightPane, 0, 1, true)

	r.batch.TitleBar = tview.NewTextView()
	r.batch.TitleBar.SetWrap(false)
	r.batch.TitleBar.SetText(" Batch Rename ")

	r.batch.Hint = tview.NewTextView()
	r.batch.Hint.SetWrap(false)
	r.batch.Hint.SetText(" ←/→ pane · ↑/↓ move · Enter/Space change · Tab next · Esc close │ Preview: Space skip · u/d move · n/p change · c/C conflict ")

	r.batch.Layout = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(r.batch.TitleBar, 1, 0, false).
		AddItem(body, 0, 1, true).
		AddItem(r.batch.Hint, 1, 0, false)

	// One shared input field for a typed value, the same
	// one-widget-reused-per-edit pattern r.options.Input already follows
	// (see editOptionValue's own doc comment). Enum fields need no
	// widget of their own — activating the row cycles them in place
	// (see cycleBatchRenameChoice).
	r.batch.Input = tview.NewInputField()

	// Shared Tab/Escape handling (see captureBatchRenameKey), plus the
	// left/right pane arrows (see captureBatchRenamePaneArrows) — the
	// same two-layer chain newOptionsScreen wires onto its own two
	// panes.
	r.batch.StepsList.SetInputCapture(chainKeyCaptures(r.captureBatchRenameKey, r.captureBatchRenamePaneArrows))
	r.batch.FieldsTable.SetInputCapture(chainKeyCaptures(r.captureBatchRenameKey,
		chainKeyCaptures(r.captureBatchRenamePaneArrows, r.captureBatchRenameFieldsTableKey)))
	r.batch.PreviewTable.SetInputCapture(chainKeyCaptures(r.captureBatchRenameKey, r.captureBatchRenamePreviewKey))

	// The preset picker (see openBatchRenamePresetPicker) — a list plus
	// its own title bar, the same shape as the tab switcher, rebuilt on
	// every open from what's on disk.
	r.batch.PresetList = tview.NewList().ShowSecondaryText(false)
	r.batch.PresetList.SetHighlightFullLine(true)
	r.batch.PresetList.SetBorderPadding(0, 0, 1, 1)
	r.batch.PresetList.SetInputCapture(r.captureBatchRenamePresetKey)
	r.batch.PresetList.SetDoneFunc(func() { r.hideOverlay() })
	r.batch.PresetTitleBar = newPlainTitleBar("Load preset  (Enter: load · d: delete · Esc: close)")
	r.batch.PresetLayout = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(r.batch.PresetTitleBar, 1, 0, false).
		AddItem(r.batch.PresetList, 0, 1, true)

	// Visible focus, driven by the focus events themselves rather than
	// re-derived at Draw time — see setOptionsPaneFocused's own doc
	// comment (in optionsscreen.go, shared verbatim here) for why.
	r.batch.StepsList.SetFocusFunc(func() { r.setOptionsPaneFocused(r.batch.StepsList, true) })
	r.batch.StepsList.SetBlurFunc(func() { r.setOptionsPaneFocused(r.batch.StepsList, false) })
	r.batch.FieldsTable.SetFocusFunc(func() { r.setOptionsPaneFocused(r.batch.FieldsTable, true) })
	r.batch.FieldsTable.SetBlurFunc(func() { r.setOptionsPaneFocused(r.batch.FieldsTable, false) })
	r.setOptionsPaneFocused(r.batch.StepsList, false)
	r.setOptionsPaneFocused(r.batch.FieldsTable, false)
}

// newBatchRenameButtons builds the row of screen-wide actions under the
// preview: Rename actually does it (after confirming — see
// confirmApplyBatchRename), Save/Load preset keep and bring back a
// whole pipeline by name (see openBatchRenameSavePreset/
// openBatchRenamePresetPicker), Reset all steps clears every field back
// to its no-op zero value without closing the screen (nothing has been
// written to disk yet, so unlike the Options screen's own resets this
// needs no confirmation of its own), Cancel discards everything and
// closes.
func (r *Root) newBatchRenameButtons() *tview.Flex {
	type buttonSpec struct {
		button **tview.Button
		label  string
		action func()
	}
	specs := []buttonSpec{
		{&r.batch.ApplyBtn, "Rename", r.confirmApplyBatchRename},
		{&r.batch.SavePresetBtn, "Save preset...", r.openBatchRenameSavePreset},
		{&r.batch.LoadPresetBtn, "Load preset...", r.openBatchRenamePresetPicker},
		{&r.batch.ResetBtn, "Reset all steps", r.resetBatchRenameSteps},
		{&r.batch.CancelBtn, "Cancel", r.closeBatchRename},
	}
	row := tview.NewFlex().SetDirection(tview.FlexColumn)
	for _, spec := range specs {
		b := tview.NewButton(spec.label)
		b.SetSelectedFunc(spec.action)
		b.SetInputCapture(chainKeyCaptures(r.captureBatchRenameKey, spaceAlsoActivates(spec.action)))
		*spec.button = b
		row.AddItem(b, 0, tview.TaggedStringWidth(spec.label), false) // by label length, see renderOptionsButtons
	}
	return row
}

// batchRenameButtonList is the button row's own fixed order — shared by
// its construction and by the focus ring below, the same reasoning
// optionsButtonList already documents.
func (r *Root) batchRenameButtonList() []*tview.Button {
	return []*tview.Button{r.batch.ApplyBtn, r.batch.SavePresetBtn, r.batch.LoadPresetBtn, r.batch.ResetBtn, r.batch.CancelBtn}
}

// batchRenameFocusRing is Tab's own stop order: the steps list, the
// current step's fields, the preview (so a long selection can be
// scrolled without a mouse), then each action button.
func (r *Root) batchRenameFocusRing() []tview.Primitive {
	ring := []tview.Primitive{r.batch.StepsList, r.batch.FieldsTable, r.batch.PreviewTable}
	return append(ring, batchRenameButtonPrimitives(r)...)
}

func batchRenameButtonPrimitives(r *Root) []tview.Primitive {
	buttons := r.batchRenameButtonList()
	primitives := make([]tview.Primitive, len(buttons))
	for i, b := range buttons {
		primitives[i] = b
	}
	return primitives
}

// cycleBatchRenameFocus moves focus one step around
// batchRenameFocusRing — forward for Tab, backward for Shift+Tab. See
// cycleOptionsFocus (optionsscreen.go) for the identical reasoning this
// mirrors.
func (r *Root) cycleBatchRenameFocus(delta int) bool {
	ring := r.batchRenameFocusRing()
	for i, stop := range ring {
		if !stop.HasFocus() {
			continue
		}
		next := (i + delta) % len(ring)
		if next < 0 {
			next += len(ring)
		}
		r.app.SetFocus(ring[next])
		return true
	}
	return false
}

// captureBatchRenameKey is this screen's own shared key handling,
// installed on every widget in the focus ring — see captureOptionsKey
// for the identical reasoning (Tab/Shift+Tab cycle, Escape closes,
// centralized here since a Button/Table has no DoneFunc of its own).
func (r *Root) captureBatchRenameKey(event *tcell.EventKey) *tcell.EventKey {
	switch event.Key() {
	case tcell.KeyTab:
		if r.cycleBatchRenameFocus(1) {
			return nil
		}
	case tcell.KeyBacktab:
		if r.cycleBatchRenameFocus(-1) {
			return nil
		}
	case tcell.KeyEscape:
		r.closeBatchRename()
		return nil
	}
	return event
}

// captureBatchRenamePaneArrows moves between the steps list and its
// fields table with the left/right arrow keys — see
// captureOptionsPaneArrows for the identical reasoning (including why
// Left is deliberately inert on the steps list rather than wrapping).
func (r *Root) captureBatchRenamePaneArrows(event *tcell.EventKey) *tcell.EventKey {
	switch event.Key() {
	case tcell.KeyRight:
		if r.batch.StepsList.HasFocus() {
			r.app.SetFocus(r.batch.FieldsTable)
			return nil
		}
	case tcell.KeyLeft:
		if r.batch.FieldsTable.HasFocus() {
			r.app.SetFocus(r.batch.StepsList)
			return nil
		}
	}
	return event
}

// captureBatchRenameFieldsTableKey adds Space as a second way to
// activate the selected field — the same convention every other toggle
// in this app follows (see captureOptionsTableKey).
func (r *Root) captureBatchRenameFieldsTableKey(event *tcell.EventKey) *tcell.EventKey {
	if event.Key() == tcell.KeyRune && event.Rune() == ' ' {
		row, _ := r.batch.FieldsTable.GetSelection()
		r.activateBatchRenameFieldRow(row)
		return nil
	}
	return event
}

// captureBatchRenameFieldsMouse routes a click anywhere on a field's row
// to changing its value — see captureOptionsTableMouse, simpler here
// since there's no separate info column to route around.
func (r *Root) captureBatchRenameFieldsMouse(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
	if action != tview.MouseLeftClick {
		return action, event
	}
	x, y := event.Position()
	if !r.batch.FieldsTable.InRect(x, y) {
		return action, event
	}
	row, _ := r.batch.FieldsTable.CellAt(x, y)
	if _, ok := r.batchRenameFieldAtRow(row); !ok {
		return action, event
	}
	r.batch.FieldsTable.Select(row, 0)
	r.activateBatchRenameFieldRow(row)
	return tview.MouseConsumed, nil
}

// errBatchRenameEmptyFolder is shown when expandLoneDirectoryTarget's
// sole directory target turns out to have nothing inside it to rename.
var errBatchRenameEmptyFolder = errors.New("batch rename: this folder has no entries to rename")

// expandLoneDirectoryTarget turns a single directory target into its own
// immediate contents (one level, not recursive): applying Batch Rename
// to exactly one folder renames the files and subfolders inside it,
// rather than the folder itself — a single-item rename that made the
// whole screen look unusable on a folder (see feedback_list.txt). A
// folder that's part of a larger selection, or that isn't the sole
// target, is left as-is: renaming several folders' own names in one
// pass is still a legitimate use of this screen.
//
// Hidden entries are included or excluded exactly as the panel
// currently shows them (see Panel.showHidden), so what ends up in the
// preview table matches what's already visible.
func (r *Root) expandLoneDirectoryTarget(targets []string) ([]string, error) {
	if len(targets) != 1 {
		return targets, nil
	}
	info, err := os.Stat(targets[0])
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return targets, nil
	}

	entries, err := fsops.ListDir(targets[0])
	if err != nil {
		return nil, err
	}
	if !r.panel.showHidden {
		entries = filterHidden(entries)
	}
	if len(entries) == 0 {
		return nil, errBatchRenameEmptyFolder
	}

	expanded := make([]string, len(entries))
	for i, e := range entries {
		expanded[i] = filepath.Join(targets[0], e.Name)
	}
	return expanded, nil
}

// openBatchRename is the context menu's "Batch rename": opens the
// screen fresh, for the current checkbox selection (or the current
// row) — the same target-gathering fallback Sed Replace/Move to
// Trash/Remove all already share (see selectedOrCurrentPaths) — except
// a lone directory target is expanded into its own contents first (see
// expandLoneDirectoryTarget).
//
// Always starts from a blank Rules{} rather than remembering the last
// session's own settings: a stale "Find: vacation" silently applied to
// a completely different selection is a much worse surprise than
// having to re-enter a pipeline that was actually meant for the files
// it was built against.
func (r *Root) openBatchRename() {
	targets, ok := r.batchRenameTargets()
	if !ok {
		return
	}
	r.openBatchRenameWithRules(targets, batchrename.Rules{})
}

// openBatchRenamePrefix is the context menu's "Batch rename ▸ Prefix…"
// — a one-field shortcut into the exact same wizard and engine
// openBatchRename opens, not a second rename path: it just starts the
// Template step pre-filled with "<prefix>{name}" instead of making the
// user walk Left/Down×3/Right/Enter to reach that step by hand (13
// keystrokes, live-measured in tmux, to prefix a selection by hand —
// see feature_ideas.txt's own Ablaufplan entry). A prefix that happens
// to contain a literal "{token}" expands exactly as it would if typed
// directly into the Template field — the same behavior Template
// already has, not a new quirk this adds.
func (r *Root) openBatchRenamePrefix() {
	targets, ok := r.batchRenameTargets()
	if !ok {
		return
	}
	r.openPrompt("Prefix:", "", func(prefix string) {
		r.openBatchRenameWithRules(targets, batchrename.Rules{Template: prefix + "{name}"})
	})
}

// batchRenameTargets is openBatchRename/openBatchRenamePrefix's shared
// guard-and-target resolution — identical for both, since the quick
// action only shortens what happens *inside* the wizard, never which
// files it opens for.
func (r *Root) batchRenameTargets() ([]string, bool) {
	if r.panel.inArchiveView() {
		r.showError(errNotSupportedInArchive)
		return nil, false
	}
	if r.panel.isRemote() {
		r.showError(errNotSupportedRemote)
		return nil, false
	}
	targets := r.selectedOrCurrentPaths()
	if len(targets) == 0 {
		return nil, false
	}
	targets, err := r.expandLoneDirectoryTarget(targets)
	if err != nil {
		r.showError(err)
		return nil, false
	}
	return targets, true
}

// openBatchRenameWithRules is openBatchRename's own setup, shared with
// openBatchRenamePrefix — same screen, same engine, just a different
// starting point for Rules. A non-empty starting Template (the quick-
// action path) lands keyboard focus on the live preview instead of the
// fields table, so the result of the one field already filled in is
// the first thing seen, rather than the field that produced it.
func (r *Root) openBatchRenameWithRules(targets []string, rules batchrename.Rules) {
	r.batch.Targets = targets
	r.batch.Excluded = map[string]bool{}
	r.batch.Rules = rules
	r.batch.Step = 0
	if r.batch.PresetDir == "" {
		if dir := config.UserDir(); dir != "" {
			r.batch.PresetDir = filepath.Join(dir, batchRenamePresetSubdir)
		}
	}

	r.renderBatchRenameStepsList()
	r.renderBatchRenameFields()
	r.batch.PreviewTable.Select(1, 0) // top of this selection, not wherever the last one's cursor was left
	r.renderBatchRenamePreview()

	focus := r.batch.FieldsTable
	if rules.Template != "" {
		focus = r.batch.PreviewTable
	}

	// The whole layout is the overlay, not just the fields table — the
	// same fix captureOutsideClick's own doc comment on openOptions
	// documents: registering a narrower widget makes a click on the
	// steps list, the preview, or the buttons count as "outside" and
	// close the screen.
	//
	// Restores to the fields table (or, from the Prefix quick action,
	// the preview — see focus above), not the steps list: this same
	// callback also fires when a *nested* overlay closes (the typed-
	// value editor — see editBatchRenameField), and every field lives
	// on the fields table, never on the steps list — a real bug, caught
	// live: committing a value with Enter silently landed keyboard focus
	// back on the steps list, so the very next Down arrow moved between
	// steps instead of between that step's own fields.
	r.showOverlayWithRestore(batchRenamePage, r.batch.Layout, func() {
		r.app.SetFocus(focus)
	})
}

// closeBatchRename hides the screen. Nothing to save or discard —
// nothing was ever written; see confirmApplyBatchRename for the one
// path that actually touches disk.
func (r *Root) closeBatchRename() {
	r.hideOverlay()
}

// renderBatchRenameStepsList fills the left-hand list — rebuilt rather
// than kept in sync, the same as renderOptionCategories.
func (r *Root) renderBatchRenameStepsList() {
	r.batch.StepsList.SetChangedFunc(nil)
	r.batch.StepsList.Clear()
	for _, step := range batchRenameSteps() {
		r.batch.StepsList.AddItem(batchRenameStepLabel(step, r.batch.Rules), "", 0, nil)
	}
	r.batch.StepsList.SetCurrentItem(r.batch.Step)
	r.batch.StepsList.SetChangedFunc(func(index int, _, _ string, _ rune) {
		r.batch.Step = index
		r.renderBatchRenameFields()
	})
}

// batchRenameStepLabel is a step's list entry: its name, prefixed with
// batchRenameActiveMark while it actually changes something under
// rules (see batchRenameStep.active), the same width in blanks
// otherwise — so which parts of the pipeline are in play is readable
// from the list alone.
func batchRenameStepLabel(step batchRenameStep, rules batchrename.Rules) string {
	if step.active != nil && step.active(rules) {
		return batchRenameActiveMark + step.name
	}
	return batchRenameInactiveMark + step.name
}

// refreshBatchRenameStepMarks re-labels the left-hand list in place so
// each step's active mark tracks the rules as they're edited — in
// place rather than a full rebuild, so neither the list's selection
// nor its changed func fire from a mere value edit on the right.
func (r *Root) refreshBatchRenameStepMarks() {
	for i, step := range batchRenameSteps() {
		if i >= r.batch.StepsList.GetItemCount() {
			break
		}
		r.batch.StepsList.SetItemText(i, batchRenameStepLabel(step, r.batch.Rules), "")
	}
}

// renderBatchRenameFieldHelp shows the help text of the field on row
// of the fields table (see batchRenameField.help) — called on every
// selection change there, and by renderBatchRenameFields for whatever
// row ends up selected after a rebuild.
func (r *Root) renderBatchRenameFieldHelp(row int) {
	f, ok := r.batchRenameFieldAtRow(row)
	if !ok {
		r.batch.FieldHelp.SetText("")
		return
	}
	r.batch.FieldHelp.SetText(f.help)
}

// currentBatchRenameStep is the step the left-hand list currently has
// selected.
func (r *Root) currentBatchRenameStep() (batchRenameStep, bool) {
	steps := batchRenameSteps()
	if r.batch.Step < 0 || r.batch.Step >= len(steps) {
		return batchRenameStep{}, false
	}
	return steps[r.batch.Step], true
}

// batchRenameFieldAtRow is the field shown on one row of the fields
// table.
func (r *Root) batchRenameFieldAtRow(row int) (batchRenameField, bool) {
	step, ok := r.currentBatchRenameStep()
	if !ok || row < 0 || row >= len(step.fields) {
		return batchRenameField{}, false
	}
	return step.fields[row], true
}

// renderBatchRenameFields fills the right-hand table with the selected
// step's own fields: label and current value — no info column, unlike
// Options' own table; the per-field explanation lives in the help line
// under the table instead (see renderBatchRenameFieldHelp), always
// visible for whichever row is selected.
func (r *Root) renderBatchRenameFields() {
	r.batch.FieldsTable.Clear()

	step, ok := r.currentBatchRenameStep()
	if !ok {
		r.renderBatchRenameFieldHelp(-1)
		return
	}
	for row, f := range step.fields {
		r.batch.FieldsTable.SetCell(row, 0,
			tview.NewTableCell(padRight(f.label, optionsLabelWidth)).
				SetTextColor(r.theme.Text).
				SetSelectable(true))
		r.batch.FieldsTable.SetCell(row, 1,
			tview.NewTableCell(r.batchRenameFieldDisplay(f)).
				SetTextColor(r.theme.Text).
				SetSelectable(true))
	}

	if row, _ := r.batch.FieldsTable.GetSelection(); row >= r.batch.FieldsTable.GetRowCount() {
		r.batch.FieldsTable.Select(0, 0)
	}
	row, _ := r.batch.FieldsTable.GetSelection()
	r.renderBatchRenameFieldHelp(row)
}

// batchRenameFieldDisplay renders one field's current value the way the
// table shows it: the shared radio glyph for a boolean (see
// checkboxText), an enum choice's own label rather than its stored
// value, the raw text otherwise — the same rendering rules
// renderOptionValue already applies for the Options screen.
func (r *Root) batchRenameFieldDisplay(f batchRenameField) string {
	value := f.value(r)
	switch f.kind {
	case brFieldBool:
		return checkboxText(value == "true")
	case brFieldEnum:
		for _, c := range f.choices(r) {
			if c.value == value {
				return c.label
			}
		}
	}
	return tview.Escape(value) // "[a-z]" is an ordinary thing to type here
}

// activateBatchRenameFieldRow is Enter, Space, or a click on a field:
// change its value, by whichever means suits its kind — the same
// three-way split activateOptionRow already makes.
func (r *Root) activateBatchRenameFieldRow(row int) {
	f, ok := r.batchRenameFieldAtRow(row)
	if !ok {
		return
	}
	switch f.kind {
	case brFieldBool:
		f.apply(r, strconv.FormatBool(f.value(r) != "true"))
		r.renderBatchRenameFields()
	case brFieldEnum:
		r.cycleBatchRenameChoice(f)
	default:
		r.editBatchRenameField(f)
	}
}

// cycleBatchRenameChoice advances an enum field to its next value and
// applies it there and then — no intermediate picker, the same
// immediate-effect convention cycleOptionChoice already establishes.
func (r *Root) cycleBatchRenameChoice(f batchRenameField) {
	choices := f.choices(r)
	if len(choices) == 0 {
		return
	}

	next := 0
	current := f.value(r)
	for i, c := range choices {
		if c.value == current {
			next = (i + 1) % len(choices)
			break
		}
	}

	f.apply(r, choices[next].value)
	r.renderBatchRenameFields()
}

// editBatchRenameField opens a one-line input for a field typed rather
// than picked (Find/Replace with, the trim/numbering counts, the
// extension's "Set to" value) — see editOptionValue for the identical
// reasoning (Enter commits, Escape discards).
func (r *Root) editBatchRenameField(f batchRenameField) {
	r.batch.Input.SetLabel(" " + f.label + ": ")
	r.batch.Input.SetText(f.value(r))
	if f.kind == brFieldInt {
		r.batch.Input.SetAcceptanceFunc(tview.InputFieldInteger)
	} else {
		r.batch.Input.SetAcceptanceFunc(nil)
	}

	r.batch.Input.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter {
			f.apply(r, r.batch.Input.GetText())
		}
		r.hideOverlay()
		r.renderBatchRenameFields()
	})

	width, height := 56, 1
	x, y := r.centeredOnScreen(width, height)
	x, y, width, height = r.clampToScreen(x, y, width, height)
	r.batch.Input.SetRect(x, y, width, height)

	r.pushOverlay(batchRenameInputPage, r.batch.Input, nil)
}

// renderBatchRenamePreview is this screen's whole reason to exist: a
// live, always-visible Old name/New name table over every target, run
// fresh from batchrename.Plan on every single field change (see
// batchRenameField's own apply functions) — no explicit "Preview"
// button to press first, unlike Sed Replace's own dialog, since a
// rename has no file content to read and no meaningful delay to hide
// behind an extra click.
//
// Deliberately shows every target, not just the ones that would
// change (unlike Plan's own PlanResult, and unlike sedPreviewRows'
// identical convention for content changes) — the whole selection's
// outcome, changed or not, is what someone reviewing a batch of
// possibly a few hundred files actually wants to see in one place
// before pressing Rename, per the user's own explicit request for "a
// proper preview".
func (r *Root) renderBatchRenamePreview() {
	// Every field edit lands here (see the builders in
	// batchrenamecatalog.go), so this is also where the step marks on
	// the left get to follow the rules.
	r.refreshBatchRenameStepMarks()

	selectedRow, _ := r.batch.PreviewTable.GetSelection()
	r.batch.PreviewTable.Clear()

	header := func(col int, text string) {
		r.batch.PreviewTable.SetCell(0, col, tview.NewTableCell(text).
			SetTextColor(r.theme.Text).SetAttributes(tcell.AttrBold).SetSelectable(false))
	}
	header(0, " ")
	header(1, "Name")
	header(2, "New name")
	header(3, "Note")
	r.batch.PreviewTable.SetFixed(1, 0)

	// The preview lists every target in counting order (see
	// batchrename.Ordered) — so "the order the preview shows" and "the
	// order the numbers are handed out" are always the same thing — but
	// only the rows still ticked go into Plan at all, so an unticked
	// row neither renames nor takes a number.
	targets, included := r.batchRenamePlanInputs()
	result := batchrename.Plan(included, r.batch.Rules)
	r.batch.PendingChanges = result.Changes

	changedTo := make(map[string]string, len(result.Changes))
	for _, c := range result.Changes {
		changedTo[c.From] = c.To
	}
	problemReason := make(map[string]string, len(result.Problems))
	for _, p := range result.Problems {
		problemReason[p.Path] = p.Reason
	}

	changing, conflicts, skipped := 0, 0, 0
	for i, path := range targets {
		name := filepath.Base(path)
		row := i + 1

		color := r.theme.PlaceholderText // dimmer: this row isn't changing, same role skipped/unchanged rows already have elsewhere
		newName := name
		note := "(unchanged)"

		switch {
		case r.batch.Excluded[path]:
			newName = "—"
			note = "(skipped)"
			skipped++
		case problemReason[path] != "":
			color = r.theme.EntryError // the same color a broken symlink gets — something is wrong here
			newName = "—"
			note = problemReason[path]
			conflicts++
		case changedTo[path] != "":
			color = r.theme.Text
			newName = filepath.Base(changedTo[path])
			note = ""
			changing++
		}

		r.batch.PreviewTable.SetCell(row, 0, tview.NewTableCell(checkboxText(!r.batch.Excluded[path])).SetTextColor(color).SetReference(path))
		r.batch.PreviewTable.SetCell(row, 1, tview.NewTableCell(tview.Escape(name)).SetTextColor(color))
		r.batch.PreviewTable.SetCell(row, 2, tview.NewTableCell(tview.Escape(newName)).SetTextColor(color))
		r.batch.PreviewTable.SetCell(row, 3, tview.NewTableCell(tview.Escape(note)).SetTextColor(color))
	}

	if len(targets) == 0 {
		r.batch.PreviewTable.SetCell(1, 0, tview.NewTableCell("Nothing selected.").SetTextColor(r.theme.PlaceholderText).SetSelectable(false))
	}
	// Keep the cursor where it was (a Space or u/d on row 7 shouldn't
	// yank the view back to the top), clamped to what's there now.
	if selectedRow < 1 {
		selectedRow = 1
	}
	if last := r.batch.PreviewTable.GetRowCount() - 1; selectedRow > last {
		selectedRow = last
	}
	r.batch.PreviewTable.Select(selectedRow, 0)

	unchanged := len(targets) - changing - conflicts - skipped
	r.batch.Status.SetText(fmt.Sprintf(" %d changing · %d unchanged · %d conflict(s) · %d skipped", changing, unchanged, conflicts, skipped))
}

// batchRenamePlanInputs is every target in the order the preview shows
// them (see batchrename.Ordered), and the subset of those still ticked
// — the paths actually handed to Plan, in the order it numbers them.
func (r *Root) batchRenamePlanInputs() (shown, included []string) {
	shown = batchrename.Ordered(r.batch.Targets, r.batch.Rules)
	included = make([]string, 0, len(shown))
	for _, p := range shown {
		if !r.batch.Excluded[p] {
			included = append(included, p)
		}
	}
	return shown, included
}

// batchRenamePreviewPathAt is the target shown on row of the preview
// table (stored on its checkbox cell by renderBatchRenamePreview), or
// "" for the header/an empty table.
func (r *Root) batchRenamePreviewPathAt(row int) string {
	cell := r.batch.PreviewTable.GetCell(row, 0)
	if cell == nil {
		return ""
	}
	path, _ := cell.GetReference().(string)
	return path
}

// batchRenamePreviewRowKind classifies row of the preview for the jump
// keys (see captureBatchRenamePreviewKey): "change" for a row that
// renames, "conflict" for one Plan refused, "" otherwise.
func (r *Root) batchRenamePreviewRowKind(row int) string {
	cell := r.batch.PreviewTable.GetCell(row, 3)
	if cell == nil {
		return ""
	}
	switch cell.Text {
	case "":
		return "change"
	case "(unchanged)", "(skipped)":
		return ""
	default:
		return "conflict"
	}
}

// jumpBatchRenamePreview moves the preview cursor to the next (delta
// +1) or previous (delta -1) row of the given kind, wrapping around —
// so a long selection can be reviewed change by change, or conflict by
// conflict, without scrolling past everything that's staying put.
func (r *Root) jumpBatchRenamePreview(kind string, delta int) {
	rows := r.batch.PreviewTable.GetRowCount() - 1 // minus the header
	if rows < 1 {
		return
	}
	current, _ := r.batch.PreviewTable.GetSelection()
	for step := 1; step <= rows; step++ {
		row := ((current-1+delta*step)%rows+rows)%rows + 1
		if r.batchRenamePreviewRowKind(row) == kind {
			r.batch.PreviewTable.Select(row, 0)
			return
		}
	}
}

// toggleBatchRenamePreviewRow is Space (or a click on the checkbox) on
// a preview row: untick it so it's left out of the rename — and out of
// the numbering — or tick it back in.
func (r *Root) toggleBatchRenamePreviewRow(row int) {
	path := r.batchRenamePreviewPathAt(row)
	if path == "" {
		return
	}
	r.batch.Excluded[path] = !r.batch.Excluded[path]
	r.renderBatchRenamePreview()
}

// moveBatchRenamePreviewRow is u/d on a preview row: swap it with its
// neighbour, so the numbering order can be arranged by hand. Any
// sorted order in effect is first frozen into the list as shown (so
// the move is relative to what's on screen, not to some other order
// underneath), and "Count in" flips to "As listed" — the only order
// under which a hand-made arrangement means anything.
func (r *Root) moveBatchRenamePreviewRow(row, delta int) {
	rows := r.batch.PreviewTable.GetRowCount() - 1
	target := row + delta
	if row < 1 || row > rows || target < 1 || target > rows {
		return
	}
	r.batch.Targets = batchrename.Ordered(r.batch.Targets, r.batch.Rules)
	r.batch.Rules.NumberOrder = batchrename.OrderAsListed
	r.batch.Rules.NumberReversed = false

	i, j := row-1, target-1
	r.batch.Targets[i], r.batch.Targets[j] = r.batch.Targets[j], r.batch.Targets[i]
	r.batch.PreviewTable.Select(target, 0)
	r.renderBatchRenameFields() // "Count in"/"Reversed" may have just changed under the user
	r.renderBatchRenamePreview()
}

// captureBatchRenamePreviewKey is the preview table's own keys: Space
// ticks a row in or out, u/d move it, n/p and c/C jump between changes
// and conflicts. Plain letters, not modifier combos — the same
// reasoning the panel's own keymap gives: they arrive intact on every
// terminal. They can't collide with the panel's own letters since the
// preview only ever has focus while this screen is open.
func (r *Root) captureBatchRenamePreviewKey(event *tcell.EventKey) *tcell.EventKey {
	if event.Key() != tcell.KeyRune {
		return event
	}
	row, _ := r.batch.PreviewTable.GetSelection()
	switch event.Rune() {
	case ' ':
		r.toggleBatchRenamePreviewRow(row)
	case 'u':
		r.moveBatchRenamePreviewRow(row, -1)
	case 'd':
		r.moveBatchRenamePreviewRow(row, +1)
	case 'n':
		r.jumpBatchRenamePreview("change", +1)
	case 'p':
		r.jumpBatchRenamePreview("change", -1)
	case 'c':
		r.jumpBatchRenamePreview("conflict", +1)
	case 'C':
		r.jumpBatchRenamePreview("conflict", -1)
	default:
		return event
	}
	return nil
}

// captureBatchRenamePreviewMouse makes a click on a row's checkbox
// column tick it in or out, the same as Space does; a click anywhere
// else on the row just selects it, as the table would anyway.
func (r *Root) captureBatchRenamePreviewMouse(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
	if action != tview.MouseLeftClick {
		return action, event
	}
	x, y := event.Position()
	if !r.batch.PreviewTable.InRect(x, y) {
		return action, event
	}
	row, col := r.batch.PreviewTable.CellAt(x, y)
	if col != 0 || r.batchRenamePreviewPathAt(row) == "" {
		return action, event
	}
	r.batch.PreviewTable.Select(row, 0)
	r.toggleBatchRenamePreviewRow(row)
	return tview.MouseConsumed, nil
}

// resetBatchRenameSteps is "Reset all steps": every field back to its
// no-op zero value. No confirmation, unlike the Options screen's own
// resets — nothing here has been written to disk yet, so there is
// nothing at stake beyond retyping the pipeline.
func (r *Root) resetBatchRenameSteps() {
	r.batch.Rules = batchrename.Rules{}
	r.renderBatchRenameFields()
	r.renderBatchRenamePreview()
}

// confirmApplyBatchRename is "Rename": asks first (see openConfirm),
// then actually renames every file the live preview currently shows as
// changing.
//
// Recomputes Plan once more right here rather than trusting
// batch.PendingChanges (already current as of the last render):
// closing that gap matters more here than it did for Sed Replace's own
// confirmApplySed, since Plan's own collision detection is a check
// against the live filesystem (see Plan's own doc comment) — something
// else could in principle have created a colliding file in the moment
// between the last keystroke and this click.
func (r *Root) confirmApplyBatchRename() {
	_, targets := r.batchRenamePlanInputs()
	rules := r.batch.Rules
	result := batchrename.Plan(targets, rules)
	if len(result.Changes) == 0 {
		return
	}

	// Closes this screen first, the same as openPurgeConfirm already
	// does for Remove/Empty Trash: there is nothing left on it worth
	// keeping visible once the question below is being asked. Not
	// openPurgeConfirm itself — its wording ("Yes, delete permanently")
	// is wrong for a rename, which Undo (see undoLastBatchRename) can
	// reverse.
	r.closeAllOverlays()
	r.openConfirm(
		fmt.Sprintf("Rename %d file(s)?", len(result.Changes)),
		"Yes, rename",
		func() {
			applied, err := batchrename.Apply(result.Changes)
			r.batch.Undo = applied
			if err != nil {
				r.activity.Logger.Error(activitylog.CategoryTextOps, fmt.Sprintf("batch rename: %d of %d files renamed, then: %v", len(applied), len(result.Changes), err))
				r.reloadPanel(fmt.Errorf("batch rename: %d of %d files renamed, then: %w", len(applied), len(result.Changes), err))
				return
			}
			r.activity.Logger.Action(activitylog.CategoryTextOps, fmt.Sprintf("batch renamed %d file(s)", len(applied)))
			r.reloadPanel(nil)
		},
	)
}

// undoLastBatchRename is the context menu's "Undo last rename": reverses
// whatever confirmApplyBatchRename most recently actually applied — one
// level deep, cleared the moment it's used (a second Undo right after
// has nothing left to reverse; running Batch Rename again is exactly
// how you'd redo). No confirmation of its own: reversing a rename is
// exactly as safe as the rename itself was, which the Rename button's
// own "Yes, rename" already covered.
func (r *Root) undoLastBatchRename() {
	if len(r.batch.Undo) == 0 {
		r.showError(fmt.Errorf("undo last rename: nothing to undo"))
		return
	}
	changes := r.batch.Undo
	r.batch.Undo = nil
	undone, err := batchrename.Undo(changes)
	if err != nil {
		r.activity.Logger.Error(activitylog.CategoryTextOps, fmt.Sprintf("undo batch rename: %d of %d files reverted, then: %v", len(undone), len(changes), err))
	} else {
		r.activity.Logger.Action(activitylog.CategoryTextOps, fmt.Sprintf("undid batch rename of %d file(s)", len(undone)))
	}
	r.reloadPanel(err)
}

// applyBatchRenameTheme themes the Batch Rename screen — guarded the
// same way the Options screen's own applyOptionsTheme is (applyTheme
// also runs from NewRoot, before newBatchRenameScreen has built any of
// these).
func (r *Root) applyBatchRenameTheme(theme config.ResolvedTheme) {
	if r.batch.StepsList == nil {
		return
	}
	styleList(r.batch.StepsList, theme)

	r.batch.Layout.SetBackgroundColor(theme.SurfaceBackground)
	r.batch.Buttons.SetBackgroundColor(theme.SurfaceBackground)

	r.batch.TitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.batch.TitleBar.SetTextColor(theme.TextColor)
	r.batch.Hint.SetBackgroundColor(theme.InputBackground)
	r.batch.Hint.SetTextColor(theme.MutedTextColor)

	r.batch.FieldsTable.SetBackgroundColor(theme.SurfaceBackground)
	r.batch.FieldHelp.SetBackgroundColor(theme.SurfaceBackground)
	r.batch.FieldHelp.SetTextColor(theme.MutedTextColor)
	r.batch.PreviewTable.SetBackgroundColor(theme.SurfaceBackground)
	// Without this, tview's own default selected-cell style just
	// reverses each cell's own foreground into a background instead
	// of using one consistent selection bar — the same fix already
	// applied to ssh.KeysTable/connectionMenuTable/sed.PreviewTable/
	// tabSwitcher/gitBreach's tables, for the identical reason.
	// batch.FieldsTable doesn't need this: setOptionsPaneFocused
	// already covers it, the same way it covers options.Table.
	r.batch.PreviewTable.SetSelectedStyle(tcell.StyleDefault.
		Background(theme.SelectionBackground).
		Foreground(theme.TextColor))
	r.batch.Status.SetBackgroundColor(theme.SurfaceBackground)
	r.batch.Status.SetTextColor(theme.TextColor)

	styleInput(r.batch.Input, theme, true)
	r.batch.Input.SetLabelColor(theme.TextColor)

	styleList(r.batch.PresetList, theme)
	r.batch.PresetTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.batch.PresetTitleBar.SetTextColor(theme.TextColor)

	for _, b := range r.batchRenameButtonList() {
		styleButton(b, theme)
	}

	// Last, and deliberately after styleList above — see
	// applyTheme's own identical comment on the Options screen's
	// two panes just above for why.
	r.setOptionsPaneFocused(r.batch.StepsList, r.batch.StepsList.HasFocus())
	r.setOptionsPaneFocused(r.batch.FieldsTable, r.batch.FieldsTable.HasFocus())

	// Re-render: both tables' own cell colors are baked in per cell
	// at render time, not looked up live at draw time.
	r.renderBatchRenameFields()
	r.renderBatchRenamePreview()
}
