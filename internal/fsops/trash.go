package fsops

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jagottsicher/breakthrough/internal/config"
)

// TrashItem is one entry currently sitting in a trash directory: its
// on-disk id (the basename under files/, and the stem of its info/
// sidecar file) plus the metadata needed to restore it — see ListTrash.
type TrashItem struct {
	ID           string
	OriginalPath string
	DeletedAt    time.Time
}

// Path returns item's payload location inside trashDir — what actually
// needs to exist on disk (e.g. as a Panel row target while the trash
// directory itself is what's being browsed).
func (item TrashItem) Path(trashDir string) string {
	return filepath.Join(trashFilesDir(trashDir), item.ID)
}

// FilesDir returns the subdirectory of trashDir that actually holds
// trashed payloads (see TrashItem.Path) — what a file browser navigates
// into to browse or restore trash contents; trashDir itself only ever
// contains this and info/, never a trashed item directly.
func FilesDir(trashDir string) string { return trashFilesDir(trashDir) }

func trashFilesDir(trashDir string) string { return filepath.Join(trashDir, "files") }
func trashInfoDir(trashDir string) string  { return filepath.Join(trashDir, "info") }
func trashInfoPath(trashDir, id string) string {
	return filepath.Join(trashInfoDir(trashDir), id+".trashinfo")
}

