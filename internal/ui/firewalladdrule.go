// firewalladdrule.go implements the Firewall screen's own "Add rule"
// form ("a", see firewall.go's own captureFirewallKey) — Stufe 2b of
// feature_ideas.txt's own Firewall-Regel-Baukasten. Building a rule
// never hand-assembles firewall syntax itself: it fills in
// firewall.NewRuleSpec, asks firewall.AddRuleCommand for the exact
// backend command that would apply it, and shows that literal command
// in a confirmation dialog before ever running it — the same "irreversible
// action sichtbar machen und bestätigen" discipline Trash/Remove/Purge
// already follow (see openConfirm in trash.go).
//
// Actually running the command needs a real, attached terminal: ufw/
// iptables normally need root, and the deliberate choice here is to run
// them via "sudo" rather than assume breakthrough itself already runs
// privileged (see applyFirewallAddRule's own doc comment) — sudo's own
// interactive password prompt only works with a real terminal, the same
// reason runShellCommandFullScreen (bashconsole.go) suspends the whole
// TUI for the duration rather than capturing output non-interactively.
//
// A rule that could plausibly cut off an already-established SSH
// session (see firewall.NewRuleSpec.IsSSHRelevant) is applied together
// with its own automatic revert, but only when this breakthrough process
// is itself running over SSH (see firewall.RunningOverSSH) — see
// firewallNeedsGuard and applyGuardedFirewallRule below. The revert is a
// detached root process (see firewall.Guard), not a timer in here: it
// happens just the same once breakthrough has quit or the session is gone.
package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/activitylog"
	"github.com/jagottsicher/breakthrough/internal/firewall"
	"github.com/jagottsicher/breakthrough/internal/notify"
)

const firewallAddRulePage = "firewall-add-rule"
const firewallRollbackPage = "firewall-rollback"

// firewallRollbackTimeout is how long a self-lockout rollback (see this
// file's own doc comment) waits for explicit confirmation before
// automatically reverting the rule it just applied — long enough to
// notice and act on a real terminal, short enough not to leave a live
// host needlessly exposed if breakthrough itself, not just the SSH
// session it was watching, is what's actually stuck. Not currently
// configurable: feature_ideas.txt's own Teilschritt 2b calls the exact
// duration an open product decision, and a fixed, generous default
// covers the common case without adding a setting for something this
// rarely tuned.
const firewallRollbackTimeout = 30 * time.Second

// firewallDirectionChoices/firewallActionChoices/firewallProtocolChoices
// are the "Add rule" form's own three dropdowns' choices, in display
// order — value/label pairs rather than iterating firewall.Direction/
// firewall.Action directly, so this form's own wording ("Incoming"/
// "Outgoing") can differ from Rule.Direction.String()'s terser table
// labels ("IN"/"OUT") without either side having to know about the
// other's own convention.
var firewallDirectionChoices = []struct {
	value firewall.Direction
	label string
}{
	{firewall.DirectionIn, "Incoming"},
	{firewall.DirectionOut, "Outgoing"},
}

var firewallActionChoices = []struct {
	value firewall.Action
	label string
}{
	{firewall.ActionAllow, "Allow"},
	{firewall.ActionDeny, "Deny"},
	{firewall.ActionReject, "Reject"},
}

var firewallProtocolChoices = []struct{ value, label string }{
	{"", "any"},
	{"tcp", "tcp"},
	{"udp", "udp"},
}

// firewallDirectionConfigValue/firewallActionConfigValue map a
// firewall.Direction/firewall.Action to its own config.Settings.
// FirewallDefaultDirection/FirewallDefaultAction literal ("in"/"out",
// "allow"/"deny"/"reject") — lowercase, unlike Direction.String()'s own
// "IN"/"OUT" table wording, matching every other enum setting's own
// lowercase convention (e.g. duplicate_strategy's "numbered"). Used only
// by optioncatalog.go's own "Default direction"/"Default action"
// choices; openFirewallAddRule itself reads the stored string back
// directly (see firewallDirectionFromConfigValue/
// firewallActionFromConfigValue) rather than through these.
func firewallDirectionConfigValue(d firewall.Direction) string {
	if d == firewall.DirectionOut {
		return "out"
	}
	return "in"
}

