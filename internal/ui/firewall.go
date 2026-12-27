package ui

import (
	"context"
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/config"
	"github.com/jagottsicher/breakthrough/internal/firewall"
)

// The Firewall screen ("jf"): a fourth full-screen, read-only catalog
// alongside Options/Toolbox/Mounts, showing this host's own actual
// firewall rules — whichever single backend (UFW, nftables, or iptables)
// actually governs traffic right now, detected and normalized by
// internal/firewall (see that package's own doc comment for why exactly
// one backend is read rather than all of them). Phase 1 is deliberately
// read-only: building a new rule or simulating "what happens to a request
// on port X from IP Y" without needing to learn any firewall-specific
// syntax is real, substantial follow-up work of its own, tracked
// separately in feature_ideas.txt rather than folded into this first,
// purely observational cut.
//
// Rules are grouped into an "Incoming"/"Outgoing" section per Direction —
// first match wins within each direction's own chain independently, so
// showing them as two separate sequences (rather than one flat list
// ordered however the backend happened to print them) is what actually
// answers "which rule applies when" at a glance. A rule already shadowed
// by an earlier, broader-or-equal one in the same section (see
// firewall.AnnotateShadows) is dimmed and annotated instead, since it can
// never actually fire.

const firewallPage = "firewall"

// firewallState holds the Firewall screen's widgets/last read result,
// the "Add rule" form's own widgets/values, the self-lockout rollback
// prompt's own state, and the "Simulate" form's own widgets/values.
type firewallState struct {
	Layout             *tview.Flex
	TitleBar           *tview.TextView
	Hint               *tview.TextView
	HintSpans          []listHintSpan
	Table              *tview.Table
	Scrollbar          *verticalScrollbar
	Snapshot           firewall.Snapshot
	Err                error
	Services           firewall.ServiceLookup
	AddRuleLayout      *tview.Flex
	AddRuleTitleBar    *tview.TextView
	AddRuleForm        *tview.Form
	AddRuleStatus      *tview.TextView
	AddRuleButtons     *tview.Flex
	AddRuleCancelBtn   *tview.Button
	AddRuleAddBtn      *tview.Button
	AddRuleDirection   firewall.Direction
	AddRuleAction      firewall.Action
	AddRuleProtocol    string
	AddRulePortText    string
	AddRuleSourceText  string
	AddRuleDestText    string
	AddRuleIfaceText   string
	RollbackLayout     *tview.Flex
	RollbackTitleBar   *tview.TextView
	RollbackText       *tview.TextView
	RollbackKeepBtn    *tview.Button
	Rollbacks          []*firewallRollback // every rule still waiting for "keep" or its revert
	RollbackCancel     context.CancelFunc  // stops the countdown; nil whenever Rollbacks is empty
	SimulateLayout     *tview.Flex
	SimulateTitleBar   *tview.TextView
	SimulateForm       *tview.Form
	SimulateResult     *tview.TextView
	SimulateButtons    *tview.Flex
	SimulateCloseBtn   *tview.Button
	SimulateRunBtn     *tview.Button
	SimulateDirection  firewall.Direction
	SimulateProtocol   string
	SimulatePortText   string
	SimulateSourceText string
	SimulateDestText   string
	SimulateIfaceText  string
}

const (
	firewallColOrder = iota
	firewallColDirection
	firewallColAction
	firewallColProtocol
	firewallColPort
	firewallColSource
	firewallColDestination
	firewallColInterface
	firewallColNote
)

// firewallColumnWidth is each column's own padding floor — never a
// ceiling, the same reasoning mountsColumnWidth's own doc comment gives.
// Note has no floor: nothing follows it.
func firewallColumnWidth(col int) int {
	switch col {
	case firewallColOrder:
		return 4
	case firewallColDirection:
		return 5
	case firewallColAction:
		return 8
	case firewallColProtocol:
		return 6
	case firewallColPort:
		return 18
	case firewallColSource:
		return 18
	case firewallColDestination:
		return 18
	case firewallColInterface:
		return 10
	default:
		return 0
	}
}

// loadFirewallServices reads /etc/services for well-known port names (see
// firewall.LoadServiceLookup). A missing or unreadable /etc/services just
// means port numbers show without a name next to them — a cosmetic
// difference, never worth failing this whole screen's own read over, so
// this returns an empty, harmless lookup instead of an error.
var loadFirewallServices = func() firewall.ServiceLookup {
	lookup, err := firewall.LoadServiceLookup("/etc/services")
	if err != nil {
		return firewall.ServiceLookup{}
	}
	return lookup
}

