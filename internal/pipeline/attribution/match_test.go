package attribution

import (
	"testing"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
)

var a3 = collector.AgentKey{SessionID: "s1", SubagentID: "x"}

// sec returns t0 plus n seconds.
func sec(n int) time.Time { return t0.Add(time.Duration(n) * time.Second) }

// act is one thing an agent did, for building test indexes.
type act struct {
	wt    string
	agent collector.AgentKey
	bash  string // Bash call ID; empty for a reported change
	path  string // reported change
	start int    // seconds; the report's time for a change
	end   int    // seconds; -1 while running
}

func bash(wt string, agent collector.AgentKey, id string, start, end int) act {
	return act{wt: wt, agent: agent, bash: id, start: start, end: end}
}

func exact(wt string, agent collector.AgentKey, path string, at int) act {
	return act{wt: wt, agent: agent, path: path, start: at}
}

func index(acts ...act) *Index {
	x := NewIndex()
	for _, a := range acts {
		if a.bash == "" {
			x.AddExact(a.wt, a.agent, a.path, sec(a.start))
			continue
		}
		x.StartBash(a.wt, a.agent, a.bash, sec(a.start))
		if a.end >= 0 {
			x.EndBash(a.agent, a.bash, sec(a.end))
		}
	}
	return x
}

// written is a change whose modification time is known.
func written(wt, path string, n int) Change {
	return Change{Worktree: wt, Path: path, Earliest: sec(n), Latest: sec(n)}
}

// between is a change known only to have happened in [from, to].
func between(wt, path string, from, to int) Change {
	return Change{Worktree: wt, Path: path, Earliest: sec(from), Latest: sec(to)}
}

func TestMatch(t *testing.T) {
	userOther := Result{Confidence: UserOther}
	exactBy := func(a collector.AgentKey) Result { return Result{Confidence: Exact, Agent: a} }
	probableBy := func(a collector.AgentKey) Result { return Result{Confidence: Probable, Agent: a} }

	tests := []struct {
		name   string
		acts   []act
		change Change
		want   Result
	}{
		{
			name:   "no activity in the worktree",
			change: written("/wt", "/wt/a.go", 10),
			want:   userOther,
		},
		// Exact.
		{
			name:   "reported just after the write",
			acts:   []act{exact("/wt", a1, "/wt/a.go", 12)},
			change: written("/wt", "/wt/a.go", 10),
			want:   exactBy(a1),
		},
		{
			name:   "reported too long after the write",
			acts:   []act{exact("/wt", a1, "/wt/a.go", 14)},
			change: written("/wt", "/wt/a.go", 10),
			want:   userOther,
		},
		{
			name:   "report of another file",
			acts:   []act{exact("/wt", a1, "/wt/b.go", 10)},
			change: written("/wt", "/wt/a.go", 10),
			want:   userOther,
		},
		{
			name: "two reports: the nearer wins",
			acts: []act{
				exact("/wt", a1, "/wt/a.go", 8),
				exact("/wt", a2, "/wt/a.go", 11),
			},
			change: written("/wt", "/wt/a.go", 10),
			want:   exactBy(a2),
		},
		{
			name: "a report beats a running Bash call",
			acts: []act{
				bash("/wt", a2, "b1", 0, -1),
				exact("/wt", a1, "/wt/a.go", 10),
			},
			change: written("/wt", "/wt/a.go", 10),
			want:   exactBy(a1),
		},
		// Probable.
		{
			name:   "during a Bash call",
			acts:   []act{bash("/wt", a1, "b1", 5, 15)},
			change: written("/wt", "/wt/a.go", 10),
			want:   probableBy(a1),
		},
		{
			name:   "just after a Bash call returned",
			acts:   []act{bash("/wt", a1, "b1", 5, 9)},
			change: written("/wt", "/wt/a.go", 10),
			want:   probableBy(a1),
		},
		{
			name:   "too long after a Bash call returned",
			acts:   []act{bash("/wt", a1, "b1", 5, 7)},
			change: written("/wt", "/wt/a.go", 10),
			want:   userOther,
		},
		{
			name:   "before a Bash call started",
			acts:   []act{bash("/wt", a1, "b1", 11, 20)},
			change: written("/wt", "/wt/a.go", 10),
			want:   userOther,
		},
		{
			name:   "during a Bash call still running",
			acts:   []act{bash("/wt", a1, "b1", 5, -1)},
			change: written("/wt", "/wt/a.go", 100),
			want:   probableBy(a1),
		},
		{
			name: "two Bash calls: the one started last wins",
			acts: []act{
				bash("/wt", a1, "b1", 0, 30),
				bash("/wt", a2, "b1", 8, 12),
			},
			change: written("/wt", "/wt/a.go", 10),
			want:   probableBy(a2),
		},
		{
			name: "two Bash calls started together: the smaller key wins",
			acts: []act{
				bash("/wt", a3, "b1", 5, 15),
				bash("/wt", a1, "b1", 5, 15),
			},
			change: written("/wt", "/wt/a.go", 10),
			want:   probableBy(a1),
		},
		// Worktrees.
		{
			name: "same file name in another worktree",
			acts: []act{
				exact("/wt2", a1, "/wt2/a.go", 10),
				bash("/wt2", a1, "b1", 5, 15),
			},
			change: written("/wt1", "/wt1/a.go", 10),
			want:   userOther,
		},
		{
			name: "two worktrees busy at once: each keeps its own",
			acts: []act{
				bash("/wt1", a1, "b1", 5, 15),
				bash("/wt2", a2, "b1", 8, 15),
			},
			change: written("/wt1", "/wt1/a.go", 10),
			want:   probableBy(a1),
		},
		// Time ranges.
		{
			name:   "deleted between scans, during a call that ended in the range",
			acts:   []act{bash("/wt", a1, "b1", 0, 3)},
			change: between("/wt", "/wt/a.go", 4, 60),
			want:   probableBy(a1),
		},
		{
			name:   "deleted between scans, after the call ended",
			acts:   []act{bash("/wt", a1, "b1", 0, 3)},
			change: between("/wt", "/wt/a.go", 10, 60),
			want:   userOther,
		},
		{
			name:   "already modified at startup: old write, report next to it",
			acts:   []act{exact("/wt", a1, "/wt/a.go", 3601)},
			change: written("/wt", "/wt/a.go", 3600),
			want:   exactBy(a1),
		},
		{
			name: "already modified at startup: the user wrote after the agent",
			acts: []act{exact("/wt", a1, "/wt/a.go", 100)},
			// The last write is the human's, an hour after the report.
			change: written("/wt", "/wt/a.go", 3700),
			want:   userOther,
		},
		{
			name: "already deleted at startup: any earlier report, latest wins",
			acts: []act{
				exact("/wt", a1, "/wt/a.go", 100),
				exact("/wt", a2, "/wt/a.go", 200),
			},
			change: Change{Worktree: "/wt", Path: "/wt/a.go", Latest: sec(3600)},
			want:   exactBy(a2),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Match(tt.change, index(tt.acts...)); got != tt.want {
				t.Errorf("Match = %+v, want %+v", got, tt.want)
			}
		})
	}
}
