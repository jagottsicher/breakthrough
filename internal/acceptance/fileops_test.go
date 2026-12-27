package acceptance

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDeleteForGoodCanBeCancelled(t *testing.T) {
	files := map[string]string{"a.txt": "one", "b.txt": "two"}
	for name, cancel := range map[string]func(*app){
		"Escape":          func(a *app) { a.press("Esc") },
		"stray Enter":     func(a *app) { a.press("Enter") },
		"choosing Cancel": func(a *app) { a.choose("Yes, delete permanently", "Cancel") },
		"Ctrl+C":          func(a *app) { a.press("Ctrl+C") },
	} {
		t.Run(name, func(t *testing.T) {
			a := newWorld(t, files).open()
			a.on("a.txt")
			a.press("D")
			a.see(`Permanently delete "a.txt"?`)
			cancel(a)
			a.notSee("Permanently delete")
			a.lists("a.txt", "b.txt")
			a.wantUnchanged(files)
		})
	}
}

func TestDeleteForGoodAnnouncesHowMuch(t *testing.T) {
	files := map[string]string{"dir/1": "1", "dir/2": "2", "dir/sub/3": "3", "x": "x", "y": "y", "z": "z"}
	t.Run("directory", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.on("dir/")
		a.press("D")
		a.see(`Permanently delete "dir" and 4 items inside it?`)
		a.press("Esc")
		a.wantUnchanged(files)
	})
	t.Run("selection", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.mark("x", "z")
		a.on("y") // the cursor is elsewhere: only the marks count
		a.press("D")
		a.see("Permanently delete 2 selected items?")
		a.choose("Yes, delete permanently", "Yes, delete permanently")
		a.wantExactly(with(files, map[string]string{"x": gone, "z": gone}))
	})
}

// TestBulkActionsUseTheMarksNotTheCursor is the promise behind every bulk
// action: the checked selection if there is one.
func TestBulkActionsUseTheMarksNotTheCursor(t *testing.T) {
	files := map[string]string{"a": "a", "b": "b", "c": "c", "d": "d", "to/": ""}
	for name, tc := range map[string]struct {
		act  func(*app)
		want map[string]string
	}{
		"copy":  {func(a *app) { a.press("c"); a.enter("to"); a.press("v") }, map[string]string{"to/a": "a", "to/c": "c"}},
		"cut":   {func(a *app) { a.press("x"); a.enter("to"); a.press("v") }, map[string]string{"to/a": "a", "to/c": "c", "a": gone, "c": gone}},
		"trash": {func(a *app) { a.press("d") }, map[string]string{"a": gone, "c": gone}},
	} {
		t.Run(name, func(t *testing.T) {
			a := newWorld(t, files).open()
			a.mark("a", "c")
			a.on("b")
			tc.act(a)
			a.wantExactly(with(files, tc.want))
		})
	}
}

// TestPasteConflictFile goes through every answer the user guide documents,
// for a file of the same name.
func TestPasteConflictFile(t *testing.T) {
	const first = "Overwrite"
	older, newer := time.Now().Add(-time.Hour), time.Now()
	for _, tc := range []struct {
		answer    string
		source    string
		sourceAge time.Time
		targetAge time.Time
		want      string
	}{
		{"Overwrite", "new", newer, older, "new"},
		{"Overwrite", "new", older, newer, "new"},
		{"Overwrite", "", newer, older, ""},
		{"Overwrite all", "new", newer, older, "new"},
		{"Skip", "new", newer, older, "old"},
		{"Skip all", "new", newer, older, "old"},
		{"Overwrite all if source is newer", "new", newer, older, "new"},
		{"Overwrite all if source is newer", "new", older, newer, "old"},
		{"Overwrite all if source is not empty", "new", older, newer, "new"},
		{"Overwrite all if source is not empty", "", newer, older, "old"},
	} {
		for _, key := range []string{"c", "x"} {
			t.Run(tc.answer+"/"+key+"/"+tc.source+" "+tc.want, func(t *testing.T) {
				files := map[string]string{"a.txt": tc.source, "to/a.txt": "old", "to/other.txt": "other"}
				w := newWorld(t, files)
				w.must(os.Chtimes(w.path("a.txt"), tc.sourceAge, tc.sourceAge))
				w.must(os.Chtimes(w.path("to/a.txt"), tc.targetAge, tc.targetAge))
				a := w.open()
				a.on("a.txt")
				a.press(key)
				a.enter("to")
				a.press("v")
				a.see(`"a.txt" already exists in this folder.`)
				a.choose(first, tc.answer)
				a.notSee("already exists")
				want := with(files, map[string]string{"to/a.txt": tc.want})
				if key == "x" && tc.want == tc.source {
					delete(want, "a.txt") // moved; a skipped one stays
				}
				a.wantExactly(want)
			})
		}
	}
}

