package ui

import (
	"cmp"
	"fmt"
	"image/color"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/imakelaa/agent-dash/internal/pipeline/attribution"
	"github.com/imakelaa/agent-dash/internal/store"
)

// columnGap is the space between table columns.
const columnGap = "  "

// The ACT column shows tool calls per minute over the last five minutes.
const (
	actWindow  = 5 * time.Minute
	actBuckets = 5
)

// tint draws line w cells wide on background bg, keeping the line's own
// colours, such as a cyan "✓ done" or green and red line counts. Every
// style reset inside the line would also clear the background and leave a
// gap in the band, so each one is followed by the background again.
func tint(line string, w int, bg color.Color) string {
	on := ansi.Style{}.BackgroundColor(bg).String()
	line = strings.ReplaceAll(line, ansi.ResetStyle, ansi.ResetStyle+on)
	line = strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+on) // the long form of a reset
	return on + fit(line, w) + ansi.ResetStyle
}

// longToolCall is how long a tool call runs before the table shows its
// elapsed time.
const longToolCall = 5 * time.Second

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
	// cmp orders two agent rows by this column, in its most useful
	// direction: busiest, newest or most urgent first, else A to Z.
	cmp func(m Model, a, b row) int
}

// allColumns are the table's columns, left to right.
var allColumns = []column{
	{title: "AGENT", min: 6, max: 14, render: Model.agentCell, cmp: byAgent},
	{title: "WORKTREE", min: 8, max: 16, shrink: true, drop: 30, render: Model.worktreeCell, cmp: Model.byWorktree},
	{title: "TASK", min: 12, shrink: true, render: Model.taskCell, cmp: byTask},
	{title: "STATUS", min: 6, max: 10, render: Model.statusCell, cmp: byStatus},
	{title: "TOOL", min: 12, max: 32, shrink: true, drop: 60, render: Model.toolCell, cmp: byTool},
	{title: "FILES", min: 5, max: 6, drop: 20, right: true, render: Model.filesCell, cmp: byFiles},
	{title: "+/−", min: 3, max: 13, drop: 55, render: Model.linesCell, cmp: byLines},
	{title: "FAIL", min: 4, max: 5, drop: 40, right: true, render: Model.failCell, cmp: byFailures},
	{title: "ACT", min: actBuckets, max: actBuckets, drop: 10, render: Model.actCell, cmp: Model.byActivity},
	{title: "LAST", min: 4, max: 5, drop: 50, right: true, render: Model.lastCell, cmp: byLast},
}

// defaultSort is the column the table is sorted by at startup: errored
// agents first, then active ones.
const defaultSort = "STATUS"

