package acceptance

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestEveryDocumentedKeyAnswers presses every key and chord of the user
// guide's own table that can be tried without leaving the machine, expects
// its answer on the screen, and that Escape leads back to the file list.
func TestEveryDocumentedKeyAnswers(t *testing.T) {
	files := map[string]string{"a.txt": "one\ntwo\n", "b.txt": "three", "dir/": ""}
	owner := fmt.Sprintf("(%d)", os.Getuid()) // in the list of users
	if runtime.GOOS == "darwin" {             // which macOS doesn't offer: a prompt instead
		owner = "chown (owner):"
	}
	for _, tc := range []struct{ keys, answer string }{
		{"i", "Properties"}, {"I", "Details"}, {"r", "a.txt"}, {"/", "Size filter"}, {"f", "Find Needle"},
		{"t", "New tab"}, {"+", "Select +"}, {"-", "Select -"}, {"B", "Batch Rename"}, {"S", "Sed Replace"},
		{"q", "Quit breakthrough"}, {"?", "Keyboard"}, {":", "Bash Prompt Editor"}, {"R", "Rsync"},
		{"C", "mark exactly two items"}, {"D", "Permanently delete"}, {"W", "Open with"}, {"T", "Terminals"},
		{"m m", "More actions"}, {"m f", "New file:"}, {"m d", "New directory:"}, {"m w", "Open with"},
		{"p m", "Permissions"}, {"p o", owner}, {"z l", "no label"}, {"o o", "Color scheme"},
		{"j c", "Compress"}, {"j m", "Mounts"}, {"j l", "No activity logged yet"}, {"j t", "Undertow"},
		{"j g", "is not inside a git"}, {"g m", "No messages yet"}, {"j k", "SSH Keys"}, {"@", "New"},
		{"m m m", "Strategy"},
	} {
		t.Run(tc.keys, func(t *testing.T) {
			a := newWorld(t, files).open()
			a.on("a.txt")
			chord := strings.Fields(tc.keys)
			a.press(chord...)
			a.see(tc.answer)
			a.press("Esc")
			if tc.keys != "I" { // a sidebar, which stays until I again
				a.waitFor("the plain list again", func(string) bool { _, cursor := a.pane(); return cursor >= 0 })
			}
			if tc.keys == "I" {
				a.press("I")
				a.notSee("Details")
			}
			a.wantUnchanged(files)
		})
	}
}

func TestGoingPlaces(t *testing.T) {
	files := map[string]string{"dir/sub/deep.txt": "x", "a.txt": "one", "b.txt": "two"}
	a := newWorld(t, files).open()
	a.lists("dir/", "a.txt", "b.txt")
	a.enter("dir")
	a.lists("sub/")
	a.enter("sub")
	a.lists("deep.txt")
	a.press("g", "p") // back
	a.lists("sub/")
	a.press("g", "n") // forward
	a.lists("deep.txt")
	a.press("g", "u") // up
	a.lists("sub/")
	a.press("Enter") // the cursor is on ".." after going anywhere
	a.lists("dir/", "a.txt", "b.txt")
	a.press("G")
	a.waitFor("the cursor on the last row", func(string) bool { _, cursor := a.pane(); return cursor == 3 })
	a.press("g", "g")
	a.waitFor("the cursor on the first row", func(string) bool { _, cursor := a.pane(); return cursor == 0 })
	a.press("g", "r")
	a.waitFor("the root directory", func(string) bool { return a.lineWith(`^○ /[ >]+dev/ `) >= 0 })
	a.press("g", "h")
	a.waitFor("the home directory", func(s string) bool { return strings.Contains(s, "/home ") })
	a.wantUnchanged(files)
}

