//go:build unix

package fsops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// OverwriteMode selects what Copy/Move do about a directory whose dst
// already exists, once Force allows proceeding with the overwrite at
// all — irrelevant for a plain file or symlink dst, which only ever has
// one sensible meaning for "overwrite" (replace its content/target
// entirely) regardless of this.
type OverwriteMode int

const (
	// MergeInto keeps whatever's already at dst that src doesn't also
	// have, copying src's own tree over it and only replacing entries
	// both sides share by name — everything else already there
	// survives untouched. The right choice for "add these files into
	// an existing folder" (installing new files alongside a project's
	// existing ones, say). This was Copy's only behavior before
	// OverwriteMode existed, and remains available as an explicit
	// choice rather than the implicit, only one.
	MergeInto OverwriteMode = iota
	// ReplaceEntirely removes dst first (if it exists at all), so the
	// result is *exactly* src's own tree afterward — nothing left over
	// from whatever was there before. The right choice whenever
	// "overwrite" needs to mean "make this identical to the source",
	// not "patch it": replacing a WordPress install's own core
	// directory from a known-clean copy, say, is worthless if a
	// leftover attacker-planted file a merge never touches survives
	// sitting right there afterward regardless — a real, user-reported
	// concern, not a hypothetical one.
	ReplaceEntirely
)

