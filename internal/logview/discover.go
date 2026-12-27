package logview

import (
	"compress/bzip2"
	"compress/gzip"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"
)

// FileGroup is one logrotate family — "access.log",
// "access.log.1", "access.log.2.gz" — collapsed to a single entry the
// selection screen shows and the user picks as one unit. Files is
// sorted newest-rotation-first (the plain file, then .1, .2, ...), the
// order a logrotate family is naturally read in.
type FileGroup struct {
	Base  string // the family's own shared name, e.g. "access.log"
	Files []CandidateFile
}

// Newest returns g's own most-recently-rotated file — Files[0], since
// Files is always sorted newest-rotation-first (see this type's own
// doc comment) — and ok=false only for a group Discover could never
// actually produce (an empty Files), kept as a real check rather than
// an assumption since logAuditGroupInfo's own Size/Modified columns
// call this directly against whatever the selection table currently
// holds.
func (g FileGroup) Newest() (CandidateFile, bool) {
	if len(g.Files) == 0 {
		return CandidateFile{}, false
	}
	return g.Files[0], true
}

// CandidateFile is one file discovered by Discover.
type CandidateFile struct {
	Path       string
	Compressed bool // true for any of supportedCompressedExts, or a compression Open doesn't recognize at all
	Supported  bool // false only for a compression extension Open doesn't recognize at all — every one it does (gz/xz/zst/bz2) is always Supported
	// Size/ModTime come from the same os.ReadDir entry Discover already
	// has in hand — no extra os.Stat call — for the selection screen's
	// own Size/Modified columns (see logAuditGroupInfo), per the user's
	// own explicit request to see those without opening the group first.
	Size    int64
	ModTime time.Time
}

// rotationSuffixes strips, in order, the pieces a logrotate'd file name
// is actually built from — compression extension, then a numeric
// rotation index (".1", ".2", ...) or a dateext timestamp
// ("-20260101" or ".20260101") — repeatedly, so e.g.
// "access.log.2.gz" reduces to "access.log" in two passes (gz, then
// ".2").
var (
	reCompressedSuffix = regexp.MustCompile(`(?i)\.(gz|bz2|xz|zst)$`)
	reNumericSuffix    = regexp.MustCompile(`\.\d+$`)
	reDateSuffix       = regexp.MustCompile(`[-.]\d{8}$`)
)

// familyBase reduces name to the shared base name its whole logrotate
// family has in common — see rotationSuffixes' own doc comment.
func familyBase(name string) string {
	for {
		switch {
		case reCompressedSuffix.MatchString(name):
			name = reCompressedSuffix.ReplaceAllString(name, "")
		case reNumericSuffix.MatchString(name):
			name = reNumericSuffix.ReplaceAllString(name, "")
		case reDateSuffix.MatchString(name):
			name = reDateSuffix.ReplaceAllString(name, "")
		default:
			return name
		}
	}
}

// compressedExt reports the lowercase compression extension of name
// ("gz", "xz", "zst", "bz2"), or "" if name has none.
func compressedExt(name string) string {
	m := reCompressedSuffix.FindString(name)
	if m == "" {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(m, "."))
}

// supportedCompressedExts is what Open can actually decompress — gzip,
// xz, zstd, and bzip2 (Phase 1b), all pure Go, no CGO: gzip and bzip2
// via stdlib, xz via the already-present github.com/ulikunitz/xz
// (internal/viewer's own Look decompression already depends on it),
// zstd via github.com/klauspost/compress/zstd, newly added for this.
var supportedCompressedExts = map[string]bool{"gz": true, "xz": true, "zst": true, "bz2": true}

// Discover lists dir's own regular files (one level, not recursive —
// this mirrors how "jL" is invoked: on whichever directory is open
// right now, the same scope the panel itself shows) through source
// (LocalFileSource for the local filesystem, or a remote-backed one
// when the active panel is connected — see FileSource's own doc
// comment) and groups them into logrotate families by familyBase.
// Groups are sorted by Base, and each group's own Files newest-
// rotation-first (see rotatedBefore).
func Discover(source FileSource, dir string) ([]FileGroup, error) {
	entries, err := source.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	groups := map[string][]CandidateFile{}
	for _, e := range entries {
		if e.IsDir || !e.IsRegular {
			continue
		}
		base := familyBase(e.Name)
		ext := compressedExt(e.Name)
		groups[base] = append(groups[base], CandidateFile{
			Path:       source.Join(dir, e.Name),
			Compressed: ext != "",
			Supported:  ext == "" || supportedCompressedExts[ext],
			Size:       e.Size,
			ModTime:    e.ModTime,
		})
	}

	var bases []string
	for b := range groups {
		bases = append(bases, b)
	}
	sort.Strings(bases)

	out := make([]FileGroup, 0, len(bases))
	for _, b := range bases {
		files := groups[b]
		sort.Slice(files, func(i, j int) bool {
			return rotatedBefore(files[i].Path, files[j].Path)
		})
		out = append(out, FileGroup{Base: b, Files: files})
	}
	return out, nil
}

