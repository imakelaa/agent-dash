package store

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/attribution"
	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
	tr "github.com/imakelaa/agent-dash/internal/pipeline/transcript"
)

var (
	t0      = time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	mainKey = collector.AgentKey{SessionID: "s1"}
	subKey  = collector.AgentKey{SessionID: "s1", SubagentID: "a1"}
)

// at returns t0 plus n seconds.
func at(n int) time.Time { return t0.Add(time.Duration(n) * time.Second) }

// update wraps events from key's transcript in an Update.
func update(key collector.AgentKey, events ...tr.Event) collector.Update {
	return collector.Update{
		Source: collector.Source{Agent: key, Worktree: "/repo", Branch: "main"},
		Events: events,
	}
}

func prompt(sec int, text string) tr.Event {
	return tr.Event{Kind: tr.KindPrompt, Time: at(sec), Text: text}
}

func toolUse(sec int, id, tool string) tr.Event {
	return tr.Event{Kind: tr.KindToolUse, Time: at(sec), ToolID: id, Tool: tool, Summary: "sum " + id}
}

func toolResult(sec int, id string, isErr bool) tr.Event {
	return tr.Event{Kind: tr.KindToolResult, Time: at(sec), ToolID: id, IsError: isErr}
}

func fileChange(sec int, id, path string, added, removed int) tr.Event {
	return tr.Event{Kind: tr.KindFileChange, Time: at(sec), ToolID: id, Path: path, Added: added, Removed: removed}
}

func turnEnd(sec int) tr.Event { return tr.Event{Kind: tr.KindTurnEnd, Time: at(sec)} }

func interrupt(sec int, c tr.Cause) tr.Event {
	return tr.Event{Kind: tr.KindInterrupt, Time: at(sec), Cause: c}
}

func meta(m tr.Meta) collector.Update {
	return collector.Update{Source: collector.Source{Agent: subKey}, Meta: &m}
}

// apply builds a State from updates.
func apply(updates ...collector.Update) *State {
	s := NewState()
	for _, u := range updates {
		s.Apply(u)
	}
	return s
}

func TestPromptSetsTaskOnce(t *testing.T) {
	s := apply(update(mainKey, prompt(1, "fix the bug"), turnEnd(5), prompt(10, "now add tests")))
	a := s.Agent(mainKey)
	if a.Task != "fix the bug" {
		t.Errorf("Task = %q, want the first prompt", a.Task)
	}
	if !a.TurnOpen {
		t.Error("TurnOpen = false after a new prompt")
	}
	if !a.FirstSeen.Equal(at(1)) || !a.LastActive.Equal(at(10)) {
		t.Errorf("FirstSeen, LastActive = %v, %v", a.FirstSeen, a.LastActive)
	}
	if a.Worktree != "/repo" || a.Branch != "main" {
		t.Errorf("Worktree, Branch = %q, %q", a.Worktree, a.Branch)
	}
}

func command(sec int, text string) tr.Event {
	return tr.Event{Kind: tr.KindCommand, Time: at(sec), Text: text}
}

func TestBlankUntilTimedEvent(t *testing.T) {
	s := apply(update(mainKey, tr.Event{Kind: tr.KindTitle, Text: "untitled"}))
	if a := s.Agent(mainKey); !a.Blank() || !a.Hidden() {
		t.Error("Blank/Hidden = false for a session holding only an untimed title")
	}
	s.Apply(update(mainKey, prompt(1, "fix the bug")))
	if a := s.Agent(mainKey); a.Blank() || a.Hidden() {
		t.Error("Blank/Hidden = true after a timed prompt")
	}
}

func TestCommandIsTaskUntilPrompt(t *testing.T) {
	s := apply(update(mainKey, command(1, "/clear")))
	a := s.Agent(mainKey)
	if a.Task != "/clear" {
		t.Errorf("Task = %q, want the command", a.Task)
	}
	if a.TurnOpen {
		t.Error("TurnOpen = true after a command alone")
	}
	if !a.LastActive.Equal(at(1)) {
		t.Errorf("LastActive = %v, want the command's time", a.LastActive)
	}
	if !a.OnlyCleared() {
		t.Error("OnlyCleared = false for a session holding only /clear")
	}

	s.Apply(update(mainKey, prompt(2, "fix the bug"), command(3, "/model")))
	if a = s.Agent(mainKey); a.Task != "fix the bug" {
		t.Errorf("Task = %q, want the prompt to replace the command", a.Task)
	}
	if a.OnlyCleared() {
		t.Error("OnlyCleared = true after a prompt")
	}
	if !a.TurnOpen {
		t.Error("TurnOpen = false: a command must not close the prompt's turn")
	}
}

