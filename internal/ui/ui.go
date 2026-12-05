// Package ui implements the Bubble Tea terminal interface for agent-dash.
//
// The model reads finished snapshots from a SnapshotSource and never sees
// raw events. Everything shown is derived from the latest snapshot and the
// model's clock, which advances on a timer so idle status and "last
// active" times stay current without new events.
package ui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/imakelaa/agent-dash/internal/store"
)

// Options configures the dashboard.
type Options struct {
	// Project names the monitored project in the header, such as the
	// project folder's name.
	Project string
	// IdleAfter is how long an agent can be silent before it shows as
	// idle.
	IdleAfter time.Duration
}

// Model is the root Bubble Tea model for the dashboard.
type Model struct {
	src  SnapshotSource
	opts Options

	snap *store.Snapshot
	// now is the model's clock. View reads it instead of calling
	// time.Now, so rendering is deterministic for a given model.
	now time.Time

	width, height int // terminal size; zero until the first resize
}

// New returns a dashboard model that shows snapshots from src.
func New(src SnapshotSource, opts Options) Model {
	return Model{
		src:  src,
		opts: opts,
		snap: src.Load(),
		now:  time.Now(),
	}
}

// Init implements tea.Model. It starts waiting for snapshots.
func (m Model) Init() tea.Cmd {
	return waitForUpdate(m.src)
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case snapshotMsg:
		m.snap = msg.snap
		return m, waitForUpdate(m.src)

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		}
	}
	return m, nil
}

// View implements tea.Model.
func (m Model) View() tea.View {
	return tea.NewView(fmt.Sprintf("agent-dash: %d agents\n\npress q to quit\n", len(m.snap.Agents)))
}