// ensureTrashSkeleton makes sure trashDir, its files/ and info/
// subdirectories exist (mode 0700 — trash contents are as private as the
// files that were in them). Deleting the trash directory (in whole or in
// part) outside breakthrough is expected and harmless: every trash
// operation below calls this first and treats "had to recreate it"
// exactly like "it was already there and empty" — nothing here trusts
// that the directory survived since the last call.
func ensureTrashSkeleton(trashDir string) error {
	for _, dir := range []string{trashDir, trashFilesDir(trashDir), trashInfoDir(trashDir)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	return nil
}

// randomTrashID returns eight random hex characters — the same shape and
// source (crypto/rand) as internal/session's own session ID. Good enough
// uniqueness for one trash directory's own filenames without needing a
// persistent counter; MoveToTrash still checks for (and steps around) a
// collision rather than assuming one can never happen.
func randomTrashID() (string, error) {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

// MoveToTrash moves src into trashDir (see internal/session.TrashDir),
// recording its original absolute path so RestoreFromTrash can put it
// back later. Reuses Move — cross-device fallback included, the same as
// every other move in this codebase (see Move's own doc comment) — so
// trashing a file from a different filesystem than the trash directory
// itself still works, which matters here more than for a typical move:
// a session trash under $XDG_RUNTIME_DIR is very often on a different
// filesystem (tmpfs) than whatever is being trashed.
//
// No confirmation is asked here, nor by any caller — moving to the trash
// is the reversible action by design (see PurgeCompletely for the
// irreversible one, always gated by a confirmation in internal/ui). A
// directory goes in whole, recursively, exactly the way a plain move
// always has — there is nothing to warn about since nothing is actually
// being destroyed yet.
// target, the trashed payload's own real on-disk location, is returned
// alongside the usual error — internal/ui's own callers use it to
// rehome a moved file's color label (see internal/filelabels.Store.Rehome
// and internal/ui/trash.go's own reallyMoveToTrash) from src to exactly
// where the payload actually ended up, the same real path TrashItem.Path
// would later compute from a freshly-listed TrashItem. "" alongside a
// non-nil error — nothing was actually moved, so there is nothing a
// caller could meaningfully rehome a label to.
func MoveToTrash(src, trashDir string) (target string, err error) {
	if err := ensureTrashSkeleton(trashDir); err != nil {
		return "", err
	}

	absSrc, err := filepath.Abs(src)
	if err != nil {
		return "", err
	}

	base := shortenTrashName(filepath.Base(absSrc))
	var id string
	for attempt := 0; ; attempt++ {
		id, err = randomTrashID()
		if err != nil {
			return "", err
		}
		target = filepath.Join(trashFilesDir(trashDir), id+"_"+base)
		if _, err := os.Lstat(target); os.IsNotExist(err) {
			break
		}
		if attempt > 100 {
			return "", fmt.Errorf("fsops: could not find a free trash slot for %s", src)
		}
	}
	infoPath := trashInfoPath(trashDir, id+"_"+base)

	values := map[string]string{
		"path": encodeTrashPath(absSrc),
		// Nanosecond resolution, not just RFC3339's default seconds:
		// several files trashed via one multi-select "Move to Trash" can
		// easily land in the same wall-clock second, and ListTrash's
		// oldest-first ordering needs to actually distinguish them rather
		// than falling back to directory-read order (os.ReadDir sorts by
		// filename, which starts with a random id here — see
		// randomTrashID — and has nothing to do with deletion order).
		"deleted_at": time.Now().UTC().Format(time.RFC3339Nano),
	}
	// The record first, the file second: a file in the trash that nothing
	// knows the origin of can't be restored, so if the record can't be
	// written, the file stays where it is.
	if err := writeTrashInfo(infoPath, values); err != nil {
		_ = os.Remove(infoPath)
		return "", err
	}
	if err := Move(src, target, MoveOptions{}); err != nil { // zero value: Force false, mode never consulted
		if _, statErr := os.Lstat(target); os.IsNotExist(statErr) {
			_ = os.Remove(infoPath)
		}
		return "", err
	}
	// A long move across filesystems leaves time for another breakthrough
	// to list the trash and drop a record whose file isn't there yet (see
	// ListTrash).
	if _, err := os.Lstat(infoPath); os.IsNotExist(err) {
		if err := writeTrashInfo(infoPath, values); err != nil {
			return target, err // the file did move, so a label can still follow it
		}
	}
	return target, nil
}

// maxTrashNameLen limits how much of a file's own name its name inside
// the trash repeats. Filesystems allow 255 bytes; the rest is needed for
// the random id, the ".trashinfo" suffix and SetKey's temporary file.
const maxTrashNameLen = 180

// shortenTrashName cuts name to maxTrashNameLen bytes, never in the
// middle of a character. Only what is shown while browsing the trash gets
// shorter; the full name is in the record a restore uses.
func shortenTrashName(name string) string {
	if len(name) <= maxTrashNameLen {
		return name
	}
	cut := maxTrashNameLen
	for cut > maxTrashNameLen-utf8.UTFMax && !utf8.RuneStart(name[cut]) {
		cut--
	}
	return name[:cut]
}

// encodeTrashPath quotes a path the record's own line-based format could
// not hold as it is: one with a line break in it, or with whitespace at
// its end. Every other path is written as is, as it always has been. The
// two can't be confused, since an absolute path never starts with a quote.
func encodeTrashPath(path string) string {
	if strings.TrimSpace(path) == path && !strings.ContainsAny(path, "\r\n") {
		return path
	}
	return strconv.Quote(path)
}

func decodeTrashPath(value string) string {
	if strings.HasPrefix(value, `"`) {
		if path, err := strconv.Unquote(value); err == nil {
			return path
		}
	}
	return value
}

// writeTrashInfo reuses config.SetKey (atomic temp-file-plus-rename
// write, same as every other on-disk settings write in this project)
// rather than a second, trash-specific file writer — one call per key,
// which for a brand-new two-line file just means two small atomic
// rewrites in a row, a fine trade for not maintaining a parallel format.
func writeTrashInfo(path string, values map[string]string) error {
	for _, key := range [...]string{"path", "deleted_at"} {
		if err := config.SetKey(path, key, values[key]); err != nil {
			return err
		}
	}
	return nil
}

// ListTrash returns everything currently in trashDir, oldest first. An
// info/ record with no matching files/ entry, or one that fails to parse
// (missing/malformed path or deleted_at), is dropped rather than reported
// as an error and its stale sidecar file removed — an external "rm -rf"
// on part of the trash, outside breakthrough, is expected to look exactly
// like "that item just isn't there any more" the next time anything reads
// this directory (see ensureTrashSkeleton's own doc comment for the same
// principle applied to the directory itself).
func ListTrash(trashDir string) ([]TrashItem, error) {
	if err := ensureTrashSkeleton(trashDir); err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(trashInfoDir(trashDir))
	if err != nil {
		return nil, err
	}

	const suffix = ".trashinfo"
	var items []TrashItem
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || len(name) <= len(suffix) || name[len(name)-len(suffix):] != suffix {
			continue
		}
		id := name[:len(name)-len(suffix)]
		infoPath := filepath.Join(trashInfoDir(trashDir), name)

		if _, err := os.Lstat(filepath.Join(trashFilesDir(trashDir), id)); err != nil {
			_ = os.Remove(infoPath) // self-heal: the payload is gone, so is this record
			continue
		}

		values, _, err := config.ParseFile(infoPath)
		if err != nil {
			continue
		}
		deletedAt, err := time.Parse(time.RFC3339Nano, values["deleted_at"])
		if err != nil || values["path"] == "" {
			_ = os.Remove(infoPath) // malformed record, same self-healing as above
			continue
		}

		items = append(items, TrashItem{ID: id, OriginalPath: decodeTrashPath(values["path"]), DeletedAt: deletedAt})
	}

	sort.Slice(items, func(i, j int) bool { return items[i].DeletedAt.Before(items[j].DeletedAt) })
	return items, nil
}

// RestoreFromTrash moves item back to its OriginalPath. Baseline
// behaviour only, via Move's own force=false contract: refuses rather
// than overwriting if something already occupies OriginalPath, and fails
// outright if OriginalPath's parent directory no longer exists. Richer
// conflict handling (rename, merge into an existing same-named
// directory, ...) now exists too — internal/ui's own Restore-from-Trash
// routes through the same async, conflict-resolving Paste machinery an
// ordinary Paste already uses, which needs Move's own Force/OverwriteMode
// threaded through per-conflict rather than this function's own
// hardcoded zero-value MoveOptions{}, so it calls Move and
// RemoveTrashSidecar itself rather than through this one, simpler
// function. This one remains as the plain, no-conflict-resolution
// primitive — a real building block used by its own tests below, not
// dead code kept only for compatibility.
//
// Uses Move rather than a raw os.Rename for the same cross-device reason
// MoveToTrash does — a session trash under $XDG_RUNTIME_DIR restoring
// back to a real filesystem path is realistically a cross-device move as
// often as not.
func RestoreFromTrash(item TrashItem, trashDir string) error {
	if err := Move(item.Path(trashDir), item.OriginalPath, MoveOptions{}); err != nil { // zero value: Force false, mode never consulted
		return err
	}
	// If removing the sidecar fails, ListTrash's own self-healing (the
	// files/ entry is gone now, so this record no longer matches
	// anything) cleans it up on the next call — see its own doc comment.
	return RemoveTrashSidecar(trashDir, item.ID)
}

// RemoveTrashSidecar removes item's own .trashinfo sidecar directly,
// without touching its real payload at all — split out of
// RestoreFromTrash's own single combined call so a caller that needs to
// choose how the payload itself gets moved (Force, an OverwriteMode
// picked through a conflict dialog, ...) can still reuse just this half
// afterward. See RestoreFromTrash's own doc comment for exactly that
// caller.
func RemoveTrashSidecar(trashDir, id string) error {
	return os.Remove(trashInfoPath(trashDir, id))
}

// PurgeCompletely permanently removes path: os.Remove for a file or
// symlink, os.RemoveAll for a directory tree regardless of whether it's
// empty. Bypasses the trash entirely — unrelated to whatever
// MoveToTrash has already put there. Always gated by a confirmation
// dialog in internal/ui; never called directly from a keybinding without
// one.
func PurgeCompletely(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return os.RemoveAll(path)
	}
	return os.Remove(path)
}

