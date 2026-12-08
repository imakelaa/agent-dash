// Package ui implements the Bubble Tea terminal interface for agent-dash.
//
// The model reads finished snapshots from a SnapshotSource and never sees
// raw events. Everything shown is derived from the latest snapshot and the
// model's clock, which advances on a timer so idle status and "last
// active" times stay current without new events.
package ui

import (
	"image/color"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
	"github.com/imakelaa/agent-dash/internal/store"
)

// Options configures the dashboard.
type Options struct {
	// ProjectDir is the monitored project's main worktree. The header
	// shows its name, and the table labels agents working in it "main".
	ProjectDir string
	// IdleAfter is how long an agent can be silent before it shows as
	// idle.
	IdleAfter time.Duration
}

// mode says which screen the model shows.
type mode uint8

const (
	modeList   mode = iota // the agent table and panels
	modeDetail             // the selected agent's details
	modeDiff               // the diff of one of the selected agent's files
)

// Model is the root Bubble Tea model for the dashboard.
type Model struct {
	src  SnapshotSource
	opts Options

	snap *store.Snapshot
	// now is the model's clock. View reads it instead of calling
	// time.Now, so rendering is deterministic for a given model.
	now time.Time

	width, height int // terminal size; zero until the first resize
	mode          mode

	// The selection follows an agent, not a line, so it stays put when
	// rows reorder. cursor is the selected agent's row index; offset is
	// the first row shown when the table scrolls.
	selected collector.AgentKey
	cursor   int
	offset   int

	detailOffset int // first line shown in the detail view
	// detailFile is the path of the file under the detail view's cursor;
	// "" or a path no longer listed selects the first file.
	detailFile string

	diffOffset int     // first line shown in the diff screen
	gitDiff    gitDiff // on-disk diff, for a file with no recorded edits

	sortCol string // title of the column rows are sorted by
	sortRev bool   // reverse the column's natural order

	eventsSelected bool // limit the events panel to the selected agent

	// Filters. Zero values show everything.
	statusFilter   store.Status
	worktreeFilter string // a worktree label, as the table shows it

	// bandBg tints the user/other row. It is derived from the terminal's
	// own background once the terminal reports it; nil until then (or if
	// it never does), and the row is then drawn untinted.
	bandBg color.Color
}

// New returns a dashboard model that shows snapshots from src.
func New(src SnapshotSource, opts Options) Model {
	return Model{
		src:     src,
		opts:    opts,
		snap:    src.Load(),
		now:     time.Now(),
		sortCol: defaultSort,
	}
}

// Init implements tea.Model. It starts waiting for snapshots, starts
// the clock and asks the terminal for its background colour.
func (m Model) Init() tea.Cmd {
	return tea.Batch(waitForUpdate(m.src), tick(), tea.RequestBackgroundColor)
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case snapshotMsg:
		// Advance the clock too, so the new events are not drawn as
		// newer than now until the next tick.
		m.snap, m.now = msg.snap, time.Now()
		return m.sync(), waitForUpdate(m.src)

	case tickMsg:
		m.now = time.Time(msg)
		return m.sync(), tick()

	case tea.BackgroundColorMsg:
		m.bandBg = bandColor(msg)
		return m, nil

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m.sync(), nil

	case gitDiffMsg:
		if msg.path == m.gitDiff.path {
			m.gitDiff = gitDiff{path: msg.path, done: true, text: msg.text, err: msg.err}
		}
		return m, nil

	case tea.KeyPressMsg:
		switch m.mode {
		case modeDetail:
			return m.detailKey(msg)
		case modeDiff:
			return m.diffKey(msg)
		}
		return m.listKey(msg)
	}
	return m, nil
}

// listKey handles a key press in the agent list.
func (m Model) listKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch actionFor(bindings, msg.String()) {
	case actQuit:
		return m, tea.Quit
	case actOpen:
		if m.selectedAgent() != nil {
			m.mode, m.detailOffset, m.detailFile = modeDetail, 0, ""
		}
	case actDown:
		m = m.move(1)
	case actUp:
		m = m.move(-1)
	case actSortPrev:
		m = m.cycleSort(-1)
	case actSortNext:
		m = m.cycleSort(1)
	case actReverse:
		m.sortRev = !m.sortRev
	case actStatus:
		m = m.cycleStatus()
	case actWorktree:
		m = m.cycleWorktree()
	case actEvents:
		m.eventsSelected = !m.eventsSelected
	case actClear:
		m.statusFilter, m.worktreeFilter = 0, ""
	}
	return m.sync(), nil
}

