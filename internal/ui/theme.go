package ui

import (
	"fmt"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/config"
)

// loadInitialSettings resolves breakthrough's on-disk settings and
// available color schemes at startup (see NewRoot) — a package-level var
// rather than a direct config.Load/LoadColorSchemes call, so tests can
// override it (see TestMain in bottombar_test.go) and stay isolated from
// whatever a real /etc/breakthrough or ~/.config/breakthrough on the
// machine running `go test` might actually contain — the same class of
// problem the bash-history tests solved via a forced HISTFILE (see
// historyFilePath).
// Also returns each setting's own origin (see config.LoadWithOrigins) —
// which tier the effective value actually came from — for the Options
// screen to show alongside each value, and to make its "reset" honest
// (see Root.resetSetting).
var loadInitialSettings = func() (config.Settings, map[string]config.Origin, []config.NamedTheme, []string) {
	settings, origins, warnings := config.LoadWithOrigins(config.SystemConfigFile(), config.UserConfigFile())
	// One-time cleanup for whoever still has the pre-per-provider
	// consigliere_model/consigliere_effort lines (see
	// config.ConsigliereModel's own doc comment) — must run here, not
	// inside LoadWithOrigins itself, since it needs to write back to
	// the user's own config file, something a plain parse-and-merge
	// otherwise never does.
	config.MigrateLegacyConsigliereModelEffort(&settings, config.UserConfigFile())
	clampIntSettings(&settings)
	schemes := config.LoadColorSchemes(config.SystemColorSchemeDir(), config.UserColorSchemeDir())
	return settings, origins, schemes, warnings
}

// userConfigFilePath is where a setting change gets persisted (see
// persistSetting) — a separate override point from loadInitialSettings
// itself, so a test that exercises persistence can isolate just the
// write without also having to fake every Load/LoadColorSchemes call.
var userConfigFilePath = config.UserConfigFile

// persistSetting saves one key to the user's config file (see
// config.SetKey/userConfigFilePath) — a color-scheme pick (see
// applyColorScheme) or a "Globals" toggle (see Root.toggleHidden/
// toggleSizeBytes/toggleMtimeUnix) — so breakthrough remembers it across
// restarts instead of always resetting to config.DefaultSettings' own
// built-in default. Best-effort: a failure to persist is reported (see
// showError) but doesn't undo whatever was already applied live — the
// new value is in effect either way, just not guaranteed to survive a
// restart if saving it failed.
func (r *Root) persistSetting(key, value string) {
	if r.suppressPersist {
		// Deliberately applying a value that came *from* disk (a reset,
		// or a reload after an external edit) — writing it straight back
		// would undo the very thing that produced it. See
		// applyWithoutPersisting.
		return
	}
	path := userConfigFilePath()
	if path == "" {
		return // no user config tier available (see config.UserDir's own doc comment) — nothing to persist to
	}
	if err := config.SetKey(path, key, value); err != nil {
		r.showError(fmt.Errorf("saving %s: %w", key, err))
		return
	}
	r.settingOrigins[key] = config.OriginUser
}

// applyWithoutPersisting runs fn with persistSetting suppressed.
//
// Exists for the two places that apply a value which already reflects
// what's on disk: resetting a setting (see resetOptions) and reloading
// after the config file was edited externally (see
// reloadSettingsFromDisk). Both have to put the value into effect
// through the setting's own normal apply path — that's where all the
// live consequences live, from reloading every tab to relabelling the
// context menu — but must not write it back out, which for a reset
// would re-create the exact key the reset just removed.
//
// Restores the previous value rather than clearing the flag outright,
// so nesting can't silently re-enable persistence half way through.
func (r *Root) applyWithoutPersisting(fn func()) {
	previous := r.suppressPersist
	r.suppressPersist = true
	defer func() { r.suppressPersist = previous }()
	fn()
}

// resetSetting is persistSetting's counterpart: it removes key from the
// user's own config file entirely (see config.UnsetKey) rather than
// writing a default value into it, so the effective value falls back
// through the tiers — to a system administrator's setting where one
// exists, and only to the built-in default where none does.
//
// Returns the value now in force, which the caller applies the same way
// it would apply any other change: this only touches what's stored, not
// what's currently running. Deliberately split that way — the "apply a
// value" half is already written once per setting (see
// optionSpec.apply), and reset has no business duplicating it.
func (r *Root) resetSetting(key string) string {
	path := userConfigFilePath()
	if path != "" {
		if err := config.UnsetKey(path, key); err != nil {
			r.showError(fmt.Errorf("resetting %s: %w", key, err))
			return r.effectiveSettingValue(key)
		}
	}

	// Re-read from disk rather than assuming the built-in default: the
	// whole point of removing the key is to find out what the tier below
	// actually has, which only a fresh merge can answer.
	_, origins, _, _ := loadInitialSettings()
	if origin, ok := origins[key]; ok {
		r.settingOrigins[key] = origin
	} else {
		r.settingOrigins[key] = config.OriginDefault
	}
	return r.effectiveSettingValue(key)
}

// effectiveSettingValue is the value key currently has on disk once both
// tiers are merged — what resetSetting hands back for the caller to
// apply. Falls back to the built-in default for an unrecognized key,
// which can't happen through the Options screen (it only ever names
// keys from config.SettingDocs) but is the safe answer regardless.
func (r *Root) effectiveSettingValue(key string) string {
	settings, _, _, _ := loadInitialSettings()
	if value, ok := settingValueByKey(settings, key); ok {
		return value
	}
	if doc, ok := config.FindSettingDoc(key); ok {
		return doc.Default
	}
	return ""
}

