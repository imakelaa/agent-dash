package ui

import (
	"cmp"
	"slices"
	"strings"

	"github.com/imakelaa/agent-dash/internal/store"
)

// row is one line of the agent table.
type row struct {
	agent  *store.Agent
	status store.Status
}

// rows returns the table's lines for the current snapshot, ordered by the
// sort column with each subagent under its main agent.
func (m Model) rows() []row {
	rs := make([]row, len(m.snap.Agents))
	for i := range m.snap.Agents {
		a := &m.snap.Agents[i]
		rs[i] = row{agent: a, status: a.Status(m.now, m.opts.IdleAfter)}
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

	return nest(rs)
}

// nest moves each subagent to just after its main agent, keeping the
// sorted order among main agents and among one session's subagents.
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
