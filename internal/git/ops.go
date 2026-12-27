package git

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// gitCmd is every git subprocess this package starts against a repository.
//
// ctx ending sends SIGTERM rather than the default SIGKILL: git removes its
// own lock files on the former, and leaves an index.lock behind that blocks
// every later command on the latter. WaitDelay then bounds the wait for
// anything that outlives git itself but still holds its output open — a
// hook, most commonly.
func gitCmd(ctx context.Context, root string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

// runCmd is cmd.Run, except that git having succeeded while something it
// started still holds its output open (see gitCmd) is a success.
func runCmd(cmd *exec.Cmd) error {
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	return err
}

// literalPathspecs comes before the subcommand wherever a path is passed
// on: a file really named "f[1].log" is a pattern to git otherwise, also
// matching "f1.log".
const literalPathspecs = "--literal-pathspecs"

// plainDiff overrides whatever the user configured about how a diff looks
// (color.ui=always, an external diff tool, other or no a/ b/ prefixes):
// the output is parsed, and staged from, not just shown.
var plainDiff = []string{"--no-color", "--no-ext-diff", "--no-textconv", "--src-prefix=a/", "--dst-prefix=b/"}

// run executes a git subcommand against root, returning stderr's own
// text (trimmed) as the error on failure rather than exec.Cmd's own
// opaque exit-status error — every caller below surfaces this straight
// to the dashboard's own error display, so it needs to actually say
// what git objected to.
func run(ctx context.Context, root string, args ...string) error {
	cmd := gitCmd(ctx, root, args...)
	name := args[0]
	if name == literalPathspecs {
		name = args[1]
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := runCmd(cmd); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("git %s: %s", name, msg)
		}
		return fmt.Errorf("git %s: %w", name, err)
	}
	return nil
}

// Stage runs `git add --` against paths (relative to root, exactly as
// Status's own FileChange.Path already reports them) — a no-op, not an
// error, for an empty paths.
func Stage(ctx context.Context, root string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	return run(ctx, root, append([]string{literalPathspecs, "add", "--"}, paths...)...)
}

// Unstage runs `git reset -q HEAD --` against paths — the portable
// spelling: `git restore --staged` reads better but only exists from
// git 2.23 (Aug 2019) onward, and this project makes no documented
// minimum-git-version promise to rely on that. -q suppresses the
// "Unstaged changes after reset" hint `git reset` prints to stdout by
// default, which would otherwise look like a file list in whatever
// surfaces this command's own output.
func Unstage(ctx context.Context, root string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	return run(ctx, root, append([]string{literalPathspecs, "reset", "-q", "HEAD", "--"}, paths...)...)
}

// ApplyPatchCached stages exactly patch — a complete, directly
// applicable unified-diff fragment (see internal/ui's own
// gitBreachHunkPatch, which builds one for a single hunk out of an
// already-fetched diff) — against the index, via `git apply --cached`
// with patch fed on stdin. Deliberately not built on run() above:
// that helper has no way to attach a stdin reader at all, and a
// patch belongs on stdin, never a temp file or (worse) an argv —
// unlike every other value this package passes to git, a diff can be
// arbitrarily large and routinely contains characters a shell would
// otherwise need escaping for.
func ApplyPatchCached(ctx context.Context, root, patch string) error {
	cmd := gitCmd(ctx, root, "apply", "--cached")
	cmd.Stdin = strings.NewReader(patch)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := runCmd(cmd); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("git apply: %s", msg)
		}
		return fmt.Errorf("git apply: %w", err)
	}
	return nil
}

// Commit runs `git commit -m message` against root — GIT_EDITOR=true
// guarantees this never blocks the UI goroutine's own caller waiting
// on an interactive editor, even against a repository whose
// core.editor is misconfigured to something that would otherwise hang
// waiting for input nothing here can ever provide. A commit with
// nothing staged fails with git's own "nothing to commit" message,
// surfaced as-is rather than swallowed — the dashboard's own caller is
// expected to show it, not treat an empty commit as having silently
// succeeded.
func Commit(ctx context.Context, root, message string) error {
	cmd := gitCmd(ctx, root, "commit", "-m", message)
	cmd.Env = append(os.Environ(), "GIT_EDITOR=true")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := runCmd(cmd); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// "nothing to commit" is on stdout, unlike every real failure.
		if msg := strings.TrimSpace(cmp.Or(stderr.String(), stdout.String())); msg != "" {
			return fmt.Errorf("git commit: %s", msg)
		}
		return fmt.Errorf("git commit: %w", err)
	}
	return nil
}