// colorTag renders c as the color specifier tview's own "[fg:bg:flags]"
// tag syntax expects (see propertiesBuilder.focusTag) — a "#rrggbb" hex
// value, so a themed color always round-trips exactly rather than
// depending on tview's own tag-color name table agreeing with
// tcell.GetColor's.
func colorTag(c tcell.Color) string {
	return fmt.Sprintf("#%06x", c.Hex())
}

// applyTviewDefaultTheme points tview.Styles — the package-level fallback
// every primitive falls back to for whatever it never had set explicitly
// (a forgotten SetBackgroundColor/SetBorderColor/SetTitleColor call, or a
// plain tview.NewBox() nobody styled at all) — at the active theme instead
// of tview's own built-in black/blue/white default.
//
// tview.NewBox (and everything built on top of it) copies these values
// into the primitive's own fields at construction time, not at Draw
// time — so this only helps a widget built *after* it runs. That's why
// NewRoot calls it first, before building the widget tree at all (see
// its own call site), not only here. The call in applyTheme exists for
// the other direction: a live color-scheme switch (see
// applyColorScheme), so any primitive built afterwards — a dialog opened
// for the first time post-switch — still starts from the new theme
// rather than the one active at startup. Widgets already built before a
// switch are unaffected either way; they rely on their own explicit
// styleX call elsewhere in applyTheme to pick up the change live.
func applyTviewDefaultTheme(theme config.ResolvedTheme) {
	tview.Styles.PrimitiveBackgroundColor = theme.SurfaceBackground
	tview.Styles.ContrastBackgroundColor = theme.AccentBackground
	tview.Styles.MoreContrastBackgroundColor = theme.InputFocusedBackground
	tview.Styles.BorderColor = theme.BorderColor
	tview.Styles.TitleColor = theme.TextColor
	tview.Styles.GraphicsColor = theme.BorderColor
	tview.Styles.PrimaryTextColor = theme.TextColor
	tview.Styles.SecondaryTextColor = theme.MutedTextColor
	tview.Styles.TertiaryTextColor = theme.MutedTextColor
	tview.Styles.InverseTextColor = theme.Text
	tview.Styles.ContrastSecondaryTextColor = theme.Text
}

