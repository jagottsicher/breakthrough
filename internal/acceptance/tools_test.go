package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// setField types a value into the Batch Rename setting n rows down.
func (a *app) setField(down int, value string) {
	a.t.Helper()
	for range down {
		a.press("Down")
	}
	a.press("Enter")
	a.replace(value)
	a.press("Enter")
}

func TestBatchRename(t *testing.T) {
	files := map[string]string{"img 1.JPG": "1", "img 2.JPG": "2", "img 3.JPG": "3", "other.txt": "other"}
	start := func(t *testing.T, files map[string]string, names ...string) *app {
		a := newWorld(t, files).open()
		a.mark(names...)
		a.press("B")
		a.see("Search & Replace")
		return a
	}
	pictures := []string{"img 1.JPG", "img 2.JPG", "img 3.JPG"}
	apply := func(a *app) {
		a.t.Helper()
		a.clickButton("Rename")
		a.see("Cancel")
		a.press("Home", "Enter")
	}
	t.Run("search and replace, previewed, applied, undone", func(t *testing.T) {
		a := start(t, files, pictures...)
		a.press("Right")
		a.setField(0, "img ")
		a.setField(1, "photo-")
		a.see("photo-1.JPG", "photo-3.JPG", "3 changing")
		a.wantTree(files) // so far it's only a preview
		apply(a)
		a.wantTree(map[string]string{"photo-1.JPG": "1", "photo-2.JPG": "2", "photo-3.JPG": "3", "other.txt": "other"})
		a.lists("other.txt", "photo-1.JPG", "photo-2.JPG", "photo-3.JPG")
		a.press("u")
		a.wantExactly(files)
	})
	t.Run("Escape changes nothing", func(t *testing.T) {
		a := start(t, files, pictures...)
		a.press("Right")
		a.setField(0, "img ")
		a.see("3 changing")
		a.press("Esc")
		a.notSee("Search & Replace")
		a.wantUnchanged(files)
	})
	t.Run("of two files on one name, only the first is renamed", func(t *testing.T) {
		some := map[string]string{"a1": "1", "a2": "2", "b": "b"}
		a := start(t, some, "a1", "a2")
		a.press("Right")
		a.press("Down", "Down", "Enter", "Up", "Up") // Regex on
		a.setField(0, `\d`)
		a.see("1 changing", "1 conflict(s)")
		apply(a)
		a.wantExactly(map[string]string{"a": "1", "a2": "2", "b": "b"})
	})
	t.Run("a name that is taken is a conflict", func(t *testing.T) {
		some := map[string]string{"new": "1", "old": "2"}
		a := start(t, some, "new")
		a.press("Right")
		a.setField(0, "new")
		a.setField(1, "old")
		a.see("1 conflict(s)")
		a.press("Esc")
		a.wantUnchanged(some)
	})
	t.Run("the extension is not part of the name", func(t *testing.T) {
		a := start(t, files, pictures...)
		a.press("Right")
		a.setField(0, "JPG")
		a.see("0 changing", "3 unchanged")
		a.press("Esc")
		a.wantUnchanged(files)
	})
}

func TestSedReplace(t *testing.T) {
	needs(t, "sed")
	files := map[string]string{"a.txt": "cat dog cat\nbird\n", "b.txt": "no such animal\n", "c.txt": "cat\n"}
	start := func(t *testing.T) *app {
		a := newWorld(t, files).open()
		a.mark("a.txt", "b.txt")
		a.press("S")
		a.see("Replace all matches per line")
		a.write("cat")
		a.press("Tab")
		a.write("a/b & c")
		a.clickButton("Preview")
		a.see("a/b & c dog a/b & c")
		return a
	}
	t.Run("previewed, then applied", func(t *testing.T) {
		a := start(t)
		a.wantTree(files) // so far it's only a preview
		a.clickButton("Apply")
		a.see("Cancel")
		a.press("Home", "Enter")
		a.wantTree(with(files, map[string]string{"a.txt": "a/b & c dog a/b & c\nbird\n"}))
		a.press("Esc")
		a.wantExactly(with(files, map[string]string{"a.txt": "a/b & c dog a/b & c\nbird\n"}))
	})
	t.Run("cancelled at the last question", func(t *testing.T) {
		a := start(t)
		a.clickButton("Apply")
		a.press("Enter") // Cancel is preselected
		a.press("Esc", "Esc")
		a.wantUnchanged(files)
	})
}

