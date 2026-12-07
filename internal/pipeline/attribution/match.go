package attribution

import (
	"cmp"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
)

// Matching tolerances.
const (
	// ExactSlack is how far apart a disk change and an agent's report of
	// the same file can be and still be the same change. The report is
	// written just after the file, and file times can be coarse.
	ExactSlack = 3 * time.Second
	// BashSlack extends a Bash call past its result, for writes the OS
	// flushed or timestamped just after the command returned.
	BashSlack = 2 * time.Second
)

// Change is one file that changed on disk, as a git scan saw it.
//
// When it happened is known only as a range. A file's modification time
// pins it down (Earliest == Latest); a deleted file has none, so the range
// is the time between two scans. A zero Earliest means "any time before
// Latest", as for a file already deleted when the dashboard started.
type Change struct {
	Worktree string // the checkout the file is in
	Path     string // absolute and cleaned
	Earliest time.Time
	Latest   time.Time
	Added    int // lines added since the previous scan
	Removed  int // lines removed since the previous scan
}

// Result is who Match thinks made a change.
type Result struct {
	Confidence Confidence
	Agent      collector.AgentKey // zero for UserOther
}

// Match decides who made c, using only activity in c's worktree:
//
//  1. An agent reported a change to the same path within ExactSlack of
//     c's range: Exact, for that agent. The agent's own report already
//     counts the lines.
//  2. Otherwise, a Bash call was running at some point in c's range (its
//     end extended by BashSlack): Probable, for the agent whose call
//     started last, as the most recent command is the likeliest cause.
//  3. Otherwise: UserOther.
//
// Several exact reports match: the one nearest c's range wins, then the
// latest.
func Match(c Change, x *Index) Result {
	a, ok := x.worktrees[c.Worktree]
	if !ok {
		return Result{Confidence: UserOther}
	}
	if e, ok := nearestExact(c, a.exact); ok {
		return Result{Confidence: Exact, Agent: e.Agent}
	}
	if w, ok := latestBash(c, a.bash); ok {
		return Result{Confidence: Probable, Agent: w.Agent}
	}
	return Result{Confidence: UserOther}
}

// nearestExact returns the report of c.Path nearest c's range, within
// ExactSlack.
func nearestExact(c Change, exact []ExactChange) (ExactChange, bool) {
	var (
		best  ExactChange
		bestD time.Duration
		found bool
	)
	for _, e := range exact {
		if e.Path != c.Path {
			continue
		}
		d := distance(e.Time, c.Earliest, c.Latest)
		if d > ExactSlack {
			continue
		}
		if !found || d < bestD || d == bestD && e.Time.After(best.Time) {
			best, bestD, found = e, d, true
		}
	}
	return best, found
}

// latestBash returns the Bash call overlapping c's range that started
// last. Ties go to the smaller agent key, so the result doesn't depend on
// the order calls were read.
func latestBash(c Change, bash []BashWindow) (BashWindow, bool) {
	var (
		best  BashWindow
		found bool
	)
	for _, w := range bash {
		if !overlaps(w, c.Earliest, c.Latest) {
			continue
		}
		if !found || w.Start.After(best.Start) ||
			w.Start.Equal(best.Start) && compareKeys(w.Agent, best.Agent) < 0 {
			best, found = w, true
		}
	}
	return best, found
}

// overlaps reports whether call w, extended by BashSlack, was running at
// some time in [from, to]. A zero from has no lower bound; a running call
// has no end.
func overlaps(w BashWindow, from, to time.Time) bool {
	if w.Start.After(to) {
		return false // started after the change
	}
	if w.Running() || from.IsZero() {
		return true
	}
	return !w.End.Add(BashSlack).Before(from)
}

// distance is how far t is from [from, to]: zero inside it. A zero from
// has no lower bound.
func distance(t, from, to time.Time) time.Duration {
	switch {
	case t.After(to):
		return t.Sub(to)
	case !from.IsZero() && t.Before(from):
		return from.Sub(t)
	}
	return 0
}

// compareKeys orders agent keys by session, then subagent.
func compareKeys(a, b collector.AgentKey) int {
	return cmp.Or(cmp.Compare(a.SessionID, b.SessionID), cmp.Compare(a.SubagentID, b.SubagentID))
}
