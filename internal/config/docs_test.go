package config

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestUserGuideListsEverySetting compares the user guide's own "Settings
// reference" table with SettingDocs, so a new setting, a removed one, or a
// changed default can't leave the guide behind. A row may name several keys
// in its first cell if they share one default; "(empty)" stands for "".
func TestUserGuideListsEverySetting(t *testing.T) {
	data, err := os.ReadFile("../../docs/user-guide.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(data), "\n## Settings reference\n")
	if !found {
		t.Fatal(`docs/user-guide.md has no "Settings reference" section any more`)
	}
	section, _, _ = strings.Cut(section, "\n## ")

	keyPattern := regexp.MustCompile("`([a-z0-9_]+)`")
	documented := map[string]string{}
	for line := range strings.SplitSeq(section, "\n") {
		cells := strings.Split(line, " | ")
		if !strings.HasPrefix(line, "| `") || len(cells) < 3 {
			continue
		}
		def := strings.Trim(strings.TrimSpace(cells[1]), "`")
		if def == "(empty)" {
			def = ""
		}
		for _, m := range keyPattern.FindAllStringSubmatch(cells[0], -1) {
			if _, dup := documented[m[1]]; dup {
				t.Errorf("%s is listed twice in docs/user-guide.md", m[1])
			}
			documented[m[1]] = def
		}
	}

	for _, doc := range SettingDocs() {
		def, ok := documented[doc.Key]
		switch {
		case !ok:
			t.Errorf("%s is missing from docs/user-guide.md's settings reference (default %q)", doc.Key, doc.Default)
		case def != doc.Default:
			t.Errorf("docs/user-guide.md gives %q as the default of %s, want %q", def, doc.Key, doc.Default)
		}
		delete(documented, doc.Key)
	}
	for key := range documented {
		t.Errorf("docs/user-guide.md documents %s, which isn't a setting", key)
	}
}
