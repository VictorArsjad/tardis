// Package layout holds pure helpers for placing text on one terminal line.
package layout

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// MaxWidth is the widest line of a block, in screen columns.
func MaxWidth(lines []string) int {
	w := 0
	for _, l := range lines {
		w = max(w, ansi.StringWidth(l))
	}
	return w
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

// TopBorder is the top line of a frame width columns wide: a corner, each
// title as "─ title ─", a fill of ─ and the other corner. Widths are screen
// columns. When the titles do not fit, the one that crosses the edge is cut
// with an ellipsis, and the ones after it are dropped.
func TopBorder(width int, titles ...string) string {
	if width < 2 {
		return strings.Repeat("─", max(width, 0))
	}
	const chrome = 4 // "─ " before a title and " ─" after it
	var b strings.Builder
	b.WriteString("╭")
	used := 1
	for _, t := range titles {
		room := width - 1 - used // keep the closing corner
		if room-chrome < 1 {
			break
		}
		if ansi.StringWidth(t)+chrome > room {
			t = ansi.Truncate(t, room-chrome, "…")
		}
		b.WriteString("─ " + t + " ─")
		used += ansi.StringWidth(t) + chrome
	}
	b.WriteString(strings.Repeat("─", width-1-used))
	b.WriteString("╮")
	return b.String()
}
