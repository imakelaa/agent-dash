// Package gitscan finds the files that change in a git worktree, whoever
// changes them, by asking git at intervals.
//
// Polling git, rather than watching every file, keeps the cost flat on
// large repositories: a recursive file watch needs a descriptor per file
// on macOS and runs into watch limits on Linux. The interval adapts to
// agent activity, so an idle project costs one "git status" a minute.
//
// Diff shows one file's changes against HEAD, on demand, for files that
// have no diff recorded in a transcript.
//
// Git is run with GIT_OPTIONAL_LOCKS=0, so scanning never writes to the
// repository.
package gitscan

import (
	"context"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/attribution"
)

// Poll intervals. Any activity returns the poller to Fast.
const (
	// Fast is used while agents in the worktree are working, or were
	// within the idle threshold.
	Fast = 2 * time.Second
	// Slow is used when agents are idle but something happened within
	// SlowFor.
	Slow = 10 * time.Second
	// Dormant is used once nothing has happened for SlowFor.
	Dormant = time.Minute
	// SlowFor is how long after the last activity polling stays at Slow.
	SlowFor = 30 * time.Minute
)

// Poller scans one worktree at adaptive intervals. Create it with New,
// call Run in its own goroutine, and call Notify when agents are active.
type Poller struct {
	sc        scanner
	idleAfter time.Duration
	log       *slog.Logger
	wake      chan struct{} // capacity 1: "activity, recheck the interval"

	mu   sync.Mutex
	busy bool      // an agent in the worktree is mid-turn
	last time.Time // latest agent activity or change found
}

// New returns a Poller for worktree. idleAfter is how long after the last
// activity polling stays at Fast; pass the dashboard's idle threshold.
func New(worktree string, idleAfter time.Duration, log *slog.Logger) *Poller {
	return &Poller{
		sc:        scanner{worktree: worktree, now: time.Now},
		idleAfter: idleAfter,
		log:       log,
		wake:      make(chan struct{}, 1),
		last:      time.Now(),
	}
}

// Notify records agent activity in the worktree. busy reports whether an
// agent is mid-turn, which keeps polling at Fast even while a long command
// writes nothing to its transcript. It never blocks and is safe to call
// from any goroutine.
func (p *Poller) Notify(busy bool) {
	p.mu.Lock()
	p.busy, p.last = busy, p.sc.now()
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// Run scans until ctx is cancelled, sending each non-empty set of changes
// to out. The first set is the baseline, files already changed at startup,
// and is sent even when empty, so the receiver knows the baseline is
// complete. Scans never overlap: a slow scan delays the next one.
//
// If the worktree is missing or is not a git repository, Run logs it once
// and returns. Later git errors are logged once per run of failures, and
// polling continues.
func (p *Poller) Run(ctx context.Context, out chan<- []attribution.Change) {
	wt := p.sc.worktree
	if _, err := os.Stat(wt); err != nil {
		p.log.Info("gitscan: worktree not scanned", "worktree", wt, "err", err)
		return
	}
	failing := false
	for first := true; ; first = false {
		changes, err := p.sc.scan(ctx)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil && first:
			p.log.Info("gitscan: worktree not scanned", "worktree", wt, "err", err)
			return
		case err != nil:
			if !failing {
				p.log.Warn("gitscan: scan failed", "worktree", wt, "err", err)
			}
			failing = true
		default:
			failing = false
		}
		if first || len(changes) > 0 {
			if !first {
				p.touch()
			}
			select {
			case out <- changes:
			case <-ctx.Done():
				return
			}
		}

		t := time.NewTimer(p.interval())
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-p.wake:
			// Activity: scan after Fast instead of waiting out a slower
			// interval. Wake-ups during that wait merge into it.
			t.Stop()
			p.waitFast(ctx)
		}
	}
}

// waitFast waits Fast after a wake-up. It doesn't listen for more
// wake-ups, so steady activity gives one scan per Fast, not one per
// update.
func (p *Poller) waitFast(ctx context.Context) {
	t := time.NewTimer(Fast)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// touch records a change found by a scan as activity.
func (p *Poller) touch() {
	p.mu.Lock()
	p.last = p.sc.now()
	p.mu.Unlock()
}

// interval returns how long to wait before the next scan.
func (p *Poller) interval() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return interval(p.sc.now().Sub(p.last), p.busy, p.idleAfter)
}

// interval picks the poll interval from the time since the last activity
// and whether an agent is mid-turn. Being mid-turn stops counting after
// attribution.MaxRunning, so a session that crashed mid-turn doesn't keep
// polling fast forever.
func interval(since time.Duration, busy bool, idleAfter time.Duration) time.Duration {
	switch {
	case busy && since < attribution.MaxRunning, since < idleAfter:
		return Fast
	case since < SlowFor:
		return Slow
	default:
		return Dormant
	}
}
