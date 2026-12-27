package firewall

import (
	"cmp"
	"fmt"
	"regexp"
	"strings"
)

// UFWActive reports whether output (the text `ufw status` printed)
// starts with an active status line — UFW itself prints "Status:
// active" or "Status: inactive", the one line DetectBackend actually
// needs.
func UFWActive(output string) bool {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		return strings.EqualFold(line, "Status: active")
	}
	return false
}

// ufwRuleLine takes one of ufw status verbose's own table rows apart into
// To, Action, Direction, and From. Anchored on the action word rather than
// on the columns' own padding: ufw pads "To" to 26 characters but never
// cuts it, so a longer one (an IPv6 address with a port, say) is followed
// by a single space.
var ufwRuleLine = regexp.MustCompile(`^(.+?)\s+(ALLOW|DENY|REJECT|LIMIT)(?:\s+(IN|OUT|FWD))?\s+(\S.*)$`)

// ufwLineSuffix is what ufw appends after "From": a "(log)"/"(log-all)"
// marker, and the rule's own "# comment".
var ufwLineSuffix = regexp.MustCompile(`(\s+\(log(-all)?\))?(\s+#\s.*)?$`)

// ParseUFWStatusVerbose parses `ufw status verbose`'s own table into
// Rules. Only the "To / Action / From" rule table is used — the
// Status/Logging/Default/New-profiles header lines above it are
// skipped by looking for the table's own "--  ------  ----" separator
// row first, the one fixed anchor every real ufw version prints
// regardless of locale or how many rules follow.
//
// "FWD" rows (ufw route) are left out for the same reason
// ParseIPTablesSave leaves out the FORWARD chain. A row that can't be
// understood is still returned, marked Partial, rather than costing the
// user the sight of every other rule.
func ParseUFWStatusVerbose(output string) []Rule {
	separator := ufwSeparator.FindStringIndex(output)
	if separator == nil {
		return nil // inactive, or no rules configured at all — not an error
	}

	var rules []Rule
	order := 1
	for _, line := range strings.Split(output[separator[1]:], "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		for _, rule := range parseUFWRuleLine(line) {
			rule.Backend = BackendUFW
			rule.Order = order
			rule.Raw = line
			order++
			rules = append(rules, rule)
		}
	}
	return rules
}

var ufwSeparator = regexp.MustCompile(`(?m)^-+\s+-+\s+-+[ \t]*$`)

// stripV6Suffix removes ufw's own trailing " (v6)" marker — printed on
// both the To and From columns of the IPv6 twin ufw shows right
// alongside every plain rule whenever IPv6 support is enabled (its own
// default). Both twins match real traffic independently; showing the
// v6 one as an ordinary row of its own (rather than dropping it) is the
// accurate answer, "seen once per address family, same as ufw itself
// already prints it" — this just stops that marker leaking into a port
// number or CIDR this package would otherwise fail to parse (see
// Rule.Family for where the information itself ends up).
func stripV6Suffix(s string) string {
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "(v6)"))
}

// parseUFWRuleLine reads one table row and returns one Rule per port in "To" — ufw status verbose groups
// several ports sharing one rule into a single comma-separated line
// ("80,443/tcp"), which this expands back into one row per port so
// each one lines up with its own PortLabel/service name. "To" also
// carries an "on <iface>" suffix for a rule scoped to one NIC; "Action"
// is "ALLOW"/"DENY"/"REJECT"/"LIMIT" optionally followed by "IN"/"OUT"
// (ufw omits the direction word for its own default "IN" rules); "From"
// is the source address/CIDR, "Anywhere" for no restriction. Returns nil
// for a "FWD" row.
func parseUFWRuleLine(line string) []Rule {
	unknown := []Rule{{Action: ActionOther, Partial: true}}
	m := ufwRuleLine.FindStringSubmatch(strings.TrimSpace(ufwLineSuffix.ReplaceAllString(line, "")))
	if m == nil {
		return unknown
	}

	var base Rule
	switch m[2] {
	case "ALLOW":
		base.Action = ActionAllow
	case "DENY":
		base.Action = ActionDeny
	case "REJECT":
		base.Action = ActionReject
	case "LIMIT":
		// LIMIT rate-limits rather than outright blocking, but still lets
		// matching traffic through — closer to an allow than a deny for
		// "does this get in" purposes, until this screen grows a fourth,
		// LIMIT-specific action of its own.
		base.Action = ActionAllow
	}
	switch m[3] {
	case "FWD":
		return nil
	case "OUT":
		base.Direction = DirectionOut
	}

	to, toOK := parseUFWSide(m[1])
	from, fromOK := parseUFWSide(m[4])
	base.Destination, base.Source = to.addr, from.addr
	base.Protocol = cmp.Or(to.proto, from.proto)
	// ufw names the interface on this host's own side of the rule: next to
	// "To" for incoming, next to "From" for outgoing.
	base.Interface = to.iface
	if base.Direction == DirectionOut {
		base.Interface = from.iface
	}
	base.Family = familyIPv4
	if to.v6 || from.v6 {
		base.Family = familyIPv6
	}
	// A source port has no field of its own in Rule.
	base.Partial = !toOK || !fromOK || len(from.ports) > 0
	return perPortRange(base, to.ports)
}

// ufwSide is one side ("To" or "From") of a ufw rule, taken apart.
type ufwSide struct {
	addr, proto, iface string
	ports              []portRange
	v6                 bool
}

