// Package pipeline turns coding agent activity on disk into snapshots for
// the dashboard. It finds the project's transcript directories (package
// resolver), watches and tails them (packages fswatch and collector),
// parses new transcript lines (package transcript) and folds the results
// into the live state (package store), which it publishes for the UI.
//
// It also watches each worktree for files changed on disk (package
// gitscan) and labels every change with who made it (package
// attribution).
//
// Imports point one way: pipeline uses its sub-packages and store, never
// the reverse.
package pipeline

import (
	"context"
	"sync"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/attribution"
	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
	"github.com/imakelaa/agent-dash/internal/store"
)

// maxBatch caps how many queued updates are applied before a snapshot is
// published, so a steady stream cannot hold back the UI indefinitely.
const maxBatch = 64

// Grace is how long a disk change waits before it is matched. The agent's
// transcript line describing a change is often written after the file,
// and matching too early would label the agent's own edit user/other.
const Grace = 5 * time.Second

// Scanner reports the files that change on disk in one worktree.
// *gitscan.Poller implements it.
type Scanner interface {
	// Run sends changes to out until ctx is cancelled. Its first send is
	// the baseline, files already changed at startup, even if empty. It
	// may return early, for example in a folder that isn't a repository.
	Run(ctx context.Context, out chan<- []attribution.Change)
	// Notify tells the scanner agents in the worktree are active, and
	// whether one is mid-turn. It must not block.
	Notify(busy bool)
}

// Options configures Reduce.
type Options struct {
	// NewScanner returns a Scanner for a worktree; Reduce starts one per
	// worktree its agents work in. Nil turns attribution off.
	NewScanner func(worktree string) Scanner
	// Trace, if set, is called with each attribution decision, from the
	// goroutine running Reduce.
	Trace func(attribution.Change, attribution.Result)
}

// Reduce applies updates to a new store.State and publishes snapshots to
// p. It returns when updates is closed, after publishing the final state,
// and stops its scanners first. The goroutine that calls Reduce owns the
// State.
//
// The startup read is applied without publishing, then published once
// when it is done. After that, updates already queued are applied
// together (up to maxBatch) and published once.
//
// Disk changes are matched once the startup read is done: changes already
// there at startup straight away, later ones after Grace.
func Reduce(ctx context.Context, updates <-chan collector.Update, p *store.Publisher, opts Options) {
	r := newReducer(ctx, p.Publish, opts, Grace)
	r.run(updates)
}

// scanMsg is what a scanner goroutine sends the reducer.
type scanMsg struct {
	worktree string
	changes  []attribution.Change
	baseline bool // the scanner's first send
	done     bool // the scanner stopped
}

// pending is a disk change waiting to be matched.
type pending struct {
	c        attribution.Change
	due      time.Time
	baseline bool
}

// reducer is the state of one Reduce call. Only its goroutine touches it,
// apart from scans, which scanner goroutines send on.
type reducer struct {
	ctx     context.Context
	cancel  context.CancelFunc
	s       *store.State
	publish func(*store.Snapshot)
	opts    Options
	grace   time.Duration
	now     func() time.Time

	scanners map[string]Scanner
	awaiting map[string]bool // worktrees whose baseline hasn't arrived
	touched  map[string]bool // worktrees with live updates since the last Notify
	pending  []pending
	scans    chan scanMsg
	wg       sync.WaitGroup // scanner goroutines

	dirty   bool // applied since the last publish
	pruning bool // State.StartPruning was called
}

func newReducer(ctx context.Context, publish func(*store.Snapshot), opts Options, grace time.Duration) *reducer {
	ctx, cancel := context.WithCancel(ctx)
	return &reducer{
		ctx:      ctx,
		cancel:   cancel,
		s:        store.NewState(),
		publish:  publish,
		opts:     opts,
		grace:    grace,
		now:      time.Now,
		scanners: make(map[string]Scanner),
		awaiting: make(map[string]bool),
		touched:  make(map[string]bool),
		scans:    make(chan scanMsg),
	}
}