func firewallActionConfigValue(a firewall.Action) string {
	switch a {
	case firewall.ActionDeny:
		return "deny"
	case firewall.ActionReject:
		return "reject"
	default:
		return "allow"
	}
}

// firewallDirectionFromConfigValue/firewallActionFromConfigValue are
// firewallDirectionConfigValue/firewallActionConfigValue's own inverse —
// openFirewallAddRule's own way of seeding firewall.AddRuleDirection/
// firewall.AddRuleAction from settings.FirewallDefaultDirection/
// FirewallDefaultAction. Forgiving of an unrecognized or empty value
// (a stale config predating this setting, a hand-edited typo) the same
// way archiveFormatIndexByID already is — falls back to
// DirectionIn/ActionAllow, this app's own built-in default either way.
func firewallDirectionFromConfigValue(v string) firewall.Direction {
	if v == "out" {
		return firewall.DirectionOut
	}
	return firewall.DirectionIn
}

func firewallActionFromConfigValue(v string) firewall.Action {
	switch v {
	case "deny":
		return firewall.ActionDeny
	case "reject":
		return firewall.ActionReject
	default:
		return firewall.ActionAllow
	}
}

// openFirewallAddRule is the Firewall screen's own "a": opens the "Add
// rule" form, seeded to a harmless default — Direction/Action/Protocol
// from settings.FirewallDefaultDirection/FirewallDefaultAction/
// FirewallDefaultProtocol (Incoming/Allow/any protocol, out of the box),
// Port/Source/Destination/Interface always blank — fresh on every open,
// never sticky from a previous fill-in — an accidentally reused
// Deny-any-port from a previous, unrelated rule would be exactly the
// kind of quiet, surprising default this app's own "keine stillen
// Fehler" principle rules out. Unlike every other dialog-facing setting
// in this app, these three are never written back from here: they can
// only ever be changed in Options (see FirewallDefaultDirection's own
// doc comment for why).
//
// Refuses outright for nftables (see firewall.NFTAddRuleCommand's own
// doc comment for why its table/chain layout can never be safely
// guessed) and for no active backend at all, rather than let the user
// fill in a form that could never actually submit.
func (r *Root) openFirewallAddRule() {
	switch r.firewall.Snapshot.Backend {
	case firewall.BackendNone:
		if r.firewall.Err != nil {
			r.showError(fmt.Errorf("firewall: can't add a rule without knowing which firewall is active: %w", r.firewall.Err))
			return
		}
		r.showError(fmt.Errorf("firewall: no supported backend (ufw, nftables, or iptables) is active on this system"))
		return
	case firewall.BackendNFTables:
		r.showError(fmt.Errorf("firewall: adding a rule isn't supported for nftables here — its table/chain layout is host-specific and can't be safely guessed; use nft directly"))
		return
	}

	r.firewall.AddRuleDirection = firewallDirectionFromConfigValue(r.settings.FirewallDefaultDirection)
	r.firewall.AddRuleAction = firewallActionFromConfigValue(r.settings.FirewallDefaultAction)
	r.firewall.AddRuleProtocol = r.settings.FirewallDefaultProtocol
	r.firewall.AddRulePortText = ""
	r.firewall.AddRuleSourceText = ""
	r.firewall.AddRuleDestText = ""
	r.firewall.AddRuleIfaceText = ""
	r.setFirewallAddRuleStatus("", r.theme.Text)
	r.renderFirewallAddRuleForm()

	// height: title bar's own row (1) + the form's own 12 (six items,
	// five rows of itemPadding between them, two rows of the Form's own
	// top/bottom border padding — the same derivation newConnectLayout's
	// own doc comment spells out for its own, smaller four-item form) +
	// status (1) + buttons (1) — checked against a real render, not
	// guessed; a shorter value silently clips the bottom rows, the same
	// lesson openSedReplace's own doc comment records.
	width, height := 66, 15
	_, _, screenWidth, screenHeight := r.GetRect()
	if width > screenWidth-4 {
		width = screenWidth - 4
	}
	if height > screenHeight-4 {
		height = screenHeight - 4
	}
	x := (screenWidth - width) / 2
	y := (screenHeight - height) / 2
	r.firewall.AddRuleLayout.SetRect(x, y, width, height)
	// pushOverlay, not showOverlay: this opens on top of the still-open
	// Firewall screen (see pushOverlay's own doc comment), the same
	// layering openOwnerGroupPicker uses over Properties.
	r.pushOverlay(firewallAddRulePage, r.firewall.AddRuleLayout, nil)
}

