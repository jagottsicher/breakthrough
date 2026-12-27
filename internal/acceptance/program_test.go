package acceptance

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestCommandLineOptions(t *testing.T) {
	for _, tc := range []struct {
		args       []string
		status     int
		says       string
		onlyErrors bool
	}{
		{[]string{"--help"}, 0, "breakthrough", false},
		{[]string{"-h"}, 0, "breakthrough", false},
		{[]string{"--version"}, 0, "breakthrough ", false},
		{[]string{"-v"}, 0, "breakthrough ", false},
		{[]string{"--no-such-option"}, 2, `unknown option "--no-such-option"`, true},
		{[]string{"-x"}, 2, `unknown option "-x"`, true},
		{[]string{"no/such/directory"}, 1, "no such file", true},
		{[]string{"a.txt"}, 1, "a.txt", true},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			w := newWorld(t, map[string]string{"a.txt": "one"})
			cmd := exec.Command(program, tc.args...)
			cmd.Dir, cmd.Env = w.work, w.env
			var stdout, stderr strings.Builder
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			_ = cmd.Run()
			if got := cmd.ProcessState.ExitCode(); got != tc.status {
				t.Errorf("exit status %d, want %d", got, tc.status)
			}
			said, silent := &stdout, &stderr
			if tc.onlyErrors {
				said, silent = &stderr, &stdout
			}
			if !strings.Contains(said.String(), tc.says) {
				t.Errorf("says %q, want %q in it", said, tc.says)
			}
			if silent.Len() > 0 {
				t.Errorf("also says %q in the wrong place", silent)
			}
			w.wantTree(map[string]string{"a.txt": "one"})
			if left := tree(t, w.home); len(left) > 0 {
				t.Errorf("left something behind: %q", left)
			}
		})
	}
}

// TestSignalsLeaveAUsableTerminal: a dropped connection or a kill ends the
// program, switches back from the full screen, and turns the mouse off.
func TestSignalsLeaveAUsableTerminal(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT} {
		t.Run(sig.String(), func(t *testing.T) {
			files := map[string]string{"a.txt": "one"}
			a := newWorld(t, files).open()
			a.must(a.cmd.Process.Signal(sig))
			a.wantExit(0)
			a.wantTree(files)
		})
	}
}

// TestQuitting asks first, and "no" means no.
func TestQuitting(t *testing.T) {
	files := map[string]string{"a.txt": "one"}
	for _, key := range []string{"q", "Ctrl+Q"} {
		t.Run(key, func(t *testing.T) {
			a := newWorld(t, files).open()
			for _, no := range []string{"Esc", "Enter"} {
				a.press(key)
				a.see("Quit breakthrough")
				a.press(no)
				a.notSee("Quit breakthrough")
			}
			a.press("Ctrl+C") // never quits
			a.lists("a.txt")
			a.press(key)
			a.choose("Quit breakthrough", "Quit breakthrough")
			a.wantExit(0)
			a.wantTree(files)
		})
	}
}

// TestStateIsPrivateAndInItsPlace is what keeps these tests, and every
// user's machine, clean: all state is private and in its documented place.
func TestStateIsPrivateAndInItsPlace(t *testing.T) {
	w := newWorld(t, map[string]string{"a.txt": "one"})
	w.config("log_level = actions")
	a := w.open()
	a.see("Important note") // the log's own place isn't writable: said once
	a.clickButton("OK")
	a.notSee("Important note")
	a.on("a.txt")
	a.press("d")
	a.lists()
	a.quit()
	for name := range tree(t, w.root) {
		top, _, _ := strings.Cut(name, "/")
		if (top == "tmp" || top == "run") && strings.Count(name, "/") > 0 && !strings.HasSuffix(name, "/") {
			t.Errorf("left behind: %s", name)
		}
	}
	var files int
	for name := range tree(t, w.home) {
		files++
		if !strings.HasPrefix(name, ".config/") && !strings.HasPrefix(name, ".local/") && !strings.HasPrefix(name, ".cache/") && name != ".bash_history" {
			t.Errorf("unexpected place: %s", name)
		}
		if !strings.HasPrefix(name, ".local/state/breakthrough/") {
			continue
		}
		info, err := os.Lstat(filepath.Join(w.home, name))
		w.must(err)
		if info.Mode().IsRegular() && info.Mode().Perm()&0o007 != 0 {
			t.Errorf("%s can be read by everybody: %v", name, info.Mode())
		}
	}
	if files == 0 {
		t.Error("no state in the test's own home directory: where did it go?")
	}
}

// TestOddStartDirectories: started somewhere unpleasant, it says so or
// shows what it can.
func TestOddStartDirectories(t *testing.T) {
	notRoot(t)
	t.Run("not readable", func(t *testing.T) {
		w := newWorld(t, map[string]string{"locked/": ""})
		w.must(os.Chmod(w.path("locked"), 0))
		a := w.start(100, 30, w.path("locked"))
		a.waitForExitOr("permission denied")
	})
	t.Run("removed meanwhile", func(t *testing.T) {
		w := newWorld(t, map[string]string{"dir/x": "x"})
		a := w.open(w.path("dir"))
		w.must(os.RemoveAll(w.path("dir")))
		a.press("z", "r")
		a.see("no such file")
		a.press("Esc", "g", "u")
		a.lists()
		a.quit()
	})
	t.Run("a link to a directory", func(t *testing.T) {
		w := newWorld(t, map[string]string{"dir/x": "x", "link": "-> dir"})
		a := w.open(w.path("link"))
		a.lists("x")
		a.quit()
	})
}

// waitForExitOr accepts either a program that ended with a message, or one
// that shows it.
func (a *app) waitForExitOr(message string) {
	a.t.Helper()
	select {
	case <-a.exited:
		if !strings.Contains(a.screen(), message) {
			a.t.Errorf("ended without saying %q", message)
		}
	default:
		if !a.hasExited() {
			a.see(message)
		}
	}
}
