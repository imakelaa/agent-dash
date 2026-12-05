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
	return panel(m.title(), m.counts(), m.footer(), body, m.width, m.height)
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
	for _, b := range bindings {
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