// readFirewallSnapshot is a package-level swappable var (the same
// mockable-exec idiom internal/firewall's own detect.go already uses for
// its lower-level run* wrappers) so this screen's own render logic can be
// exercised without ever touching a real system's actual firewall state.
var readFirewallSnapshot = firewall.ReadSnapshot

// firewallHintEntries is this screen's own bottom hint bar (see
// buildListHint) — a function, not a var, per activityLogHintEntries'
// own doc comment.
func firewallHintEntries() []listHintEntry {
	return []listHintEntry{
		{keys: []listHintKey{
			{"↑", simulateKeyOnFocused(tcell.KeyUp)},
			{"↓", simulateKeyOnFocused(tcell.KeyDown)},
		}, label: "move"},
		hintKey("r", "refresh", func(r *Root) { r.reloadFirewall() }),
		hintKey("a", "add rule", func(r *Root) { r.openFirewallAddRule() }),
		hintKey("t", "simulate", func(r *Root) { r.openFirewallSimulate() }),
		hintKey("Esc", "close", func(r *Root) { r.closeFirewall() }),
	}
}

// newFirewallScreen builds the whole screen once, at startup — the same
// build-once/repopulate-on-open shape newMountsScreen already establishes.
func (r *Root) newFirewallScreen() {
	r.firewall.Table = tview.NewTable()
	r.firewall.Table.SetBorders(false)
	r.firewall.Table.SetBorderPadding(1, 0, 2, 1)
	r.firewall.Table.SetSelectable(true, false)
	r.firewall.Table.SetFixed(1, 0)
	r.firewall.Table.SetInputCapture(r.captureFirewallKey)

	r.firewall.TitleBar = newPlainTitleBar("Firewall")
	r.firewall.TitleBar.SetMouseCapture(captureReloadCloseTitleBarMouse(r.firewall.TitleBar, r.reloadFirewall, r.closeFirewall))

	r.firewall.Hint = tview.NewTextView()
	r.firewall.Hint.SetWrap(false)
	r.firewall.Hint.SetDynamicColors(true)
	firewallHintText, hintSpans := buildListHint(r.theme, firewallHintEntries())
	r.firewall.Hint.SetText(firewallHintText)
	r.firewall.HintSpans = hintSpans
	r.firewall.Hint.SetMouseCapture(r.captureListHintMouse(r.firewall.Hint, &r.firewall.HintSpans))

	r.firewall.Scrollbar = newVerticalScrollbarForTable(r, r.firewall.Table)
	firewallTableRow := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(r.firewall.Table, 0, 1, true).
		AddItem(r.firewall.Scrollbar, 1, 0, false)
	firewallTableRow.SetMouseCapture(r.firewall.Scrollbar.captureMouse)

	r.firewall.Layout = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(r.firewall.TitleBar, 1, 0, false).
		AddItem(firewallTableRow, 0, 1, true).
		AddItem(r.firewall.Hint, 1, 0, false)
}

// openFirewall shows the Firewall screen, freshly read every time — the
// whole point is to reflect this host's actual rules right now, the same
// reasoning openMounts' own doc comment gives.
func (r *Root) openFirewall() {
	r.reloadFirewall()
	r.showOverlay(firewallPage, r.firewall.Layout)
}

// closeFirewall hides the Firewall screen. Nothing to save — a pure
// read-only view, same as Mounts.
func (r *Root) closeFirewall() {
	r.hideOverlay()
}

// reloadFirewall re-reads this host's own firewall rules and re-renders —
// the screen's own initial population, and "r"'s own manual refresh,
// since a rule can be added or removed by something else entirely (a
// systemd unit, another admin) while this screen is open.
func (r *Root) reloadFirewall() {
	snapshot, err := readFirewallSnapshot()
	r.firewall.Snapshot = snapshot
	r.firewall.Err = err
	r.firewall.Services = loadFirewallServices()
	r.renderFirewall()
}

