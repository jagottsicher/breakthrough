package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/firewall"
)

// isolateFirewallRead swaps readFirewallSnapshot/loadFirewallServices for
// the duration of one test, restoring the originals via t.Cleanup — the
// same "swap the package-level var, restore in Cleanup" idiom used
// throughout this package and internal/firewall's own detect_test.go, so
// these tests never touch a real system's actual firewall state.
func isolateFirewallRead(t *testing.T, snapshot firewall.Snapshot, err error) {
	t.Helper()
	origSnapshot, origServices := readFirewallSnapshot, loadFirewallServices
	t.Cleanup(func() {
		readFirewallSnapshot, loadFirewallServices = origSnapshot, origServices
	})
	readFirewallSnapshot = func() (firewall.Snapshot, error) { return snapshot, err }
	loadFirewallServices = func() firewall.ServiceLookup { return firewall.ServiceLookup{} }
}

// callWithTimeout runs fn in its own goroutine and fails t if it doesn't
// return within timeout, rather than letting a real regression (see
// TestFirewallReloadIntoAnErrorNeverHangsOnDown) hang the whole test
// binary instead of failing cleanly.
func callWithTimeout(t *testing.T, timeout time.Duration, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		fn()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		t.Fatal("timed out — likely an infinite loop, not just a slow call")
	}
}

// TestOpenFirewallShowsThePage pins openFirewall's own basic contract.
func TestOpenFirewallShowsThePage(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	isolateFirewallRead(t, firewall.Snapshot{Backend: firewall.BackendNone}, nil)

	r.openFirewall()

	if r.activePage != firewallPage {
		t.Fatalf("activePage = %q, want the Firewall screen", r.activePage)
	}
}

// TestCaptureFirewallKeyEscapeClosesTheScreen mirrors the Mounts screen's
// own equivalent test.
func TestCaptureFirewallKeyEscapeClosesTheScreen(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	isolateFirewallRead(t, firewall.Snapshot{Backend: firewall.BackendNone}, nil)
	r.openFirewall()

	if got := r.captureFirewallKey(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)); got != nil {
		t.Error("captureFirewallKey should consume Escape")
	}
	if r.activePage == firewallPage {
		t.Error("Escape should have closed the Firewall screen")
	}
}

