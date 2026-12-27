package ui

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/config"
)

// isolateInitialSettings overrides loadInitialSettings (see theme.go) to
// return settings/schemes/nil-warnings for the duration of t, restoring
// the previous override (TestMain's own fixed-default one) afterward —
// the same save/restore-via-t.Cleanup shape as isolateUserConfigFile,
// for tests that need NewRoot to see specific schemes rather than just
// the "default" one TestMain's override provides.
func isolateInitialSettings(t *testing.T, settings config.Settings, schemes []config.NamedTheme) {
	t.Helper()
	original := loadInitialSettings
	loadInitialSettings = func() (config.Settings, map[string]config.Origin, []config.NamedTheme, []string) {
		return settings, map[string]config.Origin{}, schemes, nil
	}
	t.Cleanup(func() { loadInitialSettings = original })
}

// solarizedTheme is a minimal non-default scheme used throughout this
// file — just distinct enough from config.DefaultTheme() (a different
// AccentBackground) to prove a scheme switch actually took effect,
// without needing every field filled in (Resolve fills the rest from
// DefaultTheme — see its own doc comment).
func solarizedTheme() config.Theme {
	return config.Theme{Name: "Solarized", AccentBackground: "#002b36"}
}

// TestOpenOptionsShowsTheActiveSchemeAsAValue pins that the Options
// screen opens on the Appearance category with the color scheme's own
// current value rendered by its display name — not by the config slug,
// and not as a bare list of schemes the way the old overlay this
// replaced did.
func TestOpenOptionsShowsTheActiveSchemeAsAValue(t *testing.T) {
	schemes := []config.NamedTheme{
		{Slug: "default", Theme: config.DefaultTheme()},
		{Slug: "solarized", Theme: solarizedTheme()},
	}
	isolateInitialSettings(t, config.Settings{ColorScheme: "solarized", Language: "en"}, schemes)

	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.openOptions()
	if r.activePage != optionsPage {
		t.Fatalf("activePage = %q, want %q", r.activePage, optionsPage)
	}

	row, ok := optionRowByKey(r, "color_scheme")
	if !ok {
		t.Fatal("no color_scheme row in the Appearance category")
	}
	// Trimmed: the cells are space-padded to fixed column widths (see
	// padRight) so the columns line up across categories.
	if got := strings.TrimSpace(r.options.Table.GetCell(row, optionsColValue).Text); got != "Solarized" {
		t.Errorf("color scheme value cell = %q, want %q", got, "Solarized")
	}
}

// optionRowByKey finds the table row currently showing the setting named
// key, in whichever category is selected — the *table* row, via
// optionCategoryDisplayRows, not the setting's own index into
// cat.options: the two only coincide for a category with no subsection
// headers ahead of it (see optionSpec.section's own doc comment), which
// most categories are, but Behavior's own Copy & Move settings sit
// after one.
func optionRowByKey(r *Root, key string) (int, bool) {
	cat, ok := r.currentOptionCategory()
	if !ok {
		return 0, false
	}
	// Against the live, filtered display — the same rows
	// activateOptionRow/optionAtRow actually operate on by row number,
	// so a row index this returns is directly usable there. A row
	// optionSpec.visible currently hides for r's own live state is
	// correctly reported as "not found" here too: there is no row
	// number for it to click.
	for row, dr := range optionCategoryDisplayRows(r, cat) {
		if dr.header == "" && dr.opt.key == key {
			return row, true
		}
	}
	return 0, false
}

