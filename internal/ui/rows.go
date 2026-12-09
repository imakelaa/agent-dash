package ui

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/imakelaa/agent-dash/internal/store"
)

// row is one line of the agent table: an agent and its status, or a
// divider that opens a section of older sessions.
type row struct {
	agent  *store.Agent // nil for a divider
	status store.Status

	divider string // divider: the section's label, such as "4h+ ago"
}

// section is a band of the table holding sessions last active at least
// age ago.
type section struct {
	age   time.Duration
	label string
}

// sections are the bands after the first, oldest last. Sessions active
// more recently than the first of them sit at the top, under no divider.
var sections = []section{
	{4 * time.Hour, "4h+ ago"},
	{12 * time.Hour, "12h+ ago"},
	{24 * time.Hour, "1d+ ago"},
}

// rows returns the table's lines for the current snapshot: the agents that
// pass the filters, ordered by the sort column with each subagent under
// its main agent, and split into sections by when each session was last
// active.
func (m Model) rows() []row {
	var rs []row
	for i := range m.snap.Agents {
		a := &m.snap.Agents[i]
		r := row{agent: a}
		if !a.IsUserOther() { // not an agent: it has no status
			r.status = a.Status(m.now, m.opts.IdleAfter)
		}
		if m.keep(r) {
			rs = append(rs, r)
		}
	}

	byCol := m.sortColumn().cmp
	slices.SortStableFunc(rs, func(x, y row) int {
		c := byCol(m, x, y)
		if m.sortRev {
			c = -c
		}
		// Ties: most recently active first, then a fixed order so rows
		// never swap places between frames.
		return cmp.Or(c,
			y.agent.LastActive.Compare(x.agent.LastActive),
			cmp.Compare(x.agent.ID.SessionID, y.agent.ID.SessionID),
			cmp.Compare(x.agent.ID.SubagentID, y.agent.ID.SubagentID))
	})
	// user/other rows always come first, whatever the sort, so changes
	// no agent made are easy to find.
	slices.SortStableFunc(rs, func(x, y row) int {
		return boolOrder(y.agent.IsUserOther(), x.agent.IsUserOther())
	})

	return m.divide(nest(rs))
}

// divide moves sorted, nested rows into sections by their session's last
// activity, keeping their order within a section, and opens each older
// section with a divider. A session goes by its most recent agent, so
// subagents stay under their main agent. user/other rows stay on top,
// outside any section.
func (m Model) divide(rs []row) []row {
	last := make(map[string]time.Time) // session → its latest activity
	for _, r := range rs {
		if s := r.agent.ID.SessionID; r.agent.LastActive.After(last[s]) {
			last[s] = r.agent.LastActive
		}
	}
	band := func(r row) int {
		if r.agent.IsUserOther() {
			return -1
		}
		return m.sectionOf(last[r.agent.ID.SessionID])
	}
	slices.SortStableFunc(rs, func(x, y row) int { return cmp.Compare(band(x), band(y)) })

	out := make([]row, 0, len(rs)+len(sections))
	prev := -1
	for _, r := range rs {
		if b := band(r); b > prev {
			if b > 0 {
				out = append(out, row{divider: sections[b-1].label})
			}
			prev = b
		}
		out = append(out, r)
	}
	return out
}

// sectionOf returns the section for a session last active at t: 0 for
// the top, i+1 for sections[i]. A session with no timed activity yet
// counts as recent.
func (m Model) sectionOf(t time.Time) int {
	if t.IsZero() {
		return 0
	}
	age := m.now.Sub(t)
	b := 0
	for i, s := range sections {
		if age >= s.age {
			b = i + 1
		}
	}
	return b
}

// boolOrder orders false before true.
func boolOrder(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// keep reports whether r passes the status and worktree filters. A
// user/other row has no status, so a status filter hides it. A session
// holding only /clear is always hidden: it has nothing to show.
func (m Model) keep(r row) bool {
	switch {
	case r.agent.Hidden():
		return false
	case m.statusFilter != 0 && r.status != m.statusFilter:
		return false
	case m.worktreeFilter != "" && m.worktreeLabel(r.agent.Worktree) != m.worktreeFilter:
		return false
	}
	return true
}

// nest moves each subagent to just after its main agent, keeping the
// sorted order among main agents and among one session's subagents. A
// subagent whose main agent was filtered out stays where it sorted.
func nest(rs []row) []row {
	hasMain := make(map[string]bool)
	for _, r := range rs {
		if r.agent.ID.SubagentID == "" {
			hasMain[r.agent.ID.SessionID] = true
		}
	}
	children := make(map[string][]row)
	var heads []row
	for _, r := range rs {
		if s := r.agent.ID.SessionID; r.agent.ID.SubagentID != "" && hasMain[s] {
			children[s] = append(children[s], r)
			continue
		}
		heads = append(heads, r)
	}
	out := make([]row, 0, len(rs))
	for _, h := range heads {
		out = append(out, h)
		if h.agent.ID.SubagentID == "" {
			out = append(out, children[h.agent.ID.SessionID]...)
		}
	}
	return out
}

// sortColumn returns the column the table is sorted by.
func (m Model) sortColumn() column {
	for _, c := range allColumns {
		if c.title == m.sortCol {
			return c
		}
	}
	return allColumns[0]
}

// cycleSort moves the sort to the next column (delta 1) or the previous
// one (delta -1), wrapping around, and restores its natural direction.
func (m Model) cycleSort(delta int) Model {
	i := slices.IndexFunc(allColumns, func(c column) bool { return c.title == m.sortCol })
	i = (max(i, 0) + delta + len(allColumns)) % len(allColumns)
	m.sortCol, m.sortRev = allColumns[i].title, false
	return m
}

// statusCycle is the order f steps through; 0 shows every status.
var statusCycle = []store.Status{0, store.Waiting, store.Active, store.Errored, store.Done, store.Idle}

// cycleStatus shows only the next status in statusCycle.
func (m Model) cycleStatus() Model {
	i := slices.Index(statusCycle, m.statusFilter)
	m.statusFilter = statusCycle[(i+1)%len(statusCycle)]
	return m
}

// cycleWorktree shows only the next worktree, in name order, then all
// worktrees again.
func (m Model) cycleWorktree() Model {
	var names []string
	for i := range m.snap.Agents {
		if l := m.worktreeLabel(m.snap.Agents[i].Worktree); l != "" {
			names = append(names, l)
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	i := slices.Index(names, m.worktreeFilter) // -1 when showing all
	if i+1 < len(names) {
		m.worktreeFilter = names[i+1]
	} else {
		m.worktreeFilter = ""
	}
	return m
}

// taskText is the agent's task as the table shows it: the session title,
// else the task, on one line. Sorting uses it too, so it matches what is
// on screen.
func taskText(a *store.Agent) string {
	t := a.Title
	if t == "" {
		t = a.Task
	}
	return strings.Join(strings.Fields(t), " ")
}
