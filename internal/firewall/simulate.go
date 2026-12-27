package firewall

import "slices"

// Simulate is feature_ideas.txt's own "Test-/Simulationsfunktion" (0b,
// Stufe 3): for a hypothetical request described by spec, finds which
// rule — if any — actually decides it. spec is exactly the same
// NewRuleSpec shape the "Add rule" form already fills in (see
// addrule.go); its own Action field is meaningless here and ignored — a
// hypothetical request has no action of its own, only the rule that
// ends up deciding it does.
//
// This never re-derives its own matching rules: a request is compared to
// every actual rule via relate, the exact same relation AnnotateShadows
// already uses to detect one rule making another unreachable, rather than
// a second, parallel notion of "matches" that could quietly drift from
// it. First match wins, the same left-to-right evaluation order every
// real backend gives its own rule list.
//
// The request is a *new* connection over IPv4, unless spec.Source or
// spec.Destination is an IPv6 address: the near-universal "accept
// established connections" rule therefore never decides it.
func Simulate(rules []Rule, spec NewRuleSpec) Verdict {
	query := Rule{
		Direction:   spec.Direction,
		Protocol:    spec.Protocol,
		PortFrom:    spec.PortFrom,
		PortTo:      spec.PortTo,
		Source:      spec.Source,
		Destination: spec.Destination,
		Interface:   spec.Interface,
		Family:      familyIPv4,
		State:       "new",
	}
	if addrFamily(spec.Source) == familyIPv6 || addrFamily(spec.Destination) == familyIPv6 {
		query.Family = familyIPv6
	}

	ordered := slices.Clone(rules)
	slices.SortStableFunc(ordered, func(a, b Rule) int { return a.Order - b.Order })

	var v Verdict
	for _, r := range ordered {
		if r.Direction != query.Direction || r.Action == ActionLog {
			continue
		}
		switch relate(r, query) {
		case matchNever:
			continue
		case matchAlways:
			if !r.Partial && decides(r) {
				v.Rule, v.Found = r, true
				return v
			}
		}
		v.Maybe = append(v.Maybe, r)
	}
	return v
}

// Verdict is Simulate's own answer.
type Verdict struct {
	// Rule is the first rule certain to match the whole request. Only
	// meaningful if Found; otherwise the backend's own implicit default
	// policy would decide, which this package has no way to read back for
	// every backend (ReadSnapshot never captures one), so it's left
	// unstated here rather than guessed.
	Rule  Rule
	Found bool
	// Maybe holds the rules evaluated before Rule that might decide the
	// request first: they match only part of it, or have a condition this
	// package doesn't understand. Non-empty means the answer is "it
	// depends", never a plain yes or no.
	Maybe []Rule
}
