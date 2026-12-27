package ui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/git"
)

// visibleText is what a cell really shows: tview reads "[red]" in a cell's
// text as a color and leaves it out.
func visibleText(cell *tview.TableCell) string {
	return tview.NewTextView().SetDynamicColors(true).SetText(cell.Text).GetText(true)
}

// TestBracketsInNamesStayVisible: "[...]" in a file name, a pattern or
// git's own data must not be swallowed as a color tag.
func TestBracketsInNamesStayVisible(t *testing.T) {
	const name = "[red]a.txt"

	t.Run("Batch Rename preview", func(t *testing.T) {
		r, _ := newSafetyRoot(t, name)
		focusEntry(t, r.panel, name)
		r.openBatchRename()
		found := false
		for row := 1; row < r.batch.PreviewTable.GetRowCount(); row++ {
			found = found || visibleText(r.batch.PreviewTable.GetCell(row, 1)) == name
		}
		if !found {
			t.Errorf("%q is not in the preview", name)
		}
	})

	t.Run("Rsync preview", func(t *testing.T) {
		r, _ := newSafetyRoot(t, name)
		focusEntry(t, r.panel, name)
		r.openRsync()
		if got := r.rsync.PreviewView.GetText(true); !strings.Contains(got, name) {
			t.Errorf("preview shows another command than would run: %q", got)
		}
	})

	t.Run("Properties", func(t *testing.T) {
		r, dir := newSafetyRoot(t, name)
		r.target = filepath.Join(dir, name)
		r.openProperties()
		if got := strings.Count(r.properties.Text.GetText(true), name); got != 2 {
			t.Errorf("name shown %d times, want it in both Name and Path", got)
		}
	})

	t.Run("Find", func(t *testing.T) {
		r, _ := newSafetyRoot(t)
		r.openSearch()
		r.search.FilenameValue = name
		r.rerenderSearchDialog()
		if got := r.search.Left.GetText(true); !strings.Contains(got, name) {
			t.Errorf("pattern %q is not shown in %q", name, got)
		}
	})

	t.Run("Git Breach", func(t *testing.T) {
		r, _ := newSafetyRoot(t)
		r.gitBreach.Worktrees = []git.Worktree{{Path: "/w", Branch: "b", Locked: true}}
		r.renderGitBreachWorktrees()
		if got, want := visibleText(r.gitBreach.FilesTable.GetCell(0, 0)), "  /w  b  [locked]"; got != want {
			t.Errorf("worktree row shows %q, want %q", got, want)
		}
		r.gitBreach.Stash = []git.Stash{{Ref: "stash@{0}", Message: "[fix] x"}}
		r.renderGitBreachStash()
		if got, want := visibleText(r.gitBreach.StashTable.GetCell(0, 0)), "stash@{0} [fix] x"; got != want {
			t.Errorf("stash row shows %q, want %q", got, want)
		}
	})
}

// TestButtonLabelsFitAn80ColumnTerminal: a row of buttons shares its width
// by label length, so none of them is cut off while another has room.
func TestButtonLabelsFitAn80ColumnTerminal(t *testing.T) {
	r, _ := newSafetyRoot(t, "a.txt")
	focusEntry(t, r.panel, "a.txt")
	r.openBatchRename()
	r.batch.Buttons.SetRect(0, 0, 80, 1)
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(80, 24)
	r.batch.Buttons.Draw(screen)
	for _, b := range r.batchRenameButtonList() {
		if _, _, width, _ := b.GetRect(); width < tview.TaggedStringWidth(b.GetLabel()) {
			t.Errorf("%q gets only %d columns", b.GetLabel(), width)
		}
	}
}
