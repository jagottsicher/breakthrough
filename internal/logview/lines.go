package logview

import (
	"bufio"
	"errors"
	"io"
	"strings"
)

// maxLineLen is how much of one log line is kept. Longer ones (a dumped
// request body, a core dump written to a log) are shortened rather than
// treated as an error: one absurd line used to make its whole file
// unreadable.
const maxLineLen = 1 << 20

// forEachLine calls fn for every line of r, without its line ending and
// shortened to maxLen bytes, until fn returns false. Always reads to a
// line's real end, so r is never left with a half-consumed line.
func forEachLine(r io.Reader, maxLen int, fn func(line string) bool) error {
	br := bufio.NewReaderSize(r, 64<<10)
	var line []byte
	started := false
	for {
		chunk, err := br.ReadSlice('\n')
		if len(chunk) > 0 {
			started = true
		}
		if room := maxLen - len(line); room > 0 {
			line = append(line, chunk[:min(room, len(chunk))]...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if started {
			text := strings.TrimSuffix(string(line), "\n")
			if !fn(strings.TrimSuffix(text, "\r")) {
				return nil
			}
		}
		if err != nil {
			return nil
		}
		line, started = line[:0], false
	}
}
