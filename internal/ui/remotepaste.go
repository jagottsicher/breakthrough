// remotepaste.go is Copy/Cut/Paste's own remote-aware transfer engine
// — used whenever the clipboard's own source or the destination panel
// (or both) is a remote connection, in place of pasteconflict.go's own
// local-only engine (see pasteInto's own dispatch).
//
// Deliberately simpler than that one: every destination that already
// exists is skipped rather than offering pasteconflict.go's own rich
// per-item overwrite/rename/skip-all dialog, no "preserve attributes"
// or "follow symlinks" option (a symlink anywhere in the tree being
// copied is skipped outright, never followed and never recreated as a
// symlink on the other end — recreating one meaningfully across two
// different machines has no single right answer this project has
// picked yet), and no visible progress indicator while it runs, only
// a final summary once it's done. All of that is real, deliberately
// out-of-scope-for-now polish this first version doesn't have yet —
// see the user-guide's own "Remote connections" section for the
// current, honest list.
package ui

import (
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/jagottsicher/breakthrough/internal/archive"
	"github.com/jagottsicher/breakthrough/internal/fsops"
	"github.com/jagottsicher/breakthrough/internal/remotefs"
)

// transferSide wraps one endpoint of a remote-aware paste — nil
// client means the real local filesystem, matching remote/
// clipboardSourceClient's own "nil means local" convention throughout
// this package. Its own methods pick path/os or the Client's own
// method as appropriate, so copyTransferItem itself never needs to
// know which side of the transfer it's currently touching.
type transferSide struct {
	client remotefs.Client
}

func (s transferSide) join(dir, name string) string {
	if s.client == nil {
		return filepath.Join(dir, name)
	}
	return path.Join(dir, name)
}

// lstatType reports p's own fsops.EntryType without following a
// symlink — the same Lstat-based classification every other remote
// operation in this project already keys its own recursion/removal
// decisions on (see removeRemoteRecursive's own doc comment).
func (s transferSide) lstatType(p string) (fsops.EntryType, error) {
	if s.client == nil {
		fi, err := os.Lstat(p)
		if err != nil {
			return 0, err
		}
		switch {
		case fi.Mode()&os.ModeSymlink != 0:
			return fsops.TypeSymlinkFile, nil // exact symlink kind doesn't matter here — see copyTransferItem, every one is skipped alike
		case fi.IsDir():
			return fsops.TypeDir, nil
		default:
			return fsops.TypeFile, nil
		}
	}
	entry, err := s.client.Lstat(p)
	if err != nil {
		return 0, err
	}
	return entry.Type, nil
}

func (s transferSide) list(dir string) ([]fsops.Entry, error) {
	if s.client == nil {
		return fsops.ListDir(dir)
	}
	return s.client.ListDir(dir)
}

func (s transferSide) exists(p string) bool {
	if s.client == nil {
		_, err := os.Lstat(p)
		return err == nil
	}
	_, err := s.client.Lstat(p)
	return err == nil
}

// lstat is exists' own richer sibling, for the one caller (pasteWalk,
// once either side of a Paste is remote) that needs real file info —
// size/mtime/IsDir — for a conflict already confirmed to exist via
// exists, not just a yes/no answer. Returns a real os.FileInfo either
// way, so pasteConflict/resolveConflictAsync/pasteWalk's own
// autoMergeDirectories check never need to know or care which side of
// the transfer produced it — see entryFileInfo's own doc comment for
// how the remote half gets there.
func (s transferSide) lstat(p string) (os.FileInfo, error) {
	if s.client == nil {
		return os.Lstat(p)
	}
	entry, err := s.client.Lstat(p)
	if err != nil {
		return nil, err
	}
	return entryFileInfo{entry}, nil
}

