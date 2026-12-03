package collector

import (
	"bytes"
	"errors"
	"io"
	"os"
)

// Defaults for tailer limits. Tests use smaller values to reach edge cases.
const (
	// defaultChunk is how much is read per ReadAt. Reading a large file in
	// chunks keeps memory flat during the startup backfill.
	defaultChunk = 1 << 20 // 1 MiB
	// defaultMaxLine bounds one transcript line. Tool results that embed
	// file contents can reach several MB; a line beyond this is skipped
	// rather than buffered without limit.
	defaultMaxLine = 32 << 20 // 32 MiB
)

// tailer reads one append-only file incrementally. It remembers how far it
// has read and holds an incomplete last line until the rest arrives. It is
// not safe for concurrent use; the collector owns all tailers from one
// goroutine.
type tailer struct {
	path    string
	chunk   int
	maxLine int

	offset     int64       // bytes consumed so far
	info       os.FileInfo // identity of the file at offset; nil before the first read
	partial    []byte      // start of a line whose newline has not arrived
	discarding bool        // inside an oversized line: drop bytes until newline
}

// readResult reports what a read found besides the lines themselves.
type readResult struct {
	// Reset is set when the file shrank or was replaced, so reading
	// restarted from the beginning. Anything derived from earlier lines
	// may be stale.
	Reset bool
	// Oversized counts lines skipped for exceeding maxLine.
	Oversized int
}

// newTailer returns a tailer for path that starts at the beginning.
func newTailer(path string) *tailer {
	return &tailer{path: path, chunk: defaultChunk, maxLine: defaultMaxLine}
}

// read calls emit for every complete line appended since the previous read,
// without the trailing newline. The slice passed to emit is only valid
// during the call. An incomplete last line is kept for the next read.
//
// The file is opened per call rather than held open: a project can have
// hundreds of transcripts, and an open handle would stop the file from
// being deleted on some systems. A missing file returns an error matching
// fs.ErrNotExist.
func (t *tailer) read(emit func(line []byte)) (readResult, error) {
	var res readResult
	f, err := os.Open(t.path)
	if err != nil {
		return res, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return res, err
	}

	// Transcripts only grow. A smaller size means truncation; a different
	// file at the same path means it was replaced. Either way, start over.
	if t.info != nil && (fi.Size() < t.offset || !os.SameFile(t.info, fi)) {
		t.offset, t.partial, t.discarding = 0, nil, false
		res.Reset = true
	}
	t.info = fi

	// Read up to the size seen at Stat. Bytes written after that are
	// picked up by the next read, which the next change event triggers.
	end := fi.Size()
	buf := make([]byte, min(int64(t.chunk), max(end-t.offset, 0)))
	for t.offset < end {
		n := min(int64(len(buf)), end-t.offset)
		m, err := f.ReadAt(buf[:n], t.offset)
		t.offset += int64(m)
		t.split(buf[:m], emit, &res)
		if errors.Is(err, io.EOF) {
			break // shrank since Stat; the next read sees it
		}
		if err != nil {
			return res, err
		}
	}
	return res, nil
}

// split emits each complete line in data and keeps the trailing remainder.
func (t *tailer) split(data []byte, emit func([]byte), res *readResult) {
	for len(data) > 0 {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			t.keep(data, res)
			return
		}
		line := data[:i]
		data = data[i+1:]

		switch {
		case t.discarding:
			t.discarding = false // the oversized line ends here
		case len(t.partial)+len(line) > t.maxLine:
			t.partial = nil
			res.Oversized++
		case len(t.partial) > 0:
			emit(append(t.partial, line...))
			t.partial = nil // drop the buffer: a long line should not pin memory
		default:
			emit(line)
		}
	}
}

// keep buffers the start of an incomplete line, or starts discarding if it
// has already grown past maxLine.
func (t *tailer) keep(data []byte, res *readResult) {
	if t.discarding {
		return
	}
	if len(t.partial)+len(data) > t.maxLine {
		t.partial = nil
		t.discarding = true
		res.Oversized++
		return
	}
	t.partial = append(t.partial, data...)
}