// EmptyTrash permanently removes everything currently in trashDir, same
// confirmation requirement as PurgeCompletely. Returns how many items
// were removed; keeps going past a single item's failure so one stuck
// file doesn't block emptying the rest, but still reports the first
// error encountered.
func EmptyTrash(trashDir string) (removed int, err error) {
	items, err := ListTrash(trashDir)
	if err != nil {
		return 0, err
	}

	var firstErr error
	for _, item := range items {
		if err := purgeTrashItem(item, trashDir); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		removed++
	}

	// Whatever is left has no record: its record was damaged or deleted.
	// It still takes up space and still shows up while browsing the trash.
	leftovers, err := os.ReadDir(trashFilesDir(trashDir))
	if err != nil && firstErr == nil {
		firstErr = err
	}
	for _, entry := range leftovers {
		if _, err := os.Lstat(trashInfoPath(trashDir, entry.Name())); err == nil {
			continue // already tried and reported above
		}
		if err := os.RemoveAll(filepath.Join(trashFilesDir(trashDir), entry.Name())); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		removed++
	}
	return removed, firstErr
}

// CountTrash returns how many entries are in trashDir — exactly what
// EmptyTrash is going to remove, including any without a record, which
// ListTrash doesn't report.
func CountTrash(trashDir string) (int, error) {
	if err := ensureTrashSkeleton(trashDir); err != nil {
		return 0, err
	}
	entries, err := os.ReadDir(trashFilesDir(trashDir))
	return len(entries), err
}