// statOrNotExist is pasteWalk's own conflict check, generalized across
// local and remote: mirrors os.Lstat's own three-way "exists / genuinely
// doesn't / some other real error" contract exactly for the local side
// (nothing changes there — the identical os.Lstat/os.IsNotExist pair
// this always used), but folds the remote side's own coarser two-way
// answer into it rather than pretending a false distinction: an SFTP
// error has no reliable, protocol-guaranteed way to tell "no such file"
// apart from other failures the way os.IsNotExist can locally (nothing
// elsewhere in this project has ever needed to make that call before —
// see transferSide.exists' own doc comment, which already accepts the
// exact same simplification for every other remote existence check in
// this file). So a remote Lstat failure of any kind is treated as
// "doesn't exist" here, exactly like exists() already does — a
// genuinely different failure (permission denied on the parent
// directory, say) then simply surfaces moments later from whatever
// real operation pasteOne's own create/mkdir attempts next, still a
// real, reported error, just one step further downstream than the
// local path's own immediate one.
func (s transferSide) statOrNotExist(p string) (info os.FileInfo, notExist bool, err error) {
	if s.client == nil {
		info, err = os.Lstat(p)
		if err == nil {
			return info, false, nil
		}
		if os.IsNotExist(err) {
			return nil, true, nil
		}
		return nil, false, err
	}
	info, err = s.lstat(p)
	if err != nil {
		return nil, true, nil
	}
	return info, false, nil
}

// removeAll deletes an existing p outright — the one step ReplaceEntirely
// needs before recreating a directory conflict from scratch (see
// pasteTransferItem), mirroring os.RemoveAll's own "remove p and
// everything under it" contract for the remote side via
// removeRemoteRecursive.
func (s transferSide) removeAll(p string) error {
	if s.client == nil {
		return os.RemoveAll(p)
	}
	return removeRemoteRecursive(s.client, p, true)
}

// entryFileInfo adapts a remotefs Client's own fsops.Entry (from Lstat)
// to the real os.FileInfo interface pasteconflict.go's job/dialog
// machinery already speaks throughout (pasteConflict.srcInfo/dstInfo,
// resolveConflictAsync's ModTime/Size comparisons, pasteWalk's own
// IsDir check) — letting that whole machinery stay completely unaware
// of whether a given conflict's info came from a real local os.Lstat or
// a remote Client.Lstat call. Sys() has no local-os-specific analogue
// to report for a remote entry, so it returns nil, the same as any
// os.FileInfo implementation with nothing meaningful to put there.
type entryFileInfo struct {
	entry fsops.Entry
}

func (e entryFileInfo) Name() string       { return e.entry.Name }
func (e entryFileInfo) Size() int64        { return e.entry.Size }
func (e entryFileInfo) Mode() os.FileMode  { return e.entry.Mode }
func (e entryFileInfo) ModTime() time.Time { return e.entry.ModTime }
func (e entryFileInfo) IsDir() bool        { return e.entry.IsDir }
func (e entryFileInfo) Sys() any           { return nil }

// remotePathOverlaps is fsops.Overlaps' own remote counterpart, for the
// one case its local, filepath.Rel-based logic can't be reused for
// directly: two paths on the very same remote connection (see
// pasteOverlaps). Remote paths are always POSIX-"/"-separated and
// already absolute (see remotefs's own package doc comment), so the
// same "dst is src itself, or lives inside it" question reduces to a
// plain string prefix check via the "path" package instead of
// filepath.Rel's OS-specific one.
func remotePathOverlaps(src, dst string) bool {
	src = path.Clean(src)
	dst = path.Clean(dst)
	return dst == src || strings.HasPrefix(dst, src+"/")
}