// renderFirewall fills the table: a bold header row, then one section per
// traffic Direction actually present, each headed by its own bold,
// non-selectable label row. A failed read, or no backend this package
// understands being active at all, shows in place of any rows rather than
// leaving the screen looking like an empty, successful "no rules" read —
// the same "report it, don't swallow it" principle renderMounts already
// follows.
func (r *Root) renderFirewall() {
	r.firewall.Table.Clear()

	header := func(col int, text string) {
		r.firewall.Table.SetCell(0, col,
			tview.NewTableCell(padRight(text, firewallColumnWidth(col))).
				SetTextColor(r.theme.Text).
				SetAttributes(tcell.AttrBold).
				SetSelectable(false))
	}
	header(firewallColOrder, "#")
	header(firewallColDirection, "Dir")
	header(firewallColAction, "Action")
	header(firewallColProtocol, "Proto")
	header(firewallColPort, "Port")
	header(firewallColSource, "Source")
	header(firewallColDestination, "Destination")
	header(firewallColInterface, "Interface")
	header(firewallColNote, "Note")

	renderReloadCloseTitleBar(r.firewall.TitleBar, " "+firewallTitle(r.firewall.Snapshot, r.firewall.Err)+" ", r.lastScreenWidth)

	// See showTablePlaceholder's own doc comment for why every early
	// return below goes through it rather than a bare SetCell — it's
	// the fix for a real, reported freeze, not just a message.
	if r.firewall.Err != nil {
		showTablePlaceholder(r.firewall.Table, r.firewall.Err.Error(), r.theme.EntryError)
		return
	}
	if r.firewall.Snapshot.Backend == firewall.BackendNone {
		showTablePlaceholder(r.firewall.Table, "No supported firewall backend (ufw, nftables, or iptables) is active on this system.", r.theme.PlaceholderText)
		return
	}

	var in, out []firewall.Rule
	for _, rule := range r.firewall.Snapshot.Rules {
		if rule.Direction == firewall.DirectionIn {
			in = append(in, rule)
		} else {
			out = append(out, rule)
		}
	}

	row := 1
	firstDataRow := 0
	if len(in) > 0 {
		label := row
		row = r.renderFirewallSection(row, "Incoming", in)
		firstDataRow = label + 1
	}
	if len(out) > 0 {
		label := row
		row = r.renderFirewallSection(row, "Outgoing", out)
		if firstDataRow == 0 {
			firstDataRow = label + 1
		}
	}
	if firstDataRow == 0 {
		showTablePlaceholder(r.firewall.Table, "No rules configured.", r.theme.PlaceholderText)
		return
	}

	// Real, selectable rows exist again — see showTablePlaceholder's own
	// doc comment for why this isn't optional cosmetic tidiness.
	enableTableSelection(r.firewall.Table)

	// Keep the cursor in range (and off the header/section-label rows)
	// after a refresh changed how many rows there are — the same
	// restraint renderMounts' own tail already shows.
	if cur, _ := r.firewall.Table.GetSelection(); cur < firstDataRow || cur >= row {
		r.firewall.Table.Select(firstDataRow, 0)
	}
}

// firewallTitle renders the title bar's own live summary: which backend
// is active and how many rules it reported, or that none is.
func firewallTitle(snap firewall.Snapshot, err error) string {
	if err != nil {
		return "Firewall — read failed"
	}
	if snap.Backend == firewall.BackendNone {
		return "Firewall — no active backend"
	}
	return fmt.Sprintf("Firewall — %s · %d rule(s)", snap.Backend, len(snap.Rules))
}

// renderFirewallSection writes one direction's own bold section-label row
// followed by one row per rule, starting at startRow, and returns the row
// index just past the last one written.
func (r *Root) renderFirewallSection(startRow int, label string, rules []firewall.Rule) int {
	row := startRow
	r.firewall.Table.SetCell(row, firewallColOrder,
		tview.NewTableCell(label).
			SetTextColor(r.theme.Text).
			SetAttributes(tcell.AttrBold).
			SetSelectable(false))
	row++

	for _, rule := range rules {
		r.renderFirewallRow(row, rule)
		row++
	}
	return row
}

// renderFirewallRow fills one rule's own row. A rule already shadowed by
// an earlier, broader-or-equal one (see firewall.AnnotateShadows) is
// rendered entirely in the muted color and carries a "shadowed by #N"
// note — it can never actually fire, and looking exactly as prominent as
// a rule that does would be actively misleading, not just uninformative.
func (r *Root) renderFirewallRow(row int, rule firewall.Rule) {
	textColor := r.theme.Text
	actionColor := r.actionColor(rule.Action)
	if rule.ShadowedByOrder != 0 {
		textColor = r.theme.MutedTextColor
		actionColor = r.theme.MutedTextColor
	}

	cell := func(col int, text string, color tcell.Color) {
		r.firewall.Table.SetCell(row, col,
			tview.NewTableCell(padRight(text, firewallColumnWidth(col))).
				SetTextColor(color).SetSelectable(true))
	}
	cell(firewallColOrder, fmt.Sprintf("%d", rule.Order), textColor)
	cell(firewallColDirection, rule.Direction.String(), textColor)
	cell(firewallColAction, rule.Action.String(), actionColor)
	protocol := rule.Protocol
	if protocol == "" {
		protocol = "any"
	}
	cell(firewallColProtocol, protocol, textColor)
	cell(firewallColPort, rule.PortLabel(r.firewall.Services), textColor)
	cell(firewallColSource, rule.SourceLabel(), textColor)
	cell(firewallColDestination, rule.DestinationLabel(), textColor)
	cell(firewallColInterface, rule.InterfaceLabel(), textColor)
	cell(firewallColNote, tview.Escape(firewallRuleNote(rule)), r.theme.WarningText)
}

