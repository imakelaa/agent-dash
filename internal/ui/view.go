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
var statusOrder = []store.Status{store.Active, store.Errored, store.Idle, store.Finished}

// hint is one key shown in the footer.
type hint struct{ key, desc string }

// footerHints are the keys listed in the bottom border.
var footerHints = []hint{{"j/k", "move"}, {"q", "quit"}}

// View implements tea.Model. The dashboard takes over the whole terminal
// (the alternate screen) and gives it back on exit.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

// render draws the whole screen at the model's size. It draws nothing
// until the first resize reports the size, or if the terminal is too
// small for the frame.
func (m Model) render() string {
	if m.width < 4 || m.height < 2 {
		return ""
	}
	body := m.body(m.width-4, m.height-2)
	return panel(m.title(), m.counts(), m.hints(), body, m.width, m.height)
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
// "2 active · 1 idle". Statuses with no agents are left out.
func (m Model) counts() string {
	n := make(map[store.Status]int)
	for i := range m.snap.Agents {
		n[m.snap.Agents[i].Status(m.now, m.opts.IdleAfter)]++
	}
	var parts []string
	for _, s := range statusOrder {
		if n[s] > 0 {
			parts = append(parts, statusStyles[s].Render(fmt.Sprintf("%d %s", n[s], s)))
		}
	}
	return strings.Join(parts, dimStyle.Render(" · "))
}

// hints lists the footer keys, such as "q quit".
func (m Model) hints() string {
	parts := make([]string, len(footerHints))
	for i, h := range footerHints {
		parts[i] = keyStyle.Render(h.key) + " " + dimStyle.Render(h.desc)
	}
	return strings.Join(parts, "  ")
}

// body draws the area inside the frame, w cells wide and h lines tall.
// With no agents it explains why: the startup read is still running, or
// it is done and no agent has been active.
func (m Model) body(w, h int) string {
	if len(m.snap.Agents) == 0 {
		msg := "Waiting for agents…"
		if !m.snap.Ready {
			msg = "Reading transcripts…"
		}
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, dimStyle.Render(msg))
	}
	return m.renderTable(w, h)
}
