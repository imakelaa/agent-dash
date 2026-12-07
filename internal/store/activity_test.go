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
}

func TestTurnEndEndsRunningBash(t *testing.T) {
	s := apply(update(mainKey, prompt(0, "p"), toolUse(1, "b1", "Bash"), interrupt(3, tr.CauseUser)))
	got := s.Activity().Bash("/repo")
	if len(got) != 1 || got[0].Running() || !got[0].End.Equal(at(3)) {
		t.Errorf("Bash = %+v, want one window ended at the interrupt", got)
	}
}

func TestResetForgetsActivity(t *testing.T) {
	s := apply(update(mainKey, toolUse(1, "b1", "Bash"), fileChange(2, "e1", "/repo/a.go", 1, 0)))
	u := update(mainKey)
	u.Reset = true
	s.Apply(u)
	if b, e := s.Activity().Bash("/repo"), s.Activity().Exact("/repo"); len(b)+len(e) != 0 {
		t.Errorf("after reset: Bash = %+v, Exact = %+v, want none", b, e)
	}
}

func TestActivityKeptUntilReadyThenPruned(t *testing.T) {
	old := update(mainKey, fileChange(0, "e1", "/repo/old.go", 1, 0))
	late := time.Duration(attribution.Keep + 2*pruneEvery)
	recent := update(mainKey, fileChange(int(late/time.Second), "e2", "/repo/new.go", 1, 0))

	s := apply(old, recent)
	if n := len(s.Activity().Exact("/repo")); n != 2 {
		t.Fatalf("during startup read: %d changes, want 2 (nothing pruned)", n)
	}
	s.Apply(collector.Update{BackfillDone: true})
	if n := len(s.Activity().Exact("/repo")); n != 2 {
		t.Fatalf("at BackfillDone: %d changes, want 2 (kept for startup matching)", n)
	}
	s.Apply(update(mainKey, prompt(int(late/time.Second)+1, "p")))
	ex := s.Activity().Exact("/repo")
	if len(ex) != 1 || ex[0].Path != "/repo/new.go" {
		t.Errorf("after the next update: Exact = %+v, want only new.go", ex)
	}
}
