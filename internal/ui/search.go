package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/config"
	"github.com/jagottsicher/breakthrough/internal/search"
)

const searchPage = "search"

// searchFormWidth/Height is the search dialog's own fixed size — the
// dialog is always this one size now: results show directly in the
// panel's own normal file overview area instead of a second, bigger
// page of this same overlay (see runSearch/Panel.showSearchResults),
// per the user's own request.
const (
	searchFormWidth, searchFormHeight = 84, 20
)

// searchState holds the search dialog's widgets, current form values,
// in-flight search's own cancel/progress state, and title-bar drag
// state.
type searchState struct {
	Pages             *tview.Pages
	FieldsPages       *tview.Pages
	TitleBar          *tview.TextView
	Top               *tview.TextView
	Left              *tview.TextView
	Right             *tview.TextView
	EditField         *tview.InputField
	EditCommit        func(string)
	Buttons           *tview.Flex
	CancelBtn         *tview.Button
	SearchBtn         *tview.Button
	Spans             []searchSpan
	FocusedIdx        int
	EngineOptions     []searchEngineOption
	EngineIdx         int
	ScopeValue        string
	FilenameValue     string
	IgnoreValue       string
	ContentValue      string
	IgnoreEnabled     bool
	CaseSensitive     bool
	SkipHidden        bool
	Recursive         bool
	FollowSymlinks    bool
	ShellPatterns     bool
	ContentRegex      bool
	WholeWords        bool
	FirstHit          bool
	IncludeArchives   bool
	IncludeCompressed bool
	Cancel            context.CancelFunc
	AnimFrame         int
	CurrentPos        string
	LastDir           string
	StartDir          string
	Dragging          bool
	DragOffsetX       int
	DragOffsetY       int
}

// searchEngineOption pairs one Engine choice's own label with the
// search.Engine it actually means — needed because, unlike a plain
// checkbox, this choice group's own option list is built conditionally
// (see buildSearchEngineOptions): once an option in the middle is left
// out (e.g. no "locate" because search.LocateAvailable() is false),
// the group's own selected index no longer lines up with the
// corresponding enum's own numeric value, so it has to be looked up
// through this pairing instead of cast directly.
type searchEngineOption struct {
	label  string
	engine search.Engine
}

// buildSearchEngineOptions lists find (always) and locate (only where
// search.LocateAvailable() — see its own doc comment on why that's not
// guaranteed even when the binary itself is present, e.g. an unbuilt
// database on macOS).
func buildSearchEngineOptions() []searchEngineOption {
	opts := []searchEngineOption{{"find", search.EngineFind}}
	if search.LocateAvailable() {
		opts = append(opts, searchEngineOption{"locate", search.EngineLocate})
	}
	return opts
}

// searchEngineConfigValue maps engine to its own config.Settings.
// SearchEngine literal ("find"/"locate") — used only to seed/persist
// search_engine (see newSearchDialog/runSearch), independent of
// buildSearchEngineOptions' own display label, which is always
// identical to this in practice but conceptually a UI wording choice
// rather than the stable, on-disk value.
func searchEngineConfigValue(engine search.Engine) string {
	if engine == search.EngineLocate {
		return "locate"
	}
	return "find"
}

// searchEngineIndexFor returns options' own index whose
// searchEngineConfigValue matches value, or 0 (the same forgiving
// fallback archiveFormatIndexByID already uses for compress_format) if
// none does — value naming an engine this build/environment doesn't
// currently offer (e.g. settings.SearchEngine == "locate" from an
// earlier run on a machine that had it, on one that doesn't) falls back
// to whichever engine options' own first entry is, always find.
func searchEngineIndexFor(options []searchEngineOption, value string) int {
	for i, opt := range options {
		if searchEngineConfigValue(opt.engine) == value {
			return i
		}
	}
	return 0
}

// searchSpan is one clickable/keyboard-focusable region within one of
// the search dialog's three TextViews (search.Top/search.Left/
// search.Right) — the same idea as Properties' own propertySpan
// (row/column range plus what it does), generalized with a single
// activate callback instead of a field-kind switch: for a text field,
// activate opens the shared inline editor (see activateSearchTextField);
// for a choice option or checkbox, it just runs its own toggle/select
// action directly and re-renders — there's nothing further to type.
// tag optionally names a span for later lookup by searchSpanIndex (see
// openSearch's own "first focus is Filename" requirement) — most spans
// leave it empty, since ordinary Tab traversal only needs each span's
// own position in search.Spans, not a name.
type searchSpan struct {
	widget           *tview.TextView
	row              int
	startCol, endCol int
	activate         func()
	tag              string
	// isTextField marks a span built by textField (Filename/Content/
	// Start-at), as opposed to one built by choice (every checkbox/
	// radio option) — setSearchFocus reads this to decide whether
	// landing focus on this span should also immediately open its own
	// inline edit, per the user's own explicit request that Tab (not
	// just the very first Filename focus on open) land ready to type,
	// no Enter needed first. A choice span has nothing to "edit" —
	// activating it on mere arrival would toggle it, a real behavior
	// change nobody asked for — so this stays false there.
	isTextField bool
}

// searchBuilder assembles one of the search dialog's three TextViews'
// text, tracking each clickable region's row/column span as it goes —
// the same running-column-count idea propertiesBuilder uses, generalized
// to (a) target one of three separate TextViews rather than always the
// same one and (b) append into a single, shared span slice covering all
// three, so Tab traversal (see moveSearchFocus) can walk them as one
// continuous sequence regardless of which TextView a given span is
// actually drawn in.
type searchBuilder struct {
	root   *Root
	widget *tview.TextView
	b      strings.Builder
	row    int
	col    int
}

func (sb *searchBuilder) tag(s string) { sb.b.WriteString(s) }

// text advances col by s's display width (tview.TaggedStringWidth, not
// a plain rune count — see propertiesBuilder.text's own doc comment on
// why that distinction matters for span accuracy).
func (sb *searchBuilder) text(s string) {
	sb.b.WriteString(s)
	sb.col += tview.TaggedStringWidth(s)
}

func (sb *searchBuilder) newline() {
	sb.b.WriteByte('\n')
	sb.row++
	sb.col = 0
}

// focusTag mirrors propertiesBuilder's own — same colors, same
// brighter/bold style for whichever span index currently has focus
// (idx is simply len(r.search.Spans) at the point a new span is about
// to be appended, i.e. the index it's about to occupy).
func (sb *searchBuilder) focusTag(idx int) (tag, reset string) {
	if idx == sb.root.search.FocusedIdx {
		return fmt.Sprintf("[:%s:b]", colorTag(sb.root.theme.InputFocusedBackground)), "[:-:-]"
	}
	return fmt.Sprintf("[:%s]", colorTag(sb.root.theme.InputBackground)), "[:-]"
}

// dimTag is the "not applicable right now" style — Ignored dirs'
// value while its own checkbox is off, Content's value while Search in
// is still "File names" — gray, same as dimmableField's own choice
// elsewhere in this app, but trivial to apply here since this whole
// dialog paints its own text directly rather than fighting tview.Form's
// per-frame color reset (see dimmableField's own doc comment for that
// story).
const dimTag = "[gray]"

// hintText writes s as short, plain informational text — never a span,
// nothing to click or focus — in theme.PlaceholderText's own color:
// the same lighter gray Panel's own quick-filter placeholder already
// uses (see Panel.filterField/theme.PlaceholderText's own doc comment),
// deliberately not dimTag's own darker "not applicable right now" gray.
// A hint (e.g. "(skips eCryptfs by design)", "(comma separated)") is
// always relevant regardless of anything else in the dialog, unlike a
// dimmed field/value, so per the user's own explicit request it reads a
// shade brighter than dimTag rather than sharing its color.
func (sb *searchBuilder) hintText(s string) {
	sb.tag(fmt.Sprintf("[%s]", colorTag(sb.root.theme.MutedTextColor)))
	sb.text(s)
	sb.tag("[-]")
}

// span appends one clickable region for whatever was just written
// between start and sb.col, under activate — the shared tail every
// span-producing builder method below ends with.
func (sb *searchBuilder) span(start int, activate func(), tagName string, isTextField bool) {
	sb.root.search.Spans = append(sb.root.search.Spans, searchSpan{
		widget: sb.widget, row: sb.row, startCol: start, endCol: sb.col,
		activate: activate, tag: tagName, isTextField: isTextField,
	})
}

// textField writes value (or placeholder, dimTag'd, while empty) as
// one clickable/editable span, min-width padded (via minWidth — the
// field's own clickable/editable region never draws narrower than
// this, even blank) so it stays clickable even blank. dimmed
// additionally forces the gray "not applicable" style regardless of
// focus — see dimTag. maxWidth truncates only what gets DRAWN (0 means
// no limit) — never what the shared inline editor is prefilled with on
// activation, which always uses the real, untruncated value; a value
// long enough to need this (only Start-at's own path realistically is)
// would otherwise push whatever's written right after it (the Tree
// button) past the dialog's own edge, or — worse, before
// SetWrap(false) was added — onto a wrapped second line, silently
// misaligning every span's own row below it (a real bug, not just a
// theoretical one).
func (sb *searchBuilder) textField(value, placeholder string, dimmed bool, maxWidth, minWidth int, set func(string), tagName string) {
	idx := len(sb.root.search.Spans)
	shown := value
	if shown == "" {
		shown = placeholder
	}
	if maxWidth > 0 {
		shown = truncateForDisplay(shown, maxWidth)
	}
	shown = tview.Escape(shown) // "[a-z]*" is an ordinary pattern
	for tview.TaggedStringWidth(shown) < minWidth {
		shown += " "
	}

	if dimmed {
		sb.tag(dimTag)
	} else {
		t, _ := sb.focusTag(idx)
		sb.tag(t)
	}
	start := sb.col
	sb.text(shown)
	sb.tag("[-:-:-]")

	sb.span(start, func() { sb.root.activateSearchTextField(idx, value, set) }, tagName, true)
}