// newFirewallAddRuleForm builds the (initially empty) "Add rule" form —
// called once from NewRoot; renderFirewallAddRuleForm populates it
// fresh on every open, the same reasoning newCompressForm's own doc
// comment gives for a form with more than one dropdown.
func (r *Root) newFirewallAddRuleForm() *tview.Form {
	f := tview.NewForm()
	f.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape {
			r.cancelFirewallAddRule()
			return nil
		}
		return event
	})
	return f
}

// renderFirewallAddRuleForm (re)builds firewall.AddRuleForm's own items:
// Direction/Action/Protocol dropdowns, then Port/Source/Destination/
// Interface plain text fields — each one just writes straight back into
// its own firewallAddRuleXxx mirror field on every change, the same
// "value mirror kept in sync live" shape resetDuplicateForm's own
// fields already use, so buildFirewallAddRuleSpec (run only once, on
// submit) never has to read the widgets directly.
//
// The last field (Interface) gets the same explicit Tab-to-buttons/
// Enter-submits wiring newConnectForm's own password field already
// establishes: tview.Form's own default Tab handling only ever cycles
// between its own items (verified there against tview's own form.go),
// never reaching a sibling button row built outside the Form itself.
func (r *Root) renderFirewallAddRuleForm() {
	r.firewall.AddRuleForm.Clear(true)

	dirLabels := make([]string, len(firewallDirectionChoices))
	dirCurrent := 0
	for i, c := range firewallDirectionChoices {
		dirLabels[i] = c.label
		if c.value == r.firewall.AddRuleDirection {
			dirCurrent = i
		}
	}
	dirField := tview.NewDropDown().SetLabel("Direction").SetOptions(dirLabels, func(_ string, index int) {
		if index < 0 || index >= len(firewallDirectionChoices) {
			return
		}
		r.firewall.AddRuleDirection = firewallDirectionChoices[index].value
	})
	dirField.SetCurrentOption(dirCurrent)
	styleDropDown(dirField, r.theme)
	r.firewall.AddRuleForm.AddFormItem(dirField)

	actionLabels := make([]string, len(firewallActionChoices))
	actionCurrent := 0
	for i, c := range firewallActionChoices {
		actionLabels[i] = c.label
		if c.value == r.firewall.AddRuleAction {
			actionCurrent = i
		}
	}
	actionField := tview.NewDropDown().SetLabel("Action").SetOptions(actionLabels, func(_ string, index int) {
		if index < 0 || index >= len(firewallActionChoices) {
			return
		}
		r.firewall.AddRuleAction = firewallActionChoices[index].value
	})
	actionField.SetCurrentOption(actionCurrent)
	styleDropDown(actionField, r.theme)
	r.firewall.AddRuleForm.AddFormItem(actionField)

	protoLabels := make([]string, len(firewallProtocolChoices))
	protoCurrent := 0
	for i, c := range firewallProtocolChoices {
		protoLabels[i] = c.label
		if c.value == r.firewall.AddRuleProtocol {
			protoCurrent = i
		}
	}
	protoField := tview.NewDropDown().SetLabel("Protocol").SetOptions(protoLabels, func(_ string, index int) {
		if index < 0 || index >= len(firewallProtocolChoices) {
			return
		}
		r.firewall.AddRuleProtocol = firewallProtocolChoices[index].value
	})
	protoField.SetCurrentOption(protoCurrent)
	styleDropDown(protoField, r.theme)
	r.firewall.AddRuleForm.AddFormItem(protoField)

	portField := tview.NewInputField().SetLabel("Port (blank = any, e.g. 22 or 6000-6063)").SetText(r.firewall.AddRulePortText)
	portField.SetChangedFunc(func(v string) { r.firewall.AddRulePortText = v })
	r.firewall.AddRuleForm.AddFormItem(portField)

	sourceField := tview.NewInputField().SetLabel("Source (blank = any)").SetText(r.firewall.AddRuleSourceText)
	sourceField.SetChangedFunc(func(v string) { r.firewall.AddRuleSourceText = v })
	r.firewall.AddRuleForm.AddFormItem(sourceField)

	destField := tview.NewInputField().SetLabel("Destination (blank = any)").SetText(r.firewall.AddRuleDestText)
	destField.SetChangedFunc(func(v string) { r.firewall.AddRuleDestText = v })
	r.firewall.AddRuleForm.AddFormItem(destField)

	ifaceField := tview.NewInputField().SetLabel("Interface (blank = any)").SetText(r.firewall.AddRuleIfaceText)
	ifaceField.SetChangedFunc(func(v string) { r.firewall.AddRuleIfaceText = v })
	ifaceField.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyTab:
			r.app.SetFocus(r.firewall.AddRuleCancelBtn)
			return nil
		case tcell.KeyEnter:
			r.submitFirewallAddRule()
			return nil
		}
		return event
	})
	r.firewall.AddRuleForm.AddFormItem(ifaceField)
}