// TestTheListTellsTheTruth: what is shown is what is there, also after
// something else changed it.
func TestTheListTellsTheTruth(t *testing.T) {
	a := newWorld(t, map[string]string{"a.txt": "one", ".hidden": "h", "dir/": "", "link": "-> a.txt", "broken": "-> nowhere"}).open()
	a.lists("dir/", ".hidden", "a.txt", "broken -> nowhere", "link -> a.txt")
	a.press(".")
	a.lists("dir/", "a.txt", "broken -> nowhere", "link -> a.txt")
	a.press(".")
	a.lists("dir/", ".hidden", "a.txt", "broken -> nowhere", "link -> a.txt")
	a.add(map[string]string{"new.txt": "new"})
	a.must(os.Remove(a.path("a.txt")))
	a.press("z", "r")
	a.lists("dir/", ".hidden", "broken -> nowhere", "link -> a.txt", "new.txt")
	a.quit()
}

func TestSorting(t *testing.T) {
	w := newWorld(t, map[string]string{"big": strings.Repeat("x", 900), "mid": strings.Repeat("x", 90), "small": "x"})
	now := time.Now()
	for name, age := range map[string]time.Duration{"big": 2 * time.Hour, "mid": 3 * time.Hour, "small": time.Hour} {
		w.must(os.Chtimes(w.path(name), now.Add(-age), now.Add(-age)))
	}
	a := w.open()
	a.lists("big", "mid", "small")
	a.press("z", "N")
	a.lists("small", "mid", "big")
	a.press("z", "S")
	a.lists("small", "mid", "big")
	a.press("z", "S")
	a.lists("big", "mid", "small")
	a.press("z", "T")
	a.lists("mid", "big", "small")
	a.press("z", "T")
	a.lists("small", "big", "mid")
	a.quit()
}

// TestFilter checks for each expression what is shown and thereby also what
// isn't: a filter that lets too much through is as wrong as one that hides
// what was asked for.
func TestFilter(t *testing.T) {
	all := []string{"dir/", ".env", "empty.log", "huge.bin", "notes.md", "Notes.txt", "old.log", "todo.md"}
	for _, tc := range []struct {
		name, glob, size, modified string
		want                       []string
	}{
		{"nothing typed", "", "", "", all},
		{"extension", "*.md", "", "", []string{"notes.md", "todo.md"}},
		{"a pattern is for the whole name", "ote", "", "", nil},
		{"question mark", "????.md", "", "", []string{"todo.md"}},
		{"character class", "[no]*.log", "", "", []string{"old.log"}},
		{"no match", "*.pdf", "", "", nil},
		{"dots are literal", "*.m.", "", "", nil},
		{"empty files", "", "= 0", "", []string{"empty.log"}},
		{"larger than", "", "> 1k", "", []string{"huge.bin"}},
		{"exactly at the limit is not more", "", "> 2k", "", nil},
		{"but at least", "", ">= 2k", "", []string{"huge.bin"}},
		{"range", "", "> 0 and < 1k", "", []string{".env", "notes.md", "Notes.txt", "old.log", "todo.md"}},
		{"recently", "", "", "last 7 days", []string{".env", "empty.log", "huge.bin", "notes.md", "Notes.txt", "todo.md"}},
		{"before", "", "", "before 7 days", []string{"old.log"}},
		{"on a date", "", "", "between 2020-01-01 and 2020-12-31", []string{"old.log"}},
		{"combined", "*.log", "= 0", "last 7 days", []string{"empty.log"}},
		{"combined to nothing", "*.log", "= 0", "before 7 days", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t, map[string]string{
				"dir/": "", ".env": "A=1", "empty.log": "", "huge.bin": strings.Repeat("x", 2048),
				"notes.md": "n", "Notes.txt": "N", "old.log": "old", "todo.md": "t",
			})
			past := time.Date(2020, 6, 1, 0, 0, 0, 0, time.Local)
			w.must(os.Chtimes(w.path("old.log"), past, past))
			a := w.openSized(160, 30)
			a.lists(all...)
			for _, expression := range []string{tc.glob, tc.size, tc.modified} {
				a.press("/")
				a.write(expression)
			}
			a.press("Esc")
			a.notSee("Size filter")
			got := a.entries()
			// Whether directories are left out depends on the expression;
			// only files are of interest here.
			a.waitFor("the filtered list", func(string) bool {
				got = nil
				for _, name := range a.entries() {
					if name != "dir/" {
						got = append(got, name)
					}
				}
				want := tc.want
				if len(want) > 0 && want[0] == "dir/" {
					want = want[1:]
				}
				return strings.Join(got, "|") == strings.Join(want, "|")
			})
			a.quit()
		})
	}
}

