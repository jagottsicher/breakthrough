package batchrename

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestApplySwapsFilesWithVeryLongNames: the temporary name a swap goes
// through must not be longer than the filesystem allows just because
// the names being swapped nearly are.
func TestApplySwapsFilesWithVeryLongNames(t *testing.T) {
	dir := t.TempDir()
	stem := strings.Repeat("n", 225)
	one, two := stem+"-1", stem+"-2"
	writeNamed(t, dir, map[string]string{one: "ONE", two: "TWO"})

	rules := Rules{Template: stem, NumberPosition: NumberSuffix, NumberStart: 1, NumberStep: 1, NumberDigits: 1}
	plan := Plan([]string{filepath.Join(dir, two), filepath.Join(dir, one)}, rules)
	if len(plan.Changes) != 2 || len(plan.Problems) != 0 {
		t.Fatalf("plan = %d changes, problems %v; want a plain swap", len(plan.Changes), plan.Problems)
	}
	if _, err := Apply(plan.Changes); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := readNamed(t, dir, one); got != "TWO" {
		t.Errorf("first name holds %q, want TWO", got)
	}
	if got := readNamed(t, dir, two); got != "ONE" {
		t.Errorf("second name holds %q, want ONE", got)
	}
}

// TestApplyNeverOverwritesAfterAFailedStep: "b" can't move to "c"
// (something appeared there after Plan ran), so "a" must not land on it.
func TestApplyNeverOverwritesAfterAFailedStep(t *testing.T) {
	dir := t.TempDir()
	writeNamed(t, dir, map[string]string{"a": "A", "b": "B", "c": "NEW"})

	applied, err := Apply([]Change{
		{From: filepath.Join(dir, "a"), To: filepath.Join(dir, "b")},
		{From: filepath.Join(dir, "b"), To: filepath.Join(dir, "c")},
	})
	if err == nil {
		t.Error("Apply reported no error")
	}
	if len(applied) != 0 {
		t.Errorf("applied = %v, want nothing", applied)
	}
	if got := names(t, dir); !equal(got, []string{"a", "b", "c"}) {
		t.Fatalf("names = %v, want [a b c]", got)
	}
	for name, want := range map[string]string{"a": "A", "b": "B", "c": "NEW"} {
		if got := readNamed(t, dir, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

// TestRunStepsUnwindsAFailedCycle: a is staged under a temporary name, c
// takes a's name, then a's final rename fails. Nothing may stay hidden
// under the temporary name, so the whole cycle goes back.
func TestRunStepsUnwindsAFailedCycle(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	writeNamed(t, dir, map[string]string{"a": "A", "b": "B", "c": "C"})

	done, err := runSteps([]Change{
		{From: at("a"), To: at("tmp")},
		{From: at("c"), To: at("a")},
		{From: at("tmp"), To: at("b")}, // still occupied
	}, "renaming")
	if err == nil {
		t.Error("runSteps reported no error")
	}
	if len(done) != 0 {
		t.Errorf("done = %v, want everything unwound", done)
	}
	if got := names(t, dir); !equal(got, []string{"a", "b", "c"}) {
		t.Fatalf("names = %v, want [a b c]", got)
	}
	for name, want := range map[string]string{"a": "A", "b": "B", "c": "C"} {
		if got := readNamed(t, dir, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

// TestUndoRefusesToOverwriteANewerFile: something new was created under
// the old name since the rename; Undo must leave both files alone.
func TestUndoRefusesToOverwriteANewerFile(t *testing.T) {
	dir := t.TempDir()
	writeNamed(t, dir, map[string]string{"report": "old"})
	applied, err := Apply([]Change{{From: filepath.Join(dir, "report"), To: filepath.Join(dir, "report-1")}})
	if err != nil {
		t.Fatal(err)
	}
	writeNamed(t, dir, map[string]string{"report": "brand new"})

	undone, err := Undo(applied)
	if err == nil {
		t.Error("Undo reported no error")
	}
	if len(undone) != 0 {
		t.Errorf("undone = %v, want nothing", undone)
	}
	if got := names(t, dir); !equal(got, []string{"report", "report-1"}) {
		t.Fatalf("names = %v, want both files", got)
	}
	if got := readNamed(t, dir, "report"); got != "brand new" {
		t.Errorf("report = %q, want the newer file untouched", got)
	}
	if got := readNamed(t, dir, "report-1"); got != "old" {
		t.Errorf("report-1 = %q, want the renamed file untouched", got)
	}
}

// TestPlanRefusesNamesThatLeaveTheDirectory: a batch rename never moves
// a file anywhere else, whatever the rules produce.
func TestPlanRefusesNamesThatLeaveTheDirectory(t *testing.T) {
	dir := t.TempDir()
	writeNamed(t, dir, map[string]string{"a_b": "x"})
	path := filepath.Join(dir, "a_b")
	for name, rules := range map[string]Rules{
		"subdirectory":     {Find: "_", Replace: "/"},
		"parent directory": {Find: "a_", Replace: "../"},
		"dot":              {Template: "."},
		"dot dot":          {Template: ".."},
		"slash in date":    {Template: "{date}", DateFormat: "02/01/2006"},
	} {
		got := Plan([]string{path}, rules)
		if len(got.Changes) != 0 || len(got.Problems) != 1 {
			t.Errorf("%s: changes %v, problems %v; want one problem", name, got.Changes, got.Problems)
		}
	}
}

// TestRenameKeepsBytesThatAreNotUTF8: a name written under an older
// Latin-1 locale is still a valid name; no step may rewrite its bytes.
func TestRenameKeepsBytesThatAreNotUTF8(t *testing.T) {
	const name = "stra\xdfe.t\xdf"
	for _, tc := range []struct {
		label string
		rules Rules
		want  string
	}{
		{"no rules", Rules{}, name},
		{"numbering", Rules{NumberPosition: NumberSuffix}, "stra\xdfe-0.t\xdf"},
		{"trim", Rules{TrimFront: 1, TrimBack: 1}, "tra\xdf.t\xdf"},
		{"upper", Rules{Case: CaseUpper}, "STRA\xdfE.t\xdf"},
		{"lower", Rules{Case: CaseLower}, name},
		{"title", Rules{Case: CaseTitle}, "Stra\xdfe.t\xdf"},
		{"sentence", Rules{Case: CaseSentence}, "Stra\xdfe.t\xdf"},
		{"extension upper", Rules{ExtensionMode: ExtensionUpper}, "stra\xdfe.T\xdf"},
		{"extension lower", Rules{ExtensionMode: ExtensionLower}, name},
	} {
		got, err := Rename(tc.rules, Input{Name: name})
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q, %v; want %q", tc.label, got, err, tc.want)
		}
	}
}

// TestStrftimeDateKeepsLiteralDigits: only %-directives are dates. The
// "1" in "v1" must not turn into the month.
func TestStrftimeDateKeepsLiteralDigits(t *testing.T) {
	in := Input{Name: "a.txt", ModTime: time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)}
	got, err := Rename(Rules{Template: "{date}", DateFormat: "v1-%Y", DateStrftime: true}, in)
	if err != nil || got != "v1-2026.txt" {
		t.Errorf("got %q, %v; want v1-2026.txt", got, err)
	}
}
