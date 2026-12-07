package store

import (
	"testing"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/attribution"
	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
	tr "github.com/imakelaa/agent-dash/internal/pipeline/transcript"
)

func TestFileChangePathIsAbsolute(t *testing.T) {
	s := apply(update(mainKey,
		fileChange(1, "t1", "sub/../a.go", 1, 0), // relative: joined to the worktree
		fileChange(2, "t2", "/repo/./a.go", 1, 0),
	))
	a := s.Agent(mainKey)
	f, ok := a.Files["/repo/a.go"]
	if !ok || len(a.Files) != 1 {
		t.Fatalf("Files = %v, want one entry for /repo/a.go", a.Files)
	}
	if f.Changes != 2 {
		t.Errorf("Changes = %d, want 2", f.Changes)
	}
}

func TestActivityRecordsBashAndExact(t *testing.T) {
	s := apply(update(mainKey,
		prompt(0, "p"),
		toolUse(1, "b1", "Bash"), toolResult(4, "b1", false),
		toolUse(5, "r1", "Read"), toolResult(6, "r1", false), // not Bash: not recorded
		toolUse(7, "b2", "Bash"), // still running
		fileChange(8, "e1", "/repo/a.go", 1, 0),
	))
	want := []attribution.BashWindow{
		{Agent: mainKey, ToolID: "b1", Start: at(1), End: at(4)},
		{Agent: mainKey, ToolID: "b2", Start: at(7)},
	}
	got := s.Activity().Bash("/repo")
	if len(got) != len(want) {
		t.Fatalf("Bash = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Bash[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
	ex := s.Activity().Exact("/repo")
	if len(ex) != 1 || ex[0] != (attribution.ExactChange{Agent: mainKey, Path: "/repo/a.go", Time: at(8)}) {
		t.Errorf("Exact = %+v", ex)
	}

	// Interrupting the turn ends the call still running.
	s.Apply(update(mainKey, interrupt(9, tr.CauseUser)))
	if w := s.Activity().Bash("/repo")[1]; w.Running() || !w.End.Equal(at(9)) {
		t.Errorf("after interrupt: b2 = %+v, want ended at 9s", w)
	}
}

func TestActivityKeptUntilPruningStarts(t *testing.T) {
	old := update(mainKey, fileChange(0, "e1", "/repo/old.go", 1, 0))
	late := int((attribution.Keep + 2*pruneEvery) / time.Second)
	recent := update(mainKey, fileChange(late, "e2", "/repo/new.go", 1, 0))

	s := apply(old, recent, collector.Update{BackfillDone: true}, update(mainKey, prompt(late+1, "p")))
	if n := len(s.Activity().Exact("/repo")); n != 2 {
		t.Fatalf("before StartPruning: %d changes, want 2 (kept for startup matching)", n)
	}
	s.StartPruning()
	s.Apply(update(mainKey, prompt(late+2, "p")))
	ex := s.Activity().Exact("/repo")
	if len(ex) != 1 || ex[0].Path != "/repo/new.go" {
		t.Errorf("after StartPruning: Exact = %+v, want only new.go", ex)
	}
}
