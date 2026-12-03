// Package fswatch reports which paths changed on disk, coalesced so a
// burst of writes to one file becomes a single entry.
//
// It is a thin layer over fsnotify with no knowledge of agents or projects.
// Callers decide what to watch (watches are not recursive) and what a
// change means. Raw events are merged into a pending set; Ready signals
// that the set is non-empty and Drain takes it. A slow consumer therefore
// sees fewer, larger batches rather than a growing backlog.
package fswatch

import (
	"errors"
	"strings"
	"sync"

	"github.com/fsnotify/fsnotify"
)

// Op is a set of change kinds seen for a path since the last Drain.
type Op uint8

// Change kinds. Chmod-only events are dropped: they never change content.
const (
	// Create means the path appeared.
	Create Op = 1 << iota
	// Write means the file's content changed.
	Write
	// Remove means the path was deleted or renamed away.
	Remove
)

// Has reports whether o includes every kind in x.
func (o Op) Has(x Op) bool { return o&x == x }

// String returns the kinds in o joined by "|", such as "Create|Write".
func (o Op) String() string {
	var parts []string
	for _, k := range []struct {
		op   Op
		name string
	}{{Create, "Create"}, {Write, "Write"}, {Remove, "Remove"}} {
		if o.Has(k.op) {
			parts = append(parts, k.name)
		}
	}
	if len(parts) == 0 {
		return "None"
	}
	return strings.Join(parts, "|")
}

// maxErrs bounds the errors kept between drains, so a consumer that stops
// draining cannot make the watcher grow without limit.
const maxErrs = 8

// Batch is everything that happened since the previous Drain.
type Batch struct {
	// Changes maps each changed path to the kinds of change seen.
	Changes map[string]Op
	// Overflow is set when the OS dropped events. Changes is then
	// incomplete and the caller should rescan what it watches.
	Overflow bool
	// Errs holds other watcher errors, at most maxErrs of them.
	Errs []error
}

// Watcher collects filesystem changes for the paths added to it.
type Watcher struct {
	fs    *fsnotify.Watcher
	ready chan struct{} // capacity 1: "pending is non-empty"
	done  chan struct{} // closed when the event loop exits

	mu       sync.Mutex
	pending  map[string]Op
	overflow bool
	errs     []error
}

// New creates a Watcher and starts its event loop. Call Close when done.
func New() (*Watcher, error) {
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	w := &Watcher{
		fs:      fw,
		ready:   make(chan struct{}, 1),
		done:    make(chan struct{}),
		pending: make(map[string]Op),
	}
	go w.loop()
	return w, nil
}

// Add starts watching path: a directory (changes to its direct children)
// or a single file. Watches are not recursive.
func (w *Watcher) Add(path string) error { return w.fs.Add(path) }

// Remove stops watching path. Removing a path that is not watched, for
// example one the OS already dropped because it was deleted, is not an
// error.
func (w *Watcher) Remove(path string) error {
	err := w.fs.Remove(path)
	if errors.Is(err, fsnotify.ErrNonExistentWatch) {
		return nil
	}
	return err
}

// Ready receives a value when changes are waiting to be drained. One
// signal may cover many changes, so call Drain once per receive.
func (w *Watcher) Ready() <-chan struct{} { return w.ready }

// Drain returns the pending changes and clears them. It returns an empty
// Batch if nothing is pending.
func (w *Watcher) Drain() Batch {
	w.mu.Lock()
	defer w.mu.Unlock()
	b := Batch{Changes: w.pending, Overflow: w.overflow, Errs: w.errs}
	w.pending = make(map[string]Op)
	w.overflow = false
	w.errs = nil
	return b
}

// Close stops the watcher and waits for its event loop to exit. It is safe
// to call more than once.
func (w *Watcher) Close() error {
	err := w.fs.Close()
	<-w.done
	return err
}

// loop moves raw fsnotify events into the pending set until the fsnotify
// channels close.
func (w *Watcher) loop() {
	defer close(w.done)
	for {
		select {
		case ev, ok := <-w.fs.Events:
			if !ok {
				return
			}
			if op := convert(ev.Op); op != 0 {
				w.record(func() { w.pending[ev.Name] |= op })
			}
		case err, ok := <-w.fs.Errors:
			if !ok {
				return
			}
			w.record(func() {
				if errors.Is(err, fsnotify.ErrEventOverflow) {
					w.overflow = true
				} else if len(w.errs) < maxErrs {
					w.errs = append(w.errs, err)
				}
			})
		}
	}
}

// record applies update under the lock, then signals Ready without
// blocking: if a signal is already queued, the consumer has yet to drain
// and will see this update too.
func (w *Watcher) record(update func()) {
	w.mu.Lock()
	update()
	w.mu.Unlock()
	select {
	case w.ready <- struct{}{}:
	default:
	}
}

// convert maps fsnotify's op bits to Op. Rename is reported for the old
// name, so it counts as Remove; the new name arrives as a Create.
func convert(op fsnotify.Op) Op {
	var o Op
	if op.Has(fsnotify.Create) {
		o |= Create
	}
	if op.Has(fsnotify.Write) {
		o |= Write
	}
	if op.Has(fsnotify.Remove) || op.Has(fsnotify.Rename) {
		o |= Remove
	}
	return o
}