// ContinueOperation runs the "--continue" step of op (see
// InProgressOperation) — GIT_EDITOR=true for the same reason Commit
// already sets it: merge/rebase/cherry-pick/revert can all open an
// editor for a commit message along the way (a merge commit, a
// rebase's own "edit" stop, cherry-pick/revert with no -n), and this
// runs from the UI goroutine's own caller, which has nowhere to put
// one. Called only once the dashboard's own conflict surface believes
// every conflicted path has actually been resolved and staged — git
// itself still refuses and reports exactly which path is still
// unmerged if that belief is wrong, surfaced as-is.
func ContinueOperation(ctx context.Context, root string, op Operation) error {
	args, ok := operationArgs(op, "--continue")
	if !ok {
		return fmt.Errorf("git: no operation in progress")
	}
	return runOperation(ctx, root, args)
}

// AbortOperation runs the "--abort" step of op — every one of the four
// operations InProgressOperation detects supports it, unlike skip (see
// SkipOperation).
func AbortOperation(ctx context.Context, root string, op Operation) error {
	args, ok := operationArgs(op, "--abort")
	if !ok {
		return fmt.Errorf("git: no operation in progress")
	}
	return runOperation(ctx, root, args)
}

// SkipOperation runs the "--skip" step of op. Deliberately refuses
// OperationMerge: `git merge` itself has no "--skip" at all — there is
// only ever one merge in flight, nothing after it in the same operation
// to skip to.
func SkipOperation(ctx context.Context, root string, op Operation) error {
	if op == OperationMerge {
		return fmt.Errorf("git merge: --skip does not exist")
	}
	args, ok := operationArgs(op, "--skip")
	if !ok {
		return fmt.Errorf("git: no operation in progress")
	}
	return runOperation(ctx, root, args)
}

// operationArgs maps op to its own git subcommand name — the single
// place that knowledge lives, so Continue/Abort/Skip above can't drift
// apart on it.
func operationArgs(op Operation, step string) ([]string, bool) {
	switch op {
	case OperationMerge:
		return []string{"merge", step}, true
	case OperationRebase:
		return []string{"rebase", step}, true
	case OperationCherryPick:
		return []string{"cherry-pick", step}, true
	case OperationRevert:
		return []string{"revert", step}, true
	default:
		return nil, false
	}
}

func runOperation(ctx context.Context, root string, args []string) error {
	cmd := gitCmd(ctx, root, args...)
	cmd.Env = append(os.Environ(), "GIT_EDITOR=true")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := runCmd(cmd); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("git %s: %s", args[0], msg)
		}
		return fmt.Errorf("git %s: %w", args[0], err)
	}
	return nil
}

// Diff returns path's own diff text — against the index (staged ==
// true, `git diff --cached`) or against the worktree (staged == false,
// plain `git diff`). Either call returns "" for an untracked path:
// neither form of `git diff` has anything to compare it against, since
// it isn't in the index at all yet — see UntrackedContent for what the
// dashboard actually shows in that case instead.
func Diff(ctx context.Context, root, path string, staged bool) (string, error) {
	args := append([]string{literalPathspecs, "diff"}, plainDiff...)
	if staged {
		args = append(args, "--cached")
	}
	args = append(args, "--", path)

	cmd := gitCmd(ctx, root, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := runCmd(cmd); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("git diff: %s", msg)
		}
		return "", fmt.Errorf("git diff: %w", err)
	}
	return stdout.String(), nil
}

// UntrackedContent reads path's own raw file content directly off disk
// (root-relative, same as every other path this package deals in) — an
// untracked file was never added to the index, so there is no git
// object to diff it against at all; showing its own content is this
// dashboard's own stand-in for "diff" in that one case, the same
// "nothing staged to compare against yet" situation a brand new file
// in any other git UI is in.
func UntrackedContent(root, path string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		return "", err
	}
	return string(data), nil
}