// firewallRuleNote says everything about rule the other columns can't:
// that an earlier rule makes it unreachable, which packets it is limited
// to, and — for a rule only partly understood — the backend's own text,
// since the columns alone would then claim more than the rule does.
func firewallRuleNote(rule firewall.Rule) string {
	var notes []string
	if rule.ShadowedByOrder != 0 {
		notes = append(notes, fmt.Sprintf("shadowed by #%d (%s)", rule.ShadowedByOrder, rule.ShadowedByAction))
	}
	if rule.Family == "ip6" {
		notes = append(notes, "IPv6")
	}
	if rule.State != "" {
		notes = append(notes, "only "+rule.State+" connections")
	}
	if rule.Partial {
		notes = append(notes, "more conditions: "+strings.Join(strings.Fields(rule.Raw), " "))
	}
	return strings.Join(notes, "; ")
}

// actionColor picks ALLOW's own green, DENY/REJECT's own red — the same
// "stop sign" convention a firewall's own action already carries
// everywhere else, not a color this screen invented.
func (r *Root) actionColor(action firewall.Action) tcell.Color {
	switch action {
	case firewall.ActionAllow:
		return r.theme.EntryExecutable
	case firewall.ActionDeny, firewall.ActionReject:
		return r.theme.CriticalText
	default:
		return r.theme.Text // decides nothing by itself
	}
}

// captureFirewallKey is the Firewall screen's own key handling: Escape
// closes it, "r" re-reads this host's actual rules — the same two keys
// captureMountsKey already handles, for the same reasons — "a" opens
// the "Add rule" form (see openFirewallAddRule and feature_ideas.txt's
// own Firewall-Regel-Baukasten Stufe 2b), and "t" opens the "Simulate"
// form (see openFirewallSimulate and Stufe 3).
func (r *Root) captureFirewallKey(event *tcell.EventKey) *tcell.EventKey {
	if event.Key() == tcell.KeyEscape {
		r.closeFirewall()
		return nil
	}
	// Tab/Backtab reach the AI Consigliere sidebar — see
	// startConsigliereChord's own doc comment in consigliere.go and
	// captureLogAuditSelectionTableKey's own identical shape.
	// firewall.Table is this screen's only real focus target, so it's
	// responsible for its own entry point into the sidebar, the same
	// "single-node ring" case Log Audit's selection/detail screens
	// already have. A no-op whenever the sidebar isn't even open.
	if r.consigliere.Visible {
		if event.Key() == tcell.KeyTab {
			r.app.SetFocus(r.consigliere.Input)
			return nil
		}
		if event.Key() == tcell.KeyBacktab {
			if r.consigliere.Scrollbar.maxOffset() > 0 {
				r.app.SetFocus(r.consigliere.History)
			} else {
				r.app.SetFocus(r.consigliere.Input)
			}
			return nil
		}
	}
	if event.Key() == tcell.KeyRune && event.Rune() == 'r' {
		r.reloadFirewall()
		return nil
	}
	if event.Key() == tcell.KeyRune && event.Rune() == 'a' {
		r.openFirewallAddRule()
		return nil
	}
	if event.Key() == tcell.KeyRune && event.Rune() == 't' {
		r.openFirewallSimulate()
		return nil
	}
	// "gC" reaches the AI Consigliere from here too — see
	// startConsigliereChord's own doc comment in consigliere.go.
	// firewall.Table is a *tview.Table, which (unlike a *tview.TextView)
	// has no built-in meaning for a bare 'g' to begin with, so nothing
	// existing is lost by claiming it here.
	if event.Key() == tcell.KeyRune && event.Rune() == 'g' {
		r.startConsigliereChord(nil)
		return nil
	}
	return event
}

