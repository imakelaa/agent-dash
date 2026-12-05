package ui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/imakelaa/agent-dash/internal/store"
)

// columnGap is the space between table columns.
const columnGap = "  "

// The ACT column shows tool calls per minute over the last five minutes.
const (
	actWindow  = 5 * time.Minute
	actBuckets = 5
)

// longToolCall is how long a tool call runs before the table shows its
// elapsed time.
const longToolCall = 5 * time.Second

// row is one line of the agent table.
type row struct {
	agent  *store.Agent
	status store.Status
}

// rows returns the table rows for the current snapshot, in display order.
// The snapshot lists each session's main agent before its subagents, so
// subagents already sit under their parent.
func (m Model) rows() []row {
	rs := make([]row, len(m.snap.Agents))
	for i := range m.snap.Agents {
		a := &m.snap.Agents[i]
		rs[i] = row{agent: a, status: a.Status(m.now, m.opts.IdleAfter)}
	}
	return rs
}

// cell is the content of one table cell. tail is kept when the cell is
// truncated, so a running tool's elapsed time stays visible.
type cell struct{ text, tail string }

// width returns the cells the content needs untruncated.
func (c cell) width() int {
	if c.tail == "" {
		return ansi.StringWidth(c.text)
	}
	return ansi.StringWidth(c.text) + 1 + ansi.StringWidth(c.tail)
}

// fit renders the cell exactly w cells wide, truncating text before tail.
func (c cell) fit(w int, right bool) string {
	s := c.text
	if c.tail != "" {
		avail := w - ansi.StringWidth(c.tail) - 1
		if avail < 1 {
			return align(c.tail, w, right)
		}
		if ansi.StringWidth(s) > avail {
			s = ansi.Truncate(s, avail, "…")
		}
		s += " " + c.tail
	}
	return align(s, w, right)
}

// align truncates or pads s to exactly w cells, padding on the left when
// right is set.
func align(s string, w int, right bool) string {
	if !right {
		return fit(s, w)
	}
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return strings.Repeat(" ", w-ansi.StringWidth(s)) + s
}

// column describes one table column.
type column struct {
	title string
	// min and max bound the column's width. A max of 0 makes the column
	// flexible: it takes whatever width the others leave.
	min, max int
	// shrink lets the column be narrower than its content, down to min,
	// truncating text. Other columns show their content whole or not at
	// all: a cut status or line count would mislead.
	shrink bool
	// drop orders which columns go first as the terminal narrows: lowest
	// first. 0 means the column is never dropped.
	drop   int
	right  bool // right-align the content
	render func(m Model, r row) cell
}

// allColumns are the table's columns, left to right.
var allColumns = []column{
	{title: "AGENT", min: 6, max: 14, render: Model.agentCell},
	{title: "WORKTREE", min: 8, max: 16, shrink: true, drop: 30, render: Model.worktreeCell},
	{title: "TASK", min: 12, shrink: true, render: Model.taskCell},
	{title: "STATUS", min: 6, max: 10, render: Model.statusCell},
	{title: "TOOL", min: 12, max: 32, shrink: true, drop: 60, render: Model.toolCell},
	{title: "FILES", min: 5, max: 5, drop: 20, right: true, render: Model.filesCell},
	{title: "+/−", min: 3, max: 13, drop: 55, render: Model.linesCell},
	{title: "FAIL", min: 4, max: 5, drop: 40, right: true, render: Model.failCell},
	{title: "ACT", min: actBuckets, max: actBuckets, drop: 10, render: Model.actCell},
	{title: "LAST", min: 4, max: 5, drop: 50, right: true, render: Model.lastCell},
}

// columns returns the columns worth showing for rows. The worktree column
// is left out when every agent works in the same checkout.
func (m Model) columns(rs []row) []column {
	sameWorktree := true
	for _, r := range rs[1:] {
		if r.agent.Worktree != rs[0].agent.Worktree {
			sameWorktree = false
			break
		}
	}
	cols := make([]column, 0, len(allColumns))
	for _, c := range allColumns {
		if c.title == "WORKTREE" && sameWorktree {
			continue
		}
		cols = append(cols, c)
	}
	return cols
}

// layoutColumns picks which of cols fit in width and how wide each is.
// Each column wants the width of its widest cell or title, within its
// bounds; shrinkable columns can make do with their min. Columns are
// dropped (lowest drop first) only while even these floors don't fit.
// Spare width then goes back to shrunk columns, the flexible (task)
// column first and the rest left to right, and anything left over widens
// the flexible column. It returns the kept column indexes and their
// widths.
func layoutColumns(cols []column, cells [][]cell, width int) (keep, widths []int) {
	want := make([]int, len(cols))
	for i, c := range cols {
		w := ansi.StringWidth(c.title)
		for _, rowCells := range cells {
			w = max(w, rowCells[i].width())
		}
		want[i] = max(w, c.min)
		if c.max > 0 {
			want[i] = min(want[i], c.max)
		}
	}

	floor := make([]int, len(cols))
	for i, c := range cols {
		floor[i] = want[i]
		if c.shrink {
			floor[i] = c.min
		}
	}

	kept := make([]bool, len(cols))
	for i := range kept {
		kept[i] = true
	}
	minTotal := func() int {
		sum, n := 0, 0
		for i, k := range kept {
			if k {
				sum += floor[i]
				n++
			}
		}
		return sum + len(columnGap)*max(n-1, 0)
	}
	for minTotal() > width {
		victim := -1
		for i, c := range cols {
			if kept[i] && c.drop > 0 && (victim < 0 || c.drop < cols[victim].drop) {
				victim = i
			}
		}
		if victim < 0 {
			break // only essential columns left; lines get truncated
		}
		kept[victim] = false
	}

	for i, k := range kept {
		if k {
			keep = append(keep, i)
			widths = append(widths, floor[i])
		}
	}
	spare := max(width-minTotal(), 0)
	grow := func(k int) {
		g := min(max(want[keep[k]]-widths[k], 0), spare)
		widths[k] += g
		spare -= g
	}
	flex := -1
	for k, i := range keep {
		if cols[i].max == 0 {
			flex = k
			grow(k)
		}
	}
	for k := range keep {
		if k != flex {
			grow(k)
		}
	}
	if flex >= 0 {
		widths[flex] += spare
	}
	return keep, widths
}