// truncateForDisplay shortens s to at most maxWidth display columns by
// dropping characters from its own start (keeping the tail — usually
// the more identifying part of a long path) — see textField's own doc
// comment on why this only ever affects what's drawn.
func truncateForDisplay(s string, maxWidth int) string {
	if tview.TaggedStringWidth(s) <= maxWidth {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 && tview.TaggedStringWidth("…"+string(runes)) > maxWidth {
		runes = runes[1:]
	}
	return "…" + string(runes)
}

// choice writes one "○/● label" option, immediately selecting it on
// activation (see checkboxText) — used for every Engine/Mode/Search-in
// option and for plain checkboxes (Ignore dirs enable, Case sensitive,
// Skip hidden) alike; a checkbox is just a choice group of one.
func (sb *searchBuilder) choice(selected bool, label string, action func()) {
	idx := len(sb.root.search.Spans)
	t, _ := sb.focusTag(idx)
	sb.tag(t)
	start := sb.col
	sb.text(checkboxText(selected) + " " + label)
	sb.tag("[-:-:-]")
	sb.span(start, func() { action(); sb.root.rerenderSearchDialog() }, "", false)
}

// newSearchDialog builds the search overlay after MC's own Find File
// dialog, per the user's own request — including reusing Properties'
// own editing paradigm (see newPropertiesView's doc comment for the
// original of this pattern): fields render as plain text
// (search.Top/search.Left/search.Right, matching MC's own "Start
// at/Ignore dirs" block above a two-column Filename/Content section),
// click or Enter opens the one shared inline editor
// (search.EditField) positioned right over whichever field that is,
// and Cancel/Search sit in their own always-visible button row
// (search.Buttons), styled the same as properties.Buttons.
//
// One deliberate difference from Properties: three separate TextViews
// instead of one, so MC's own two-column layout (Filename options
// left, Content options right) can exist at all — search.Spans is
// still one single, shared slice spanning all three (see searchSpan's
// own widget field), so Tab traversal treats them as one continuous
// sequence regardless of which TextView a given span actually lives
// in, the same as if it were all one widget.
//
// Deliberately NOT a tview.Form, unlike this dialog's own previous
// version: Form.Draw repaints every one of its items' colors from its
// own one shared style on every single redraw (see dimmableField's own
// doc comment, from that previous version, for the bug that caused —
// dimmableField itself is gone now, replaced by this file's own direct
// color control via dimTag), and a blank area inside a Form isn't
// reliably claimed by anything, letting clicks there fall through to
// the panel underneath (this dialog's own earlier click-through bug).
// TextView's own MouseHandler unconditionally claims every click
// inside its rect regardless of whether it lands on a specific span
// (confirmed by reading tview's own source, not guessed), so neither
// problem exists here.
func (r *Root) newSearchDialog() *tview.Pages {
	r.search.EngineOptions = buildSearchEngineOptions()
	// search.ShellPatterns/search.CaseSensitive/search.SkipHidden, and
	// search.EngineIdx just below, are seeded from settings rather than
	// MC's own fixed defaults directly — self-adapting, the same shape
	// Rsync/Sed Replace's own settings already have (see runSearch):
	// whatever combination a real search last actually ran with becomes
	// the new starting point here, surviving a restart, not just the
	// rest of one session the way it already did before this. settings
	// itself starts out at MC's own real defaults (see
	// config.DefaultSettings) — "Using shell patterns" checked, engine
	// "find" — so a first run looks exactly like it always did.
	//
	// search.Recursive stays a fixed true, deliberately not one of
	// these: MC's own default there is also checked, but nothing about
	// it is a self-adapting "sticky preference" the way the other four
	// are documented to be (see config.Settings' own doc comment on
	// search_engine/search_shell_patterns/search_case_sensitive/
	// search_skip_hidden) — it's just this dialog's own ordinary
	// built-in starting point, same as search.FollowSymlinks/
	// search.WholeWords/search.FirstHit/search.IncludeArchives/
	// search.IncludeCompressed below it, all of which stay at Go's own
	// bool zero value.
	r.search.Recursive = true
	r.search.ShellPatterns = r.settings.SearchShellPatterns
	r.search.CaseSensitive = r.settings.SearchCaseSensitive
	r.search.SkipHidden = r.settings.SearchSkipHidden
	r.search.EngineIdx = searchEngineIndexFor(r.search.EngineOptions, r.settings.SearchEngine)

	// SetWrap(false) on all three: searchSpan's own row is the count of
	// literal '\n's written (see searchBuilder.newline), which only
	// stays in sync with what's actually drawn if tview never wraps a
	// long line onto an extra visual row of its own — confirmed as a
	// real bug, not just a theoretical one: a long Start-at path
	// pushed the Tree button (written right after it, same line) onto
	// a wrapped second line before this fix, silently misaligning
	// every span's own row for the rest of the dialog below it.
	r.search.Top = tview.NewTextView().SetDynamicColors(true).SetWrap(false)
	r.search.Top.SetBorderPadding(0, 0, 1, 1)
	r.search.Left = tview.NewTextView().SetDynamicColors(true).SetWrap(false)
	r.search.Left.SetBorderPadding(0, 0, 1, 1)
	r.search.Right = tview.NewTextView().SetDynamicColors(true).SetWrap(false)
	r.search.Right.SetBorderPadding(0, 0, 1, 1)

	r.search.EditField = tview.NewInputField()
	r.search.EditField.SetDoneFunc(r.finishSearchEdit)

	r.search.Buttons = r.newSearchButtons()

	columns := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(r.search.Left, 0, 1, false).
		AddItem(r.search.Right, 0, 1, false)

	// spanArea wraps search.Top/columns (i.e. search.Left/search.Right)
	// only — deliberately NOT search.Buttons — and carries
	// captureSearchKey/captureSearchMouse, still shared between all
	// three TextViews the same way as before. It has to stop above
	// search.Buttons, not above it: an ancestor's own SetInputCapture
	// runs before delegating to whichever descendant currently has
	// real focus (confirmed by reading tview's own WrapInputHandler
	// source), so installing it one level higher, on fields itself
	// (the shared ancestor of spanArea AND search.Buttons), meant
	// Enter/Space bound for a focused Cancel/Search button (see
	// newSearchButtons' own SetSelectedFunc/spaceAlsoActivates) never
	// reached the button at all — captureSearchKey's own unconditional
	// KeyEnter/' ' cases swallowed them first. Properties never had
	// this bug for the same structural reason: capturePropertiesKey
	// sits on properties.Text alone, already a sibling of
	// properties.Buttons rather than an ancestor of it (see
	// newPropertiesView).
	spanArea := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(r.search.Top, 7, 0, true).
		AddItem(columns, 0, 1, false)
	spanArea.SetInputCapture(r.captureSearchKey)
	spanArea.SetMouseCapture(r.captureSearchMouse)

	fields := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(spanArea, 0, 1, true).
		AddItem(r.search.Buttons, 1, 0, false)
	// No border, same as Properties' own overlay (see newPropertiesView):
	// every child (search.Top/search.Left/search.Right, nested inside
	// spanArea, and search.Buttons alongside it) gets its own
	// AccentBackground fill (see applyTheme), and their own fixed/
	// proportional sizes tile fields' whole rect exactly (7 fixed +
	// proportional, nested inside spanArea's own proportional slot,
	// + 1 fixed for search.Buttons — no leftover row for the Flex's own
	// unstyled background to show through) — a border here only ate
	// into the dialog's own content space for no visual benefit.

	r.search.FieldsPages = tview.NewPages()
	r.search.FieldsPages.AddPage("fields", fields, true, true)
	r.search.FieldsPages.AddPage("editfield", r.search.EditField, false, false)

	// A one-row "Find" title bar, the same shape Properties' own (see
	// newPropertiesView) already has — per the user's own explicit
	// request that every pane/overlay/dialog in this app get one, the
	// owner/group picker excepted. Positioned as its own absolutely-
	// positioned page within pages (see resizeSearchPages), the same
	// split; SetBorderPadding(1, 0, 0, 0) shrinks the resize=true "form"
	// page's own inner rect from the top to leave room for it.
	//
	// "Find" rather than "Search" — the user's own later, explicit
	// request, matching the top-level 'f' key and the header's own new
	// "f" shortcut button (both labeled/named "Find" already — see
	// keymap.go/Panel.onOpenFind) and the dialog's own "Find" button
	// (newSearchButtons), which was always named that, unlike this
	// title bar.
	//
	// Not newPlainTitleBar any more, unlike when this was first added:
	// renderSearchTitleBar below fills in real text instead, the same
	// "needs the window's own current width, not yet known at
	// construction time" reason renderPropertiesTitleBar isn't built
	// via newPlainTitleBar either — this dialog's own width is fixed
	// (searchFormWidth), but resizeSearchPages/moveSearch still have to
	// be the ones calling it, once a real rect actually exists.
	r.search.TitleBar = tview.NewTextView()
	r.search.TitleBar.SetWrap(false)

	pages := tview.NewPages()
	pages.SetBorderPadding(1, 0, 0, 0)
	// "titlebar" registered *before* "form", deliberately — order matters
	// here in a way it doesn't for Properties/chmod's own identical-
	// looking title-bar page: openSearch shows this via a plain
	// showOverlay (no restore callback), which falls through to
	// Application.SetFocus(r.search.Pages) directly, and tview.Pages.Focus
	// (verified directly against its own pages.go, not assumed) delegates
	// real keyboard focus to whichever *visible* page was added *last* —
	// not necessarily the main content one. Properties/chmod never hit
	// this at all (both pass a non-nil restore to showOverlayWithRestore,
	// which sets focus explicitly instead of ever calling Pages.Focus's
	// own default) — this dialog is the one place that default actually
	// runs, so it's the one place this ordering is load-bearing: "form"
	// must be the last visible page added, or real focus silently lands
	// on the title bar instead of the search fields — a real regression,
	// caught live by TestEscapeClosesSearchRegardlessOfFocus failing
	// before this ordering was fixed.
	pages.AddPage("titlebar", r.search.TitleBar, false, true)
	pages.AddPage("form", r.search.FieldsPages, true, true)

	// Installed on pages itself, the shared ancestor of "titlebar" and
	// "form" — the same reason Properties' own hashesMouseCapture is
	// installed on its own outer pages (see newPropertiesView), so a
	// click lands here regardless of which of the two is currently
	// focused. dragSearchMouseCapture only ever claims a click that
	// actually lands on the title bar (or continues an already-started
	// drag); anything else returns the event unchanged, letting it fall
	// through to spanArea's own captureSearchMouse or search.Buttons
	// exactly as before this existed.
	pages.SetMouseCapture(r.dragSearchMouseCapture)
	return pages
}

// newSearchButtons builds the always-visible Cancel/Search row — the
// same shape newPropertiesButtons already has (see its own doc
// comment): SetExitFunc hands Tab/Backtab navigation back to
// moveSearchFocus once it reaches either button, the same way Enter
// already does via SetSelectedFunc, and spaceAlsoActivates adds the
// same for Space, per the user's own request that either key activate
// a focused button.
func (r *Root) newSearchButtons() *tview.Flex {
	r.search.CancelBtn = tview.NewButton("Cancel").SetSelectedFunc(r.closeSearch)
	r.search.SearchBtn = tview.NewButton("Find").SetSelectedFunc(r.runSearch)
	r.search.CancelBtn.SetInputCapture(spaceAlsoActivates(r.closeSearch))
	r.search.SearchBtn.SetInputCapture(spaceAlsoActivates(r.runSearch))

	// Escape reaches here (not captureSearchKey — that only ever runs
	// while a span/checkbox/field has real focus, never a button, the
	// exact same reason Enter/Space needed their own case on each
	// button too, not just captureSearchKey's) whenever Cancel or
	// Search itself currently has focus — tview.Button's own
	// InputHandler routes Escape to SetExitFunc, the same as Tab/
	// Backtab, not to whatever's watching from an ancestor's own
	// SetInputCapture. Without this case, Escape here fell into the
	// same branch as Tab, silently just moving focus onward instead of
	// closing anything — matching Properties' own identical two-button
	// SetExitFunc cases (see newPropertiesButtons) exactly.
	exitFunc := func(key tcell.Key) {
		switch key {
		case tcell.KeyBacktab:
			r.moveSearchFocus(-1)
		case tcell.KeyEscape:
			r.closeSearch()
		default:
			r.moveSearchFocus(1)
		}
	}
	r.search.CancelBtn.SetExitFunc(exitFunc)
	r.search.SearchBtn.SetExitFunc(exitFunc)

	// Each button gets equal proportion (0, 1) and nothing else, so the
	// two together fill the whole row edge to edge, split exactly in
	// half — the same shape newPropertiesButtons already uses, per the
	// user's own request that Cancel/Search match Properties' own
	// buttons, this time width-wise too, not just their look.
	return tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(r.search.CancelBtn, 0, 1, false).
		AddItem(r.search.SearchBtn, 0, 1, false)
}

// rerenderSearchDialog rebuilds search.Top/search.Left/search.Right's own
// text and search.Spans from scratch — cheap enough (a handful of short
// lines) to just call after every state change (a choice picked, a
// checkbox flipped, an edit committed) rather than trying to patch
// anything incrementally, the same "always rebuild" approach
// rerenderProperties already takes.
func (r *Root) rerenderSearchDialog() {
	r.search.Spans = nil

	top := &searchBuilder{root: r, widget: r.search.Top}
	top.newline() // blank margin row — the dialog no longer has a border of its own to create this breathing room
	top.text("Engine       ")
	for i, opt := range r.search.EngineOptions {
		i := i
		top.choice(r.search.EngineIdx == i, opt.label, func() { r.search.EngineIdx = i })
		if opt.engine == search.EngineLocate {
			// Plain informational text, not a span — nothing to click
			// or focus here. Locate answers entirely from updatedb's own
			// prebuilt index, which — since Ubuntu 10.04 — never
			// includes an eCryptfs-encrypted home directory at all (not
			// just stale, permanently excluded — see PRUNEFS in
			// /etc/updatedb.conf): a deliberate security decision, since
			// indexing it would mean storing real, decrypted filenames
			// in a plaintext database outside the encrypted volume. Per
			// a real user report — searching their own home directory
			// with locate found nothing, for exactly this reason.
			top.text(" ")
			top.hintText("(skips eCryptfs by design)")
		}
		top.text("   ")
	}
	top.newline()
	top.newline()

	// Dimmed whenever locate itself would ignore Start-at entirely — a
	// plain filename search (Content empty), or Filename filled in
	// (locate's own index does the narrowing there, Scope still never
	// enters into it — see search.listThenGrep). The one exception: a
	// *plain* content search (Content filled in, Filename left blank —
	// nothing for locate to narrow with) still runs a live grep from
	// Start-at exactly the same way EngineFind's own content search
	// always has — see runSearch's own doc comment on why Engine is
	// meant to be irrelevant there entirely, per the user's own
	// explicit request — so the field showing as genuinely active
	// (not dimmed) here is accurate, not a leftover oversight.
	plainContentSearch := r.search.ContentValue != "" && r.search.FilenameValue == ""
	scopeDimmed := r.search.EngineOptions[r.search.EngineIdx].engine == search.EngineLocate && !plainContentSearch
	top.text("Start at     ")
	// The field fills exactly the rest of the row, right up to where
	// "   [Tree]" itself starts — searchTopTextWidth is search.Top's own
	// usable width (searchFormWidth minus its SetBorderPadding's 1 col
	// left + 1 col right); treeSuffixWidth is "   [Tree]"'s own rendered
	// width (3 spaces + the 6-char "[Tree]" button — see button's own
	// doc comment on why that's visible text, not a style tag). Same
	// value for both maxWidth and minWidth: the field never draws
	// narrower OR wider than this, so it always reaches the button
	// exactly, never short of it or pushing it off the row — see
	// textField's own doc comment on why only the *display* is ever
	// shortened, never the value editing starts from.
	const searchTopTextWidth = searchFormWidth - 2
	const treeSuffixWidth = 9 // len("   [Tree]")
	fieldWidth := searchTopTextWidth - top.col - treeSuffixWidth
	top.textField(r.search.ScopeValue, "(current directory)", scopeDimmed, fieldWidth, fieldWidth, func(s string) {
		r.search.ScopeValue = s
	}, "start-at")
	top.text("   ")
	top.button("Tree", r.openSearchTreePicker)
	top.newline()
	top.newline()

	top.choice(r.search.IgnoreEnabled, "Ignore dirs:", func() { r.search.IgnoreEnabled = !r.search.IgnoreEnabled })
	top.text(" ")
	top.textField(r.search.IgnoreValue, "(none)", !r.search.IgnoreEnabled, 0, 22, func(s string) {
		r.search.IgnoreValue = s
	}, "")
	// Reminds what parseIgnoreDirs actually expects (comma-separated
	// directory names/patterns — see its own doc comment), per the
	// user's own explicit request; only really visible while the field
	// is still short/empty, same as any placeholder-style hint — a long
	// typed value pushes it past the dialog's own right edge exactly
	// like Start-at's own path already can (see textField's own doc
	// comment), which is fine: that's also exactly when it's least
	// needed.
	top.text(" ")
	top.hintText("(comma separated)")
	r.search.Top.SetText(top.b.String())

	// Filename column — after MC's own Find File dialog (verified
	// against its real find.c source, not guessed): Find recursively/
	// Follow symlinks/Using shell patterns/Case sensitive/Skip hidden,
	// in that order. "Using shell patterns" replaces this dialog's
	// previous Glob/Keyword/Regex choice group entirely, per the user's
	// own request — checked means a shell-glob pattern (FindArgs'
	// ModeGlob), unchecked means a regex one (ModeRegex) — MC has no
	// separate "keyword" concept for file names: an unanchored regex
	// (what a bare keyword becomes) already matches as a substring
	// search on its own. MC's own "All charsets" checkbox is
	// deliberately not offered here: it's about MC's own internal,
	// locale-aware matching engine, with no equivalent flag on any
	// find/grep this app shells out to — nothing to wire it to.
	left := &searchBuilder{root: r, widget: r.search.Left}
	left.text("Filename")
	left.newline()
	left.textField(r.search.FilenameValue, "(type a pattern)", false, 0, 36, func(s string) {
		r.search.FilenameValue = s
	}, "filename")
	left.newline()
	left.newline()
	left.choice(r.search.Recursive, "Find recursively", func() { r.search.Recursive = !r.search.Recursive })
	left.newline()
	left.choice(r.search.FollowSymlinks, "Follow symlinks", func() { r.search.FollowSymlinks = !r.search.FollowSymlinks })
	left.newline()
	left.choice(r.search.ShellPatterns, "Using shell patterns", func() { r.search.ShellPatterns = !r.search.ShellPatterns })
	left.newline()
	left.choice(r.search.CaseSensitive, "Case sensitive", func() { r.search.CaseSensitive = !r.search.CaseSensitive })
	left.newline()
	left.choice(r.search.SkipHidden, "Skip hidden", func() { r.search.SkipHidden = !r.search.SkipHidden })
	left.newline()
	// search.Request.IncludeArchives — see its own doc comment. Its own
	// checkbox lives here, in Filename's own column, not Content's:
	// this matches inside a zip/tar's own member *names*, never their
	// content, so it's an extension of a filename search specifically,
	// per the user's own explicit design decision.
	left.choice(r.search.IncludeArchives, "Include zip, tar (gz, bz2, xz)", func() { r.search.IncludeArchives = !r.search.IncludeArchives })
	r.search.Left.SetText(left.b.String())

	// Content column. No more "Search in" selector (this app's own
	// earlier addition beyond MC, for choosing plain grep vs. zgrep vs.
	// zipgrep) — removed for now per the user's own request, along with
	// the choice of which content search tool runs: it's decided purely
	// by whether Content itself is filled in (see runSearch), always
	// plain grep while it stays that way. This also puts Content's own
	// value field on the very same row as Filename's own value field to
	// its left, with nothing above either one but its own header.
	// Whole words/Regular expression/Case sensitive/First hit, in that
	// order, mirror MC's own real layout — Regular expression here is
	// entirely independent of Filename's own "Using shell patterns" (MC
	// keeps content pattern syntax and filename pattern syntax as two
	// separate choices, never shared — see runSearch's own doc comment
	// on why one shared Mode choice used to be wrong). Case sensitive is
	// the *same* underlying search.CaseSensitive as Filename's own
	// checkbox above — MC shows it in both columns, but this app never
	// runs a filename and a content search at once (see
	// search.Request's own doc comment), so one shared value serves
	// both without any real behavior lost.
	right := &searchBuilder{root: r, widget: r.search.Right}
	right.text("Content")
	right.newline()
	right.textField(r.search.ContentValue, "(type a pattern)", false, 0, 36, func(s string) {
		r.search.ContentValue = s
	}, "")
	right.newline()
	right.newline()
	right.choice(r.search.WholeWords, "Whole words", func() { r.search.WholeWords = !r.search.WholeWords })
	right.newline()
	right.choice(r.search.ContentRegex, "Regular expression", func() { r.search.ContentRegex = !r.search.ContentRegex })
	right.newline()
	right.choice(r.search.CaseSensitive, "Case sensitive", func() { r.search.CaseSensitive = !r.search.CaseSensitive })
	right.newline()
	right.choice(r.search.FirstHit, "First hit", func() { r.search.FirstHit = !r.search.FirstHit })
	right.newline()
	// search.Request.IncludeCompressed — see its own doc comment. Own
	// checkbox in Content's own column, not Filename's: unlike Include
	// Archives (member *names*), this searches decompressed *content* —
	// a single compressed file, or the member files of a zip/tar/tar.gz/
	// tar.bz2/tar.xz archive, each grepped individually (see
	// internal/search's own contentsearch.go) — covering the same set of
	// formats Include Archives itself covers, just for content instead
	// of member names.
	right.choice(r.search.IncludeCompressed, "Include compressed files", func() { r.search.IncludeCompressed = !r.search.IncludeCompressed })
	r.search.Right.SetText(right.b.String())
}

// button writes one "[Label]" clickable action, immediately running
// action on activation — the Tree button's own shape, distinct from
// choice (which toggles/selects state and re-renders) since Tree runs
// a one-off action (opening the directory picker) that manages its own
// re-render separately.
func (sb *searchBuilder) button(label string, action func()) {
	idx := len(sb.root.search.Spans)
	t, _ := sb.focusTag(idx)
	sb.tag(t)
	start := sb.col
	sb.text(tview.Escape("[" + label + "]")) // unescaped, "[Tree]" parses as an (invalid, silently dropped) style tag instead of visible text — see tview's own doc.go on its color-tag syntax
	sb.tag("[-:-:-]")
	sb.span(start, action, "", false)
}

// searchSpanIndex returns the index of the one span tagged tagName
// (see searchSpan's own doc comment) — used only to seed
// search.FocusedIdx on open (see openSearch's own "first focus is
// Filename" requirement, the user's own request) and while editing
// Start-at specifically (see activateSearchTextField's own
// Tab-completion wiring).
func (r *Root) searchSpanIndex(tagName string) (int, bool) {
	for i, s := range r.search.Spans {
		if s.tag == tagName {
			return i, true
		}
	}
	return 0, false
}

// setSearchFocus moves keyboard focus to search.Spans[idx] (or, once
// idx reaches len(search.Spans)/len(search.Spans)+1, to the Cancel/
// Search buttons) and re-renders so the newly-focused span's own
// focusTag highlight actually shows — the same shape
// setPropertiesFocus already has.
func (r *Root) setSearchFocus(idx int) {
	r.search.FocusedIdx = idx
	r.rerenderSearchDialog()

	n := len(r.search.Spans)
	switch {
	case idx == n:
		r.app.SetFocus(r.search.CancelBtn)
	case idx == n+1:
		r.app.SetFocus(r.search.SearchBtn)
	case idx >= 0 && idx < n:
		r.app.SetFocus(r.search.Spans[idx].widget)
		// Per the user's own explicit request: Filename, Content, and
		// Start-at (every searchSpan.isTextField span — see its own
		// doc comment) should all be immediately typeable the moment
		// focus lands on them, whether that's this dialog's own
		// initial open (openSearch) or ordinary Tab/Backtab traversal
		// (moveSearchFocus, both funneling through here) — not merely
		// highlighted, still needing its own Enter/click first. A
		// checkbox/choice span never reaches this branch (isTextField
		// stays false there — see searchBuilder.choice), so arriving
		// at one via Tab still just highlights it, never toggles it
		// as a side effect of focus alone.
		if r.search.Spans[idx].isTextField {
			r.search.Spans[idx].activate()
		}
	}
}

// moveSearchFocus advances search.FocusedIdx by delta (+1 for Tab, -1
// for Backtab) among the span/button stops, wrapping past either end —
// the same shape movePropertiesFocus already has.
func (r *Root) moveSearchFocus(delta int) {
	n := len(r.search.Spans)
	idx := r.search.FocusedIdx + delta
	switch {
	case idx < 0:
		idx = n + 1 // wrap to Search
	case idx >= n+2:
		idx = 0 // wrap to the first span
	}
	r.setSearchFocus(idx)
}

// activateSearchTextField positions and shows the shared inline edit
// field over search.Spans[idx], pre-filled with prefill — the same
// shape activateInlineTextField already has. Tab-completion (see
// captureSearchScopeKey) is wired in only while editing the Start-at
// field specifically (identified by its own "start-at" tag), removed
// otherwise so Tab falls through to finishSearchEdit's own field-
// navigation instead.
func (r *Root) activateSearchTextField(idx int, prefill string, commit func(string)) {
	if idx < 0 || idx >= len(r.search.Spans) {
		return
	}
	span := r.search.Spans[idx]
	r.search.EditCommit = commit
	r.search.EditField.SetText(prefill)
	if span.tag == "start-at" {
		r.search.EditField.SetInputCapture(r.captureSearchScopeKey)
	} else {
		r.search.EditField.SetInputCapture(nil)
	}

	rectX, rectY, _, _ := span.widget.GetInnerRect()
	width := span.endCol - span.startCol
	if width < 22 {
		width = 22
	}
	r.search.EditField.SetRect(rectX+span.startCol, rectY+span.row, width, 1)

	r.search.FieldsPages.ShowPage("editfield")
	r.app.SetFocus(r.search.EditField)
}

// finishSearchEdit handles Enter, Tab, and Backtab (commit) and Escape
// (discard, then close) in the shared inline edit field — the same
// shape finishPropertyEdit already has, including Tab/Backtab
// committing (not discarding) before continuing the outer navigation
// they were already asking for.
//
// Enter specifically in Filename also runs the search immediately,
// per the user's own request — scoped to that one field alone (not
// Content, Start-at, or Ignored dirs): Filename is the field first
// focus lands on (see openSearch), the one MC's own dialog treats as
// the "type it and go" field, so Enter there matching Search's own
// button is the one place it reads as obviously intended rather than
// surprising.
//
// Escape closes the whole dialog rather than merely leaving edit mode
// — per the user's own explicit "Escape always means Cancel in this
// dialog" request (see TestEscapeClosesSearchRegardlessOfFocus), which
// now also covers Filename's own field: openSearch activates it for
// editing immediately on open (per the user's own later request to
// start typing right away, no Enter needed first), so Escape right
// after opening Find would otherwise do nothing visible at all instead
// of closing it.
func (r *Root) finishSearchEdit(key tcell.Key) {
	text := r.search.EditField.GetText()
	commit := r.search.EditCommit
	editedTag := ""
	if r.search.FocusedIdx >= 0 && r.search.FocusedIdx < len(r.search.Spans) {
		editedTag = r.search.Spans[r.search.FocusedIdx].tag
	}
	r.search.EditCommit = nil // see commitPendingSearchEdit's own doc comment on why this must go back to nil, not just get overwritten on the next activate
	r.search.FieldsPages.HidePage("editfield")

	if key == tcell.KeyEscape {
		r.closeSearch()
		return
	}

	if key == tcell.KeyEnter || key == tcell.KeyTab || key == tcell.KeyBacktab {
		if commit != nil {
			commit(text)
		}
	}

	if key == tcell.KeyEnter && editedTag == "filename" {
		r.runSearch()
		return
	}

	switch key {
	case tcell.KeyEnter, tcell.KeyTab:
		// Per the user's own explicit request: Enter must always
		// conclude a field's own input exactly like Tab does —
		// previously it just fell back to setSearchFocus on the same
		// span, which (once setSearchFocus started auto-activating
		// every isTextField span's own edit mode — see its own doc
		// comment) immediately reopened the very edit field Enter had
		// just closed, so Enter visibly did nothing at all. Start-at
		// is the field where this mattered most: its own Tab is
		// already spoken for by path completion (captureSearchScopeKey),
		// so Enter is the *only* way to actually leave it — it has to
		// behave like Tab elsewhere does, not like a no-op.
		r.moveSearchFocus(1)
	case tcell.KeyBacktab:
		r.moveSearchFocus(-1)
	}
}

// captureSearchScopeKey adds bash-style Tab completion while editing
// Start-at — the same longest-common-prefix completion Panel's own
// path header already has (see Panel.completePath), but through
// Panel.dirCompletions rather than its own plain completions: Start-at
// can only ever be a directory, never a file, so completion here is
// both directory-only and case-sensitive — see dirCompletions' own doc
// comment for why, including a real user report its own
// directory-only filtering fixes on its own.
//
// Tab is always consumed here, whether or not completion has anything
// left to add — Start-at is deliberately exempted from the Tab-cycles-
// through-every-option behavior every other field in this dialog has
// (see finishSearchEdit), per the user's own explicit request: Tab
// here means "complete", full stop, never "leave the field" — Backtab
// (untouched by this capture) or a click elsewhere (see
// commitPendingSearchEdit) are how you actually leave it. An earlier
// version let Tab fall through to field-navigation once nothing was
// left to complete, but that made a *second*, disambiguating Tab press
// (typing further and pressing Tab again) impossible to tell apart
// from "done editing, move on" — completion kept silently losing the
// keystroke to navigation instead.
func (r *Root) captureSearchScopeKey(event *tcell.EventKey) *tcell.EventKey {
	if event.Key() != tcell.KeyTab {
		return event
	}
	matches := r.panel.dirCompletions(r.search.EditField.GetText())
	if len(matches) == 0 {
		return nil
	}
	r.search.EditField.SetText(longestCommonPrefix(matches))
	return nil
}

// captureSearchKey is the search fields' own shared keyboard capture
// (see newSearchDialog's own doc comment on why one ancestor-level
// capture covers all three TextViews): Tab/Backtab move focus among
// spans/buttons, Enter/Space activate whichever one currently has it —
// the click-driven counterpart is captureSearchMouse below.
func (r *Root) captureSearchKey(event *tcell.EventKey) *tcell.EventKey {
	switch event.Key() {
	case tcell.KeyTab:
		r.moveSearchFocus(1)
		return nil
	case tcell.KeyBacktab:
		r.moveSearchFocus(-1)
		return nil
	case tcell.KeyEnter:
		r.activateFocusedSearchSpan()
		return nil
	case tcell.KeyEscape:
		// Per the user's own explicit request: Escape means Cancel here,
		// the same as everywhere else in this app (Properties' own
		// capturePropertiesKey has the identical case) — closes the
		// dialog outright rather than doing nothing, which is what a
		// span/checkbox/field having focus (as opposed to a button —
		// see newSearchButtons' own matching case) left it doing before.
		r.closeSearch()
		return nil
	case tcell.KeyRune:
		if event.Rune() == ' ' {
			r.activateFocusedSearchSpan()
			return nil
		}
	}
	return event
}

func (r *Root) activateFocusedSearchSpan() {
	if r.search.FocusedIdx < 0 || r.search.FocusedIdx >= len(r.search.Spans) {
		return
	}
	r.search.Spans[r.search.FocusedIdx].activate()
}

// captureSearchMouse is a click's own counterpart to captureSearchKey:
// finds whichever span (if any) is at the click's position (see
// searchSpanAt) and both focuses and activates it. Unlike the previous
// tview.Form-based version of this dialog, this needs no separate
// "swallow blank-space clicks so they don't leak to the panel" fix —
// TextView's own MouseHandler already unconditionally claims every
// click inside its rect regardless of whether it lands on a span (see
// newSearchDialog's own doc comment) — so a click that doesn't match
// anything here is simply returned unchanged, and still gets consumed
// normally by whichever TextView it landed in.
//
// commitPendingSearchEdit runs first, unconditionally: a click that
// reaches this func at all is necessarily outside the shared inline
// edit field's own current rect (tview routes a click on that rect
// straight to the field itself instead — see newSearchDialog's own
// doc comment on why "fields" and "editfield" can both be showing at
// once), i.e. exactly a "leave the field" click, whether or not it
// then goes on to land on another span.
func (r *Root) captureSearchMouse(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
	if action != tview.MouseLeftClick {
		return action, event
	}
	r.commitPendingSearchEdit()
	if span, idx, ok := r.searchSpanAt(event.Position()); ok {
		r.setSearchFocus(idx)
		span.activate()
		return tview.MouseConsumed, nil
	}
	return action, event
}

// commitPendingSearchEdit writes back whatever the shared inline edit
// field currently holds and hides it, if it's actually showing (see
// search.EditCommit's own nil-when-idle convention, set in
// activateSearchTextField and cleared again in finishSearchEdit) — the
// click-elsewhere/blur equivalent of finishSearchEdit's own Enter case
// (commit, not discard). Without this, a click that lands on a
// *different* span while Start-at was still being edited (e.g. right
// after refining a Tree pick by hand, then clicking Ignore dirs) threw
// the in-progress text away outright — captureSearchMouse's own span
// lookup and activation never went anywhere near finishSearchEdit, so
// nothing ever committed it — and the next render silently fell back
// to whatever Start-at held before that edit began. A real bug the
// user ran into, not just a theoretical one.
func (r *Root) commitPendingSearchEdit() {
	if r.search.EditCommit == nil {
		return
	}
	commit := r.search.EditCommit
	text := r.search.EditField.GetText()
	r.search.EditCommit = nil
	r.search.FieldsPages.HidePage("editfield")
	commit(text)
}

// searchSpanAt finds whichever search.Spans entry (if any) contains
// (x, y) — checked against its own widget's InRect first, then its
// exact row/column range within that widget's inner rect, the same
// two-step check propertySpanAt already does.
func (r *Root) searchSpanAt(x, y int) (searchSpan, int, bool) {
	for i, s := range r.search.Spans {
		if !s.widget.InRect(x, y) {
			continue
		}
		rectX, rectY, _, _ := s.widget.GetInnerRect()
		if y-rectY == s.row && x-rectX >= s.startCol && x-rectX < s.endCol {
			return s, i, true
		}
	}
	return searchSpan{}, 0, false
}

// openSearchTreePicker is the Tree button's own action: opens the
// directory picker (see openDirPicker) seeded at whatever Start-at
// currently holds, writing the chosen directory back into it on
// Select. Left untouched on Cancel.
func (r *Root) openSearchTreePicker() {
	r.openDirPicker(r.search.ScopeValue, func(path string) {
		r.search.ScopeValue = path
		r.rerenderSearchDialog()
	}, nil)
}

// openSearch shows the search dialog, centered on screen. Filename/
// Content/Start-at reset to blank/the panel's current directory only
// when this opens *fresh* — the panel isn't already showing search
// results (see Panel.searchMode) — the far more common case; reopening
// it to refine an already-running or already-finished search ("f"
// again — the only way back to the form once results are showing;
// Escape instead closes them outright, see Panel.onSearchEscape)
// leaves everything exactly as it was left instead, per the user's own
// explicit request that this not reinitialize. Engine/Mode/
// Ignored dirs/Search in/Case sensitive/Skip hidden are never reset
// either way — there's no similarly obvious reason to. First focus
// goes to Filename (the "filename" tagged span — see
// searchSpanIndex), per the user's own request, not Engine — even when
// refining, since it's still the field most searches start from.
func (r *Root) openSearch() {
	if !r.panel.searchMode {
		r.search.FilenameValue = ""
		r.search.ContentValue = ""
		r.search.ScopeValue = r.panel.path
	}
	r.search.FieldsPages.SwitchToPage("fields")

	r.rerenderSearchDialog()
	r.resizeSearchPages()
	r.showOverlay(searchPage, r.search.Pages)

	if idx, ok := r.searchSpanIndex("filename"); ok {
		// setSearchFocus itself opens the filename span's own inline
		// edit immediately (its isTextField is true — see searchSpan's
		// own doc comment), per the user's own explicit request that
		// landing focus on Filename, Content, or Start-at — on open
		// here, or via ordinary Tab/Backtab (moveSearchFocus) — always
		// means "ready to type", never "still needs Enter first".
		//
		// That activation positions the inline edit field from
		// search.Left's own GetInnerRect() — but search.Left is nested
		// inside Flex layouts whose children only get a real rect once
		// something actually calls their Draw(screen), which only
		// ever happens as a side effect of a real draw pass, not of
		// SetRect alone (see tview's own Flex.Draw). showOverlay just
		// above switches the dialog's page in; nothing has drawn it
		// yet. ForceDraw runs that one draw pass synchronously right
		// now (safe here — this runs on the main/event-handling
		// goroutine, the one case its own doc comment sanctions, and
		// it's a no-op with no screen attached, e.g. under test) so
		// setSearchFocus reads a real rect instead of the zero one
		// that otherwise lands the edit field at the screen's own
		// top-left corner, outside the dialog entirely.
		r.app.ForceDraw()
		r.setSearchFocus(idx)
	}
}

// resizeSearchPages centers the dialog's own fixed searchFormWidth/
// Height on the whole screen, clamped the same way (see clampToScreen)
// — clamping to just the active panel instead used to visibly shove
// this dialog against one edge in split view rather than keeping it
// centered, a real, reported bug. Results no longer resize this
// overlay at all now that they show directly in the panel's own area
// instead (see Panel.showSearchResults), so there's only ever this one
// size to apply.
func (r *Root) resizeSearchPages() {
	x, y := r.centeredOnScreen(searchFormWidth, searchFormHeight)
	x, y, w, h := r.clampToScreen(x, y, searchFormWidth, searchFormHeight)
	r.search.Pages.SetRect(x, y, w, h)
	r.search.TitleBar.SetRect(x, y, w, 1)
	r.renderSearchTitleBar(w)
}

// renderSearchTitleBar sets search.TitleBar's own text to
// " Find Needle (in haystack) " — per the user's own explicit request
// for a punchier title than a plain " Find " — padded out to width
// columns, with a close glyph (toolWindowCloseGlyph, the same one
// toolWindow's/Properties' own title bars already use — see their own
// doc comments) in its own top-right corner — per the user's own
// explicit request for a mouse-clickable close button that behaves
// exactly like Cancel (see dragSearchMouseCapture's own close-glyph
// check), the same request already granted to Properties (see
// renderPropertiesTitleBar, this function's own direct template).
func (r *Root) renderSearchTitleBar(width int) {
	const label = " Find Needle (in haystack) "
	closeCol := toolWindowCloseButtonCol(0, width)
	padding := closeCol - tview.TaggedStringWidth(label)
	if padding < 0 {
		padding = 0
	}
	r.search.TitleBar.SetText(label + strings.Repeat(" ", padding) + string(toolWindowCloseGlyph) + " ")
}

// moveSearch repositions the search dialog to (x, y) without touching
// its own current width/height — mirrors moveProperties, simpler only
// because searchFormWidth/Height are always fixed (see
// resizeSearchPages's own doc comment), so there's no equivalent of
// moveProperties/resizeProperties' own size-vs-position split to worry
// about: one function covers both the initial open and every drag move.
func (r *Root) moveSearch(x, y int) {
	oldX, oldY, width, height := r.search.Pages.GetRect()
	x, y, width, height = r.clampToScreen(x, y, width, height)

	r.search.Pages.SetRect(x, y, width, height)
	r.search.TitleBar.SetRect(x, y, width, 1)
	r.renderSearchTitleBar(width)

	// The inline edit field's own "editfield" page is deliberately
	// resize=false (see newSearchDialog's AddPage("editfield", ...)
	// call) — unlike every other page nested under search.Pages, its
	// rect is never recalculated for free by tview's own Pages.Draw
	// cascade (see resizeSearchPages's own doc comment), so without
	// this it stayed fixed at its pre-drag screen position while the
	// rest of the dialog moved out from under it — a real reported bug
	// ("the input fields have absolute values and don't move along").
	// Shifting by the same delta the dialog itself just moved by
	// (rather than recomputing from span.widget.GetInnerRect() the way
	// activateSearchTextField does) deliberately doesn't depend on
	// search.Left/search.Right's own rect already reflecting the new
	// position — those only update lazily, on the next real Draw call
	// (see openSearch's own ForceDraw comment), which hasn't happened
	// yet at this point mid-drag.
	if front, _ := r.search.FieldsPages.GetFrontPage(); front == "editfield" {
		ex, ey, ew, eh := r.search.EditField.GetRect()
		r.search.EditField.SetRect(ex+x-oldX, ey+y-oldY, ew, eh)
	}
}

// dragSearchMouseCapture makes the search dialog's own title bar
// draggable, plus a close glyph in its own top-right corner that
// behaves exactly like Cancel — mirrors dragPropertiesMouseCapture
// (see its own, considerably longer doc comment for the full
// reasoning, including why captureOutsideClick needs its own
// search.Dragging check the same way it already has one for
// properties.Dragging: dragging up/left past the not-yet-updated rect
// would otherwise stop reaching this capture at all). Unlike
// dragPropertiesMouseCapture, this doesn't need a three-return
// "handled" signal of its own: there's no further, unrelated capture
// downstream of this one that still needs to run when a click isn't
// about the title bar at all (searchSpanAt/search.Buttons are reached
// by tview's own ordinary dispatch instead, once this returns the
// event unchanged) — Properties' own hashesMouseCapture needed that
// signal only because it has its own, separate hash-section handling
// to fall through to afterwards; this dialog doesn't.
func (r *Root) dragSearchMouseCapture(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
	x, y := event.Position()

	if r.search.Dragging {
		switch action {
		case tview.MouseMove:
			if event.Buttons()&tcell.ButtonPrimary == 0 {
				r.search.Dragging = false
				return tview.MouseConsumed, nil
			}
			r.moveSearch(x-r.search.DragOffsetX, y-r.search.DragOffsetY)
			return tview.MouseConsumed, nil
		case tview.MouseLeftUp:
			r.search.Dragging = false
			return tview.MouseConsumed, nil
		}
		return tview.MouseConsumed, nil // swallow everything else for the duration of the drag
	}

	if action == tview.MouseLeftDown && r.search.TitleBar.InRect(x, y) {
		wx, wy, width, _ := r.search.Pages.GetRect()
		if y == wy && x == wx+toolWindowCloseButtonCol(0, width) {
			// The close glyph itself — per the user's own explicit
			// request, behaves exactly like Cancel, not a drag start.
			r.closeSearch()
			return tview.MouseConsumed, nil
		}
		r.search.Dragging = true
		r.search.DragOffsetX, r.search.DragOffsetY = x-wx, y-wy
		return tview.MouseConsumed, nil
	}

	return action, event
}

// showSearchError shows msg as the panel's own (otherwise empty)
// search-results status line, in EntryError's own red (the same color
// a broken symlink gets in the panel itself — see entryColor) — used
// for a search that was refused before it ever ran (see runSearch's
// own non-existent-Start-at check) rather than Root's own global error
// overlay (see showError), which used to close the whole search dialog
// outright over what's typically just a typo — discarding whatever was
// already typed into Filename/Content/Start-at and needing the entire
// dialog reopened from scratch just to fix it. Escape here now closes
// this (empty, error-only) results state outright, same as it does
// for a real results list (see Panel.onSearchEscape/closeSearch) —
// "f" is still how you get back to the form to fix the typo and
// retry.
//
// Deliberately skips starting animateSearchProgress/streamSearchResults
// (search.Cancel stays nil) — there's no real search running here for
// either of those to track, only this one static line to show; the
// next real runSearch resets the header's own color back to normal
// (see Panel.setSearchStatusColor) before showing anything else.
func (r *Root) showSearchError(msg string) {
	r.startSearchHere()
	r.cancelSearch()
	r.hideOverlay() // close the form, revealing the panel underneath
	r.panel.showSearchResults()
	// The only real call site (a non-existent Start-at, see runSearch)
	// means whatever scope was actually typed is exactly the broken
	// path msg is already complaining about — falling back to the
	// panel's own last real directory here instead gives the "continue
	// here" breadcrumb (see Panel.setSearchStatus) something genuinely
	// navigable, rather than one more click away from the same error.
	r.panel.searchBrowsePath = r.panel.path
	r.panel.setSearchStatusColor(r.theme.EntryError)
	r.setSearchStatus(msg)
}

// closeSearch cancels any in-flight search (see cancelSearch), closes
// the dialog if one's open (hideOverlay is a no-op otherwise — see its
// own doc comment), and — if search results are currently showing (see
// Panel.searchMode) — discards them, restoring the real directory the
// panel was showing before the search that produced them ever ran (see
// Panel.exitSearchResults). "I don't want this search, or these
// results, any more" — the one explicit way out of search mode that
// isn't picking a result (see Panel.activateRow's own searchMode
// branch). Two call sites: Escape/Cancel from the fields page, and —
// per the user's own explicit request — Escape directly on an
// already-showing results list too (wired as Panel.onSearchEscape in
// NewRoot): Escape always means "leave search entirely, back to where
// it started", never "reopen the form to refine" — "f" still does
// that, unchanged (see openSearch's own searchMode-aware reset).
func (r *Root) closeSearch() {
	r.cancelSearch()
	r.hideOverlay()
	r.showError(r.panel.exitSearchResults())
}

// cancelSearch stops whatever search.Run call is currently in flight,
// if any (see runSearch/streamSearchResults), and its paired
// animateSearchProgress ticker (both share the same ctx/search.Cancel)
// — so a slow "find /" started by an earlier search never keeps
// working, or racing a newer one's own results into the same list,
// once the user has moved on from it.
func (r *Root) cancelSearch() {
	if r.search.Cancel != nil {
		r.search.Cancel()
		r.search.Cancel = nil
	}
}

// parseIgnoreDirs splits the Ignored dirs field's comma-separated text
// into individual directory names/patterns (see search.Request.
// IgnoreDirs' own doc comment on how each is matched — against a
// single path *component*, via find's own -name test for EngineFind or
// filepath.Match for EngineLocate, never a full or partial path) —
// surrounding whitespace trimmed, empty entries (a trailing comma, or
// the field left blank) dropped.
//
// Also trims any leading/trailing "/" from each entry — a real user
// report: typing "/development" (reasonably expecting it to mean "the
// development directory") silently excluded nothing at all, since
// find's own -name test matches a bare basename, which can never
// contain a "/" to begin with — "/development" and "development/" are
// both patterns nothing could ever match, not stricter versions of
// "development". This can't turn a genuinely different exclusion into
// the wrong one (a bare name never had significant leading/trailing
// slashes to begin with), only turn an entry that could never match
// anything into the one the user almost certainly meant.
func parseIgnoreDirs(text string) []string {
	var dirs []string
	for _, part := range strings.Split(text, ",") {
		part = strings.Trim(strings.TrimSpace(part), "/")
		if part != "" {
			dirs = append(dirs, part)
		}
	}
	return dirs
}

// runSearch is the Search button's own action: builds a search.Request
// from the dialog's current state — Content left blank means a plain
// filename search on Filename's own value; Content filled in means a
// grep content search on Content's own value (always plain grep — see
// this func's own contentMode, and rerenderSearchDialog's own doc
// comment on Content's column for why there's no explicit tool choice
// any more), additionally restricted to files matching Filename first
// if that's *also* filled in (see Request.NamePattern's own doc
// comment) — cancels whatever search was previously running (see
// cancelSearch), and starts the new one on the bigger results page
// (see resizeSearchPages), streaming its matches in as they're found
// (see streamSearchResults) alongside an animated "still working"
// status line (see animateSearchProgress). Ignored dirs combines the
// Ignore-dirs-enable checkbox's own field (if checked) with a ".*"
// entry for Skip hidden (if checked) — see search.Request.IgnoreDirs'
// own doc comment on why the latter needs no separate mechanism of its
// own.
// persistSearchDefaults writes Engine/"Using shell patterns"/"Case
// sensitive"/"Skip hidden" back to settings, self-adapting the same way
// persistRsyncFlags/persistSedFlags already do — called once a real
// search has actually validated (see runSearch), so a rejected attempt
// (a typo'd Start-at, both Filename and Content left blank) never
// overwrites a previous, real default.
func (r *Root) persistSearchDefaults(engine search.Engine) {
	apply := func(key, value string) {
		if opt, ok := optionSpecByKey(key); ok {
			opt.apply(r, value)
		}
	}
	apply("search_engine", searchEngineConfigValue(engine))
	apply("search_shell_patterns", strconv.FormatBool(r.search.ShellPatterns))
	apply("search_case_sensitive", strconv.FormatBool(r.search.CaseSensitive))
	apply("search_skip_hidden", strconv.FormatBool(r.search.SkipHidden))
}

func (r *Root) runSearch() {
	contentMode := search.ContentNone
	if r.search.ContentValue != "" {
		contentMode = search.ContentGrep
	}

	// Filename search and content search each get their own independent
	// Mode, computed from their own MC-style checkbox — never a shared
	// "Glob/Keyword/Regex" selector (see this file's own history: the
	// two were deliberately split apart to match MC's real dialog, where
	// "Using shell patterns" only ever affects the filename match and
	// "Regular expression" only ever affects the content match).
	filenameMode := search.ModeRegex
	if r.search.ShellPatterns {
		filenameMode = search.ModeGlob
	}
	contentSearchMode := search.ModeKeyword
	if r.search.ContentRegex {
		contentSearchMode = search.ModeRegex
	}

	if r.search.FilenameValue == "" && r.search.ContentValue == "" {
		return
	}
	scope := r.panel.resolvePath(r.search.ScopeValue)
	engine := r.search.EngineOptions[r.search.EngineIdx].engine

	// A *plain* content search (Content filled in, Filename left blank
	// — nothing for locate itself to narrow with, so there's no
	// name-matching step for Engine to drive at all — see
	// runContentSearch's own doc comment) always uses Start-at exactly
	// the same way EngineFind's own content search already does,
	// completely regardless of which Engine is actually selected — per
	// the user's own explicit, repeated request that Engine be entirely
	// irrelevant here, not just "less relevant." An earlier version of
	// this tried to special-case locate by substituting the panel's own
	// current directory instead — wrong, and a real regression: Start-at
	// is exactly what a user reasonably expects a "start point" field to
	// mean, typed value and all, whether or not it happens to match
	// wherever the panel itself is currently sitting.
	plainContentSearch := contentMode != search.ContentNone && r.search.FilenameValue == ""

	// Checked for EngineFind, and now also for locate's own plain
	// content search (plainContentSearch, just above) — the one
	// EngineLocate case that genuinely uses scope for anything (every
	// other EngineLocate case leaves it dimmed and unused — see
	// scopeDimmed's own identical condition in rerenderSearchDialog,
	// which must stay in sync with this one).
	//
	// Without this, a typo'd or since-deleted Start-at directory ran
	// find(1) anyway — it exits complaining to stderr, this app's own
	// runner.go deliberately never treats a non-zero exit as an error
	// (see its own doc comment on why), so the search "succeeded" and
	// silently came back with nothing, indistinguishable from a real,
	// well-formed search that simply found no matches. The user's own
	// report: typing a real but non-existent path and searching just
	// says "No matches found" — this catches that case explicitly,
	// before ever shelling out, with a message that actually says what
	// went wrong — via showSearchError, not Root's own global error
	// overlay (see its own doc comment on why: closing the whole dialog
	// over a typo'd path was "so ein Game-Killer" for a real mistake
	// this cheap to fix).
	if engine == search.EngineFind || plainContentSearch {
		if info, err := os.Stat(scope); err != nil || !info.IsDir() {
			r.showSearchError(fmt.Sprintf("Search directory does not exist: %s", scope))
			return
		}
	}
	r.persistSearchDefaults(engine)

	var ignoreDirs []string
	if r.search.IgnoreEnabled {
		ignoreDirs = parseIgnoreDirs(r.search.IgnoreValue)
	}
	if r.search.SkipHidden {
		ignoreDirs = append(ignoreDirs, ".*")
	}

	req := search.Request{
		Scope:             scope,
		Engine:            engine,
		Content:           contentMode,
		IgnoreDirs:        ignoreDirs,
		CaseSensitive:     r.search.CaseSensitive,
		NonRecursive:      !r.search.Recursive,
		FollowSymlinks:    r.search.FollowSymlinks,
		WholeWords:        r.search.WholeWords,
		FirstHit:          r.search.FirstHit,
		IncludeArchives:   contentMode == search.ContentNone && r.search.IncludeArchives,
		IncludeCompressed: contentMode != search.ContentNone && r.search.IncludeCompressed,
	}
	// Content == ContentNone: Pattern is the filename match itself, run
	// through Engine directly. Otherwise: Pattern is what grep actually
	// searches for, and — per the user's own explicit request — a
	// Filename value alongside it additionally restricts *which* files
	// get grepped (NamePattern/NameMode — see Request's own doc comment)
	// rather than being silently ignored the moment Content has
	// anything typed into it; left blank, a content search still runs
	// across every file under Scope exactly as before.
	if contentMode == search.ContentNone {
		req.Pattern = r.search.FilenameValue
		req.Mode = filenameMode
	} else {
		req.Pattern = r.search.ContentValue
		req.Mode = contentSearchMode
		req.NamePattern = r.search.FilenameValue
		req.NameMode = filenameMode
	}

	r.startSearchHere()
	r.cancelSearch()
	ctx, cancel := context.WithCancel(context.Background())
	r.search.Cancel = cancel

	// Called from whichever background goroutine is actually doing the
	// work (the directory-progress walk, or one of several concurrent
	// archive-listing workers — see search.Request.OnProgress's own doc
	// comment), once per directory. Only remembers the latest one for
	// animateSearchProgress to show on its next tick: queueing a redraw
	// per directory made the walk wait for the screen.
	var currentPos atomic.Pointer[string]
	req.OnProgress = func(path string) { currentPos.Store(&path) }

	r.hideOverlay() // close the form, revealing the panel underneath
	r.panel.showSearchResults()
	// The hidden Easter egg's own Find trigger (see easteregg.go and
	// feature_ideas.txt's "Easter Egg" section) — a Filename search for
	// exactly "easteregg" (case-insensitive) always gets one extra,
	// synthetic result appended on top of whatever the real search
	// below finds, per the user's own explicit request: if a real file
	// genuinely named "easteregg" exists, it still shows up too,
	// completely unaffected. Filename only, not Content: the sentinel
	// is about what you're looking *for*, not text appearing inside a
	// file.
	if strings.EqualFold(strings.TrimSpace(r.search.FilenameValue), "easteregg") {
		r.panel.appendEasterEggSearchResult()
	}
	// scope is already validated at this point for every case that
	// actually checks it (see the os.Stat above) — the "continue here"
	// breadcrumb (see Panel.setSearchStatus) starts at the search's own
	// real scope, not wherever the panel happened to be before it.
	r.panel.searchBrowsePath = scope
	r.panel.setSearchStatusColor(r.theme.Text) // undo showSearchError's own red, if a previous run left it set
	r.search.AnimFrame = 0
	r.search.CurrentPos = ""
	r.search.LastDir = ""
	r.search.StartDir = scope
	r.renderSearchStatus()

	// Both wrapped in safeGo (see its own doc comment): a panic in
	// either one used to take the whole process down without even
	// restoring the terminal, since neither runs inside
	// tview.Application.Run's own call stack — onPanic here resets the
	// same "in progress" state cancelSearch already resets on the
	// normal completion path (see streamSearchResults), so a recovered
	// panic doesn't leave this search stuck believing it's still
	// running forever.
	onPanic := func() {
		r.cancelSearch()
		r.renderSearchStatus()
	}
	r.safeGo("search progress animation", onPanic, func() { r.animateSearchProgress(ctx, &currentPos) })
	results, errs := searchRun(ctx, req)
	r.safeGo("search", onPanic, func() { r.streamSearchResults(ctx, req, results, errs) })
}

// searchRun is search.Run — a package-level var, not called directly,
// so a test can override it (see search_test.go) and verify runSearch's
// own request-building without depending on real find/grep/locate
// being on $PATH, and without a background goroutine ever reaching
// r.app.QueueUpdateDraw with nothing running the event loop to drain
// it (see StartClock's own doc comment for the same concern this
// avoids the same way loadInitialSettings/userConfigFilePath already
// do for config I/O).
var searchRun = search.Run

// animateSearchProgress advances search.AnimFrame every
// hashAnimationInterval until ctx is done (see runSearch/cancelSearch)
// — the same ticker-driven "in progress" animation computeHashes' own
// animateHashProgress already uses, reusing hashAnimationFrames
// directly rather than a second, separately-defined set of frames.
func (r *Root) animateSearchProgress(ctx context.Context, currentPos *atomic.Pointer[string]) {
	ticker := time.NewTicker(hashAnimationInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if ctx.Err() != nil {
				return
			}
			r.app.QueueUpdateDraw(func() {
				if ctx.Err() != nil {
					return
				}
				r.search.AnimFrame++
				if pos := currentPos.Load(); pos != nil {
					r.search.CurrentPos = *pos
				}
				r.renderSearchStatus()
			})
		case <-ctx.Done():
			return
		}
	}
}