// applyTheme switches every widget Root owns directly to theme, plus
// Properties (via a re-render — its own colors are baked into style tags
// propertiesBuilder.focusTag generates, not looked up live) and the
// panel (see Panel.applyTheme, which additionally reloads to repaint
// each row's own cell colors). Called once from NewRoot with whatever
// was loaded from disk (see loadInitialSettings), and again by
// applyColorScheme whenever the Options overlay picks a different
// scheme.
func (r *Root) applyTheme(theme config.ResolvedTheme) {
	r.theme = theme
	applyTviewDefaultTheme(theme)   // see its own doc comment
	r.updateOverlayTitleBarColors() // properties.TitleBar/menuTitleBar — see its own doc comment

	// AccentBackground: the shared, constant "normal panel background"
	// every panel now uses (see properties.Text's own comment below for
	// the full reasoning) — menuTitleBar's own background is set via
	// updateOverlayTitleBarColors below instead, since — per the user's
	// own explicit request — it now depends on whether the context menu
	// is the currently active overlay, the same as properties.TitleBar.
	styleList(r.menu, theme)
	r.menuTitleBar.SetTextColor(theme.Text)

	// FocusedBackground, not AccentBackground: rename/prompt are always
	// the one thing accepting keystrokes for as long as they're shown at
	// all (both are modal, single-field overlays — see openRename/
	// openPrompt), the same "always the active input" reasoning
	// headerEdit's own comment gives above, per the user's own explicit
	// request that every input field in the app follow this same
	// convention consistently.
	styleInput(r.rename, theme, true)
	r.rename.SetLabelColor(theme.TextColor)

	styleInput(r.prompt, theme, true)
	r.prompt.SetLabelColor(theme.TextColor)

	// FocusedBackground, fixed rather than active/inactive-dependent the
	// way properties.TitleBar/menuTitleBar are (see updateOverlayTitleBarColors):
	// quitConfirm/confirmDialog are single-layer, always-modal blocking
	// dialogs, never themselves the base a further overlay stacks on top
	// of the way Properties/Menu/Help can be — the same reasoning
	// options.TitleBar's own fixed FocusedBackground already follows.
	styleList(r.quitConfirm, theme)
	r.quitConfirmTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.quitConfirmTitleBar.SetTextColor(theme.TextColor)

	styleList(r.confirmDialog, theme)
	r.confirmDialogTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.confirmDialogTitleBar.SetTextColor(theme.TextColor)

	styleList(r.activity.NoticeList, theme)
	r.activity.NoticeTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.activity.NoticeTitleBar.SetTextColor(theme.TextColor)

	// scrollAcknowledgeNotice (see scrollacknowledge.go) — same
	// "single-layer, always-modal, fixed FocusedBackground" reasoning
	// as confirmDialog/quitConfirm just above; the message itself gets
	// consigliere.History's own ordinary SurfaceBackground/TextColor
	// pairing, not activityLogNotice's red error one, since this isn't
	// an error notice.
	styleList(r.scrollAcknowledgeList, theme)
	r.scrollAcknowledgeTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.scrollAcknowledgeTitleBar.SetTextColor(theme.TextColor)
	r.scrollAcknowledgeMessageView.SetBackgroundColor(theme.SurfaceBackground)
	r.scrollAcknowledgeMessageView.SetTextColor(theme.TextColor)
	// ErrorBackground/Text, the same pairing errorView itself already
	// uses (see this function's own call just below) — the user's own
	// explicit request that this notice's message read "in rot (wie die
	// ja sonst auch aussehen)", i.e. exactly like any other error text in
	// this app rather than a one-off color.
	r.activity.NoticeMessageView.SetTextColor(theme.Text)
	r.activity.NoticeMessageView.SetBackgroundColor(theme.ErrorBackground)
	styleButton(r.activity.NoticeCancelButton, theme)
	styleButton(r.activity.NoticeOKButton, theme)
	// SurfaceBackground, matching styleList's own call just above — a
	// plain tview.NewBox() defaults to tview's own built-in
	// PrimitiveBackgroundColor otherwise, the same mismatch
	// duplicate.Spacer/compress.Spacer/rsync.Spacer's own doc comments
	// already warn about.
	r.activityLogNoticeSpacer1.SetBackgroundColor(theme.SurfaceBackground)
	r.activityLogNoticeSpacer2.SetBackgroundColor(theme.SurfaceBackground)

	// styleList(r.pasteConflictDialog, ...) and the title bar's own
	// coloring were both simply missing before — unlike every other List
	// in this app, this one was never themed at all. FocusedBackground,
	// fixed rather than active/inactive-dependent: this dialog is a
	// single-layer, always-modal overlay nothing else ever stacks on top
	// of, the same reasoning quitConfirm/confirmDialog's own (still
	// title-bar-less on this branch) styling already follows.
	styleList(r.pasteConflictDialog, theme)
	r.pasteConflictDialogTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.pasteConflictDialogTitleBar.SetTextColor(theme.TextColor)

	// Same single-layer, always-modal reasoning as pasteConflictDialog
	// just above — see pastepause.go's own package doc comment.
	styleList(r.pastePauseDialog, theme)
	r.pastePauseDialogTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.pastePauseDialogTitleBar.SetTextColor(theme.TextColor)

	// Same single-layer, always-modal reasoning — see bgjobcancel.go's
	// own package doc comment.
	styleList(r.bgJobCancelDialog, theme)
	r.bgJobCancelDialogTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.bgJobCancelDialogTitleBar.SetTextColor(theme.TextColor)

	styleList(r.picker, theme)

	r.errorView.SetTextColor(theme.Text)
	r.errorView.SetBackgroundColor(theme.ErrorBackground)

	// AccentBackground: the "Bash Prompt Editor" (see
	// bashconsole.go/bashHintText) is one of the panels the user's own
	// explicit request named directly — its content area (bashLine) gets
	// the same shared, constant "normal panel background" every other
	// one has now. bashHint just below is its title bar equivalent,
	// shown only while bashLine is expanded/focused — re-derive its
	// color from bashLine's own current focus state (see
	// expandBashConsole/collapseBashConsole) rather than resetting to
	// one fixed color unconditionally, the same live-color-scheme-switch
	// hazard detailsTitleBar's own comment below documents.
	r.bashLine.SetBackgroundColor(theme.SurfaceBackground)
	r.bashLine.SetTextStyle(tcell.StyleDefault.Foreground(theme.TextColor).Background(theme.SurfaceBackground))
	if r.bashLine.HasFocus() {
		r.bashHint.SetBackgroundColor(theme.InputFocusedBackground)
	} else {
		r.bashHint.SetBackgroundColor(theme.InputBackground)
	}
	r.bashHint.SetTextColor(theme.MutedTextColor)
	r.buttonBar.SetBackgroundColor(theme.SurfaceBackground)
	r.buttonBar.SetTextColor(theme.TextColor)
	r.statusBar.SetBackgroundColor(theme.SurfaceBackground)
	r.statusBar.SetTextColor(theme.TextColor)
	// notifyBar sits as a layer directly over statusBar's own row (see
	// notifybar.go's own doc comment) — the same background, so it reads
	// as "the status line, briefly replaced" rather than a visually
	// unrelated dark box dropped on top of it. Its own text color still
	// comes from notifyColor per Message (see pushNotifyToast), not
	// theme.TextColor here — this only ever sets the background.
	r.notifyBar.SetBackgroundColor(theme.SurfaceBackground)

	// AccentBackground: the shared, constant "normal panel background"
	// every panel floating over the main one now uses (toolWindow/
	// Details' own content areas included — see
	// toolwindow.go/detailssidebar.go), per the user's own explicit
	// request. properties.TitleBar's own background is set via
	// updateOverlayTitleBarColors below instead, since it now depends on
	// whether Properties is the currently active overlay — see its own
	// doc comment.
	r.properties.Text.SetBackgroundColor(theme.SurfaceBackground)
	styleInput(r.properties.EditField, theme, true)
	r.properties.Buttons.SetBackgroundColor(theme.SurfaceBackground)
	r.properties.TitleBar.SetTextColor(theme.TextColor)
	styleButton(r.properties.CancelBtn, theme)
	styleButton(r.properties.SaveBtn, theme)
	r.rerenderProperties() // repaints focusTag's own style tags with the new theme

	// The Options screen (see optionsscreen.go/applyOptionsTheme).
	r.applyOptionsTheme(theme)

	// The Batch Rename screen (see batchrename.go/applyBatchRenameTheme).
	r.applyBatchRenameTheme(theme)

	// The Toolbox screen (see toolbox.go/applyToolboxTheme).
	r.applyToolboxTheme(theme)

	// The Mounts screen (see mounts.go/applyMountsTheme).
	r.applyMountsTheme(theme)

	// The Services screen (see services.go/applyServicesTheme).
	r.applyServicesTheme(theme)

	// The Firewall screen and its own three secondary dialogs (see
	// firewall.go/applyFirewallTheme).
	r.applyFirewallTheme(theme)

	// The Transfer-Zentrale screen (see transfercenter.go/
	// applyTransferCenterTheme).
	r.applyTransferCenterTheme(theme)

	// The Sessions screen (see sessions.go/applySessionsTheme).
	r.applySessionsTheme(theme)

	// The SSH Keys screen (see sshkeys.go/applySSHKeysTheme) and its own
	// "Generate key" form (see sshkeysgenerate.go/applySSHKeysGenerateTheme).
	r.applySSHKeysTheme(theme)
	r.applySSHKeysGenerateTheme(theme)
	r.applySSHKeysCopyTheme(theme)

	// The Messages screen and its own detail modal (see messages.go/
	// applyMessagesTheme).
	r.applyMessagesTheme(theme)

	// The Activity Log screen (see activitylogscreen.go/applyActivityLogTheme).
	r.applyActivityLogTheme(theme)

	// The Log Audit screen (see logauditscreen.go/applyLogAuditTheme).
	r.applyLogAuditTheme(theme)

	// The Git breach dashboard (see gitbreachscreen.go/applyGitBreachTheme).
	r.applyGitBreachTheme(theme)

	if r.compare.TreeTable != nil {
		// A real, previously-unnoticed gap: unlike every other full-screen
		// catalog here, this whole block was missing except for the hint
		// text itself — Compare Tree's own layout/table/status/buttons sat
		// at tview's plain, unthemed default instead of this app's theme.
		r.compare.TreeLayout.SetBackgroundColor(theme.SurfaceBackground)
		r.compare.TreeTable.SetBackgroundColor(theme.SurfaceBackground)
		// Without this, tview's own default selected-cell style just
		// reverses each cell's own foreground into a background instead
		// of using one consistent selection bar — the same fix already
		// applied to ssh.KeysTable/connectionMenuTable/sed.PreviewTable/
		// tabSwitcher/gitBreach's tables, for the identical reason.
		r.compare.TreeTable.SetSelectedStyle(tcell.StyleDefault.
			Background(theme.SelectionBackground).
			Foreground(theme.TextColor))
		r.compare.TreeStatus.SetBackgroundColor(theme.SurfaceBackground)
		r.compare.TreeStatus.SetTextColor(theme.TextColor)
		r.compare.TreeButtons.SetBackgroundColor(theme.SurfaceBackground)
		styleButton(r.compare.TreeModeBtn, theme)
		styleButton(r.compare.TreeShowSameBtn, theme)
		styleButton(r.compare.TreeCloseBtn, theme)

		// FocusedBackground, fixed — same reasoning mounts.TitleBar's own
		// fixed FocusedBackground follows.
		r.compare.TreeTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
		r.compare.TreeTitleBar.SetTextColor(theme.TextColor)
		r.compare.TreeHint.SetBackgroundColor(theme.InputBackground)
		r.compare.TreeHint.SetTextColor(theme.MutedTextColor)
		compareTreeHintText, hintSpans := buildListHint(theme, compareTreeHintEntries())
		r.compare.TreeHint.SetText(compareTreeHintText)
		r.compare.TreeHintSpans = hintSpans
	}

	// The file-vs-file Compare overlay (see compare.go/
	// applyCompareFileTheme) — the same kind of previously-unnoticed gap
	// as Compare Tree just above, except this one was never touched at
	// all, not even partially: unlike compareTree, it has no entry here
	// before this fix.
	r.applyCompareFileTheme(theme)
	r.applyCompareDiffTheme(theme)

	// The Search/Find dialog (see search.go/applySearchTheme).
	r.applySearchTheme(theme)

	if r.chmodText != nil {
		r.chmodText.SetBackgroundColor(theme.SurfaceBackground)
		styleInput(r.chmodEditField, theme, true)
		r.chmodButtons.SetBackgroundColor(theme.SurfaceBackground)
		// FocusedBackground, fixed — chmod is a single-layer, always-modal
		// dialog nothing else ever stacks on top of, the same reasoning
		// options.TitleBar's own fixed FocusedBackground already follows
		// (see confirmDialogTitleBar/quitConfirmTitleBar just above for
		// the identical choice on the same grounds).
		r.chmodTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
		r.chmodTitleBar.SetTextColor(theme.TextColor)
		styleButton(r.chmodCancelBtn, theme)
		styleButton(r.chmodApplyBtn, theme)
		r.rerenderChmodDialog() // repaints focusTag/dimTag's own style tags with the new theme
	}

	if r.dirPicker != nil {
		r.dirPicker.SetBackgroundColor(theme.SurfaceBackground)
		r.dirPickerHeader.SetBackgroundColor(theme.SurfaceBackground)
		r.dirPickerHeader.SetTextColor(theme.TextColor)
		styleList(r.dirPickerList, theme)
		styleButton(r.dirPickerSelectBtn, theme)
		styleButton(r.dirPickerCancelBtn, theme)
	}

	if r.helpView != nil {
		r.helpView.SetBackgroundColor(theme.SurfaceBackground)
		r.helpView.SetTextColor(theme.TextColor)
	}
	if r.helpTitleBar != nil {
		// Background is set via updateOverlayTitleBarColors above
		// instead, since it depends on whether Help is currently the
		// active overlay, the same as properties.TitleBar/menuTitleBar.
		r.helpTitleBar.SetTextColor(theme.Text)
	}

	if r.consigliere.History != nil {
		// SurfaceBackground, the same floating-chrome surface Help's
		// own helpView uses (see above) — a chat overlay reads as the
		// same kind of floating dialog, not a full-bleed catalog body
		// the way viewerView/mounts.Layout are.
		r.consigliere.History.SetBackgroundColor(theme.SurfaceBackground)
		r.consigliere.History.SetTextColor(theme.TextColor)
	}
	if r.consigliere.TitleBar != nil {
		// Re-derived from consigliere.History's own current focus state
		// (see its own SetFocusFunc/SetBlurFunc in consigliere.go)
		// rather than always reset to the unfocused look — the same
		// "a live theme switch mid-focus must not show the wrong one
		// until the next blur/focus cycle" hazard detailsTitleBar's
		// own identical block documents.
		r.consigliere.TitleBar.SetBackgroundColor(r.consigliereTitleBarBackground(r.consigliere.History.HasFocus()))
		r.consigliere.TitleBar.SetTextColor(theme.Text)
	}
	if r.consigliere.Input != nil {
		// Always the focused style: the input field is the only
		// widget this overlay ever actually focuses (see
		// openConsigliere) — there is no unfocused state of its own
		// worth distinguishing, unlike an ordinary form field sitting
		// next to others.
		styleInput(r.consigliere.Input, theme, true)
	}

	if r.viewerView != nil {
		// PanelBackground, not SurfaceBackground — see mounts.Layout's own
		// comment: every full-bleed catalog/viewer body rests on the same
		// background as the main panel, not the lighter floating-chrome
		// surface.
		r.viewerView.SetBackgroundColor(theme.PanelBackground)
		r.viewerView.SetTextColor(theme.TextColor)
	}

	if r.detailsSidebar != nil {
		// Always AccentBackground regardless of focus (see
		// newDetailsSidebarView's own doc comment) — unlike
		// detailsTitleBar just below, this one never needs to check
		// current focus state at all: it doesn't have a second state to
		// preserve.
		r.detailsSidebar.SetBackgroundColor(theme.AccentBackground)
		r.detailsSidebar.SetTextColor(theme.Text)
	}
	if r.detailsTitleBar != nil {
		// Unlike detailsSidebar above, this one DOES have a focus-
		// dependent state (see newDetailsTitleBar's own doc comment) —
		// re-derive it from whichever theme.* color that state actually
		// maps to right now, rather than always resetting to the
		// unfocused look the way an unconditional EditableBackground
		// here would (a real, visible bug: switching color schemes while
		// Details has focus would otherwise show the wrong one until
		// the next blur/focus cycle).
		if r.detailsSidebar.HasFocus() {
			r.detailsTitleBar.SetBackgroundColor(theme.FocusedBackground)
		} else {
			r.detailsTitleBar.SetBackgroundColor(theme.EditableBackground)
		}
		r.detailsTitleBar.SetTextColor(theme.Text)
	}

	// Sed Replace (see sedreplace.go/applySedTheme).
	r.applySedTheme(theme)

	r.connect.Form.SetBackgroundColor(theme.SurfaceBackground)
	r.connect.Form.SetLabelColor(theme.TextColor)
	r.connect.Form.SetFieldBackgroundColor(theme.InputFocusedBackground)
	r.connect.Form.SetFieldTextColor(theme.TextColor)
	r.connect.Status.SetBackgroundColor(theme.SurfaceBackground)
	styleButton(r.connect.CancelBtn, theme)
	styleButton(r.connect.OKBtn, theme)
	styleButton(r.connect.ConnectBtn, theme)
	r.connect.TitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.connect.TitleBar.SetTextColor(theme.TextColor)

	// The "API key (encrypted)" dialog (see apikeydialog.go) — same
	// shape as connect.Form/connect.TitleBar/connect*Btn just above.
	// apiKeyDialogForm is rebuilt from scratch on every step change
	// (see rebuildAPIKeyDialogFields), so this also has to run again
	// there, not just here on a live theme switch — see that
	// function's own call to styleAPIKeyDialogForm.
	r.styleAPIKeyDialogForm()
	r.apiKeyDialogStatus.SetBackgroundColor(theme.SurfaceBackground)
	styleButton(r.apiKeyDialogCancelBtn, theme)
	styleButton(r.apiKeyDialogOKBtn, theme)
	r.apiKeyDialogTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.apiKeyDialogTitleBar.SetTextColor(theme.TextColor)

	// The "New cloud mount" dialog (see cloudmountdialog.go) — same
	// shape as connect.Form/connect.TitleBar/connect*Btn just above,
	// this dialog's own equivalents. A real, reported gap: these were
	// never added here at all, so every one of them still showed
	// tview's own unthemed black background/default colors regardless
	// of the active color scheme.
	r.cloud.MountDialogForm.SetBackgroundColor(theme.SurfaceBackground)
	r.cloud.MountDialogForm.SetLabelColor(theme.TextColor)
	r.cloud.MountDialogForm.SetFieldBackgroundColor(theme.InputFocusedBackground)
	r.cloud.MountDialogForm.SetFieldTextColor(theme.TextColor)
	// Per-field styleInput/styleDropDown on top of the Form-level
	// colors just above — see styleCloudMountDialogFields' own doc
	// comment for why the Form-level ones alone aren't enough (every
	// field here has a placeholder, which ignores them).
	r.styleCloudMountDialogFields()
	styleButton(r.cloud.MountDialogCancelBtn, theme)
	styleButton(r.cloud.MountDialogOKBtn, theme)
	styleButton(r.cloud.MountDialogMountBtn, theme)
	styleButton(r.cloud.MountDialogDeleteBtn, theme)
	r.cloud.MountDialogTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.cloud.MountDialogTitleBar.SetTextColor(theme.TextColor)

	// The "New cloud remote" dialog (see cloudremotedialog.go) — same
	// gap, same fix. cloud.RemoteDialogForm is rebuilt from scratch on
	// every backend-type change (see rebuildCloudRemoteDialogFields),
	// so this also has to run again there, not just here on a live
	// theme switch — see that function's own call to styleCloudRemoteDialogForm.
	r.styleCloudRemoteDialogForm()
	// Guarded: unlike cloud.MountDialogForm's own fields (created
	// unconditionally in newCloudMountDialogForm, during NewRoot),
	// cloud.RemoteDialogBackendField and the rest only exist once
	// rebuildCloudRemoteDialogFields has actually run at least once
	// (openCloudRemoteDialog, on first open) — applyTheme itself runs
	// during NewRoot's own startup, before that, so calling this
	// unconditionally would dereference a nil DropDown.
	if r.cloud.RemoteDialogBackendField != nil {
		r.styleCloudRemoteDialogFields()
	}
	styleButton(r.cloud.RemoteDialogCancelBtn, theme)
	styleButton(r.cloud.RemoteDialogTestBtn, theme)
	styleButton(r.cloud.RemoteDialogOKBtn, theme)
	styleButton(r.cloud.RemoteDialogCreateBtn, theme)
	r.cloud.RemoteDialogStatus.SetBackgroundColor(theme.SurfaceBackground)
	r.cloud.RemoteDialogTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.cloud.RemoteDialogTitleBar.SetTextColor(theme.TextColor)

	styleList(r.hostKeyConfirmDialog, theme)
	r.hostKeyConfirmTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.hostKeyConfirmTitleBar.SetTextColor(theme.TextColor)

	// Styled like the tab switcher (see its own identical block above),
	// not styleList: this is a Table now, per the user's own explicit
	// request to match the tabs list's own style/color/table shape.
	// SurfaceBackground on the title bar, not FocusedBackground — the
	// same reasoning filterMenuTitleBar's own doc comment gives: a small
	// dropdown anchored under a header button, not a full centered modal
	// dialog.
	r.connectionMenuTable.SetBackgroundColor(theme.SurfaceBackground)
	r.connectionMenuTable.SetSelectedStyle(tcell.StyleDefault.
		Background(theme.SelectionBackground).
		Foreground(theme.TextColor))
	r.connectionMenuTitleBar.SetBackgroundColor(theme.SurfaceBackground)
	r.connectionMenuTitleBar.SetTextColor(theme.Text)
	// styleConnectionMenuSearchField (connectionmenu.go), not a one-off
	// SetFieldBackgroundColor: the shared InputBackground/
	// InputFocusedBackground convention every real input field in this
	// app already uses (log.KeywordField — filterexpr's own other
	// caller — among them), reflecting whatever the field's actual
	// focus state is right now so a live theme switch mid-focus
	// doesn't reset it to the unfocused look — plus its own label
	// override, so "Search: " stays on the dropdown's ordinary
	// background rather than picking up the field's own lighter one
	// (the user's own explicit, later report). A flat
	// SurfaceBackground/AccentBackground on the whole field, this
	// method's own first draft, was indistinguishable from the
	// dropdown's own background in the default theme (both
	// "darkslategray", see DefaultTheme's own doc comment) — a real,
	// user-reported regression of its own: it didn't read as something
	// you could type into at all.
	r.styleConnectionMenuSearchField(r.connectionMenuSearchField.HasFocus())

	// The "gs" SSH shell dropdown/dialog pair (see sshshell.go) — the
	// identical two blocks just above, mirrored one-for-one: "Add new
	// ssh connection" styled like connect.Form/connect.Layout, the
	// dropdown ("Open shell to") styled like connectionMenuTable/
	// TitleBar. Every new widget in this app needs its own explicit
	// line here — nothing above or below gets colored automatically
	// just by existing.
	r.ssh.ShellForm.SetBackgroundColor(theme.SurfaceBackground)
	r.ssh.ShellForm.SetLabelColor(theme.TextColor)
	r.ssh.ShellForm.SetFieldBackgroundColor(theme.InputFocusedBackground)
	r.ssh.ShellForm.SetFieldTextColor(theme.TextColor)
	// The four checkboxes' own dot/label colors — repainted explicitly,
	// not left to Form's own generic pass above: see plainFormCheckbox's
	// own doc comment (sshshell.go) for why that pass must never be
	// allowed to reach them the way it does every ordinary field.
	r.ssh.ShellAgentCheckbox.paint(theme)
	r.ssh.ShellCompressionCheckbox.paint(theme)
	r.ssh.ShellVerboseCheckbox.paint(theme)
	r.ssh.ShellX11Checkbox.paint(theme)
	r.ssh.ShellStatus.SetBackgroundColor(theme.SurfaceBackground)
	styleButton(r.ssh.ShellCancelBtn, theme)
	styleButton(r.ssh.ShellOpenBtn, theme)
	r.ssh.ShellTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.ssh.ShellTitleBar.SetTextColor(theme.TextColor)

	r.ssh.ShellMenuTable.SetBackgroundColor(theme.SurfaceBackground)
	r.ssh.ShellMenuTable.SetSelectedStyle(tcell.StyleDefault.
		Background(theme.SelectionBackground).
		Foreground(theme.TextColor))
	// InputFocusedBackground, not SurfaceBackground: the user's own
	// explicit, live, twice-repeated report was that this didn't read as
	// a real title bar at all next to every other one in the app (Help,
	// Properties, Search, ...), all of which paint with
	// InputFocusedBackground — see that same list of SetBackgroundColor
	// calls above. connectionMenuTitleBar's own SurfaceBackground a few
	// lines up is a deliberate, different choice for that specific
	// widget (a small dropdown anchored under a header button, no close
	// glyph at all — see its own doc comment) that this one's own first
	// draft wrongly copied along with the close-glyph padding logic it
	// borrowed from renderHelpTitleBar instead.
	r.ssh.ShellMenuTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	// TextColor, not Text — see this block's own doc comment just above:
	// every close-glyph title bar in this app (properties.TitleBar,
	// search.TitleBar, ...) paints with TextColor, not connectionMenu-
	// TitleBar's own Text.
	r.ssh.ShellMenuTitleBar.SetTextColor(theme.TextColor)

	// The Terminal switcher (terminalswitcher.go) — the identical
	// plain-title-bar treatment tabSwitcherTitleBar below uses (no
	// close glyph, see that overlay's own doc comment on why), since
	// this one was deliberately rebuilt to look and behave like the
	// tab switcher.
	r.terminalSwitcher.SetBackgroundColor(theme.SurfaceBackground)
	r.terminalSwitcher.SetSelectedStyle(tcell.StyleDefault.
		Background(theme.SelectionBackground).
		Foreground(theme.TextColor))
	r.terminalSwitcherTitleBar.SetBackgroundColor(theme.SurfaceBackground)
	r.terminalSwitcherTitleBar.SetTextColor(theme.Text)

	// The shared connection-status line a Terminal's own headerRow
	// shows in place of the path (see shells.go's remountShellView) is
	// now just one of headerPages' own pages, not a separate
	// dynamically-created widget — Panel.paintStaticChrome (called from
	// r.forEachTab's own loop just below) already repaints it along
	// with everything else on the panel.

	// Duplicate/Multiply (see duplicate.go/applyDuplicateTheme).
	r.applyDuplicateTheme(theme)

	if r.compress.Form != nil {
		r.compress.Form.SetBackgroundColor(theme.SurfaceBackground)
		r.compress.Form.SetLabelColor(theme.TextColor)
		r.compress.Form.SetFieldBackgroundColor(theme.InputFocusedBackground)
		r.compress.Form.SetFieldTextColor(theme.TextColor)
		if r.compress.FormatField != nil {
			r.themeDuplicateDropDown(r.compress.FormatField)
		}
		r.compress.PreviewView.SetBackgroundColor(theme.SurfaceBackground)
		r.compress.PreviewView.SetTextColor(theme.TextColor)
		r.compress.Spacer.SetBackgroundColor(theme.SurfaceBackground)
		r.compress.Buttons.SetBackgroundColor(theme.SurfaceBackground)
		styleButton(r.compress.CancelBtn, theme)
		styleButton(r.compress.ApplyBtn, theme)
		// FocusedBackground, fixed — the same reasoning
		// duplicate.TitleBar's own identical choice just above follows.
		r.compress.TitleBar.SetBackgroundColor(theme.InputFocusedBackground)
		r.compress.TitleBar.SetTextColor(theme.TextColor)
	}

	r.rsync.Form.SetBackgroundColor(theme.SurfaceBackground)
	r.rsync.Form.SetLabelColor(theme.TextColor)
	r.rsync.Form.SetFieldBackgroundColor(theme.InputFocusedBackground)
	r.rsync.Form.SetFieldTextColor(theme.TextColor)
	styleList(r.rsync.FlagsList, theme)
	r.rsync.PreviewView.SetBackgroundColor(theme.SurfaceBackground)
	r.rsync.PreviewView.SetTextColor(theme.TextColor)
	r.rsync.HintView.SetBackgroundColor(theme.SurfaceBackground)
	r.rsync.HintView.SetTextColor(theme.TextColor)
	r.rsync.Spacer.SetBackgroundColor(theme.SurfaceBackground)
	r.rsync.PickButtons.SetBackgroundColor(theme.SurfaceBackground)
	styleButton(r.rsync.PickSourceBtn, theme)
	styleButton(r.rsync.PickDestinationBtn, theme)
	r.rsync.Buttons.SetBackgroundColor(theme.SurfaceBackground)
	styleButton(r.rsync.CancelBtn, theme)
	styleButton(r.rsync.RunBtn, theme)
	styleButton(r.rsync.RunBackgroundBtn, theme)
	r.rsync.TitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.rsync.TitleBar.SetTextColor(theme.TextColor)

	r.sed.PreviewStatus.SetBackgroundColor(theme.SurfaceBackground)
	r.sed.PreviewStatus.SetTextColor(theme.TextColor)
	r.sed.PreviewTable.SetBackgroundColor(theme.SurfaceBackground)
	r.sed.PreviewTable.SetSelectedStyle(tcell.StyleDefault.
		Background(theme.SelectionBackground).
		Foreground(theme.TextColor))
	styleList(r.sed.PreviewActions, theme)
	r.sed.PreviewTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.sed.PreviewTitleBar.SetTextColor(theme.TextColor)

	r.tabSwitcher.SetBackgroundColor(theme.SurfaceBackground)
	r.tabSwitcher.SetSelectedStyle(tcell.StyleDefault.
		Background(theme.SelectionBackground).
		Foreground(theme.TextColor))
	r.tabSwitcherTitleBar.SetBackgroundColor(theme.SurfaceBackground)
	r.tabSwitcherTitleBar.SetTextColor(theme.Text)

	// AccentBackground, the same as tabSwitcherTitleBar just above, not
	// the FocusedBackground every centered, always-modal dialog's own
	// title bar (confirmDialog/chmod/Sed Replace/Search, ...) uses: this
	// is a small dropdown anchored under a header button, closer in
	// spirit to the tab switcher than to a full dialog.
	r.filterMenuTitleBar.SetBackgroundColor(theme.SurfaceBackground)
	r.filterMenuTitleBar.SetTextColor(theme.Text)

	// Every tab, not just the visible one: a color scheme is as global as
	// a setting gets, and a background tab still holding the old palette
	// would repaint jarringly the moment it was switched to. See
	// Root.forEachTab's own doc comment.
	r.forEachTab(func(p *Panel) { p.applyTheme(theme) })
}