func TestSelecting(t *testing.T) {
	files := map[string]string{"a.log": "1", "b.log": "2", "c.txt": "3", "d.txt": "4"}
	marked := func(a *app) string {
		rows, _ := a.pane()
		var names []string
		for _, row := range rows {
			if m := entryRow.FindStringSubmatch(row); m != nil && strings.HasPrefix(row, "●") {
				names = append(names, m[1])
			}
		}
		return strings.Join(names, " ")
	}
	want := func(a *app, names string) {
		a.t.Helper()
		a.waitFor("the marks "+names, func(string) bool { return marked(a) == names })
	}
	a := newWorld(t, files).open()
	a.press("a")
	want(a, "a.log b.log c.txt d.txt")
	a.press("*")
	want(a, "")
	a.press("+")
	a.write("*.log")
	a.press("Enter")
	want(a, "a.log b.log")
	a.press("*")
	want(a, "c.txt d.txt")
	a.press("a", "-")
	a.write("*.txt")
	a.press("Enter")
	want(a, "a.log b.log")
	a.press("m", "A")
	want(a, "")
	a.on("b.log")
	a.press("Shift+Down", "Shift+Down")
	want(a, "b.log c.txt d.txt")
	a.press("Shift+Up")
	want(a, "b.log c.txt")
	a.wantUnchanged(files)
}

func TestTabsAreIndependent(t *testing.T) {
	files := map[string]string{"one/1.txt": "1", "two/2.txt": "2"}
	a := newWorld(t, files).open()
	a.enter("one")
	a.press("n")
	a.see(" 1 2 ")
	a.press("g", "u")
	a.lists("one/", "two/")
	a.enter("two")
	a.press("Alt+1")
	a.lists("1.txt")
	a.press("Alt+2")
	a.lists("2.txt")
	a.press("w")
	a.notSee(" 1 2 ")
	a.lists("1.txt")
	a.press("w") // the last one stays
	a.press("Esc")
	a.lists("1.txt")
	a.wantUnchanged(files)
}

func TestTabsComeBackIfWanted(t *testing.T) {
	for _, restore := range []string{"true", "false"} {
		t.Run(restore, func(t *testing.T) {
			w := newWorld(t, map[string]string{"one/1.txt": "1", "two/2.txt": "2"})
			w.config("restore_tabs = " + restore)
			a := w.open()
			a.enter("one")
			a.press("n")
			a.see(" 1 2 ")
			a.quit()
			b := w.open()
			if restore == "true" {
				b.see(" 1 2 ")
				b.lists("1.txt")
			} else {
				b.lists("one/", "two/")
				b.notSee(" 1 2 ")
			}
			b.quit()
			c := w.open(w.path("two")) // an explicit directory always wins
			c.lists("2.txt")
			c.quit()
		})
	}
}

// TestSplitCopies copies from one pane to the other.
func TestSplitCopies(t *testing.T) {
	files := map[string]string{"from/x": "x", "to/": ""}
	a := newWorld(t, files).openSized(160, 40)
	a.enter("from")
	a.press("s")
	a.see(" 1 2 ")
	a.press("Tab")
	a.lists("x")
	a.press("g", "u")
	a.on("to/")
	a.press("Enter")
	a.lists()
	a.press("Tab")
	a.lists("x")
	a.on("x")
	a.press("c", "Tab")
	a.lists()
	a.press("v")
	a.lists("x")
	a.wantExactly(with(files, map[string]string{"to/x": "x"}))
}