// renderSearchStatus paints the panel's own header status line (see
// Panel.setSearchStatus): the current animation frame, the Esc hint,
// then wherever the search actually is right now — search.CurrentPos,
// live from search.Request.OnProgress (see runSearch), whenever there
// is one; falling back to whatever directory streamSearchResults last
// saw a match in (search.LastDir) once progress has nothing to show
// (locate, or the search has already finished), and finally to Start
// at's own value (search.StartDir) until either one has anything at
// all.
//
// Goes through setSearchStatusLive, not the plain setSearchStatus every
// other caller uses (see its own doc comment): this line's own last
// part (dir) changes length on every single live update — a real user
// report that a trailing hint visibly jumped left and right along with
// it, distracting enough to be worse than not having a fixed position
// for it at all.
func (r *Root) renderSearchStatus() {
	frame := hashAnimationFrames[r.search.AnimFrame%len(hashAnimationFrames)]
	dir := r.search.CurrentPos
	if dir == "" {
		dir = r.search.LastDir
	}
	if dir == "" {
		dir = r.search.StartDir
	}
	r.setSearchStatusLive(frame, dir)
}

// searchEscHint reminds the user, regardless of a search's own outcome
// (still running, done, no matches, or the non-existent-Start-at error
// — see showSearchError) that Escape is always there to leave —
// closing the results and returning to the directory the search
// started from (see closeSearch/Panel.onSearchEscape), not reopening
// the form the way it used to; "f" does that instead now, per the
// user's own explicit request. setSearchStatus/setSearchStatusLive are
// the only two places the panel's own header status text actually gets
// set while search results are showing (see their own doc comments),
// so the hint can never be left off some future third one, whichever
// of the two it ends up using.
const searchEscHint = "(Esc: close)"

