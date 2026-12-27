package firewall

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestUFWActive(t *testing.T) {
	if !UFWActive("Status: active\n\nTo  Action  From\n") {
		t.Error("Status: active should report active")
	}
	if UFWActive("Status: inactive\n") {
		t.Error("Status: inactive should not report active")
	}
	if UFWActive("") {
		t.Error("empty output should not report active")
	}
}

// realUFWStatusVerbose is confirmed against real `ufw status verbose`
// output: a header block (Status/Logging/Default/New profiles), then a
// blank line, then the "To / Action / From" table with its own
// "--  ------  ----" separator row, IPv6 twins marked "(v6)", a
// comma-grouped multi-port rule, and an interface-scoped rule.
const realUFWStatusVerbose = `Status: active
Logging: on (low)
Default: deny (incoming), allow (outgoing), disabled (routed)
New profiles: skip

To                         Action      From
--                         ------      ----
22/tcp                     ALLOW IN    Anywhere
22/tcp (v6)                ALLOW IN    Anywhere (v6)
80,443/tcp                 ALLOW IN    Anywhere
192.168.1.0/24             DENY IN     Anywhere
Anywhere on eth0           ALLOW IN    203.0.113.5
Anywhere                   ALLOW OUT   Anywhere
`

func TestParseUFWStatusVerbose(t *testing.T) {
	rules := ParseUFWStatusVerbose(realUFWStatusVerbose)
	// 1 (22/tcp) + 1 (22/tcp v6) + 2 (80,443/tcp) + 1 (192.168.1.0/24 deny)
	// + 1 (eth0-scoped) + 1 (outbound any) = 7
	if len(rules) != 7 {
		t.Fatalf("got %d rules, want 7: %+v", len(rules), rules)
	}

	ssh := rules[0]
	if ssh.PortFrom != 22 || ssh.PortTo != 22 || ssh.Protocol != "tcp" {
		t.Errorf("rule[0] port = %d-%d/%s, want 22-22/tcp", ssh.PortFrom, ssh.PortTo, ssh.Protocol)
	}
	if ssh.Action != ActionAllow || ssh.Direction != DirectionIn {
		t.Errorf("rule[0] action/direction = %v/%v, want ALLOW/IN", ssh.Action, ssh.Direction)
	}
	if ssh.Source != "" {
		t.Errorf("rule[0] source = %q, want empty (Anywhere)", ssh.Source)
	}

	sshV6 := rules[1]
	if sshV6.PortFrom != 22 {
		t.Errorf("rule[1] (v6 twin) port = %d, want 22", sshV6.PortFrom)
	}

	http := rules[2]
	if http.PortFrom != 80 || http.Protocol != "tcp" {
		t.Errorf("rule[2] = %+v, want port 80/tcp", http)
	}
	https := rules[3]
	if https.PortFrom != 443 || https.Protocol != "tcp" {
		t.Errorf("rule[3] = %+v, want port 443/tcp", https)
	}

	deny := rules[4]
	if deny.Action != ActionDeny || deny.Destination != "192.168.1.0/24" {
		t.Errorf("rule[4] = %+v, want DENY to 192.168.1.0/24", deny)
	}

	iface := rules[5]
	if iface.Interface != "eth0" || iface.Source != "203.0.113.5" {
		t.Errorf("rule[5] = %+v, want interface eth0, source 203.0.113.5", iface)
	}

	out := rules[6]
	if out.Direction != DirectionOut {
		t.Errorf("rule[6] direction = %v, want OUT", out.Direction)
	}

	for i, r := range rules {
		if r.Order != i+1 {
			t.Errorf("rule[%d].Order = %d, want %d", i, r.Order, i+1)
		}
	}
}

func TestParseUFWStatusVerboseInactiveHasNoRules(t *testing.T) {
	rules := ParseUFWStatusVerbose("Status: inactive\n")
	if rules != nil {
		t.Errorf("got %v, want nil for an inactive/ruleless status", rules)
	}
}

func TestParsePortList(t *testing.T) {
	cases := []struct {
		in        string
		wantPorts []portRange
		wantProto string
		wantOK    bool
	}{
		{"22/tcp", []portRange{{22, 22}}, "tcp", true},
		{"22", []portRange{{22, 22}}, "", true},
		{"80,443/tcp", []portRange{{80, 80}, {443, 443}}, "tcp", true},
		{"6000:6063/tcp", []portRange{{6000, 6063}}, "tcp", true},
		{"not-a-port", nil, "", false},
	}
	for _, c := range cases {
		ports, proto, ok := parsePortList(c.in)
		if ok != c.wantOK || proto != c.wantProto || !slices.Equal(ports, c.wantPorts) {
			t.Errorf("parsePortList(%q) = %v, %q, %v; want %v, %q, %v",
				c.in, ports, proto, ok, c.wantPorts, c.wantProto, c.wantOK)
		}
	}
}

