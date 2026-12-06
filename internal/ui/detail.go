package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/imakelaa/agent-dash/internal/store"
)

// detailLabelWidth is the width of the field names in the detail view.
const detailLabelWidth = 12

// renderDetail draws the selected agent's details, w cells wide and h
// lines tall: who it is, where it works, what it was asked, and its
// totals.
func (m Model) renderDetail(a *store.Agent, w, h int) string {
	status := a.Status(m.now, m.opts.IdleAfter)
	valueW := max(w-detailLabelWidth-1, 1)

	var lines []string
	field := func(name, value string) {
		if value == "" {
			value = dimStyle.Render("—")
		}
		// Long values wrap onto lines indented under the first.
		for i, l := range strings.Split(lipgloss.Wrap(value, valueW, " /"), "\n") {
			label := ""
			if i == 0 {
				label = name
			}
			lines = append(lines, dimStyle.Render(fit(label, detailLabelWidth))+" "+l)
		}
	}

	field("session", a.ID.SessionID)
	if _, ok := a.Parent(); ok {
		field("subagent", a.ID.SubagentID)
		field("type", agentType(a))
	}
	field("status", statusStyles[status].Render(statusGlyphs[status]+" "+status.String()))
	if a.Error != "" {
		field("error", failStyle.Render(a.Error))
	}
	field("title", a.Title)
	field("task", strings.Join(strings.Fields(a.Task), " "))
	field("worktree", a.Worktree)
	field("branch", a.Branch)
	lines = append(lines, "")
	field("tool", callOrNone(a))
	field("tool calls", fmt.Sprintf("%d (%d failed)", a.ToolCalls, a.Failures))
	field("files", fmt.Sprintf("%d changed, %s %s", len(a.Files),
		addedStyle.Render(fmt.Sprintf("+%d", a.Added)), removedStyle.Render(fmt.Sprintf("−%d", a.Removed))))
	if !a.FirstSeen.IsZero() {
		field("started", a.FirstSeen.Local().Format("2006-01-02 15:04:05"))
	}
	if !a.LastActive.IsZero() {
		field("last active", ago(m.now.Sub(a.LastActive))+" ago")
	}
	return strings.Join(lines[:min(len(lines), h)], "\n")
}

// callOrNone names the agent's running tool call, or "" if none.
func callOrNone(a *store.Agent) string {
	for i := len(a.Tools) - 1; i >= 0; i-- {
		if a.Tools[i].Outcome == store.Pending {
			return callText(a.Tools[i])
		}
	}
	return ""
}