// setSearchStatus sets the panel's own header status to text, with
// searchEscHint appended at the end — streamSearchResults' own final
// "Done — N found" and showSearchError's own error message, both a
// single, one-time value with nothing long and live-changing after it,
// so a trailing hint never visibly moves once it's shown (see
// renderSearchStatus's own doc comment on why its own live line needs
// setSearchStatusLive instead).
func (r *Root) setSearchStatus(text string) {
	r.searchTarget().setSearchStatus(strings.TrimSpace(text + " " + searchEscHint))
}

// setSearchStatusLive is renderSearchStatus's own variant: prefix (the
// animation frame) and detail (dir) are composed with searchEscHint
// sandwiched between them — "prefix hint detail" — rather than
// appended at the very end the way setSearchStatus does, per the
// user's own explicit request: detail changes length on every live
// update, so keeping the hint right after the (fixed-width) animation
// frame instead keeps its own on-screen position stable regardless of
// how long detail currently is.
func (r *Root) setSearchStatusLive(prefix, detail string) {
	r.searchTarget().setSearchStatus(strings.TrimSpace(prefix + " " + searchEscHint + " " + detail))
}

// noSearchResultsText is folded into the final status line (see
// streamSearchResults) when a search finishes without a single match,
// instead of just "Done — 0 found" on its own — easily read as "the
// search didn't do anything" otherwise (a real user report). For a
// locate-engine filename search specifically, it also names the single
// most likely reason: locate answers entirely from its own prebuilt
// index (updatedb), which — unlike a live find/grep — can be hours or
// days stale and simply doesn't know about a file created (or
// renamed, or deleted) since the last run.
func noSearchResultsText(req search.Request) string {
	if req.Engine == search.EngineLocate && req.Content == search.ContentNone {
		return "Done — 0 found (locate's own index may be stale — see Engine: find for a live search instead)"
	}
	return "Done — 0 found"
}