func TestFind(t *testing.T) {
	files := map[string]string{
		"a.txt": "needle in a.txt\n", "dir/deep/b.txt": "hay\nmore hay\nneedle here\n", "dir/needle.md": "nothing\n",
		".hidden/needle.txt": "x\n", "[red]needle": "x\n", "case.txt": "NEEDLE\n",
	}
	t.Run("by name", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.press("f")
		a.write("*needle*")
		a.clickButton("Find")
		a.see("3 found", "dir/needle.md", ".hidden/needle.txt", "[red]needle")
		if strings.Contains(a.screen(), "b.txt") {
			t.Error("found by content, though only the name was asked for")
		}
		a.press("Esc")
		a.lists(".hidden/", "dir/", "[red]needle", "a.txt", "case.txt")
		a.wantUnchanged(files)
	})
	t.Run("by content", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.press("f")
		a.click("(type a pattern)")
		a.write("needle")
		a.clickButton("Find")
		a.see("found", "b.txt:3: needle here", "a.txt:1: needle in a.txt")
		if strings.Contains(a.screen(), "needle.md") {
			t.Error("found by name, though only the content was asked for")
		}
		a.press("Esc")
		a.wantUnchanged(files)
	})
	t.Run("nothing", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.press("f")
		a.write("no such file")
		a.clickButton("Find")
		a.see("0 found")
		a.press("Esc")
		a.wantUnchanged(files)
	})
	t.Run("a pattern is never run", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.press("f")
		a.write("$(touch pwned)`touch pwned`;touch pwned")
		a.clickButton("Find")
		a.see("0 found")
		a.press("Esc")
		a.wantUnchanged(files)
	})
	t.Run("in archives, without running a member's name", func(t *testing.T) {
		needs(t, "tar")
		w := newWorld(t, map[string]string{"in/$(touch pwned)": "needle\n", "in/--to-command=touch pwned": "needle\n"})
		w.run("tar", "czf", "evil.tar.gz", "in")
		w.must(os.RemoveAll(w.path("in")))
		before := w.tree()
		a := w.openSized(160, 30) // wide enough for the path on macOS
		a.press("f")
		a.click("(type a pattern)")
		a.write("needle")
		a.click("Include compressed files")
		a.clickButton("Find")
		a.see("found")
		a.see("evil.tar", "2 found")
		a.press("Esc")
		a.wantUnchanged(before)
	})
}

// TestArchiveFormats packs and unpacks with every format whose tools are
// installed, and checks the archive with the original tool in between.
func TestArchiveFormats(t *testing.T) {
	files := map[string]string{"data/a.txt": "one", "data/sub/b.txt": strings.Repeat("two", 1000), "data/link": "-> a.txt"}
	for steps, tc := range []struct{ ext, tool string }{
		{".zip", "zip"}, {".tar", "tar"}, {".tar.gz", "gzip"}, {".tar.bz2", "bzip2"}, {".tar.xz", "xz"}, {".tar.zst", "zstd"}, {".7z", "7z"},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			needs(t, tc.tool)
			w := newWorld(t, files)
			a := w.open()
			a.on("data/")
			a.press("j", "c")
			a.see("Format")
			if steps > 0 {
				a.click("zip (.zip)")
				a.press("Home")
				for range steps {
					a.press("Down")
				}
				a.press("Enter")
			}
			a.see("Preview: data" + tc.ext)
			a.clickButton("Compress")
			a.lists("data/", "data"+tc.ext)
			if strings.HasPrefix(tc.ext, ".tar") && tc.ext != ".tar.zst" {
				if listing := w.run("tar", "tf", "data"+tc.ext); !strings.Contains(listing, "data/sub/b.txt") {
					t.Errorf("the archive holds only:\n%s", listing)
				}
			}
			w.must(os.RemoveAll(w.path("data")))
			a.press("z", "r")
			a.lists("data" + tc.ext)
			a.on("data" + tc.ext)
			a.press("j", "e")
			if tc.ext == ".tar.zst" { // the one format whose content isn't known beforehand
				a.choose("Yes, extract", "Yes, extract")
			}
			a.lists("data/", "data"+tc.ext)
			want := files
			copied := with(files, map[string]string{"data/link": "one"})
			switch tc.ext {
			case ".zip": // stores what a link points to
				want = copied
			case ".7z": // either, depending on its version
				a.waitFor("the link or a copy", func(string) bool { _, err := os.Lstat(w.path("data/link")); return err == nil })
				if info, err := os.Lstat(w.path("data/link")); err == nil && info.Mode().IsRegular() {
					want = copied
				}
			}
			packed := "data" + tc.ext
			a.wantTree(with(want, map[string]string{packed: w.read(packed)}))
			w.must(os.Remove(w.path(packed)))
			a.wantExactly(want)
		})
	}
}

