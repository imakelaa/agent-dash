package ui

import (
	"image/color"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/imakelaa/agent-dash/internal/pipeline/attribution"
	"github.com/imakelaa/agent-dash/internal/store"
)

// Colours come from the terminal's 16-colour palette, so they follow the
// user's theme. Bubble Tea downsamples or drops them (NO_COLOR) to suit
// the terminal.
var (
	colorDim    = lipgloss.Color("8")
	colorGreen  = lipgloss.Color("2")
	colorRed    = lipgloss.Color("1")
	colorYellow = lipgloss.Color("3")
	colorCyan   = lipgloss.Color("6")

	// colorMarker is ultramarine blue. It is a fixed colour, not a
	// palette slot, chosen mid-bright so it reads on light and dark
	// backgrounds alike.
	colorMarker = lipgloss.Color("#4166F5")
)

// Text styles shared across the screen.
var (
	borderStyle = lipgloss.NewStyle().Foreground(colorDim)
	titleStyle  = lipgloss.NewStyle().Bold(true)
	dimStyle    = lipgloss.NewStyle().Foreground(colorDim)
	keyStyle    = lipgloss.NewStyle().Bold(true)

	headerStyle   = lipgloss.NewStyle().Foreground(colorDim).Bold(true)
	selectedStyle = lipgloss.NewStyle().Reverse(true)
	addedStyle    = lipgloss.NewStyle().Foreground(colorGreen)
	removedStyle  = lipgloss.NewStyle().Foreground(colorRed)
	failStyle     = lipgloss.NewStyle().Foreground(colorRed)
	groupStyle    = lipgloss.NewStyle().Bold(true)
	chipStyle     = lipgloss.NewStyle().Foreground(colorYellow)
	warnStyle     = lipgloss.NewStyle().Foreground(colorYellow)
	markerStyle   = lipgloss.NewStyle().Foreground(colorMarker)
)

// userOtherMarker leads the user/other row's AGENT cell, so the row
// stands out even where the background band is unavailable.
const userOtherMarker = "▎"

// confidenceStyles colours each attribution label in the files list.
var confidenceStyles = map[attribution.Confidence]lipgloss.Style{
	attribution.Exact:     lipgloss.NewStyle().Foreground(colorGreen),
	attribution.Probable:  lipgloss.NewStyle().Foreground(colorYellow),
	attribution.UserOther: lipgloss.NewStyle().Foreground(colorCyan),
}

// statusStyles colours each status wherever it is shown.
var statusStyles = map[store.Status]lipgloss.Style{
	store.Active:  lipgloss.NewStyle().Foreground(colorGreen),
	store.Errored: lipgloss.NewStyle().Foreground(colorRed),
	store.Done:    lipgloss.NewStyle().Foreground(colorCyan),
	store.Idle:    dimStyle,
}

// bandShift is how far the user/other row's background moves away from
// the terminal's: enough to read as a band, little enough to stay quiet.
const bandShift = 0.07

// bandColor returns the user/other row's background: the terminal's own
// background nudged lighter on a dark theme and darker on a light one,
// so the band suits whatever theme the user runs.
func bandColor(bg tea.BackgroundColorMsg) color.Color {
	if bg.IsDark() {
		return lipgloss.Lighten(bg.Color, bandShift)
	}
	return lipgloss.Darken(bg.Color, bandShift)
}
