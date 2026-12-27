package search

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// archiveMember is one entry walkArchive reports. name is exactly as the
// archive stores it (a directory's always ends in "/"); open returns its
// content and is only valid during the visit it was passed to — a tar
// has to be read front to back.
type archiveMember struct {
	name string
	open func() (io.ReadCloser, error)
}

// walkArchive calls visit for every member of the zip or tar-family
// archive at path, in one single pass, until visit returns false.
//
// Read with the standard library rather than by handing member names to
// tar(1)/unzip(1): a member's name is untrusted input. tar took one
// starting with "-" for an option of its own — enough to run arbitrary
// commands — and unzip treats every name as a glob. Only decompressing a
// tar's outer .gz/.bz2/.xz is still left to the real tool (see
// openDecompressed), which never sees a member name.
//
// An archive that turns out to be damaged part-way has still reported
// everything before that point.
func walkArchive(ctx context.Context, path string, visit func(archiveMember) bool) error {
	kind, ok := classifyArchive(path)
	if !ok {
		return fmt.Errorf("search: %s is not a supported archive", path)
	}
	if kind == archiveZip {
		return walkZip(path, visit)
	}
	return walkTar(ctx, path, visit)
}

func walkZip(path string, visit func(archiveMember) bool) error {
	const zipMethodBzip2, zipFlagEncrypted = 12, 1

	zr, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()
	zr.RegisterDecompressor(zipMethodBzip2, func(r io.Reader) io.ReadCloser {
		return io.NopCloser(bzip2.NewReader(r))
	})
	for _, f := range zr.File {
		open := f.Open
		if f.Flags&zipFlagEncrypted != 0 {
			open = func() (io.ReadCloser, error) { return nil, errors.New("encrypted zip member") }
		}
		if !visit(archiveMember{name: f.Name, open: open}) {
			break
		}
	}
	return nil
}

func walkTar(ctx context.Context, path string, visit func(archiveMember) bool) error {
	content, stop, err := openDecompressed(ctx, path)
	if err != nil {
		return err
	}
	defer stop()

	tr := tar.NewReader(content)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue // metadata "git archive" writes, not a member
		}
		name := h.Name
		if h.Typeflag == tar.TypeDir && !strings.HasSuffix(name, "/") {
			name += "/"
		}
		open := func() (io.ReadCloser, error) { return io.NopCloser(tr), nil }
		if !visit(archiveMember{name: name, open: open}) {
			return nil
		}
	}
}

// decompressors maps a compression suffix to the external tool that
// decompresses it ("-dc" — decompress, write to stdout — verified
// identical across gzip/bzip2/xz).
var decompressors = map[string]string{
	".gz":  "gzip",
	".bz2": "bzip2",
	".xz":  "xz",
}

func decompressorFor(path string) string {
	lower := strings.ToLower(path)
	for suffix, tool := range decompressors {
		if strings.HasSuffix(lower, suffix) {
			return tool
		}
	}
	return ""
}

func isCompressed(path string) bool { return decompressorFor(path) != "" }

// openDecompressed streams path's content, decompressed if its suffix
// says it needs to be — never through a temp file, so searching a large
// archive costs neither disk space nor more than one pass. stop must
// always be called; it kills the decompressor first, so it returns right
// away even when the content wasn't read to its end.
func openDecompressed(ctx context.Context, path string) (content io.Reader, stop func(), err error) {
	tool := decompressorFor(path)
	if tool == "" {
		f, err := os.Open(path)
		if err != nil {
			return nil, nil, err
		}
		return f, func() { _ = f.Close() }, nil
	}

	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, tool, "-dc", path)
	stdout, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return stdout, func() {
		cancel()
		_ = cmd.Wait()
	}, nil
}

// isRegularFile reports whether path is — or, for a symlink, points to —
// a regular file. For names locate reports, which may be anything, or
// long gone.
func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