// pasteOverlaps is pasteWalk's own overlap check, generalized across
// however many of job's two ends are remote — see fsops.Overlaps' own
// doc comment for why this matters at all (pasting into the very thing
// being read from). Two genuinely different machines (a local src with
// a remote dst, or two different remote connections) can never overlap
// by construction — a path on one has no meaning on the other — so this
// only ever does real work for a same-machine transfer: both local, or
// the same live remote Client value on both ends, or two connections to
// the same account (one server open in two tabs — see sameServer).
func pasteOverlaps(job *pasteJob, src, dst string) bool {
	switch {
	case job.srcClient == nil && job.destClient == nil:
		return fsops.Overlaps(src, dst)
	case job.srcClient != nil && (job.srcClient == job.destClient || job.sameServer):
		return remotePathOverlaps(src, dst)
	default:
		return false
	}
}

// sameServer reports whether a and b, the clients of two tabs, are
// connected to the same account on the same machine.
func (r *Root) sameServer(a, b remotefs.Client) bool {
	if a == nil || b == nil {
		return false
	}
	connA, okA := r.connectionOf(a)
	connB, okB := r.connectionOf(b)
	return okA && okB && strings.EqualFold(connA.Host, connB.Host) && connA.User == connB.User &&
		sftpPort(connA) == sftpPort(connB)
}

func sftpPort(c remotefs.Connection) int {
	if c.Port == 0 {
		return 22 // see remotefs.Connection.Port
	}
	return c.Port
}

func (r *Root) connectionOf(client remotefs.Client) (conn remotefs.Connection, ok bool) {
	r.forEachTab(func(p *Panel) {
		if p.remote == client {
			conn, ok = p.remoteConn, true
		}
	})
	return conn, ok
}

// overlapsThroughAlias catches what sameServer can't see: one machine
// reached under two different host names or users. If the paths overlap
// and src looks exactly the same through the destination's own
// connection, it is taken to be the same file, since the price of
// guessing wrong the other way is losing it.
func overlapsThroughAlias(job *pasteJob, src, dst string) bool {
	if job.srcClient == nil || job.destClient == nil || job.srcClient == job.destClient {
		return false
	}
	if !remotePathOverlaps(src, dst) && !remotePathOverlaps(dst, src) {
		return false
	}
	here, err := job.srcClient.Lstat(src)
	if err != nil {
		return false
	}
	there, err := job.destClient.Lstat(src)
	return err == nil && here.Type == there.Type && here.Size == there.Size && here.ModTime.Equal(there.ModTime)
}

// remove removes p, a single file.
func (s transferSide) remove(p string) error {
	if s.client == nil {
		return os.Remove(p)
	}
	return s.client.Remove(p)
}

func (s transferSide) rename(oldPath, newPath string) error {
	if s.client == nil {
		return os.Rename(oldPath, newPath)
	}
	return s.client.Rename(oldPath, newPath)
}

func (s transferSide) chmod(p string, mode os.FileMode) error {
	if s.client == nil {
		return os.Chmod(p, mode)
	}
	return s.client.Chmod(p, mode)
}

// tempSibling is a fresh, hidden name in p's own directory.
func (s transferSide) tempSibling(p string) string {
	name := fmt.Sprintf(".breakthrough-%016x", rand.Uint64())
	if s.client == nil {
		return filepath.Join(filepath.Dir(p), name)
	}
	return path.Join(path.Dir(p), name)
}

// removeEmptyDir removes p, a directory the caller knows to be empty.
func (s transferSide) removeEmptyDir(p string) error {
	if s.client == nil {
		return os.Remove(p)
	}
	return s.client.RemoveDirectory(p)
}

func (s transferSide) open(p string) (io.ReadCloser, error) {
	if s.client == nil {
		return os.Open(p)
	}
	return s.client.Open(p)
}

func (s transferSide) create(p string) (io.WriteCloser, error) {
	if s.client == nil {
		return os.Create(p)
	}
	return s.client.Create(p)
}

func (s transferSide) mkdir(p string) error {
	if s.client == nil {
		return os.Mkdir(p, 0o755)
	}
	return s.client.Mkdir(p)
}

// transferSkip records one path this transfer deliberately left
// alone — always a symlink (see copyTransferItem) — so the caller can
// summarize "N symlinks skipped" once the whole transfer finishes,
// rather than the skip passing by silently.
type transferSkip struct {
	path string
}