func purgeTrashItem(item TrashItem, trashDir string) error {
	if err := os.RemoveAll(item.Path(trashDir)); err != nil {
		return err
	}
	return os.Remove(trashInfoPath(trashDir, item.ID))
}

// PruneTrashOptions is PruneTrash's own age/quota policy — see internal/
// config's trash_max_age_days/trash_quota_percent, which is where these
// values actually come from (internal/ui's pruneTrashAtStartup reads
// them off Settings before calling PruneTrash).
type PruneTrashOptions struct {
	// MaxAge is how long a trashed item is kept before it's removed
	// unconditionally, regardless of free space. Zero disables age-based
	// pruning entirely.
	MaxAge time.Duration
	// QuotaPercent keeps the trash's own on-disk size at or under this
	// percentage of the filesystem it lives on, oldest item first. Zero
	// disables quota-based pruning entirely.
	QuotaPercent int
}

// PruneTrashResult reports what PruneTrash actually removed, split by
// which of the two passes caught it — internal/ui's pruneTrashAtStartup
// uses this to word its own one-time startup notice.
type PruneTrashResult struct {
	RemovedByAge   int
	RemovedByQuota int
}

// Removed is the total across both passes.
func (r PruneTrashResult) Removed() int { return r.RemovedByAge + r.RemovedByQuota }

