// Package testhome keeps tests away from the real home directory. It is
// only ever imported by _test.go files.
package testhome

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Main runs m with HOME and every XDG base directory pointing into a
// temporary directory, and returns its exit code. For a package's own
// TestMain:
//
//	func TestMain(m *testing.M) { os.Exit(testhome.Main(m)) }
//
// Isolating single tests with t.Setenv is not enough: it is undone when
// the test ends, so a goroutine that outlives its test resolves the real
// path again. That once overwrote a developer's own connections.json.
func Main(m *testing.M) int {
	base, err := os.MkdirTemp("", "breakthrough-test-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot isolate $HOME:", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(base) }()

	for name, dir := range map[string]string{
		"HOME":            "home",
		"XDG_CONFIG_HOME": "config",
		"XDG_DATA_HOME":   "data",
		"XDG_STATE_HOME":  "state",
		"XDG_CACHE_HOME":  "cache",
		"XDG_RUNTIME_DIR": "run",
	} {
		path := filepath.Join(base, dir)
		err := os.Mkdir(path, 0o700)
		if err == nil {
			err = os.Setenv(name, path)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "cannot isolate $%s: %v\n", name, err)
			return 1
		}
	}
	// Neither the user's own agent nor a netrc kept somewhere else.
	_ = os.Unsetenv("SSH_AUTH_SOCK")
	_ = os.Unsetenv("NETRC")
	return m.Run()
}
