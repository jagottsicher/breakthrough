package search

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Result is one match: a plain filename hit (Line == 0, ArchiveMember
// == ""), a content hit (Line > 0 — a specific line within Path, Text
// its own matching content), an archive-member filename hit
// (ArchiveMember != "", Line == 0, set only when Request.IncludeArchives
// is on), or a content hit *inside* an archive member (Line > 0 AND
// ArchiveMember != "" both set, from Request.IncludeCompressed finding
// a match inside a zip or tar-family archive). Path is then the real
// archive file that was found and opened either way, and
// ArchiveMember is the internal member name that actually matched,
// exactly as the archive stores it (see archiveMember) — Path always
// stays a real, directly-openable filesystem path regardless — never a
// synthetic combination of the two — so every existing use of Path
// elsewhere (sorting, "which directory is this in", Properties, ...)
// keeps working unchanged; only internal/ui's own display formatting
// and result-activation logic need to know about ArchiveMember at all
// (see its own appendSearchResult/activateRow).
type Result struct {
	Path          string
	Line          int
	Text          string
	ArchiveMember string
}

// Run starts req in a background goroutine and streams each match it
// finds on the returned channel, closed once the search finishes or
// ctx is cancelled — internal/ui's search dialog cancels it when the
// dialog closes or a new search starts, so a slow "find /" left
// running never keeps working after the user has moved on. The second
// returned channel carries at most one error (buffered, so the send
// never blocks) — only ever a command that failed to even start (the
// binary missing, or similar). A non-zero exit after a successful
// start is never treated as an error: find/locate/grep all exit
// non-zero for reasons that don't mean the search itself failed (a
// permission-denied subdirectory find simply skips over; grep's own
// "no matches found" is its documented exit status 1) — surfacing
// every one of those as an error would misreport an ordinary empty or
// partial result as a failure. A regular expression the tools would
// reject is told apart from that up front instead (see checkRequest).
//
// Both channels are closed once the search is done — errs strictly
// before results (see the defer order below), so a caller that first
// drains results with a plain "for range" and only then checks errs
// (rather than a select watching both concurrently) can read it
// straight after, with no risk of blocking forever on a "no error"
// outcome: a receive on an already-closed, never-sent-to channel
// returns its zero value immediately rather than blocking.
func Run(ctx context.Context, req Request) (<-chan Result, <-chan error) {
	results := make(chan Result)
	errs := make(chan error, 1)

	go func() {
		defer close(results)
		defer close(errs)
		req.Scope = findStartPath(req.Scope)
		err := checkRequest(ctx, req)
		if err == nil {
			if req.Content == ContentNone {
				err = runFilenameSearch(ctx, req, results)
			} else {
				err = runContentSearch(ctx, req, results)
			}
		}
		// A cancelled ctx can surface as ctx.Err() from cmd.Start() itself
		// (e.g. cancel() racing the very start of the search) — that's a
		// cancellation, not a failure, the same reasoning as this func's
		// own doc comment on non-zero exits; nothing worth reporting.
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			errs <- err
		}
	}()

	return results, errs
}

// findStartPath makes a symlinked start directory work: find doesn't
// descend into a symlink given as its own start path unless told to
// follow every symlink, but a trailing slash names the directory it
// points to. Results may then contain a doubled slash (BSD find), so
// whoever reports one cleans it first.
func findStartPath(scope string) string {
	if info, err := os.Lstat(scope); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return strings.TrimSuffix(scope, "/") + "/"
	}
	return scope
}