func TestPasteConflictEscapeNeverOverwrites(t *testing.T) {
	files := map[string]string{"a.txt": "new", "to/a.txt": "old"}
	for name, press := range map[string]string{"Escape": "Esc", "stray Enter": "Enter", "stray Space": "Space"} {
		for _, key := range []string{"c", "x"} {
			t.Run(name+"/"+key, func(t *testing.T) {
				a := newWorld(t, files).open()
				a.on("a.txt")
				a.press(key)
				a.enter("to")
				a.press("v")
				a.see("already exists")
				a.press(press)
				a.notSee("already exists")
				a.wantUnchanged(files)
			})
		}
	}
}

// TestPasteConflictDirectory: Overwrite makes the destination identical,
// Merge keeps what only exists there.
func TestPasteConflictDirectory(t *testing.T) {
	files := map[string]string{
		"site/index": "clean", "site/sub/new": "new",
		"to/site/index": "hacked", "to/site/evil": "evil", "to/site/sub/kept": "kept",
	}
	merged := map[string]string{"to/site/index": "clean", "to/site/sub/new": "new"}
	replaced := with(merged, map[string]string{"to/site/evil": gone, "to/site/sub/kept": gone})
	replaced["to/site/evil"], replaced["to/site/sub/kept"] = gone, gone
	for answer, changes := range map[string]map[string]string{
		"Overwrite":                       replaced,
		"Overwrite all":                   replaced,
		"Merge into existing folder":      merged,
		"Merge all into existing folders": merged,
		"Skip":                            {},
	} {
		for _, key := range []string{"c", "x"} {
			t.Run(answer+"/"+key, func(t *testing.T) {
				a := newWorld(t, files).open()
				a.on("site/")
				a.press(key)
				a.enter("to")
				a.press("v")
				a.see(`"site" already exists`)
				a.choose("Overwrite", answer)
				a.notSee("already exists")
				want := with(files, changes)
				if key == "x" && answer != "Skip" {
					want = with(want, map[string]string{"site/index": gone, "site/sub/new": gone})
				}
				a.wantExactly(want)
			})
		}
	}
}

// TestPasteConflictForEach: "all" answers for the rest, the others don't.
func TestPasteConflictForEach(t *testing.T) {
	files := map[string]string{}
	for _, n := range []string{"1", "2", "3"} {
		files[n], files["to/"+n] = "new"+n, "old"+n
	}
	files["4"] = "new4"
	start := func(t *testing.T) *app {
		a := newWorld(t, files).open()
		a.mark("1", "2", "3", "4")
		a.press("c")
		a.enter("to")
		a.press("v")
		a.see("already exists")
		return a
	}
	t.Run("Overwrite all", func(t *testing.T) {
		a := start(t)
		a.choose("Overwrite", "Overwrite all")
		a.wantExactly(with(files, map[string]string{"to/1": "new1", "to/2": "new2", "to/3": "new3", "to/4": "new4"}))
	})
	t.Run("Skip all", func(t *testing.T) {
		a := start(t)
		a.choose("Overwrite", "Skip all")
		a.wantExactly(with(files, map[string]string{"to/4": "new4"}))
	})
	t.Run("one by one", func(t *testing.T) {
		a := start(t)
		want := map[string]string{"to/4": "new4"}
		for i, answer := range []string{"Overwrite", "Skip", "Overwrite"} {
			asked := ""
			a.waitFor("the next question", func(s string) bool {
				for _, n := range []string{"1", "2", "3"} {
					if _, done := want["to/"+n]; !done && strings.Contains(s, `"`+n+`" already exists`) {
						asked = n
						return true
					}
				}
				return false
			})
			if want["to/"+asked] = "old" + asked; answer == "Overwrite" {
				want["to/"+asked] = "new" + asked
			}
			a.choose("Overwrite", answer)
			if i == 2 {
				a.notSee("already exists")
			}
		}
		a.wantExactly(with(files, want))
	})
}

