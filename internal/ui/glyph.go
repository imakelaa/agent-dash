package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/imakelaa/agent-dash/internal/store"
)

// ago formats a duration in its largest whole unit, such as "5s", "4m",
// "3h" or "2d". Negative durations (clock skew) count as zero.
func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", max(int(d/time.Second), 0))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	default:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	}
}

// sparkLevels are the bar heights for a bucket with at least one call.
var sparkLevels = []string{"▂", "▃", "▄", "▅", "▆", "▇", "█"}

// sparkFull is the call count that draws a full bar. The scale is fixed,
// not relative to the busiest agent, so a bar means the same rate on
// every row and does not jump when another agent gets busy.
const sparkFull = 12

// spark draws one character per bucket: a dim ▁ for no calls, else a bar
// that grows with the call count, full at sparkFull. Buckets with a
// failed call are red.
func spark(bs []bucket) string {
	var b strings.Builder
	for _, x := range bs {
		if x.calls == 0 {
			b.WriteString(dimStyle.Render("▁"))
			continue
		}
		level := min((x.calls*len(sparkLevels)+sparkFull-1)/sparkFull, len(sparkLevels))
		g := sparkLevels[level-1]
		if x.fails > 0 {
			g = failStyle.Render(g)
		}
		b.WriteString(g)
	}
	return b.String()
}

// timelineRow draws one character per bucket: ▓ for tool calls, red ▒ if
// one failed, dim ░ for none.
func timelineRow(bs []bucket) string {
	var b strings.Builder
	for _, x := range bs {
		switch {
		case x.fails > 0:
			b.WriteString(failStyle.Render("▒"))
		case x.calls > 0:
			b.WriteString("▓")
		default:
			b.WriteString(dimStyle.Render("░"))
		}
	}
	return b.String()
}

// outcomeGlyph marks how a tool call ended.
func outcomeGlyph(o store.Outcome) string {
	switch o {
	case store.Succeeded:
		return addedStyle.Render("✓")
	case store.Failed:
		return failStyle.Render("✗")
	case store.Abandoned:
		return dimStyle.Render("–")
	default: // Pending
		return dimStyle.Render("…")
	}
}