func TestApplyColorSchemeAppliesLiveAndPersists(t *testing.T) {
	schemes := []config.NamedTheme{
		{Slug: "default", Theme: config.DefaultTheme()},
		{Slug: "solarized", Theme: solarizedTheme()},
	}
	isolateInitialSettings(t, config.DefaultSettings(), schemes)
	path := isolateUserConfigFile(t)

	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.applyColorScheme("solarized")

	wantTheme := solarizedTheme().Resolve()
	if r.theme.AccentBackground != wantTheme.AccentBackground {
		t.Errorf("r.theme.AccentBackground = %v, want %v (applied live)", r.theme.AccentBackground, wantTheme.AccentBackground)
	}
	// The main panel's own background, pinned to a real themed value
	// (PanelBackground) rather than left as the terminal's own default —
	// per the user's own explicit request (see paintStaticChrome).
	if got := r.panel.table.GetBackgroundColor(); got != wantTheme.PanelBackground {
		t.Errorf("r.panel.table background = %v, want %v (applyTheme should have repainted it)", got, wantTheme.PanelBackground)
	}
	// AccentBackground: r.menu's own content now shares the same
	// constant "normal panel background" every panel's content area does
	// — menuTitleBar (its title bar) is EditableBackground here because
	// the menu isn't even open (see updateOverlayTitleBarColors' own
	// doc comment for the full active/inactive behavior, pinned in
	// TestUpdateOverlayTitleBarColorsTracksActiveOverlay).
	if r.menu.GetBackgroundColor() != wantTheme.AccentBackground {
		t.Errorf("r.menu background = %v, want %v (applyTheme should have repainted it)", r.menu.GetBackgroundColor(), wantTheme.AccentBackground)
	}
	if r.menuTitleBar.GetBackgroundColor() != wantTheme.EditableBackground {
		t.Errorf("r.menuTitleBar background = %v, want %v (applyTheme should have repainted it)", r.menuTitleBar.GetBackgroundColor(), wantTheme.EditableBackground)
	}
	if r.settings.ColorScheme != "solarized" {
		t.Errorf("r.settings.ColorScheme = %q, want %q", r.settings.ColorScheme, "solarized")
	}

	values, _, err := config.ParseFile(path)
	if err != nil {
		t.Fatalf("ParseFile(%q): %v", path, err)
	}
	if values["color_scheme"] != "solarized" {
		t.Errorf("persisted color_scheme = %q, want %q, file contents: %v", values["color_scheme"], "solarized", values)
	}
}

// TestApplyColorSchemeUnknownSlugFallsBackToDefault pins
// FindColorScheme's own fallback (see its doc comment) end to end
// through applyColorScheme — e.g. a config still referencing a scheme
// file that's since been deleted.
func TestApplyColorSchemeUnknownSlugFallsBackToDefault(t *testing.T) {
	isolateUserConfigFile(t)

	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.applyColorScheme("does-not-exist")

	want := config.DefaultTheme().Resolve()
	if r.theme != want {
		t.Errorf("r.theme = %+v, want DefaultTheme().Resolve() = %+v", r.theme, want)
	}
}

// TestNewRootRestoresGlobalsFromSettings pins the user's own request:
// breakthrough starts up with the "Globals" toggles (showHidden/
// sizeBytes/mtimeUnix) it last saved, not always config.DefaultSettings'
// own built-in default.
func TestNewRootRestoresGlobalsFromSettings(t *testing.T) {
	isolateInitialSettings(t, config.Settings{
		ColorScheme: "default",
		Language:    "en",
		ShowHidden:  false,
		SizeBytes:   true,
		MtimeUnix:   true,
	}, config.LoadColorSchemes("", ""))

	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	if r.panel.showHidden {
		t.Error("panel.showHidden = true, want false (restored from settings)")
	}
	if !r.panel.sizeBytes {
		t.Error("panel.sizeBytes = false, want true (restored from settings)")
	}
	if !r.panel.mtimeUnix {
		t.Error("panel.mtimeUnix = false, want true (restored from settings)")
	}
}