// copyTransferItem copies srcPath (on src) to destPath (on dest) —
// recursively, for a real directory; skipped outright, recorded in
// *skipped, for a symlink of any kind; a plain streamed Open-to-Create
// copy for anything else. Refuses to overwrite an existing destPath —
// this engine's own "never silently replace" policy (see this file's
// own package doc comment) — reporting that refusal as a real error
// rather than a silent skip, since unlike a symlink this is something
// the user most likely *did* want copied, just not clobbering
// something already there.
//
// thisSkipped reports whether srcPath itself (not some descendant
// found during a directory's own recursion, which is recorded in
// *skipped instead and never affects the parent directory's own
// success) was a symlink left untouched — runRemotePaste's own loop
// needs this to tell "genuinely copied" apart from "skipped, nothing
// there to count as succeeded or, for a move, to remove the source
// of".
func copyTransferItem(src, dest transferSide, srcPath, destPath string, skipped *[]transferSkip) (thisSkipped bool, err error) {
	srcType, err := src.lstatType(srcPath)
	if err != nil {
		return false, err
	}

	switch srcType {
	case fsops.TypeSymlinkFile, fsops.TypeSymlinkDir, fsops.TypeSymlinkBroken:
		*skipped = append(*skipped, transferSkip{path: srcPath})
		return true, nil
	case fsops.TypeDir:
		if dest.exists(destPath) {
			return false, fmt.Errorf("%s already exists", destPath)
		}
		if err := dest.mkdir(destPath); err != nil {
			return false, err
		}
		children, err := src.list(srcPath)
		if err != nil {
			return false, err
		}
		for _, child := range children {
			if _, err := copyTransferItem(src, dest, src.join(srcPath, child.Name), dest.join(destPath, child.Name), skipped); err != nil {
				return false, err
			}
		}
		return false, nil
	default: // plain file, or a special file (socket/FIFO/device) treated the same as one — copying its byte content, not recreating the special node itself, is the only thing Open/Create can do either way
		if dest.exists(destPath) {
			return false, fmt.Errorf("%s already exists", destPath)
		}
		return false, copyTransferFile(src, dest, srcPath, destPath)
	}
}

func copyTransferFile(src, dest transferSide, srcPath, destPath string) error {
	r, err := src.open(srcPath)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	w, err := dest.create(destPath)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, r); err != nil {
		_ = w.Close()
		return err
	}
	return w.Close()
}