// TestUFWAddRuleCommandBuildsTheRealInvocation pins the exact command
// line a fully-specified rule turns into — a real, reproducible bug
// here would either silently do nothing (a syntax error `ufw` itself
// rejects) or, worse, apply a rule broader or narrower than what the
// form actually asked for.
func TestUFWAddRuleCommandBuildsTheRealInvocation(t *testing.T) {
	spec := NewRuleSpec{
		Direction: DirectionIn, Action: ActionDeny,
		Protocol: "tcp", PortFrom: 22, PortTo: 22,
		Source: "203.0.113.0/24", Interface: "eth0",
	}
	got, err := UFWAddRuleCommand(spec)
	if err != nil {
		t.Fatalf("UFWAddRuleCommand: %v", err)
	}
	want := "ufw deny in on eth0 from 203.0.113.0/24 to any port 22 proto tcp"
	if got != want {
		t.Errorf("UFWAddRuleCommand = %q, want %q", got, want)
	}
}

// TestUFWAddRuleCommandDefaultsEverythingUnsetToAny pins the minimal
// case: nothing but Direction/Action set, source/destination/interface/
// protocol/port all left at their own zero value.
func TestUFWAddRuleCommandDefaultsEverythingUnsetToAny(t *testing.T) {
	spec := NewRuleSpec{Direction: DirectionOut, Action: ActionAllow}
	got, err := UFWAddRuleCommand(spec)
	if err != nil {
		t.Fatalf("UFWAddRuleCommand: %v", err)
	}
	want := "ufw allow out from any to any"
	if got != want {
		t.Errorf("UFWAddRuleCommand = %q, want %q", got, want)
	}
}

// TestUFWAddRuleCommandRendersAPortRangeWithAColon pins ufw's own range
// notation: it answers "6000-6063" with "Bad port".
func TestUFWAddRuleCommandRendersAPortRangeWithAColon(t *testing.T) {
	spec := NewRuleSpec{Protocol: "tcp", PortFrom: 6000, PortTo: 6063}
	got, err := UFWAddRuleCommand(spec)
	if err != nil {
		t.Fatalf("UFWAddRuleCommand: %v", err)
	}
	if !strings.Contains(got, "port 6000:6063 proto tcp") {
		t.Errorf("UFWAddRuleCommand = %q, want it to contain %q", got, "port 6000:6063 proto tcp")
	}
}

// TestUFWAddRuleCommandRefusesAnInvalidPortRange pins that this never
// reaches a real shell command for a spec NewRuleSpec.Validate itself
// already rejects.
func TestUFWAddRuleCommandRefusesAnInvalidPortRange(t *testing.T) {
	spec := NewRuleSpec{PortFrom: 100, PortTo: 50}
	if _, err := UFWAddRuleCommand(spec); err == nil {
		t.Error("UFWAddRuleCommand should refuse an inverted port range")
	}
}

// TestUFWDeleteRuleCommandInsertsDeleteRightAfterUFW pins the
// rollback's own exact shape: ufw's real "delete" verb takes the same
// rule specification straight back, so this must be byte-for-byte
// UFWAddRuleCommand's own output with "delete " spliced in right after
// "ufw ", never a separately re-derived command line that could drift
// from what was actually applied.
func TestUFWDeleteRuleCommandInsertsDeleteRightAfterUFW(t *testing.T) {
	spec := NewRuleSpec{Direction: DirectionIn, Action: ActionAllow, PortFrom: 22, PortTo: 22, Protocol: "tcp"}
	add, err := UFWAddRuleCommand(spec)
	if err != nil {
		t.Fatalf("UFWAddRuleCommand: %v", err)
	}
	del, err := UFWDeleteRuleCommand(spec)
	if err != nil {
		t.Fatalf("UFWDeleteRuleCommand: %v", err)
	}
	want := strings.Replace(add, "ufw ", "ufw delete ", 1)
	if del != want {
		t.Errorf("UFWDeleteRuleCommand = %q, want %q", del, want)
	}
}

func TestUFWAddRuleCommandRefusesARangeWithoutProtocol(t *testing.T) {
	if _, err := UFWAddRuleCommand(NewRuleSpec{PortFrom: 6000, PortTo: 6063}); err == nil {
		t.Error("UFWAddRuleCommand accepted a port range without tcp or udp")
	}
}