// CopyOptions configures a single Copy call. Introduced once a fourth
// positional parameter was about to be added on top of dst/force —
// this project's own convention past that point, rather than
// accumulating further same-typed bool/enum arguments a call site could
// silently transpose. The zero value (Force false, Mode MergeInto,
// FollowSymlinks false, SkipAttributes false, StableSymlinks false,
// OnFile/OnBytes nil) is Copy's own original behavior exactly, from
// before CopyOptions existed at all: refuse an existing dst, recreate a
// symlink as a symlink rather than copying whatever it points at, and
// preserve permissions/ownership/modification time on everything
// copied.
type CopyOptions struct {
	// Force allows overwriting an existing dst — refused outright
	// otherwise (see refuseExisting), the same contract Rename uses.
	Force bool
	// Mode selects MergeInto vs ReplaceEntirely once Force allows
	// overwriting an existing dst directory at all — see
	// OverwriteMode's own doc comment for the choice itself, and
	// Copy's for exactly when and how it's applied.
	Mode OverwriteMode
	// FollowSymlinks copies whatever a symlink resolves to instead of
	// recreating the link itself — see copySymlink's own doc comment
	// for the two behaviors in full, and why recreating the link is
	// the default. Applies throughout a directory copy, not just to
	// src itself: every symlink copyDir encounters underneath it is
	// resolved and followed the same way.
	FollowSymlinks bool
	// SkipAttributes turns off preserveMetadata's own unconditional
	// default (permissions, best-effort ownership, and modification
	// time, copied exactly onto every file/directory/symlink Copy
	// touches — see preserveMetadata's own doc comment) — named so its
	// zero value (false) keeps today's long-standing default of always
	// preserving them, rather than a PreserveAttributes bool whose zero
	// value would silently flip every existing bare CopyOptions{}
	// caller (including this package's own tests) over to never
	// preserving anything at all.
	SkipAttributes bool
	// StableSymlinks rewrites a recreated symlink's own target so it
	// still correctly points at the corresponding file *within this
	// same copy*, if the symlink's original target happened to resolve
	// to somewhere inside the src tree being copied — rather than
	// preserving the original target text verbatim, which after the
	// copy would either still point back at the *original* location
	// (surprising: the copied tree isn't self-contained) or, for a
	// relative target whose meaning depends on the symlink's own
	// position, potentially resolve to the wrong file entirely once
	// recreated somewhere else. Has no effect at all when
	// FollowSymlinks is also set — there is no symlink left to rewrite
	// once the target itself is being copied instead. See
	// stableSymlinkTarget's own doc comment for exactly how "inside the
	// src tree" and "the corresponding file" are determined.
	StableSymlinks bool
	// rootSrc/rootDst are the original top-level src/dst Copy itself
	// was called with, filled in once, right there, before any
	// recursion starts — never set directly by a caller (StableSymlinks
	// above is the public toggle). copySymlink needs both to answer
	// "does this nested symlink's own target fall inside the tree
	// actually being copied, and if so, where does the corresponding
	// file end up at the new destination" — seeing only its own
	// immediate src/dst pair (like every other recursive call already
	// does) isn't enough to answer that on its own.
	rootSrc, rootDst string
	// followed is every directory currently being descended into, only
	// kept with FollowSymlinks: meeting one of them again means a link
	// points back up at its own parent, which would recurse forever.
	followed []os.FileInfo
	// OnFile, if non-nil, is called with a real file or symlink's own
	// path just before that one starts being copied — for a directory,
	// once per entry found underneath it, recursively, in
	// os.ReadDir's own order; for a single file or symlink, once for
	// src itself (or, with FollowSymlinks, for whatever it resolved
	// to). Never called for a directory itself (MkdirAll is instant —
	// there's nothing to report progress on), only for the actual
	// file/symlink work, so a caller can show which file a paste
	// currently has open. Same "cheap, synchronous, no rate-limiting
	// done here" contract Hash's own onProgress already follows (see
	// its own doc comment) — a caller wanting to sample this on its
	// own schedule instead (see animatePasteProgress in internal/ui)
	// is free to.
	OnFile func(path string)
	// OnBytes, if non-nil, is called after every underlying read/write
	// chunk copyFile performs on a real file's own content, with the
	// running total of bytes copied so far *for that one file* —
	// resets implicitly with each new file, since a fresh copyFile call
	// starts its own fresh counter, the same way Hash's own progress
	// counter starts fresh for each separate Hash call rather than
	// accumulating across files. Never called for a directory itself,
	// or for a symlink recreated as a symlink rather than followed
	// (see copySymlink) — recreating a link is a single name-and-target
	// write, never a byte stream, so there's nothing to report a
	// running total of. Same "cheap, synchronous, no rate-limiting done
	// here" contract OnFile above and Hash's own onProgress already
	// follow — see the caller's own doc comment (pasteOne, in
	// internal/ui) for how it turns a per-file running total plus
	// OnFile's own "a new file just started" signal into a job-wide
	// running total.
	OnBytes func(copiedBytes int64)
	// Ctx, if non-nil, is checked before every file starts (in copyDir's
	// own per-entry loop) and before every underlying Read once one is
	// streaming (see countingReader) — once it's cancelled, the file
	// currently streaming stops mid-write with ctx.Err() instead of
	// completing, and Copy returns that error without starting whatever
	// was still left in a directory copy. Nil (the zero value, and every
	// existing caller's own default before this field existed) means
	// exactly what it always has: uncancellable, runs to completion
	// regardless. Unlike Hash's own ctx (see its own doc comment for why
	// that one is a required, always-non-nil parameter instead): Copy has
	// many long-standing callers with no interest in cancellation at all
	// (a one-off internal comparetree.go copy, this package's own Move
	// fallback, ...), and CopyOptions is already a struct of optional
	// fields a caller opts into one at a time, not a fixed positional
	// signature — making this one field required would mean touching
	// every one of them for a capability only internal/ui's own pasteOne
	// (see its own doc comment) actually needs.
	Ctx context.Context
}