func runFilenameSearch(ctx context.Context, req Request, results chan<- Result) error {
	// Started before either branch below, and waited on (via the
	// deferred wait func) only once this whole func is otherwise ready
	// to return — see startArchiveSearch's own doc comment on why this
	// runs concurrently with the primary find/locate call, not before
	// or after it.
	wait := startArchiveSearch(ctx, req, results)
	defer wait()
	startDirectoryProgress(ctx, req)

	// A recursive EngineFind search reports files shallow-first — see
	// runFilenameSearchShallowFirst's own doc comment — rather than
	// whatever order find's own directory traversal happens to produce.
	// Meaningless for EngineLocate (Scope isn't used at all — see
	// Request.Scope's own doc comment) or an already-NonRecursive
	// search (already shallow-only, nothing to reorder).
	if req.Engine == EngineFind && !req.NonRecursive {
		return runFilenameSearchShallowFirst(ctx, req, results)
	}

	name, args, ok := filenameCommand(req.Engine, req.Scope, req.Pattern, req.Mode, req.IgnoreDirs, req.CaseSensitive, req.NonRecursive, req.FollowSymlinks)
	if !ok {
		return fmt.Errorf("locate: regex search isn't available on %s", runtime.GOOS)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	return streamNullSeparated(cmd, func(path string) bool {
		// See Request.Scope's own doc comment on why Scope no longer
		// filters EngineLocate's own results at all (it used to): a
		// user picks locate specifically *for* its whole-system index,
		// and Scope defaults to wherever the panel happens to be —
		// silently discarding every result outside that one directory
		// made locate come back empty for almost any real search, a
		// real user report ("locate findet wieder nichts"). IgnoreDirs
		// stays applied even for locate: unlike Scope, it's never
		// silently defaulted — a name only ends up there because the
		// user typed it in themselves.
		if req.Engine == EngineLocate && underIgnoredDir(path, req.IgnoreDirs) {
			return true // keep going, just filtered out
		}
		return sendResult(ctx, results, Result{Path: filepath.Clean(path)})
	})
}

// startArchiveSearch kicks off searchArchives in the background when
// req.IncludeArchives is set — running concurrently with whichever of
// runFilenameSearch's own two branches actually executes right after
// it, rather than before or after either: searchArchives' own
// tar-listing step (see its doc comment) is the potentially slow part
// here, not the primary find/locate call, so per the user's own
// explicit request neither one should have to wait for the other to
// even start.
//
// Returns a func that blocks until searchArchives is actually done —
// meant to be called via defer right where it's returned (see
// runFilenameSearch), so runFilenameSearch never returns, and Run's own
// results channel never closes, while a member-listing goroutine
// underneath it might still be sending on it. A no-op wait func when
// IncludeArchives is false, so the caller never needs its own separate
// branch for that case.
func startArchiveSearch(ctx context.Context, req Request, results chan<- Result) (wait func()) {
	if !req.IncludeArchives {
		return func() {}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		searchArchives(ctx, req, results)
	}()
	return func() { <-done }
}

// startDirectoryProgress kicks off a second, lightweight "find -type d"
// traversal of the same Scope/IgnoreDirs — purely to report live
// progress via req.OnProgress, never producing a real Result — running
// concurrently with, and independent of, whatever real search is also
// in flight. A no-op when req.OnProgress is nil (the common case —
// internal/ui's search dialog is currently the only caller that sets
// it) or Engine isn't EngineFind — see Request.OnProgress's own doc
// comment on why locate has nothing to report here at all. Also serves
// as the progress indicator while IncludeArchives' own archive-candidate
// find call (see archiveCandidates) is running: that walks the exact
// same Scope/IgnoreDirs, so one shared "where are we" indicator covers
// both rather than needing a second, redundant walk just for that.
//
// A second walk rather than folding this into the primary find command
// itself: doing both in a single process is possible on GNU find (its
// own "," operator evaluates two expressions per entry, discarding the
// first's own result — exactly this use case, per its own manual) but
// has no equivalent on BSD/macOS find at all (verified against the real
// FreeBSD find(1) manual, not guessed: only (), !/-not, -and, and -or
// are documented operators there, no comma — and -or's own
// short-circuiting means a plain OR would skip whichever side comes
// second for any entry where the first side already evaluated true, so
// it can't substitute either). One portable implementation, accepting
// a second, cheaper (no stat-heavy match test, no -prune skip logic
// beyond IgnoreDirs itself) directory walk, beats a GNU-only fast path
// plus an entirely separate BSD implementation to maintain and verify.
//
// Not waited on before runFilenameSearch returns (unlike
// startArchiveSearch's own wait func): this never sends on results/errs,
// only calls req.OnProgress directly, so there's no channel-closing-
// order hazard to guard against here — a stray, late progress call
// right as, or just after, the real search ends is harmless (internal/ui
// discards it once its own ctx is already done, the same guard every
// other post-search UI update already applies).
func startDirectoryProgress(ctx context.Context, req Request) {
	if req.OnProgress == nil || req.Engine != EngineFind {
		return
	}
	cmd := exec.CommandContext(ctx, "find", directoryProgressArgs(req.Scope, req.IgnoreDirs, req.NonRecursive, req.FollowSymlinks)...)
	go func() {
		_ = streamNullSeparated(cmd, func(path string) bool {
			req.OnProgress(path)
			return ctx.Err() == nil
		})
	}()
}

// directoryProgressArgs builds a plain "list every directory under
// scope" find command — no name/extension test of any kind, unlike
// FindArgs/findArchiveArgs, since this walk's only job is reporting
// where the walk currently is, not matching anything against Pattern.
// Mirrors FindArgs' own ignoreDirs-prune-clause structure exactly (see
// its own doc comment) so a pruned tree is never even descended into
// here either, keeping this walk's own cost roughly proportional to the
// real search's rather than needlessly larger.
func directoryProgressArgs(scope string, ignoreDirs []string, nonRecursive, followSymlinks bool) []string {
	var args []string
	if followSymlinks {
		args = append(args, "-L")
	}
	args = append(args, scope)
	if nonRecursive {
		args = append(args, "-maxdepth", "1")
	}

	if len(ignoreDirs) > 0 {
		args = append(args, "-mindepth", "1", "(") // see FindArgs
		for i, name := range ignoreDirs {
			if i > 0 {
				args = append(args, "-o")
			}
			args = append(args, "-name", name)
		}
		args = append(args, ")", "-prune", "-o")
	}

	return append(args, "-type", "d", "-print0")
}

// runFilenameSearchShallowFirst runs a recursive EngineFind filename
// search in two passes — files directly in Scope first (via a
// -maxdepth 1 pass, the same one NonRecursive already produces), then
// everything deeper (a second, fully recursive pass, skipping whatever
// the first pass already reported) — rather than in whatever order
// find's own directory traversal happens to produce, which frequently
// dives straight into the first subdirectory it finds before ever
// reporting a single file from Scope's own top level. A real user
// report: searching didn't feel like it "stayed" in the chosen start
// directory at all.
//
// The second pass filters by comparing each result's own parent
// directory against Scope, rather than asking find itself for
// -mindepth 2 (a second depth flag this app would otherwise have to
// thread through everywhere -maxdepth already is, for a purely
// client-side, one-off ordering nicety) — a filepath.Dir and a string
// compare per result is cheap enough that it isn't worth that
// complexity.
func runFilenameSearchShallowFirst(ctx context.Context, req Request, results chan<- Result) error {
	name, args, ok := filenameCommand(req.Engine, req.Scope, req.Pattern, req.Mode, req.IgnoreDirs, req.CaseSensitive, true, req.FollowSymlinks) // true: NonRecursive, the shallow pass
	if !ok {
		return fmt.Errorf("locate: regex search isn't available on %s", runtime.GOOS)
	}
	if err := streamNullSeparated(exec.CommandContext(ctx, name, args...), func(path string) bool {
		return sendResult(ctx, results, Result{Path: filepath.Clean(path)})
	}); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return nil // the shallow pass was itself cancelled — nothing left to do
	}

	scope := filepath.Clean(req.Scope)
	name, args, ok = filenameCommand(req.Engine, req.Scope, req.Pattern, req.Mode, req.IgnoreDirs, req.CaseSensitive, req.NonRecursive, req.FollowSymlinks) // the real request, still fully recursive
	if !ok {
		return fmt.Errorf("locate: regex search isn't available on %s", runtime.GOOS)
	}
	return streamNullSeparated(exec.CommandContext(ctx, name, args...), func(path string) bool {
		if path = filepath.Clean(path); path == scope || filepath.Dir(path) == scope {
			return true // already reported by the shallow pass above
		}
		return sendResult(ctx, results, Result{Path: filepath.Clean(path)})
	})
}