// applyFirewallTheme themes the Firewall screen and its own three
// secondary dialogs (Add rule, the self-lockout rollback prompt,
// Simulate) — split out of applyTheme (see its own doc comment).
// Keeps its own inline guard (rather than applyOptionsTheme's early-
// return shape) since the three secondary dialogs below it always
// theme unconditionally, regardless of whether the main screen's own
// table exists yet.
func (r *Root) applyFirewallTheme(theme config.ResolvedTheme) {
	if r.firewall.Table != nil {
		// A real, previously-unnoticed gap: unlike every other full-screen
		// catalog here, this block never existed at all, so the Firewall
		// screen's own layout/table sat at tview's plain, unthemed default
		// (black) background instead of SurfaceBackground — caught per the
		// user's own explicit report that the "tool pages" didn't match
		// the rest of the theme.
		// PanelBackground, not SurfaceBackground — see mounts.Layout's
		// own identical comment (mounts.go) for the full reasoning.
		r.firewall.Layout.SetBackgroundColor(theme.PanelBackground)
		r.firewall.Table.SetBackgroundColor(theme.PanelBackground)
		// Without this, tview's own default selected-cell style just
		// reverses each cell's own foreground into a background instead
		// of using one consistent selection bar — the same fix already
		// applied to ssh.KeysTable/connectionMenuTable/sed.PreviewTable/
		// tabSwitcher/gitBreach's tables, for the identical reason.
		r.firewall.Table.SetSelectedStyle(tcell.StyleDefault.
			Background(theme.SelectionBackground).
			Foreground(theme.TextColor))

		// FocusedBackground, fixed — same reasoning mounts.TitleBar's own
		// fixed FocusedBackground above follows.
		r.firewall.TitleBar.SetBackgroundColor(theme.InputFocusedBackground)
		r.firewall.TitleBar.SetTextColor(theme.TextColor)
		// SurfaceBackground/TextColor, matching the main screen's own
		// buttonBar/statusBar — see mounts.Hint's own identical comment.
		r.firewall.Hint.SetBackgroundColor(theme.SurfaceBackground)
		r.firewall.Hint.SetTextColor(theme.TextColor)
		firewallHintText, hintSpans := buildListHint(theme, firewallHintEntries())
		r.firewall.Hint.SetText(firewallHintText)
		r.firewall.HintSpans = hintSpans

		r.renderFirewall() // cell colors are baked in per cell, not looked up live at draw time
	}

	// The Firewall screen's own three secondary dialogs (firewalladdrule.go/
	// firewallsimulate.go) — the exact same real, previously-unnoticed gap
	// the block just above already documents for the Firewall screen's own
	// main table: none of these three had ever been wired into applyTheme
	// at all, so each sat at tview's own plain, unthemed black background
	// instead of SurfaceBackground, caught per the user's own explicit
	// report that the Simulate form specifically didn't match the rest of
	// the theme — the same class of gap, so fixed for all three together
	// rather than leaving Add rule/the rollback prompt with the identical
	// defect right next to the one actually reported.
	r.firewall.AddRuleForm.SetBackgroundColor(theme.SurfaceBackground)
	r.firewall.AddRuleForm.SetLabelColor(theme.TextColor)
	r.firewall.AddRuleForm.SetFieldBackgroundColor(theme.InputFocusedBackground)
	r.firewall.AddRuleForm.SetFieldTextColor(theme.TextColor)
	r.firewall.AddRuleStatus.SetBackgroundColor(theme.SurfaceBackground)
	r.firewall.AddRuleButtons.SetBackgroundColor(theme.SurfaceBackground)
	styleButton(r.firewall.AddRuleCancelBtn, theme)
	styleButton(r.firewall.AddRuleAddBtn, theme)
	r.firewall.AddRuleTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.firewall.AddRuleTitleBar.SetTextColor(theme.TextColor)

	r.firewall.RollbackText.SetBackgroundColor(theme.SurfaceBackground)
	r.firewall.RollbackText.SetTextColor(theme.TextColor)
	styleButton(r.firewall.RollbackKeepBtn, theme)
	r.firewall.RollbackTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.firewall.RollbackTitleBar.SetTextColor(theme.TextColor)

	r.firewall.SimulateForm.SetBackgroundColor(theme.SurfaceBackground)
	r.firewall.SimulateForm.SetLabelColor(theme.TextColor)
	r.firewall.SimulateForm.SetFieldBackgroundColor(theme.InputFocusedBackground)
	r.firewall.SimulateForm.SetFieldTextColor(theme.TextColor)
	r.firewall.SimulateResult.SetBackgroundColor(theme.SurfaceBackground)
	r.firewall.SimulateButtons.SetBackgroundColor(theme.SurfaceBackground)
	styleButton(r.firewall.SimulateCloseBtn, theme)
	styleButton(r.firewall.SimulateRunBtn, theme)
	r.firewall.SimulateTitleBar.SetBackgroundColor(theme.InputFocusedBackground)
	r.firewall.SimulateTitleBar.SetTextColor(theme.TextColor)
}
