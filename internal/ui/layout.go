package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Box-drawing pieces for panel borders.
const (
	hLine = "─"
	vLine = "│"
)

// panel draws a box exactly w cells wide and h lines tall. topLeft and
// topRight are set into the top edge and bottomLeft into the bottom edge.
// A right label that does not fit is dropped; a left label is truncated.
// Body lines are padded or truncated to the inner width, and the body is
// padded or cut to the inner height. It returns "" if the borders alone
// do not fit.
func panel(topLeft, topRight, bottomLeft, body string, w, h int) string {
	if w < 4 || h < 2 {
		return ""
	}
	inner := w - 4 // "│ " + content + " │"
	var lines []string
	if body != "" {
		lines = strings.Split(body, "\n")
	}

	rows := make([]string, 0, h)
	rows = append(rows, edge("┌", "┐", topLeft, topRight, w))
	side := borderStyle.Render(vLine)
	for i := range h - 2 {
		var line string
		if i < len(lines) {
			line = lines[i]
		}
		rows = append(rows, side+" "+fit(line, inner)+" "+side)
	}
	rows = append(rows, edge("└", "┘", bottomLeft, "", w))
	return strings.Join(rows, "\n")
}

// edge draws a horizontal border w cells wide between the corners lc and
// rc, with the left and right labels set into it.
func edge(lc, rc, left, right string, w int) string {
	inner := w - 2
	l, r := label(left), label(right)
	// Keep at least one line cell between the labels so they read apart.
	if r != "" && ansi.StringWidth(l)+ansi.StringWidth(r)+1 > inner {
		r = ""
	}
	if ansi.StringWidth(l) > inner {
		l = ansi.Truncate(l, inner, "…")
	}
	fill := inner - ansi.StringWidth(l) - ansi.StringWidth(r)
	return borderStyle.Render(lc) + l + borderStyle.Render(strings.Repeat(hLine, fill)) + r + borderStyle.Render(rc)
}

// label pads a border label with a space on each side, or returns "" for
// no label.
func label(s string) string {
	if s == "" {
		return ""
	}
	return " " + s + " "
}

// fit pads or truncates s to exactly w cells. s may contain ANSI styling.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", w-ansi.StringWidth(s))
}
