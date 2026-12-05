package ui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/imakelaa/agent-dash/internal/store"
)

// SnapshotSource supplies the agent snapshots the dashboard shows.
// *store.Publisher implements it.
type SnapshotSource interface {
	// Load returns the newest snapshot. It never returns nil.
	Load() *store.Snapshot
	// Updated receives a value when a newer snapshot is ready. Several
	// publishes may be merged into one signal.
	Updated() <-chan struct{}
}

// snapshotMsg carries a newly published snapshot into Update.
type snapshotMsg struct{ snap *store.Snapshot }

// waitForUpdate returns a command that blocks until src signals a new
// snapshot, then delivers it. Update starts the next wait after each
// delivery, so exactly one wait is pending at a time.
func waitForUpdate(src SnapshotSource) tea.Cmd {
	return func() tea.Msg {
		<-src.Updated()
		return snapshotMsg{snap: src.Load()}
	}
}
