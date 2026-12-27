package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jagottsicher/breakthrough/internal/git"
)

// Every test in this package gets the synchronous version; the ones about
// timing below hold the two halves back themselves.
func init() {
	gitBreachInBackground = func(work, done func()) {
		work()
		done()
	}
}

// holdGitBreachActions makes every action stay "running" until finish is
// called, and counts how many were started.
func holdGitBreachActions(t *testing.T) (started *int, finish func()) {
	t.Helper()
	orig := gitBreachInBackground
	t.Cleanup(func() { gitBreachInBackground = orig })
	started = new(int)
	var pending func()
	gitBreachInBackground = func(work, done func()) {
		*started++
		pending = func() { work(); done() }
	}
	return started, func() { pending() }
}

func TestGitBreachActionShowsThatItIsRunning(t *testing.T) {
	r, _ := newGitBreachActionRoot(t)
	started, finish := holdGitBreachActions(t)

	var worked string
	r.runGitBreachAction("commit", func(_ context.Context, root string) error { worked = root; return nil }, nil)
	if got := r.gitBreach.StatusView.GetText(true); !strings.Contains(got, "commit running…") {
		t.Errorf("status = %q, want the running commit", got)
	}

	// A second action isn't started, but offers to cancel the first.
	r.runGitBreachAction("merge", func(context.Context, string) error { return nil }, nil)
	if *started != 1 || r.activePage != confirmPage {
		t.Errorf("%d started, page %q; want one and a confirmation", *started, r.activePage)
	}
	r.hideOverlay()

	finish()
	if worked != r.gitBreach.Root {
		t.Errorf("work ran for %q, want %q", worked, r.gitBreach.Root)
	}
	if got := r.gitBreach.StatusView.GetText(true); r.gitBreach.Action != "" || strings.Contains(got, "running") {
		t.Errorf("still shown as running: %q", got)
	}
}

func TestGitBreachActionCanBeCancelled(t *testing.T) {
	r, _ := newGitBreachActionRoot(t)
	_, finish := holdGitBreachActions(t)
	r.runGitBreachAction("commit", func(ctx context.Context, _ string) error { return ctx.Err() }, func() {
		t.Error("a cancelled action went on as if it had succeeded")
	})
	r.runGitBreachAction("commit", nil, nil)
	r.pendingConfirm()
	r.hideOverlay()
	finish()
	if got := strings.Join(strings.Fields(r.errorView.GetText(true)), " "); r.activePage != errorPage || !strings.Contains(got, "commit was cancelled") {
		t.Errorf("page %q, error %q; want the cancellation reported", r.activePage, got)
	}
}

// TestGitBreachActionForARepositoryLeftBehind: its success is nobody's
// business any more, its failure still is.
func TestGitBreachActionForARepositoryLeftBehind(t *testing.T) {
	r, _ := newGitBreachActionRoot(t)
	_, finish := holdGitBreachActions(t)
	r.runGitBreachAction("commit", func(context.Context, string) error { return errors.New("hook said no") }, nil)
	r.gitBreach.Root = t.TempDir()
	r.gitBreach.Status.Branch = "untouched"
	finish()
	if r.gitBreach.Status.Branch != "untouched" {
		t.Error("the other repository's dashboard was reloaded")
	}
	if r.gitBreach.Action != "" || r.activePage != errorPage {
		t.Errorf("action %q, page %q; want it finished and its failure shown", r.gitBreach.Action, r.activePage)
	}
}

// TestGitBreachBisectStaysWithItsOwnRepository: the background half must
// use the repository the action was started for, whatever the dashboard
// shows by then.
func TestGitBreachBisectStaysWithItsOwnRepository(t *testing.T) {
	r, dir := newGitBreachActionRoot(t)
	_, finish := holdGitBreachActions(t)
	var got string
	r.runGitBreachBisect(func(_ context.Context, root string) (string, error) { got = root; return "", nil })
	want := r.gitBreach.Root
	r.gitBreach.Root = t.TempDir()
	finish()
	if got != want {
		t.Errorf("bisect ran in %q, want %q", got, want)
	}

	// The same through a real caller.
	r.gitBreach.Root = want
	runGitBreach(t, dir, "commit", "-q", "--allow-empty", "-m", "second")
	runGitBreach(t, dir, "bisect", "start", "HEAD", "HEAD~1")
	r.openGitBreachBisectEnd()
	r.gitBreach.Root = t.TempDir()
	finish()
	if git.BisectInProgress(want) {
		t.Error("the bisect was not ended in the repository it was running in")
	}
}

// TestCommitGitBreachWaitsForASlowHook: anything over 3 seconds used to be
// killed, however legitimately slow.
func TestCommitGitBreachWaitsForASlowHook(t *testing.T) {
	r, dir := newGitBreachActionRoot(t)
	hook := filepath.Join(dir, ".git", "hooks", "pre-commit")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nsleep 4\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitBreach(t, dir, "add", "new.txt")
	r.commitGitBreach("slow but fine")
	if r.activePage == errorPage {
		t.Fatalf("commit failed: %s", r.errorView.GetText(true))
	}
	if len(r.gitBreach.Commits) != 2 || r.gitBreach.Commits[0].Subject != "slow but fine" {
		t.Errorf("commits = %+v, want the new one on top", r.gitBreach.Commits)
	}
}

func TestToggleGitBreachStageUnstagesBothSidesOfARename(t *testing.T) {
	r, dir := newGitBreachActionRoot(t)
	runGitBreach(t, dir, "mv", "a.txt", "b.txt")
	r.reloadGitBreach()
	for row, idx := range r.gitBreach.RowIndex {
		if r.gitBreach.Rows[idx].kind == gitBreachRowStaged {
			r.gitBreach.FilesTable.Select(row, 0)
		}
	}
	r.toggleGitBreachStage()
	if staged := r.gitBreach.Status.Staged; len(staged) != 0 {
		t.Errorf("still staged: %+v", staged)
	}
}

// newGitBreachActionRoot opens the dashboard on a repository with one
// commit of a.txt.
func newGitBreachActionRoot(t *testing.T) (*Root, string) {
	t.Helper()
	requireGitForBreach(t)
	dir := initGitBreachRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("some content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitBreach(t, dir, "add", "a.txt")
	runGitBreach(t, dir, "commit", "-q", "-m", "first")
	r := newTestRootForGitBreachDir(t, dir)
	r.openGitBreach()
	t.Cleanup(r.cancelGitBreachDiff)
	if r.activePage != gitBreachPage {
		t.Fatalf("activePage = %q, want the dashboard", r.activePage)
	}
	return r, dir
}