// rotatedBefore orders two files of one family newest first: the bare
// file, then ".1", ".2", ... ".10" by number, then dated ones ("-20260901")
// by date, latest first.
func rotatedBefore(a, b string) bool {
	classA, stampA := rotationOrder(a)
	classB, stampB := rotationOrder(b)
	switch {
	case classA != classB:
		return classA < classB
	case stampA != stampB && classA == rotationDated:
		return stampA > stampB
	case stampA != stampB:
		// Digits without leading zeros: fewer of them is a smaller number.
		if len(stampA) != len(stampB) {
			return len(stampA) < len(stampB)
		}
		return stampA < stampB
	default:
		return a < b // same rotation, compressed and not
	}
}

const (
	rotationLive = iota
	rotationNumbered
	rotationDated
)

// rotationOrder splits p's own rotation suffix into what kind it is and
// its bare digits.
func rotationOrder(p string) (class int, stamp string) {
	name := path.Base(p)
	name = reCompressedSuffix.ReplaceAllString(name, "")
	if s := reDateSuffix.FindString(name); s != "" { // before numeric: ".20260901" is both
		return rotationDated, s[1:]
	}
	if s := reNumericSuffix.FindString(name); s != "" {
		return rotationNumbered, strings.TrimLeft(s[1:], "0")
	}
	return rotationLive, ""
}

// FilterCompressed returns files unchanged (excluded always 0) when skip
// is false — the common case, every file including a compressed rotation
// is read. When skip is true, every CandidateFile with Compressed set is
// left out of kept and counted into excluded instead, for a caller (see
// startLogAuditProgressiveLoad/readLogAuditGroup, internal/ui/logaudit.go)
// that wants to honor a user's own "skip compressed files" scope choice
// without reading or decompressing them at all — a real win over reading
// then discarding, since decompression is exactly the expensive part a
// large rotated family's own .gz/.xz/.zst/.bz2 files pay for. The current,
// unrotated file (files[0] in whatever a FileGroup's own Files already
// is) is never affected either way: Discover never marks it Compressed.
func FilterCompressed(files []CandidateFile, skip bool) (kept []CandidateFile, excluded int) {
	if !skip {
		return files, 0
	}
	kept = make([]CandidateFile, 0, len(files))
	for _, f := range files {
		if f.Compressed {
			excluded++
			continue
		}
		kept = append(kept, f)
	}
	return kept, excluded
}

// Open returns a decompressing reader for f, read through source (the
// same one Discover built f from — see FileSource's own doc comment on
// why that's the caller's responsibility, not something CandidateFile
// itself remembers) — the raw stream unchanged for an uncompressed
// CandidateFile, or the right decoder wrapped around it for a
// compressed extension (see supportedCompressedExts). Callers must
// check f.Supported first; Open itself still refuses an unsupported
// compression (an unrecognized extension sneaking in some other way)
// rather than silently handing back raw compressed bytes.
func Open(source FileSource, f CandidateFile) (io.ReadCloser, error) {
	raw, err := source.Open(f.Path)
	if err != nil {
		return nil, err
	}
	if !f.Compressed {
		return raw, nil
	}

	switch compressedExt(path.Base(f.Path)) {
	case "gz":
		gz, err := gzip.NewReader(raw)
		if err != nil {
			_ = raw.Close()
			return nil, err
		}
		return &closingReader{Reader: gz, closer: gz, raw: raw}, nil
	case "xz":
		xr, err := xz.NewReader(raw)
		if err != nil {
			_ = raw.Close()
			return nil, err
		}
		// xz.Reader owns no resource of its own beyond raw —
		// pure Go decompression, nothing to release but that.
		return &closingReader{Reader: xr, raw: raw}, nil
	case "zst":
		zr, err := zstd.NewReader(raw)
		if err != nil {
			_ = raw.Close()
			return nil, err
		}
		return &closingReader{Reader: zr, closer: zstdCloser{zr}, raw: raw}, nil
	case "bz2":
		// bzip2.NewReader returns a plain io.Reader — like xz, the Go
		// standard library only ever implements bzip2 decoding, never
		// encoding, and needs no Close of its own beyond raw.
		return &closingReader{Reader: bzip2.NewReader(raw), raw: raw}, nil
	default:
		_ = raw.Close()
		return nil, fmt.Errorf("%s: unsupported compression", f.Path)
	}
}

// closingReader pairs a decompressing io.Reader with the underlying
// file it reads from, closing both — closer is the decoder's own
// Close (gzip.Reader, zstdCloser), left nil for a decoder that has
// none (xz.Reader, bzip2's own Reader), the same "only close what
// actually owns a resource" reasoning gzipReadCloser used to need its
// own dedicated type for.
type closingReader struct {
	io.Reader
	closer io.Closer
	raw    io.Closer // the un-decompressed stream Open got from FileSource.Open — an *os.File locally, an SFTP file remotely
}

func (c *closingReader) Close() error {
	var closerErr error
	if c.closer != nil {
		closerErr = c.closer.Close()
	}
	rawErr := c.raw.Close()
	if closerErr != nil {
		return closerErr
	}
	return rawErr
}

// zstdCloser adapts *zstd.Decoder's own Close (which returns nothing)
// to io.Closer, so closingReader can treat it the same as gzip.Reader.
type zstdCloser struct{ zr *zstd.Decoder }

func (z zstdCloser) Close() error {
	z.zr.Close()
	return nil
}
