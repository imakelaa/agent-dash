package attribution

import (
	"testing"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
)

var (
	t0 = time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	a1 = collector.AgentKey{SessionID: "s1"}
	a2 = collector.AgentKey{SessionID: "s2"}
)

func at(d time.Duration) time.Time { return t0.Add(d) }

func TestConfidenceString(t *testing.T) {
	for c, want := range map[Confidence]string{
		Exact: "exact", Probable: "probable", UserOther: "user/other", 0: "Confidence(invalid)",
	} {
		if got := c.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", c, got, want)
		}
	}
}

func TestBashWindowLifecycle(t *testing.T) {
	x := NewIndex()
	x.StartBash("/wt", a1, "b1", at(0))
	x.StartBash("/wt", a1, "b1", at(0)) // duplicate line: ignored
	x.StartBash("/wt", a1, "b2", at(time.Second))
	x.StartBash("", a1, "b3", at(0)) // no worktree: ignored
	x.EndBash(a1, "b1", at(2*time.Second))
	x.EndBash(a1, "nope", at(2*time.Second)) // not running: ignored

	got := x.Bash("/wt")
	if len(got) != 2 {
		t.Fatalf("Bash = %+v, want 2 windows", got)
	}
	if got[0].Running() || !got[0].End.Equal(at(2*time.Second)) {
		t.Errorf("b1 = %+v, want ended at 2s", got[0])
	}
	if !got[1].Running() {
		t.Errorf("b2 = %+v, want running", got[1])
	}

	x.EndRunning(a1, at(5*time.Second))
	if w := x.Bash("/wt")[1]; w.Running() || !w.End.Equal(at(5*time.Second)) {
		t.Errorf("after EndRunning: b2 = %+v, want ended at 5s", w)
	}
}

func TestRemoveAgent(t *testing.T) {
	x := NewIndex()
	x.StartBash("/wt", a1, "b1", at(0))
	x.StartBash("/wt", a2, "b1", at(0))
	x.AddExact("/wt", a1, "/wt/a.go", at(0))
	x.AddExact("/wt", a2, "/wt/b.go", at(0))
	x.RemoveAgent(a1)

	if b := x.Bash("/wt"); len(b) != 1 || b[0].Agent != a2 {
		t.Errorf("Bash = %+v, want only a2's", b)
	}
	if e := x.Exact("/wt"); len(e) != 1 || e[0].Agent != a2 {
		t.Errorf("Exact = %+v, want only a2's", e)
	}
	// a1's call is gone, so starting it again records a new window.
	x.StartBash("/wt", a1, "b1", at(time.Minute))
	if n := len(x.Bash("/wt")); n != 2 {
		t.Errorf("after restart: %d windows, want 2", n)
	}
}

func TestPrune(t *testing.T) {
	now := at(2 * time.Hour)
	x := NewIndex()
	x.AddExact("/wt", a1, "/wt/old.go", now.Add(-Keep-time.Second))
	x.AddExact("/wt", a1, "/wt/new.go", now.Add(-time.Second))
	x.StartBash("/wt", a1, "ended-old", now.Add(-Keep-time.Minute))
	x.EndBash(a1, "ended-old", now.Add(-Keep-time.Second))
	x.StartBash("/wt", a1, "long-running", now.Add(-MaxRunning+time.Minute)) // a slow build: kept
	x.StartBash("/wt", a1, "crashed", now.Add(-MaxRunning-time.Minute))      // dropped
	x.AddExact("/gone", a1, "/gone/x.go", now.Add(-Keep-time.Hour))

	x.Prune(now)

	if e := x.Exact("/wt"); len(e) != 1 || e[0].Path != "/wt/new.go" {
		t.Errorf("Exact = %+v, want only new.go", e)
	}
	if b := x.Bash("/wt"); len(b) != 1 || b[0].ToolID != "long-running" {
		t.Errorf("Bash = %+v, want only long-running", b)
	}
	if _, ok := x.worktrees["/gone"]; ok {
		t.Error("an emptied worktree was kept")
	}
	if _, ok := x.running[callKey{a1, "crashed"}]; ok {
		t.Error("a dropped call is still marked running")
	}
}