// TestImpossiblePastes are refused before anything is touched.
func TestImpossiblePastes(t *testing.T) {
	files := map[string]string{"dir/sub/file": "content", "a.txt": "one"}
	for _, key := range []string{"c", "x"} {
		t.Run("into the same directory/"+key, func(t *testing.T) {
			a := newWorld(t, files).open()
			a.on("a.txt")
			a.press(key, "v")
			a.dismiss("source and destination are the same")
			a.wantUnchanged(files)
		})
		t.Run("a directory into itself/"+key, func(t *testing.T) {
			a := newWorld(t, files).open()
			a.on("dir/")
			a.press(key)
			a.enter("dir")
			a.press("v")
			a.dismiss("one is inside")
			a.wantUnchanged(files)
		})
		t.Run("a directory into its own subdirectory/"+key, func(t *testing.T) {
			a := newWorld(t, files).open()
			a.on("dir/")
			a.press(key)
			a.enter("dir")
			a.enter("sub")
			a.press("v")
			a.dismiss("one is inside")
			a.wantUnchanged(files)
		})
	}
	t.Run("replacing a directory with something inside it", func(t *testing.T) {
		nested := map[string]string{"project/project/inner": "inner", "project/outer": "outer"}
		for _, key := range []string{"c", "x"} {
			t.Run(key, func(t *testing.T) {
				a := newWorld(t, nested).open()
				a.enter("project")
				a.on("project/")
				a.press(key, "g", "u", "v")
				a.see("already exists")
				a.choose("Overwrite", "Overwrite")
				a.dismiss("which is inside it")
				a.wantUnchanged(nested)
			})
		}
	})
}

func notRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root may do everything")
	}
}

// TestFailuresAreShownAndHarmless: whatever can't be done says so, and
// leaves everything where it was.
func TestFailuresAreShownAndHarmless(t *testing.T) {
	notRoot(t)
	files := map[string]string{"dir/file": "content", "a.txt": "one", "locked/kept": "kept"}
	for name, tc := range map[string]struct {
		lock string
		mode os.FileMode
		act  func(*app)
		says string
	}{
		"copy into a read-only directory": {"locked", 0o500, func(a *app) { a.on("a.txt"); a.press("c"); a.enter("locked"); a.press("v") }, "permission denied"},
		"move into a read-only directory": {"locked", 0o500, func(a *app) { a.on("a.txt"); a.press("x"); a.enter("locked"); a.press("v") }, "permission denied"},
		"copy an unreadable file":         {"a.txt", 0o000, func(a *app) { a.on("a.txt"); a.press("c"); a.enter("dir"); a.press("v") }, "permission denied"},
		"trash from a read-only directory": {"locked", 0o500, func(a *app) {
			a.enter("locked")
			a.on("kept")
			a.press("d")
		}, "permission denied"},
		"delete from a read-only directory": {"locked", 0o500, func(a *app) {
			a.enter("locked")
			a.on("kept")
			a.press("D")
			a.choose("Yes, delete permanently", "Yes, delete permanently")
		}, "permission denied"},
		"rename in a read-only directory": {"locked", 0o500, func(a *app) {
			a.enter("locked")
			a.on("kept")
			a.press("r")
			a.replace("other")
			a.press("Enter")
		}, "permission denied"},
		"new file in a read-only directory": {"locked", 0o500, func(a *app) {
			a.enter("locked")
			a.press("m", "f")
			a.write("new")
			a.press("Enter")
		}, "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, files)
			w.must(os.Chmod(w.path(tc.lock), tc.mode))
			a := w.open()
			tc.act(a)
			a.dismiss(tc.says)
			a.press("q")
			a.choose("Quit breakthrough", "Quit breakthrough")
			a.wantExit(0)
			w.must(os.Chmod(w.path(tc.lock), 0o700))
			if diff := differences(w.tree(), withDirs(files)); len(diff) > 0 {
				t.Errorf("not harmless:\n  %s", strings.Join(diff, "\n  "))
			}
		})
	}
}

// TestCopyKeepsWhatMatters: permissions, modification time, and links.
func TestCopyKeepsWhatMatters(t *testing.T) {
	w := newWorld(t, map[string]string{"dir/script": "#!/bin/sh\n", "dir/link": "-> script", "dir/broken": "-> nowhere", "to/": ""})
	old := time.Date(2020, 2, 29, 12, 0, 0, 0, time.Local)
	w.must(os.Chmod(w.path("dir/script"), 0o751))
	w.must(os.Chtimes(w.path("dir/script"), old, old))
	a := w.open()
	a.on("dir/")
	a.press("c")
	a.enter("to")
	a.press("v")
	a.wantExactly(map[string]string{
		"dir/script": "#!/bin/sh\n", "dir/link": "-> script", "dir/broken": "-> nowhere",
		"to/dir/script": "#!/bin/sh\n", "to/dir/link": "-> script", "to/dir/broken": "-> nowhere",
	})
	info, err := os.Stat(w.path("to/dir/script"))
	w.must(err)
	if info.Mode().Perm() != 0o751 || !info.ModTime().Equal(old) {
		t.Errorf("copied with mode %v and time %v", info.Mode(), info.ModTime())
	}
}