// Copy copies src (a file, a directory recursively, or a symlink — see
// CopyOptions.FollowSymlinks for the one thing that changes how a
// symlink specifically is handled) to dst. It refuses to overwrite an
// existing dst unless opts.Force is true — the same contract Rename
// uses, so the caller (a confirmation dialog) decides about overwrites
// explicitly rather than this silently clobbering something.
//
// opts.Mode only matters once Force allows an existing dst directory to
// be overwritten at all (see OverwriteMode's own doc comment on the two
// choices) — meaningless, and ignored, for anything else. Its
// ReplaceEntirely case is handled once, right here, before any
// recursion starts: dst is moved aside (see setAside), then the same
// MergeInto-style walk below proceeds into what's now empty space, so
// nothing in copyDir/copyFile themselves needs to know which mode is in
// effect — there's nothing left at any nested path for them to collide
// with either way. The old dst is only deleted once the copy succeeded,
// and put back if it didn't.
func Copy(src, dst string, opts CopyOptions) (err error) {
	if Overlaps(src, dst) {
		return fmt.Errorf("fsops: %s and %s are the same, or one is inside the other — refusing to copy", src, dst)
	}

	// Filled in once, here, at the true top-level entry point — every
	// recursive call from here down (copyDir/copyFile/copySymlink) is
	// called directly, never back through this function, so this never
	// re-runs partway through a single Copy — see StableSymlinks' own
	// doc comment for what these two are actually for. Absolute so a
	// nested symlink's own (possibly differently-rooted, if the caller
	// passed a relative src/dst) path can be compared against them
	// meaningfully via Overlaps/filepath.Rel.
	if opts.rootSrc == "" {
		if abs, err := filepath.Abs(src); err == nil {
			opts.rootSrc = abs
		}
		if abs, err := filepath.Abs(dst); err == nil {
			opts.rootDst = abs
		}
	}

	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}

	if !opts.Force {
		if err := refuseExisting(dst); err != nil {
			return err
		}
	} else if opts.Mode == ReplaceEntirely && copiesDirectory(src, fi, opts) {
		realSrc := src
		if opts.FollowSymlinks {
			realSrc = resolveExistingAncestor(src)
		}
		if err := refuseReplacingOwnParent(realSrc, dst); err != nil {
			return err
		}
		finish, asideErr := setAside(dst)
		if asideErr != nil {
			return asideErr
		}
		defer func() { err = finish(err) }()
	}

	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		return copySymlink(src, dst, opts)
	case fi.IsDir():
		return copyDir(src, dst, fi.Mode(), opts)
	default:
		return copyFile(src, dst, fi.Mode(), opts)
	}
}

// copiesDirectory reports whether copying src produces a directory: src
// is one, or is a link to one that opts says to follow.
func copiesDirectory(src string, fi os.FileInfo, opts CopyOptions) bool {
	if opts.FollowSymlinks && fi.Mode()&os.ModeSymlink != 0 {
		target, err := os.Stat(src)
		return err == nil && target.IsDir()
	}
	return fi.IsDir()
}

// refuseReplacingOwnParent errors if removing dst would remove src along
// with it: "project/project" pasted one level up replaces the very
// directory it is in. Overlaps can't cover this, since the same pair is
// fine for a merge. SameFile catches one directory under two names, which
// no path comparison can see (a bind mount, a case-insensitive disk).
func refuseReplacingOwnParent(src, dst string) error {
	same := false
	if srcInfo, err := os.Stat(src); err == nil {
		if dstInfo, err := os.Lstat(dst); err == nil {
			same = os.SameFile(srcInfo, dstInfo)
		}
	}
	if same || Overlaps(dst, src) {
		return fmt.Errorf("fsops: replacing %s would delete %s, which is inside it — refusing", dst, src)
	}
	return nil
}

// setAside renames an existing dst to a temporary name next to it, so it
// can be replaced without being gone if that fails halfway. The returned
// finish must be called with the operation's own result, and returns the
// final one: on success the old dst is deleted, on failure whatever was
// written so far is, and the old one is put back.
func setAside(dst string) (finish func(error) error, err error) {
	if _, err := os.Lstat(dst); errors.Is(err, os.ErrNotExist) {
		return func(result error) error { return result }, nil
	} else if err != nil {
		return nil, err
	}
	old, err := freeTempName(filepath.Dir(dst))
	if err != nil {
		return nil, err
	}
	if err := os.Rename(dst, old); err != nil {
		return nil, err
	}
	return func(result error) error {
		if result == nil {
			if err := os.RemoveAll(old); err != nil {
				return fmt.Errorf("fsops: %s was replaced, but its old version could not be deleted completely, see %s: %w", dst, old, err)
			}
			return nil
		}
		err := os.RemoveAll(dst)
		if err == nil {
			err = os.Rename(old, dst)
		}
		if err != nil {
			return fmt.Errorf("%w (the old version of %s is now at %s: %w)", result, dst, old, err)
		}
		return result
	}, nil
}

