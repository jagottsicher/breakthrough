package firewall

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// runUFWStatus/runNFTRuleset/runIPTablesSave are package-level swappable
// vars — the same "mockable exec wrapper" idiom internal/ui's own dirSize
// already uses — so DetectBackend and ReadSnapshot can be exercised by a
// test without a real ufw/nft/iptables binary ever needing to be present or
// runnable (root is required for several of these in practice). Each
// wraps its own Output() error through wrapExitError, so a real failure
// (most commonly a permission error — several of these do need root)
// surfaces its own real stderr text, not just Go's own bare "exit status
// N" — see wrapExitError's own doc comment for the real, reported gap
// this closes.
var (
	runUFWStatus = func() (string, error) {
		out, err := exec.Command(toolPath("ufw"), "status", "verbose").Output()
		return string(out), wrapExitError(err)
	}
	runNFTRuleset = func() ([]byte, error) {
		out, err := exec.Command(toolPath("nft"), "-j", "list", "ruleset").Output()
		return out, wrapExitError(err)
	}
	runIPTablesSave = func() (string, error) {
		out, err := exec.Command(toolPath("iptables-save")).Output()
		return string(out), wrapExitError(err)
	}
	lookPath = lookSbinPath

	// ufwConfPath says whether ufw is enabled, and unlike `ufw status` it
	// can be read without being root.
	ufwConfPath = "/etc/ufw/ufw.conf"
)

// lookSbinPath is exec.LookPath, plus the directories these tools really
// live in: many distributions leave them out of an ordinary user's $PATH,
// which must not look like "no firewall installed".
func lookSbinPath(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err == nil {
		return path, nil
	}
	for _, dir := range []string{"/usr/sbin", "/sbin", "/usr/local/sbin"} {
		if path, sbinErr := exec.LookPath(filepath.Join(dir, name)); sbinErr == nil {
			return path, nil
		}
	}
	return "", err
}

func toolPath(name string) string {
	path, err := lookSbinPath(name)
	if err != nil {
		return name // let exec report the missing tool itself
	}
	return path
}

// ufwEnabled reports whether ufw's own configuration turns it on.
func ufwEnabled() bool {
	data, err := os.ReadFile(ufwConfPath)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		if strings.EqualFold(strings.TrimSpace(key), "ENABLED") {
			return strings.EqualFold(strings.Trim(strings.TrimSpace(value), `"'`), "yes")
		}
	}
	return false
}

// wrapExitError enriches err with the failed command's own stderr, if
// any was captured — turning Go's own bare "exit status 4" (all
// *exec.ExitError.Error() ever says on its own) into something
// actually actionable, e.g. "exit status 4: iptables-save: Permission
// denied (you must be root)". A real, reported gap: every one of
// ufw/nft/iptables-save can fail this way when breakthrough isn't
// running as root, and the bare exit code alone gives no hint that
// permissions are the reason. cmd.Output() already populates
// ExitError.Stderr for exactly this (see os/exec's own doc comment on
// Cmd.Output) — this only has to surface it. Left unchanged for any
// other error (the binary itself missing or failing to start, where
// there is no stderr to add) or a clean nil.
func wrapExitError(err error) error {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if stderr := strings.TrimSpace(string(exitErr.Stderr)); stderr != "" {
			return fmt.Errorf("%w: %s", err, stderr)
		}
	}
	return err
}

// DetectBackend picks exactly one backend to read rules from, in this
// order:
//
//  1. UFW, if the "ufw" binary exists and reports "Status: active" — UFW is
//     itself only ever a front-end over nftables or iptables, so once it's
//     managing this host's rules, reading the layer underneath it would
//     show the exact same rules a second time, in less friendly shape.
//  2. nftables, if "nft" exists and its ruleset actually contains anything —
//     on a modern distro, "iptables" and "nftables" are two different
//     front-ends onto the very same underlying nftables ruleset (the
//     "iptables-nft" compatibility layer); preferring nft's own native JSON
//     view avoids relying on that compatibility translation.
//  3. iptables, if "iptables-save" exists — the legacy (non-nftables-backed)
//     case, or simply a system where nft itself isn't installed.
//  4. BackendNone if nothing above applies — no firewall this package
//     understands is actually active, not an error.
//
// err is what kept a better candidate from being checked, almost always
// "you need to be root". The answer is then only as good as what an
// unprivileged process can tell: BackendUFW is still certain (see
// ufwEnabled), anything after it is not.
func DetectBackend() (backend Backend, err error) {
	if _, lookErr := lookPath("ufw"); lookErr == nil {
		out, runErr := runUFWStatus()
		if (runErr == nil && UFWActive(out)) || (runErr != nil && ufwEnabled()) {
			return BackendUFW, runErr
		}
	}
	if _, lookErr := lookPath("nft"); lookErr == nil {
		out, runErr := runNFTRuleset()
		if runErr == nil && nftRulesetNonEmpty(out) {
			return BackendNFTables, nil
		}
		err = runErr
	}
	if _, lookErr := lookPath("iptables-save"); lookErr == nil {
		return BackendIPTables, err
	}
	return BackendNone, err
}

// nftRulesetNonEmpty reports whether data (nft -j list ruleset's raw JSON
// output) actually declares any table at all — an empty ruleset (no tables
// ever created) is nft's own default, indistinguishable from "not really in
// use" for this screen's purposes, so it falls through to the iptables
// check rather than claiming the nftables backend for an empty result. This
// checks for any table, not just rules ParseNFTRuleset itself understands,
// so an nftables setup with only a default-drop policy and no explicit
// rules still counts as "actually in use".
func nftRulesetNonEmpty(data []byte) bool {
	var doc struct {
		Nftables []struct {
			Table json.RawMessage `json:"table,omitempty"`
		} `json:"nftables"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return false
	}
	for _, item := range doc.Nftables {
		if item.Table != nil {
			return true
		}
	}
	return false
}