// pasteTransferItem is copyTransferItem's own richer sibling: the same
// recursive copy, but Force/Mode-aware (see fsops.OverwriteMode's own
// doc comment for the two choices, mirrored here exactly — Copy's own
// "remove dst first, then recurse into what's now empty space for
// ReplaceEntirely; recurse straight in, overwriting only names both
// sides share, for MergeInto" shape, including copyDir's own detail
// that every nested child is written unconditionally once Force is
// true at the top, never asked about individually a second time) and
// progress-reporting (onFile/onBytes, the same contract
// fsops.CopyOptions/MoveOptions already give pasteOne locally) — so
// pasteOne can drive a remote-involving paste through the exact same
// job/dialog machinery as a local one, once either side of it is
// remote (see pasteWalk/pasteOne's own doc comments).
//
// skippedSymlinks collects every symlink path left untouched, the same
// "never followed, never recreated" simplification copyTransferItem's
// own package doc comment already documents — still true here, for the
// same reason: recreating a symlink meaningfully across two different
// machines has no single right answer this project has picked yet.
//
// topLevelSkipped reports whether srcPath itself (never a descendant
// found during a directory's own recursion, which only ever affects
// *skippedSymlinks — see copyTransferItem's own identical
// thisSkipped/skipped split for the reasoning) was a symlink left
// untouched — pasteOneRemote needs this to tell "genuinely copied, safe
// to remove the source of for a Cut" apart from "skipped: nothing there
// to have moved at all, the original must survive".
//
// Recursion always calls this real function directly, never through
// runPasteTransferItem below — the same "the swappable var is only the
// top-level entry point, recursion never re-enters it" shape
// fsops.Copy/copyDir already establish for fsCopy.
func pasteTransferItem(src, dest transferSide, srcPath, destPath string, force bool, mode fsops.OverwriteMode, onFile func(string), onBytes func(int64), skippedSymlinks *[]string) (topLevelSkipped bool, err error) {
	srcType, err := src.lstatType(srcPath)
	if err != nil {
		return false, err
	}

	if srcType == fsops.TypeSymlinkFile || srcType == fsops.TypeSymlinkDir || srcType == fsops.TypeSymlinkBroken {
		*skippedSymlinks = append(*skippedSymlinks, srcPath)
		return true, nil
	}

	exists := dest.exists(destPath)
	if exists && !force {
		return false, fmt.Errorf("%s already exists", destPath)
	}

	if srcType == fsops.TypeDir {
		if exists && mode == fsops.ReplaceEntirely {
			if err := dest.removeAll(destPath); err != nil {
				return false, err
			}
			exists = false
		}
		if !exists {
			if err := dest.mkdir(destPath); err != nil {
				return false, err
			}
		}
		children, err := src.list(srcPath)
		if err != nil {
			return false, err
		}
		for _, child := range children {
			// Force always propagates unchanged into every nested level,
			// the same as fsops.copyDir's own recursion — a MergeInto's
			// own "ask again per nested conflict" would need this dialog
			// to somehow surface a second round of questions mid-recursion,
			// which neither engine does; a name both sides share below the
			// top level is always just overwritten once Force already
			// allowed proceeding at all.
			if _, err := pasteTransferItem(src, dest, src.join(srcPath, child.Name), dest.join(destPath, child.Name), true, mode, onFile, onBytes, skippedSymlinks); err != nil {
				return false, err
			}
		}
		return false, nil
	}

	// A plain file (or a special file — socket/FIFO/device — copied the
	// same way, the only thing Open/Create can do with one either way):
	// force alone is enough to proceed, the same as fsops.Copy's own
	// "mode only matters for a directory" contract — overwriting a
	// file's own content has only one sensible meaning regardless of
	// Merge vs Replace.
	if onFile != nil {
		onFile(srcPath)
	}
	return false, pasteTransferFile(src, dest, srcPath, destPath, onBytes)
}

// runPasteTransferItem is pasteOneRemote's own entry point into
// pasteTransferItem — a package-level var for the same reason
// fsCopy/fsMove are (see their own doc comment): a test can substitute
// a wrapper that still calls through to the real implementation but
// signals once it actually returns, the one way to deterministically
// wait for a remote-involving pasteWalk's own background goroutine to
// have done its real work against a fake remote client.
var runPasteTransferItem = pasteTransferItem

// pasteTransferFile is copyTransferItem's own progress-reporting
// sibling — see pasteTransferItem's own doc comment for why a second,
// parallel function exists rather than adding onBytes to
// copyTransferFile itself: the archive-extraction path
// (runRemoteArchiveExtraction) that still calls the plain version has
// no job-wide progress to report into at all.
//
// The actual copy runs through transferWithProgress — see its own doc
// comment for why this can't just be a plain io.Copy call once either
// side is remote (see remotefs.Dial's own UseConcurrentWrites doc
// comment for the real, user-reported slowness this exists to fix).
//
// The content goes to a temporary name next to destPath first and only
// takes destPath's place once it is complete: a transfer that fails
// halfway must neither cost the user the file that was there before, nor
// leave a partial one under the real name. Concurrent writes make the
// latter worse than it sounds — a failed one can have the *right* final
// size with a hole in the middle.
func pasteTransferFile(src, dest transferSide, srcPath, destPath string, onBytes func(int64)) error {
	r, err := src.open(srcPath)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	old, isNew, err := dest.statOrNotExist(destPath)
	if err != nil {
		return err
	}
	if !isNew && old.IsDir() {
		return fmt.Errorf("%s is a directory", destPath)
	}

	tmp := dest.tempSibling(destPath)
	if err := writeNewFile(src, dest, r, tmp, old, onBytes); err != nil {
		_ = dest.remove(tmp)
		return err
	}
	if !isNew {
		return dest.swapIn(tmp, destPath)
	}
	if err := dest.rename(tmp, destPath); err != nil {
		_ = dest.remove(tmp)
		return err
	}
	return nil
}