// TestGCReachesAIConsigliereFromFirewall pins a real, reported gap:
// unlike Log Audit/Git Breach, the Firewall screen's own key capture
// never called startConsigliereChord at all, so "gC" — and therefore
// the Firewall ruleset context this screen's own consigliere snapshot
// now carries — was completely unreachable from here.
func TestGCReachesAIConsigliereFromFirewall(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	isolateFirewallRead(t, firewall.Snapshot{Backend: firewall.BackendNone}, nil)
	r.openFirewall()

	if got := r.captureFirewallKey(tcell.NewEventKey(tcell.KeyRune, 'g', tcell.ModNone)); got != nil {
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

// TestFirewallHintArrowButtonClickMovesTheSelection pins the user's own
// explicit further request that even a grouped arrow key ("↑"/"↓" both
// under "move") be its own real, independently clickable button — a
// click on "↓" must actually move the table's own selection down, the
// same as pressing the real key already does, not just look colored.
func TestFirewallHintArrowButtonClickMovesTheSelection(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	isolateFirewallRead(t, firewall.Snapshot{
		Backend: firewall.BackendUFW,
		Rules: []firewall.Rule{
			{Order: 1, Direction: firewall.DirectionIn, Action: firewall.ActionAllow},
			{Order: 2, Direction: firewall.DirectionIn, Action: firewall.ActionDeny},
		},
	}, nil)
	r.openFirewall()
	r.firewall.Table.Select(2, 0) // the first rule row — row 1 is the "Incoming" section label

	// firewallHintEntries: {"↑","↓"} group, then r, a, t, Esc — spans[0]
	// is "↑", spans[1] is "↓".
	downSpan := r.firewall.HintSpans[1]
	clickListHint(t, r, r.firewall.Hint, &r.firewall.HintSpans, downSpan.startCol)

	if row, _ := r.firewall.Table.GetSelection(); row != 3 {
		t.Errorf("selected row = %d after clicking ↓, want 3 (one row down)", row)
	}

	upSpan := r.firewall.HintSpans[0]
	clickListHint(t, r, r.firewall.Hint, &r.firewall.HintSpans, upSpan.startCol)

	if row, _ := r.firewall.Table.GetSelection(); row != 2 {
		t.Errorf("selected row = %d after clicking ↑, want 2 (back up one row)", row)
	}
}

// TestCaptureFirewallKeyRRefreshesWithoutClosing pins that "r" is
// consumed and re-reads the firewall snapshot (via reloadFirewall)
// without closing the screen.
func TestCaptureFirewallKeyRRefreshesWithoutClosing(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	isolateFirewallRead(t, firewall.Snapshot{Backend: firewall.BackendNone}, nil)
	r.openFirewall()

	if got := r.captureFirewallKey(tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModNone)); got != nil {
		t.Error("captureFirewallKey should consume \"r\"")
	}
	if r.activePage != firewallPage {
		t.Error("\"r\" should refresh in place, not close the screen")
	}
}

// TestRenderFirewallShowsTheErrorInPlaceOfRows pins that a failed read is
// reported on screen rather than leaving the table looking like an
// empty, still-successful read.
func TestRenderFirewallShowsTheErrorInPlaceOfRows(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.firewall.Err = errors.New("nft: command not found")
	r.firewall.Snapshot = firewall.Snapshot{}

	r.renderFirewall()

	got := strings.TrimSpace(r.firewall.Table.GetCell(1, firewallColOrder).Text)
	if !strings.Contains(got, "not found") {
		t.Errorf("row 1 = %q, want it to show the read error", got)
	}
}

// TestRenderFirewallShowsNoBackendMessage pins that having no supported
// backend active at all is reported explicitly rather than looking like
// an ordinary, empty "no rules" read.
func TestRenderFirewallShowsNoBackendMessage(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.firewall.Err = nil
	r.firewall.Snapshot = firewall.Snapshot{Backend: firewall.BackendNone}

	r.renderFirewall()

	got := strings.TrimSpace(r.firewall.Table.GetCell(1, firewallColOrder).Text)
	if !strings.Contains(got, "No supported firewall backend") {
		t.Errorf("row 1 = %q, want the no-backend message", got)
	}
}

// TestFirewallReloadIntoAnErrorNeverHangsOnDown pins a real, reported
// freeze: with the cursor left on a row number that no longer exists
// once a reload shrinks the table down to a single unselectable error
// row, pressing Down used to send tview's own Table.InputHandler into
// an infinite loop hunting for a selectable cell that was never going
// to appear (verified directly against tview v0.42.0's own table.go) —
// see renderFirewall's own doc comment on its early returns for the fix
// (Select-ing the error row's own, in-range row number, even though
// it's not itself selectable).
func TestFirewallReloadIntoAnErrorNeverHangsOnDown(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	isolateFirewallRead(t, firewall.Snapshot{}, errors.New("permission denied"))
	r.openFirewall()
	r.firewall.Table.Select(15, 0) // simulate a stale cursor from a much longer previous list

	r.reloadFirewall() // still errors — re-renders down to just 2 rows

	callWithTimeout(t, 2*time.Second, func() {
		r.firewall.Table.InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone), func(tview.Primitive) {})
	})
}

// TestFirewallErrorScreenNeverHangsOnDownAfterARealDraw pins the actual
// mechanism behind TestFirewallReloadIntoAnErrorNeverHangsOnDown's own
// bug, on a table that was never large in the first place: tview's own
// Table, drawn at least once while rowsSelectable is true and nothing on
// screen is selectable, silently leaves its own cursor row one past the
// last real row — no prior big list or stale Select() required at
// all, just one ordinary redraw between opening the screen and the very
// first arrow key (exactly what a real terminal session always does).
// The fix is SetSelectable(false, false) while a placeholder is showing
// (see renderFirewall's own doc comment) — Select(1, 0) alone, without
// that, still leaves this exact path open.
func TestFirewallErrorScreenNeverHangsOnDownAfterARealDraw(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	isolateFirewallRead(t, firewall.Snapshot{}, errors.New("permission denied"))
	r.openFirewall()

	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen.Init: %v", err)
	}
	defer screen.Fini()
	screen.SetSize(100, 40)
	r.firewall.Table.SetRect(0, 0, 100, 40)
	r.firewall.Table.Draw(screen) // the real app's own ordinary redraw

	callWithTimeout(t, 2*time.Second, func() {
		r.firewall.Table.InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone), func(tview.Primitive) {})
	})
}

