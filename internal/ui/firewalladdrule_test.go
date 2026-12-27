package ui

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/activitylog"
	"github.com/jagottsicher/breakthrough/internal/firewall"
	"github.com/jagottsicher/breakthrough/internal/notify"
)

func TestParseFirewallPortFieldBlankMeansAnyPort(t *testing.T) {
	from, to, err := parseFirewallPortField("")
	if err != nil || from != 0 || to != 0 {
		t.Errorf("parseFirewallPortField(\"\") = (%d, %d, %v), want (0, 0, nil)", from, to, err)
	}
}

func TestParseFirewallPortFieldSinglePort(t *testing.T) {
	from, to, err := parseFirewallPortField(" 22 ")
	if err != nil || from != 22 || to != 22 {
		t.Errorf("parseFirewallPortField(\" 22 \") = (%d, %d, %v), want (22, 22, nil)", from, to, err)
	}
}

func TestParseFirewallPortFieldRange(t *testing.T) {
	from, to, err := parseFirewallPortField("6000-6063")
	if err != nil || from != 6000 || to != 6063 {
		t.Errorf("parseFirewallPortField(\"6000-6063\") = (%d, %d, %v), want (6000, 6063, nil)", from, to, err)
	}
}

func TestParseFirewallPortFieldRefusesGarbage(t *testing.T) {
	if _, _, err := parseFirewallPortField("ssh"); err == nil {
		t.Error("parseFirewallPortField(\"ssh\") = nil error, want a parse error")
	}
	if _, _, err := parseFirewallPortField("80-"); err == nil {
		t.Error("parseFirewallPortField(\"80-\") = nil error, want a parse error")
	}
}

// newFirewallAddRuleTestRoot builds a Root with the Firewall screen's
// own snapshot already set to backend, the same "isolate the real
// system read, feed a fixed Snapshot instead" idiom
// isolateFirewallRead's own doc comment establishes for firewall_test.go.
func newFirewallAddRuleTestRoot(t *testing.T, backend firewall.Backend) *Root {
	t.Helper()
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	isolateFirewallRead(t, firewall.Snapshot{Backend: backend}, nil)
	r.openFirewall()
	return r
}

func TestOpenFirewallAddRuleRefusesWhenNoBackendActive(t *testing.T) {
	r := newFirewallAddRuleTestRoot(t, firewall.BackendNone)

	r.openFirewallAddRule()

	if r.activePage == firewallAddRulePage {
		t.Error("openFirewallAddRule opened the form with no active backend, want a refusal instead")
	}
	if r.activePage != errorPage {
		t.Errorf("activePage = %q, want the error overlay", r.activePage)
	}
}

func TestOpenFirewallAddRuleRefusesNFTables(t *testing.T) {
	r := newFirewallAddRuleTestRoot(t, firewall.BackendNFTables)

	r.openFirewallAddRule()

	if r.activePage == firewallAddRulePage {
		t.Error("openFirewallAddRule opened the form for nftables, want a refusal instead")
	}
	if r.activePage != errorPage {
		t.Errorf("activePage = %q, want the error overlay", r.activePage)
	}
	if got := r.errorView.GetText(true); !strings.Contains(got, "nftables") {
		t.Errorf("error text = %q, want it to mention nftables", got)
	}
}

func TestOpenFirewallAddRuleResetsToHarmlessDefaults(t *testing.T) {
	r := newFirewallAddRuleTestRoot(t, firewall.BackendUFW)
	r.firewall.AddRulePortText = "9999"
	r.firewall.AddRuleAction = firewall.ActionDeny

	r.openFirewallAddRule()

	if r.activePage != firewallAddRulePage {
		t.Fatalf("activePage = %q, want the Add rule form", r.activePage)
	}
	if r.firewall.AddRuleDirection != firewall.DirectionIn {
		t.Errorf("Direction = %v, want DirectionIn (harmless default)", r.firewall.AddRuleDirection)
	}
	if r.firewall.AddRuleAction != firewall.ActionAllow {
		t.Errorf("Action = %v, want ActionAllow (harmless default)", r.firewall.AddRuleAction)
	}
	if r.firewall.AddRulePortText != "" {
		t.Errorf("PortText = %q, want blank (reset on every open, never sticky)", r.firewall.AddRulePortText)
	}
}