// writeNewFile streams r into the new file tmp. If tmp is about to replace
// old, it gets old's permissions before any content: it must not be
// readable by more people than old was.
func writeNewFile(src, dest transferSide, r io.Reader, tmp string, old os.FileInfo, onBytes func(int64)) error {
	w, err := dest.create(tmp)
	if err != nil {
		return err
	}
	if old != nil && old.Mode()&os.ModeSymlink == 0 && old.Mode().Perm() != 0 {
		if err := dest.chmod(tmp, old.Mode()); err != nil {
			_ = w.Close()
			return err
		}
	}
	if err := transferWithProgress(src, dest, r, w, onBytes); err != nil {
		_ = w.Close()
		return err
	}
	return w.Close()
}

// swapIn replaces destPath with the finished file tmp. remotefs.Client's
// Rename never overwrites, so the old file steps aside first and comes
// back if the second rename fails.
func (s transferSide) swapIn(tmp, destPath string) error {
	old := s.tempSibling(destPath)
	if err := s.rename(destPath, old); err != nil {
		_ = s.remove(tmp)
		return err
	}
	if err := s.rename(tmp, destPath); err != nil {
		_ = s.remove(tmp)
		if undoErr := s.rename(old, destPath); undoErr != nil {
			return fmt.Errorf("%w (the previous version is now %s)", err, old)
		}
		return err
	}
	if err := s.remove(old); err != nil {
		return fmt.Errorf("replaced %s, but could not delete its previous version %s: %w", destPath, old, err)
	}
	return nil
}

// transferWithProgress moves r's content into w, reporting the
// cumulative byte count after every chunk — explicitly routed toward
// whichever remote side's own real batch method actually helps
// (pkg/sftp's own concurrent dispatch — see remotefs.Dial's own
// UseConcurrentWrites/UseConcurrentReads doc comments), rather than
// handing both to a plain io.Copy and trusting its own automatic
// src-then-dest interface dispatch to find it, which it can't be
// trusted to: a real live-reported regression, not a guess. Go's own
// *os.File implements *both* io.WriterTo and io.ReaderFrom itself now
// (for its own sendfile/copy_file_range fast path when the other side
// is also a real file) — meaning the common upload's own local source,
// and the common download's own local destination, always satisfy
// io.WriterTo/io.ReaderFrom regardless of anything this package wraps
// them in. io.Copy always checks the *source's* own WriteTo first, no
// matter what dst is, so for an upload that permanently hides a remote
// destination's own ReaderFrom — the fast path this whole thing exists
// to reach — the instant the source happens to be a real local file,
// which for an upload it always is.
//
// Checking dest's own client first (an upload, or a same-connection
// relay through this side) rather than src's is deliberate: a
// destination transferSide answering "remote" is the side whose own
// ReaderFrom actually matters here, symmetric with checking src's
// client for the WriteTo/download case right below it.
func transferWithProgress(src, dest transferSide, r io.Reader, w io.Writer, onBytes func(int64)) error {
	if dest.client != nil {
		if rf, ok := w.(io.ReaderFrom); ok {
			reader := io.Reader(r)
			if onBytes != nil {
				reader = &progressReader{r: r, onBytes: onBytes}
			}
			_, err := rf.ReadFrom(reader)
			return err
		}
	}
	if src.client != nil {
		if wt, ok := r.(io.WriterTo); ok {
			writer := io.Writer(w)
			if onBytes != nil {
				writer = &progressWriter{w: w, onBytes: onBytes}
			}
			_, err := wt.WriteTo(writer)
			return err
		}
	}
	reader := io.Reader(r)
	if onBytes != nil {
		reader = &progressReader{r: r, onBytes: onBytes}
	}
	_, err := io.Copy(w, reader)
	return err
}