// detailKey handles a key press in the detail view. Leaving it keeps the
// list's cursor, sort and filters as they were.
func (m Model) detailKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch actionFor(detailBindings, msg.String()) {
	case actQuit:
		return m, tea.Quit
	case actBack:
		m.mode = modeList
	case actOpen:
		return m.openDiff()
	case actDown:
		m = m.moveFile(1)
	case actUp:
		m = m.moveFile(-1)
	}
	return m, nil
}

// moveFile moves the detail view's file cursor by delta files and
// scrolls just enough to keep it on screen. Moving up from the first
// file scrolls back to the top, so the fields above the list can be
// read. An agent with no files has no cursor: the view scrolls instead.
func (m Model) moveFile(delta int) Model {
	a := m.selectedAgent()
	if a == nil {
		return m
	}
	lines, filesAt := m.detailLines(a, m.width-frameSides)
	h := m.height - 2
	paths := sortedFiles(a)
	if len(paths) == 0 {
		m.detailOffset = clampOffset(m.detailOffset+delta, len(lines), h)
		return m
	}
	i := fileIndex(paths, m.detailFile)
	if delta < 0 && i == 0 {
		m.detailFile, m.detailOffset = paths[0], 0
		return m
	}
	i = max(0, min(i+delta, len(paths)-1))
	m.detailFile = paths[i]
	line := filesAt + i
	m.detailOffset = clampOffset(min(max(m.detailOffset, line-h+1), line), len(lines), h)
	return m
}

// move shifts the selection by delta agents, skipping dividers and
// stopping at either end.
func (m Model) move(delta int) Model {
	rs := m.rows()
	for i := m.cursor + delta; i >= 0 && i < len(rs); i += delta {
		if rs[i].agent != nil {
			m.cursor, m.selected = i, rs[i].agent.ID
			break
		}
	}
	return m.sync()
}

// sync puts the cursor back on the selected agent after the rows or the
// screen size changed, and scrolls just enough to keep it in view. If the
// selected agent is gone, the selection moves to whatever row now holds
// its place.
func (m Model) sync() Model {
	// The detail view needs its agent; if it is gone (its transcript was
	// reset, say), fall back to the list.
	if m.mode != modeList && m.selectedAgent() == nil {
		m.mode = modeList
	}
	// Likewise the diff screen needs its file.
	if _, f := m.diffFile(); m.mode == modeDiff && f == nil {
		m.mode = modeDetail
	}
	rs := m.rows()
	if len(rs) == 0 {
		m.cursor, m.offset = 0, 0
		return m
	}
	m.cursor = min(m.cursor, len(rs)-1)
	found := false
	for i, r := range rs {
		if r.agent != nil && r.agent.ID == m.selected {
			m.cursor, found = i, true
			break
		}
	}
	if !found {
		m.cursor = nearestAgent(rs, m.cursor)
	}
	m.selected = rs[m.cursor].agent.ID

	visible := max(m.tableRows(), 1)
	if top := m.cursor; top < m.offset {
		// Show the divider that opens the cursor's section too.
		if top > 0 && rs[top-1].agent == nil {
			top--
		}
		m.offset = top
	}
	if m.cursor >= m.offset+visible {
		m.offset = m.cursor - visible + 1
	}
	m.offset = min(m.offset, max(len(rs)-visible, 0))
	return m
}

// nearestAgent returns the index of the agent row at or after i, else the
// closest one before it. rs must hold at least one agent row, which it
// does whenever it is not empty: a divider always opens a section with
// agents in it.
func nearestAgent(rs []row, i int) int {
	for j := i; j < len(rs); j++ {
		if rs[j].agent != nil {
			return j
		}
	}
	for j := i - 1; j >= 0; j-- {
		if rs[j].agent != nil {
			return j
		}
	}
	return i
}

// tableRows is how many rows fit in the table band, below its header.
func (m Model) tableRows() int { return m.layout().tableH - 1 }

// selectedAgent returns the agent under the cursor, or nil if there is
// none.
func (m Model) selectedAgent() *store.Agent {
	for i := range m.snap.Agents {
		if m.snap.Agents[i].ID == m.selected {
			return &m.snap.Agents[i]
		}
	}
	return nil
}