// TestOpenFirewallAddRuleUsesConfiguredDefaults pins that Direction/
// Action/Protocol come from settings.FirewallDefaultDirection/
// FirewallDefaultAction/FirewallDefaultProtocol, not always the
// built-in Incoming/Allow/any — the one thing an admin can actually
// change about this form's own starting point (see its own doc
// comment for why the rest — Port/Source/Destination/Interface — never
// gets a setting of its own here).
func TestOpenFirewallAddRuleUsesConfiguredDefaults(t *testing.T) {
	r := newFirewallAddRuleTestRoot(t, firewall.BackendUFW)
	r.settings.FirewallDefaultDirection = "out"
	r.settings.FirewallDefaultAction = "deny"
	r.settings.FirewallDefaultProtocol = "tcp"

	r.openFirewallAddRule()

	switch {
	case r.firewall.AddRuleDirection != firewall.DirectionOut:
		t.Errorf("Direction = %v, want DirectionOut (from settings)", r.firewall.AddRuleDirection)
	case r.firewall.AddRuleAction != firewall.ActionDeny:
		t.Errorf("Action = %v, want ActionDeny (from settings)", r.firewall.AddRuleAction)
	case r.firewall.AddRuleProtocol != "tcp":
		t.Errorf("Protocol = %q, want %q (from settings)", r.firewall.AddRuleProtocol, "tcp")
	}
}

// TestSubmitFirewallAddRuleNeverWritesBackToSettings pins the
// deliberate non-self-adapting contract FirewallDefaultDirection's own
// doc comment (config/settings.go) describes: submitting a rule with a
// Direction/Action/Protocol different from whatever settings currently
// say must never change those settings, or persist anything at all —
// unlike every other dialog this feature branch touches (Compress,
// Rsync, Sed Replace, Search), where confirming the dialog is exactly
// what's supposed to happen.
func TestSubmitFirewallAddRuleNeverWritesBackToSettings(t *testing.T) {
	configPath := isolateUserConfigFile(t)
	r := newFirewallAddRuleTestRoot(t, firewall.BackendUFW)
	r.openFirewallAddRule() // seeds Direction=in/Action=allow/Protocol="" from settings' own defaults
	r.firewall.AddRuleDirection = firewall.DirectionOut
	r.firewall.AddRuleAction = firewall.ActionDeny
	r.firewall.AddRuleProtocol = "udp"

	r.submitFirewallAddRule()

	if r.activePage != confirmPage {
		t.Fatalf("activePage = %q, want the confirm dialog", r.activePage)
	}
	switch {
	case r.settings.FirewallDefaultDirection != "in":
		t.Errorf("settings.FirewallDefaultDirection = %q, want it untouched (%q)", r.settings.FirewallDefaultDirection, "in")
	case r.settings.FirewallDefaultAction != "allow":
		t.Errorf("settings.FirewallDefaultAction = %q, want it untouched (%q)", r.settings.FirewallDefaultAction, "allow")
	case r.settings.FirewallDefaultProtocol != "":
		t.Errorf("settings.FirewallDefaultProtocol = %q, want it untouched (empty)", r.settings.FirewallDefaultProtocol)
	}
	if _, err := os.Stat(configPath); err == nil {
		data, _ := os.ReadFile(configPath)
		t.Errorf("submitFirewallAddRule should not have written the config file at all; got:\n%s", data)
	}
}

func TestSubmitFirewallAddRuleShowsConfirmWithTheExactCommand(t *testing.T) {
	r := newFirewallAddRuleTestRoot(t, firewall.BackendUFW)
	r.openFirewallAddRule()
	r.firewall.AddRulePortText = "22"
	r.firewall.AddRuleProtocol = "tcp"

	r.submitFirewallAddRule()

	if r.activePage != confirmPage {
		t.Fatalf("activePage = %q, want the confirm dialog", r.activePage)
	}
	want, err := firewall.UFWAddRuleCommand(firewall.NewRuleSpec{
		Direction: firewall.DirectionIn, Action: firewall.ActionAllow,
		Protocol: "tcp", PortFrom: 22, PortTo: 22,
	})
	if err != nil {
		t.Fatalf("UFWAddRuleCommand: %v", err)
	}
	if got := r.confirmDialogTitleBar.GetText(true); !strings.Contains(got, want) {
		t.Errorf("confirm text = %q, want it to contain the exact command %q", got, want)
	}
}

func TestSubmitFirewallAddRuleReportsAnInvalidPortInPlace(t *testing.T) {
	r := newFirewallAddRuleTestRoot(t, firewall.BackendUFW)
	r.openFirewallAddRule()
	r.firewall.AddRulePortText = "not-a-port"

	r.submitFirewallAddRule()

	if r.activePage != firewallAddRulePage {
		t.Errorf("activePage = %q, want to stay on the Add rule form after a validation error", r.activePage)
	}
	if got := r.firewall.AddRuleStatus.GetText(true); got == "" {
		t.Error("firewall.AddRuleStatus is empty, want the parse error reported in place")
	}
}

