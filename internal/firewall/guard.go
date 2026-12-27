package firewall

import (
	"crypto/rand"
	_ "embed"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

//go:embed guard_apply.sh
var guardApplyScript string

//go:embed guard_revert.sh
var guardRevertScript string

// guardStateBase is where the root half of a Guard keeps its state: a
// directory only root can write to, so nobody can plant anything there.
// Swappable for tests, which don't run as root.
var guardStateBase = "/run"

// guardLinger is how long the outcome stays readable once decided. Long,
// because nothing reads it while the terminal belongs to something else:
// the "Press Esc to return" prompt right after the rule was added, or an
// editor. Once it is gone, "reverted" and "was never needed" look alike.
var guardLinger = 15 * time.Minute

// Guard applies one rule together with its own automatic revert — the
// "Selbstaussperr-Schutz". The revert is a detached root process, started
// by the same sudo call and before the rule takes effect. It needs no
// second password, and it happens even if this very rule cuts the SSH
// session off, or breakthrough quits: doing nothing always ends in the
// revert, only Keep prevents it.
type Guard struct {
	Timeout time.Duration

	stateDir string // root's, see guardStateBase
	keepDir  string // the user's own; a file in it means "keep"
}

// GuardStatus is what became of a guarded rule.
type GuardStatus string

const (
	GuardNone     GuardStatus = ""         // no revert pending: nothing was changed, or all is long decided
	GuardArmed    GuardStatus = "armed"    // applied, revert still pending
	GuardKept     GuardStatus = "kept"     // kept, no revert will follow
	GuardReverted GuardStatus = "reverted" // the rules are back to what they were
	GuardGone     GuardStatus = "gone"     // the rule was already removed by something else
	GuardFailed   GuardStatus = "failed"   // the revert was tried and did not work
)

// NewGuard prepares a guard that reverts after timeout.
func NewGuard(timeout time.Duration) (*Guard, error) {
	keepDir, err := os.MkdirTemp("", "breakthrough-firewall-") // 0700
	if err != nil {
		return nil, err
	}
	return &Guard{
		Timeout:  timeout,
		stateDir: filepath.Join(guardStateBase, "breakthrough-firewall-"+rand.Text()),
		keepDir:  keepDir,
	}, nil
}

// Command returns the argv that applies spec under this guard, via sudo.
// Not a shell command line: nothing in it needs quoting.
func (g *Guard) Command(backend Backend, spec NewRuleSpec) ([]string, error) {
	add, err := AddRuleCommand(backend, spec)
	if err != nil {
		return nil, err
	}
	del, err := DeleteRuleCommand(backend, spec)
	if err != nil {
		return nil, err
	}
	check := ""
	if backend == BackendIPTables {
		if check, err = iptablesRuleCommand("-C", spec); err != nil {
			return nil, err
		}
	}
	seconds := func(d time.Duration) string { return strconv.Itoa(int(d.Seconds())) }
	return []string{
		"sudo", "sh", "-c", stripShellComments(guardApplyScript), "breakthrough-firewall",
		g.stateDir, g.keepFile(), seconds(g.Timeout), string(backend),
		add, del, check, stripShellComments(guardRevertScript), seconds(guardLinger),
	}, nil
}

// stripShellComments drops whole-line comments: sudo writes the complete
// command line to the system log.
func stripShellComments(script string) string {
	var b strings.Builder
	for line := range strings.Lines(script) {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			b.WriteString(line)
		}
	}
	return b.String()
}

func (g *Guard) keepFile() string { return filepath.Join(g.keepDir, "keep") }

// Keep asks for the rule to stay. Only Status == GuardKept confirms it:
// asked too late, the revert may already have happened.
func (g *Guard) Keep() error {
	return os.WriteFile(g.keepFile(), nil, 0o600)
}

// Status reports what is known so far, and since when. GuardArmed's own
// since is when the countdown to the revert started.
func (g *Guard) Status() (status GuardStatus, since time.Time, err error) {
	path := filepath.Join(g.stateDir, "status")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return GuardNone, time.Time{}, nil
	}
	if err != nil {
		return GuardNone, time.Time{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return GuardNone, time.Time{}, nil // replaced or removed just now
	}
	return GuardStatus(strings.TrimSpace(string(data))), info.ModTime(), nil
}

// Close removes what the guard keeps on this side. The root half cleans up
// after itself, and is not stopped by this.
func (g *Guard) Close() {
	_ = os.RemoveAll(g.keepDir)
}
