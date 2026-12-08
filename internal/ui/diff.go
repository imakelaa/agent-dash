package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/imakelaa/agent-dash/internal/pipeline/gitscan"
	"github.com/imakelaa/agent-dash/internal/store"
)

// maxGitDiffLines caps the on-disk diff shown for a file, matching the
// cap on recorded edits: past that it is not reviewable on screen.
const maxGitDiffLines = 200

// gitDiffTimeout bounds one on-disk diff, so a stuck git cannot leave
// the screen loading forever.
const gitDiffTimeout = 10 * time.Second

// Notes shown above a diff that may not tell the whole story.
const (
	noRecordNote = "No recorded edit for this file. Showing the on-disk diff against HEAD, " +
		"which may include changes made by others."
	unrecordedNote = "This file also changed on disk without a recorded diff " +
		"(a Bash command or something outside the agent). That change is not shown."
)

// gitDiff is the on-disk diff of the file the diff screen shows, for a
// file with no recorded edits.
type gitDiff struct {
	path string // the file it is for
	done bool   // the load finished; text and err are set
	text string
	err  error
}

// gitDiffMsg carries a finished on-disk diff.
type gitDiffMsg struct {
	path string
	text string
	err  error
}

// loadGitDiff runs git diff for path in the background.
func loadGitDiff(worktree, path string) tea.Cmd {
	return func() tea.Msg {
		if worktree == "" {
			return gitDiffMsg{path: path, err: errors.New("worktree unknown")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), gitDiffTimeout)
		defer cancel()
		text, err := gitscan.Diff(ctx, worktree, path)
		return gitDiffMsg{path: path, text: text, err: err}
	}
}

// openDiff shows the diff of the file under the detail view's cursor,
// starting the on-disk diff if the file has no recorded edits.
func (m Model) openDiff() (Model, tea.Cmd) {
	a := m.selectedAgent()
	if a == nil {
		return m, nil
	}
	paths := sortedFiles(a)
	if len(paths) == 0 {
		return m, nil
	}
	path := paths[fileIndex(paths, m.detailFile)]
	m.mode, m.detailFile, m.diffOffset = modeDiff, path, 0
	if len(a.Files[path].Edits) > 0 {
		return m, nil
	}
	m.gitDiff = gitDiff{path: path}
	return m, loadGitDiff(a.Worktree, path)
}

// diffKey handles a key press in the diff screen.
func (m Model) diffKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	page := max(m.height-3, 1)
	switch actionFor(diffBindings, msg.String()) {
	case actQuit:
		return m, tea.Quit
	case actBack:
		m.mode = modeDetail
	case actDown:
		m = m.scrollDiff(1)
	case actUp:
		m = m.scrollDiff(-1)
	case actPageDown:
		m = m.scrollDiff(page)
	case actPageUp:
		m = m.scrollDiff(-page)
	}
	return m, nil
}

// scrollDiff moves the diff screen by delta lines, stopping when its last
// line is on screen.
func (m Model) scrollDiff(delta int) Model {
	a, f := m.diffFile()
	if f == nil {
		return m
	}
	n := len(m.diffLines(a, f, m.width-frameSides))
	m.diffOffset = clampOffset(m.diffOffset+delta, n, m.height-2)
	return m
}

// diffFile returns the agent and file the diff screen shows, or nils if
// either is gone.
func (m Model) diffFile() (*store.Agent, *store.FileStat) {
	a := m.selectedAgent()
	if a == nil {
		return nil, nil
	}
	f := a.Files[m.detailFile]
	if f == nil {
		return nil, nil
	}
	return a, f
}

// diffTitle labels the diff screen: the agent and the file.
func (m Model) diffTitle(a *store.Agent) string {
	return m.title() + dimStyle.Render(" › ") + agentTag(a) + dimStyle.Render(" › ") + relTo(a.Worktree, m.detailFile)
}

// fileCounts shows a file's totals, such as "+5 −1".
func fileCounts(f *store.FileStat) string {
	return addedStyle.Render(fmt.Sprintf("+%d", f.Added)) + " " + removedStyle.Render(fmt.Sprintf("−%d", f.Removed))
}

