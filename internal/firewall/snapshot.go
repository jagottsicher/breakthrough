package firewall

import (
	"fmt"
	"os"
)

// Snapshot is the full picture ReadSnapshot builds: which Backend actually
// governs traffic right now, and its Rules, each already checked for being
// shadowed by an earlier one (see AnnotateShadows).
type Snapshot struct {
	Backend Backend
	Rules   []Rule
}

// ReadSnapshot detects which single backend actually governs this host's
// traffic right now (see DetectBackend) and reads its Rules. Backend ==
// BackendNone with a nil error is not a failure — no firewall this package
// understands is simply active right now; the only error case is a
// detected backend whose own output this package failed to read or parse.
//
// A failed read still reports which backend is in charge if that much is
// certain, so a rule can be added (via sudo) without being able to list
// the existing ones; otherwise Backend is BackendNone.
func ReadSnapshot() (Snapshot, error) {
	backend, detectErr := DetectBackend()
	if backend == BackendUFW && detectErr != nil {
		return Snapshot{Backend: BackendUFW}, needsRoot("ufw is active", detectErr)
	}

	var rules []Rule
	var err error
	switch backend {
	case BackendUFW:
		var out string
		if out, err = runUFWStatus(); err == nil {
			rules = ParseUFWStatusVerbose(out)
		}
	case BackendNFTables:
		var out []byte
		if out, err = runNFTRuleset(); err == nil {
			rules, err = ParseNFTRuleset(out)
		}
	case BackendIPTables:
		var out string
		if out, err = runIPTablesSave(); err == nil {
			rules = ParseIPTablesSave(out)
		}
	case BackendNone:
		err = detectErr
	}
	switch {
	case err != nil && detectErr != nil:
		// Neither nft nor iptables would say anything: which of them is in
		// charge is just as unknown as its rules.
		return Snapshot{}, needsRoot("cannot tell which firewall is active", detectErr)
	case err != nil:
		return Snapshot{}, fmt.Errorf("firewall (%s): %w", backend, err)
	}
	return Snapshot{Backend: backend, Rules: AnnotateShadows(rules)}, nil
}

// isRoot is swappable so tests don't depend on who runs them.
var isRoot = func() bool { return os.Geteuid() == 0 }

// needsRoot wraps err with what is known, and with the way out if the
// reason is simply who is asking.
func needsRoot(known string, err error) error {
	if isRoot() {
		return fmt.Errorf("firewall: %s, but reading its rules failed: %w", known, err)
	}
	return fmt.Errorf("firewall: %s — reading the rules needs root: start breakthrough with sudo to see them (%w)", known, err)
}