// renderTable draws the agent table w cells wide and h lines tall: a
// header line, then the rows from the scroll offset that fit.
func (m Model) renderTable(w, h int) string {
	rs := m.rows()
	cols := m.columns(rs)
	cells := make([][]cell, len(rs))
	for i, r := range rs {
		cells[i] = make([]cell, len(cols))
		for j, c := range cols {
			cells[i][j] = c.render(m, r)
		}
	}
	keep, widths := layoutColumns(cols, cells, w)

	lines := make([]string, 0, h)
	header := make([]string, len(keep))
	for k, i := range keep {
		header[k] = align(cols[i].title, widths[k], cols[i].right)
	}
	lines = append(lines, headerStyle.Render(strings.Join(header, columnGap)))

	end := min(len(rs), m.offset+h-1)
	for i := m.offset; i < end; i++ {
		parts := make([]string, len(keep))
		for k, j := range keep {
			parts[k] = cells[i][j].fit(widths[k], cols[j].right)
		}
		line := strings.Join(parts, columnGap)
		if i == m.cursor {
			// Restyle the whole line: inner colours would break the
			// highlight's background.
			line = selectedStyle.Render(fit(ansi.Strip(line), w))
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// none is the placeholder for an empty cell.
var none = cell{text: dimStyle.Render("—")}

func (m Model) agentCell(r row) cell {
	a := r.agent
	if _, ok := a.Parent(); ok {
		typ := a.Type
		if typ == "" {
			typ = "agent"
		}
		return cell{text: dimStyle.Render("└ ") + typ}
	}
	id := a.ID.SessionID
	if len(id) > 6 {
		id = id[:6]
	}
	return cell{text: id}
}

// worktreeLabel names a checkout: "main" for the project's main worktree,
// else the worktree folder's name, or "" if unknown.
func (m Model) worktreeLabel(path string) string {
	switch {
	case path == "":
		return ""
	case m.opts.ProjectDir != "" && filepath.Clean(path) == filepath.Clean(m.opts.ProjectDir):
		return "main"
	}
	return filepath.Base(path)
}

func (m Model) worktreeCell(r row) cell {
	if l := m.worktreeLabel(r.agent.Worktree); l != "" {
		return cell{text: l}
	}
	return none
}

func (m Model) taskCell(r row) cell {
	if t := taskText(r.agent); t != "" {
		return cell{text: t}
	}
	return none
}

// taskText is the agent's task as the table shows it: the session title,
// else the task, on one line.
func taskText(a *store.Agent) string {
	t := a.Title
	if t == "" {
		t = a.Task
	}
	return strings.Join(strings.Fields(t), " ")
}

func (m Model) statusCell(r row) cell {
	return cell{text: statusStyles[r.status].Render(statusGlyphs[r.status] + " " + r.status.String())}
}

// toolCell shows the newest running tool call and, once it has run for a
// while, how long.
func (m Model) toolCell(r row) cell {
	a := r.agent
	if a.CurrentTool == "" {
		return none
	}
	c := cell{text: a.CurrentTool}
	for i := len(a.Tools) - 1; i >= 0; i-- {
		call := a.Tools[i]
		if call.Outcome != store.Pending {
			continue
		}
		if call.Summary != "" {
			c.text += " " + call.Summary
		}
		if d := m.now.Sub(call.Start); !call.Start.IsZero() && d >= longToolCall {
			c.tail = ago(d)
		}
		break
	}
	if r.status != store.Active {
		c.text, c.tail = dimStyle.Render(c.text), dimStyle.Render(c.tail)
	}
	return c
}

func (m Model) filesCell(r row) cell {
	if len(r.agent.Files) == 0 {
		return none
	}
	return cell{text: fmt.Sprint(len(r.agent.Files))}
}

func (m Model) linesCell(r row) cell {
	a := r.agent
	if a.Added == 0 && a.Removed == 0 {
		return none
	}
	return cell{text: addedStyle.Render(fmt.Sprintf("+%d", a.Added)) + " " + removedStyle.Render(fmt.Sprintf("−%d", a.Removed))}
}

func (m Model) failCell(r row) cell {
	n := r.agent.Failures
	if n == 0 {
		return cell{text: dimStyle.Render("0")}
	}
	return cell{text: failStyle.Render(fmt.Sprint(n))}
}

// actCell is a sparkline of the agent's recent tool calls.
func (m Model) actCell(r row) cell {
	return cell{text: spark(activity(r.agent.Tools, m.now, actWindow, actBuckets))}
}

func (m Model) lastCell(r row) cell {
	if r.agent.LastActive.IsZero() {
		return none
	}
	return cell{text: ago(m.now.Sub(r.agent.LastActive))}
}

// statusGlyphs mark each status at a glance.
var statusGlyphs = map[store.Status]string{
	store.Active:   "●",
	store.Errored:  "✗",
	store.Idle:     "○",
	store.Finished: "✓",
}