// newFirewallAddRuleButtons builds firewall.AddRuleForm's own action row
// once, from NewRoot — the same Cancel/action button pair
// newConnectButtons already establishes, including its own Tab/Backtab
// cycling between the two buttons and back into the form.
func (r *Root) newFirewallAddRuleButtons() *tview.Flex {
	r.firewall.AddRuleCancelBtn = tview.NewButton("Cancel").SetSelectedFunc(r.cancelFirewallAddRule)
	r.firewall.AddRuleAddBtn = tview.NewButton("Add rule").SetSelectedFunc(r.submitFirewallAddRule)
	r.firewall.AddRuleCancelBtn.SetInputCapture(spaceAlsoActivates(r.cancelFirewallAddRule))
	r.firewall.AddRuleAddBtn.SetInputCapture(spaceAlsoActivates(r.submitFirewallAddRule))

	r.firewall.AddRuleCancelBtn.SetExitFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyTab:
			r.app.SetFocus(r.firewall.AddRuleAddBtn)
		case tcell.KeyBacktab:
			r.app.SetFocus(r.firewall.AddRuleForm)
		case tcell.KeyEscape:
			r.cancelFirewallAddRule()
		}
	})
	r.firewall.AddRuleAddBtn.SetExitFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyTab:
			r.app.SetFocus(r.firewall.AddRuleForm)
		case tcell.KeyBacktab:
			r.app.SetFocus(r.firewall.AddRuleCancelBtn)
		case tcell.KeyEscape:
			r.cancelFirewallAddRule()
		}
	})

	return tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(r.firewall.AddRuleCancelBtn, 0, 1, false).
		AddItem(r.firewall.AddRuleAddBtn, 0, 1, false)
}

// newFirewallAddRuleLayout wraps firewall.AddRuleTitleBar over the form,
// a one-line status area (blank until submitFirewallAddRule has
// something to say — a validation error), and the Cancel/Add rule
// buttons — the same title-bar-over-content-over-status-over-buttons
// shape newConnectLayout already establishes.
func (r *Root) newFirewallAddRuleLayout() *tview.Flex {
	r.firewall.AddRuleTitleBar = newPlainTitleBar("Add rule")
	r.firewall.AddRuleStatus = tview.NewTextView().SetDynamicColors(true)
	content := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(r.firewall.AddRuleForm, 12, 0, true).
		AddItem(r.firewall.AddRuleStatus, 1, 0, false).
		AddItem(r.firewall.AddRuleButtons, 1, 0, false)
	return tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(r.firewall.AddRuleTitleBar, 1, 0, false).
		AddItem(content, 0, 1, true)
}

func (r *Root) setFirewallAddRuleStatus(text string, color tcell.Color) {
	r.firewall.AddRuleStatus.SetTextColor(color)
	r.firewall.AddRuleStatus.SetText(tview.Escape(text))
}

func (r *Root) cancelFirewallAddRule() {
	r.hideOverlay()
}

