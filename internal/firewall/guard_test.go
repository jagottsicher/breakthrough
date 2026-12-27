package firewall

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeUFW keeps its rules in $FAKE_RULES and mimics the two behaviors the
// guard depends on, both confirmed against ufw 0.36.2's own source: a rule
// that differs from an existing one only in its action replaces it in
// place, and "ufw show added" prints rules back in ufw's short syntax.
const fakeUFW = `#!/bin/sh
if [ "$1 $2" = "show added" ]; then
	echo "Added user rules (see 'ufw status' for running firewall):"
	sed 's/^/ufw /' "$FAKE_RULES"
	exit 0
fi
[ -e "$FAKE_RULES.broken" ] && { echo "ERROR: broken" >&2; exit 1; }
delete=; [ "$1" = delete ] && { delete=1; shift; }
action=$1; shift
match=$(echo "$*" | sed 's|^in from any to any port \([0-9:]*\) proto \(.*\)$|\1/\2|')
out=; found=
while IFS= read -r rule; do
	if [ "${rule#* }" = "$match" ]; then
		if [ -n "$delete" ]; then
			[ "$rule" = "$action $match" ] && { found=1; continue; }
		else
			found=1; rule="$action $match"
		fi
	fi
	echo "$rule"
done <"$FAKE_RULES" >"$FAKE_RULES.new"
mv "$FAKE_RULES.new" "$FAKE_RULES"
[ -z "$found$delete" ] && echo "$action $match" >>"$FAKE_RULES"
exit 0
`

// fakeIPTables supports exactly -A (append), -D (first match), -C (check).
const fakeIPTables = `#!/bin/sh
mode=$1; shift
case $mode in
-A) echo "$*" >>"$FAKE_RULES" ;;
-C) grep -qxF -- "$*" "$FAKE_RULES" ;;
-D) line=$(grep -nxF -- "$*" "$FAKE_RULES" | head -n 1 | cut -d: -f1)
	[ -n "$line" ] && sed -i "${line}d" "$FAKE_RULES" ;;
esac
`

// guardFixture is a Guard whose sudo, ufw, iptables, and systemd-run are
// all fakes: nothing here ever reaches a real one.
type guardFixture struct {
	*Guard
	t     *testing.T
	rules string
}

