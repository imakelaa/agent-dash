package store

import (
	"sync"
	"testing"

	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
)

func TestSnapshotOrderAndReady(t *testing.T) {
	other := collector.AgentKey{SessionID: "s0"}
	s := apply(
		update(subKey, prompt(0, "sub")),
		update(mainKey, prompt(0, "main")),
		update(other, prompt(0, "other")),
		collector.Update{BackfillDone: true},
	)
	snap := s.Snapshot()
	if !snap.Ready {
		t.Error("Ready = false after BackfillDone")
	}
	var got []collector.AgentKey
	for _, a := range snap.Agents {
		got = append(got, a.ID)
	}
	want := []collector.AgentKey{other, mainKey, subKey}
	if len(got) != len(want) {
		t.Fatalf("IDs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("IDs = %v, want %v", got, want)
		}
	}
}

func TestSnapshotIsDeepCopy(t *testing.T) {
	s := apply(update(mainKey,
		prompt(0, "p"),
		toolUse(1, "t1", "Edit"),
		fileChange(2, "t1", "/repo/a.go", 3, 1),
	))
	snap := s.Snapshot()

	// Change everything the snapshot holds a reference to.
	s.Apply(update(mainKey,
		toolResult(2, "t1", true),                // mutates Tools[0] in place
		fileChange(3, "t2", "/repo/a.go", 10, 0), // mutates *Files["/repo/a.go"]
		fileChange(3, "t2", "/repo/b.go", 1, 0),  // adds to the Files map
	))

	a := snap.Agents[0]
	if a.Tools[0].Outcome != Pending {
		t.Errorf("snapshot tool outcome = %v, want Pending", a.Tools[0].Outcome)
	}
	if f := *a.Files["/repo/a.go"]; f.Added != 3 || f.Changes != 1 || len(f.Edits) != 1 {
		t.Errorf("snapshot a.go = %+v, want the old counts", f)
	}
	if len(a.Files) != 1 || a.Added != 3 || a.CurrentTool != "Edit" {
		t.Errorf("snapshot changed: Files %d, Added %d, CurrentTool %q", len(a.Files), a.Added, a.CurrentTool)
	}
}

// TestSnapshotConcurrentRead runs under -race: the UI reads a published
// snapshot while the owner keeps applying updates.
func TestSnapshotConcurrentRead(t *testing.T) {
	s := NewState()
	p := NewPublisher()
	s.Apply(update(mainKey, prompt(0, "p")))
	p.Publish(s.Snapshot())

	var wg sync.WaitGroup
	wg.Go(func() {
		for range 200 {
			for _, a := range p.Load().Agents {
				_ = a.Status(at(0), 0)
				for _, f := range a.Files {
					_ = f.Added
				}
				for _, c := range a.Tools {
					_ = c.Outcome
				}
			}
		}
	})
	for i := range 200 {
		id := string(rune('a' + i%26))
		s.Apply(update(mainKey,
			toolUse(i, id, "Edit"),
			toolResult(i, id, false),
			fileChange(i, id, "/repo/a.go", 1, 0),
		))
		p.Publish(s.Snapshot())
	}
	wg.Wait()
}

func TestPublisher(t *testing.T) {
	p := NewPublisher()
	if snap := p.Load(); snap == nil || snap.Ready || len(snap.Agents) != 0 {
		t.Fatalf("initial Load = %+v, want empty and not ready", snap)
	}
	select {
	case <-p.Updated():
		t.Fatal("signal before any Publish")
	default:
	}

	// Two publishes before the reader looks: one signal, newest snapshot.
	p.Publish(&Snapshot{})
	newest := &Snapshot{Ready: true}
	p.Publish(newest) // must not block
	select {
	case <-p.Updated():
	default:
		t.Fatal("no signal after Publish")
	}
	select {
	case <-p.Updated():
		t.Fatal("second signal: publishes should merge")
	default:
	}
	if p.Load() != newest {
		t.Error("Load did not return the newest snapshot")
	}
}