// searchRenderInterval is the shortest time between two redraws while
// results stream in. The very first result always shows immediately.
const searchRenderInterval = 150 * time.Millisecond

// maxSearchResults is where a search stops by itself: far more hits than
// anyone scrolls through, and every one of them costs memory and time on
// every redraw — a content search for "e" across a home directory easily
// finds millions. The final status line says so.
const maxSearchResults = 50_000

// streamSearchResults drains results/errs (see search.Run) on a
// background goroutine, adding matches to the panel in batches (see
// batchSearchResults) via QueueUpdateDraw — the same "background work,
// draw updates queued onto the UI goroutine" shape StartClock's own
// ticker already uses. Every queued update first checks ctx.Err(): once
// a newer search has cancelled this one (see cancelSearch/runSearch),
// any of this goroutine's own updates still sitting in the queue skip
// themselves instead of appending stale results (or a stale error) on
// top of the new search's own, already-cleared listing. Each batch also
// updates search.LastDir — see renderSearchStatus.
func (r *Root) streamSearchResults(ctx context.Context, req search.Request, results <-chan search.Result, errs <-chan error) {
	count, limited := batchSearchResults(ctx, results, maxSearchResults, func(batch []searchResultEntry) {
		r.app.QueueUpdateDraw(func() {
			if ctx.Err() != nil {
				return
			}
			r.search.LastDir = filepath.Dir(batch[len(batch)-1].Name)
			r.searchTarget().appendSearchResults(batch)
		})
	})
	var err error
	if !limited { // a limited search is still running, so errs isn't closed yet
		select {
		case err = <-errs:
		case <-ctx.Done():
		}
	}
	r.app.QueueUpdateDraw(func() {
		if ctx.Err() != nil {
			return
		}
		r.finishSearch(req, count, limited, err)
	})
}