// run is the reducer loop. It returns when updates is closed.
func (r *reducer) run(updates <-chan collector.Update) {
	defer r.stop()
	for {
		open := true
		select {
		case u, ok := <-updates:
			if !ok {
				r.flush()
				return
			}
			r.apply(u)
			if !r.s.Ready() {
				continue // still in the startup read
			}
			open = r.drain(updates)
		case m := <-r.scans:
			r.receive(m)
		case <-r.timer():
		}
		r.matchDue()
		r.notify()
		if r.s.Ready() {
			r.flush()
		}
		if !open {
			return
		}
	}
}

// stop cancels the scanners and waits for their goroutines.
func (r *reducer) stop() {
	r.cancel()
	r.wg.Wait()
}

// flush publishes the state if it changed since the last publish.
func (r *reducer) flush() {
	if r.dirty {
		r.publish(r.s.Snapshot())
		r.dirty = false
	}
}

// apply folds one update into the state and starts a scanner for a new
// worktree.
func (r *reducer) apply(u collector.Update) {
	r.s.Apply(u)
	r.dirty = true
	wt := u.Source.Worktree
	if wt == "" || u.BackfillDone {
		return
	}
	r.startScanner(wt)
	if !u.Backfill {
		r.touched[wt] = true
	}
}

// drain applies up to maxBatch updates that are already queued, without
// waiting for more. It reports false if updates was closed.
func (r *reducer) drain(updates <-chan collector.Update) bool {
	for range maxBatch {
		select {
		case u, ok := <-updates:
			if !ok {
				return false
			}
			r.apply(u)
		default:
			return true
		}
	}
	return true
}

// startScanner starts watching worktree, once.
func (r *reducer) startScanner(wt string) {
	if r.opts.NewScanner == nil {
		return
	}
	if _, ok := r.scanners[wt]; ok {
		return
	}
	sc := r.opts.NewScanner(wt)
	r.scanners[wt] = sc
	r.awaiting[wt] = true

	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		out := make(chan []attribution.Change)
		go func() {
			sc.Run(r.ctx, out)
			close(out)
		}()
		first := true
		for cs := range out {
			r.send(scanMsg{worktree: wt, changes: cs, baseline: first})
			first = false
		}
		r.send(scanMsg{worktree: wt, done: true})
	}()
}

// send hands m to the reducer, or gives up once it is stopping.
func (r *reducer) send(m scanMsg) {
	select {
	case r.scans <- m:
	case <-r.ctx.Done():
	}
}

// receive queues a scanner's changes for matching. Live changes wait
// Grace for their transcript lines; the baseline waits only for the
// startup read.
func (r *reducer) receive(m scanMsg) {
	if m.done || m.baseline {
		delete(r.awaiting, m.worktree)
	}
	due := r.now().Add(r.grace)
	if m.baseline {
		due = time.Time{}
	}
	for _, c := range m.changes {
		r.pending = append(r.pending, pending{c: c, due: due, baseline: m.baseline})
	}
}

// timer fires when the earliest pending change is due, or never.
func (r *reducer) timer() <-chan time.Time {
	if !r.s.Ready() || len(r.pending) == 0 {
		return nil
	}
	next := r.pending[0].due
	for _, p := range r.pending[1:] {
		if p.due.Before(next) {
			next = p.due
		}
	}
	return time.After(max(next.Sub(r.now()), 0))
}

// matchDue matches the changes whose wait is over, once the startup read
// is done. When no baseline is left to match, the activity index may
// start dropping old entries.
func (r *reducer) matchDue() {
	if !r.s.Ready() {
		return
	}
	now := r.now()
	baselineLeft := false
	keep := r.pending[:0]
	for _, p := range r.pending {
		if p.due.After(now) {
			keep = append(keep, p)
			baselineLeft = baselineLeft || p.baseline
			continue
		}
		res := attribution.Match(p.c, r.s.Activity())
		r.s.Attribute(p.c, res)
		r.dirty = true
		if r.opts.Trace != nil {
			r.opts.Trace(p.c, res)
		}
	}
	clear(r.pending[len(keep):])
	r.pending = keep

	if !r.pruning && !baselineLeft && len(r.awaiting) == 0 {
		r.s.StartPruning()
		r.pruning = true
	}
}

// notify tells each worktree's scanner about live activity since the last
// call.
func (r *reducer) notify() {
	now := r.now()
	for wt := range r.touched {
		if sc, ok := r.scanners[wt]; ok {
			sc.Notify(r.s.Busy(wt, now))
		}
	}
	clear(r.touched)
}
