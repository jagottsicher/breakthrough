package acceptance

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

// awkwardNames are all legal file names. Each has broken some file manager:
// as an option, as shell syntax, as a pattern, as markup, on the screen, or
// by its mere length.
var awkwardNames = map[string]string{
	"space inside":         "with space",
	"space in front":       " leading",
	"space at the end":     "trailing ",
	"like an option":       "-rf",
	"like a long option":   "--help",
	"like tar's file list": "@list",
	"like a color tag":     "[red]alert",
	"like a region tag":    `["x"]y`,
	"single quote":         "it's",
	"double quote":         `say "hi"`,
	"command substitution": "$(touch pwned)",
	"backticks":            "`touch pwned`",
	"semicolon":            "x;touch pwned",
	"pipe and ampersand":   "a|b&c",
	"star":                 "*",
	"question mark":        "?",
	"tilde":                "~",
	"backslash":            `back\slash`,
	"newline":              "new\nline",
	"tab":                  "tab\there",
	"escape sequence":      "\x1b[31mred",
	"umlauts":              "Übergrößenträger.txt",
	"Japanese":             "日本語.txt",
	"emoji":                "🗿.txt",
	"hidden":               ".hidden",
	"two dots in front":    "..more",
	"comment sign":         "#comment",
	"percent":              "100%s%d%n",
	"very long":            strings.Repeat("n", 200),
	"not UTF-8":            "caf\xe9.txt",
}

const bystander = "never to be touched"

// forEachName runs test for every awkward name, as a file and as a
// directory. The program starts in from/, where the item is alone, so that
// choosing it never depends on how the name is displayed.
func forEachName(t *testing.T, test func(a *app, item string, files map[string]string)) {
	for what, name := range awkwardNames {
		for _, kind := range []string{"file", "directory"} {
			t.Run(what+"/"+kind, func(t *testing.T) {
				if runtime.GOOS == "darwin" && what == "not UTF-8" {
					t.Skip("macOS doesn't allow such a name")
				}
				files := map[string]string{"bystander.txt": bystander, "to/": "", "from/": ""}
				if kind == "file" {
					files["from/"+name] = "content"
				} else {
					files["from/"+name+"/inner/deep.txt"] = "content"
					files["from/"+name+"/empty/"] = ""
				}
				w := newWorld(t, files)
				a := w.open(w.path("from"))
				a.press("Down")
				a.waitFor("the cursor on the item", func(string) bool { _, cursor := a.pane(); return cursor == 1 })
				test(a, name, files)
			})
		}
	}
}

// moved is files with everything called item in from/ also, or instead, in to/.
func moved(files map[string]string, keepSource bool) map[string]string {
	out := map[string]string{"from/": "", "to/": ""}
	for name, content := range files {
		if rest, ok := strings.CutPrefix(name, "from/"); ok && rest != "" {
			out["to/"+rest] = content
			if !keepSource {
				continue
			}
		}
		out[name] = content
	}
	return out
}

func (a *app) goToTarget() {
	a.t.Helper()
	a.press("g", "u")
	a.enter("to")
}

func TestCopyAnyName(t *testing.T) {
	forEachName(t, func(a *app, _ string, files map[string]string) {
		a.press("c")
		a.goToTarget()
		a.press("v")
		a.wantExactly(moved(files, true))
	})
}

func TestMoveAnyName(t *testing.T) {
	forEachName(t, func(a *app, _ string, files map[string]string) {
		a.press("x")
		a.goToTarget()
		a.press("v")
		a.wantExactly(moved(files, false))
	})
}

func TestTrashAndRestoreAnyName(t *testing.T) {
	forEachName(t, func(a *app, _ string, files map[string]string) {
		a.press("d")
		a.wantTree(map[string]string{"bystander.txt": bystander, "to/": "", "from/": ""})
		a.press("g", "b", "Down", "r")
		a.wantExactly(files)
	})
}

func TestDeleteAnyNameForGood(t *testing.T) {
	forEachName(t, func(a *app, _ string, _ map[string]string) {
		a.press("D")
		a.see("Permanently delete")
		a.choose("Yes, delete permanently", "Yes, delete permanently")
		a.wantExactly(map[string]string{"bystander.txt": bystander, "to/": "", "from/": ""})
	})
}

// TestCompressAndExtractAnyName packs the item, deletes it, and gets it back
// from the archive. The archive's own name loses spaces at either end; and
// unzip, on purpose, takes control characters out of the names it creates.
func TestCompressAndExtractAnyName(t *testing.T) {
	needs(t, "zip", "unzip")
	forEachName(t, func(a *app, item string, files map[string]string) {
		archive := a.path("from/" + strings.TrimSpace(item) + ".zip")
		a.press("j", "c")
		a.see("Output name")
		a.clickButton("Compress")
		a.waitFor("the archive", func(string) bool { info, err := os.Stat(archive); return err == nil && info.Size() > 0 })
		a.waitFor("both in the list", func(string) bool { return len(a.entries()) == 2 })
		a.must(removeAll(a.path("from/" + item)))
		a.press("z", "r")
		a.waitFor("only the archive in the list", func(string) bool { return len(a.entries()) == 1 })

		want := map[string]string{}
		for name, content := range files {
			want[strings.Map(func(r rune) rune {
				if r < ' ' {
					return -1
				}
				return r
			}, name)] = content
		}
		if strings.Contains(item, "\xe9") {
			want = files // strings.Map would replace the invalid byte
		}
		// Only once everything is back may the archive go: until then
		// it is still being read.
		packed := "from/" + filepath.Base(archive)
		a.press("g", "g", "Down", "j", "e")
		a.wantTree(with(want, map[string]string{packed: a.read(packed)}))
		a.waitFor("both in the list again", func(string) bool { return len(a.entries()) == 2 })
		a.must(os.Remove(archive))
		a.wantExactly(want)
	})
}

// TestRenameToAnyName types the awkward name. What can't be typed, or isn't
// text, is left out.
func TestRenameToAnyName(t *testing.T) {
	for what, name := range awkwardNames {
		if strings.ContainsAny(name, "\n\t\x1b") || !utf8.ValidString(name) {
			continue
		}
		t.Run(what, func(t *testing.T) {
			a := newWorld(t, map[string]string{"plain": "content", "zz": bystander}).open()
			a.on("plain")
			a.press("r")
			a.replace(name)
			a.press("Enter")
			a.wantExactly(map[string]string{name: "content", "zz": bystander})
		})
	}
}