// batchSearchResults collects results and hands them to show in batches,
// until results closes, ctx is done, or limit is reached (limited then
// reports true). show is expected to block until the batch is on screen;
// the pause after it grows with how long that took, so even a listing
// that has become slow to redraw leaves the UI most of the time free to
// react to input.
func batchSearchResults(ctx context.Context, results <-chan search.Result, limit int, show func([]searchResultEntry)) (count int, limited bool) {
	var pending []searchResultEntry
	var pause <-chan time.Time // nil: free to show right away
	flush := func() {
		if len(pending) == 0 {
			return
		}
		start := time.Now()
		show(pending)
		pending = nil
		pause = time.After(max(searchRenderInterval, 5*time.Since(start)))
	}
	for {
		select {
		case res, ok := <-results:
			if !ok {
				flush()
				return count, false
			}
			pending = append(pending, newSearchResultEntry(res))
			count++
			if count == limit {
				flush()
				return count, true
			}
			if pause == nil {
				flush()
			}
		case <-pause:
			pause = nil
			flush()
		case <-ctx.Done():
			return count, false
		}
	}
}

// finishSearch settles the status line once a search is over: "Done — N
// found", noSearchResultsText(req) for none at all (an empty listing on
// its own reads exactly like a real directory that's simply empty, not
// "your search found nothing"), or, in the same red showSearchError
// uses, why it couldn't run.
func (r *Root) finishSearch(req search.Request, count int, limited bool, err error) {
	switch {
	case err != nil:
		r.searchTarget().setSearchStatusColor(r.theme.EntryError)
		r.setSearchStatus("Search failed — " + tview.Escape(err.Error()))
	case limited:
		r.setSearchStatus(fmt.Sprintf("Stopped after %d found — narrow the search to see the rest", count))
	case count == 0:
		r.setSearchStatus(noSearchResultsText(req))
	default:
		r.setSearchStatus(fmt.Sprintf("Done — %d found", count))
	}
	// The search itself is over, but nothing else would ever stop
	// animateSearchProgress's own ticker on its own — cancelSearch is
	// otherwise only called by a *newer* search starting, or the dialog
	// closing. Left running, it would silently overwrite the text set
	// just above within hashAnimationInterval. For a limited search this
	// is also what actually stops it.
	r.cancelSearch()
}

// applySearchTheme themes the Search/Find dialog — guarded the same
// way applyBatchRenameTheme is (applyTheme also runs from NewRoot,
// before the search dialog has built any of these).
func (r *Root) applySearchTheme(theme config.ResolvedTheme) {
	if r.search.Top == nil {
		return
	}
	r.search.Top.SetBackgroundColor(theme.SurfaceBackground)
	r.search.Left.SetBackgroundColor(theme.SurfaceBackground)
	r.search.Right.SetBackgroundColor(theme.SurfaceBackground)
	styleInput(r.search.EditField, theme, true)
	r.search.Buttons.SetBackgroundColor(theme.SurfaceBackground)
	styleButton(r.search.CancelBtn, theme)
	styleButton(r.search.SearchBtn, theme)
	// FocusedBackground, fixed — Search is a single-layer, always-modal
	// dialog nothing else ever stacks on top of, the same reasoning
	// confirmDialogTitleBar/chmodTitleBar/sed.TitleBar already follow.
	r.search.TitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.search.TitleBar.SetTextColor(theme.TextColor)
	r.rerenderSearchDialog() // repaints focusTag/dimTag's own style tags with the new theme
}