func newGuardFixture(t *testing.T, timeout time.Duration, rules ...string) *guardFixture {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("ufw, iptables, and the guard's own setsid only exist on Linux")
	}
	dir := t.TempDir()
	rulesFile := filepath.Join(dir, "rules")
	writeFile(t, rulesFile, strings.Join(append(rules, ""), "\n"), 0o600)
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(bin, "sudo"), "#!/bin/sh\nexec \"$@\"\n", 0o700)
	writeFile(t, filepath.Join(bin, "systemd-run"), "#!/bin/sh\nexit 1\n", 0o700)
	writeFile(t, filepath.Join(bin, "ufw"), fakeUFW, 0o700)
	writeFile(t, filepath.Join(bin, "iptables"), fakeIPTables, 0o700)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("FAKE_RULES", rulesFile)
	t.Setenv("TMPDIR", dir)

	origBase, origLinger := guardStateBase, guardLinger
	guardStateBase, guardLinger = dir, time.Second
	t.Cleanup(func() { guardStateBase, guardLinger = origBase, origLinger })

	g, err := NewGuard(timeout)
	if err != nil {
		t.Fatal(err)
	}
	f := &guardFixture{Guard: g, t: t, rules: rulesFile}
	t.Cleanup(func() {
		// The detached half outlives the command; wait for its own cleanup
		// so it never races the removal of the test's directory.
		_ = g.Keep()
		waitUntil(t, "the revert process to end", func() bool {
			_, err := os.Stat(g.stateDir)
			return os.IsNotExist(err)
		})
		g.Close()
	})
	return f
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func waitUntil(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func (f *guardFixture) apply(backend Backend, spec NewRuleSpec) error {
	f.t.Helper()
	argv, err := f.Command(backend, spec)
	if err != nil {
		f.t.Fatal(err)
	}
	out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
	f.t.Logf("%s", out)
	return err
}

func (f *guardFixture) wait(want GuardStatus) {
	f.t.Helper()
	waitUntil(f.t, "status "+string(want), func() bool {
		got, _, err := f.Status()
		if err != nil {
			f.t.Fatal(err)
		}
		return got == want
	})
}

func (f *guardFixture) wantRules(want ...string) {
	f.t.Helper()
	data, err := os.ReadFile(f.rules)
	if err != nil {
		f.t.Fatal(err)
	}
	if got := strings.TrimSpace(string(data)); got != strings.Join(want, "\n") {
		f.t.Errorf("rules = %q, want %q", got, want)
	}
}

var denySSH = NewRuleSpec{Action: ActionDeny, Protocol: "tcp", PortFrom: 22, PortTo: 22}

// TestGuardRevertRestoresTheRuleUFWReplaced pins the lockout this exists
// for: "deny 22/tcp" replaces an existing "allow 22/tcp", so a revert that
// only deletes the deny leaves a default-deny host unreachable.
func TestGuardRevertRestoresTheRuleUFWReplaced(t *testing.T) {
	f := newGuardFixture(t, time.Second, "allow 22/tcp", "deny 23/tcp")
	if err := f.apply(BackendUFW, denySSH); err != nil {
		t.Fatal(err)
	}
	f.wait(GuardReverted)
	f.wantRules("allow 22/tcp", "deny 23/tcp")
}

func TestGuardRevertDeletesAnAddedUFWRule(t *testing.T) {
	f := newGuardFixture(t, time.Second, "allow 80/tcp")
	if err := f.apply(BackendUFW, denySSH); err != nil {
		t.Fatal(err)
	}
	f.wait(GuardReverted)
	f.wantRules("allow 80/tcp")
}

func TestGuardLeavesAnAlreadyExistingRuleAlone(t *testing.T) {
	for backend, rule := range map[Backend]string{
		BackendUFW:      "deny 22/tcp",
		BackendIPTables: "INPUT -p tcp --dport 22 -j DROP",
	} {
		t.Run(string(backend), func(t *testing.T) {
			f := newGuardFixture(t, time.Second, rule)
			if err := f.apply(backend, denySSH); err != nil {
				t.Fatal(err)
			}
			f.wait(GuardNone)
			time.Sleep(1500 * time.Millisecond) // past the revert's own deadline
			f.wantRules(rule)
		})
	}
}

func TestGuardRevertDeletesAnAddedIPTablesRule(t *testing.T) {
	f := newGuardFixture(t, time.Second, "INPUT -j ACCEPT")
	if err := f.apply(BackendIPTables, denySSH); err != nil {
		t.Fatal(err)
	}
	f.wantRules("INPUT -j ACCEPT", "INPUT -p tcp --dport 22 -j DROP")
	f.wait(GuardReverted)
	f.wantRules("INPUT -j ACCEPT")
}

func TestGuardKeepCancelsTheRevert(t *testing.T) {
	f := newGuardFixture(t, 3*time.Second, "allow 22/tcp")
	if err := f.apply(BackendUFW, denySSH); err != nil {
		t.Fatal(err)
	}
	f.wait(GuardArmed)
	if err := f.Keep(); err != nil {
		t.Fatal(err)
	}
	f.wait(GuardKept)
	f.wantRules("deny 22/tcp")
}

// TestGuardRevertsAfterEverythingElseIsGone covers quitting and a dropped
// session alike: closing this side must not be mistaken for "keep".
func TestGuardRevertsAfterEverythingElseIsGone(t *testing.T) {
	f := newGuardFixture(t, time.Second, "allow 22/tcp")
	if err := f.apply(BackendUFW, denySSH); err != nil {
		t.Fatal(err)
	}
	f.Close()
	f.wait(GuardReverted)
	f.wantRules("allow 22/tcp")
}

func TestGuardKeepsNoRevertForARuleThatFailed(t *testing.T) {
	f := newGuardFixture(t, time.Second, "allow 22/tcp")
	writeFile(t, f.rules+".broken", "", 0o600)
	if err := f.apply(BackendUFW, denySSH); err == nil {
		t.Error("the add command failed, want that reported")
	}
	f.wait(GuardNone)
	f.wantRules("allow 22/tcp")
}

// TestGuardRefusesWithoutARunningRevert: no protection, no rule.
func TestGuardRefusesWithoutARunningRevert(t *testing.T) {
	f := newGuardFixture(t, time.Second, "allow 22/tcp")
	bin, _, _ := strings.Cut(os.Getenv("PATH"), ":")
	writeFile(t, filepath.Join(bin, "setsid"), "#!/bin/sh\nexit 1\n", 0o700)
	if err := f.apply(BackendUFW, denySSH); err == nil {
		t.Error("apply = nil error, want a refusal when the revert can't be started")
	}
	f.wantRules("allow 22/tcp")
}

// TestGuardCommandQuotesNothing pins that the rule reaches the script as
// its own arguments, never spliced into its text.
func TestGuardCommandQuotesNothing(t *testing.T) {
	g := &Guard{Timeout: 30 * time.Second, stateDir: "/run/x", keepDir: "/tmp/y"}
	argv, err := g.Command(BackendUFW, denySSH)
	if err != nil {
		t.Fatal(err)
	}
	want := "ufw deny in from any to any port 22 proto tcp"
	if argv[9] != want {
		t.Errorf("argv[9] = %q, want %q", argv[9], want)
	}
	if strings.Contains(argv[3], "ufw deny") {
		t.Error("the script's own text contains the rule")
	}
	if _, err := g.Command(BackendUFW, NewRuleSpec{Source: "10.0.0.1; id"}); err == nil {
		t.Error("Command accepted a source that isn't an address")
	}
}

// TestGuardPrefersSystemd pins the first choice: a transient unit outlives
// even a logind configured to kill a closed session's processes.
func TestGuardPrefersSystemd(t *testing.T) {
	f := newGuardFixture(t, time.Second, "allow 22/tcp")
	bin, _, _ := strings.Cut(os.Getenv("PATH"), ":")
	writeFile(t, filepath.Join(bin, "systemd-run"), "#!/bin/sh\nshift 2\n: >\"$FAKE_RULES.unit\"\nsetsid \"$@\" &\n", 0o700)
	if err := f.apply(BackendUFW, denySSH); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.rules + ".unit"); err != nil {
		t.Error("systemd-run was not used")
	}
	f.wait(GuardReverted)
	f.wantRules("allow 22/tcp")
}
