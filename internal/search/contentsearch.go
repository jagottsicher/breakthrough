package search

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// grepBatchFiles/grepBatchBytes bound how many files one grep invocation
// is given at once: enough that starting processes costs next to
// nothing, far below any platform's own argument-size limit.
const (
	grepBatchFiles = 200
	grepBatchBytes = 100 << 10
)

// runContentSearch lists the regular files to search (see
// listRegularFiles) and greps them.
//
// Without a NamePattern that's every file under Scope. There's no
// name-matching step for locate to drive in that case, so it always
// walks Scope live regardless of Engine — per the user's own explicit
// request: Engine only ever means something once there's an actual
// name to match.
//
// With a NamePattern, Engine finds the files whose own name matches, and
// IncludeCompressed additionally searches every zip/tar-family archive
// under Scope, but only the members whose own name matches too (a real
// user report: Filename "fstab" + Content "leere" used to find nothing
// inside any archive at all). A lone .gz/.bz2/.xz has no members of its
// own to narrow this way, so it's left out, same as IncludeArchives' own
// archiveExtensions already excludes it.
func runContentSearch(ctx context.Context, req Request, results chan<- Result) error {
	pool := newArchivePool()
	defer pool.wait()

	if req.NamePattern != "" && req.Content == ContentGrep {
		if req.IncludeCompressed {
			// Alongside the plain search below, neither waiting for the
			// other: finding archives is a whole walk of its own.
			pool.wg.Go(func() {
				candidates, _ := archiveCandidates(ctx, req)
				for _, archive := range candidates {
					pool.run(ctx, func() {
						grepArchive(ctx, req, archive, func(member string) bool {
							return archiveMemberMatches(member, req.NamePattern, req.NameMode, req.CaseSensitive)
						}, results)
					})
				}
			})
		}
		// One file at a time: matches may trickle in slowly from a long
		// walk, and waiting to fill a batch would sit on them.
		return listRegularFiles(ctx, req, req.NamePattern, req.NameMode, req.CaseSensitive, func(file string) bool {
			grepFiles(ctx, req, []string{file}, results)
			return ctx.Err() == nil
		})
	}

	compressed := func(file string) {
		// Checked here, not only in grepCompressedFile: every job is a
		// goroutine, and most files under a home directory aren't archives.
		if _, ok := classifyArchive(file); !ok && !isCompressed(file) {
			return
		}
		pool.run(ctx, func() { grepCompressedFile(ctx, req, file, results) })
	}
	switch req.Content {
	case ContentGzip, ContentZip:
		glob := "*.gz"
		if req.Content == ContentZip {
			glob = "*.zip"
		}
		return listRegularFiles(ctx, req, glob, ModeGlob, false, func(file string) bool {
			compressed(file)
			return ctx.Err() == nil
		})
	}

	req.Engine = EngineFind
	var batch []string
	batchBytes := 0
	err := listRegularFiles(ctx, req, "*", ModeGlob, true, func(file string) bool {
		if req.IncludeCompressed {
			compressed(file)
		}
		batch = append(batch, file)
		batchBytes += len(file)
		if len(batch) >= grepBatchFiles || batchBytes >= grepBatchBytes {
			grepFiles(ctx, req, batch, results)
			batch, batchBytes = batch[:0], 0
		}
		return ctx.Err() == nil
	})
	grepFiles(ctx, req, batch, results)
	return err
}

// listRegularFiles calls onFile for every regular file whose name
// matches, using Engine exactly the way a plain filename search does.
// Regular files only: a directory has no content of its own, and merely
// opening a FIFO or some devices blocks forever. Returning false from
// onFile stops the listing.
func listRegularFiles(ctx context.Context, req Request, namePattern string, nameMode Mode, caseSensitive bool, onFile func(string) bool) error {
	name, args, ok := filenameCommand(req.Engine, req.Scope, namePattern, nameMode, req.IgnoreDirs, caseSensitive, req.NonRecursive, req.FollowSymlinks)
	if !ok {
		return fmt.Errorf("locate: regex search isn't available on %s", runtime.GOOS)
	}
	if req.Engine == EngineFind {
		args = onlyRegularFiles(args)
	}
	return streamNullSeparated(exec.CommandContext(ctx, name, args...), func(file string) bool {
		if req.Engine == EngineLocate && (underIgnoredDir(file, req.IgnoreDirs) || !isRegularFile(file)) {
			return ctx.Err() == nil // keep going, just filtered out
		}
		return onFile(filepath.Clean(file)) // Clean: see findStartPath
	})
}

// onlyRegularFiles adds "-type f" to a find command built by FindArgs or
// findArchiveArgs, right before its final -print0. With -L find applies
// the test to a symlink's own target, so Follow symlinks still works.
func onlyRegularFiles(findArgs []string) []string {
	return slices.Insert(slices.Clone(findArgs), len(findArgs)-1, "-type", "f")
}

// archivePool runs archive/decompression jobs with at most
// archiveListConcurrency at a time — see its own doc comment — without
// ever making the caller wait for a free slot.
type archivePool struct {
	slots chan struct{}
	wg    sync.WaitGroup
}

func newArchivePool() *archivePool {
	return &archivePool{slots: make(chan struct{}, archiveListConcurrency)}
}

func (p *archivePool) run(ctx context.Context, job func()) {
	p.wg.Go(func() {
		select {
		case p.slots <- struct{}{}:
			defer func() { <-p.slots }()
			if ctx.Err() == nil {
				job()
			}
		case <-ctx.Done():
		}
	})
}

func (p *archivePool) wait() { p.wg.Wait() }

// grepCompressedFile searches one compressed file's own content: every
// member of a zip/tar-family archive, or the single stream inside a lone
// .gz/.bz2/.xz. A no-op for any other file. A corrupt or unreadable one
// is skipped — this is always additive to a plain search, never
// something that should make an otherwise-fine one fail.
func grepCompressedFile(ctx context.Context, req Request, file string, results chan<- Result) {
	if _, ok := classifyArchive(file); ok {
		grepArchive(ctx, req, file, func(string) bool { return true }, results)
		return
	}
	if !isCompressed(file) {
		return
	}
	content, stop, err := openDecompressed(ctx, file)
	if err != nil {
		return
	}
	defer stop()
	grepReader(ctx, req, content, Result{Path: file}, results)
}

// grepArchive greps the content of every member of archive that wanted
// accepts, reporting the real archive as Path and the member's own name
// as ArchiveMember.
func grepArchive(ctx context.Context, req Request, archive string, wanted func(member string) bool, results chan<- Result) {
	if req.OnProgress != nil {
		req.OnProgress(archive) // "now opening this archive" — same as listArchiveAndSend
	}
	_ = walkArchive(ctx, archive, func(m archiveMember) bool {
		if strings.HasSuffix(m.name, "/") || !wanted(m.name) {
			return ctx.Err() == nil
		}
		if content, err := m.open(); err == nil {
			grepReader(ctx, req, content, Result{Path: archive, ArchiveMember: m.name}, results)
			_ = content.Close()
		}
		return ctx.Err() == nil
	})
}