// filenameCommand builds the actual command line for one Engine-driven
// filename match — find or locate, depending on engine — against
// pattern/mode/caseSensitive. Takes these as explicit parameters
// rather than a Request directly: listRegularFiles needs to build
// this same command for a *name-narrowing* pattern (Request.NamePattern/
// NameMode/its own separate case-sensitivity), never Request.Pattern/
// Mode itself (the content pattern, for that caller) — a single
// Request-shaped signature couldn't serve both without a caller having
// to fake up a second Request just to swap those three fields.
func filenameCommand(engine Engine, scope, pattern string, mode Mode, ignoreDirs []string, caseSensitive, nonRecursive, followSymlinks bool) (name string, args []string, ok bool) {
	if engine == EngineLocate {
		a, ok := LocateArgs(runtime.GOOS, pattern, mode, caseSensitive)
		return "locate", a, ok
	}
	return "find", FindArgs(runtime.GOOS, scope, pattern, mode, ignoreDirs, caseSensitive, nonRecursive, followSymlinks), true
}

// underIgnoredDir reports whether path has any of ignoreDirs matching
// one of its own path components (via filepath.Match — see
// Request.IgnoreDirs' own doc comment on why a glob, not just an exact
// name) — locate's own client-side equivalent of FindArgs' -prune (its
// results come from a prebuilt index, not a live walk, so there's no
// traversal to prune instead). A malformed pattern (filepath.Match's
// own ErrBadPattern) is treated as simply not matching rather than
// propagated — Request.IgnoreDirs already only ever gets there via
// typed-in names or this package's own "Skip hidden" ".*", neither of
// which can produce one.
func underIgnoredDir(path string, ignoreDirs []string) bool {
	if len(ignoreDirs) == 0 {
		return false
	}
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		for _, ignored := range ignoreDirs {
			if ok, _ := filepath.Match(ignored, part); ok {
				return true
			}
		}
	}
	return false
}

