package fswatch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// timeout is generous: CI machines can be slow to deliver events.
const timeout = 5 * time.Second

// newWatcher returns a Watcher on a fresh temp directory.
func newWatcher(t *testing.T) (*Watcher, string) {
	t.Helper()
	w, err := New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	dir := t.TempDir()
	if err := w.Add(dir); err != nil {
		t.Fatal(err)
	}
	return w, dir
}

// waitFor drains batches, merging them, until path has every kind in want.
// One action can be split across batches, so a single Drain is not enough.
func waitFor(t *testing.T, w *Watcher, path string, want Op) map[string]Op {
	t.Helper()
	seen := make(map[string]Op)
	deadline := time.After(timeout)
	for !seen[path].Has(want) {
		select {
		case <-w.Ready():
			for p, op := range w.Drain().Changes {
				seen[p] |= op
			}
		case <-deadline:
			t.Fatalf("%s: got %v, want %v (all: %v)", path, seen[path], want, seen)
		}
	}
	return seen
}

func appendTo(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func TestCreateWriteRemove(t *testing.T) {
	w, dir := newWatcher(t)
	path := filepath.Join(dir, "a.jsonl")

	appendTo(t, path, "{}\n")
	waitFor(t, w, path, Create)

	appendTo(t, path, "{}\n")
	waitFor(t, w, path, Write)

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	waitFor(t, w, path, Remove)
}

func TestBurstCoalesces(t *testing.T) {
	w, dir := newWatcher(t)
	path := filepath.Join(dir, "a.jsonl")
	appendTo(t, path, "")
	waitFor(t, w, path, Create)

	// Nothing drains while the burst happens, so it must collapse into one
	// pending entry rather than 50.
	for range 50 {
		appendTo(t, path, "{}\n")
	}
	seen := waitFor(t, w, path, Write)
	if len(seen) != 1 {
		t.Errorf("got %d paths, want 1: %v", len(seen), seen)
	}
}

func TestNewSubdirectory(t *testing.T) {
	w, dir := newWatcher(t)
	sub := filepath.Join(dir, "subagents")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	waitFor(t, w, sub, Create)

	// Watches are not recursive: the caller adds the new directory.
	if err := w.Add(sub); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(sub, "agent-1.jsonl")
	appendTo(t, child, "{}\n")
	waitFor(t, w, child, Create)
}

func TestRemoveStopsEvents(t *testing.T) {
	w, dir := newWatcher(t)
	if err := w.Remove(dir); err != nil {
		t.Fatal(err)
	}
	appendTo(t, filepath.Join(dir, "a.jsonl"), "{}\n")

	// A negative check needs a wait; keep it short.
	select {
	case <-w.Ready():
		if b := w.Drain(); len(b.Changes) > 0 {
			t.Errorf("got changes after Remove: %v", b.Changes)
		}
	case <-time.After(200 * time.Millisecond):
	}
}

func TestRemoveUnwatchedIsNoop(t *testing.T) {
	w, _ := newWatcher(t)
	if err := w.Remove(filepath.Join(t.TempDir(), "never-added")); err != nil {
		t.Errorf("Remove of unwatched path: %v", err)
	}
}

func TestDrainEmpty(t *testing.T) {
	w, _ := newWatcher(t)
	b := w.Drain()
	if len(b.Changes) != 0 || b.Overflow || len(b.Errs) != 0 {
		t.Errorf("Drain on idle watcher = %+v, want empty", b)
	}
}

func TestCloseTwice(t *testing.T) {
	w, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
}

func TestOpString(t *testing.T) {
	tests := []struct {
		op   Op
		want string
	}{
		{0, "None"},
		{Create, "Create"},
		{Create | Write, "Create|Write"},
		{Write | Remove, "Write|Remove"},
	}
	for _, tt := range tests {
		if got := tt.op.String(); got != tt.want {
			t.Errorf("Op(%d).String() = %q, want %q", tt.op, got, tt.want)
		}
	}
}