func TestLook(t *testing.T) {
	files := map[string]string{
		"text.txt":   "first line\nsecond line with [red]brackets[-] kept\n",
		"empty.txt":  "",
		"table.csv":  "name,value\napple,1\nbanana,22\n",
		"broken.png": "not a picture",
		"broken.pdf": "%PDF-1.4 not really",
		"broken.zip": "PK not really",
		"binary.bin": "\x00\x01\x02\xff\xfe\x1b[2J\x1b]0;title\x07",
		"control":    "before\x1b[31mred\x1b[0m\x07after\n",
		"long.txt":   strings.Repeat("a very long line ", 2000),
	}
	t.Run("text is shown as it is", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.on("text.txt")
		a.press("l")
		a.see("first line", "second line with [red]brackets[-] kept")
		a.press("Esc")
		a.lists("binary.bin", "broken.pdf", "broken.png", "broken.zip", "control", "empty.txt", "long.txt", "table.csv", "text.txt")
		a.wantUnchanged(files)
	})
	t.Run("a table is lined up", func(t *testing.T) {
		a := newWorld(t, files).open()
		a.on("table.csv")
		a.press("l")
		a.waitFor("aligned columns", func(string) bool { return a.lineWith(`apple\s{2,}1`) >= 0 && a.lineWith(`banana\s+22`) >= 0 })
		a.press("Esc")
		a.wantUnchanged(files)
	})
	// Whatever is inside: nothing may crash, garble the screen for good, or
	// leave the user stuck.
	for name := range files {
		t.Run("survives "+name, func(t *testing.T) {
			a := newWorld(t, files).open()
			a.on(name)
			a.press("Enter")
			a.press("PgDn", "PgUp", "Down", "End", "Home", "Esc", "Esc")
			a.waitFor("the list again", func(string) bool { _, cursor := a.pane(); return cursor >= 0 })
			a.wantUnchanged(files)
		})
	}
}

// TestDialogsFit: names and buttons of every dialog are completely visible,
// from the smallest usual terminal to a big one.
func TestDialogsFit(t *testing.T) {
	files := map[string]string{"a.txt": "one", "b.txt": "two", "dir/": ""}
	for _, size := range [][2]int{{80, 24}, {120, 40}, {220, 60}} {
		for _, tc := range []struct {
			keys  string
			shows []string
		}{
			{"B", []string{"Rename", "Save preset", "Load preset", "Reset all steps", "Cancel"}},
			{"o o", []string{"Reset Appearance", "Reset all", "Edit config file", "New color scheme"}},
			{"j c", []string{"Output name", "Preview: a.txt.zip", "Cancel", "Compress"}},
			{"S", []string{"Find", "Replace with", "Keep a .bak backup", "Preview", "Cancel"}},
			{"f", []string{"Filename", "Content", "Cancel", "Find"}},
			{"i", []string{"Permissions", "Owner", "Modified", "Cancel", "Save"}},
			{"p m", []string{"Permissions", "Cancel", "Apply"}},
			{"D", []string{`Permanently delete "a.txt"?`, "Yes, delete permanently", "Cancel"}},
			{"q", []string{"Quit breakthrough", "Cancel"}},
			{"R", []string{"Source", "Destination", "Cancel"}},
			{"m m m", []string{"Strategy", "Preview", "Cancel", "Duplicate"}},
		} {
			t.Run(tc.keys+"/"+map[int]string{80: "small", 120: "medium", 220: "large"}[size[0]], func(t *testing.T) {
				a := newWorld(t, files).openSized(size[0], size[1])
				a.on("a.txt")
				a.press(strings.Fields(tc.keys)...)
				a.see(tc.shows...)
				a.press("Esc")
				a.wantUnchanged(files)
			})
		}
	}
}

// TestTinyAndResizedTerminals must neither crash nor hang.
func TestTinyAndResizedTerminals(t *testing.T) {
	files := map[string]string{"a.txt": "one"}
	for _, size := range [][2]int{{20, 5}, {40, 10}, {10, 3}, {1, 1}} {
		t.Run("", func(t *testing.T) {
			a := newWorld(t, files).start(size[0], size[1])
			a.settle()
			a.press("Down", "i", "Esc", "o", "o", "Esc", "f", "Esc", "?", "Esc", "B", "Esc", "S", "Esc", "m", "m", "Esc")
			a.press("Ctrl+Q", "Home", "Enter")
			a.wantExit(0)
			a.wantTree(files)
		})
	}
}