// freeTempName returns an unused name in dir. Never derived from the name
// of the file involved, which may already be as long as names can get.
func freeTempName(dir string) (string, error) {
	for range 100 {
		id, err := randomTrashID()
		if err != nil {
			return "", err
		}
		name := filepath.Join(dir, ".breakthrough-"+id+".tmp")
		if _, err := os.Lstat(name); errors.Is(err, os.ErrNotExist) {
			return name, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("fsops: could not find a free temporary name in %s", dir)
}

// refuseExisting errors if dst already exists (as anything — file,
// directory, symlink, ...), the shared "don't overwrite without asking"
// check Copy, Move, and Rename all use.
func refuseExisting(dst string) error {
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("fsops: %s already exists", dst)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Overlaps reports whether dst is src itself, or lives somewhere inside
// src's own directory tree — copying or moving src there would mean
// writing into (or over) the very thing being read from. Checked once,
// at Copy/Move's own entry point, not per recursive step: dst is always
// built as src's own path plus a suffix as copyDir recurses, so once
// the top-level pair is confirmed not to overlap, no path derived from
// it that way ever can either. copySymlink's own FollowSymlinks branch
// checks this a second time, against the resolved target rather than
// the link's own path — a symlink pointing into dst's own tree
// overlaps only once actually followed, not as the bare link itself.
//
// Two real failure modes this exists to catch, both found live rather
// than assumed, neither ever reaching a caller's own confirmation
// dialog first — by the time anything asks "overwrite?", the damage
// described below already happened:
//
//   - dst == src exactly (pasting into the very directory an item is
//     already in): copyFile's own force path removes dst — which here
//     is the only copy there ever was — before it can open src to
//     recreate it, permanently losing the file for nothing.
//   - dst somewhere inside src (copying a directory into one of its
//     own subdirectories): copyDir's own MkdirAll creates that
//     destination as a new, empty entry physically underneath src
//     itself, which a still-pending recursive call over that same
//     subtree then discovers as if it were original content and copies
//     again — recursing without any built-in bound, exactly the
//     "cp: cannot copy a directory into itself" case cp(1) itself
//     refuses outright rather than ever attempting.
//
// filepath.Rel resolves both to the same relationship regardless of
// trailing slashes, "." components, or which one is given relative —
// only somewhere strictly outside src's own tree ever needs to walk
// back "up" out of it first, so that's the one shape excluded here:
// "." (dst is src) and anything not going through ".." (dst is a
// descendant) both count as overlapping; anything that does (dst is
// elsewhere, including src's own parent) does not.
//
// Compared twice: as written, and with any symlink on the way to either
// path resolved, since "link/f" and "real/f" are the same file if link
// points at real. The last component itself is never resolved — replacing
// a link is not the same as replacing what it points at.
func Overlaps(src, dst string) bool {
	return within(src, dst) || within(resolveParent(src), resolveParent(dst))
}

// resolveParent returns path as an absolute path with every symlink
// resolved except path's own last component.
func resolveParent(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return filepath.Join(resolveExistingAncestor(filepath.Dir(abs)), filepath.Base(abs))
}

// within reports whether dst is src itself or below it, going by the
// paths alone — see Overlaps.
func within(src, dst string) bool {
	absSrc, err := filepath.Abs(src)
	if err != nil {
		return false // can't resolve either — let the real operation surface whatever's actually wrong with the path instead
	}
	absDst, err := filepath.Abs(dst)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absSrc, absDst)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, "../") // not just "..": "..name" is an ordinary name
}

// stableSymlinkTarget answers CopyOptions.StableSymlinks' own question
// for one symlink being recreated at dst: does src's own target
// resolve to somewhere inside rootSrc (the tree actually being
// copied), and if so, what should the recreated link point at instead
// so it still correctly resolves to the corresponding file at the new
// location — rather than the original target text verbatim, which
// after the copy would either still point back at the *original* tree
// (surprising: a copy that isn't actually self-contained) or, for a
// relative target, potentially resolve to the wrong file entirely once
// recreated somewhere else with a different directory structure around
// it (a Merge into an existing directory, say).
//
// target is resolved against src's own directory first if it's
// relative — a symlink's own target is always relative to the link's
// own location, never the current working directory — then compared
// against rootSrc by path alone (see within), the way the link itself is
// written. Only ever chases that one step: a
// target that is itself a further symlink is a separate entry copyDir
// will reach (and potentially rewrite) on its own turn, not something
// this needs to resolve itself.
//
// Returns ok false — leave target exactly as it was written — for
// anything outside rootSrc (the overwhelming majority of real-world
// symlinks, which point at something entirely unrelated to whatever
// tree happens to be getting copied) or a target that can't be
// resolved to an absolute path at all.
func stableSymlinkTarget(src, dst, target, rootSrc, rootDst string) (rewritten string, ok bool) {
	absTarget := target
	if !filepath.IsAbs(absTarget) {
		absTarget = filepath.Join(filepath.Dir(src), absTarget)
	}
	absTarget = filepath.Clean(absTarget)

	if !within(rootSrc, absTarget) {
		return "", false
	}
	rel, err := filepath.Rel(rootSrc, absTarget)
	if err != nil {
		return "", false
	}
	newAbsTarget := filepath.Join(rootDst, rel)

	// Keeps the same style the original target had: an absolute target
	// stays absolute; a relative one stays relative, recomputed from
	// dst's own directory so the copied tree remains self-contained and
	// portable even if it's moved again later, rather than carrying
	// forward an offset that only ever made sense relative to src's own
	// position.
	if filepath.IsAbs(target) {
		return newAbsTarget, true
	}
	if relFromDst, err := filepath.Rel(filepath.Dir(dst), newAbsTarget); err == nil {
		return relFromDst, true
	}
	return newAbsTarget, true // absolute is still a correct target, just not the original relative style
}

// resolveExistingAncestor returns path with every symlink resolved for
// as much of it as actually exists on disk right now, leaving any
// trailing components that don't exist yet untouched.
// filepath.EvalSymlinks itself only ever succeeds against a path that
// exists in full, which is exactly why it's not enough on its own here
// — a destination is typically a path that doesn't exist yet. Walks up
// one component at a time until EvalSymlinks succeeds on some ancestor,
// resolves that ancestor, then rejoins the not-yet-existing tail
// unchanged. If EvalSymlinks fails on an ancestor for a reason other
// than "doesn't exist yet" (a permission error, say), this simply falls
// back to the literal path from that point up — the same accuracy this
// check had before it existed at all, not a regression, and whatever
// caused that failure will surface again on its own once the real
// filesystem operation reaches it.
func resolveExistingAncestor(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path // reached the root without resolving anything
	}
	return filepath.Join(resolveExistingAncestor(parent), filepath.Base(path))
}