func TestToolCalls(t *testing.T) {
	s := apply(update(mainKey,
		prompt(0, "p"),
		toolUse(1, "t1", "Bash"),
		toolUse(1, "t2", "Read"), // parallel calls
	))
	a := s.Agent(mainKey)
	if a.CurrentTool != "Read" {
		t.Errorf("CurrentTool = %q, want the newest pending call", a.CurrentTool)
	}

	s.Apply(update(mainKey, toolResult(3, "t2", false)))
	if a.CurrentTool != "Bash" {
		t.Errorf("CurrentTool = %q, want Bash still running", a.CurrentTool)
	}
	s.Apply(update(mainKey, toolResult(4, "t1", true)))
	if a.CurrentTool != "" {
		t.Errorf("CurrentTool = %q, want none", a.CurrentTool)
	}

	if a.ToolCalls != 2 || a.Failures != 1 {
		t.Errorf("ToolCalls, Failures = %d, %d, want 2, 1", a.ToolCalls, a.Failures)
	}
	want := []ToolCall{
		{ID: "t1", Tool: "Bash", Summary: "sum t1", Start: at(1), End: at(4), Outcome: Failed},
		{ID: "t2", Tool: "Read", Summary: "sum t2", Start: at(1), End: at(3), Outcome: Succeeded},
	}
	if fmt.Sprint(a.Tools) != fmt.Sprint(want) {
		t.Errorf("Tools =\n%v\nwant\n%v", a.Tools, want)
	}
	if d := a.Tools[0].Duration(); d != 3*time.Second {
		t.Errorf("Duration = %v, want 3s", d)
	}
}

func TestResultWithoutCall(t *testing.T) {
	// The call was before the read started, or trimmed: still counted.
	s := apply(update(mainKey, toolResult(1, "gone", true)))
	a := s.Agent(mainKey)
	if a.Failures != 1 || len(a.Tools) != 0 {
		t.Errorf("Failures, len(Tools) = %d, %d, want 1, 0", a.Failures, len(a.Tools))
	}
}

func TestToolsTrimmed(t *testing.T) {
	s := NewState()
	for i := range maxTools + 5 {
		s.Apply(update(mainKey, toolUse(i, fmt.Sprint("t", i), "Read")))
	}
	a := s.Agent(mainKey)
	if len(a.Tools) != maxTools || a.ToolCalls != maxTools+5 {
		t.Errorf("len(Tools), ToolCalls = %d, %d, want %d, %d", len(a.Tools), a.ToolCalls, maxTools, maxTools+5)
	}
	if a.Tools[0].ID != "t5" {
		t.Errorf("oldest kept = %q, want t5", a.Tools[0].ID)
	}
}

func TestFileChanges(t *testing.T) {
	hunks := []tr.Hunk{{OldStart: 1, OldLines: 1, NewStart: 1, NewLines: 1, Lines: []string{"-a", "+b"}}}
	edit := fileChange(4, "t2", "/repo/a.go", 2, 0)
	edit.Hunks = hunks
	s := apply(update(mainKey,
		fileChange(1, "gone", "/repo/a.go", 3, 1), // before any prompt; call unknown
		prompt(2, "p1"),
		prompt(3, "p2"),
		toolUse(3, "t2", "Edit"),
		edit,
		fileChange(5, "t3", "/repo/b.go", 10, 4),
	))
	a := s.Agent(mainKey)
	if a.Added != 15 || a.Removed != 5 {
		t.Errorf("Added, Removed = %d, %d, want 15, 5", a.Added, a.Removed)
	}
	if len(a.Files) != 2 {
		t.Errorf("len(Files) = %d, want 2", len(a.Files))
	}
	f := a.Files["/repo/a.go"]
	if f.Added != 5 || f.Removed != 1 || f.Changes != 2 || f.Confidence != attribution.Exact || f.Last != at(4) {
		t.Errorf("a.go = %+v", f)
	}
	want := []Edit{
		{Time: at(1)},
		{Time: at(4), Prompt: 2, Tool: "Edit", Hunks: hunks},
	}
	if !reflect.DeepEqual(f.Edits, want) {
		t.Errorf("a.go edits =\n%+v\nwant\n%+v", f.Edits, want)
	}
}