// buildFirewallAddRuleSpec reads the form's own current value mirrors
// into a firewall.NewRuleSpec — the one place the free-text Port field
// is parsed into PortFrom/PortTo (see parseFirewallPortField), so
// submitFirewallAddRule itself only ever deals with a real
// NewRuleSpec, never raw form text.
func (r *Root) buildFirewallAddRuleSpec() (firewall.NewRuleSpec, error) {
	from, to, err := parseFirewallPortField(r.firewall.AddRulePortText)
	if err != nil {
		return firewall.NewRuleSpec{}, err
	}
	return firewall.NewRuleSpec{
		Direction:   r.firewall.AddRuleDirection,
		Action:      r.firewall.AddRuleAction,
		Protocol:    r.firewall.AddRuleProtocol,
		PortFrom:    from,
		PortTo:      to,
		Source:      strings.TrimSpace(r.firewall.AddRuleSourceText),
		Destination: strings.TrimSpace(r.firewall.AddRuleDestText),
		Interface:   strings.TrimSpace(r.firewall.AddRuleIfaceText),
	}, nil
}

// parseFirewallPortField parses the Port field's own free text: blank
// for "any port" (both zero, NewRuleSpec's own sentinel — see
// NewRuleSpec.HasAnyPort), a single number for one exact port, or
// "N-M" for a range — the same "-" separator the form's own placeholder
// text and UFWAddRuleCommand's own rendering both already use, so what
// the user types and what a resulting rule shows back both agree.
func parseFirewallPortField(text string) (from, to int, err error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, 0, nil
	}
	if before, after, ok := strings.Cut(text, "-"); ok {
		from, err = strconv.Atoi(strings.TrimSpace(before))
		if err != nil {
			return 0, 0, fmt.Errorf("port range %q: %w", text, err)
		}
		to, err = strconv.Atoi(strings.TrimSpace(after))
		if err != nil {
			return 0, 0, fmt.Errorf("port range %q: %w", text, err)
		}
		return from, to, nil
	}
	port, err := strconv.Atoi(text)
	if err != nil {
		return 0, 0, fmt.Errorf("port %q: %w", text, err)
	}
	return port, port, nil
}

// submitFirewallAddRule is the form's own "Add rule" action (button,
// or Enter on the last field — see renderFirewallAddRuleForm):
// validates the form into a NewRuleSpec, builds the exact backend
// command that would apply it (see firewall.AddRuleCommand), and asks
// for explicit confirmation showing that literal command — never
// running anything before the user has seen and accepted exactly what
// will run. A validation failure (a malformed port, or a port with no
// protocol on iptables — see IPTablesAddRuleCommand's own doc comment)
// is reported in place, in firewall.AddRuleStatus, without closing the
// form, so a typo can be fixed and resubmitted immediately.
func (r *Root) submitFirewallAddRule() {
	spec, err := r.buildFirewallAddRuleSpec()
	if err != nil {
		r.setFirewallAddRuleStatus(err.Error(), r.theme.CriticalText)
		return
	}
	if err := spec.Validate(); err != nil {
		r.setFirewallAddRuleStatus(err.Error(), r.theme.CriticalText)
		return
	}
	if r.firewallRollbackPendingFor(spec) {
		r.setFirewallAddRuleStatus("a rule for the same traffic is still waiting to be kept or reverted", r.theme.CriticalText)
		return
	}
	backend := r.firewall.Snapshot.Backend
	command, err := firewall.AddRuleCommand(backend, spec)
	if err != nil {
		r.setFirewallAddRuleStatus(err.Error(), r.theme.CriticalText)
		return
	}

	message := fmt.Sprintf("Run this exact command now? sudo %s", command)
	if firewallNeedsGuard(spec) {
		message += fmt.Sprintf(" (reverts itself after %s unless kept)", firewallRollbackTimeout)
	}
	r.openConfirm(message, "Yes, add rule", func() {
		r.applyFirewallAddRule(backend, spec, command)
	})
}

