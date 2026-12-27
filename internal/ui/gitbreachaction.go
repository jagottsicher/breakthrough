// gitbreachaction.go runs the git commands that can take as long as they
// like — a commit waits for the repository's own hooks, a checkout or merge
// rewrites the working tree — in the background, one at a time. The quick
// ones that only touch the index or a ref (stage, tag, delete branch, …)
// stay synchronous, bounded by gitBreachFetchTimeout.
package ui

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// gitBreachActionTimeout is a ceiling against a command that hangs for
// good, not a tolerance for ordinary slowness: a pre-commit hook running a
// whole test suite takes minutes, and killing it at 3 seconds made such a
// repository impossible to commit to from here.
const gitBreachActionTimeout = 10 * time.Minute

// gitBreachInBackground, if set, replaces safeGo and QueueUpdateDraw below:
// tests run work and done synchronously (see gitbreachaction_test.go),
// since nothing drains QueueUpdateDraw there.
var gitBreachInBackground func(work, done func())

// runGitBreachAction runs work in the background, then reloads the
// dashboard and the active panel underneath it (work can change which files
// exist on disk) and reports work's error, if any. then, optional, runs
// last, only after a success.
//
// work must not read r: it gets the repository it is about, and everything
// else has to be captured before (see the async-ui skill).
//
// Only one action at a time — git's own index.lock would refuse a second
// one anyway. Asking for another offers to cancel the one still running,
// which is also the way out of a hook that never returns.
func (r *Root) runGitBreachAction(name string, work func(ctx context.Context, root string) error, then func()) {
	if r.gitBreach.Action != "" {
		r.openConfirm(
			fmt.Sprintf("The %s is still running. Cancel it?", r.gitBreach.Action),
			"Yes, cancel it",
			r.gitBreach.ActionCancel,
		)
		return
	}

	root, panelPath := r.gitBreach.Root, r.panel.path
	ctx, cancel := context.WithTimeout(context.Background(), gitBreachActionTimeout)
	finish := func() {
		cancel()
		r.gitBreach.Action = ""
		r.gitBreach.ActionCancel = nil
		r.renderGitBreachStatus()
	}
	r.gitBreach.Action = name
	r.gitBreach.ActionCancel = cancel
	r.renderGitBreachStatus()

	var err error
	run := func() { err = work(ctx, root) }
	done := func() {
		finish()
		r.applyGitBreachAction(name, root, panelPath, err, then)
	}
	if gitBreachInBackground != nil {
		gitBreachInBackground(run, done)
		return
	}
	r.safeGo("Git breach "+name, finish, func() {
		run()
		r.app.QueueUpdateDraw(done)
	})
}

// applyGitBreachAction is runGitBreachAction's own apply half. A result for
// a repository the dashboard has since left reloads nothing, but its
// failure is still reported: nobody else would ever mention it.
func (r *Root) applyGitBreachAction(name, root, panelPath string, err error, then func()) {
	if r.gitBreach.Root == root {
		// Also after a failure: an interrupted checkout or merge may have
		// changed something all the same.
		r.reloadGitBreach()
		if r.panel.path == panelPath && !r.panel.isRemote() && !r.panel.inArchiveView() {
			if loadErr := r.panel.load(panelPath); err == nil {
				err = loadErr
			}
		}
	}
	switch {
	case errors.Is(err, context.Canceled):
		err = fmt.Errorf("the %s was cancelled", name)
	case errors.Is(err, context.DeadlineExceeded):
		err = fmt.Errorf("the %s was stopped after %s", name, gitBreachActionTimeout)
	}
	if err != nil {
		// Layered on top, not showError: Git Breach is itself an overlay,
		// which showError would close. And it stays until dismissed: a hook
		// can fail minutes later, with nobody looking.
		r.showBackgroundError(fmt.Errorf("git breach: %w", err))
		return
	}
	if then != nil && r.gitBreach.Root == root {
		then()
	}
}
