package collector

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// readAll runs one read and returns copies of the emitted lines.
func readAll(t *testing.T, tl *tailer) ([]string, readResult) {
	t.Helper()
	var lines []string
	res, err := tl.read(func(b []byte) { lines = append(lines, string(b)) })
	if err != nil {
		t.Fatal(err)
	}
	return lines, res
}

func write(t *testing.T, path, s string, flag int) {
	t.Helper()
	f, err := os.OpenFile(path, flag|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func appendFile(t *testing.T, path, s string) { write(t, path, s, os.O_APPEND) }

func tempFile(t *testing.T) string { return filepath.Join(t.TempDir(), "s.jsonl") }

func expectLines(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

func TestTailIncremental(t *testing.T) {
	path := tempFile(t)
	tl := newTailer(path)

	appendFile(t, path, "a\nb\n")
	got, _ := readAll(t, tl)
	expectLines(t, got, "a", "b")

	// Only new bytes are returned.
	appendFile(t, path, "c\n")
	got, _ = readAll(t, tl)
	expectLines(t, got, "c")

	// No change, no lines.
	got, _ = readAll(t, tl)
	expectLines(t, got)
}

func TestTailPartialLine(t *testing.T) {
	path := tempFile(t)
	tl := newTailer(path)

	// The agent is mid-write: the line has no newline yet.
	appendFile(t, path, `{"type":"us`)
	got, _ := readAll(t, tl)
	expectLines(t, got)

	appendFile(t, path, "er\"}\nnext")
	got, _ = readAll(t, tl)
	expectLines(t, got, `{"type":"user"}`)

	appendFile(t, path, "\n")
	got, _ = readAll(t, tl)
	expectLines(t, got, "next")
}

func TestTailChunkBoundaries(t *testing.T) {
	path := tempFile(t)
	tl := newTailer(path)
	tl.chunk = 3 // lines straddle chunks at every possible position

	want := []string{"one", "", "three", "x", "a-longer-line"}
	appendFile(t, path, strings.Join(want, "\n")+"\n")
	got, _ := readAll(t, tl)
	expectLines(t, got, want...)
}

func TestTailTruncated(t *testing.T) {
	path := tempFile(t)
	tl := newTailer(path)
	appendFile(t, path, "old-1\nold-2\n")
	readAll(t, tl)

	write(t, path, "new\n", os.O_TRUNC)
	got, res := readAll(t, tl)
	if !res.Reset {
		t.Error("Reset = false after truncation")
	}
	expectLines(t, got, "new")
}

func TestTailReplaced(t *testing.T) {
	path := tempFile(t)
	tl := newTailer(path)
	appendFile(t, path, "old\n")
	readAll(t, tl)

	// A different, larger file renamed over the original: the size alone
	// would not reveal it.
	repl := path + ".tmp"
	appendFile(t, repl, "new-1\nnew-2\n")
	if err := os.Rename(repl, path); err != nil {
		t.Fatal(err)
	}
	got, res := readAll(t, tl)
	if !res.Reset {
		t.Error("Reset = false after replacement")
	}
	expectLines(t, got, "new-1", "new-2")
}

func TestTailOversized(t *testing.T) {
	tests := []struct {
		name  string
		chunk int
	}{
		{"within one chunk", defaultChunk},
		{"across chunks", 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := tempFile(t)
			tl := newTailer(path)
			tl.chunk, tl.maxLine = tt.chunk, 10

			appendFile(t, path, "ok\n"+strings.Repeat("x", 25)+"\nafter\n")
			got, res := readAll(t, tl)
			expectLines(t, got, "ok", "after")
			if res.Oversized != 1 {
				t.Errorf("Oversized = %d, want 1", res.Oversized)
			}
		})
	}
}

func TestTailOversizedAcrossReads(t *testing.T) {
	path := tempFile(t)
	tl := newTailer(path)
	tl.maxLine = 10

	// The oversized line is still being written when the first read runs.
	appendFile(t, path, strings.Repeat("x", 15))
	_, res := readAll(t, tl)
	if res.Oversized != 1 {
		t.Errorf("Oversized = %d, want 1", res.Oversized)
	}
	appendFile(t, path, "yyy\nafter\n")
	got, res := readAll(t, tl)
	expectLines(t, got, "after")
	if res.Oversized != 0 {
		t.Errorf("Oversized counted twice: %d", res.Oversized)
	}
}

func TestTailMissingFile(t *testing.T) {
	tl := newTailer(tempFile(t))
	_, err := tl.read(func([]byte) {})
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want fs.ErrNotExist", err)
	}
}