// columns returns the columns worth showing for rows, with the sort
// column's title marked ▼ (natural order) or ▲ (reversed). The worktree
// column is left out when every agent works in the same checkout.
func (m Model) columns(rs []row) []column {
	worktrees := make(map[string]bool)
	for _, r := range rs {
		if r.agent != nil {
			worktrees[r.agent.Worktree] = true
		}
	}
	cols := make([]column, 0, len(allColumns))
	for _, c := range allColumns {
		if c.title == "WORKTREE" && len(worktrees) <= 1 {
			continue
		}
		if c.title == m.sortCol {
			if m.sortRev {
				c.title += "▲"
			} else {
				c.title += "▼"
			}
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
			if rowCells != nil { // nil for group headers
				w = max(w, rowCells[i].width())
			}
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
		if r.agent == nil {
			continue // group header: spans the row, drawn below
		}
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
		if rs[i].agent == nil {
			line := groupHeader(rs[i], w)
			if rs[i].userOther && m.bandBg != nil {
				line = tint(line, w, m.bandBg)
			}
			lines = append(lines, line)
			continue
		}
		parts := make([]string, len(keep))
		for k, j := range keep {
			parts[k] = cells[i][j].fit(widths[k], cols[j].right)
		}
		line := strings.Join(parts, columnGap)
		if i == m.cursor {
			// Restyle the whole line: inner colours would break the
			// highlight's background.
			line = selectedStyle.Render(fit(ansi.Strip(line), w))
		} else if rs[i].agent.IsUserOther() && m.bandBg != nil {
			line = tint(line, w, m.bandBg)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// groupHeader draws the line that leads a task group, w cells wide.
func groupHeader(r row, w int) string {
	task := r.group
	if task == "" {
		task = "(no task)"
	}
	agents := "agents"
	if r.count == 1 {
		agents = "agent"
	}
	marker := ""
	if r.userOther {
		marker = markerStyle.Render(rowMarker)
	}
	return fit(marker+groupStyle.Render("▸ "+task)+dimStyle.Render(fmt.Sprintf(" · %d %s", r.count, agents)), w)
}

// none is the placeholder for an empty cell.
var none = cell{text: dimStyle.Render("—")}

func (m Model) agentCell(r row) cell {
	if r.agent.IsUserOther() {
		return cell{text: markerStyle.Render(rowMarker) + shortID(r.agent)}
	}
	marker := statusStyles[r.status].Render(rowMarker)
	if _, ok := r.agent.Parent(); ok {
		return cell{text: marker + dimStyle.Render("└ ") + agentType(r.agent)}
	}
	return cell{text: marker + shortID(r.agent)}
}

// shortIDLen is how many characters of a session ID name it on screen.
const shortIDLen = 6

// shortSession shortens a session ID for display. A user/other row is
// named by its label instead.
func shortSession(id string) string {
	if store.IsUserOtherSession(id) {
		return attribution.UserOther.String()
	}
	if len(id) > shortIDLen {
		return id[:shortIDLen]
	}
	return id
}

// shortID is the agent's session ID, shortened.
func shortID(a *store.Agent) string { return shortSession(a.ID.SessionID) }

// agentType is a subagent's type, such as "Explore".
func agentType(a *store.Agent) string {
	if a.Type == "" {
		return "agent"
	}
	return a.Type
}

// agentTag names an agent outside the table's tree: the short session ID,
// plus the type for a subagent, such as "a1f3c2 Explore".
func agentTag(a *store.Agent) string {
	if _, ok := a.Parent(); ok {
		return shortID(a) + " " + agentType(a)
	}
	return shortID(a)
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

func (m Model) statusCell(r row) cell {
	if r.status == 0 { // a user/other row
		return none
	}
	return cell{text: statusStyles[r.status].Render(statusGlyphs[r.status] + " " + r.status.String())}
}

// toolCell shows the newest running tool call and, once it has run for a
// while, how long. A done agent shows its last call, dimmed.
func (m Model) toolCell(r row) cell {
	a := r.agent
	if a.CurrentTool == "" {
		if r.status != store.Done || len(a.Tools) == 0 {
			return none
		}
		last := a.Tools[len(a.Tools)-1]
		return cell{text: dimStyle.Render(callText(last))}
	}
	c := cell{text: a.CurrentTool}
	for i := len(a.Tools) - 1; i >= 0; i-- {
		call := a.Tools[i]
		if call.Outcome != store.Pending {
			continue
		}
		c.text = callText(call)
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

// callText names a tool call and what it did, such as "Bash go test ./...".
func callText(c store.ToolCall) string {
	if c.Summary == "" {
		return c.Tool
	}
	return c.Tool + " " + c.Summary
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
	if r.agent.IsUserOther() {
		return none
	}
	n := r.agent.Failures
	if n == 0 {
		return cell{text: dimStyle.Render("0")}
	}
	return cell{text: failStyle.Render(fmt.Sprint(n))}
}

// actCell is a sparkline of the agent's recent tool calls.
func (m Model) actCell(r row) cell {
	if r.agent.IsUserOther() {
		return none // no tool calls: an empty sparkline would suggest idleness
	}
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
	store.Active:  "●",
	store.Errored: "✗",
	store.Done:    "✓",
	store.Idle:    "○",
}

// statusRank orders statuses by urgency for sorting.
var statusRank = map[store.Status]int{
	store.Errored: 0,
	store.Active:  1,
	store.Done:    2,
	store.Idle:    3,
}

// Column orderings. See column.cmp.

func byAgent(_ Model, a, b row) int {
	return cmp.Or(
		cmp.Compare(a.agent.ID.SessionID, b.agent.ID.SessionID),
		cmp.Compare(a.agent.ID.SubagentID, b.agent.ID.SubagentID))
}

func (m Model) byWorktree(a, b row) int {
	return cmp.Compare(m.worktreeLabel(a.agent.Worktree), m.worktreeLabel(b.agent.Worktree))
}

func byTask(_ Model, a, b row) int {
	return cmp.Compare(strings.ToLower(taskText(a.agent)), strings.ToLower(taskText(b.agent)))
}

func byStatus(_ Model, a, b row) int {
	return cmp.Compare(statusRank[a.status], statusRank[b.status])
}

// byTool puts agents running a tool first, by tool name.
func byTool(_ Model, a, b row) int {
	ta, tb := a.agent.CurrentTool, b.agent.CurrentTool
	return cmp.Or(cmp.Compare(boolRank(ta == ""), boolRank(tb == "")), cmp.Compare(ta, tb))
}

func byFiles(_ Model, a, b row) int {
	return cmp.Compare(len(b.agent.Files), len(a.agent.Files))
}

func byLines(_ Model, a, b row) int {
	return cmp.Compare(b.agent.Added+b.agent.Removed, a.agent.Added+a.agent.Removed)
}

func byFailures(_ Model, a, b row) int {
	return cmp.Compare(b.agent.Failures, a.agent.Failures)
}

// byActivity puts the agents with the most tool calls in the ACT window
// first.
func (m Model) byActivity(a, b row) int {
	return cmp.Compare(m.recentCalls(b.agent), m.recentCalls(a.agent))
}

func byLast(_ Model, a, b row) int {
	return b.agent.LastActive.Compare(a.agent.LastActive)
}

// recentCalls counts a's tool calls in the ACT window.
func (m Model) recentCalls(a *store.Agent) int {
	n := 0
	for _, b := range activity(a.Tools, m.now, actWindow, actBuckets) {
		n += b.calls
	}
	return n
}

// boolRank orders false before true.
func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}
