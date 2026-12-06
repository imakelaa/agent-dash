package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Box-drawing pieces for borders.
const (
	hLine = "─"
	vLine = "│"
)

// The screen is one frame split into horizontal bands by divider lines:
//
//	┌ title ──────────────── counts ┐
//	│ table                         │
//	├ collisions ──┬ timeline ──────┤
//	│ ...          │ ...            │
//	├ events ──────┴────────────────┤
//	│ ...                           │
//	└ footer ───────────────────────┘
//
// A band's content sits between "│ " and " │". A split band has a third
// border, " │ ", between its two columns.

// Widths taken by borders around band content.
const (
	frameSides = 4 // "│ " + " │"
	splitSides = 7 // "│ " + " │ " + " │"
)

// splitAt returns the column of the inner border in a band whose left
// content is lw cells wide: the "│" after "│ " + content + " ".
func splitAt(lw int) int { return lw + 3 }

// edge draws a horizontal border w cells wide between the corners lc and
// rc, with the left and right labels set into it. A right label that does
// not fit is dropped; a left label is truncated.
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

// divider draws a border line w cells wide between two bands. j is the
// column of an inner border to join (with jc, such as "┬" or "┼"), or -1
// for none. left labels the band below; right labels its right column
// and is set just after j.
func divider(w, j int, jc, left, right string) string {
	if j < 0 {
		return borderStyle.Render("├") + segment(left, w-2) + borderStyle.Render("┤")
	}
	return borderStyle.Render("├") + segment(left, j-1) + borderStyle.Render(jc) +
		segment(right, w-j-2) + borderStyle.Render("┤")
}

// segment is a stretch of border line w cells wide that starts with a
// label, truncated if needed.
func segment(s string, w int) string {
	l := label(s)
	if ansi.StringWidth(l) > w {
		l = ansi.Truncate(l, w, "…")
	}
	return l + borderStyle.Render(strings.Repeat(hLine, max(w-ansi.StringWidth(l), 0)))
}

// boxed returns exactly h lines of a full-width band: each line of body
// padded or truncated to w cells and set between side borders.
func boxed(body string, w, h int) []string {
	lines := bodyLines(body, h)
	side := borderStyle.Render(vLine)
	for i, l := range lines {
		lines[i] = side + " " + fit(l, w) + " " + side
	}
	return lines
}

// boxedSplit returns exactly h lines of a split band, with left and right
// bodies lw and rw cells wide.
func boxedSplit(left, right string, lw, rw, h int) []string {
	ls, rs := bodyLines(left, h), bodyLines(right, h)
	side := borderStyle.Render(vLine)
	out := make([]string, h)
	for i := range out {
		out[i] = side + " " + fit(ls[i], lw) + " " + side + " " + fit(rs[i], rw) + " " + side
	}
	return out
}

// bodyLines splits body into exactly h lines, cutting extra lines and
// adding empty ones.
func bodyLines(body string, h int) []string {
	var lines []string
	if body != "" {
		lines = strings.Split(body, "\n")
	}
	out := make([]string, h)
	copy(out, lines)
	return out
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
