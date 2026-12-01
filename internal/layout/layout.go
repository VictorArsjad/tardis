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

// MaxWidth is the widest line of a block, in screen columns.
func MaxWidth(lines []string) int {
	w := 0
	for _, l := range lines {
		w = max(w, ansi.StringWidth(l))
	}
	return w
}

// Wrap breaks text into lines at most width columns wide, at spaces (a word
// wider than the line is cut by columns). Runs of whitespace collapse. More
// than maxLines lines are cut: the last kept line ends with an ellipsis.
func Wrap(text string, width, maxLines int) []string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || width <= 0 || maxLines <= 0 {
		return nil
	}
	lines := strings.Split(ansi.Wrap(text, width, ""), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = ansi.Truncate(lines[maxLines-1], width-1, "") + "…"
	}
	return lines
}

// JoinBlocks puts a right block beside a left block: the right block starts
// gap columns after the widest left line, and each right line is cut to the
// width (with an ellipsis). A row with no right part has no trailing spaces.
// When the left block leaves no room, the right block is dropped.
func JoinBlocks(left, right []string, width, gap int) []string {
	lw := MaxWidth(left)
	room := width - lw - gap
	rows := max(len(left), len(right))
	out := make([]string, rows)
	for i := range out {
		var l, r string
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) && room >= 1 {
			r = ansi.Truncate(right[i], room, "…")
		}
		if r == "" {
			out[i] = l
			continue
		}
		out[i] = l + strings.Repeat(" ", lw-ansi.StringWidth(l)+gap) + r
	}
	return out
}