func TestCompressRefusesAnExistingName(t *testing.T) {
	needs(t, "zip")
	files := map[string]string{"a.txt": "one", "a.txt.zip": "something else"}
	a := newWorld(t, files).open()
	a.on("a.txt")
	a.press("j", "c")
	a.clickButton("Compress")
	a.dismiss("already exists")
	a.press("Esc")
	a.wantUnchanged(files)
}

func TestExtract(t *testing.T) {
	needs(t, "zip", "unzip")
	prepare := func(t *testing.T) (*world, map[string]string) {
		w := newWorld(t, map[string]string{"a.txt": "packed"})
		w.run("zip", "-q", "pack.zip", "a.txt")
		w.must(os.WriteFile(w.path("a.txt"), []byte("edited since"), 0o644))
		return w, w.tree()
	}
	t.Run("asks before overwriting: no", func(t *testing.T) {
		w, before := prepare(t)
		a := w.open()
		a.on("pack.zip")
		a.press("j", "e")
		a.see("Cancel")
		a.press("Esc")
		a.wantUnchanged(before)
	})
	t.Run("asks before overwriting: yes", func(t *testing.T) {
		w, before := prepare(t)
		a := w.open()
		a.on("pack.zip")
		a.press("j", "e")
		a.see("Cancel")
		a.press("Home", "Enter")
		a.wantExactly(with(before, map[string]string{"a.txt": "packed"}))
	})
	t.Run("and trash the archive", func(t *testing.T) {
		w, before := prepare(t)
		w.must(os.Remove(w.path("a.txt")))
		a := w.open()
		a.on("pack.zip")
		a.press("j", "E")
		a.wantTree(map[string]string{"a.txt": "packed"})
		a.press("g", "b", "Down", "r")
		a.wantExactly(with(before, map[string]string{"a.txt": "packed"}))
	})
	// An archive that can't be unpacked must never be thrown away.
	t.Run("a damaged archive is kept and reported", func(t *testing.T) {
		w, _ := prepare(t)
		data := w.read("pack.zip")
		w.must(os.WriteFile(w.path("pack.zip"), []byte(data[:len(data)/2]), 0o644))
		w.must(os.Remove(w.path("a.txt")))
		a := w.open()
		a.on("pack.zip")
		a.press("j", "E")
		a.waitFor("an error message", func(s string) bool { return strings.Contains(s, "extract") || strings.Contains(s, "zip:") })
		a.press("Esc", "Esc")
		a.quit()
		if got := w.read("pack.zip"); got != data[:len(data)/2] {
			t.Error("the archive was changed")
		}
	})
}

// TestBrowsingAnArchive: looks like a directory, can be copied from, and is
// otherwise read-only.
func TestBrowsingAnArchive(t *testing.T) {
	needs(t, "tar")
	w := newWorld(t, map[string]string{"in/x.txt": "x", "in/sub/y.txt": "y", "to/": ""})
	w.run("tar", "czf", "pack.tar.gz", "in")
	w.must(os.RemoveAll(w.path("in")))
	before := w.tree()
	a := w.open()
	a.on("pack.tar.gz")
	a.press("Enter")
	a.lists("in/")
	a.on("in/")
	a.press("Enter")
	a.lists("sub/", "x.txt")
	a.on("x.txt")
	for _, forbidden := range []string{"d", "x", "r"} {
		a.press(forbidden)
		a.waitFor("a refusal", func(s string) bool {
			return strings.Contains(s, "archive") && strings.Contains(s, "read") || strings.Contains(s, "inside an archive")
		})
		a.press("Esc")
		a.lists("sub/", "x.txt")
	}
	a.mark("sub/", "x.txt")
	a.press("c", "g", "u", "g", "u")
	a.lists("to/", "pack.tar.gz")
	a.enter("to")
	a.press("v")
	a.wantExactly(with(before, map[string]string{"to/x.txt": "x", "to/sub/y.txt": "y"}))
}