// renderDiff draws the diff screen, w cells wide and h lines tall,
// scrolled to the model's diff offset.
func (m Model) renderDiff(a *store.Agent, f *store.FileStat, w, h int) string {
	lines := m.diffLines(a, f, w)
	off := clampOffset(m.diffOffset, len(lines), h)
	return strings.Join(lines[off:min(off+h, len(lines))], "\n")
}

// diffLines is the whole diff screen, w cells wide: the agent's recorded
// edits to the file, one block per tool call, oldest first; or, for a
// file with none, the on-disk diff under a warning.
func (m Model) diffLines(a *store.Agent, f *store.FileStat, w int) []string {
	var lines []string
	note := func(text string) {
		lines = append(lines, strings.Split(warnStyle.Render(lipgloss.Wrap(text, w, " ")), "\n")...)
		lines = append(lines, "")
	}
	if len(f.Edits) == 0 {
		note(noRecordNote)
		return append(lines, m.gitDiffLines(w)...)
	}
	if f.Unrecorded {
		note(unrecordedNote)
	}
	for i, e := range f.Edits {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, editHeader(e, w))
		if len(e.Hunks) == 0 {
			lines = append(lines, dimStyle.Render("no diff reported"))
		}
		for _, h := range e.Hunks {
			if h.OldStart != 0 || h.NewStart != 0 {
				lines = append(lines, diffLine(fmt.Sprintf("@@ -%d,%d +%d,%d @@", h.OldStart, h.OldLines, h.NewStart, h.NewLines), w))
			}
			for _, l := range h.Lines {
				lines = append(lines, diffLine(l, w))
			}
		}
		if e.Omitted > 0 {
			lines = append(lines, moreLines(e.Omitted))
		}
	}
	return lines
}

// editHeader opens one edit's block, such as
// "── prompt 3 · 14:02:07 · Edit ──────".
func editHeader(e store.Edit, w int) string {
	parts := []string{"no prompt"}
	if e.Prompt > 0 {
		parts[0] = fmt.Sprintf("prompt %d", e.Prompt)
	}
	parts = append(parts, e.Time.Local().Format("15:04:05"))
	if e.Tool != "" {
		parts = append(parts, e.Tool)
	}
	head := "── " + strings.Join(parts, " · ") + " "
	return headerStyle.Render(fit(head+strings.Repeat("─", max(w-ansi.StringWidth(head), 0)), w))
}

// gitDiffLines is the on-disk diff, w cells wide, without git's file
// header: the screen's title already names the file.
func (m Model) gitDiffLines(w int) []string {
	d := m.gitDiff
	switch {
	case d.path != m.detailFile || !d.done:
		return []string{dimStyle.Render("loading…")}
	case d.err != nil:
		return []string{failStyle.Render(fit("git diff failed: "+d.err.Error(), w))}
	case d.text == "":
		return []string{dimStyle.Render("No difference from HEAD: the change was committed or undone.")}
	}
	raw := strings.Split(strings.TrimSuffix(d.text, "\n"), "\n")
	for i, l := range raw {
		if strings.HasPrefix(l, "@@") {
			raw = raw[i:]
			break
		}
	}
	var lines []string
	for i, l := range raw {
		if i == maxGitDiffLines {
			lines = append(lines, moreLines(len(raw)-i))
			break
		}
		lines = append(lines, diffLine(l, w))
	}
	return lines
}

// diffLine draws one diff line, w cells wide, coloured by its kind. The
// text is file content, so escape sequences are stripped (they would
// drive the terminal) and tabs expanded (their width is unknown).
func diffLine(l string, w int) string {
	l = strings.ReplaceAll(ansi.Strip(l), "\t", "    ")
	l = strings.Map(func(r rune) rune {
		if r < ' ' {
			return -1 // other control characters, such as a stray \r
		}
		return r
	}, l)
	l = fit(l, w)
	switch {
	case strings.HasPrefix(l, "@@"):
		return hunkStyle.Render(l)
	case strings.HasPrefix(l, "+"):
		return addedStyle.Render(l)
	case strings.HasPrefix(l, "-"):
		return removedStyle.Render(l)
	case strings.HasPrefix(l, `\`):
		return dimStyle.Render(l)
	}
	return l
}

// moreLines notes lines cut from a diff.
func moreLines(n int) string {
	return dimStyle.Render(fmt.Sprintf("… %d more lines not shown", n))
}
