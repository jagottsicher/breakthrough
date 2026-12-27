package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// isolateGitConfig keeps the machine's own global/system git config out of
// the code under test, not just out of runGit's setup calls.
func isolateGitConfig(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

func readFile(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestResolveConflictSectionLeavesNoAncestorBehind pins a silent
// corruption: under diff3/zdiff3 the "|||||||" marker and the ancestor's
// text used to count as "ours", were written to the file, and staged.
func TestResolveConflictSectionLeavesNoAncestorBehind(t *testing.T) {
	requireGit(t)
	isolateGitConfig(t)
	for _, style := range []string{"merge", "diff3"} {
		for side, want := range map[ConflictSide]string{SideOurs: "main change\n", SideTheirs: "side change\n"} {
			dir := conflictedMergeRepo(t)
			runGit(t, dir, "checkout", "--conflict="+style, "--", "a.txt")
			if hasBase := strings.Contains(readFile(t, dir, "a.txt"), "|||||||"); hasBase != (style == "diff3") {
				t.Fatalf("setup: %s conflict looks wrong", style)
			}
			if _, err := ResolveConflictSection(context.Background(), dir, "a.txt", 0, side); err != nil {
				t.Fatal(err)
			}
			if got := readFile(t, dir, "a.txt"); got != want {
				t.Errorf("%s, side %d: file = %q, want %q", style, side, got, want)
			}
		}
	}
}

func TestParseConflictsReadsCRLFMarkers(t *testing.T) {
	sections := ParseConflicts("a\r\n<<<<<<< HEAD\r\nours\r\n=======\r\ntheirs\r\n>>>>>>> side\r\n")
	if len(sections) != 1 || sections[0].OursLabel != "HEAD" || !slices.Equal(sections[0].Ours, []string{"ours\r"}) {
		t.Errorf("got %+v, want one section with its line endings intact", sections)
	}
}

// TestLinkedWorktreeStateIsVisible: .git is a file there, naming the
// directory a merge or bisect really leaves its state in.
func TestLinkedWorktreeStateIsVisible(t *testing.T) {
	requireGit(t)
	isolateGitConfig(t)
	ctx := context.Background()
	dir := conflictedMergeRepo(t)
	runGit(t, dir, "merge", "--abort")
	linked := filepath.Join(t.TempDir(), "linked")
	runGit(t, dir, "worktree", "add", "-q", "-b", "linked", linked, "main")

	if err := Merge(ctx, linked, "side"); err != nil {
		t.Errorf("Merge = %v, want the conflict recognized as one", err)
	}
	if op := InProgressOperation(linked); op != OperationMerge {
		t.Errorf("InProgressOperation = %v, want a merge", op)
	}
	if op := InProgressOperation(dir); op != OperationNone {
		t.Errorf("the main working tree reports %v, but nothing is going on there", op)
	}
	runGit(t, linked, "merge", "--abort")
	if BisectInProgress(linked) {
		t.Error("BisectInProgress before any bisect")
	}
	runGit(t, linked, "bisect", "start", "HEAD", "HEAD~1")
	if !BisectInProgress(linked) {
		t.Error("BisectInProgress = false during a bisect")
	}
}

func TestMergeDuringAMergeIsAnError(t *testing.T) {
	requireGit(t)
	dir := conflictedMergeRepo(t)
	if err := Merge(context.Background(), dir, "side"); err == nil {
		t.Error("Merge = nil while another merge is unfinished, but git refused it")
	}
}

func TestStageTakesFileNamesLiterally(t *testing.T) {
	requireGit(t)
	ctx := context.Background()
	dir := initRepo(t)
	for _, name := range []string{"f[1].log", "f1.log", ":x"} {
		writeFile(t, dir, name, "x")
	}
	if err := Stage(ctx, dir, []string{"f[1].log", ":x"}); err != nil {
		t.Fatal(err)
	}
	st, err := Fetch(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := changePaths(st.Staged); !slices.Equal(got, []string{":x", "f[1].log"}) {
		t.Errorf("staged %q, want exactly the two files named", got)
	}
}

// TestDiffIgnoresTheUsersOwnDiffAppearance: the output is parsed and staged
// from, so configured colors, prefixes, or tools must not get into it.
func TestDiffIgnoresTheUsersOwnDiffAppearance(t *testing.T) {
	requireGit(t)
	ctx := context.Background()
	dir := initRepo(t)
	writeFile(t, dir, "a.txt", "one\n")
	runGit(t, dir, "add", "a.txt")
	runGit(t, dir, "commit", "-q", "-m", "one")
	runGit(t, dir, "config", "color.ui", "always")
	runGit(t, dir, "config", "diff.mnemonicPrefix", "true")
	runGit(t, dir, "config", "diff.external", "echo EXTERNAL")
	writeFile(t, dir, "a.txt", "two\n")

	diff, err := Diff(ctx, dir, "a.txt", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(diff, "diff --git a/a.txt b/a.txt\n") {
		t.Fatalf("diff = %q, want git's own plain format", diff)
	}
	if err := ApplyPatchCached(ctx, dir, diff); err != nil {
		t.Errorf("the diff can't be staged from: %v", err)
	}
}

// TestBranchAndTagOfTheSameName: both must be listed by the name the other
// commands take, and merging the branch must not merge the tag.
func TestBranchAndTagOfTheSameName(t *testing.T) {
	requireGit(t)
	ctx := context.Background()
	dir := initRepo(t)
	writeFile(t, dir, "a.txt", "one\n")
	runGit(t, dir, "add", "a.txt")
	runGit(t, dir, "commit", "-q", "-m", "one")
	runGit(t, dir, "tag", "dev")
	runGit(t, dir, "switch", "-q", "-c", "dev")
	writeFile(t, dir, "b.txt", "two\n")
	runGit(t, dir, "add", "b.txt")
	runGit(t, dir, "commit", "-q", "-m", "two")
	runGit(t, dir, "switch", "-q", "main")

	branches, err := Branches(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	tags, err := Tags(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if branches[0].Name != "dev" || tags[0].Name != "dev" {
		t.Fatalf("branch %q, tag %q; want both plainly \"dev\"", branches[0].Name, tags[0].Name)
	}
	if err := Merge(ctx, dir, "dev"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); err != nil {
		t.Error("merging \"dev\" didn't bring in the branch's own commit")
	}
	if err := DeleteBranch(ctx, dir, "dev"); err != nil {
		t.Errorf("DeleteBranch: %v", err)
	}
	if err := DeleteTag(ctx, dir, "dev"); err != nil {
		t.Errorf("DeleteTag: %v", err)
	}
}

func TestNetworkCommandsKeepTheConfiguredSSHCommand(t *testing.T) {
	requireGit(t)
	isolateGitConfig(t)
	ctx := context.Background()
	dir := initRepo(t)
	command := func() string {
		env := cmdEnvironWithoutPrompts(ctx, dir) // the last one wins
		return strings.TrimPrefix(env[len(env)-1], "GIT_SSH_COMMAND=")
	}
	t.Setenv("GIT_SSH_COMMAND", "")
	t.Setenv("GIT_SSH", "")
	if got, want := command(), "ssh -o BatchMode=yes"; got != want {
		t.Errorf("by default: %q, want %q", got, want)
	}
	t.Setenv("GIT_SSH", "/opt/my ssh")
	if got, want := command(), "'/opt/my ssh' -o BatchMode=yes"; got != want {
		t.Errorf("with GIT_SSH: %q, want %q", got, want)
	}
	runGit(t, dir, "config", "core.sshCommand", "ssh -i ~/.ssh/work")
	if got, want := command(), "ssh -i ~/.ssh/work -o BatchMode=yes"; got != want {
		t.Errorf("with core.sshCommand: %q, want %q", got, want)
	}
	t.Setenv("GIT_SSH_COMMAND", "ssh -J jump")
	if got, want := command(), "ssh -J jump -o BatchMode=yes"; got != want {
		t.Errorf("with GIT_SSH_COMMAND: %q, want %q", got, want)
	}
}

// TestCommitStopsWaitingForAHookOnceCancelled: the hook outlives git and
// still holds its stderr open, which used to block until the hook ended.
func TestCommitStopsWaitingForAHookOnceCancelled(t *testing.T) {
	requireGit(t)
	isolateGitConfig(t)
	dir := initRepo(t)
	writeFile(t, dir, "a.txt", "x")
	runGit(t, dir, "add", "a.txt")
	hook := writeFile(t, dir, ".git/hooks/pre-commit", "#!/bin/sh\nsleep 20\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := Commit(ctx, dir, "message"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Commit = %v, want the deadline", err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("Commit returned after %v, long after its context ended", took)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "index.lock")); err == nil {
		t.Error("a cancelled commit left index.lock behind")
	}
}

func TestCommitSaysWhenThereIsNothingToCommit(t *testing.T) {
	requireGit(t)
	dir := initRepo(t)
	writeFile(t, dir, "a.txt", "x")
	runGit(t, dir, "add", "a.txt")
	runGit(t, dir, "commit", "-q", "-m", "x")
	t.Setenv("LC_ALL", "C")
	if err := Commit(context.Background(), dir, "again"); err == nil || !strings.Contains(err.Error(), "nothing to commit") {
		t.Errorf("Commit = %v, want git's own reason", err)
	}
}

func TestMergeKeepsGitsOwnMessage(t *testing.T) {
	requireGit(t)
	isolateGitConfig(t)
	dir := initRepo(t)
	commit := func(name string) {
		writeFile(t, dir, name, name)
		runGit(t, dir, "add", name)
		runGit(t, dir, "commit", "-q", "-m", name)
	}
	commit("base")
	runGit(t, dir, "switch", "-q", "-c", "side")
	commit("b")
	runGit(t, dir, "switch", "-q", "main")
	commit("c")
	if err := Merge(context.Background(), dir, "side"); err != nil {
		t.Fatal(err)
	}
	log, err := Log(context.Background(), dir, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := log[0].Subject; got != "Merge branch 'side'" {
		t.Errorf("subject = %q, want git's usual one", got)
	}
}