var (
	ufwOnInterface = regexp.MustCompile(` on (\S+)$`)
	ufwAppName     = regexp.MustCompile(` \(.+\)$`)
	ufwProtocol    = regexp.MustCompile(`/([a-z][a-z0-9]*)$`)
)

// parseUFWSide reads "[address] [ports][/proto] [(App)] [(v6)] [on iface]",
// the shape ufw prints both columns in — "Anywhere" standing in for a side
// with neither address nor port. ok is false for anything else.
func parseUFWSide(s string) (side ufwSide, ok bool) {
	s = strings.TrimSpace(s)
	if m := ufwOnInterface.FindStringSubmatch(s); m != nil {
		side.iface = m[1]
		s = strings.TrimSuffix(s, m[0])
	}
	side.v6 = strings.Contains(s, "(v6)")
	s = stripV6Suffix(s)
	// The application profile a port came from, "22/tcp (OpenSSH)": the
	// port right before it already says everything that matters here.
	s = ufwAppName.ReplaceAllString(s, "")

	fields := strings.Fields(s)
	if len(fields) == 0 || len(fields) > 2 {
		return side, false
	}
	last := fields[len(fields)-1]
	if ports, proto, isPorts := parsePortList(last); isPorts {
		side.ports, side.proto = ports, proto
		fields = fields[:len(fields)-1]
	} else if m := ufwProtocol.FindStringSubmatch(last); m != nil {
		side.proto = m[1]
		fields[len(fields)-1] = strings.TrimSuffix(last, m[0])
	}
	switch {
	case len(fields) == 0 || (len(fields) == 1 && strings.EqualFold(fields[0], "Anywhere")):
		return side, true
	case len(fields) > 1:
		return side, false
	}
	if _, err := toIPNet(fields[0]); err != nil {
		return side, false
	}
	side.addr = fields[0]
	side.v6 = side.v6 || addrFamily(side.addr) == familyIPv6
	return side, true
}

// parsePortList reads a comma-separated list of ports and "from:to"
// ranges, optionally followed by "/proto" ("80,443/tcp", "6000:6063/tcp"),
// reporting ok=false for anything that doesn't fit that shape at all (an
// address, most commonly).
func parsePortList(s string) (ports []portRange, proto string, ok bool) {
	numeric, proto, _ := strings.Cut(s, "/")
	for _, p := range strings.Split(numeric, ",") {
		from, to, err := parseIPTablesPortSpec(p)
		if err != nil {
			return nil, "", false
		}
		ports = append(ports, portRange{from, to})
	}
	return ports, proto, true
}

// ufwActionWord renders spec.Action the way a real ufw command line
// expects it — the same three words ParseUFWStatusVerbose already
// reads back (see parseUFWRuleLine's own switch), so a rule this
// package adds and one it merely reports can never disagree on
// vocabulary.
func ufwActionWord(a Action) string {
	switch a {
	case ActionDeny:
		return "deny"
	case ActionReject:
		return "reject"
	default:
		return "allow"
	}
}

// UFWAddRuleCommand builds the real `ufw` command line that would add
// spec as a new rule — see NewRuleSpec's own doc comment for what it
// describes, and this package's own doc comment for why a real
// external command, never a netlink/rule-file reimplementation. Port,
// if any, always attaches to "to" (the destination side): the same
// convention ParseUFWStatusVerbose's own read side already assumes (a
// port only ever comes from `ufw status verbose`'s "To" column — see
// parseUFWRuleLine), which keeps the two directions symmetric rather
// than inventing a second, from-side notation this package would then
// also have to parse back.
func UFWAddRuleCommand(spec NewRuleSpec) (string, error) {
	if err := spec.Validate(); err != nil {
		return "", err
	}
	if spec.PortFrom != spec.PortTo && spec.Protocol == "" {
		return "", fmt.Errorf("ufw: a port range requires an explicit protocol (tcp or udp)")
	}
	var b strings.Builder
	b.WriteString("ufw ")
	b.WriteString(ufwActionWord(spec.Action))
	if spec.Direction == DirectionOut {
		b.WriteString(" out")
	} else {
		b.WriteString(" in")
	}
	if spec.Interface != "" {
		fmt.Fprintf(&b, " on %s", spec.Interface)
	}
	from := spec.Source
	if from == "" {
		from = "any"
	}
	fmt.Fprintf(&b, " from %s", from)
	to := spec.Destination
	if to == "" {
		to = "any"
	}
	fmt.Fprintf(&b, " to %s", to)
	if !spec.HasAnyPort() {
		fmt.Fprintf(&b, " port %s", portRangeArg(spec.PortFrom, spec.PortTo, ":"))
	}
	if spec.Protocol != "" {
		fmt.Fprintf(&b, " proto %s", spec.Protocol)
	}
	return b.String(), nil
}

// UFWDeleteRuleCommand builds the exact command that reverses
// UFWAddRuleCommand's own — ufw's real "delete" verb takes the very
// same rule specification back, prefixed right after "ufw " (`man ufw`:
// "ufw delete RULE"), so there is no separate rule syntax to build or
// keep in sync here. This is the rollback feature_ideas.txt's own
// "Selbstaussperr-Schutz" calls once a rule it just applied turns out
// to have cut off the very session that applied it.
func UFWDeleteRuleCommand(spec NewRuleSpec) (string, error) {
	add, err := UFWAddRuleCommand(spec)
	if err != nil {
		return "", err
	}
	return strings.Replace(add, "ufw ", "ufw delete ", 1), nil
}