// styleButton applies this app's own button look — ButtonBackground
// while it doesn't have real keyboard focus, FocusedBackground while it
// does, white text either way — to a real tview.Button (Cancel/Save/
// Apply/Select/Find, filterRegexBtn, ...). A package-level function
// taking theme explicitly, rather than a Root method, since
// Panel.paintStaticChrome (filterRegexBtn's own repaint site) has no
// Root to call through — only its own p.theme.
//
// Per the user's own explicit request for a lighter turquoise than
// FocusedBackground here — which surfaced a real, previously-unnoticed
// bug in the process: a plain SetBackgroundColor/SetLabelColor call
// (every button here used before this) has actually never done
// anything, for any button, ever — verified directly against tview's
// own button.go, not guessed: Button.Draw recomputes its own displayed
// background/foreground from its internal style/activatedStyle fields
// on every single Draw, discarding whatever SetBackgroundColor set
// moments earlier. SetStyle/SetActivatedStyle are the ones that
// actually reach the screen.
func styleButton(b *tview.Button, theme config.ResolvedTheme) {
	b.SetStyle(tcell.StyleDefault.Background(theme.ButtonBackground).Foreground(theme.Text))
	b.SetActivatedStyle(tcell.StyleDefault.Background(theme.ButtonFocusedBackground).Foreground(theme.Text))
}

