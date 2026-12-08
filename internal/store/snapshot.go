package store

import (
	"cmp"
	"slices"
	"sync/atomic"
)

// Snapshot is a read-only copy of the State at one moment. It shares no
// memory with the State, so the UI can read it from another goroutine
// while updates continue. Treat it as immutable: it may be read by several
// goroutines at once.
type Snapshot struct {
	// Agents are ordered by ID, so a session's subagents follow its main
	// agent. The UI applies its own sort.
	Agents []Agent
	// Ready reports whether the startup read was done when the snapshot
	// was taken. Until then, an empty Agents means "loading", not
	// "no agents".
	Ready bool
}

// Snapshot returns a deep copy of the state.
func (s *State) Snapshot() *Snapshot {
	snap := &Snapshot{Agents: make([]Agent, 0, len(s.agents)), Ready: s.ready}
	for _, a := range s.agents {
		snap.Agents = append(snap.Agents, a.clone())
	}
	slices.SortFunc(snap.Agents, func(x, y Agent) int {
		return cmp.Or(
			cmp.Compare(x.ID.SessionID, y.ID.SessionID),
			cmp.Compare(x.ID.SubagentID, y.ID.SubagentID),
		)
	})
	return snap
}

// clone returns a copy of a that shares no mutable memory with it.
func (a *Agent) clone() Agent {
	c := *a
	c.Files = make(map[string]*FileStat, len(a.Files))
	for path, f := range a.Files {
		// fc shares f's Edits: they are only appended to, and the copy
		// never reads past its own length, so copying them is not needed.
		fc := *f
		c.Files[path] = &fc
	}
	c.Tools = slices.Clone(a.Tools)
	return c
}

// Publisher hands snapshots from the goroutine that owns the State to the
// UI. Publish replaces the current snapshot and pings Updated; Load
// returns the latest. It is safe for concurrent use.
type Publisher struct {
	cur    atomic.Pointer[Snapshot]
	notify chan struct{}
}

// NewPublisher returns a Publisher holding an empty, not-ready snapshot,
// so Load never returns nil.
func NewPublisher() *Publisher {
	p := &Publisher{notify: make(chan struct{}, 1)}
	p.cur.Store(&Snapshot{})
	return p
}

// Publish makes snap the current snapshot and signals Updated. It never
// blocks: if the reader has not taken the previous signal, the two merge,
// and the reader loads only the newest snapshot. snap must not be
// modified afterwards.
func (p *Publisher) Publish(snap *Snapshot) {
	p.cur.Store(snap)
	select {
	case p.notify <- struct{}{}:
	default: // a signal is already pending
	}
}

// Load returns the current snapshot.
func (p *Publisher) Load() *Snapshot { return p.cur.Load() }

// Updated receives a value after one or more Publish calls since the last
// receive. Call Load to get the snapshot.
func (p *Publisher) Updated() <-chan struct{} { return p.notify }