func TestApplyFirewallAddRuleLogsActionAndReloadsSnapshot(t *testing.T) {
	r := newFirewallAddRuleTestRoot(t, firewall.BackendUFW)
	r.openFirewallAddRule()
	readLog := attachTestActivityLog(t, r)

	spec := firewall.NewRuleSpec{Direction: firewall.DirectionIn, Action: firewall.ActionAllow, PortFrom: 80, PortTo: 80}
	command, err := firewall.UFWAddRuleCommand(spec)
	if err != nil {
		t.Fatalf("UFWAddRuleCommand: %v", err)
	}

	// r.app.Suspend is a no-op without a real terminal (Application.Run
	// was never called — see tview's own Application.Suspend, which
	// bails out whenever its screen is still nil), the same acknowledged
	// limitation TestRunBashCommandLogsAnAction's own doc comment
	// already notes for runShellCommandFullScreen — so this exercises
	// applyFirewallAddRule's own outcome handling, never a real sudo
	// invocation.
	r.applyFirewallAddRule(firewall.BackendUFW, spec, command)

	if r.activePage == firewallAddRulePage {
		t.Error("applyFirewallAddRule left the Add rule form open, want it closed")
	}
	got := readLog()
	if !strings.Contains(got, string(activitylog.CategoryFirewall)) || !strings.Contains(got, command) {
		t.Errorf("log = %q, want a firewall entry mentioning %q", got, command)
	}
}

// fakeFirewallGuard stands in for firewall.Guard, whose own behavior
// (against a fake sudo/ufw) is firewall's guard_test.go's job.
type fakeFirewallGuard struct {
	status firewall.GuardStatus
	kept   bool
	closed bool
}

func (g *fakeFirewallGuard) Command(backend firewall.Backend, spec firewall.NewRuleSpec) ([]string, error) {
	command, err := firewall.AddRuleCommand(backend, spec)
	return []string{"sudo", command}, err
}
func (g *fakeFirewallGuard) Keep() error { g.kept = true; return nil }
func (g *fakeFirewallGuard) Status() (firewall.GuardStatus, time.Time, error) {
	return g.status, time.Now(), nil
}
func (g *fakeFirewallGuard) Close() { g.closed = true }

// fakeFirewallGuards makes every guarded rule use a fake, returning them in
// the order they were created. runErr is what running the command reports.
func fakeFirewallGuards(t *testing.T, initial firewall.GuardStatus, runErr error) *[]*fakeFirewallGuard {
	t.Helper()
	var guards []*fakeFirewallGuard
	origNew, origRun := newFirewallGuard, runFirewallGuard
	t.Cleanup(func() { newFirewallGuard, runFirewallGuard = origNew, origRun })
	newFirewallGuard = func(time.Duration) (firewallGuard, error) {
		g := &fakeFirewallGuard{}
		guards = append(guards, g)
		return g, nil
	}
	runFirewallGuard = func(*Root, []string, string) error {
		guards[len(guards)-1].status = initial
		return runErr
	}
	return &guards
}

func denyPort(port int) firewall.NewRuleSpec {
	return firewall.NewRuleSpec{Action: firewall.ActionDeny, Protocol: "tcp", PortFrom: port, PortTo: port}
}

// addFirewallRuleForTest applies spec the way a confirmed form does.
func addFirewallRuleForTest(t *testing.T, r *Root, spec firewall.NewRuleSpec) string {
	t.Helper()
	command, err := firewall.UFWAddRuleCommand(spec)
	if err != nil {
		t.Fatal(err)
	}
	r.openFirewallAddRule()
	r.applyFirewallAddRule(firewall.BackendUFW, spec, command)
	t.Cleanup(func() {
		if r.firewall.RollbackCancel != nil {
			r.firewall.RollbackCancel()
		}
	})
	return command
}

func overSSH(t *testing.T, port string) {
	t.Helper()
	t.Setenv("SSH_CONNECTION", "10.0.0.1 50000 10.0.0.2 "+port)
	t.Setenv("SSH_TTY", "")
}

func TestApplyFirewallAddRuleGuardsASSHRelevantRuleOverSSH(t *testing.T) {
	overSSH(t, "2222") // the session's own port, not just 22
	guards := fakeFirewallGuards(t, firewall.GuardArmed, nil)
	r := newFirewallAddRuleTestRoot(t, firewall.BackendUFW)
	attachTestActivityLog(t, r)

	command := addFirewallRuleForTest(t, r, denyPort(2222))

	if len(*guards) != 1 || len(r.firewall.Rollbacks) != 1 {
		t.Fatalf("%d guards, %d pending rollbacks; want one of each", len(*guards), len(r.firewall.Rollbacks))
	}
	if r.activePage != firewallRollbackPage {
		t.Errorf("activePage = %q, want the rollback countdown overlay", r.activePage)
	}
	if got := r.firewall.RollbackText.GetText(true); !strings.Contains(got, command) || !strings.Contains(got, "Reverts automatically") {
		t.Errorf("overlay = %q, want it to name the rule and the revert", got)
	}
}