// styleList applies this app's own list look — AccentBackground overall,
// white text, FocusedBackground on whichever item is currently selected
// — to a real tview.List (the context menu, quit/purge confirmation,
// the owner/group and directory pickers, Options, Sed Replace's own
// flag/action lists, ...). Per the user's own explicit request to apply
// the context menu's own selection fix (see its own PR) everywhere a
// list exists: every one of these was still showing tview.List's own
// entirely uncustomized selected-item look (a plain white background)
// — the same real, previously-unnoticed gap styleButton's own doc
// comment documents for buttons, just for List instead of Button.
func styleList(l *tview.List, theme config.ResolvedTheme) {
	l.SetBackgroundColor(theme.SurfaceBackground)
	// SetMainTextStyle, not SetMainTextColor: the same real bug
	// styleButton's own doc comment documents for Button, just for
	// List's unselected items instead — SetMainTextColor only ever
	// touches mainTextStyle's Foreground, leaving its Background at
	// tview's own built-in default (Styles.PrimitiveBackgroundColor,
	// not this theme's SurfaceBackground), which List.Draw then prints
	// literally for every item that isn't the current selection —
	// visible as a plain black row on any List with more than one row
	// visible, or, on a single-item List with SetSelectedFocusOnly
	// (see this file's own activity.NoticeList wiring), on that one
	// item the moment it loses focus. Per the user's own explicit
	// report that the checkbox row's background was wrong once focus
	// moved on to Cancel/OK.
	l.SetMainTextStyle(tcell.StyleDefault.Background(theme.SurfaceBackground).Foreground(theme.Text))
	l.SetSelectedStyle(tcell.StyleDefault.Background(theme.SelectionBackground).Foreground(theme.Text))
}

