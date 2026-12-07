package ui

import (
	"fmt"
	"strings"
	"time"
)

// timelineWindow is how far back the timeline panel reaches.
const timelineWindow = 10 * time.Minute

// timelineTagWidth is the width of the agent label on each timeline row.
const timelineTagWidth = 9

// minTimelineWidth is the narrowest the timeline panel is worth showing:
// its labels plus 20 time buckets.
const minTimelineWidth = timelineTagWidth + 1 + 20

// collisionsTitle labels the collisions panel.
func collisionsTitle(n int) string {
	return warnStyle.Render(fmt.Sprintf("⚠ collisions (%d)", n))
}

// timelineTitle labels the timeline panel.
func timelineTitle() string {
	return fmt.Sprintf("timeline (%s)", ago(timelineWindow))
}

// eventsTitle labels the events panel, naming the agent it is limited to.
func (m Model) eventsTitle() string {
	if a := m.selectedAgent(); m.eventsSelected && a != nil {
		return "events · " + agentTag(a)
	}
	return "events"
}

// renderCollisions lists files changed by more than one session, w cells
// wide and at most h lines; a last line counts any that did not fit.
func renderCollisions(cs []collision, w, h int) string {
	lines := make([]string, 0, h)
	for i, c := range cs {
		if len(lines) == h-1 && i < len(cs)-1 {
			lines = append(lines, dimStyle.Render(fmt.Sprintf("… %d more", len(cs)-i)))
			break
		}
		lines = append(lines, fit(c.path+"  "+dimStyle.Render(strings.Join(c.agents, ", ")), w))
	}
	return strings.Join(lines, "\n")
}

// renderTimeline draws one row per agent, in table order, w cells wide
// and at most h lines: each cell is a slice of timelineWindow.
func (m Model) renderTimeline(w, h int) string {
	n := w - timelineTagWidth - 1
	if n < 1 {
		return ""
	}
	var lines []string
	for _, r := range m.rows() {
		if len(lines) == h {
			break
		}
		if r.agent == nil || r.agent.IsUserOther() {
			continue // a group header, or a row with no tool calls to show
		}
		bs := activity(r.agent.Tools, m.now, timelineWindow, n)
		lines = append(lines, fit(timelineLabel(r), timelineTagWidth)+" "+timelineRow(bs))
	}
	return strings.Join(lines, "\n")
}

// timelineLabel names a row's agent on the timeline. Rows follow table
// order, so a subagent sits under its main agent as in the table.
func timelineLabel(r row) string {
	if _, ok := r.agent.Parent(); ok {
		return dimStyle.Render("└ ") + agentType(r.agent)
	}
	return shortID(r.agent)
}

// renderEvents lists the newest tool calls, newest first, w cells wide
// and h lines tall.
func (m Model) renderEvents(w, h int) string {
	evs := m.recentEvents(h)
	if len(evs) == 0 {
		return dimStyle.Render("No tool calls yet")
	}
	lines := make([]string, len(evs))
	for i, e := range evs {
		lines[i] = fit(dimStyle.Render(e.call.Start.Local().Format("15:04:05"))+"  "+
			fit(agentTag(e.agent), 16)+"  "+outcomeGlyph(e.call.Outcome)+" "+callText(e.call), w)
	}
	return strings.Join(lines, "\n")
}