// TestGlobalsTogglesPersist pins that each of the three "Globals"
// toggles saves its new value to the user's config file (see
// persistSetting), the same as a color-scheme pick already does (see
// TestApplyColorSchemeAppliesLiveAndPersists) — so it's still in effect
// next time breakthrough starts (see TestNewRootRestoresGlobalsFromSettings).
func TestGlobalsTogglesPersist(t *testing.T) {
	path := isolateUserConfigFile(t)

	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.toggleHidden()
	r.toggleSizeBytes()
	r.toggleMtimeUnix()

	values, _, err := config.ParseFile(path)
	if err != nil {
		t.Fatalf("ParseFile(%q): %v", path, err)
	}
	want := map[string]string{
		"show_hidden": strconv.FormatBool(r.panel.showHidden),
		"size_bytes":  strconv.FormatBool(r.panel.sizeBytes),
		"mtime_unix":  strconv.FormatBool(r.panel.mtimeUnix),
	}
	for key, wantValue := range want {
		if values[key] != wantValue {
			t.Errorf("persisted %s = %q, want %q, file: %v", key, values[key], wantValue, values)
		}
	}
}

// TestApplyColorSchemeWithNoUserConfigTierDoesNotError pins
// applyColorScheme's own documented behavior when userConfigFilePath
// returns "" (see config.UserDir's doc comment on when that happens):
// the live switch still applies, just without persisting — no error is
// reported for having nothing to persist to.
func TestApplyColorSchemeWithNoUserConfigTierDoesNotError(t *testing.T) {
	original := userConfigFilePath
	userConfigFilePath = func() string { return "" }
	t.Cleanup(func() { userConfigFilePath = original })

	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.applyColorScheme("default")
	if r.activePage == errorPage {
		t.Errorf("applyColorScheme should not report an error just because there's no user config tier, got: %q", r.errorView.GetText(true))
	}
}

// TestOpenOptionsEscapeClosesTheScreen pins Escape from the settings
// table — which, unlike a List, has no DoneFunc of its own, so this only
// works because captureOptionsKey handles it for every focus stop on the
// screen (see its own doc comment).
func TestOpenOptionsEscapeClosesTheScreen(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.openOptions()
	r.options.Table.InputHandler()(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone), func(tview.Primitive) {})

	if r.activePage != "" {
		t.Errorf("activePage = %q after Escape, want closed", r.activePage)
	}
}

// TestOptionsSchemeCyclesImmediately pins the enum path: activating the
// color scheme row sets the next scheme there and then, with no picker
// dialog in between — per the user's own explicit request that every
// option be set immediately.
func TestOptionsSchemeCyclesImmediately(t *testing.T) {
	schemes := []config.NamedTheme{
		{Slug: "default", Theme: config.DefaultTheme()},
		{Slug: "solarized", Theme: solarizedTheme()},
	}
	isolateInitialSettings(t, config.DefaultSettings(), schemes)
	isolateUserConfigFile(t)

	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.openOptions()
	row, ok := optionRowByKey(r, "color_scheme")
	if !ok {
		t.Fatal("no color_scheme row in the Appearance category")
	}

	r.activateOptionRow(row)

	if r.settings.ColorScheme != "solarized" {
		t.Errorf("ColorScheme = %q after one activation, want the next scheme %q", r.settings.ColorScheme, "solarized")
	}
	if r.activePage != optionsPage {
		t.Errorf("activePage = %q, want no dialog to have opened at all", r.activePage)
	}

	// And it wraps back around.
	r.activateOptionRow(row)
	if r.settings.ColorScheme != "default" {
		t.Errorf("ColorScheme = %q after wrapping, want %q", r.settings.ColorScheme, "default")
	}
}

// TestOptionsShortcutRespectsGuard is OptionsShortcut's own
// TestToggleHiddenShortcutRespectsGuard-style pin: Ctrl+O only opens
// Options while acceptsGlobalShortcut's guard passes.
func TestOptionsShortcutRespectsGuard(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	r.app.SetFocus(r.bashLine)
	r.OptionsShortcut()
	if r.activePage == optionsPage {
		t.Error("OptionsShortcut should no-op while the bash line has focus")
	}

	r.app.SetFocus(r.panel)
	r.OptionsShortcut()
	if r.activePage != optionsPage {
		t.Errorf("activePage = %q after OptionsShortcut with the guard passing, want %q", r.activePage, optionsPage)
	}
}