// styleInput applies the shared normal/focused input contract. tview keeps
// placeholder styling separate from the field style, so all three are set
// here rather than being left to each dialog to interpret independently.
//
// SetLabelStyle's own background matters just as much as
// SetFieldBackgroundColor's: InputField draws its label and its
// editable area through one shared internal text area, but the two
// have entirely separate styles — SetBackgroundColor (the Box this
// InputField embeds) fills the *whole* widget's rect first, but the
// label is then drawn directly on top of that fill using its own
// style, whose background defaults to tcell.ColorDefault (not "this
// field's own InputBackground") unless set explicitly here. Before
// this, every labeled field styled through this function — e.g. Log
// Audit's own Keyword/Time/Level row — showed its label on a plain
// black background while the editable area next to it correctly
// showed InputBackground/InputFocusedBackground, a real, user-
// reported mismatch, not a hypothetical one. A field with no label at
// all (most callers here) is unaffected either way.
//
// The label's own background always stays InputBackground, never
// InputFocusedBackground — per the user's own explicit, later report:
// a label that turned the same focused color as the field itself made
// it harder to tell the two apart at a glance, when the whole point of
// a focus color is to stand out against something that stays put. Only
// the field/placeholder styles below still react to focused.
func styleInput(field *tview.InputField, theme config.ResolvedTheme, focused bool) {
	background := theme.InputBackground
	if focused {
		background = theme.InputFocusedBackground
	}
	field.SetFieldBackgroundColor(background)
	field.SetBackgroundColor(background)
	field.SetFieldTextColor(theme.TextColor)
	field.SetLabelStyle(tcell.StyleDefault.Background(theme.InputBackground).Foreground(theme.TextColor))
	field.SetPlaceholderStyle(tcell.StyleDefault.Background(background).Foreground(theme.MutedTextColor))
}

