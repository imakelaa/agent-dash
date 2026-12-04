// Package ui implements the Bubble Tea terminal interface for agent-dash.
package ui

import tea "charm.land/bubbletea/v2"

// Model is the root Bubble Tea model for the dashboard.
type Model struct{}

// New returns the initial dashboard model.
func New() Model { return Model{} }

// Init implements tea.Model.
func (m Model) Init() tea.Cmd { return nil }

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		switch key.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		}
	}
	return m, nil
}

// View implements tea.Model.
func (m Model) View() tea.View {
	return tea.NewView("agent-dash: no agents yet\n\npress q to quit\n")
}
