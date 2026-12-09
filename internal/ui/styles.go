package ui

import (
	"image/color"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/imakelaa/agent-dash/internal/pipeline/attribution"
	"github.com/imakelaa/agent-dash/internal/store"
)

// Colours mostly come from the terminal's 16-colour palette, so they
// follow the user's theme; the few fixed colours below say why. Bubble
// Tea downsamples or drops them all (NO_COLOR) to suit the terminal.
var (
	colorDim = lipgloss.Color("8")
	// colorGreen is forest green, a fixed colour: many themes' green
	// sits too close to their yellow (idle) to tell apart at a glance.
	colorGreen   = lipgloss.Color("#228B22")
	colorRed     = lipgloss.Color("1")
	colorYellow  = lipgloss.Color("3")
	colorCyan    = lipgloss.Color("6")
	colorMagenta = lipgloss.Color("5")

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
	chipStyle     = lipgloss.NewStyle().Foreground(colorYellow)
	warnStyle     = lipgloss.NewStyle().Foreground(colorYellow)
	markerStyle   = lipgloss.NewStyle().Foreground(colorMarker)
	hunkStyle     = lipgloss.NewStyle().Foreground(colorCyan)
)

// rowMarker leads every row's AGENT cell, coloured by the row's status
// (see statusStyles) so each agent's state shows at the left edge. The
// user/other row has no status and takes markerStyle, so it stands out
// even where the background band is unavailable.
const rowMarker = "▎"

// confidenceStyles colours each attribution label in the files list.
var confidenceStyles = map[attribution.Confidence]lipgloss.Style{
	attribution.Exact:     lipgloss.NewStyle().Foreground(colorGreen),
	attribution.Probable:  lipgloss.NewStyle().Foreground(colorYellow),
	attribution.UserOther: lipgloss.NewStyle().Foreground(colorCyan),
}

// statusStyles colours each status wherever it is shown: the row
// marker, the STATUS column, the detail view and the summary line.
var statusStyles = map[store.Status]lipgloss.Style{
	store.Waiting: lipgloss.NewStyle().Foreground(colorMagenta),
	store.Active:  lipgloss.NewStyle().Foreground(colorCyan),
	store.Errored: lipgloss.NewStyle().Foreground(colorRed),
	store.Done:    lipgloss.NewStyle().Foreground(colorGreen),
	store.Idle:    lipgloss.NewStyle().Foreground(colorYellow),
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
