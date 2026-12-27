package firewall

import (
	"slices"
	"testing"
)

func TestSimulateFindsTheFirstMatchingRuleByOrder(t *testing.T) {
	rules := []Rule{
		{Order: 1, Direction: DirectionIn, Action: ActionAllow, Protocol: "tcp", PortFrom: 22, PortTo: 22},
		{Order: 2, Direction: DirectionIn, Action: ActionDeny},
	}
	spec := NewRuleSpec{Direction: DirectionIn, Protocol: "tcp", PortFrom: 22, PortTo: 22}

	got, ok := firstMatch(rules, spec)
	if !ok {
		t.Fatal("Simulate should have matched a rule")
	}
	if got.Order != 1 || got.Action != ActionAllow {
		t.Errorf("got rule #%d (%v), want #1 (ALLOW)", got.Order, got.Action)
	}
}

func TestSimulateSkipsAnEarlierRuleThatDoesNotMatch(t *testing.T) {
	rules := []Rule{
		{Order: 1, Direction: DirectionIn, Action: ActionAllow, Protocol: "tcp", PortFrom: 80, PortTo: 80},
		{Order: 2, Direction: DirectionIn, Action: ActionDeny, Protocol: "tcp", PortFrom: 22, PortTo: 22},
	}
	spec := NewRuleSpec{Direction: DirectionIn, Protocol: "tcp", PortFrom: 22, PortTo: 22}

	got, ok := firstMatch(rules, spec)
	if !ok {
		t.Fatal("Simulate should have matched rule #2")
	}
	if got.Order != 2 {
		t.Errorf("got rule #%d, want #2 (the only one that actually restricts port 22)", got.Order)
	}
}

func TestSimulateReturnsNotOkWhenNoRuleMatches(t *testing.T) {
	rules := []Rule{
		{Order: 1, Direction: DirectionIn, Action: ActionAllow, Protocol: "tcp", PortFrom: 80, PortTo: 80},
	}
	spec := NewRuleSpec{Direction: DirectionIn, Protocol: "tcp", PortFrom: 22, PortTo: 22}

	_, ok := firstMatch(rules, spec)
	if ok {
		t.Error("Simulate should report no match — no rule restricts port 22")
	}
}

func TestSimulateIgnoresTheOppositeDirection(t *testing.T) {
	rules := []Rule{
		{Order: 1, Direction: DirectionOut, Action: ActionAllow},
	}
	spec := NewRuleSpec{Direction: DirectionIn, Protocol: "tcp", PortFrom: 22, PortTo: 22}

	_, ok := firstMatch(rules, spec)
	if ok {
		t.Error("an OUT rule must never decide an IN request")
	}
}

func TestSimulateAnUnrestrictedRuleMatchesAnyRequest(t *testing.T) {
	rules := []Rule{
		{Order: 1, Direction: DirectionIn, Action: ActionDeny}, // any/any/any
	}
	spec := NewRuleSpec{Direction: DirectionIn, Protocol: "udp", PortFrom: 6000, PortTo: 6000, Source: "203.0.113.5"}

	got, ok := firstMatch(rules, spec)
	if !ok || got.Order != 1 {
		t.Errorf("Simulate = (%v, %v), want the catch-all rule #1", got, ok)
	}
}

func TestSimulateMatchesByCIDRSource(t *testing.T) {
	rules := []Rule{
		{Order: 1, Direction: DirectionIn, Action: ActionAllow, Source: "10.0.0.0/8"},
		{Order: 2, Direction: DirectionIn, Action: ActionDeny},
	}

	insideSubnet := NewRuleSpec{Direction: DirectionIn, Source: "10.1.2.3"}
	got, ok := firstMatch(rules, insideSubnet)
	if !ok || got.Order != 1 {
		t.Errorf("a source inside 10.0.0.0/8 should match rule #1, got (%v, %v)", got, ok)
	}

	outsideSubnet := NewRuleSpec{Direction: DirectionIn, Source: "203.0.113.5"}
	got, ok = firstMatch(rules, outsideSubnet)
	if !ok || got.Order != 2 {
		t.Errorf("a source outside 10.0.0.0/8 should fall through to rule #2, got (%v, %v)", got, ok)
	}
}