func TestSubmitFirewallAddRuleAnnouncesTheAutomaticRevert(t *testing.T) {
	overSSH(t, "22")
	r := newFirewallAddRuleTestRoot(t, firewall.BackendUFW)
	r.openFirewallAddRule()
	r.firewall.AddRuleAction, r.firewall.AddRulePortText, r.firewall.AddRuleProtocol = firewall.ActionDeny, "22", "tcp"
	r.submitFirewallAddRule()
	if got := r.confirmDialogTitleBar.GetText(true); !strings.Contains(got, "reverts itself after 30s") {
		t.Errorf("confirm text = %q, want it to mention the automatic revert", got)
	}
}

func TestApplyFirewallAddRuleNeedsNoGuard(t *testing.T) {
	allow := denyPort(22)
	allow.Action = firewall.ActionAllow // can never itself cut off an existing session
	for _, c := range []struct {
		name, connection string
		spec             firewall.NewRuleSpec
	}{
		{"without SSH", "", denyPort(22)},
		{"allow", "10.0.0.1 50000 10.0.0.2 22", allow},
		{"other port", "10.0.0.1 50000 10.0.0.2 22", denyPort(80)},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("SSH_CONNECTION", c.connection)
			t.Setenv("SSH_TTY", "")
			guards := fakeFirewallGuards(t, firewall.GuardArmed, nil)
			r := newFirewallAddRuleTestRoot(t, firewall.BackendUFW)
			attachTestActivityLog(t, r)
			addFirewallRuleForTest(t, r, c.spec)
			if len(*guards) != 0 || len(r.firewall.Rollbacks) != 0 {
				t.Error("a rollback was armed, want none")
			}
		})
	}
}

func TestApplyGuardedFirewallRuleThatChangedNothing(t *testing.T) {
	overSSH(t, "22")
	for name, runErr := range map[string]error{"already existed": nil, "failed": errors.New("exit status 1")} {
		t.Run(name, func(t *testing.T) {
			guards := fakeFirewallGuards(t, firewall.GuardNone, runErr)
			r := newFirewallAddRuleTestRoot(t, firewall.BackendUFW)
			attachTestActivityLog(t, r)
			addFirewallRuleForTest(t, r, denyPort(22))
			if len(r.firewall.Rollbacks) != 0 || !(*guards)[0].closed {
				t.Error("a rollback is pending for a rule that isn't there")
			}
			if got := r.activePage == errorPage; got != (runErr != nil) {
				t.Errorf("activePage = %q with run error %v", r.activePage, runErr)
			}
		})
	}
}

// TestASecondGuardedRuleKeepsTheFirstOnesRollback: each rule stays pending
// on its own, and "keep" decides them one after the other.
func TestASecondGuardedRuleKeepsTheFirstOnesRollback(t *testing.T) {
	overSSH(t, "2222")
	guards := fakeFirewallGuards(t, firewall.GuardArmed, nil)
	r := newFirewallAddRuleTestRoot(t, firewall.BackendUFW)
	attachTestActivityLog(t, r)
	addFirewallRuleForTest(t, r, denyPort(22))
	r.hideOverlay() // Escape only hides the countdown
	second := addFirewallRuleForTest(t, r, denyPort(2222))

	if len(r.firewall.Rollbacks) != 2 || (*guards)[0].closed {
		t.Fatalf("%d pending rollbacks, want both rules'", len(r.firewall.Rollbacks))
	}
	r.keepFirewallRule()
	if !(*guards)[0].kept || (*guards)[1].kept {
		t.Error("keep should have reached the first rule's guard only")
	}
	if got := r.firewall.RollbackText.GetText(true); r.activePage != firewallRollbackPage || !strings.Contains(got, second) {
		t.Errorf("page %q, text %q; want the overlay to move on to the second rule", r.activePage, got)
	}
	r.keepFirewallRule()
	if !(*guards)[1].kept || r.activePage == firewallRollbackPage {
		t.Error("the second keep should have reached the second guard and closed the overlay")
	}
}

