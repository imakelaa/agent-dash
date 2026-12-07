package pipeline

import (
	"context"
	"testing"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/attribution"
	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
	tr "github.com/imakelaa/agent-dash/internal/pipeline/transcript"
	"github.com/imakelaa/agent-dash/internal/store"
)

// fakeScanner sends whatever the test feeds it and records Notify calls.
type fakeScanner struct {
	feed chan []attribution.Change
	busy chan bool
}

func (f *fakeScanner) Run(ctx context.Context, out chan<- []attribution.Change) {
	for {
		select {
		case cs := <-f.feed:
			select {
			case out <- cs:
			case <-ctx.Done():
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

func (f *fakeScanner) Notify(busy bool) {
	select {
	case f.busy <- busy:
	default:
	}
}

const wt = "/repo"

var (
	agent = collector.AgentKey{SessionID: "s1"}
	// t0 is in the recent past, so the timeline below ends just before
	// now: Busy compares the agent's last activity with the wall clock.
	t0 = time.Now().Add(-4100 * time.Second).Truncate(time.Second)
)

func sec(n int) time.Time { return t0.Add(time.Duration(n) * time.Second) }

// events is an update from agent's transcript in wt.
func events(backfill bool, es ...tr.Event) collector.Update {
	return collector.Update{
		Source:   collector.Source{Agent: agent, Worktree: wt},
		Events:   es,
		Backfill: backfill,
	}
}

func edit(n int, path string) tr.Event {
	return tr.Event{Kind: tr.KindFileChange, Time: sec(n), ToolID: "e", Path: path, Added: 1}
}

// disk is a change seen on disk with a known modification time.
func disk(n int, path string) attribution.Change {
	return attribution.Change{Worktree: wt, Path: path, Earliest: sec(n), Latest: sec(n), Added: 1}
}

// file returns the label key's agent has on path, or 0.
func file(s *store.Snapshot, key collector.AgentKey, path string) attribution.Confidence {
	for _, a := range s.Agents {
		if a.ID == key {
			if f, ok := a.Files[path]; ok {
				return f.Confidence
			}
		}
	}
	return 0
}

func TestAttribution(t *testing.T) {
	sc := &fakeScanner{feed: make(chan []attribution.Change), busy: make(chan bool, 8)}
	opts := Options{NewScanner: func(string) Scanner { return sc }}
	ch := make(chan collector.Update)
	p := store.NewPublisher()
	done := make(chan struct{})
	go func() {
		newReducer(context.Background(), p.Publish, opts, 300*time.Millisecond).run(ch)
		close(done)
	}()
	user := store.UserOtherKey(wt)

	// Startup: the agent edited old.go an hour ago; the human edited
	// hand.go. Both are on disk before the startup read ends.
	ch <- events(true, edit(0, "/repo/old.go"))
	sc.feed <- []attribution.Change{disk(0, "/repo/old.go"), disk(0, "/repo/hand.go")}
	ch <- collector.Update{BackfillDone: true}
	waitFor(t, p, func(s *store.Snapshot) bool { return file(s, user, "/repo/hand.go") != 0 })
	if got := file(p.Load(), user, "/repo/old.go"); got != 0 {
		t.Errorf("old.go is under user/other (%v); the agent reported it", got)
	}

	// Live: new.go is seen on disk before the transcript line reporting
	// it; built.bin is written while a Bash call runs; late.txt comes
	// after the call ended, with no agent activity.
	sc.feed <- []attribution.Change{disk(3600, "/repo/new.go")}
	ch <- events(false,
		tr.Event{Kind: tr.KindPrompt, Time: sec(3599), Text: "p"},
		edit(3601, "/repo/new.go"),
		tr.Event{Kind: tr.KindToolUse, Time: sec(3610), ToolID: "b1", Tool: "Bash"},
		tr.Event{Kind: tr.KindToolResult, Time: sec(3612), ToolID: "b1"},
	)
	sc.feed <- []attribution.Change{disk(3611, "/repo/built.bin"), disk(4000, "/repo/late.txt")}

	// Changes are matched in order, so late.txt arriving means the
	// others have been matched too.
	waitFor(t, p, func(s *store.Snapshot) bool { return file(s, user, "/repo/late.txt") != 0 })
	s := p.Load()
	if got := file(s, user, "/repo/new.go"); got != 0 {
		t.Errorf("new.go is under user/other (%v); its report arrived within Grace", got)
	}
	if got := file(s, agent, "/repo/built.bin"); got != attribution.Probable {
		t.Errorf("built.bin on the agent = %v, want probable", got)
	}

	// The live update reached the scanner, with the agent mid-turn.
	select {
	case busy := <-sc.busy:
		if !busy {
			t.Error("Notify(false), want busy: the agent is mid-turn")
		}
	default:
		t.Error("the scanner was not notified of live activity")
	}

	close(ch)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the reducer did not stop")
	}
}
