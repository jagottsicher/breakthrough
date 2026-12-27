package search

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// maxMatchText caps how much of one matching line a Result carries. A
// minified script can be a single line of many megabytes; nobody reads
// that in a result list, and the rest of the line is still consumed so
// grep itself never blocks on a full pipe.
const maxMatchText = 16 << 10

// GrepArgs builds the part of grep(1)'s own argument list (not including
// "grep" itself) every content search shares, whether grep is then given
// files (see grepFiles) or a stream on stdin (see grepReader).
// ModeGlob has no meaning for file content — there's no glob concept
// for what's INSIDE a file — so it's treated the same as ModeKeyword
// here; internal/ui's search dialog itself doesn't offer Glob once
// content search is turned on, for exactly this reason.
//
// Keyword is a fixed string (-F): matched literally, not as a pattern
// — the same "no syntax to learn" contract ModeKeyword has for
// find/locate. Regex is POSIX extended (-E) — verified supported
// identically across GNU grep and BSD/macOS/FreeBSD grep, unlike -P
// (Perl-compatible), which only GNU grep has — deliberately not used
// here for exactly that reason, so a regex content search behaves the
// same on every platform this app targets.
//
// -n (line numbers, so a result can later be opened straight to the
// matching line) and -I (skip binary files — a content search shouldn't
// surface binary garbage as a "match") are verified supported
// identically across GNU and BSD/macOS/FreeBSD grep. There is
// deliberately no -r: which files get searched is find's job (see
// listRegularFiles), so every search option that shapes the walk applies
// to content and filename searches alike.
//
// -i (case-insensitive) is added unless caseSensitive, matching
// FindArgs/LocateArgs' own default.
//
// wholeWords adds -w (match only whole words); firstHit adds -m 1
// (stop after the first match in each file) — both real extensions on
// every grep this app targets, not POSIX-mandated but confirmed
// present in GNU grep and BSD/macOS/FreeBSD grep alike (verified
// against the FreeBSD/macOS grep(1) man pages, not guessed).
func GrepArgs(pattern string, mode Mode, caseSensitive, wholeWords, firstHit bool) []string {
	args := []string{"-n", "-I"}
	if !caseSensitive {
		args = append(args, "-i")
	}
	if wholeWords {
		args = append(args, "-w")
	}
	if firstHit {
		args = append(args, "-m", "1")
	}
	return append(args, matchModeFlag(mode), "-e", pattern)
}

func (req Request) grepArgs() []string {
	return GrepArgs(req.Pattern, req.Mode, req.CaseSensitive, req.WholeWords, req.FirstHit)
}

// matchModeFlag is grep's own -F/-E choice for mode, shared by every
// grep invocation in this package.
func matchModeFlag(mode Mode) string {
	if mode == ModeRegex {
		return "-E"
	}
	return "-F"
}

// grepSupportsNull reports whether this system's grep has --null (GNU
// and every BSD do; busybox doesn't) — the only unambiguous way to tell
// where a path ends and its line number begins, since a file name may
// itself contain ":". Exit status 1 is "no match" on empty input, 2 a
// usage error.
var grepSupportsNull = sync.OnceValue(func() bool {
	return exitCode(exec.Command("grep", "-H", "--null", "-e", "x", os.DevNull).Run()) == 1
})

// exitCode is err's own process exit status: 0 for nil, -1 for anything
// that isn't a process exiting at all.
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

// checkRequest catches what would otherwise look exactly like a search
// that ran fine and found nothing: a missing grep, or a regular
// expression the tools reject. Run deliberately ignores their exit
// status during the search itself (see its own doc comment), so this
// asks once up front, against empty input.
func checkRequest(ctx context.Context, req Request) error {
	if req.Content != ContentNone {
		args := req.grepArgs()
		if err := checkCommand(ctx, "grep", args, req.Mode, 1); err != nil {
			return err
		}
		if req.NamePattern == "" {
			return nil
		}
	}

	pattern, mode := req.Pattern, req.Mode
	if req.Content != ContentNone {
		pattern, mode = req.NamePattern, req.NameMode
	}
	if mode != ModeRegex {
		return nil
	}
	if req.Engine == EngineFind {
		// find's own regex dialect, not grep's: GNU find rejects "*.go"
		// where grep accepts it.
		args := FindArgs(runtime.GOOS, os.DevNull, pattern, ModeRegex, nil, req.CaseSensitive, true, false)
		return checkCommand(ctx, "find", args, ModeRegex, 0)
	}
	return checkCommand(ctx, "grep", GrepArgs(pattern, ModeRegex, req.CaseSensitive, false, false), ModeRegex, 1)
}

