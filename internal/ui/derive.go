package ui

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/imakelaa/agent-dash/internal/store"
)

// bucket counts the tool calls that started in one slice of time.
type bucket struct {
	calls int
	fails int // calls that failed
}

// activity splits the window ending at now into n equal buckets and counts
// the tool calls that started in each, oldest bucket first. tools must be
// in start order, as store.Agent keeps them. Calls that start after now
// (clock skew) count in the newest bucket.
func activity(tools []store.ToolCall, now time.Time, window time.Duration, n int) []bucket {
	bs := make([]bucket, n)
	start := now.Add(-window)
	size := window / time.Duration(n)
	for i := len(tools) - 1; i >= 0; i-- {
		c := tools[i]
		if c.Start.IsZero() {
			continue
		}
		if c.Start.Before(start) {
			break // the rest are older still
		}
		b := min(int(c.Start.Sub(start)/size), n-1)
		bs[b].calls++
		if c.Outcome == store.Failed {
			bs[b].fails++
		}
	}
	return bs
}

// collision is a file changed by more than one session.
type collision struct {
	path   string   // relative to the worktree when possible
	agents []string // short IDs of the sessions that changed it
}

// collisions finds files changed by agents from more than one session,
// most sessions first. A session's subagents count as the session: they
// work for the same human turn. Paths in different worktrees are
// different files, so only same-checkout edits collide.
func collisions(agents []store.Agent) []collision {
	sessions := make(map[string]map[string]bool) // path → session IDs
	shown := make(map[string]string)             // path → display path
	for i := range agents {
		a := &agents[i]
		for path := range a.Files {
			if sessions[path] == nil {
				sessions[path] = make(map[string]bool)
				shown[path] = relTo(a.Worktree, path)
			}
			sessions[path][a.ID.SessionID] = true
		}
	}
	var out []collision
	for path, ss := range sessions {
		if len(ss) < 2 {
			continue
		}
		c := collision{path: shown[path]}
		for s := range ss {
			c.agents = append(c.agents, shortSession(s))
		}
		slices.Sort(c.agents)
		out = append(out, c)
	}
	slices.SortFunc(out, func(x, y collision) int {
		return cmp.Or(cmp.Compare(len(y.agents), len(x.agents)), cmp.Compare(x.path, y.path))
	})
	return out
}

// relTo returns path relative to dir, or path itself if it is not inside
// dir.
func relTo(dir, path string) string {
	if dir == "" {
		return path
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	return rel
}

// event is one tool call, with the agent that made it.
type event struct {
	agent *store.Agent
	call  store.ToolCall
}

// recentEvents returns up to n of the newest tool calls, newest first:
// from the selected agent when the events panel is limited to it, else
// from every agent the table shows.
func (m Model) recentEvents(n int) []event {
	var agents []*store.Agent
	if a := m.selectedAgent(); m.eventsSelected && a != nil {
		agents = []*store.Agent{a}
	} else {
		for _, r := range m.rows() {
			if r.agent != nil {
				agents = append(agents, r.agent)
			}
		}
	}
	var evs []event
	for _, a := range agents {
		// Tools is in start order: only the last n can be among the n
		// newest overall.
		for _, c := range a.Tools[max(len(a.Tools)-n, 0):] {
			if !c.Start.IsZero() {
				evs = append(evs, event{agent: a, call: c})
			}
		}
	}
	slices.SortFunc(evs, func(x, y event) int { return y.call.Start.Compare(x.call.Start) })
	return evs[:min(n, len(evs))]
}
