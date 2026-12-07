package ui

import (
	"cmp"
	"slices"
	"strings"

	"github.com/imakelaa/agent-dash/internal/store"
)

// row is one line of the agent table: an agent, or a group header when
// grouping by task.
type row struct {
	agent  *store.Agent // nil for a group header
	status store.Status

	group     string // group header: the shared task
	count     int    // group header: agents in the group
	userOther bool   // group header: every member is the user/other row
}

// rows returns the table's lines for the current snapshot: the agents that
// pass the filters, ordered by the sort column with each subagent under
// its main agent, and split into task groups when grouping is on.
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

	if m.grouped {
		return m.groupByTask(rs)
	}
	return nest(rs)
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
	case r.agent.OnlyCleared():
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

// groupByTask splits sorted rows into groups that share a task, each led
// by a header row. Subagents join their main agent's group, since their
// own task is only a step of it. Groups appear in the order of their
// best-sorted agent.
func (m Model) groupByTask(rs []row) []row {
	mainTask := make(map[string]string) // session → its main agent's task
	for i := range m.snap.Agents {
		if a := &m.snap.Agents[i]; a.ID.SubagentID == "" {
			mainTask[a.ID.SessionID] = taskText(a)
		}
	}
	var order []string
	members := make(map[string][]row)
	for _, r := range rs {
		k, ok := mainTask[r.agent.ID.SessionID]
		if !ok {
			k = taskText(r.agent)
		}
		if _, seen := members[k]; !seen {
			order = append(order, k)
		}
		members[k] = append(members[k], r)
	}
	out := make([]row, 0, len(rs)+len(order))
	for _, k := range order {
		ms := members[k]
		out = append(out, row{group: k, count: len(ms), userOther: allUserOther(ms)})
		out = append(out, nest(ms)...)
	}
	return out
}

// allUserOther reports whether every row in rs is the user/other row, so
// a group header can be tinted like the rows it leads.
func allUserOther(rs []row) bool {
	for _, r := range rs {
		if !r.agent.IsUserOther() {
			return false
		}
	}
	return len(rs) > 0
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
var statusCycle = []store.Status{0, store.Active, store.Errored, store.Done, store.Idle}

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
// else the task, on one line. Grouping and sorting use it too, so they
// match what is on screen.
func taskText(a *store.Agent) string {
	t := a.Title
	if t == "" {
		t = a.Task
	}
	return strings.Join(strings.Fields(t), " ")
}
