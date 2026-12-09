package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/imakelaa/agent-dash/internal/store"
)

// statusOrder is the order statuses appear in the header counts.
var statusOrder = []store.Status{store.Waiting, store.Active, store.Errored, store.Done, store.Idle}

// View implements tea.Model. The dashboard takes over the whole terminal
// (the alternate screen) and gives it back on exit.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

// Band heights, in lines.
const (
	minTableH  = 4 // header + 3 rows
	minEventsH = 2
	minMidH    = 2
	maxMidH    = 6
)

// screen says which bands are shown and how tall each is. Heights count
// body lines; each band below the table also has a divider line above it.
type screen struct {
	tableH  int // table band, header included
	midH    int // collisions and timeline band; 0 when hidden
	eventsH int // events band; 0 when hidden

	collisions []collision // shown when not empty
	timeline   bool

	split int // left content width of the middle band when both show; 0 if not split
}

// layout divides the height inside the frame between the bands. The table
// gets the lines its rows need, up to 60% of the height (never under
// minTableH). The middle band gets what its content needs within its
// bounds, and events take the rest. When height runs short the middle band
// goes first, then events, leaving the table alone. The timeline needs
// width as well, so on a narrow screen collisions keep the band to
// themselves.
func (m Model) layout() screen {
	h := m.height - 2 // inside the top and bottom borders
	s := screen{tableH: h}
	if len(m.snap.Agents) == 0 || h < minTableH+1+minEventsH {
		return s
	}

	rs := m.rows()
	agentRows := 0
	for _, r := range rs {
		if r.agent != nil {
			agentRows++
		}
	}
	s.tableH = min(max(len(rs)+1, minTableH), max(minTableH, h*3/5))

	s.collisions = collisions(m.snap.Agents)
	full := m.width - frameSides
	if len(s.collisions) > 0 {
		lw := (m.width - splitSides) * 2 / 5
		if rw := m.width - splitSides - lw; rw >= minTimelineWidth {
			s.timeline, s.split = true, lw
		}
	} else {
		s.timeline = full >= minTimelineWidth
	}
	if len(s.collisions) > 0 || s.timeline {
		need := len(s.collisions)
		if s.timeline {
			need = max(need, agentRows)
		}
		s.midH = min(max(need, minMidH), maxMidH)
	}

	rest := h - s.tableH
	if rest < 1+minEventsH+1+s.midH {
		s.midH, s.collisions, s.timeline, s.split = 0, nil, false, 0
	}
	if rest < 1+minEventsH {
		s.tableH = h
		return s
	}
	s.eventsH = rest - 1
	if s.midH > 0 {
		s.eventsH -= 1 + s.midH
	}
	return s
}