// progressReader wraps r, reporting the running total of bytes read so
// far after every chunk — the same running-total contract
// fsops.CopyOptions.OnBytes already documents for the local engine
// (see pasteTransferItem's own doc comment). Used on the upload side
// of transferWithProgress, where dest's own ReadFrom is called
// directly rather than through io.Copy.
type progressReader struct {
	r       io.Reader
	read    int64
	onBytes func(int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.read += int64(n)
		p.onBytes(p.read)
	}
	return n, err
}

// Stat forwards to the underlying reader's own Stat when it has one —
// a local *os.File source always does. pkg/sftp's own concurrent-write
// ReadFrom (see remotefs.Dial's own UseConcurrentWrites doc comment)
// uses exactly this optional interface to learn the transfer's total
// size up front, which is what it bases its own worker count on;
// hiding it here — a real, live-reported regression, not a guess —
// silently put every real upload straight back onto the single-worker
// sequential path regardless of the setting, since with no way to
// learn the size it never even attempts concurrency at all. A reader
// with no Stat of its own (or one that errors) reports that error
// back unchanged, the exact same "stays 0, falls back to sequential"
// outcome pkg/sftp's own type switch already gives a reader that never
// implemented this interface to begin with.
func (p *progressReader) Stat() (os.FileInfo, error) {
	s, ok := p.r.(interface{ Stat() (os.FileInfo, error) })
	if !ok {
		return nil, errors.New("progressReader: underlying reader has no Stat")
	}
	return s.Stat()
}