// countingReader wraps r, calling onRead with the running total of
// bytes read after every underlying Read that actually returned any —
// the same "cumulative running total, reported synchronously, no
// rate-limiting done here" shape as Hash's own progressReader (see its
// doc comment), reused here for CopyOptions.OnBytes instead. ctx, if
// non-nil (see CopyOptions.Ctx), is checked before every underlying
// Read the same way progressReader's own ctx is — once cancelled, the
// very next Read returns ctx.Err() instead of reading further, exactly
// the currently-streaming file stopping mid-write that CopyOptions.Ctx
// promises. ctx nil (every caller before that field existed, and every
// one since that never sets it) keeps this exactly as uncancellable as
// it's always been.
type countingReader struct {
	r      io.Reader
	ctx    context.Context
	read   int64
	onRead func(readBytes int64)
}

func (c *countingReader) Read(b []byte) (int, error) {
	if c.ctx != nil {
		if err := c.ctx.Err(); err != nil {
			return 0, err // checked before reading further, not just before reporting — see progressReader's own doc comment on why that distinction is the actual fix
		}
	}
	n, err := c.r.Read(b)
	if n > 0 {
		c.read += int64(n)
		if c.onRead != nil {
			c.onRead(c.read)
		}
	}
	return n, err
}

// preserveMetadata copies srcInfo's own permission bits, best-effort
// ownership, and modification time onto dst, once dst's own content is
// already fully in place — the user's own explicit request that copying
// or moving a file must not silently leave it with today's date, this
// process's own umask-narrowed permissions, and whoever ran breakthrough
// as its new owner, when the whole point of a copy is often exactly to
// preserve those (a backup, a deployment, a plain house-keeping move).
// The same "-p" contract cp(1) offers as an explicit opt-in, applied
// here as Copy/Move's own unconditional default instead — os.Rename
// (Move's own fast, same-filesystem path) already preserves all three
// for free, being the same inode throughout; this is what makes the
// Copy-based fallback (a different filesystem, or a merge-mode
// directory conflict — see Move's own doc comment) behave the same way
// instead of visibly worse.
//
// os.Chmod, not the mode already passed to OpenFile/MkdirAll at
// creation time: the kernel masks *that* mode against the current
// process's own umask before ever applying it (POSIX behavior per
// open(2)/mkdir(2), not a Go quirk), so a source file wider than the
// umask allows (0777 under a 022 umask, say) would otherwise silently
// end up narrower at dst. An explicit Chmod afterward is unaffected by
// umask and sets exactly what was asked, the same way chmod(1) itself
// would.
//
// Ownership is attempted but never required to succeed, and any error
// from it is deliberately discarded: an unprivileged process can only
// ever chown a file it owns to a group it already belongs to, and can
// never chown to a different *owner* at all (EPERM, per chown(2)) — the
// overwhelmingly common case for anyone running breakthrough as
// themselves rather than root. Silently leaving dst owned by whoever
// ran the copy in that case is the same trade-off cp -p itself makes
// (it drops the file's setuid/setgid bits and otherwise proceeds rather
// than failing the whole copy over a chown it was never going to be
// allowed to do). Uses os.Lchown, not Chown: called for a recreated
// symlink's own ownership too (see copySymlink), where following the
// link would change its *target's* ownership instead of the link's own
// — the one thing Chown itself cannot do at all.
//
// Permissions and timestamps are skipped entirely for a symlink:
// lchmod(2) doesn't exist on Linux at all (symlink permission bits are
// always reported as 0777 there and never consulted for access checks
// in the first place — nothing meaningful to preserve), and Chtimes has
// no portable way to set a symlink's own timestamps without following
// it onto whatever it points at, which would be the wrong file
// entirely (and, for a dangling link, one that doesn't even exist).
func preserveMetadata(srcInfo os.FileInfo, dst string) {
	if stat, ok := srcInfo.Sys().(*syscall.Stat_t); ok {
		_ = os.Lchown(dst, int(stat.Uid), int(stat.Gid))
	}
	if srcInfo.Mode()&os.ModeSymlink != 0 {
		return
	}
	mode := srcInfo.Mode().Perm()
	if srcInfo.IsDir() {
		// Setgid and sticky are what make a shared directory work. Setuid
		// and setgid on a file stay dropped: they grant the rights of an
		// owner this copy may well not have.
		mode |= srcInfo.Mode() & (os.ModeSetgid | os.ModeSticky)
	}
	_ = os.Chmod(dst, mode)
	_ = os.Chtimes(dst, srcInfo.ModTime(), srcInfo.ModTime())
}

