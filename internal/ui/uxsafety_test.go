package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jagottsicher/breakthrough/internal/firewall"
	"github.com/jagottsicher/breakthrough/internal/fsops"
	"github.com/jagottsicher/breakthrough/internal/remotefs"
	"github.com/jagottsicher/breakthrough/internal/search"
)

// Tests in this file pin that an action hits the file the user sees it
// aimed at, and that nothing is lost or cut off unasked.

// newSafetyRoot is a Root on a fresh directory holding a.txt plus names,
// laid out on a 120x40 screen, with every per-user path isolated.
func newSafetyRoot(t *testing.T, names ...string) (*Root, string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	withTestConfigHome(t)
	r, dir, _ := newTestRootWithFile(t)
	for _, name := range names {
		writeSafetyFile(t, filepath.Join(dir, name))
	}
	if err := r.panel.load(dir); err != nil {
		t.Fatal(err)
	}
	r.SetRect(0, 0, 120, 40)
	r.app.SetFocus(r.panel.table)
	return r, dir
}

func writeSafetyFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func mkSafetyDir(t *testing.T, path string) string {
	t.Helper()
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func focusEntry(t *testing.T, p *Panel, name string) {
	t.Helper()
	for row := 0; row < p.table.GetRowCount(); row++ {
		if ref, ok := p.rowRef(row); ok && ref.name == name {
			p.focusRow(row)
			return
		}
	}
	t.Fatalf("no entry %q in the panel", name)
}

func currentPath(t *testing.T, p *Panel) string {
	t.Helper()
	_, path, ok := p.CurrentRowPath()
	if !ok {
		t.Fatal("no current row")
	}
	return path
}

func pressKeys(r *Root, keys string) {
	for _, key := range keys {
		r.HandlePlainKey(tcell.NewEventKey(tcell.KeyRune, key, tcell.ModNone))
	}
}

func assertExists(t *testing.T, path string, want bool) {
	t.Helper()
	_, err := os.Lstat(path)
	if got := err == nil; got != want {
		t.Errorf("%s exists = %v, want %v", path, got, want)
	}
}

// listFailsClient connects fine but can't list any directory.
type listFailsClient struct{ fakeRemoteClient }

func (c *listFailsClient) ListDir(string) ([]fsops.Entry, error) {
	return nil, errors.New("permission denied")
}

func TestDeleteKeyInATextFieldLeavesFilesAlone(t *testing.T) {
	fields := map[string]func(*Root){
		"path field": func(r *Root) { r.panel.openEdit() },
		"consigliere": func(r *Root) {
			r.toggleConsigliere()
			r.app.SetFocus(r.consigliere.Input)
		},
	}
	for name, focus := range fields {
		t.Run(name, func(t *testing.T) {
			r, dir := newSafetyRoot(t)
			focusEntry(t, r.panel, "a.txt")
			focus(r)
			if r.AcceptsDeleteShortcut() {
				t.Error("Delete must stay with the text field")
			}
			r.TrashShortcut()
			r.PurgeShortcut()
			assertExists(t, filepath.Join(dir, "a.txt"), true)
			if r.activePage == confirmPage {
				t.Error("Ctrl+Delete in a text field asked to delete a file")
			}
		})
	}
}

func TestDeleteKeyOnTheFileListStillTrashes(t *testing.T) {
	r, dir := newSafetyRoot(t)
	focusEntry(t, r.panel, "a.txt")
	r.TrashShortcut()
	assertExists(t, filepath.Join(dir, "a.txt"), false)
}

func TestReloadKeepsCursorAndMarksByPath(t *testing.T) {
	r, dir := newSafetyRoot(t, "m.txt", "z.txt")
	focusEntry(t, r.panel, "m.txt")
	r.panel.toggleCheckbox(3) // z.txt
	writeSafetyFile(t, filepath.Join(dir, "b.txt"))

	r.reloadCurrentTab()

	if got, want := currentPath(t, r.panel), filepath.Join(dir, "m.txt"); got != want {
		t.Errorf("cursor on %s after the reload, want %s", got, want)
	}
	marked := r.panel.SelectedPaths()
	if len(marked) != 1 || marked[0] != filepath.Join(dir, "z.txt") {
		t.Errorf("marks after the reload = %v, want just z.txt", marked)
	}
	if got := r.panel.table.GetCell(4, colCheckbox).Text; got != checkboxText(true) {
		t.Errorf("z.txt's checkbox shows %q, want it checked", got)
	}

	r.panel.setSortKey(sortByName) // reverses the order
	if got, want := currentPath(t, r.panel), filepath.Join(dir, "m.txt"); got != want {
		t.Errorf("cursor on %s after sorting, want %s", got, want)
	}
}

func TestReloadDropsMarksOfEntriesNoLongerListed(t *testing.T) {
	r, dir := newSafetyRoot(t, "m.txt", ".hidden")
	r.panel.showHidden = true
	r.reloadCurrentTab()
	r.panel.selectAll()
	if err := os.Remove(filepath.Join(dir, "m.txt")); err != nil {
		t.Fatal(err)
	}
	r.panel.showHidden = false
	r.reloadCurrentTab()
	if got := r.panel.SelectedPaths(); len(got) != 1 || got[0] != filepath.Join(dir, "a.txt") {
		t.Errorf("marks = %v, want only the still visible a.txt", got)
	}
}

func TestLeavingSearchResultsKeepsNoMarks(t *testing.T) {
	r, dir := newSafetyRoot(t)
	r.panel.showSearchResults()
	r.panel.appendSearchResult(search.Result{Path: filepath.Join(dir, "a.txt")})
	r.panel.setChecked(0, true)
	r.panel.activateRow(0)
	if got := r.panel.SelectedPaths(); len(got) != 0 {
		t.Errorf("marks made in search results leaked into the directory: %v", got)
	}
}

func TestMenuActionHitsItsFileAfterABackgroundReload(t *testing.T) {
	r, dir := newSafetyRoot(t, "m.txt")
	focusEntry(t, r.panel, "m.txt")
	r.MenuShortcut()
	writeSafetyFile(t, filepath.Join(dir, "b.txt"))
	r.reloadCurrentTab()
	r.captureContextMenuKey(tcell.NewEventKey(tcell.KeyRune, 'd', tcell.ModNone))
	assertExists(t, filepath.Join(dir, "m.txt"), false)
	assertExists(t, filepath.Join(dir, "b.txt"), true)
}

func TestMenuActionIsRefusedOnceItsFileIsGone(t *testing.T) {
	r, dir := newSafetyRoot(t, "m.txt", "z.txt")
	focusEntry(t, r.panel, "m.txt")
	r.MenuShortcut()
	if err := os.Remove(filepath.Join(dir, "m.txt")); err != nil {
		t.Fatal(err)
	}
	r.reloadCurrentTab()
	r.captureContextMenuKey(tcell.NewEventKey(tcell.KeyRune, 'd', tcell.ModNone))
	assertExists(t, filepath.Join(dir, "z.txt"), true)
	if r.activePage != errorPage {
		t.Errorf("activePage = %q, want an explanation", r.activePage)
	}
}

func TestMenuClosesOnceAnActionRan(t *testing.T) {
	for _, key := range "cxd" {
		r, _ := newSafetyRoot(t, "b.txt")
		focusEntry(t, r.panel, "a.txt")
		r.MenuShortcut()
		r.captureContextMenuKey(tcell.NewEventKey(tcell.KeyRune, key, tcell.ModNone))
		if r.activePage != "" {
			t.Errorf("%c: activePage = %q, want the menu closed", key, r.activePage)
		}
	}
}

func TestFailedConnectLeavesThePanelLocal(t *testing.T) {
	r, dir := newSafetyRoot(t)
	if err := syncNavigate(r.panel, mkSafetyDir(t, filepath.Join(dir, "sub"))); err != nil {
		t.Fatal(err)
	}
	client := &listFailsClient{}
	if err := r.panel.connectRemote(client, remotefs.Connection{Host: "example.com"}); err == nil {
		t.Fatal("connectRemote succeeded, want the listing error")
	}
	if r.panel.remote != nil {
		t.Error("panel is marked remote while still showing local files")
	}
	if !client.closed {
		t.Error("the unusable connection was left open")
	}
	pressKeys(r, "gp") // used to panic: history empty, historyIdx still 1
	if r.panel.path != dir {
		t.Errorf("Back led to %s, want %s", r.panel.path, dir)
	}
	r.panel.runHeaderAction(headerSpan{action: actionStart})
}

func TestConnectStartsWithAFreshHistoryAndNoMarks(t *testing.T) {
	r, dir := newSafetyRoot(t)
	if err := syncNavigate(r.panel, mkSafetyDir(t, filepath.Join(dir, "sub"))); err != nil {
		t.Fatal(err)
	}
	writeSafetyFile(t, filepath.Join(dir, "sub", "same.txt"))
	r.reloadCurrentTab()
	r.panel.selectAll()
	// The very same path strings, on another machine.
	client := &fakeRemoteClient{root: r.panel.path, entries: map[string][]fsops.Entry{
		r.panel.path: {{Name: "same.txt", Type: fsops.TypeFile}},
	}}
	if err := r.panel.connectRemote(client, remotefs.Connection{Host: "example.com"}); err != nil {
		t.Fatal(err)
	}
	if got := r.panel.SelectedPaths(); len(got) != 0 {
		t.Errorf("local marks carried over to the remote host: %v", got)
	}
	pressKeys(r, "gp")
	if r.panel.remote == nil || r.panel.historyIdx != 0 {
		t.Errorf("historyIdx = %d after connecting, want 0", r.panel.historyIdx)
	}
}

func TestErrorsShowInEveryTab(t *testing.T) {
	r, dir := newSafetyRoot(t)
	r.newTabHere()
	r.panel.navigate(filepath.Join(dir, "missing"), r.panel.reportError)
	if r.activePage != errorPage {
		t.Errorf("activePage = %q after a failed load in tab 2, want %q", r.activePage, errorPage)
	}
	for i, p := range r.tabs {
		if p.onLoad == nil {
			t.Errorf("tab %d never refreshes the status bar", i+1)
		}
	}
}

func TestBackgroundErrorKeepsTheOpenDialog(t *testing.T) {
	r, _ := newSafetyRoot(t)
	r.openPrompt("Name:", "typed so far", func(string) {})
	r.showBackgroundError(errors.New("connection lost"))
	if r.activePage != errorPage {
		t.Fatalf("activePage = %q, want the error on top", r.activePage)
	}
	r.hideOverlay()
	if r.activePage != promptPage || r.prompt.GetText() != "typed so far" {
		t.Errorf("activePage = %q, text %q: the dialog was lost", r.activePage, r.prompt.GetText())
	}
}

func TestSearchResultsStayInTheirOwnTab(t *testing.T) {
	r, dir := newSafetyRoot(t)
	r.startSearchHere()
	r.panel.showSearchResults()
	owner := r.panel
	r.newTabHere()
	before := r.panel.header.GetText(true)

	r.searchTarget().appendSearchResult(search.Result{Path: filepath.Join(dir, "a.txt")})
	r.renderSearchStatus()

	if r.panel.header.GetText(true) != before || r.panel.table.GetRowCount() != 2 {
		t.Error("the other tab's search wrote into the active tab")
	}
	if owner.table.GetRowCount() != 1 {
		t.Errorf("the searching tab shows %d rows, want its 1 result", owner.table.GetRowCount())
	}
}

func TestLeavingSearchModeStopsTheSearch(t *testing.T) {
	leave := map[string]func(*Root){
		"reload":        func(r *Root) { r.reloadCurrentTab() },
		"toggle hidden": func(r *Root) { r.toggleHidden() },
		"close tab":     func(r *Root) { r.closeCurrentTab() },
	}
	for name, action := range leave {
		t.Run(name, func(t *testing.T) {
			r, _ := newSafetyRoot(t)
			r.newTabHere()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r.search.Cancel = cancel
			r.startSearchHere()
			r.panel.showSearchResults()
			action(r)
			if ctx.Err() == nil {
				t.Error("the search still runs and would overwrite the directory listing")
			}
		})
	}
}

func TestSearchKeepsRunningWhenAnotherTabReloads(t *testing.T) {
	r, _ := newSafetyRoot(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.search.Cancel = cancel
	r.startSearchHere()
	r.panel.showSearchResults()
	r.newTabHere()
	r.reloadCurrentTab()
	if ctx.Err() != nil {
		t.Error("reloading another tab stopped the search")
	}
}

func TestRequestQuitAsksWhileAnyJobRuns(t *testing.T) {
	start := map[string]func(*Root){
		"rsync":    func(r *Root) { r.rsync.Job = &rsyncJob{} },
		"compress": func(r *Root) { r.compress.Job = &compressJob{} },
	}
	for name, startJob := range start {
		t.Run(name, func(t *testing.T) {
			r, _ := newSafetyRoot(t)
			startJob(r)
			r.RequestQuit()
			if r.activePage != confirmPage {
				t.Fatalf("activePage = %q, want the running job's own question", r.activePage)
			}
			if got := r.confirmDialogTitleBar.GetText(true); !strings.Contains(got, name) {
				t.Errorf("question %q doesn't name the job", got)
			}
		})
	}
}

func TestQuitWaitsForTheFileBeingWritten(t *testing.T) {
	r, dir := newSafetyRoot(t)
	job := newPasteTestJob(r, false, dir, 1)
	job.ioMu.Lock() // the copy is in the middle of a file

	r.RequestQuit()
	r.confirmDialog.SetCurrentItem(0)
	r.acceptConfirm()

	w := r.quitWait
	if w == nil || !r.quitWaitPending() {
		t.Fatal("quit without waiting for the file being written")
	}
	if got := r.confirmDialogTitleBar.GetText(true); !strings.Contains(got, "Finishing the current file") {
		t.Errorf("dialog says %q, want the wait explained", got)
	}
	if !r.stillWriting(w) {
		t.Error("stillWriting = false while the copy holds the lock")
	}
	r.tickQuitWait(w, w.deadline.Add(-3*time.Second))
	if got := r.confirmDialogTitleBar.GetText(true); !strings.Contains(got, " 3 s") {
		t.Errorf("dialog says %q, want the remaining time", got)
	}
	job.ioMu.Unlock()
	if r.stillWriting(w) {
		t.Error("stillWriting = true once the copy is done")
	}
}

func TestQuitWaitEnds(t *testing.T) {
	newWait := func(t *testing.T) (*Root, *quitWait, *bool) {
		r, dir := newSafetyRoot(t)
		job := newPasteTestJob(r, false, dir, 1)
		r.pasteJob = nil
		job.ioMu.Lock()
		stopped := false
		w := &quitWait{paste: job, deadline: time.Now().Add(quitWaitLimit), stop: func() { stopped = true }}
		r.quitWait = w
		r.openConfirm("wait", "Quit now", func() {})
		return r, w, &stopped
	}

	t.Run("at the time limit", func(t *testing.T) {
		r, w, stopped := newWait(t)
		r.tickQuitWait(w, w.deadline)
		if !*stopped {
			t.Error("still waiting past the limit")
		}
	})
	t.Run("when cancelled, without quitting", func(t *testing.T) {
		r, w, stopped := newWait(t)
		r.cancelConfirm()
		r.tickQuitWait(w, time.Now())
		if !*stopped || r.quitWait != nil {
			t.Error("the wait outlived its dialog")
		}
	})
}

func TestToolWindowReadsPastAnOverlongLine(t *testing.T) {
	var got []string
	in := strings.NewReader("first\r\n" + strings.Repeat("x", 300_000) + "\nlast")
	readLines(in, 100, func(line string) { got = append(got, line) })
	want := []string{"first", strings.Repeat("x", 100) + "… (line cut)", "last"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got %d lines %.60q, want first, a cut line, last", len(got), got)
	}
}

func TestToolWindowGivesTheFocusBackToTheFileList(t *testing.T) {
	r, _ := newSafetyRoot(t)
	r.showDetailsSidebar()
	tw := newToolWindow(r, "toolwindow-test", "test")
	tw.cancel = func() {}
	r.toolWindows = append(r.toolWindows, tw)
	r.AddPage(tw.id, tw, false, true)
	r.app.SetFocus(tw)
	tw.close()
	if !r.panel.table.HasFocus() {
		t.Error("the file list has no focus after closing the tool window")
	}
}

func TestNamesWithColorTagsShowInFull(t *testing.T) {
	r, dir := newSafetyRoot(t)
	sub := mkSafetyDir(t, filepath.Join(dir, "x[red]y"))
	writeSafetyFile(t, filepath.Join(sub, "f[blue]g.txt"))
	if err := syncNavigate(r.panel, sub); err != nil {
		t.Fatal(err)
	}
	if got := r.panel.header.GetText(true); !strings.Contains(got, "x[red]y") {
		t.Errorf("path header shows %q", got)
	}
	last := r.panel.headerSpans[len(r.panel.headerSpans)-1]
	if last.target != sub || last.end-last.start != len("x[red]y") {
		t.Errorf("clickable part is %+v, want it to cover the whole name and lead to %s", last, sub)
	}
	label := tview.NewTextView().SetDynamicColors(true).SetText(tabSwitcherRowLabel(0, sub, false, tcell.ColorWhite))
	if got := label.GetText(true); !strings.Contains(got, "x[red]y") {
		t.Errorf("tab switcher shows %q", got)
	}
	focusEntry(t, r.panel, "f[blue]g.txt")
	r.showDetailsSidebar()
	if got := r.detailsSidebar.GetText(true); !strings.Contains(got, "f[blue]g.txt") {
		t.Errorf("Details shows %q", got)
	}
}

func TestPathFieldCompletesRemotePathsOnARemotePanel(t *testing.T) {
	r, _ := newSafetyRoot(t)
	client := &fakeRemoteClient{root: "/srv", entries: map[string][]fsops.Entry{
		"/srv": {{Name: "releases", IsDir: true, Type: fsops.TypeDir}},
	}}
	if err := r.panel.connectRemote(client, remotefs.Connection{Host: "example.com"}); err != nil {
		t.Fatal(err)
	}
	r.panel.headerEdit.SetText("/srv/re")
	r.panel.completePath()
	if got := r.panel.headerEdit.GetText(); got != "/srv/releases/" {
		t.Errorf("completed to %q, want /srv/releases/", got)
	}
}

func TestClosingARemoteTab(t *testing.T) {
	for name, inUse := range map[string]bool{"closes the connection": false, "keeps one the clipboard needs": true} {
		t.Run(name, func(t *testing.T) {
			r, _ := newSafetyRoot(t)
			r.newTabHere()
			client := &fakeRemoteClient{root: "/", entries: map[string][]fsops.Entry{"/": nil}}
			if err := r.panel.connectRemote(client, remotefs.Connection{Host: "example.com"}); err != nil {
				t.Fatal(err)
			}
			if inUse {
				r.clipboard, r.clipboardSourceClient = []string{"/x"}, client
			}
			r.closeCurrentTab()
			if client.closed == inUse {
				t.Errorf("closed = %v, want %v", client.closed, !inUse)
			}
		})
	}
}

func TestRemoteTabIsNotSavedAsALocalPath(t *testing.T) {
	r, dir := newSafetyRoot(t)
	client := &fakeRemoteClient{root: "/", entries: map[string][]fsops.Entry{"/": nil}}
	if err := r.panel.connectRemote(client, remotefs.Connection{Host: "example.com"}); err != nil {
		t.Fatal(err)
	}
	if got := r.tabPaths(); len(got) != 1 || got[0] != dir {
		t.Errorf("tabPaths() = %v, want the local start directory %s", got, dir)
	}
}

func TestDeletingTheCurrentFolderAsksAndGoesToTheParent(t *testing.T) {
	for _, key := range "dD" {
		t.Run(string(key), func(t *testing.T) {
			r, dir := newSafetyRoot(t)
			sub := mkSafetyDir(t, filepath.Join(dir, "project"))
			if err := syncNavigate(r.panel, sub); err != nil {
				t.Fatal(err)
			}
			r.SetRect(0, 0, 300, 40) // wide enough for any temp path

			pressKeys(r, string(key)) // cursor is on ".."
			assertExists(t, sub, true)
			if r.activePage != confirmPage {
				t.Fatalf("activePage = %q, want a question first", r.activePage)
			}
			if got := r.confirmDialogTitleBar.GetText(true); !strings.Contains(got, sub) {
				t.Errorf("question %q doesn't name the full path %s", got, sub)
			}
			if r.confirmDialog.GetCurrentItem() != 1 {
				t.Error("Cancel is not preselected")
			}
			r.acceptConfirm()
			assertExists(t, sub, false)
			if r.panel.path != dir || r.activePage != "" {
				t.Errorf("path = %s, activePage = %q, want the parent %s and no error", r.panel.path, r.activePage, dir)
			}
		})
	}
}

// Only the guard itself is called, never "d"/"D" on the real "/": if the
// guard ever broke, such a test would itself be the accident.
func TestFilesystemRootIsRefusedForDeletion(t *testing.T) {
	r, dir := newSafetyRoot(t)
	if r.refuseFilesystemRoot(dir) {
		t.Errorf("%s was refused, want only / to be", dir)
	}
	if !r.refuseFilesystemRoot("/") {
		t.Error("/ was not refused")
	}
	if r.activePage != errorPage {
		t.Errorf("activePage = %q, want an explanation", r.activePage)
	}
}

// TestQuitCancelsARunningGitAction: git killed together with breakthrough
// could leave a commit or checkout half done, so quitting asks, cancels
// it, and waits for it to stop.
func TestQuitCancelsARunningGitAction(t *testing.T) {
	r, _ := newSafetyRoot(t)
	cancelled := false
	r.gitBreach.Action = "commit"
	r.gitBreach.ActionCancel = func() { cancelled = true }

	r.RequestQuit()
	if got := r.confirmDialogTitleBar.GetText(true); !strings.Contains(got, "A git commit is still running") {
		t.Fatalf("dialog says %q, want the running commit named", got)
	}
	r.confirmDialog.SetCurrentItem(0)
	r.acceptConfirm()

	if !cancelled {
		t.Error("the commit was not cancelled")
	}
	w := r.quitWait
	if w == nil || !r.stillWriting(w) {
		t.Fatal("quit without waiting for git to stop")
	}
	r.gitBreach.Action = ""
	if r.stillWriting(w) {
		t.Error("still waiting although git has stopped")
	}
}

// TestFirewallRulesForConsigliereSayWhatLimitsThem: a rule for some
// packets only must not read as if it applied to all of them.
func TestFirewallRulesForConsigliereSayWhatLimitsThem(t *testing.T) {
	r, _ := newSafetyRoot(t)
	r.firewall.Snapshot.Rules = []firewall.Rule{
		{Order: 1, State: "established,related"},
		{Order: 2, Partial: true, Raw: "limit rate 5/minute accept"},
	}
	got := r.consigliereMachiavelliFirewallRules()
	for _, want := range []string{"only established,related connections", "more conditions: limit rate 5/minute accept"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing from:\n%s", want, got)
		}
	}
}