// ufwTable wraps rows, formatted the way ufw's own source does it
// ("%-26s %-12s%-26s%s%s"), in a complete status output.
func ufwTable(rows ...[4]string) string {
	var b strings.Builder
	b.WriteString("Status: active\n\nTo                         Action      From\n--                         ------      ----\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "%-26s %-12s%-26s%s\n", r[0], r[1], r[2], r[3])
	}
	return b.String()
}

// TestParseUFWStatusVerboseRealRowShapes covers every row shape ufw's own
// get_status can print beyond the plain ones above. Before, some of them
// made the whole table unreadable and others came out as the wrong rule.
func TestParseUFWStatusVerboseRealRowShapes(t *testing.T) {
	cases := []struct {
		name string
		row  [4]string
		want Rule
	}{
		{"comment", [4]string{"22/tcp", "ALLOW IN", "Anywhere", " # my ssh"},
			Rule{Protocol: "tcp", PortFrom: 22, PortTo: 22, Family: "ip"}},
		{"log", [4]string{"22/tcp", "DENY IN", "Anywhere", " (log)"},
			Rule{Action: ActionDeny, Protocol: "tcp", PortFrom: 22, PortTo: 22, Family: "ip"}},
		{"wider than its column", [4]string{"192.168.100.100 8080:8090/tcp", "ALLOW IN", "Anywhere", ""},
			Rule{Protocol: "tcp", PortFrom: 8080, PortTo: 8090, Destination: "192.168.100.100", Family: "ip"}},
		{"app profile", [4]string{"22/tcp (OpenSSH (v6))", "ALLOW IN", "Anywhere (v6)", ""},
			Rule{Protocol: "tcp", PortFrom: 22, PortTo: 22, Family: "ip6"}},
		{"protocol only", [4]string{"Anywhere/tcp", "DENY IN", "Anywhere/tcp", ""},
			Rule{Action: ActionDeny, Protocol: "tcp", Family: "ip"}},
		{"IPv6 address", [4]string{"2001:db8::1 22/tcp", "ALLOW IN", "2001:db8::/32", ""},
			Rule{Protocol: "tcp", PortFrom: 22, PortTo: 22, Destination: "2001:db8::1", Source: "2001:db8::/32", Family: "ip6"}},
		{"outgoing interface", [4]string{"22/tcp", "DENY OUT", "Anywhere on eth0", ""},
			Rule{Direction: DirectionOut, Action: ActionDeny, Protocol: "tcp", PortFrom: 22, PortTo: 22, Interface: "eth0", Family: "ip"}},
		{"source port", [4]string{"22/tcp", "ALLOW IN", "10.0.0.0/8 1024/tcp", ""},
			Rule{Protocol: "tcp", PortFrom: 22, PortTo: 22, Source: "10.0.0.0/8", Family: "ip", Partial: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rules := ParseUFWStatusVerbose(ufwTable(c.row))
			if len(rules) != 1 {
				t.Fatalf("got %d rules, want 1: %+v", len(rules), rules)
			}
			got := rules[0]
			got.Raw = ""
			c.want.Order, c.want.Backend = 1, BackendUFW
			if got != c.want {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestParseUFWStatusVerboseSkipsRoutedRows(t *testing.T) {
	rules := ParseUFWStatusVerbose(ufwTable([4]string{"22/tcp", "ALLOW FWD", "Anywhere", ""}))
	if len(rules) != 0 {
		t.Errorf("got %+v, want nothing: routed traffic is neither incoming nor outgoing", rules)
	}
}

// TestParseUFWStatusVerboseKeepsTheRestWhenOneRowIsUnreadable: one row
// nobody anticipated must not hide every other rule.
func TestParseUFWStatusVerboseKeepsTheRestWhenOneRowIsUnreadable(t *testing.T) {
	out := ufwTable([4]string{"22/tcp", "ALLOW IN", "Anywhere", ""}) + "something else entirely\n"
	rules := ParseUFWStatusVerbose(out)
	if len(rules) != 2 {
		t.Fatalf("got %d rules, want 2: %+v", len(rules), rules)
	}
	if !rules[1].Partial || rules[1].Action != ActionOther || rules[1].Raw != "something else entirely" {
		t.Errorf("unreadable row = %+v, want it kept as a partial rule with its own text", rules[1])
	}
}

func TestAnnotateShadowsKeepsIPv4AndIPv6Apart(t *testing.T) {
	rules := AnnotateShadows(ParseUFWStatusVerbose(ufwTable(
		[4]string{"22/tcp", "ALLOW IN", "Anywhere", ""},
		[4]string{"22/tcp (v6)", "ALLOW IN", "Anywhere (v6)", ""},
	)))
	if rules[1].ShadowedByOrder != 0 {
		t.Errorf("the IPv6 twin is marked shadowed by the IPv4 rule, but only it matches IPv6")
	}
}
