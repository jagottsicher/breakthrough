package firewall

import (
	"net"
	"slices"
	"strings"
)

// AnnotateShadows walks each direction's own rules in evaluation (Order)
// order and marks every rule that comes after another rule which already
// matches every packet the later one would ever see. First match wins — the
// same left-to-right reading UFW/nft/iptables themselves already give their
// own rule list — so once an earlier, broader-or-equal rule exists, a later
// rule can never actually fire, no matter what its own Action says. Returns
// a copy; rules itself is left untouched.
func AnnotateShadows(rules []Rule) []Rule {
	if len(rules) == 0 {
		return nil
	}
	out := make([]Rule, len(rules))
	copy(out, rules)
	for i := range out {
		for j := range out {
			if out[j].Direction != out[i].Direction || out[j].Order >= out[i].Order {
				continue
			}
			if covers(out[j], out[i]) {
				out[i].ShadowedByOrder = out[j].Order
				out[i].ShadowedByAction = out[j].Action
				break
			}
		}
	}
	return out
}

// covers reports whether a matches every packet b could ever match, and
// decides it — the relation AnnotateShadows needs. A partly understood
// rule, or one that decides nothing or can't be followed, covers nothing.
func covers(a, b Rule) bool {
	return !a.Partial && decides(a) && relate(a, b) == matchAlways
}

// decides reports whether a matching packet's fate is settled by r.
func decides(r Rule) bool {
	return r.Action != ActionLog && r.Action != ActionOther
}

// match says how much of the traffic described by one rule (or request)
// another rule applies to.
type match int

const (
	matchNever  match = iota // none of it
	matchMaybe               // some of it, or too little is known to tell
	matchAlways              // all of it
)

// relate compares a's own conditions with everything b describes. A field
// b leaves open can only be fully matched by an a that leaves it open too.
func relate(a, b Rule) match {
	return min(
		relateValue(a.Family, b.Family),
		relateValue(strings.ToLower(a.Protocol), strings.ToLower(b.Protocol)),
		relatePorts(a, b),
		relateAddr(a.Source, b.Source),
		relateAddr(a.Destination, b.Destination),
		relateInterface(a.Interface, b.Interface),
		relateState(a.State, b.State),
	)
}

func relateValue(a, b string) match {
	switch {
	case a == "" || a == b:
		return matchAlways
	case b == "":
		return matchMaybe
	default:
		return matchNever
	}
}

func relatePorts(a, b Rule) match {
	switch {
	case a.HasAnyPort():
		return matchAlways
	case b.HasAnyPort():
		return matchMaybe // a restricts to a port range, b doesn't — b also matches ports outside it
	case a.PortFrom <= b.PortFrom && b.PortTo <= a.PortTo:
		return matchAlways
	case a.PortFrom <= b.PortTo && b.PortFrom <= a.PortTo:
		return matchMaybe
	default:
		return matchNever
	}
}

func relateAddr(a, b string) match {
	switch {
	case a == "" || cidrCovers(a, b):
		return matchAlways
	case b == "" || cidrCovers(b, a):
		return matchMaybe
	}
	_, errA := toIPNet(a)
	_, errB := toIPNet(b)
	if errA != nil || errB != nil {
		return matchMaybe // not an address this package can compare
	}
	return matchNever
}

// relateInterface also honors the trailing wildcard iptables ("eth+") and
// nftables ("eth*") both allow in a rule's own interface name.
func relateInterface(a, b string) match {
	if prefix, ok := strings.CutSuffix(strings.Replace(a, "+", "*", 1), "*"); ok && b != "" && strings.HasPrefix(b, prefix) {
		return matchAlways
	}
	return relateValue(a, b)
}

func relateState(a, b string) match {
	if a == "" || a == b {
		return matchAlways
	}
	if b == "" {
		return matchMaybe
	}
	states := strings.Split(a, ",")
	shared, total := 0, 0
	for s := range strings.SplitSeq(b, ",") {
		total++
		if slices.Contains(states, s) {
			shared++
		}
	}
	switch shared {
	case 0:
		return matchNever
	case total:
		return matchAlways
	default:
		return matchMaybe
	}
}

// cidrCovers reports whether every address b (a single IP or a CIDR) itself
// covers is also inside a (a single IP or CIDR). b == "" ("any address") is
// never covered by a's own narrower restriction — covers itself only calls
// this once a is already known to restrict the source/destination, so an
// unrestricted b would still match addresses a doesn't.
func cidrCovers(a, b string) bool {
	if b == "" {
		return false
	}
	aNet, err := toIPNet(a)
	if err != nil {
		return false
	}
	bNet, err := toIPNet(b)
	if err != nil {
		return false
	}
	aOnes, aBits := aNet.Mask.Size()
	bOnes, bBits := bNet.Mask.Size()
	if aBits != bBits || aOnes > bOnes {
		return false
	}
	return aNet.Contains(bNet.IP)
}

// toIPNet reads either a bare IP address (treated as a /32 or /128 — that
// exact single host) or a CIDR into a net.IPNet.
func toIPNet(s string) (*net.IPNet, error) {
	if !strings.Contains(s, "/") {
		ip := net.ParseIP(s)
		if ip == nil {
			return nil, &net.ParseError{Type: "IP address", Text: s}
		}
		bits := 32
		if ip.To4() == nil {
			bits = 128
		}
		return &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)}, nil
	}
	_, ipnet, err := net.ParseCIDR(s)
	return ipnet, err
}