func TestCapHunks(t *testing.T) {
	lines := func(n int) []string { return make([]string, n) }
	tests := []struct {
		name        string
		in          []int // lines per hunk
		wantKept    []int
		wantOmitted int
	}{
		{"all fit, exactly at the cap", []int{3, 2}, []int{3, 2}, 0},
		{"cut part way through a hunk", []int{3, 4}, []int{3, 2}, 2},
		{"hunks past the cap are dropped", []int{5, 2, 1}, []int{5}, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var in []tr.Hunk
			for _, n := range tt.in {
				in = append(in, tr.Hunk{Lines: lines(n)})
			}
			kept, omitted := capHunks(in, 5)
			var got []int
			for _, h := range kept {
				got = append(got, len(h.Lines))
			}
			if !reflect.DeepEqual(got, tt.wantKept) || omitted != tt.wantOmitted {
				t.Errorf("kept %v, omitted %d; want %v, %d", got, omitted, tt.wantKept, tt.wantOmitted)
			}
		})
	}
}

func TestUnrecordedChange(t *testing.T) {
	s := apply(update(mainKey, fileChange(1, "t1", "/repo/a.go", 1, 0)))
	s.Attribute(
		attribution.Change{Worktree: "/repo", Path: "/repo/a.go", Latest: at(2), Added: 4},
		attribution.Result{Confidence: attribution.Probable, Agent: mainKey},
	)
	f := s.Agent(mainKey).Files["/repo/a.go"]
	if !f.Unrecorded || f.Confidence != attribution.Exact || len(f.Edits) != 1 || f.Added != 5 {
		t.Errorf("a.go = %+v, want Unrecorded, still Exact, 1 edit, Added 5", f)
	}
}

func TestTurnEndAbandonsPending(t *testing.T) {
	s := apply(update(mainKey, prompt(0, "p"), toolUse(1, "t1", "Bash"), turnEnd(2)))
	a := s.Agent(mainKey)
	if a.TurnOpen || a.CurrentTool != "" {
		t.Errorf("TurnOpen, CurrentTool = %t, %q, want closed", a.TurnOpen, a.CurrentTool)
	}
	if a.Tools[0].Outcome != Abandoned {
		t.Errorf("Outcome = %v, want Abandoned", a.Tools[0].Outcome)
	}
	// A late result does not revive it.
	s.Apply(update(mainKey, toolResult(3, "t1", false)))
	if a.Tools[0].Outcome != Abandoned || a.CurrentTool != "" {
		t.Errorf("after late result: Outcome, CurrentTool = %v, %q", a.Tools[0].Outcome, a.CurrentTool)
	}
}

func TestTitleLastWins(t *testing.T) {
	s := apply(update(mainKey,
		tr.Event{Kind: tr.KindTitle, Text: "ai title"},
		tr.Event{Kind: tr.KindTitle, Text: "renamed"},
	))
	a := s.Agent(mainKey)
	if a.Title != "renamed" {
		t.Errorf("Title = %q", a.Title)
	}
	if !a.FirstSeen.IsZero() {
		t.Errorf("FirstSeen = %v, want zero: titles have no time", a.FirstSeen)
	}
}

func TestErrors(t *testing.T) {
	apiErr := tr.Event{Kind: tr.KindAPIError, Time: at(2), Text: "overloaded"}
	tests := []struct {
		name      string
		events    []tr.Event
		wantErr   bool
		wantTurn  bool
		wantError string
	}{
		{"api error", []tr.Event{prompt(0, "p"), apiErr}, true, true, "API error"},
		{"turn end keeps error", []tr.Event{prompt(0, "p"), apiErr, turnEnd(3)}, true, false, "API error"},
		{"activity clears error", []tr.Event{prompt(0, "p"), apiErr, toolUse(3, "t", "Read")}, false, true, ""},
		{"new prompt clears error", []tr.Event{prompt(0, "p"), apiErr, turnEnd(3), prompt(4, "retry")}, false, true, ""},
		{"stop hook", []tr.Event{prompt(0, "p"), interrupt(2, tr.CauseStopHook)}, true, false, "stopped by a Stop hook"},
		{"user interrupt", []tr.Event{prompt(0, "p"), interrupt(2, tr.CauseUser)}, false, false, ""},
		{"user interrupt in tool use", []tr.Event{prompt(0, "p"), interrupt(2, tr.CauseUserToolUse)}, false, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := apply(update(mainKey, tt.events...)).Agent(mainKey)
			if a.Error != tt.wantError {
				t.Errorf("Error = %q, want %q", a.Error, tt.wantError)
			}
			if a.TurnOpen != tt.wantTurn {
				t.Errorf("TurnOpen = %t, want %t", a.TurnOpen, tt.wantTurn)
			}
		})
	}
}