// progressWriter wraps w, reporting the running total of bytes written
// so far after every chunk. Used on the download side of
// transferWithProgress, where src's own WriteTo is called directly
// rather than through io.Copy — safe to keep this simple even though a
// remote source's own concurrent-read implementation fetches data over
// several parallel requests, since it still delivers it to the
// io.Writer it was given one chunk at a time, in file order, from a
// single goroutine; a real io.Writer has no offset parameter to make
// anything else safe.
type progressWriter struct {
	w       io.Writer
	written int64
	onBytes func(int64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.written += int64(n)
	p.onBytes(p.written)
	return n, err
}

// finishRemotePaste applies runRemoteArchiveExtraction's own outcome —
// its only caller. An ordinary remote-involving Paste instead goes
// through startPaste/pasteconflict.go, sharing the exact same conflict
// dialog/queue a local Paste always has (see pasteJob's own
// srcClient/destClient doc comment). Reloads panel if it's still open
// and reports any error/skip summary through the ordinary error
// overlay. move is always false for archive extraction (Cut has
// nothing to remove afterward from inside a read-only archive) but
// kept as a parameter rather than hardcoded, since nothing about the
// logic itself assumes that.
func (r *Root) finishRemotePaste(panel *Panel, succeeded int, skipped []transferSkip, firstErr error, move bool) {
	if move && firstErr == nil {
		r.setClipboard(nil, false)
	}
	if r.hasTab(panel) {
		r.showError(panel.load(panel.path))
	}
	r.showError(remotePasteSummaryError(succeeded, skipped, firstErr))
}

// startRemoteArchiveExtraction is pasteInto's own action once
// Root.remoteArchiveExtractionFor has confirmed the clipboard names
// members inside a remote-staged archive and the destination is
// itself a remote directory — archive.Extract only ever writes to a
// real local directory, so this extracts into a fresh local temp
// directory first and then uploads each of the resulting top-level
// items (named exactly as archive.Extract's own doc comment
// describes: destDir/<member's own base name>) the same way an
// ordinary local-source Paste to a remote destination already uploads
// a real local tree (copyTransferItem) — no second, bespoke upload
// path. Reports through finishRemotePaste, the same as any other
// remote-aware paste; move is always false here, since Cut is already
// refused for an archive member before this is ever reached (see
// pasteInto).
func (r *Root) startRemoteArchiveExtraction(archiveLocalPath string, members []archive.Entry, destClient remotefs.Client, destDir string) {
	panel := r.panel
	r.safeGo("archive extract", nil, func() {
		succeeded, skipped, firstErr := runRemoteArchiveExtraction(archiveLocalPath, members, destClient, destDir)
		r.app.QueueUpdateDraw(func() {
			r.finishRemotePaste(panel, succeeded, skipped, firstErr, false)
		})
	})
}

// runRemoteArchiveExtraction is startRemoteArchiveExtraction's own
// synchronous core, split out the same directly-testable way every
// other remote transfer's own core function in this file already is:
// archive.Extract into a throwaway local temp directory (removed
// again once every item's own upload has been attempted, success or
// not), then copyTransferItem uploads each of its own top-level
// results in turn, the same as any other local-source tree headed to
// a remote destination.
func runRemoteArchiveExtraction(archiveLocalPath string, members []archive.Entry, destClient remotefs.Client, destDir string) (succeeded int, skipped []transferSkip, firstErr error) {
	tempDir, err := os.MkdirTemp("", "breakthrough-archive-extract-*")
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = os.RemoveAll(tempDir) }()

	if err := archive.Extract(archiveLocalPath, members, tempDir); err != nil {
		return 0, nil, fmt.Errorf("extract from %s: %w", archiveLocalPath, err)
	}

	src := transferSide{client: nil}
	dest := transferSide{client: destClient}
	seen := make(map[string]bool, len(members))
	for _, m := range members {
		name := path.Base(path.Clean(m.Path))
		if seen[name] {
			// Several marked members sharing one common top-level
			// ancestor (e.g. a directory plus one of its own already-
			// included descendants) already land in the same uploaded
			// tree the first time around — nothing left for a repeat to
			// do.
			continue
		}
		seen[name] = true

		itemSkipped, err := copyTransferItem(src, dest, src.join(tempDir, name), dest.join(destDir, name), &skipped)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", name, err)
			}
			continue
		}
		if !itemSkipped {
			succeeded++
		}
	}
	return succeeded, skipped, firstErr
}

// removeTransferSource deletes item outright once it's been
// successfully copied elsewhere, for a Cut+Paste — Lstat-based, the
// same "never resolve a symlink into its own target before deciding
// how to delete it" care every other remote/local delete in this
// project already takes.
func removeTransferSource(client remotefs.Client, item string) error {
	if client == nil {
		return fsops.PurgeCompletely(item)
	}
	entry, err := client.Lstat(item)
	if err != nil {
		return err
	}
	return removeRemoteRecursive(client, item, entry.Type == fsops.TypeDir)
}

// remotePasteSummaryError turns a remote paste's own outcome into one
// user-facing error, or nil if there's nothing worth reporting at all
// (everything copied, nothing skipped) — showError already treats a
// nil error as "say nothing further", the same as every other call
// site in this package.
func remotePasteSummaryError(succeeded int, skipped []transferSkip, firstErr error) error {
	if firstErr == nil && len(skipped) == 0 {
		return nil
	}
	var b strings.Builder
	if firstErr != nil {
		b.WriteString(firstErr.Error())
	}
	if len(skipped) > 0 {
		if b.Len() > 0 {
			b.WriteString("; ")
		}
		fmt.Fprintf(&b, "%d symlink(s) skipped (not supported yet)", len(skipped))
	}
	return fmt.Errorf("%s", b.String())
}
