package attribution

import (
	"slices"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
)

// Retention limits for the Index.
const (
	// Keep is how long finished activity stays in the Index after the
	// latest event. Disk changes are matched within seconds, so this only
	// needs to cover slow git scans and late transcript lines.
	Keep = 10 * time.Minute
	// MaxRunning is how long a Bash call can stay open before it is
	// dropped. A session that crashed mid-call never reports a result, and
	// its call would otherwise claim every later change in the worktree.
	MaxRunning = time.Hour
)

// BashWindow is the time one Bash call was running.
type BashWindow struct {
	Agent  collector.AgentKey
	ToolID string
	Start  time.Time
	End    time.Time // zero while the call is still running
}

// Running reports whether the call has not ended yet.
func (w BashWindow) Running() bool { return w.End.IsZero() }

// ExactChange is a file change an agent reported itself.
type ExactChange struct {
	Agent collector.AgentKey
	Path  string // absolute and cleaned
	Time  time.Time
}

// callKey identifies one tool call.
type callKey struct {
	agent collector.AgentKey
	id    string
}

// activity is what agents did in one worktree.
type activity struct {
	bash  []BashWindow
	exact []ExactChange
}

// Index holds recent agent activity per worktree, for matching disk
// changes. The zero value is not usable; call NewIndex. It is not safe for
// concurrent use: the goroutine that owns the store's State owns it.
type Index struct {
	worktrees map[string]*activity
	running   map[callKey]string // Bash calls still open → their worktree
}

// NewIndex returns an empty Index.
func NewIndex() *Index {
	return &Index{
		worktrees: make(map[string]*activity),
		running:   make(map[callKey]string),
	}
}

// at returns the activity for worktree, creating it if needed.
func (x *Index) at(worktree string) *activity {
	a, ok := x.worktrees[worktree]
	if !ok {
		a = &activity{}
		x.worktrees[worktree] = a
	}
	return a
}

// StartBash records that agent started Bash call id in worktree. Calls
// with no worktree or no time can't be matched and are ignored.
func (x *Index) StartBash(worktree string, agent collector.AgentKey, id string, start time.Time) {
	if worktree == "" || start.IsZero() {
		return
	}
	k := callKey{agent, id}
	if _, ok := x.running[k]; ok {
		return // seen already: a transcript line read twice
	}
	a := x.at(worktree)
	a.bash = append(a.bash, BashWindow{Agent: agent, ToolID: id, Start: start})
	x.running[k] = worktree
}

// EndBash records that agent's call id ended. Calls that are not Bash, or
// not running, are ignored, so it can be called for every tool result.
func (x *Index) EndBash(agent collector.AgentKey, id string, end time.Time) {
	k := callKey{agent, id}
	wt, ok := x.running[k]
	if !ok {
		return
	}
	delete(x.running, k)
	a := x.worktrees[wt]
	for i, w := range slices.Backward(a.bash) {
		if w.Agent == agent && w.ToolID == id && w.Running() {
			a.bash[i].End = end
			return
		}
	}
}

// EndRunning ends every Bash call agent still has running, at end. Call it
// when the agent's turn ends: calls without a result by then never get
// one.
func (x *Index) EndRunning(agent collector.AgentKey, end time.Time) {
	for k := range x.running {
		if k.agent == agent {
			x.EndBash(agent, k.id, end)
		}
	}
}

// AddExact records a change agent reported to path, which must be
// absolute and cleaned. Changes with no worktree or no time are ignored.
func (x *Index) AddExact(worktree string, agent collector.AgentKey, path string, t time.Time) {
	if worktree == "" || t.IsZero() {
		return
	}
	a := x.at(worktree)
	a.exact = append(a.exact, ExactChange{Agent: agent, Path: path, Time: t})
}

// RemoveAgent forgets everything agent did, for when its transcript is
// read again from the start.
func (x *Index) RemoveAgent(agent collector.AgentKey) {
	for k := range x.running {
		if k.agent == agent {
			delete(x.running, k)
		}
	}
	for _, a := range x.worktrees {
		a.bash = slices.DeleteFunc(a.bash, func(w BashWindow) bool { return w.Agent == agent })
		a.exact = slices.DeleteFunc(a.exact, func(c ExactChange) bool { return c.Agent == agent })
	}
}

// Prune drops activity too old to matter at now: changes and finished
// calls older than Keep, and calls running for longer than MaxRunning.
func (x *Index) Prune(now time.Time) {
	cutoff, stale := now.Add(-Keep), now.Add(-MaxRunning)
	for wt, a := range x.worktrees {
		a.exact = slices.DeleteFunc(a.exact, func(c ExactChange) bool { return c.Time.Before(cutoff) })
		a.bash = slices.DeleteFunc(a.bash, func(w BashWindow) bool {
			if w.Running() {
				if w.Start.Before(stale) {
					delete(x.running, callKey{w.Agent, w.ToolID})
					return true
				}
				return false
			}
			return w.End.Before(cutoff)
		})
		if len(a.exact) == 0 && len(a.bash) == 0 {
			delete(x.worktrees, wt)
		}
	}
}

// Bash returns a copy of the Bash calls recorded for worktree.
func (x *Index) Bash(worktree string) []BashWindow {
	if a, ok := x.worktrees[worktree]; ok {
		return slices.Clone(a.bash)
	}
	return nil
}

// Exact returns a copy of the reported changes recorded for worktree.
func (x *Index) Exact(worktree string) []ExactChange {
	if a, ok := x.worktrees[worktree]; ok {
		return slices.Clone(a.exact)
	}
	return nil
}