// styleDisabledInput gives disabled fields a distinct, readable state rather
// than treating them as ordinary inputs with a dimmed foreground only.
func styleDisabledInput(field *tview.InputField, theme config.ResolvedTheme) {
	field.SetFieldBackgroundColor(theme.InputDisabledBackground)
	field.SetBackgroundColor(theme.InputDisabledBackground)
	field.SetFieldTextColor(theme.MutedTextColor)
	field.SetPlaceholderStyle(tcell.StyleDefault.Background(theme.InputDisabledBackground).Foreground(theme.MutedTextColor))
}

// styleDropDown keeps the closed field and its popup list on the same palette
// as every other input and list in the application.
func styleDropDown(dropdown *tview.DropDown, theme config.ResolvedTheme) {
	normal := tcell.StyleDefault.Background(theme.InputBackground).Foreground(theme.TextColor)
	focused := tcell.StyleDefault.Background(theme.InputFocusedBackground).Foreground(theme.TextColor)
	dropdown.SetFieldStyle(normal)
	dropdown.SetFocusedStyle(focused)
	dropdown.SetListStyles(
		tcell.StyleDefault.Background(theme.PopupBackground).Foreground(theme.TextColor),
		tcell.StyleDefault.Background(theme.SelectionBackground).Foreground(theme.TextColor),
	)
}