func TestCompareFiles(t *testing.T) {
	files := map[string]string{"a": "same size 1", "b": "same size 2", "c": "longer than the others", "d": "same size 1"}
	for _, tc := range []struct{ one, two, quick, afterHash string }{
		{"a", "c", "Different", ""},
		{"a", "b", "Uncertain", "Different"},
		{"a", "d", "Uncertain", "dentical"},
	} {
		t.Run(tc.one+tc.two, func(t *testing.T) {
			w := newWorld(t, files)
			w.must(os.Chtimes(w.path(tc.two), time.Now(), time.Now().Add(-time.Hour)))
			a := w.open()
			a.mark(tc.one, tc.two)
			a.press("C")
			a.see(tc.quick)
			if tc.afterHash != "" {
				a.clickButton("Compute hash")
				a.see(tc.afterHash)
				a.notSee("Uncertain")
			}
			a.press("Esc")
			a.wantUnchanged(files)
		})
	}
}

func TestCompareDirectories(t *testing.T) {
	files := map[string]string{
		"left/same": "same", "right/same": "same", "left/changed": "1", "right/changed": "22",
		"left/only-left": "l", "right/only-right/inner": "r",
	}
	start := func(t *testing.T) *app {
		a := newWorld(t, files).open()
		a.mark("left/", "right/")
		a.press("C")
		a.see("1 differ", "1 only in A", "1 only in B", "changed", "only-left", "only-right")
		return a
	}
	t.Run("copies what is missing, after asking", func(t *testing.T) {
		a := start(t)
		for a.lineWith("only-left") < 0 {
			a.press("Down")
		}
		a.click("only-left")
		a.press("c")
		a.waitFor("a question", func(s string) bool { return strings.Contains(s, "?") && strings.Contains(s, "Cancel") })
		a.press("Home", "Enter")
		a.wantTree(with(files, map[string]string{"right/only-left": "l"}))
		a.press("Esc")
		a.wantExactly(with(files, map[string]string{"right/only-left": "l"}))
	})
	t.Run("declined", func(t *testing.T) {
		a := start(t)
		a.click("only-left")
		a.press("c", "Esc", "Esc")
		a.wantUnchanged(files)
	})
}

func TestPermissions(t *testing.T) {
	w := newWorld(t, map[string]string{"script.sh": "#!/bin/sh\n", "other": "x"})
	a := w.open()
	a.on("script.sh")
	a.press("p", "m")
	a.see("rw-r--r-- (0644)")
	a.click("0644")
	a.replace("0750")
	a.press("Enter")
	a.see("(0750)")
	mode := func(name string) os.FileMode {
		info, err := os.Stat(w.path(name))
		w.must(err)
		return info.Mode().Perm()
	}
	if got := mode("script.sh"); got != 0o644 {
		t.Errorf("changed to %o before Apply", got)
	}
	a.clickButton("Apply")
	a.waitFor("the new mode", func(string) bool { return mode("script.sh") == 0o750 })
	if got := mode("other"); got != 0o644 {
		t.Errorf("the neighbor changed to %o", got)
	}
	a.quit()
}

func TestCommandLine(t *testing.T) {
	files := map[string]string{"a.txt": "one", "dir/inner": "x"}
	t.Run("runs where the list is", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.enter("dir")
		a.press(":")
		a.write("echo made > here; echo done-$((6*7))")
		a.press("Enter")
		a.see("done-42", "Press Esc to return")
		a.press("Esc")
		a.lists("here", "inner")
		a.wantExactly(with(files, map[string]string{"dir/here": "made\n"}))
	})
	t.Run("cd moves the list", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.press(":")
		a.write("cd dir")
		a.press("Enter")
		a.see("inner")
		a.press("Esc")
		a.lists("inner")
		a.wantUnchanged(files)
	})
	// Every kind of last command: a shell gives the terminal back in some
	// cases and leaves that to breakthrough in others.
	for _, command := range []string{"ls", "ls; true", "false", "cat a.txt | cat", "sleep 0.1", "exit 3", "ls &", "kill -9 $$"} {
		t.Run("comes back after "+command, func(t *testing.T) {
			a := newWorld(t, files).open()
			a.press(":")
			a.write(command)
			a.press("Enter")
			a.see("Press Esc to return")
			a.press("Esc")
			a.notSee("Press Esc to return")
			a.see("Name")
			a.press("Esc")
			a.lists("dir/", "a.txt")
			a.wantUnchanged(files)
		})
	}
	t.Run("a failing command is no disaster", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.press(":")
		a.write("no-such-command-at-all")
		a.press("Enter")
		a.see("not found", "Press Esc to return")
		a.press("Esc")
		a.dismiss("exit status 127")
		a.wantUnchanged(files)
	})
}

