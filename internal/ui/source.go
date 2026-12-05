package ui

import (
	"time"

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

// tickMsg is the once-a-second clock that keeps "last active" times,
// sparklines and idle status current when no new snapshot arrives.
type tickMsg time.Time

// tick returns a command that delivers the next tickMsg at the turn of the
// next wall-clock second, so every "seconds ago" value steps together.
// Update starts the next tick after each delivery.
func tick() tea.Cmd {
	return tea.Every(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// waitForUpdate returns a command that blocks until src signals a new
// snapshot, then delivers it. Update starts the next wait after each
// delivery, so exactly one wait is pending at a time.
func waitForUpdate(src SnapshotSource) tea.Cmd {
	return func() tea.Msg {
		<-src.Updated()
		return snapshotMsg{snap: src.Load()}
	}
}