// copyFile copies one regular file's content and permission bits. If dst
// already exists (only reached with opts.Force — the caller already
// checked otherwise), the copy is written next to it and only takes its
// place once complete: an unreadable source, a full disk or a cancelled
// copy leaves the old file as it was.
// Preserves the source's own permissions (exactly, bypassing umask),
// best-effort ownership, and modification time once its content is
// fully written — see preserveMetadata's own doc comment for the full
// reasoning and its limits.
func copyFile(src, dst string, mode os.FileMode, opts CopyOptions) error {
	if opts.OnFile != nil {
		opts.OnFile(src)
	}
	if !mode.IsRegular() {
		return copySpecial(src, dst, mode, opts)
	}

	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read-only; nothing to do if this fails

	target := dst
	if opts.Force {
		if existing, err := os.Lstat(dst); err == nil {
			if existing.IsDir() {
				// Only ever succeeds for an empty one.
				if err := os.Remove(dst); err != nil {
					return err
				}
			} else if target, err = freeTempName(filepath.Dir(dst)); err != nil {
				return err
			}
		}
	}

	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm())
	if err != nil {
		return err
	}
	// target was created by this very call, so a failure from here on can
	// only leave an incomplete file: never something to keep, and easily
	// mistaken for a complete one.
	complete := false
	defer func() {
		if !complete {
			_ = os.Remove(target)
		}
	}()
	// The explicit Close below is what actually reports a write/flush
	// failure; this deferred one is only a safety net for the error paths
	// above it, so its own result is deliberately discarded rather than
	// shadowing whichever error got there first.
	defer func() { _ = out.Close() }()

	var reader io.Reader = in
	if opts.OnBytes != nil || opts.Ctx != nil {
		reader = &countingReader{r: in, ctx: opts.Ctx, onRead: opts.OnBytes}
	}
	if _, err := io.Copy(out, reader); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}

	// Re-Lstat rather than threading a full os.FileInfo down from Copy's
	// own top-level call (which only ever extracted Mode from it): a
	// second syscall here is cheap next to the file content just copied,
	// and keeps every caller's own signature exactly as it was rather
	// than plumbing FileInfo through Copy/copyDir/copySymlink as well
	// just for this. A failure here (src vanishing between opening and
	// this point, say) leaves dst's content correct but its metadata as
	// whatever creating it just produced — worth finishing the copy over,
	// not worth failing it over.
	if !opts.SkipAttributes {
		if srcInfo, err := os.Lstat(src); err == nil {
			preserveMetadata(srcInfo, target)
		}
	}
	if target != dst {
		if err := os.Rename(target, dst); err != nil {
			return err
		}
	}
	complete = true
	return nil
}

