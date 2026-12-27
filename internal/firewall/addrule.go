package firewall

import (
	"fmt"
	"regexp"
	"slices"
)

// NewRuleSpec is what the Firewall screen's own rule-builder form will
// collect (see feature_ideas.txt's own "Regel-Baukasten" stage) — the
// same fields an already-read Rule has, minus everything only
// ReadSnapshot itself ever fills in (Order, Backend, Chain, Raw,
// Shadowed*): this is an *input* to AddRuleCommand, never a Rule in its
// own right until the real backend has actually accepted it and this
// package reads it back fresh via ReadSnapshot — the same "never trust
// a locally-built guess over the real tool's own report" principle
// AnnotateShadows' own read-only Rules already rely on.
type NewRuleSpec struct {
	Direction   Direction
	Action      Action
	Protocol    string // "tcp", "udp", or "" for any protocol
	PortFrom    int    // 0 means "any port" (PortTo must also be 0)
	PortTo      int    // equal to PortFrom for a single port
	Source      string // CIDR/IP, or "" for any source
	Destination string // CIDR/IP, or "" for any destination
	Interface   string // "" for any interface
}

// HasAnyPort mirrors Rule's own method of the same name — true once
// PortFrom/PortTo are both left at their zero value.
func (s NewRuleSpec) HasAnyPort() bool {
	return s.PortFrom == 0 && s.PortTo == 0
}

// Validate reports what has to be true before any backend's own
// AddRuleCommand can build a real command line at all: a port *range* has
// to actually be a range (From no greater than To), and a single port
// (From == To) can never be expressed as "0" — 0 already means "any port"
// (see HasAnyPort) — a real rule naming port 0 specifically is never what
// a filled-in form actually meant. Every free-text field also has to be
// what it claims to be: the command line ends up in a root shell, where
// anything else typed there would be run, not just rejected.
func (s NewRuleSpec) Validate() error {
	switch s.Protocol {
	case "", "tcp", "udp":
	default:
		return fmt.Errorf("firewall: protocol %q: want tcp, udp, or none", s.Protocol)
	}
	for _, addr := range []string{s.Source, s.Destination} {
		if addr == "" {
			continue
		}
		if _, err := toIPNet(addr); err != nil {
			return fmt.Errorf("firewall: %q is not an IP address or CIDR (like 192.168.1.0/24)", addr)
		}
	}
	if s.Source != "" && s.Destination != "" && addrFamily(s.Source) != addrFamily(s.Destination) {
		return fmt.Errorf("firewall: source %s and destination %s mix IPv4 and IPv6", s.Source, s.Destination)
	}
	if s.Interface != "" && !validInterface.MatchString(s.Interface) {
		return fmt.Errorf("firewall: %q is not a valid interface name", s.Interface)
	}
	if s.HasAnyPort() {
		return nil
	}
	if s.PortFrom <= 0 || s.PortTo <= 0 || s.PortFrom > maxPort || s.PortTo > maxPort {
		return fmt.Errorf("firewall: port %s: a port must be 1-65535, or both 0 for \"any port\"", portRangeArg(s.PortFrom, s.PortTo, "-"))
	}
	if s.PortFrom > s.PortTo {
		return fmt.Errorf("firewall: port range %d-%d: the first port must not be greater than the second", s.PortFrom, s.PortTo)
	}
	return nil
}

const maxPort = 65535

// validInterface is Linux's own 15-character limit plus the characters
// real interface names use ("br-lan", "eth0.10", "wg@home", iptables' own
// "eth+" wildcard) — nothing a shell would give a meaning to.
var validInterface = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.:@+-]{0,14}$`)

// IsSSHRelevant reports whether spec could plausibly affect an already
// established SSH session to this host — the trigger
// feature_ideas.txt's own "Selbstaussperr-Schutz" exists for: a rule
// naming port 22 or whatever port sshd really accepted this session on
// (see sshPorts), or one with no port restriction at all (which blocks
// those right along with everything else), and whose
// own protocol isn't explicitly something other than tcp (SSH only
// ever runs over tcp, so a rule pinned to "udp" specifically can never
// touch it). Direction/Action aren't checked here — an Allow rule can
// still matter (see the Firewall screen's own default-deny reasoning
// for why not every relevant change is a Deny), and callers layering
// this on top of a live SSH-session check of their own (see
// RunningOverSSH) are what actually decides whether to arm the
// rollback, not this function in isolation.
func (s NewRuleSpec) IsSSHRelevant() bool {
	if s.Protocol != "" && s.Protocol != "tcp" {
		return false
	}
	if s.HasAnyPort() {
		return true
	}
	return slices.ContainsFunc(sshPorts(), func(port int) bool {
		return s.PortFrom <= port && port <= s.PortTo
	})
}

// SameMatch reports whether s and o apply to exactly the same traffic,
// whatever they do with it — which is when ufw replaces one with the
// other instead of adding a second rule.
func (s NewRuleSpec) SameMatch(o NewRuleSpec) bool {
	return s.withoutAction() == o.withoutAction()
}

func (s NewRuleSpec) withoutAction() NewRuleSpec {
	s.Action = 0
	for _, addr := range []*string{&s.Source, &s.Destination} {
		if *addr == "0.0.0.0/0" || *addr == "::/0" {
			*addr = ""
		}
	}
	return s
}

// AddRuleCommand dispatches to whichever backend's own AddRuleCommand
// actually matches backend — the one place internal/ui's own Firewall
// screen needs to reach for the exact command to show and run, without
// having to know itself which of UFWAddRuleCommand/
// IPTablesAddRuleCommand/NFTAddRuleCommand applies. BackendNone (no
// active backend at all) is refused the same way NFTAddRuleCommand
// itself refuses nftables — there's no command to build either way.
func AddRuleCommand(backend Backend, spec NewRuleSpec) (string, error) {
	switch backend {
	case BackendUFW:
		return UFWAddRuleCommand(spec)
	case BackendIPTables:
		return IPTablesAddRuleCommand(spec)
	case BackendNFTables:
		return NFTAddRuleCommand(spec)
	default:
		return "", fmt.Errorf("firewall: no supported backend (ufw, nftables, or iptables) is active on this system")
	}
}

// DeleteRuleCommand is AddRuleCommand's own rollback counterpart —
// see UFWDeleteRuleCommand/IPTablesDeleteRuleCommand's own doc comments
// for why this is exactly the same rule specification reversed, never a
// separately built one.
func DeleteRuleCommand(backend Backend, spec NewRuleSpec) (string, error) {
	switch backend {
	case BackendUFW:
		return UFWDeleteRuleCommand(spec)
	case BackendIPTables:
		return IPTablesDeleteRuleCommand(spec)
	case BackendNFTables:
		return NFTAddRuleCommand(spec) // always refuses — see its own doc comment
	default:
		return "", fmt.Errorf("firewall: no supported backend (ufw, nftables, or iptables) is active on this system")
	}
}

// portRangeArg renders a port (or range) using sep between From and To —
// ":" for both ufw and iptables, "-" in this app's own form and messages.
func portRangeArg(from, to int, sep string) string {
	if from == to {
		return fmt.Sprintf("%d", from)
	}
	return fmt.Sprintf("%d%s%d", from, sep, to)
}