// applyFirewallAddRule is submitFirewallAddRule's own confirmed action:
// closes the "Add rule" form (openConfirm's own acceptConfirm already
// closed the confirmation dialog itself before calling this — see its
// own doc comment), then runs "sudo <command>" full-screen, via a real
// terminal (see runFirewallCommandFullScreen), exactly like
// runShellCommandFullScreen already does for the bash line — sudo's
// own interactive password prompt needs one.
//
// The "sudo " prefix is added here, not baked into
// firewall.AddRuleCommand's own return value: every existing read path
// in internal/firewall (ufw status, iptables-save, nft list ruleset)
// already assumes breakthrough itself runs privileged rather than
// prepending sudo itself, but a whole TUI file manager run as root just
// to use this one screen is an unreasonable ask of an otherwise
// unprivileged, everyday session — asking for a password only for the
// one actually privileged action, the moment it's actually needed, is
// the same principle sudo itself exists for.
//
// Reloads the Firewall screen's own snapshot afterwards either way, so
// a real failure (a typo'd interface name, a conflicting existing rule)
// still shows today's actual rules, not a stale pre-attempt read.
func (r *Root) applyFirewallAddRule(backend firewall.Backend, spec firewall.NewRuleSpec, command string) {
	r.hideOverlay() // the "Add rule" form itself — the Firewall screen underneath stays open

	if firewallNeedsGuard(spec) {
		r.applyGuardedFirewallRule(backend, spec, command)
		return
	}

	runErr := r.runFirewallCommandFullScreen(command)
	r.reloadFirewall()

	if runErr != nil {
		r.activity.Logger.Error(activitylog.CategoryFirewall, fmt.Sprintf("add rule %q: %v", command, runErr))
		r.showError(fmt.Errorf("firewall: %s: %w", command, runErr))
		return
	}
	r.activity.Logger.Action(activitylog.CategoryFirewall, fmt.Sprintf("added rule: %s", command))
}