// copySpecial handles whatever is neither a regular file, a directory nor
// a symlink. A named pipe is recreated, like cp -r does; opening it to
// read its "content" would wait forever for someone to write to it.
// Sockets and devices are refused: a socket means nothing without the
// process behind it, and a device's content may be a whole disk, or
// endless.
func copySpecial(src, dst string, mode os.FileMode, opts CopyOptions) error {
	if mode&os.ModeNamedPipe == 0 {
		return fmt.Errorf("fsops: %s is a socket or device, which can't be copied", src)
	}
	if opts.Force {
		if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := syscall.Mkfifo(dst, uint32(mode.Perm())); err != nil {
		return &os.PathError{Op: "mkfifo", Path: dst, Err: err}
	}
	if !opts.SkipAttributes {
		if srcInfo, err := os.Lstat(src); err == nil {
			preserveMetadata(srcInfo, dst)
		}
	}
	return nil
}

// copyDir recursively copies a directory's contents into dst, creating
// dst itself (or reusing it, if opts.Force allowed proceeding with an
// existing one — see Copy's own doc comment on merge semantics).
//
// dst's own permissions/ownership/modification time are preserved from
// src (see preserveMetadata) only when dst didn't already exist before
// this call — a fresh copy, the overwhelmingly common case. A dst that
// already existed (a merge-mode move/copy into an existing directory —
// see Move's own doc comment) keeps its own metadata untouched on
// purpose: "merge into existing folder" means the existing directory
// itself is being kept, with src's own tree unioned into its contents,
// not that the directory entry itself should suddenly take on src's own
// permissions or owner. Applied only after every child has already been
// copied, not right after MkdirAll: creating each child bumps a
// directory's own modification time again, so setting it any earlier
// would just be overwritten by the very act of populating it.
func copyDir(src, dst string, mode os.FileMode, opts CopyOptions) error {
	dstInfo, statErr := os.Lstat(dst)
	dstAlreadyExisted := statErr == nil

	if dstAlreadyExisted && dstInfo.Mode()&os.ModeSymlink != 0 {
		// Merging into a link writes wherever it points. If that is the
		// tree being copied, files would be overwritten with themselves,
		// and a move would then delete the only copy.
		target := resolveExistingAncestor(dst)
		root := resolveExistingAncestor(opts.rootSrc)
		if within(root, target) || within(target, root) {
			return fmt.Errorf("fsops: %s is a link into %s, which is being copied — refusing to copy", dst, opts.rootSrc)
		}
	}

	if opts.FollowSymlinks {
		srcInfo, err := os.Stat(src)
		if err != nil {
			return err
		}
		for _, parent := range opts.followed {
			if os.SameFile(parent, srcInfo) {
				return fmt.Errorf("fsops: %s is a link to a directory it is inside of — can't follow it", src)
			}
		}
		opts.followed = append(opts.followed, srcInfo)
	}

	// Owner access is needed to fill the directory, even if src doesn't
	// grant it (a read-only directory, say); taken away again at the end.
	const ownerAccess = 0o700
	if err := os.MkdirAll(dst, mode.Perm()|ownerAccess); err != nil {
		return err
	}

	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if opts.Ctx != nil {
			if err := opts.Ctx.Err(); err != nil {
				return err // stop before starting a further file — see CopyOptions.Ctx
			}
		}
		childSrc := filepath.Join(src, entry.Name())
		childDst := filepath.Join(dst, entry.Name())

		fi, err := os.Lstat(childSrc)
		if err != nil {
			return err
		}

		if !opts.Force {
			if err := refuseExisting(childDst); err != nil {
				return err
			}
		}

		switch {
		case fi.Mode()&os.ModeSymlink != 0:
			err = copySymlink(childSrc, childDst, opts)
		case fi.IsDir():
			err = copyDir(childSrc, childDst, fi.Mode(), opts)
		default:
			err = copyFile(childSrc, childDst, fi.Mode(), opts)
		}
		if err != nil {
			return err
		}
	}

	if dstAlreadyExisted {
		return nil
	}
	if !opts.SkipAttributes {
		if srcInfo, err := os.Lstat(src); err == nil {
			preserveMetadata(srcInfo, dst)
		}
	} else if extra := ownerAccess &^ mode.Perm(); extra != 0 {
		if created, err := os.Stat(dst); err == nil {
			_ = os.Chmod(dst, created.Mode()&^extra)
		}
	}
	return nil
}

