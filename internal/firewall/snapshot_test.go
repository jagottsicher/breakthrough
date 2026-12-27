package firewall

import (
	"errors"
	"strings"
	"testing"
)

func TestReadSnapshotUFW(t *testing.T) {
	isolateDetection(t, nil, nil, nil, realUFWStatusVerbose, nil, nil, nil, "", nil)
	snap, err := ReadSnapshot()
	if err != nil {
		t.Fatalf("ReadSnapshot: %v", err)
	}
	if snap.Backend != BackendUFW {
		t.Errorf("Backend = %q, want %q", snap.Backend, BackendUFW)
	}
	if len(snap.Rules) != 7 {
		t.Errorf("got %d rules, want 7", len(snap.Rules))
	}
}

func TestReadSnapshotNoBackendIsNotAnError(t *testing.T) {
	isolateDetection(t, errNotFound, errNotFound, errNotFound, "", nil, nil, nil, "", nil)
	snap, err := ReadSnapshot()
	if err != nil {
		t.Fatalf("ReadSnapshot: %v", err)
	}
	if snap.Backend != BackendNone {
		t.Errorf("Backend = %q, want %q", snap.Backend, BackendNone)
	}
	if snap.Rules != nil {
		t.Errorf("Rules = %v, want nil", snap.Rules)
	}
}

func TestReadSnapshotSurfacesAParseError(t *testing.T) {
	isolateDetection(t, errNotFound, nil, nil, "", nil, []byte(`{"nftables":[{"table":{}},{"chain":7}]}`), nil, "", nil)
	if _, err := ReadSnapshot(); err == nil {
		t.Error("expected an error for nft output ParseNFTRuleset cannot read")
	}
}

// TestReadSnapshotNamesActiveUFWWithoutRoot: ufw's own configuration is
// world-readable, so an ordinary user can still be told which firewall is
// active, and add a rule to it through sudo.
func TestReadSnapshotNamesActiveUFWWithoutRoot(t *testing.T) {
	denied := errors.New("You need to be root to run this script")
	isolateDetection(t, nil, nil, nil, "", denied, nil, denied, "", denied)
	writeFile(t, ufwConfPath, "# comment\nENABLED=yes\n", 0o600)
	snap, err := ReadSnapshot()
	if snap.Backend != BackendUFW {
		t.Errorf("Backend = %q, want ufw", snap.Backend)
	}
	if err == nil || !strings.Contains(err.Error(), "needs root") || !strings.Contains(err.Error(), "ufw is active") {
		t.Errorf("err = %v, want it to say that ufw is active and why its rules are missing", err)
	}
}

// TestReadSnapshotNeverGuessesABackendWithoutRoot: with nft and iptables
// both refusing, blaming iptables (or claiming there's no firewall) would
// be a guess.
func TestReadSnapshotNeverGuessesABackendWithoutRoot(t *testing.T) {
	denied := errors.New("Operation not permitted")
	for name, iptablesPath := range map[string]error{"with iptables": nil, "without iptables": errNotFound} {
		t.Run(name, func(t *testing.T) {
			isolateDetection(t, nil, nil, iptablesPath, "", denied, nil, denied, "", denied)
			snap, err := ReadSnapshot()
			if snap.Backend != BackendNone {
				t.Errorf("Backend = %q, want none claimed", snap.Backend)
			}
			if err == nil || !strings.Contains(err.Error(), "needs root") {
				t.Errorf("err = %v, want it to say that this needs root", err)
			}
		})
	}
}

func TestReadSnapshotSurfacesAShellError(t *testing.T) {
	// ufw and nft both missing so DetectBackend falls all the way through
	// to iptables-save, whose own detection (unlike ufw/nft) is a plain
	// lookPath check that never actually runs the command — the one
	// backend where a "detected but fails when actually read" scenario
	// can be simulated without a stateful mock.
	isolateDetection(t, errNotFound, errNotFound, nil, "", nil, nil, nil, "", errors.New("permission denied"))
	if _, err := ReadSnapshot(); err == nil {
		t.Error("expected an error when iptables-save itself fails")
	}
}

func TestReadSnapshotAnnotatesShadows(t *testing.T) {
	const fixture = `Status: active
Logging: on (low)
Default: deny (incoming), allow (outgoing), disabled (routed)
New profiles: skip

To                         Action      From
--                         ------      ----
Anywhere                   ALLOW IN    Anywhere
22/tcp                     DENY IN     Anywhere
`
	isolateDetection(t, nil, nil, nil, fixture, nil, nil, nil, "", nil)
	snap, err := ReadSnapshot()
	if err != nil {
		t.Fatalf("ReadSnapshot: %v", err)
	}
	if len(snap.Rules) != 2 {
		t.Fatalf("got %d rules, want 2", len(snap.Rules))
	}
	if snap.Rules[1].ShadowedByOrder != snap.Rules[0].Order {
		t.Errorf("the second rule should be shadowed by the first (any/any/any) rule, got ShadowedByOrder=%d", snap.Rules[1].ShadowedByOrder)
	}
}
