package pipeline

import (
	"context"
	"testing"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
	"github.com/imakelaa/agent-dash/internal/pipeline/transcript"
	"github.com/imakelaa/agent-dash/internal/store"
)

// prompt is an update carrying one prompt from session's main agent.
func prompt(session string, backfill bool) collector.Update {
	return collector.Update{
		Source:   collector.Source{Agent: collector.AgentKey{SessionID: session}},
		Events:   []transcript.Event{{Kind: transcript.KindPrompt, Time: time.Unix(1, 0), Text: "p"}},
		Backfill: backfill,
	}
}

var backfillDone = collector.Update{BackfillDone: true}

// run feeds updates through a closed, pre-filled channel and returns every
// snapshot published, in order.
func run(updates ...collector.Update) []*store.Snapshot {
	ch := make(chan collector.Update, len(updates))
	for _, u := range updates {
		ch <- u
	}
	close(ch)
	var snaps []*store.Snapshot
	newReducer(context.Background(), func(s *store.Snapshot) { snaps = append(snaps, s) }, Options{}, 0).run(ch)
	return snaps
}

func TestBackfillPublishedOnce(t *testing.T) {
	snaps := run(prompt("s1", true), prompt("s2", true), prompt("s3", true), backfillDone)
	if len(snaps) != 1 {
		t.Fatalf("published %d snapshots, want 1", len(snaps))
	}
	if !snaps[0].Ready || len(snaps[0].Agents) != 3 {
		t.Errorf("snapshot Ready, agents = %t, %d, want true, 3", snaps[0].Ready, len(snaps[0].Agents))
	}
}

func TestQueuedUpdatesBatched(t *testing.T) {
	// All queued at once: drained together into one snapshot.
	snaps := run(backfillDone, prompt("s1", false), prompt("s2", false), prompt("s3", false))
	if len(snaps) != 1 || len(snaps[0].Agents) != 3 {
		t.Fatalf("published %d snapshots (last has %d agents), want 1 with 3", len(snaps), len(snaps[len(snaps)-1].Agents))
	}
}

func TestBatchCapped(t *testing.T) {
	updates := []collector.Update{backfillDone}
	for i := range maxBatch + 10 {
		updates = append(updates, prompt(string(rune('A'+i)), false))
	}
	snaps := run(updates...)
	if len(snaps) != 2 {
		t.Fatalf("published %d snapshots, want 2: one full batch, then the rest", len(snaps))
	}
	if n := len(snaps[1].Agents); n != maxBatch+10 {
		t.Errorf("final snapshot has %d agents, want %d", n, maxBatch+10)
	}
}

func TestClosedDuringBackfill(t *testing.T) {
	snaps := run(prompt("s1", true))
	if len(snaps) != 1 || snaps[0].Ready || len(snaps[0].Agents) != 1 {
		t.Fatalf("snapshots = %d, want 1 not-ready snapshot with the agent", len(snaps))
	}
	if snaps := run(); len(snaps) != 0 {
		t.Errorf("empty stream published %d snapshots, want 0", len(snaps))
	}
}

// TestReduceLive drives Reduce through a real Publisher, one live update
// at a time, as the collector would.
func TestReduceLive(t *testing.T) {
	ch := make(chan collector.Update) // unbuffered: each send waits for Reduce
	p := store.NewPublisher()
	done := make(chan struct{})
	go func() {
		Reduce(context.Background(), ch, p, Options{})
		close(done)
	}()

	ch <- prompt("s1", true)
	ch <- prompt("s2", true)
	// Reduce has applied s1 and taken s2; nothing may be published yet.
	if n := len(p.Load().Agents); n != 0 {
		t.Fatalf("published during startup read: %d agents", n)
	}

	ch <- backfillDone
	waitFor(t, p, func(s *store.Snapshot) bool { return s.Ready && len(s.Agents) == 2 })

	ch <- prompt("s3", false)
	waitFor(t, p, func(s *store.Snapshot) bool { return len(s.Agents) == 3 })

	close(ch)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Reduce did not return after the channel closed")
	}
}

// waitFor waits for a published snapshot that satisfies ok.
func waitFor(t *testing.T, p *store.Publisher, ok func(*store.Snapshot) bool) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for !ok(p.Load()) {
		select {
		case <-p.Updated():
		case <-timeout:
			t.Fatalf("timed out; last snapshot: Ready %t, %d agents", p.Load().Ready, len(p.Load().Agents))
		}
	}
}