func TestSimulateAnUnspecifiedSourceOnlyMatchesUnrestrictedRules(t *testing.T) {
	rules := []Rule{
		{Order: 1, Direction: DirectionIn, Action: ActionAllow, Source: "10.0.0.0/8"},
		{Order: 2, Direction: DirectionIn, Action: ActionDeny},
	}
	// A blank Source means "could come from anywhere" — that can never be
	// said to be fully covered by a rule restricted to one subnet, since
	// the hypothetical traffic might come from outside it.
	spec := NewRuleSpec{Direction: DirectionIn}

	got, ok := firstMatch(rules, spec)
	if !ok || got.Order != 2 {
		t.Errorf("an unspecified source should skip the subnet-restricted rule and land on #2, got (%v, %v)", got, ok)
	}
}

func TestSimulateHonorsProtocolMismatch(t *testing.T) {
	rules := []Rule{
		{Order: 1, Direction: DirectionIn, Action: ActionDeny, Protocol: "udp"},
	}
	spec := NewRuleSpec{Direction: DirectionIn, Protocol: "tcp", PortFrom: 22, PortTo: 22}

	_, ok := firstMatch(rules, spec)
	if ok {
		t.Error("a udp-only rule must never decide a tcp request")
	}
}

func TestSimulateIgnoresSpecOwnAction(t *testing.T) {
	rules := []Rule{
		{Order: 1, Direction: DirectionIn, Action: ActionDeny, Protocol: "tcp", PortFrom: 22, PortTo: 22},
	}
	// spec.Action is meaningless for a hypothetical request — Simulate
	// must not use it to filter, only Direction/Protocol/Port/Source/
	// Destination/Interface.
	spec := NewRuleSpec{Direction: DirectionIn, Action: ActionAllow, Protocol: "tcp", PortFrom: 22, PortTo: 22}

	got, ok := firstMatch(rules, spec)
	if !ok || got.Action != ActionDeny {
		t.Errorf("Simulate should report the real rule's own DENY, not be swayed by spec's own Action, got (%v, %v)", got, ok)
	}
}

// firstMatch reduces a Verdict to the rule certain to match, for the tests
// above that are only about that part.
func firstMatch(rules []Rule, spec NewRuleSpec) (Rule, bool) {
	v := Simulate(rules, spec)
	return v.Rule, v.Found
}

// TestSimulateReportsWhatMightDecideFirst: a rule that matches only part of
// the request, or has a condition nobody evaluated, makes the answer "it
// depends" — never a plain yes or no.
func TestSimulateReportsWhatMightDecideFirst(t *testing.T) {
	rules := []Rule{
		{Order: 1, Action: ActionLog},
		{Order: 2, Action: ActionOther, Partial: true}, // a jump
		{Order: 3, Action: ActionAllow, Source: "10.0.0.0/8"},
		{Order: 4, Action: ActionAllow, Partial: true, Protocol: "udp"},
		{Order: 5, Action: ActionDeny},
		{Order: 6, Action: ActionAllow, Partial: true},
	}
	v := Simulate(rules, denySSH)
	if !v.Found || v.Rule.Order != 5 {
		t.Errorf("Rule = %+v, want #5", v.Rule)
	}
	var maybe []int
	for _, r := range v.Maybe {
		maybe = append(maybe, r.Order)
	}
	if !slices.Equal(maybe, []int{2, 3}) {
		t.Errorf("Maybe = %v, want [2 3]", maybe)
	}
}

func TestSimulateFollowsTheAddressFamily(t *testing.T) {
	rules := []Rule{
		{Order: 1, Action: ActionAllow, Family: "ip"},
		{Order: 2, Action: ActionDeny, Family: "ip6"},
	}
	if v := Simulate(rules, NewRuleSpec{}); v.Rule.Order != 1 {
		t.Errorf("without an address: rule #%d, want the IPv4 one", v.Rule.Order)
	}
	if v := Simulate(rules, NewRuleSpec{Source: "2001:db8::1"}); v.Rule.Order != 2 {
		t.Errorf("from an IPv6 address: rule #%d, want the IPv6 one", v.Rule.Order)
	}
}
