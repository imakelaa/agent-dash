// Package pipeline turns coding agent activity on disk into snapshots for
// the dashboard. It finds the project's transcript directories (package
// resolver), watches and tails them (packages fswatch and collector),
// parses new transcript lines (package transcript) and folds the results
// into the live state (package store), which it publishes for the UI.
//
// Imports point one way: pipeline uses its sub-packages and store, never
// the reverse.
package pipeline

import (
	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
	"github.com/imakelaa/agent-dash/internal/store"
)

// maxBatch caps how many queued updates are applied before a snapshot is
// published, so a steady stream cannot hold back the UI indefinitely.
const maxBatch = 64

// Reduce applies updates to a new store.State and publishes snapshots to
// p. It returns when updates is closed, after publishing the final state.
// The goroutine that calls Reduce owns the State.
//
// The startup read is applied without publishing, then published once
// when it is done. After that, updates already queued are applied
// together (up to maxBatch) and published once.
func Reduce(updates <-chan collector.Update, p *store.Publisher) {
	reduce(updates, p.Publish)
}

// reduce is Reduce with the publish step injectable, for tests.
func reduce(updates <-chan collector.Update, publish func(*store.Snapshot)) {
	s := store.NewState()
	dirty := false // applied since the last publish
	for u := range updates {
		s.Apply(u)
		dirty = true
		if !s.Ready() {
			continue // still in the startup read
		}
		open := drain(s, updates)
		publish(s.Snapshot())
		dirty = false
		if !open {
			return
		}
	}
	// Closed during the startup read: publish what was applied, so it is
	// not lost.
	if dirty {
		publish(s.Snapshot())
	}
}

// drain applies up to maxBatch updates that are already queued, without
// waiting for more. It reports false if updates was closed.
func drain(s *store.State, updates <-chan collector.Update) bool {
	for range maxBatch {
		select {
		case u, ok := <-updates:
			if !ok {
				return false
			}
			s.Apply(u)
		default:
			return true
		}
	}
	return true
}