// checkCommand runs name against empty stdin and turns an exit status
// above maxOK into an error carrying the tool's own explanation.
func checkCommand(ctx context.Context, name string, args []string, mode Mode, maxOK int) error {
	cmd := exec.CommandContext(ctx, name, args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	code := exitCode(err)
	if code >= 0 && code <= maxOK {
		return nil
	}
	msg, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")
	if msg == "" {
		msg = err.Error()
	}
	if code > 0 && mode == ModeRegex {
		return fmt.Errorf("invalid regular expression: %s", msg)
	}
	return fmt.Errorf("search: %s", msg)
}

// grepFiles greps files (regular files only — see listRegularFiles) in
// one grep invocation and sends a Result per matching line. A failure to
// start is skipped, not reported: checkRequest already proved grep runs.
func grepFiles(ctx context.Context, req Request, files []string, results chan<- Result) {
	if len(files) == 0 || ctx.Err() != nil {
		return
	}
	if !grepSupportsNull() {
		for _, file := range files {
			if f, err := os.Open(file); err == nil {
				grepReader(ctx, req, f, Result{Path: file}, results)
				_ = f.Close()
			}
		}
		return
	}

	args := append(req.grepArgs(), "-H", "--null", "--")
	cmd := exec.CommandContext(ctx, "grep", append(args, files...)...)
	runGrep(cmd, func(r *bufio.Reader) bool {
		path, err := r.ReadString(0)
		if err != nil {
			return false
		}
		line, text, ok := readGrepLine(r)
		return ok && sendResult(ctx, results, Result{Path: strings.TrimSuffix(path, "\x00"), Line: line, Text: text})
	})
}

// grepReader greps content — a file inside an archive, or a
// decompressed stream — and sends each match as a copy of hit with Line
// and Text filled in. It may stop reading content early (First hit, or
// binary content), so a caller feeding it from another process must be
// prepared to abandon that process.
func grepReader(ctx context.Context, req Request, content io.Reader, hit Result, results chan<- Result) {
	cmd := exec.CommandContext(ctx, "grep", req.grepArgs()...)
	cmd.Stdin = content
	runGrep(cmd, func(r *bufio.Reader) bool {
		line, text, ok := readGrepLine(r)
		if !ok {
			return false
		}
		hit.Line, hit.Text = line, text
		return sendResult(ctx, results, hit)
	})
}

// runGrep starts cmd and calls next until it reports there's nothing
// more to read. Always drains stdout before waiting: a process blocked
// writing to a pipe nobody reads never exits.
func runGrep(cmd *exec.Cmd, next func(*bufio.Reader) bool) {
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if err := cmd.Start(); err != nil {
		return
	}
	r := bufio.NewReaderSize(stdout, 64<<10)
	for next(r) {
	}
	_, _ = io.Copy(io.Discard, r)
	_ = cmd.Wait() // a non-zero exit is "no match", or one unreadable file — see Run's own doc comment
}

// readGrepLine reads one "line:text" record, keeping at most
// maxMatchText bytes of its text and discarding the rest of the line.
func readGrepLine(r *bufio.Reader) (lineNo int, text string, ok bool) {
	number, err := r.ReadString(':')
	if err != nil {
		return 0, "", false
	}
	lineNo, err = strconv.Atoi(strings.TrimSuffix(number, ":"))
	if err != nil {
		return 0, "", false
	}

	var kept []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if room := maxMatchText - len(kept); room > 0 {
			kept = append(kept, chunk[:min(room, len(chunk))]...)
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			break // the line's own end, or the end of the output
		}
	}
	text = strings.TrimSuffix(string(kept), "\n")
	if len(kept) == maxMatchText {
		text = strings.ToValidUTF8(text, "") // the cut may have split a character
	}
	return lineNo, text, true
}
