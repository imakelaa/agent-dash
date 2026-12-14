package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/imakelaa/agent-dash/internal/config"
	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
	"github.com/imakelaa/agent-dash/internal/pipeline/transcript"
)

func TestFormatUpdate(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)
	src := collector.Source{
		Agent:    collector.AgentKey{SessionID: "3f2a9c1e-0000-4000-8000-000000000000"},
		Worktree: filepath.FromSlash("/repo"),
		Branch:   "main",
	}
	sub := src
	sub.Agent.SubagentID = "explore-parser-a1b2c3d4e5f6"

	tests := []struct {
		name string
		u    collector.Update
		want []string
	}{
		{
			name: "backfill done",
			u:    collector.Update{BackfillDone: true},
			want: []string{"--- startup read done; following live changes ---"},
		},
		{
			name: "backfill is summarized",
			u: collector.Update{Source: src, Backfill: true, Events: []transcript.Event{
				{Kind: transcript.KindPrompt, Time: ts.Add(-time.Minute)},
				{Kind: transcript.KindTurnEnd, Time: ts},
				{Kind: transcript.KindTitle}, // no timestamp: must not blank the time
			}},
			want: []string{"03:04:05 [3f2a9c1e main] Backfill 3 event(s)"},
		},
		{
			name: "live events",
			u: collector.Update{Source: src, Events: []transcript.Event{
				{Kind: transcript.KindPrompt, Time: ts, Text: "fix the\nflaky test"},
				{Kind: transcript.KindToolUse, Time: ts, Tool: "Bash", Summary: "go test ./...", ToolID: "toolu_01ABCDEFGH"},
				{Kind: transcript.KindToolResult, Time: ts, ToolID: "toolu_01ABCDEFGH", IsError: true},
				{Kind: transcript.KindFileChange, Time: ts, Path: filepath.FromSlash("/repo/a/b.go"), Added: 3, Removed: 1},
				{Kind: transcript.KindTurnEnd, Time: ts, Duration: 1500 * time.Millisecond},
				{Kind: transcript.KindInterrupt, Time: ts, Cause: transcript.CauseUserToolUse},
			}},
			want: []string{
				`03:04:05 [3f2a9c1e main] Prompt     "fix the flaky test"`,
				`03:04:05 [3f2a9c1e main] ToolUse    Bash go test ./...`,
				`03:04:05 [3f2a9c1e main] ToolResult ABCDEFGH error`,
				`03:04:05 [3f2a9c1e main] FileChange ` + filepath.FromSlash("a/b.go") + ` +3 -1`,
				`03:04:05 [3f2a9c1e main] TurnEnd    2s`,
				`03:04:05 [3f2a9c1e main] Interrupt  by user (tool use)`,
			},
		},
		{
			name: "subagent meta, reset and skipped",
			u: collector.Update{
				Source:  sub,
				Meta:    &transcript.Meta{AgentType: "Explore", Description: "find the parser"},
				Reset:   true,
				Skipped: 2,
			},
			want: []string{
				"--:--:-- [3f2a9c1e/c3d4e5f6 main] Reset: transcript rewritten, re-read from start",
				"--:--:-- [3f2a9c1e/c3d4e5f6 main] Skipped 2 malformed or oversized line(s)",
				`--:--:-- [3f2a9c1e/c3d4e5f6 main] Meta Explore "find the parser" finished=false`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatUpdate(tt.u); !slices.Equal(got, tt.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("abcdef", 4); got != "abc…" {
		t.Errorf("truncate = %q, want %q", got, "abc…")
	}
	if got := truncate("  a \n b  ", 10); got != "a b" {
		t.Errorf("truncate = %q, want %q", got, "a b")
	}
	if got := truncate("héllo wörld", 5); got != "héll…" {
		t.Errorf("truncate splits runes: %q", got)
	}
}

// encodeDir mirrors how Claude Code names a transcript folder after a cwd.
func encodeDir(path string) string {
	return regexp.MustCompile(`[^A-Za-z0-9-]`).ReplaceAllString(path, "-")
}

// TestDebugEventsEndToEnd runs the real flag against a synthetic agent
// home: config, resolver, collector and formatting together.
func TestDebugEventsEndToEnd(t *testing.T) {
	home := fakeHome(t)
	agent := makeAgentHome(t, filepath.Join(home, ".claude"))
	path, _ := config.FilePath()
	if err := config.Save(path, config.File{LocalCodingAgentDir: agent}); err != nil {
		t.Fatal(err)
	}

	project := t.TempDir() // not a git repo
	// Claude Code records the real path, so name the transcript folder
	// after it. On macOS the temp dir sits behind a symlink (/var ->
	// /private/var), so this also covers resolving --project-dir.
	realProject, err := filepath.EvalSymlinks(project)
	if err != nil {
		t.Fatal(err)
	}
	tdir := filepath.Join(agent, "projects", encodeDir(realProject))
	if err := os.MkdirAll(tdir, 0o755); err != nil {
		t.Fatal(err)
	}
	line := fmt.Sprintf(`{"type":"user","cwd":%q,"sessionId":"s","timestamp":%q,"message":{"role":"user","content":"hello"}}`+"\n",
		realProject, time.Now().UTC().Format(time.RFC3339))
	if err := os.WriteFile(filepath.Join(tdir, "3f2a9c1e-0000-4000-8000-000000000000.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	code, _, errOut := run(t, ctx, "", "--debug-events", "--project-dir", project)
	if code != exitOK {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{"[3f2a9c1e] Backfill 1 event(s)", "startup read done"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr missing %q:\n%s", want, errOut)
		}
	}
}