// runFirewallCommandFullScreen suspends the TUI and runs "sudo
// <command>" through the real terminal — the same Suspend/echo/wait-
// for-Escape shape runShellCommandFullScreen (bashconsole.go)
// establishes for the bash line, just standalone: this isn't reached
// from bashLine, so there's no history, "cd" special-case, or panel
// directory to thread through here.
func (r *Root) runFirewallCommandFullScreen(command string) error {
	full := "sudo " + command
	var runErr error
	r.suspend(func() {
		fmt.Printf("$ %s\n", full)
		cmd := exec.Command(userShell(), fullScreenShellArgs(full)...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		runErr = cmd.Run()
		fmt.Print("\n[Press Esc to return to breakthrough]\n")
		waitForEscape()
	})
	return runErr
}

// firewallNeedsGuard reports whether applying spec could cut off the SSH
// session breakthrough itself is running in.
func firewallNeedsGuard(spec firewall.NewRuleSpec) bool {
	return spec.Action != firewall.ActionAllow && spec.IsSSHRelevant() && firewall.RunningOverSSH()
}

// firewallGuard is the part of *firewall.Guard this file uses.
type firewallGuard interface {
	Command(firewall.Backend, firewall.NewRuleSpec) ([]string, error)
	Keep() error
	Status() (firewall.GuardStatus, time.Time, error)
	Close()
}

// newFirewallGuard and runFirewallGuard are swappable so no test ever
// starts a real sudo.
var newFirewallGuard = func(timeout time.Duration) (firewallGuard, error) {
	return firewall.NewGuard(timeout)
}

// runFirewallGuard runs argv full-screen, the same way
// runFirewallCommandFullScreen does — except directly rather than through
// a shell, and showing command, the one line of argv that matters.
var runFirewallGuard = func(r *Root, argv []string, command string) error {
	var runErr error
	r.suspend(func() {
		fmt.Printf("$ sudo %s\n", command)
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		runErr = cmd.Run()
		fmt.Print("\n[Press Esc to return to breakthrough]\n")
		waitForEscape()
	})
	return runErr
}

// firewallRollback is one applied rule still waiting to be kept or
// reverted. Each has a guard of its own, so a second rule never touches
// the first one's.
type firewallRollback struct {
	Spec     firewall.NewRuleSpec
	Command  string // what applied it, for display and the log
	Guard    firewallGuard
	Deadline time.Time
	Keeping  bool // "Keep this rule" was chosen, the guard hasn't confirmed it yet
}

// firewallRollbackGrace is how long after its deadline a revert may still
// be running before its silence counts as a failure.
const firewallRollbackGrace = 15 * time.Second

// applyGuardedFirewallRule applies spec under a firewall.Guard and, if
// that changed anything, opens the countdown overlay offering "Keep this
// rule".
func (r *Root) applyGuardedFirewallRule(backend firewall.Backend, spec firewall.NewRuleSpec, command string) {
	guard, err := newFirewallGuard(firewallRollbackTimeout)
	if err != nil {
		r.showError(fmt.Errorf("firewall: self-lockout protection: %w", err))
		return
	}
	argv, err := guard.Command(backend, spec)
	if err != nil {
		guard.Close()
		r.showError(err)
		return
	}
	runErr := runFirewallGuard(r, argv, command)
	r.reloadFirewall()

	// Even a run that ended in an error (the terminal went away halfway,
	// say) may have left a rule and its revert behind: the guard knows.
	status, since, statusErr := guard.Status()
	if status == firewall.GuardNone && statusErr == nil {
		guard.Close()
		if runErr != nil {
			r.activity.Logger.Error(activitylog.CategoryFirewall, fmt.Sprintf("add rule %q: %v", command, runErr))
			r.showError(fmt.Errorf("firewall: %s: %w", command, runErr))
			return
		}
		r.activity.Logger.Action(activitylog.CategoryFirewall, fmt.Sprintf("rule already existed, nothing changed: %s", command))
		return
	}
	r.activity.Logger.Action(activitylog.CategoryFirewall, fmt.Sprintf("added rule: %s", command))

	if since.IsZero() {
		since = time.Now()
	}
	r.firewall.Rollbacks = append(r.firewall.Rollbacks, &firewallRollback{
		Spec: spec, Command: command, Guard: guard, Deadline: since.Add(firewallRollbackTimeout),
	})
	r.startFirewallRollbackCountdown()

	width, height := 60, 6
	_, _, screenWidth, screenHeight := r.GetRect()
	if width > screenWidth-4 {
		width = screenWidth - 4
	}
	x := (screenWidth - width) / 2
	y := (screenHeight - height) / 2
	r.firewall.RollbackLayout.SetRect(x, y, width, height)
	r.updateFirewallRollbackText()
	r.pushOverlay(firewallRollbackPage, r.firewall.RollbackLayout, nil)
	r.pollFirewallRollbacks() // Escape may have been pressed only after the revert
}

// firewallRollbackPendingFor reports whether a rule for the same traffic
// is still waiting for its own revert. Adding another one on top would
// make either revert restore the wrong state: ufw replaces rules that only
// differ in their action (see guard_revert.sh).
func (r *Root) firewallRollbackPendingFor(spec firewall.NewRuleSpec) bool {
	return slices.ContainsFunc(r.firewall.Rollbacks, func(p *firewallRollback) bool {
		return p.Spec.SameMatch(spec)
	})
}

// startFirewallRollbackCountdown starts the once-a-second poll, unless an
// earlier rule's own is still running.
func (r *Root) startFirewallRollbackCountdown() {
	if r.firewall.RollbackCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.firewall.RollbackCancel = cancel
	onPanic := func() { cancel() }
	r.safeGo("firewall rollback countdown", onPanic, func() { r.animateFirewallRollbackCountdown(ctx) })
}

// animateFirewallRollbackCountdown ticks once a second for as long as a
// revert is pending (see updateFirewallRollbackText for what a tick
// actually redraws, pollFirewallRollbacks for what it asks) — the same
// ticker/context-cancellation/QueueUpdateDraw shape animateSplashText
// already establishes for its own animation.
func (r *Root) animateFirewallRollbackCountdown(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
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
				r.pollFirewallRollbacks()
			})
		case <-ctx.Done():
			return
		}
	}
}

// pollFirewallRollbacks asks every pending guard how far it is, and
// reports each one that has come to an end. Only the guard's own word
// counts, never the clock: a failed revert is exactly the one case this
// app must never swallow silently.
func (r *Root) pollFirewallRollbacks() {
	var pending []*firewallRollback
	var reports []func()
	for _, p := range r.firewall.Rollbacks {
		status, _, err := p.Guard.Status()
		if status == firewall.GuardArmed && time.Now().Before(p.Deadline.Add(firewallRollbackGrace)) {
			pending = append(pending, p)
			continue
		}
		p.Guard.Close()
		reports = append(reports, func() { r.reportFirewallRollback(p, status, err) })
	}
	r.firewall.Rollbacks = pending
	if len(pending) == 0 && r.firewall.RollbackCancel != nil {
		r.firewall.RollbackCancel()
		r.firewall.RollbackCancel = nil
	}
	r.updateFirewallRollbackText()
	if len(reports) == 0 {
		return
	}
	r.reloadFirewall()
	for _, report := range reports {
		report()
	}
}