// copySymlink handles one symlink src according to opts.FollowSymlinks:
//
//   - false (the default): recreates src's own link — whatever it
//     points at, even if that target doesn't exist or lives outside
//     src's own tree — at dst, rather than touching the file it points
//     to at all. Matches cp(1)'s own default for a recursive copy, and
//     what this function has always done, from before FollowSymlinks
//     existed as a choice at all.
//   - true: dereferences src instead, copying whatever it actually
//     resolves to (a file or a directory, recursively, via
//     copyFile/copyDir) as if src had named that path directly — dst
//     ends up a real file or directory of its own, not a link. Matches
//     cp(1)'s own -L/--dereference. filepath.EvalSymlinks resolves the
//     whole chain at once, so this is never reached again for whatever
//     it finds (a further symlink from a symlink target is not
//     possible on the result of EvalSymlinks) — but a directory found
//     this way is still walked by the ordinary copyDir above with the
//     same opts, so a further symlink found *underneath* it is still
//     resolved and followed the same way, all the way down.
//
// A broken link (EvalSymlinks failing to resolve it) is a real error
// with FollowSymlinks — there is nothing to copy — rather than quietly
// falling back to recreating the link instead.
func copySymlink(src, dst string, opts CopyOptions) error {
	if opts.OnFile != nil {
		opts.OnFile(src)
	}

	if !opts.FollowSymlinks {
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		if opts.StableSymlinks && opts.rootSrc != "" {
			if rewritten, ok := stableSymlinkTarget(src, dst, target, opts.rootSrc, opts.rootDst); ok {
				target = rewritten
			}
		}
		if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Symlink(target, dst); err != nil {
			return err
		}
		if !opts.SkipAttributes {
			// Ownership only — see preserveMetadata's own doc comment on
			// why permissions/timestamps are skipped entirely for a
			// symlink.
			if srcInfo, err := os.Lstat(src); err == nil {
				preserveMetadata(srcInfo, dst)
			}
		}
		return nil
	}

	resolved, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	// See Overlaps' own doc comment: src itself (the link) was already
	// checked against dst by Copy's own entry point, but resolved is a
	// different path that check never saw — a symlink whose own target
	// lives inside dst's own tree only actually overlaps once followed.
	//
	// dst is run through resolveExistingAncestor first rather than
	// compared as-is: resolved just had every symlink in it resolved by
	// EvalSymlinks, dst almost never has (it typically doesn't even
	// exist yet — that's the point of copying something there). On a
	// system where the working directory itself sits behind a symlink
	// (macOS's /var -> /private/var, confirmed live via a failing CI
	// run on exactly this test, not assumed), comparing a fully-resolved
	// resolved against an unresolved dst would miss a real overlap
	// purely because the two strings disagree on a prefix that is
	// actually the same directory on disk.
	if Overlaps(resolved, resolveExistingAncestor(dst)) {
		return fmt.Errorf("fsops: %s (via %s) and %s are the same, or one is inside the other — refusing to copy", resolved, src, dst)
	}

	fi, err := os.Stat(resolved)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return copyDir(resolved, dst, fi.Mode(), opts)
	}
	return copyFile(resolved, dst, fi.Mode(), opts)
}