func TestColorTagFormatsHex(t *testing.T) {
	if got, want := colorTag(tcell.NewRGBColor(0x11, 0x22, 0x33)), "#112233"; got != want {
		t.Errorf("colorTag(#112233) = %q, want %q", got, want)
	}
}

func TestApplyThemeRepaintsPanel(t *testing.T) {
	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}

	custom := solarizedTheme().Resolve()
	r.applyTheme(custom)

	if r.panel.theme != custom {
		t.Errorf("r.panel.theme = %+v, want %+v — applyTheme should propagate to the panel", r.panel.theme, custom)
	}
	if r.panel.header.GetBackgroundColor() != custom.AccentBackground {
		t.Errorf("r.panel.header background = %v, want %v", r.panel.header.GetBackgroundColor(), custom.AccentBackground)
	}
}

// TestOptionsPersistDoesNotClobberOtherKeys pins that applyColorScheme's
// write (see config.SetKey) preserves a language key already present in
// the user config file — the same "preserve everything else" contract
// config.SetKey's own tests already pin at the config-package level,
// exercised here end to end through the UI action that actually calls it.
func TestOptionsPersistDoesNotClobberOtherKeys(t *testing.T) {
	path := isolateUserConfigFile(t)
	if err := config.SetKey(path, "language", "de"); err != nil {
		t.Fatalf("SetKey: %v", err)
	}

	dir := fixtureDir(t)
	r, err := NewRoot(tview.NewApplication(), dir)
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.applyColorScheme("default")

	values, _, err := config.ParseFile(path)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	if values["language"] != "de" {
		t.Errorf("language = %q after a color-scheme save, want it preserved as %q, file: %v", values["language"], "de", values)
	}
	if values["color_scheme"] != "default" {
		t.Errorf("color_scheme = %q, want %q, file: %v", values["color_scheme"], "default", values)
	}
}

// TestIntSettingsAreClampedToUsableValues: a follow interval of 0 crashed
// the whole program (time.NewTicker), whether typed or read from a file.
func TestIntSettingsAreClampedToUsableValues(t *testing.T) {
	defaults := config.DefaultSettings()
	s := defaults
	clampIntSettings(&s)
	if !reflect.DeepEqual(s, defaults) {
		t.Errorf("the defaults themselves were changed: %+v", s)
	}

	s.LogAuditFollowIntervalMS, s.LogAuditJournalLines = 0, -5
	s.TrashQuotaPercent, s.DuplicateNumberPadding = 900, 1<<40
	clampIntSettings(&s)
	if s.LogAuditFollowIntervalMS != 250 || s.LogAuditJournalLines != 10 || s.TrashQuotaPercent != 100 || s.DuplicateNumberPadding != 20 {
		t.Errorf("not clamped: interval=%d lines=%d quota=%d padding=%d",
			s.LogAuditFollowIntervalMS, s.LogAuditJournalLines, s.TrashQuotaPercent, s.DuplicateNumberPadding)
	}

	isolateUserConfigFile(t)
	r, err := NewRoot(tview.NewApplication(), t.TempDir())
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	found := map[string]bool{}
	for _, category := range optionCategories() {
		for _, opt := range category.options {
			if opt.key == "log_audit_follow_interval_ms" {
				opt.apply(r, "0")
			}
			if _, ok := intSettingRanges[opt.key]; ok {
				found[opt.key] = true
			}
		}
	}
	if r.settings.LogAuditFollowIntervalMS != 250 {
		t.Errorf("typed 0 gave %d, want 250", r.settings.LogAuditFollowIntervalMS)
	}
	if len(found) != len(intSettingRanges) {
		t.Errorf("only %v of the keys in intSettingRanges are real options", found)
	}
}