// currentFirewallRollback is the one the overlay is about: the oldest
// still undecided.
func (r *Root) currentFirewallRollback() *firewallRollback {
	for _, p := range r.firewall.Rollbacks {
		if !p.Keeping {
			return p
		}
	}
	return nil
}

// updateFirewallRollbackText refreshes the countdown overlay's own text in
// place — RollbackLayout stays exactly the same widget tree throughout,
// only its text changes each tick — and closes it once nothing is left to
// decide.
func (r *Root) updateFirewallRollbackText() {
	p := r.currentFirewallRollback()
	if p == nil {
		r.firewall.RollbackText.SetText("Nothing left to decide.")
		if r.activePage == firewallRollbackPage {
			r.hideOverlay()
		}
		return
	}
	remaining := max(0, time.Until(p.Deadline).Round(time.Second))
	r.firewall.RollbackText.SetText(fmt.Sprintf(
		"SSH-relevant rule applied:\n%s\nReverts automatically in %s unless kept.", p.Command, remaining))
}

// newFirewallRollbackLayout builds the self-lockout countdown overlay
// once, from NewRoot: a title bar, the live countdown text, and a
// single "Keep this rule" button — Escape only hides this overlay (see
// this file's own doc comment on why the timer itself keeps running
// regardless).
func (r *Root) newFirewallRollbackLayout() *tview.Flex {
	r.firewall.RollbackTitleBar = newPlainTitleBar("Self-lockout protection")
	r.firewall.RollbackText = tview.NewTextView()
	r.firewall.RollbackText.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape {
			r.hideOverlay()
			return nil
		}
		return event
	})
	buttons := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(tview.NewBox(), 0, 1, false).
		AddItem(r.firewall.RollbackKeepBtn, 20, 0, false).
		AddItem(tview.NewBox(), 0, 1, false)
	content := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(r.firewall.RollbackText, 3, 0, true).
		AddItem(buttons, 1, 0, false)
	return tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(r.firewall.RollbackTitleBar, 1, 0, false).
		AddItem(content, 0, 1, true)
}

// keepFirewallRule is "Keep this rule": asks the guard of the rule the
// overlay is showing to stand down. Success is only reported once the
// guard confirms it (see reportFirewallRollback).
func (r *Root) keepFirewallRule() {
	if p := r.currentFirewallRollback(); p != nil {
		if err := p.Guard.Keep(); err != nil {
			r.showError(fmt.Errorf("firewall: the rule can't be kept and will be reverted: %w", err))
			return
		}
		p.Keeping = true
	}
	r.updateFirewallRollbackText()
}

// reportFirewallRollback tells how one guarded rule ended — in the log, in
// the notifications, and, unless it simply was kept as asked, on screen.
func (r *Root) reportFirewallRollback(p *firewallRollback, status firewall.GuardStatus, statusErr error) {
	switch status {
	case firewall.GuardKept:
		r.activity.Logger.Action(activitylog.CategoryFirewall, fmt.Sprintf("kept SSH-relevant rule: %s", p.Command))
	case firewall.GuardReverted:
		r.activity.Logger.Action(activitylog.CategoryFirewall, fmt.Sprintf("self-lockout rollback: reverted %s", p.Command))
		const text = "the SSH-relevant rule wasn't confirmed in time and has been reverted"
		r.notify.Push(notify.LevelInfo, notify.CategoryFirewall, text)
		r.showBackgroundError(fmt.Errorf("firewall: %s: %s", text, p.Command))
	case firewall.GuardGone:
		r.activity.Logger.Action(activitylog.CategoryFirewall, fmt.Sprintf("self-lockout rollback: %s was already removed", p.Command))
		r.notify.Push(notify.LevelInfo, notify.CategoryFirewall, "the SSH-relevant rule had already been removed, nothing was reverted")
	default:
		// Failed, or no answer at all.
		text := fmt.Sprintf("self-lockout rollback failed — the rule may still be in place, check it by hand: %s", p.Command)
		if statusErr != nil {
			text += fmt.Sprintf(" (%v)", statusErr)
		}
		r.activity.Logger.Error(activitylog.CategoryFirewall, text)
		r.notify.Push(notify.LevelError, notify.CategoryFirewall, text)
		r.showBackgroundError(fmt.Errorf("firewall: %s", text))
	}
}