// sendResult sends r on results, reporting via its own bool return
// whether the caller's loop should keep going — false once ctx is
// done, so a cancelled search's own producer (streamNullSeparated's
// onPath callback, or streamGrepLines directly) stops reading further
// output instead of blocking on a channel nothing's draining anymore.
func sendResult(ctx context.Context, results chan<- Result, r Result) bool {
	select {
	case results <- r:
		return true
	case <-ctx.Done():
		return false
	}
}

// streamNullSeparated runs cmd, calling onPath with each NUL-delimited
// token its stdout produces (see FindArgs/LocateArgs' own -print0/-0),
// stopping early if onPath returns false. Only a failure to start cmd
// is returned as an error — see Run's own doc comment on why a
// non-zero exit afterward isn't.
func streamNullSeparated(cmd *exec.Cmd, onPath func(path string) bool) error {
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	reader := bufio.NewReader(stdout)
	for {
		token, readErr := reader.ReadString(0)
		token = strings.TrimSuffix(token, "\x00")
		if token != "" {
			if !onPath(token) {
				break
			}
		}
		if readErr != nil {
			break // io.EOF, or the pipe closing once the process exits
		}
	}
	_ = cmd.Wait() // see Run's own doc comment — a non-zero exit here isn't itself an error
	return nil
}