func TestSubmitFirewallAddRuleRefusesTheSameTrafficWhilePending(t *testing.T) {
	overSSH(t, "22")
	fakeFirewallGuards(t, firewall.GuardArmed, nil)
	r := newFirewallAddRuleTestRoot(t, firewall.BackendUFW)
	attachTestActivityLog(t, r)
	addFirewallRuleForTest(t, r, denyPort(22))
	r.hideOverlay()

	r.openFirewallAddRule()
	r.firewall.AddRuleAction, r.firewall.AddRulePortText, r.firewall.AddRuleProtocol = firewall.ActionReject, "22", "tcp"
	r.submitFirewallAddRule()

	if r.activePage != firewallAddRulePage || !strings.Contains(r.firewall.AddRuleStatus.GetText(true), "still waiting") {
		t.Errorf("page %q, status %q; want a refusal in place", r.activePage, r.firewall.AddRuleStatus.GetText(true))
	}
}

// TestFirewallRollbackOutcomes pins that every way a guard can end is
// reported, and only a guard's own word counts.
func TestFirewallRollbackOutcomes(t *testing.T) {
	overSSH(t, "22")
	for _, c := range []struct {
		status    firewall.GuardStatus
		wantLog   string
		wantLevel notify.Level
		wantNote  bool
		wantError bool
	}{
		{firewall.GuardKept, "kept", 0, false, false},
		{firewall.GuardReverted, "reverted", notify.LevelInfo, true, true},
		{firewall.GuardGone, "already removed", notify.LevelInfo, true, false},
		{firewall.GuardFailed, "failed", notify.LevelError, true, true},
		{firewall.GuardNone, "failed", notify.LevelError, true, true}, // vanished without a word
	} {
		t.Run(string(c.status), func(t *testing.T) {
			guards := fakeFirewallGuards(t, firewall.GuardArmed, nil)
			r := newFirewallAddRuleTestRoot(t, firewall.BackendUFW)
			readLog := attachTestActivityLog(t, r)
			readNotify := attachTestNotify(t, r)
			command := addFirewallRuleForTest(t, r, denyPort(22))

			r.pollFirewallRollbacks()
			if len(r.firewall.Rollbacks) != 1 {
				t.Fatal("a still armed guard was given up on")
			}
			(*guards)[0].status = c.status
			r.pollFirewallRollbacks()

			if len(r.firewall.Rollbacks) != 0 || r.firewall.RollbackCancel != nil || !(*guards)[0].closed {
				t.Error("the finished rollback is still pending")
			}
			if got := readLog(); !strings.Contains(got, c.wantLog) || !strings.Contains(got, command) {
				t.Errorf("log = %q, want %q and the command", got, c.wantLog)
			}
			notes := readNotify()
			if (len(notes) == 1) != c.wantNote || (c.wantNote && notes[0].Level != c.wantLevel) {
				t.Errorf("notifications = %+v", notes)
			}
			wantPage := firewallPage
			if c.wantError {
				wantPage = errorPage
			}
			if r.activePage != wantPage {
				t.Errorf("activePage = %q, want %q", r.activePage, wantPage)
			}
		})
	}
}

func TestFirewallRollbackThatNeverReportsIsAFailure(t *testing.T) {
	overSSH(t, "22")
	fakeFirewallGuards(t, firewall.GuardArmed, nil)
	r := newFirewallAddRuleTestRoot(t, firewall.BackendUFW)
	readLog := attachTestActivityLog(t, r)
	addFirewallRuleForTest(t, r, denyPort(22))
	r.firewall.Rollbacks[0].Deadline = time.Now().Add(-firewallRollbackGrace - time.Second)
	r.pollFirewallRollbacks()
	if got := readLog(); !strings.Contains(got, "failed") {
		t.Errorf("log = %q, want the silent revert reported as failed", got)
	}
}

// TestOpenFirewallAddRuleWithoutReadableRules: ufw being active is known
// even without root, and sudo is all that adding a rule needs.
func TestOpenFirewallAddRuleWithoutReadableRules(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	isolateFirewallRead(t, firewall.Snapshot{Backend: firewall.BackendUFW}, errors.New("needs root"))
	r.openFirewall()
	r.openFirewallAddRule()
	if r.activePage != firewallAddRulePage {
		t.Errorf("activePage = %q, want the form", r.activePage)
	}

	isolateFirewallRead(t, firewall.Snapshot{}, errors.New("needs root"))
	r.openFirewall()
	r.openFirewallAddRule()
	if got := strings.Join(strings.Fields(r.errorView.GetText(true)), " "); r.activePage != errorPage || !strings.Contains(got, "needs root") {
		t.Errorf("page %q, error %q; want the real reason, not \"no backend\"", r.activePage, got)
	}
}
