package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/imakelaa/agent-dash/internal/pipeline/attribution"
	"github.com/imakelaa/agent-dash/internal/store"
)

// detailLabelWidth is the width of the field names in the detail view.
const detailLabelWidth = 12

// Widths of the files list's columns.
const (
	badgeWidth = 10 // "user/other"
	linesWidth = 13 // "+1234 −567"
)

// userOtherAbout explains a user/other row in its detail view.
const userOtherAbout = "Files that changed on disk with no agent behind them: " +
	"no agent reported the change and no Bash call was running. " +
	"Usually your own edits, but also editors, formatters and other tools."

// renderDetail draws the selected agent's details, w cells wide and h
// lines tall, scrolled to the model's detail offset.
func (m Model) renderDetail(a *store.Agent, w, h int) string {
	lines, _ := m.detailLines(a, w)
	off := clampOffset(m.detailOffset, len(lines), h)
	return strings.Join(lines[off:min(off+h, len(lines))], "\n")
}

// clampOffset keeps a scroll offset within content of n lines shown h at
// a time.
func clampOffset(off, n, h int) int {
	return max(min(off, n-h), 0)
}

// detailLines is the whole detail view, w cells wide: who the agent is,
// where it works, what it was asked, its totals, then the files it
// changed with how sure the dashboard is that it changed them. filesAt
// is the index of the first file's line; the selected file is
// highlighted.
func (m Model) detailLines(a *store.Agent, w int) (lines []string, filesAt int) {
	valueW := max(w-detailLabelWidth-1, 1)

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
	totals := func() {
		field("files", fmt.Sprintf("%d changed, %s %s", len(a.Files),
			addedStyle.Render(fmt.Sprintf("+%d", a.Added)), removedStyle.Render(fmt.Sprintf("−%d", a.Removed))))
	}

	if a.IsUserOther() {
		field("source", confidenceStyles[attribution.UserOther].Render(attribution.UserOther.String()))
		field("about", userOtherAbout)
		field("worktree", a.Worktree)
		lines = append(lines, "")
		totals()
	} else {
		status := a.Status(m.now, m.opts.IdleAfter)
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
		totals()
		if !a.FirstSeen.IsZero() {
			field("started", a.FirstSeen.Local().Format("2006-01-02 15:04:05"))
		}
	}
	if !a.LastActive.IsZero() {
		field("last active", ago(m.now.Sub(a.LastActive))+" ago")
	}

	if len(a.Files) > 0 {
		lines = append(lines, "", headerStyle.Render("FILES"))
		filesAt = len(lines)
		paths := sortedFiles(a)
		lines = append(lines, fileLines(a, paths, fileIndex(paths, m.detailFile), w)...)
	}
	return lines, filesAt
}

// sortedFiles returns the paths of a's files, most recently changed
// first: the order the detail view lists them in.
func sortedFiles(a *store.Agent) []string {
	paths := make([]string, 0, len(a.Files))
	for p := range a.Files {
		paths = append(paths, p)
	}
	slices.SortFunc(paths, func(x, y string) int {
		return cmp.Or(a.Files[y].Last.Compare(a.Files[x].Last), strings.Compare(x, y))
	})
	return paths
}

// fileIndex returns the index of path in paths, or 0 if it is not there,
// so a file that went away hands the cursor to the first.
func fileIndex(paths []string, path string) int {
	return max(slices.Index(paths, path), 0)
}

// fileLines lists a's files in the order of paths: the label, the lines
// added and removed, and the path relative to the worktree. The line at
// index sel is highlighted.
func fileLines(a *store.Agent, paths []string, sel, w int) []string {
	pathW := max(w-badgeWidth-linesWidth-2, 1)
	lines := make([]string, 0, len(paths))
	for i, p := range paths {
		f := a.Files[p]
		badge := none.text
		if f.Confidence != 0 {
			badge = confidenceStyles[f.Confidence].Render(f.Confidence.String())
		}
		counts := addedStyle.Render(fmt.Sprintf("+%d", f.Added)) + " " +
			removedStyle.Render(fmt.Sprintf("−%d", f.Removed))
		line := fit(badge, badgeWidth) + " " + fit(counts, linesWidth) + " " + fit(relTo(a.Worktree, p), pathW)
		if i == sel {
			// Restyle the whole line, as the table does for its cursor.
			line = selectedStyle.Render(fit(ansi.Strip(line), w))
		}
		lines = append(lines, line)
	}
	return lines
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