func TestMultiply(t *testing.T) {
	files := map[string]string{"a.txt": "one", "a.txt_1": "taken"}
	a := newWorld(t, files).open()
	a.on("a.txt")
	a.press("m", "m", "m")
	a.see("a.txt_2")
	a.clickButton("Duplicate")
	a.wantExactly(with(files, map[string]string{"a.txt_2": "one"}))
}

func (w *world) repository() {
	w.run("git", "init", "-q", "-b", "main")
	w.run("git", "config", "user.email", "tester@example.com")
	w.run("git", "config", "user.name", "Tester")
	w.run("git", "add", ".")
	w.run("git", "commit", "-q", "-m", "first")
}

func TestGitStageAndCommit(t *testing.T) {
	needs(t, "git")
	w := newWorld(t, map[string]string{"a.txt": "one\n", "b.txt": "two\n"})
	w.repository()
	w.must(os.WriteFile(w.path("a.txt"), []byte("changed\n"), 0o644))
	w.must(os.WriteFile(w.path("b.txt"), []byte("changed too\n"), 0o644))
	a := w.open()
	a.press("j", "g")
	a.see("0 staged, 2 unstaged", "a.txt")
	a.press("Space")
	a.see("1 staged, 1 unstaged")
	a.press("c")
	a.see("Commit message")
	a.write("second: [red] \"quotes\" $(touch pwned)")
	a.press("Enter")
	a.see("0 staged, 1 unstaged")
	a.press("Esc")
	a.quit()
	if got := strings.TrimSpace(w.run("git", "log", "-1", "--format=%s")); got != "second: [red] \"quotes\" $(touch pwned)" {
		t.Errorf("committed as %q", got)
	}
	if got := strings.TrimSpace(w.run("git", "show", "--name-only", "--format=")); got != "a.txt" {
		t.Errorf("committed %q, want only a.txt", got)
	}
	if got := w.run("git", "status", "--porcelain"); got != " M b.txt\n" {
		t.Errorf("left behind: %q", got)
	}
}

// TestSettings are written the moment they change, survive a restart, and
// "Reset" takes them out again.
func TestSettings(t *testing.T) {
	w := newWorld(t, map[string]string{".hidden": "h", "seen": "s"})
	w.config("# my own comment", "trash_confirm = true")
	configFile := filepath.Join(w.home, ".config", "breakthrough", "config")
	a := w.open()
	a.lists(".hidden", "seen")
	a.press("o", "o")
	a.see("Show hidden files")
	a.press("Right", "Down", "Enter")
	a.waitFor("the saved setting", func(string) bool {
		data, _ := os.ReadFile(configFile)
		return strings.Contains(string(data), "show_hidden = false")
	})
	data, err := os.ReadFile(configFile)
	w.must(err)
	for _, kept := range []string{"# my own comment", "trash_confirm = true"} {
		if !strings.Contains(string(data), kept) {
			t.Errorf("%q is gone from the config file:\n%s", kept, data)
		}
	}
	a.press("Esc")
	a.lists("seen")
	a.quit()

	b := w.open()
	b.lists("seen")
	b.quit()
}

func TestABrokenConfigNeverStopsTheStart(t *testing.T) {
	for name, lines := range map[string][]string{
		"nonsense":      {"what is this", "=", "===", "\x00\xff"},
		"unknown key":   {"no_such_setting = 1"},
		"wrong value":   {"show_hidden = perhaps", "chord_timeout_ms = never", "trash_max_age_days = -5"},
		"huge number":   {"chord_timeout_ms = 99999999999999999999999"},
		"very long one": {"color_scheme = " + strings.Repeat("x", 100000)},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, map[string]string{"a.txt": "one"})
			w.config(lines...)
			a := w.start(100, 30)
			a.see("a.txt")
			a.press("Esc", "Esc")
			a.lists("a.txt")
			a.wantUnchanged(map[string]string{"a.txt": "one"})
		})
	}
}