func TestPasteFollowingSymlinks(t *testing.T) {
	files := map[string]string{"real": "content", "link": "-> real", "to/": ""}
	start := func(t *testing.T) *app {
		a := newWorld(t, files).open()
		a.on("link")
		a.press("c")
		a.enter("to")
		return a
	}
	t.Run("v copies the link", func(t *testing.T) {
		a := start(t)
		a.press("v")
		a.wantExactly(with(files, map[string]string{"to/link": "-> real"}))
	})
	t.Run("V asks, then copies the content", func(t *testing.T) {
		a := start(t)
		a.press("V")
		a.see("Cancel")
		a.press("Home", "Enter")
		a.wantExactly(with(files, map[string]string{"to/link": "content"}))
	})
	t.Run("V declined", func(t *testing.T) {
		a := start(t)
		a.press("V")
		a.see("Cancel")
		a.press("Esc")
		a.notSee("Cancel")
		a.wantUnchanged(files)
	})
}

func TestBigTree(t *testing.T) {
	files := map[string]string{"to/": "", "big": strings.Repeat("0123456789abcdef", 1<<16)}
	for i := range 300 {
		files["many/"+strings.Repeat("d/", i%7)+"f"+strings.Repeat("x", i)[:i%200]+string(rune('a'+i%26))] = strings.Repeat("y", i*37)
	}
	w := newWorld(t, files)
	before := w.tree()
	a := w.open()
	a.mark("many/", "big")
	a.press("c")
	a.enter("to")
	a.press("v")
	want := maps.Clone(before)
	for name, content := range before {
		if !strings.HasPrefix(name, "to/") {
			want["to/"+name] = content
		}
	}
	a.wantExactly(want)
}

func TestTrash(t *testing.T) {
	files := map[string]string{"a.txt": "one", "b.txt": "two", "dir/file": "three"}
	t.Run("restore onto a new file asks", func(t *testing.T) {
		for answer, want := range map[string]string{"Overwrite": "one", "Skip": "newer"} {
			t.Run(answer, func(t *testing.T) {
				a := newWorld(t, files).open()
				a.on("a.txt")
				a.press("d")
				a.lists("dir/", "b.txt")
				a.add(map[string]string{"a.txt": "newer"})
				a.press("g", "b", "Down", "r")
				a.see("already exists")
				a.choose("Overwrite", answer)
				a.notSee("already exists")
				a.wantExactly(with(files, map[string]string{"a.txt": want}))
			})
		}
	})
	t.Run("the same name twice", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.on("a.txt")
		a.press("d")
		a.lists("dir/", "b.txt")
		a.add(map[string]string{"a.txt": "second"})
		a.press("z", "r")
		a.on("a.txt")
		a.press("d")
		a.lists("dir/", "b.txt")
		a.press("g", "b")
		a.waitFor("both in the trash", func(string) bool { return len(a.entries()) == 2 })
	})
	t.Run("restore brings back a directory that is gone", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.enter("dir")
		a.on("file")
		a.press("d")
		a.lists()
		a.press("g", "u")
		a.must(os.Remove(a.path("dir")))
		a.press("g", "b", "Down", "r")
		a.wantExactly(files)
	})
	t.Run("emptying it", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.mark("a.txt", "dir/")
		a.press("d")
		a.lists("b.txt")
		a.press("g", "b")
		a.waitFor("both in the trash", func(string) bool { return len(a.entries()) == 2 })
		a.press("D")
		a.see("Permanently empty the trash (2 items)?")
		a.press("Enter") // Cancel is preselected
		a.notSee("Permanently empty")
		a.waitFor("both still in the trash", func(string) bool { return len(a.entries()) == 2 })
		a.press("D")
		a.choose("Yes, delete permanently", "Yes, delete permanently")
		a.lists()
		a.quit()
		for name := range tree(t, a.home) {
			if strings.HasSuffix(name, "a.txt") || strings.HasSuffix(name, "dir/") || strings.HasSuffix(name, "/file") {
				t.Errorf("still there: %s", name)
			}
		}
	})
	t.Run("asks first if told to", func(t *testing.T) {
		w := newWorld(t, files)
		w.config("trash_confirm = true")
		a := w.open()
		a.on("a.txt")
		a.press("d")
		a.see("Trash?")
		a.press("Enter")
		a.notSee("Trash?")
		a.wantUnchanged(files)
	})
	t.Run("Delete key", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.on("a.txt")
		a.press("Delete")
		a.wantExactly(with(files, map[string]string{"a.txt": gone}))
	})
}

