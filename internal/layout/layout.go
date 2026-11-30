// Package layout holds pure helpers for placing text on one terminal line.
package layout

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// gap is the least space kept between the two parts of a joined line.
const gap = 2

// JoinEnds puts left at the start of a line width columns wide and right at
// its end. Widths are screen columns (wide runes count two, escape codes
// none). When both do not fit (right is then kept at least two columns away from left), right is cut with an ellipsis, or dropped if
// fewer than two columns remain for it; left is cut only if it alone is too
// wide.
func JoinEnds(left, right string, width int) string {
	if width <= 0 {
		return ""
	}
	lw := ansi.StringWidth(left)
	if lw >= width {
		left = ansi.Truncate(left, width, "")
		return left + strings.Repeat(" ", width-ansi.StringWidth(left))
	}
	if ansi.StringWidth(right) > width-lw {
		room := width - lw - gap
		if room < 2 {
			right = ""
		} else {
			right = ansi.Truncate(right, room, "…")
		}
	}
	pad := width - lw - ansi.StringWidth(right)
	return left + strings.Repeat(" ", pad) + right
}