func TestMeta(t *testing.T) {
	// Metadata can arrive before the subagent's transcript.
	s := apply(
		meta(tr.Meta{AgentType: "Explore", Description: "find tests"}),
		update(subKey, prompt(1, "long instructions from the parent")),
	)
	a := s.Agent(subKey)
	if a.Type != "Explore" || a.Task != "find tests" || a.Finished {
		t.Errorf("Type, Task, Finished = %q, %q, %t", a.Type, a.Task, a.Finished)
	}
	if p, ok := a.Parent(); !ok || p != mainKey {
		t.Errorf("Parent() = %v, %t, want %v", p, ok, mainKey)
	}
	if _, ok := (&Agent{ID: mainKey}).Parent(); ok {
		t.Error("main agent has a parent")
	}

	// And after it: the description replaces the prompt as the task.
	s = apply(
		update(subKey, prompt(1, "long instructions from the parent")),
		meta(tr.Meta{AgentType: "Explore", Description: "find tests", Finished: true}),
	)
	a = s.Agent(subKey)
	if a.Task != "find tests" || !a.Finished {
		t.Errorf("Task, Finished = %q, %t", a.Task, a.Finished)
	}
}

func TestReset(t *testing.T) {
	events := []tr.Event{prompt(0, "p"), toolUse(1, "t1", "Edit"), toolResult(2, "t1", true), fileChange(2, "t1", "/repo/a.go", 4, 1)}
	reset := update(subKey, events...)
	reset.Reset = true
	s := apply(
		meta(tr.Meta{AgentType: "Explore", Description: "find tests"}),
		update(subKey, events...),
		reset, // the same transcript, read again from the start
	)
	a := s.Agent(subKey)
	if a.Added != 4 || a.Failures != 1 || a.ToolCalls != 1 || len(a.Tools) != 1 || a.Files["/repo/a.go"].Changes != 1 {
		t.Errorf("counts doubled: Added %d, Failures %d, ToolCalls %d, Tools %d", a.Added, a.Failures, a.ToolCalls, len(a.Tools))
	}
	if a.Type != "Explore" || a.Task != "find tests" {
		t.Errorf("metadata lost: Type, Task = %q, %q", a.Type, a.Task)
	}
}

func TestKilled(t *testing.T) {
	kill := update(mainKey, interrupt(10, tr.CauseAgentsKilled))
	tests := []struct {
		name    string
		updates []collector.Update
		want    bool
	}{
		{"kill after subagent", []collector.Update{update(subKey, prompt(5, "p")), kill}, true},
		{"kill read first", []collector.Update{kill, update(subKey, prompt(5, "p"))}, true},
		{"active after kill", []collector.Update{kill, update(subKey, prompt(11, "p"))}, false},
		{"finished first", []collector.Update{update(subKey, prompt(5, "p")), meta(tr.Meta{Finished: true}), kill}, false},
		{"no kill", []collector.Update{update(subKey, prompt(5, "p"))}, false},
		{"main transcript reset", []collector.Update{update(subKey, prompt(5, "p")), kill, {Source: collector.Source{Agent: mainKey}, Reset: true}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := apply(tt.updates...)
			if got := s.Agent(subKey).Killed; got != tt.want {
				t.Errorf("Killed = %t, want %t", got, tt.want)
			}
			if m := s.Agent(mainKey); m != nil && (m.Killed || m.Error != "") {
				t.Errorf("main agent affected: Killed %t, Error %q", m.Killed, m.Error)
			}
		})
	}
}

func TestBackfillDone(t *testing.T) {
	s := NewState()
	s.Apply(update(mainKey, prompt(0, "p")))
	if s.Ready() {
		t.Error("Ready before BackfillDone")
	}
	s.Apply(collector.Update{BackfillDone: true})
	if !s.Ready() || s.Len() != 1 {
		t.Errorf("Ready, Len = %t, %d, want true, 1", s.Ready(), s.Len())
	}
}