// render draws the whole screen at the model's size. It draws nothing
// until the first resize reports the size, or if the terminal is too
// small for the frame.
func (m Model) render() string {
	if m.width < frameSides || m.height < 2 {
		return ""
	}
	w, full := m.width, m.width-frameSides
	if a, f := m.diffFile(); m.mode == modeDiff && f != nil {
		h := m.height - 2
		return strings.Join(append(append(
			[]string{edge("┌", "┐", m.diffTitle(a), fileCounts(f), w)},
			boxed(m.renderDiff(a, f, full, h), full, h)...),
			edge("└", "┘", footerHints(diffBindings), "", w)), "\n")
	}
	if a := m.selectedAgent(); m.mode == modeDetail && a != nil {
		h := m.height - 2
		return strings.Join(append(append(
			[]string{edge("┌", "┐", m.title()+dimStyle.Render(" › ")+agentTag(a), m.counts(), w)},
			boxed(m.renderDetail(a, full, h), full, h)...),
			edge("└", "┘", footerHints(detailBindings), "", w)), "\n")
	}
	s := m.layout()

	lines := []string{edge("┌", "┐", m.title(), m.counts(), w)}
	lines = append(lines, boxed(m.body(full, s.tableH), full, s.tableH)...)

	j := -1 // column of the middle band's inner border, if split
	if s.midH > 0 {
		switch {
		case s.split > 0:
			lw := s.split
			rw := w - splitSides - lw
			j = splitAt(lw)
			lines = append(lines, divider(w, j, "┬", collisionsTitle(len(s.collisions)), timelineTitle()))
			lines = append(lines, boxedSplit(renderCollisions(s.collisions, lw, s.midH), m.renderTimeline(rw, s.midH), lw, rw, s.midH)...)
		case len(s.collisions) > 0:
			lines = append(lines, divider(w, -1, "", collisionsTitle(len(s.collisions)), ""))
			lines = append(lines, boxed(renderCollisions(s.collisions, full, s.midH), full, s.midH)...)
		default:
			lines = append(lines, divider(w, -1, "", timelineTitle(), ""))
			lines = append(lines, boxed(m.renderTimeline(full, s.midH), full, s.midH)...)
		}
	}
	if s.eventsH > 0 {
		lines = append(lines, divider(w, j, "┴", m.eventsTitle(), ""))
		lines = append(lines, boxed(m.renderEvents(full, s.eventsH), full, s.eventsH)...)
	}
	lines = append(lines, edge("└", "┘", m.footer(), "", w))
	return strings.Join(lines, "\n")
}

// title names the dashboard and the project, such as "agent-dash · demo".
func (m Model) title() string {
	t := "agent-dash"
	if m.opts.ProjectDir != "" {
		t += " · " + filepath.Base(m.opts.ProjectDir)
	}
	return titleStyle.Render(t)
}

// counts summarizes how many agents are in each status, such as
// "2 active · 1 idle". Statuses with no agents are left out, and so are
// user/other rows, which aren't agents, and agents the table hides (see
// store.Agent.Hidden).
func (m Model) counts() string {
	n := make(map[store.Status]int)
	for i := range m.snap.Agents {
		if a := &m.snap.Agents[i]; !a.IsUserOther() && !a.Hidden() {
			n[a.Status(m.now, m.opts.IdleAfter)]++
		}
	}
	var parts []string
	for _, s := range statusOrder {
		if n[s] > 0 {
			parts = append(parts, statusStyles[s].Render(fmt.Sprintf("%d %s", n[s], s)))
		}
	}
	return strings.Join(parts, dimStyle.Render(" · "))
}

// footer fills the bottom border: the active filters first, so they are
// the last thing cut on a narrow screen, then the keys.
func (m Model) footer() string {
	var parts []string
	if m.statusFilter != 0 {
		parts = append(parts, chipStyle.Render("status:"+m.statusFilter.String()))
	}
	if m.worktreeFilter != "" {
		parts = append(parts, chipStyle.Render("worktree:"+m.worktreeFilter))
	}
	parts = append(parts, footerHints(bindings))
	return strings.Join(parts, "  ")
}

// footerHints lists the labelled keys of bs, such as "esc back  q quit".
func footerHints(bs []binding) string {
	var parts []string
	for _, b := range bs {
		if b.label != "" {
			parts = append(parts, hint(b.label, b.desc))
		}
	}
	return strings.Join(parts, "  ")
}

// hint shows one key and what it does, such as "q quit".
func hint(key, desc string) string {
	return keyStyle.Render(key) + " " + dimStyle.Render(desc)
}

// body draws the area inside the frame, w cells wide and h lines tall.
// When there is nothing to list it says why: the startup read is still
// running, no agent has been active, or the filters hide every agent.
func (m Model) body(w, h int) string {
	var msg string
	switch {
	case len(m.snap.Agents) == 0 && !m.snap.Ready:
		msg = "Reading transcripts…"
	case len(m.snap.Agents) == 0:
		msg = "Waiting for agents…"
	case len(m.rows()) == 0:
		msg = "No agents match the filters · esc clears them"
	default:
		return m.renderTable(w, h)
	}
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, dimStyle.Render(msg))
}