// TestRenderFirewallColorsAllowAndDenyRowsApart pins the one piece of
// this whole screen a quick scan depends on most: an ALLOW rule and a
// DENY/REJECT rule need to look visually distinct from each other.
func TestRenderFirewallColorsAllowAndDenyRowsApart(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.firewall.Err = nil
	r.firewall.Snapshot = firewall.Snapshot{
		Backend: firewall.BackendUFW,
		Rules: []firewall.Rule{
			{Order: 1, Direction: firewall.DirectionIn, Action: firewall.ActionAllow, Protocol: "tcp", PortFrom: 22, PortTo: 22},
			{Order: 2, Direction: firewall.DirectionIn, Action: firewall.ActionDeny, Protocol: "tcp", PortFrom: 23, PortTo: 23},
		},
	}

	r.renderFirewall()

	// Row 1 is the "Incoming" section label; the rules start at row 2.
	allowColor := cellTextColor(r.firewall.Table.GetCell(2, firewallColAction))
	denyColor := cellTextColor(r.firewall.Table.GetCell(3, firewallColAction))

	if allowColor != r.theme.EntryExecutable {
		t.Errorf("ALLOW row's own action color = %v, want EntryExecutable %v", allowColor, r.theme.EntryExecutable)
	}
	if denyColor != r.theme.CriticalText {
		t.Errorf("DENY row's own action color = %v, want CriticalText %v", denyColor, r.theme.CriticalText)
	}
}

// TestRenderFirewallMutesAShadowedRuleAndNotesWhy pins that a rule that
// can never actually fire (see firewall.AnnotateShadows) is shown
// visually distinct from one that does, with a note explaining why.
func TestRenderFirewallMutesAShadowedRuleAndNotesWhy(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.firewall.Err = nil
	r.firewall.Snapshot = firewall.Snapshot{
		Backend: firewall.BackendUFW,
		Rules: []firewall.Rule{
			{Order: 1, Direction: firewall.DirectionIn, Action: firewall.ActionAllow},
			{Order: 2, Direction: firewall.DirectionIn, Action: firewall.ActionDeny, Protocol: "tcp", PortFrom: 22, PortTo: 22,
				ShadowedByOrder: 1, ShadowedByAction: firewall.ActionAllow},
		},
	}

	r.renderFirewall()

	// Row 1 is the "Incoming" section label; the shadowed rule is the
	// second rule, at row 3.
	gotColor := cellTextColor(r.firewall.Table.GetCell(3, firewallColAction))
	if gotColor != r.theme.MutedTextColor {
		t.Errorf("shadowed row's own action color = %v, want MutedTextColor %v", gotColor, r.theme.MutedTextColor)
	}
	note := r.firewall.Table.GetCell(3, firewallColNote).Text
	if !strings.Contains(note, "shadowed by #1") {
		t.Errorf("shadowed row's own note = %q, want it to mention \"shadowed by #1\"", note)
	}
}

// TestRenderFirewallSelectsTheFirstRuleRowOnFirstRender pins that the
// cursor never starts on the header row or a section-label row, neither
// of which Enter/click can meaningfully do anything with.
func TestRenderFirewallSelectsTheFirstRuleRowOnFirstRender(t *testing.T) {
	r, err := NewRoot(tview.NewApplication(), fixtureDir(t))
	if err != nil {
		t.Fatalf("NewRoot: %v", err)
	}
	r.firewall.Err = nil
	r.firewall.Snapshot = firewall.Snapshot{
		Backend: firewall.BackendUFW,
		Rules: []firewall.Rule{
			{Order: 1, Direction: firewall.DirectionIn, Action: firewall.ActionAllow, Protocol: "tcp", PortFrom: 22, PortTo: 22},
		},
	}

	r.renderFirewall()

	row, _ := r.firewall.Table.GetSelection()
	if row != 2 {
		t.Errorf("selected row = %d, want 2 (the first real rule row, past the row-0 header and row-1 section label)", row)
	}
}

func TestFirewallRuleNoteTellsWhatTheColumnsCannot(t *testing.T) {
	got := firewallRuleNote(firewall.Rule{Family: "ip6", State: "established,related", Partial: true, Raw: "-A INPUT   -m limit"})
	want := "IPv6; only established,related connections; more conditions: -A INPUT -m limit"
	if got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
	if got := firewallRuleNote(firewall.Rule{}); got != "" {
		t.Errorf("note = %q for an ordinary rule, want none", got)
	}
}
