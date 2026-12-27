package firewall

import (
	"encoding/json"
	"fmt"
	"strings"
)

// nftDocument mirrors `nft -j list ruleset`'s own top-level shape: a
// flat list of heterogeneous items — tables, chains, rules, sets, and
// so on — distinguished by which single field is actually present on
// each one. Only "chain" and "rule" are read here; everything else
// (tables themselves, sets, counters as their own top-level objects)
// is silently skipped, the same "not every item is a rule" shape
// ParseUFWStatusVerbose's own header-skipping already has to deal with.
type nftDocument struct {
	Nftables []nftItem `json:"nftables"`
}

type nftItem struct {
	Chain *nftChain    `json:"chain,omitempty"`
	Rule  *nftRuleJSON `json:"rule,omitempty"`
}

// nftChain is only read for its own hook: "input"/"output" mark a base
// chain actually attached to the kernel's own netfilter hooks for
// traffic to/from this host, the nftables equivalent of iptables'
// INPUT/OUTPUT built-in chains (see ParseIPTablesSave's own doc comment
// on why FORWARD and every non-base, jump-only chain are out of this
// screen's scope). Family/Table/Name together identify which chain each
// rule below belongs to, since a rule only ever names its own chain, not
// the chain's hook.
type nftChain struct {
	Family string `json:"family"`
	Table  string `json:"table"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Hook   string `json:"hook"`
}

type nftRuleJSON struct {
	Family string                       `json:"family"`
	Table  string                       `json:"table"`
	Chain  string                       `json:"chain"`
	Expr   []map[string]json.RawMessage `json:"expr"`
}

type nftMatch struct {
	Op    string          `json:"op"`
	Left  nftLeft         `json:"left"`
	Right json.RawMessage `json:"right"`
}

type nftLeft struct {
	Payload *nftPayload `json:"payload,omitempty"`
	Meta    *nftKey     `json:"meta,omitempty"`
	CT      *nftKey     `json:"ct,omitempty"`
}

type nftPayload struct {
	Protocol string `json:"protocol"`
	Field    string `json:"field"`
}

type nftKey struct {
	Key string `json:"key"`
}

// nftChainID is one chain's own identity: two tables of different families
// may share a name ("ip filter" and "ip6 filter" usually do).
type nftChainID struct{ family, table, name string }

// ParseNFTRuleset parses `nft -j list ruleset`'s own JSON output into
// Rules, reading only filter base chains hooked to "input"/"output".
// Whatever this package doesn't recognize in a rule (packet/byte
// counters, rate limits, a match type not covered below) is simply not
// reflected in that Rule's own Source/Destination/Protocol/Port fields
// rather than rejecting the whole rule: anything that could change what
// the rule matches marks it Partial, and Raw always keeps the complete
// expression list, so nothing is ever silently hidden even where this
// parser's own understanding of it is incomplete.
func ParseNFTRuleset(data []byte) ([]Rule, error) {
	var doc nftDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}

	hooks := make(map[nftChainID]Direction)
	for _, item := range doc.Nftables {
		// A nat or mangle-style chain on the same hook rewrites or routes
		// packets; whether they get through is the filter chains' job.
		c := item.Chain
		if c == nil || (c.Type != "" && c.Type != "filter") || !nftInetFamily(c.Family) {
			continue
		}
		var direction Direction
		switch c.Hook {
		case "input":
			direction = DirectionIn
		case "output":
			direction = DirectionOut
		default:
			continue
		}
		hooks[nftChainID{c.Family, c.Table, c.Name}] = direction
	}

	orderIn, orderOut := 1, 1
	var rules []Rule
	for _, item := range doc.Nftables {
		if item.Rule == nil {
			continue
		}
		id := nftChainID{item.Rule.Family, item.Rule.Table, item.Rule.Chain}
		direction, ok := hooks[id]
		if !ok {
			continue
		}

		// Empty for a rule with no verdict (a counter/log-only helper) — nothing to show.
		for _, rule := range parseNFTRule(item.Rule, direction) {
			rule.Chain = item.Rule.Chain
			// "accept" only ends the chain it's in: with several chains on
			// one hook, a packet let through here can still be dropped by
			// the next one.
			if rule.Action == ActionAllow && nftOtherChainSees(hooks, id) {
				rule.Partial = true
			}
			if direction == DirectionIn {
				rule.Order = orderIn
				orderIn++
			} else {
				rule.Order = orderOut
				orderOut++
			}
			rules = append(rules, rule)
		}
	}
	return rules, nil
}

// nftOtherChainSees reports whether another chain on the same hook as id
// gets to see (some of) the same packets.
func nftOtherChainSees(hooks map[nftChainID]Direction, id nftChainID) bool {
	for other, direction := range hooks {
		sameTraffic := other.family == id.family || other.family == "inet" || id.family == "inet"
		if other != id && direction == hooks[id] && sameTraffic {
			return true
		}
	}
	return false
}

// nftInetFamily reports whether a table family sees this host's own IP
// traffic at all ("arp", "bridge", and "netdev" don't).
func nftInetFamily(family string) bool {
	return family == "" || family == "inet" || family == familyIPv4 || family == familyIPv6
}

// parseNFTRule reads one rule's own expr list. Returns nil when nothing in
// it decides anything (accept/drop/reject, or a jump that might) — a rule
// that only counts or logs decides nothing on its own.
func parseNFTRule(rule *nftRuleJSON, direction Direction) []Rule {
	raw, _ := json.Marshal(rule.Expr) // just unmarshaled from JSON, so always valid

	base := Rule{Direction: direction, Backend: BackendNFTables, Raw: string(raw)}
	if rule.Family == familyIPv4 || rule.Family == familyIPv6 {
		base.Family = rule.Family
	}
	var ports []portRange
	haveVerdict := false

	for _, expr := range rule.Expr {
		for kind, value := range expr {
			switch kind {
			case "accept":
				base.Action, haveVerdict = ActionAllow, true
			case "drop":
				base.Action, haveVerdict = ActionDeny, true
			case "reject":
				base.Action, haveVerdict = ActionReject, true
			case "jump", "goto", "return", "queue", "vmap":
				base.Action, haveVerdict = ActionOther, true
				base.Partial = true
			case "counter", "log", "comment":
				// changes nothing about what the rule matches
			case "match":
				var m nftMatch
				if json.Unmarshal(value, &m) != nil || (m.Op != "==" && m.Op != "in") {
					base.Partial = true
					continue
				}
				set, ok := applyNFTMatch(&base, &m)
				if !ok {
					base.Partial = true
				}
				if set != nil {
					ports = set
				}
			default:
				base.Partial = true // a rate limit, a set update, ...
			}
		}
	}
	if !haveVerdict {
		return nil
	}
	return perPortRange(base, ports)
}

// applyNFTMatch reads one "match" expression, filling in whichever of
// base's fields it identifies. Destination ports are reported back rather
// than written straight into base, so the caller can expand an explicit
// {"set": [...]} (nft's own `tcp dport {80, 443}` syntax) into that many
// separate Rules, the same way ParseUFWStatusVerbose expands a
// comma-grouped port list — a genuine contiguous {"range": [from, to]}
// stays one, since Rule.PortLabel already renders a range as one
// "from-to" span. ok is false for a match base has no way to express,
// which leaves base matching more than the real rule does.
func applyNFTMatch(base *Rule, m *nftMatch) (ports []portRange, ok bool) {
	switch {
	case m.Left.Payload != nil:
		switch m.Left.Payload.Field {
		case "dport":
			if p := m.Left.Payload.Protocol; p != "th" { // "th" is any transport protocol
				base.Protocol = p
			}
			return nftPorts(m.Right)
		case "saddr", "daddr":
			if p := m.Left.Payload.Protocol; p == familyIPv4 || p == familyIPv6 {
				base.Family = p
			}
			addr, ok := nftAddrValue(m.Right)
			if m.Left.Payload.Field == "saddr" {
				base.Source = addr
			} else {
				base.Destination = addr
			}
			return nil, ok
		}
	case m.Left.CT != nil && m.Left.CT.Key == "state":
		states, ok := nftStrings(m.Right)
		if ok {
			base.State = normalizeStates(states)
		}
		return nil, ok
	case m.Left.Meta != nil:
		value, isString := nftStringValue(m.Right)
		if !isString {
			return nil, false
		}
		switch key := m.Left.Meta.Key; {
		case key == "l4proto":
			if base.Protocol == "" {
				base.Protocol = value
			}
			return nil, true
		case key == "nfproto" && (value == "ipv4" || value == "ipv6"):
			base.Family = map[string]string{"ipv4": familyIPv4, "ipv6": familyIPv6}[value]
			return nil, true
		case (key == "iifname" || key == "iif") && base.Direction == DirectionIn,
			(key == "oifname" || key == "oif") && base.Direction == DirectionOut:
			base.Interface = value
			return nil, true
		}
	}
	return nil, false
}

// nftStringValue reads a plain string. A reference to a named set
// ("@blocklist") is a string too, but not a value to compare with.
func nftStringValue(right json.RawMessage) (string, bool) {
	var s string
	if err := json.Unmarshal(right, &s); err != nil || strings.HasPrefix(s, "@") {
		return "", false
	}
	return s, true
}

// nftStrings reads one string, a list of them, or a set of them — the
// three shapes nft has used for `ct state established,related`.
func nftStrings(right json.RawMessage) ([]string, bool) {
	if s, ok := nftStringValue(right); ok {
		return []string{s}, true
	}
	var list []string
	if json.Unmarshal(right, &list) == nil {
		return list, len(list) > 0
	}
	var obj struct {
		Set []string `json:"set"`
	}
	if json.Unmarshal(right, &obj) != nil {
		return nil, false
	}
	return obj.Set, len(obj.Set) > 0
}

// nftAddrValue reads a match's right-hand side as either a plain address
// string or nft's own {"prefix": {"addr": ..., "len": ...}} CIDR object.
// A set of addresses is neither, and reports ok=false.
func nftAddrValue(right json.RawMessage) (string, bool) {
	if s, ok := nftStringValue(right); ok {
		return s, true
	}
	var prefix struct {
		Prefix struct {
			Addr string `json:"addr"`
			Len  int    `json:"len"`
		} `json:"prefix"`
	}
	if json.Unmarshal(right, &prefix) != nil || prefix.Prefix.Addr == "" {
		return "", false
	}
	return fmt.Sprintf("%s/%d", prefix.Prefix.Addr, prefix.Prefix.Len), true
}

// nftPorts reads a dport match's right-hand side: a single port, a
// {"range": [from, to]}, or a {"set": [...]} of either.
func nftPorts(right json.RawMessage) (ports []portRange, ok bool) {
	var port int
	if json.Unmarshal(right, &port) == nil {
		return []portRange{{port, port}}, true
	}
	var obj struct {
		Range []int             `json:"range"`
		Set   []json.RawMessage `json:"set"`
	}
	if json.Unmarshal(right, &obj) != nil {
		return nil, false
	}
	if len(obj.Range) == 2 {
		return []portRange{{obj.Range[0], obj.Range[1]}}, true
	}
	for _, element := range obj.Set {
		p, ok := nftPorts(element)
		if !ok {
			return nil, false
		}
		ports = append(ports, p...)
	}
	return ports, len(ports) > 0
}

// NFTAddRuleCommand always refuses — unlike ufw's own implicit default
// or iptables' conventional INPUT/OUTPUT chains, a real nftables
// ruleset's table and chain names are entirely up to whoever set it
// up, with no convention this package could safely guess at without a
// real risk of adding a rule to a chain packets never actually
// traverse — which would look like it worked while quietly doing
// nothing. Reported plainly rather than attempted, the same "explain
// rather than guess wrong" principle checkTools already follows for a
// missing archive tool elsewhere in this app.
func NFTAddRuleCommand(NewRuleSpec) (string, error) {
	return "", fmt.Errorf("nftables: adding rules through this screen isn't supported yet — its own table/chain layout varies per host with no safe default to guess; use \"nft\" by hand, or switch this host to ufw or iptables for the rule builder")
}