func TestNewFileAndDirectory(t *testing.T) {
	files := map[string]string{"a.txt": "one", "dir/": ""}
	for name, tc := range map[string]struct {
		chord, typed string
		want         map[string]string // nil: refused
	}{
		"file":                     {"f", "new.txt", map[string]string{"new.txt": ""}},
		"directory":                {"d", "new", map[string]string{"new/": ""}},
		"file that exists":         {"f", "a.txt", nil},
		"directory that exists":    {"d", "dir", nil},
		"directory named as file":  {"d", "a.txt", nil},
		"file in another place":    {"f", "dir/x", nil},
		"file outside":             {"f", "../x", nil},
		"file without a name":      {"f", "", nil},
		"directory without a name": {"d", "", nil},
		"the directory itself":     {"f", ".", nil},
		"the parent directory":     {"d", "..", nil},
	} {
		t.Run(name, func(t *testing.T) {
			a := newWorld(t, files).open()
			a.press("m", tc.chord)
			a.see(map[string]string{"f": "New file:", "d": "New directory:"}[tc.chord])
			a.write(tc.typed)
			a.press("Enter")
			if tc.want != nil {
				a.wantExactly(with(files, tc.want))
				return
			}
			a.press("Esc", "Esc")
			a.wantUnchanged(files)
		})
	}
}

func TestRename(t *testing.T) {
	files := map[string]string{"a.txt": "one", "b.txt": "two", "dir/x": "x"}
	for name, tc := range map[string]struct {
		from, to string
		want     map[string]string
	}{
		"file":               {"a.txt", "c.txt", map[string]string{"a.txt": gone, "c.txt": "one"}},
		"directory":          {"dir/", "folder", map[string]string{"dir/x": gone, "folder/x": "x"}},
		"only upper case":    {"a.txt", "A.TXT", map[string]string{"a.txt": gone, "A.TXT": "one"}},
		"onto another file":  {"a.txt", "b.txt", nil},
		"onto a directory":   {"a.txt", "dir", nil},
		"to nothing":         {"a.txt", "", nil},
		"to another place":   {"a.txt", "dir/a.txt", nil},
		"to the same name":   {"a.txt", "a.txt", nil},
		"to the parent":      {"a.txt", "..", nil},
		"out of here":        {"a.txt", "../a.txt", nil},
		"to an absolute one": {"a.txt", "/tmp/a.txt", nil},
	} {
		t.Run(name, func(t *testing.T) {
			a := newWorld(t, files).open()
			a.on(tc.from)
			a.press("r")
			a.replace(tc.to)
			a.press("Enter")
			if tc.want != nil {
				a.wantExactly(with(files, tc.want))
				return
			}
			a.press("Esc", "Esc")
			a.wantUnchanged(files)
		})
	}
	t.Run("Escape", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.on("a.txt")
		a.press("r")
		a.replace("other")
		a.press("Esc")
		a.wantUnchanged(files)
	})
}

// TestLettersInAFieldAreText types every letter that would act on files
// into every text field there is. The list has the cursor on a file, so any
// of them getting through would show.
func TestLettersInAFieldAreText(t *testing.T) {
	const letters = "dDxcvVrRuBSEeqnwsaG*"
	files := map[string]string{"a.txt": "one", "b.txt": "two"}
	fields := map[string][]string{
		"rename":           {"r"},
		"new file":         {"m", "f"},
		"new directory":    {"m", "d"},
		"filter":           {"/"},
		"size filter":      {"/", "/"},
		"time filter":      {"/", "/", "/"},
		"find":             {"f"},
		"command line":     {":"},
		"select pattern":   {"+"},
		"deselect pattern": {"-"},
		"sed":              {"S"},
	}
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		t.Run(name, func(t *testing.T) {
			a := newWorld(t, files).open()
			a.on("a.txt")
			a.press(fields[name]...)
			if name == "rename" {
				a.press("End", "Ctrl+U")
			}
			a.write(letters)
			a.see(letters)
			a.press("Home", "Delete") // deletes a character, not a file
			a.see(letters[1:])
			a.notSee(letters)
			a.press("Esc")
			if name != "command line" { // keeps what was typed for later
				a.notSee(letters[1:])
			}
			a.wantUnchanged(files)
		})
	}
}
