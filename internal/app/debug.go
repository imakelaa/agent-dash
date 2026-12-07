package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/imakelaa/agent-dash/internal/config"
	"github.com/imakelaa/agent-dash/internal/pipeline"
	"github.com/imakelaa/agent-dash/internal/pipeline/attribution"
	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
	"github.com/imakelaa/agent-dash/internal/pipeline/transcript"
	"github.com/imakelaa/agent-dash/internal/store"
)

// Limits for free text in debug output. Prompts and titles are the human's
// own words, so they are cut short: enough to recognize, not to reproduce.
const (
	maxTextRunes    = 60
	maxSummaryRunes = 100
	shortIDLen      = 8
)

// runDebugEvents streams the collector's updates to w, one line each,
// until ctx is cancelled. The startup read is summarized per agent rather
// than printed event by event, since it can hold a day of history.
//
// Updates also go through the reducer, so files changed on disk are
// printed with the label attribution gave them.
func runDebugEvents(ctx context.Context, cfg config.Config, log *slog.Logger, w io.Writer) error {
	fmt.Fprintf(w, "agent-dash: debug events for %s (agent home %s); press Ctrl-C to stop\n",
		cfg.ProjectDir, cfg.LocalCodingAgentDir)

	c, err := newCollector(cfg, log)
	if err != nil {
		return err
	}
	var mu sync.Mutex // the tee and the reducer both print
	emit := func(lines ...string) {
		mu.Lock()
		defer mu.Unlock()
		for _, l := range lines {
			fmt.Fprintln(w, l)
		}
	}

	updates := make(chan collector.Update)
	go func() {
		defer close(updates)
		for u := range c.Run(ctx) {
			emit(formatUpdate(u)...)
			select {
			case updates <- u:
			case <-ctx.Done():
			}
		}
	}()
	opts := pipelineOptions(cfg, log)
	opts.Trace = func(ch attribution.Change, r attribution.Result) {
		emit(formatAttribution(ch, r))
	}
	pipeline.Reduce(ctx, updates, store.NewPublisher(), opts)
	return nil
}

// formatAttribution renders one disk change and who it was put down to,
// such as "10:04:31 [disk] Change cmd/main.go +3 -1 probable [3f2a9c1e]".
func formatAttribution(c attribution.Change, r attribution.Result) string {
	label := r.Confidence.String()
	if r.Confidence != attribution.UserOther {
		label += " " + agentLabel(collector.Source{Agent: r.Agent})
	}
	return fmt.Sprintf("%s [disk] Change %s +%d -%d %s",
		clock(c.Latest), relTo(c.Worktree, c.Path), c.Added, c.Removed, label)
}

// formatUpdate renders one update as zero or more lines.
func formatUpdate(u collector.Update) []string {
	if u.BackfillDone {
		return []string{"--- startup read done; following live changes ---"}
	}
	agent := agentLabel(u.Source)
	var lines []string
	if u.Reset {
		lines = append(lines, fmt.Sprintf("%s %s Reset: transcript rewritten, re-read from start", clock(time.Time{}), agent))
	}
	if u.Skipped > 0 {
		lines = append(lines, fmt.Sprintf("%s %s Skipped %d malformed or oversized line(s)", clock(time.Time{}), agent, u.Skipped))
	}
	if m := u.Meta; m != nil {
		lines = append(lines, fmt.Sprintf("%s %s Meta %s %q finished=%t",
			clock(time.Time{}), agent, m.AgentType, truncate(m.Description, maxTextRunes), m.Finished))
	}
	if u.Backfill && len(u.Events) > 0 {
		// Latest timestamp, not the last event's: Title records have none.
		var last time.Time
		for _, e := range u.Events {
			if e.Time.After(last) {
				last = e.Time
			}
		}
		return append(lines, fmt.Sprintf("%s %s Backfill %d event(s)", clock(last), agent, len(u.Events)))
	}
	for _, e := range u.Events {
		lines = append(lines, fmt.Sprintf("%s %s %-10s %s", clock(e.Time), agent, e.Kind, detail(e, u.Source.Worktree)))
	}
	return lines
}

// agentLabel names an agent compactly: short session ID, subagent ID if
// any, and branch, such as "[3f2a9c1e/a1b2 main]".
func agentLabel(s collector.Source) string {
	id := shorten(s.Agent.SessionID)
	if s.Agent.SubagentID != "" {
		id += "/" + shorten(s.Agent.SubagentID)
	}
	if s.Branch != "" {
		id += " " + s.Branch
	}
	return "[" + id + "]"
}

// detail is the kind-specific part of an event line.
func detail(e transcript.Event, worktree string) string {
	switch e.Kind {
	case transcript.KindPrompt, transcript.KindCommand, transcript.KindTitle, transcript.KindAPIError:
		return fmt.Sprintf("%q", truncate(e.Text, maxTextRunes))
	case transcript.KindToolUse:
		return strings.TrimSpace(e.Tool + " " + truncate(e.Summary, maxSummaryRunes))
	case transcript.KindToolResult:
		if e.IsError {
			return shorten(e.ToolID) + " error"
		}
		return shorten(e.ToolID) + " ok"
	case transcript.KindFileChange:
		return fmt.Sprintf("%s +%d -%d", relTo(worktree, e.Path), e.Added, e.Removed)
	case transcript.KindTurnEnd:
		return e.Duration.Round(time.Second).String()
	case transcript.KindInterrupt:
		return "by " + e.Cause.String()
	}
	return ""
}

// clock formats t as local wall time, or a placeholder for the zero time
// (records without a timestamp, and updates that are not events).
func clock(t time.Time) string {
	if t.IsZero() {
		return "--:--:--"
	}
	return t.Local().Format(time.TimeOnly)
}

// shorten keeps the last shortIDLen characters of an ID: session IDs
// differ at the start, but tool and subagent IDs share a prefix.
func shorten(id string) string {
	if strings.Count(id, "-") == 4 && len(id) == 36 { // a UUID
		return id[:shortIDLen]
	}
	if len(id) > shortIDLen {
		return id[len(id)-shortIDLen:]
	}
	return id
}

// truncate flattens s to one line and cuts it to n runes.
func truncate(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// relTo shows path relative to base when it lies inside it.
func relTo(base, path string) string {
	if base == "" {
		return path
	}
	rel, err := filepath.Rel(base, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	return rel
}