// PruneTrash applies opts' age and quota policy to trashDir. Meant to
// run once per program start (see internal/ui's pruneTrashAtStartup),
// not on every MoveToTrash — checking (and potentially deleting) on
// every single trash operation would mean a file already in the trash
// could vanish out from under a session that's still open, mid-use;
// once at startup, before the user has had a chance to add anything new
// yet, is the one point this can't surprise anyone still working with
// what's already there.
//
// Two independent passes, in this order:
//
//  1. Age: every item whose DeletedAt is older than opts.MaxAge is
//     removed unconditionally — a hard cutoff, not best-effort, so
//     "30 days" actually means 30 days regardless of how much space is
//     free.
//  2. Quota: a no-op if the age pass alone already brought the trash
//     under quota. Otherwise, oldest first (ListTrash's own order),
//     items are removed until the trash's own on-disk size is back at
//     or under opts.QuotaPercent of the hosting filesystem's total
//     capacity (see FetchDiskUsage — UsedBytes+AvailBytes as the "how
//     big is this drive" proxy, close enough for a backstop like this
//     without needing a raw statfs call of its own).
//
// Never fails outright over a filesystem-inspection problem (e.g. df
// not on $PATH): the quota pass is silently skipped rather than
// blocking startup over a smaller feature not working, the same
// tolerance FetchDiskUsage's own other callers already have. A single
// item's own removal failure is collected (the first one) but doesn't
// stop the rest, the same as EmptyTrash.
func PruneTrash(trashDir string, opts PruneTrashOptions) (PruneTrashResult, error) {
	var result PruneTrashResult

	items, err := ListTrash(trashDir)
	if err != nil {
		return result, err
	}

	var firstErr error

	if opts.MaxAge > 0 {
		cutoff := time.Now().Add(-opts.MaxAge)
		var kept []TrashItem
		for _, item := range items {
			if !item.DeletedAt.Before(cutoff) {
				kept = append(kept, item)
				continue
			}
			if err := purgeTrashItem(item, trashDir); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				kept = append(kept, item) // still on disk — the quota pass below should still see it
				continue
			}
			result.RemovedByAge++
		}
		items = kept
	}

	if opts.QuotaPercent > 0 && len(items) > 0 {
		removed, err := pruneOverQuota(trashDir, items, opts.QuotaPercent)
		result.RemovedByQuota = removed
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}

	return result, firstErr
}

// fetchDiskUsageForQuota is FetchDiskUsage, a package-level var so a
// test can substitute a controlled DiskUsage instead of depending on
// this machine's own real, unpredictable disk size to exercise
// pruneOverQuota's own over/under-quota branches deterministically —
// the same test-seam shape internal/ui's loadInitialSettings/
// sedPreviewFunc already use for the same "real thing isn't
// controllable enough for a unit test" reason.
var fetchDiskUsageForQuota = FetchDiskUsage

// pruneOverQuota removes items — expected already oldest-first, i.e.
// straight from ListTrash — until together they are back at or under
// quotaPercent of the filesystem the trash lives on. Entries without a
// record don't count: nothing here removes them, so counting them would
// only cost the user items that are still restorable. Does
// nothing, successfully, if fetchDiskUsageForQuota can't determine that
// filesystem's size at all (see PruneTrash's own doc comment on why
// this degrades rather than errors).
func pruneOverQuota(trashDir string, items []TrashItem, quotaPercent int) (removed int, err error) {
	usage, ok := fetchDiskUsageForQuota(trashDir)
	if !ok {
		return 0, nil
	}
	totalBytes := usage.UsedBytes + usage.AvailBytes
	if totalBytes <= 0 {
		return 0, nil
	}
	quotaBytes := totalBytes * int64(quotaPercent) / 100

	var trashBytes int64
	sizes := make([]int64, len(items))
	for i, item := range items {
		// Whatever could be measured, if part of it can't be read: one
		// such item shouldn't keep the quota from working at all.
		sizes[i], _ = dirSize(item.Path(trashDir))
		trashBytes += sizes[i]
	}

	var firstErr error
	for i, item := range items {
		if trashBytes <= quotaBytes {
			break
		}
		if err := purgeTrashItem(item, trashDir); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		removed++
		trashBytes -= sizes[i]
	}
	return removed, firstErr
}

// dirSize returns the total apparent size (sum of file sizes, not disk
// blocks actually allocated) of everything under path — just path's own
// size if it's a plain file or symlink, the same "no special-casing
// needed" shape CountEntries below already has for a non-directory.
func dirSize(path string) (int64, error) {
	var total int64
	err := filepath.WalkDir(path, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	return total, err
}

// CountEntries returns how many filesystem entries exist inside path, not
// counting path itself — used to word a Remove confirmation with a real
// count ("... and 42 items inside it?") instead of a vague "and its
// contents". Returns 0, nil for a plain file/symlink or an empty
// directory.
func CountEntries(path string) (int, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return 0, err
	}
	if !fi.IsDir() {
		return 0, nil
	}

	count := 0
	err = filepath.WalkDir(path, func(p string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != path {
			count++
		}
		return nil
	})
	return count, err
}
