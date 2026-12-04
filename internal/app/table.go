package app

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/layout"
)

// The value pane draws a value.Table (a hash, a set, ...) as the keys list
// draws keys: a header row, then the rows with the selected one highlighted
// across the whole pane. j/k/g/G move the selection; what later tickets do to
// the selected element is theirs.
var (
	tableHead = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("241"))
	tableSel  = lipgloss.NewStyle().Reverse(true)
)

const columnGap = 2

// columnWidths is the width of every column but the last (which takes what is
// left): as wide as its widest cell or its title, up to a third of the pane,
// so the last column keeps its room.
func columnWidths(header []string, rows [][]string, inner int) []int {
	if len(header) < 2 {
		return nil
	}
	widths := make([]int, len(header)-1)
	for i := range widths {
		w := ansi.StringWidth(header[i])
		for _, r := range rows {
			w = max(w, ansi.StringWidth(r[i]))
		}
		widths[i] = min(w, max(8, inner/3))
	}
	return widths
}

// tableRow is one row's cells fitted to the columns.
func (v valueState) tableRow(cells []string) string {
	var b strings.Builder
	b.WriteString(" ")
	for i, c := range cells {
		if i == len(cells)-1 {
			b.WriteString(c)
			break
		}
		b.WriteString(layout.Fit(c, v.colW[i]) + strings.Repeat(" ", columnGap)) // colW has an entry for every column but the last
	}
	return b.String()
}

// moveSel is j/k/g/G on a table: the selection moves and the rows scroll to
// keep it in view. vis is how many rows fit under the header.
func (v valueState) moveSel(a keymap.Action, vis int) valueState {
	switch a {
	case keymap.ScrollDown:
		v.sel++
	case keymap.ScrollUp:
		v.sel--
	case keymap.ScrollTop:
		v.sel = 0
	case keymap.ScrollBottom:
		v.sel = len(v.cells) - 1
	}
	v.sel = max(0, min(v.sel, len(v.cells)-1))
	vis = max(1, vis)
	if v.sel < v.top {
		v.top = v.sel
	}
	if v.sel >= v.top+vis {
		v.top = v.sel - vis + 1
	}
	return v
}

// tableBody is the header and the visible rows: exactly lay.bodyH lines of
// lay.valueW cells.
func (v valueState) tableBody(lay screenLayout) []string {
	// v.colW is for lay.valueW: show and resize lay the columns out whenever
	// the window, the format or the width changes, so none is done per frame.
	vis := max(1, lay.bodyH-1)
	top := max(0, min(v.top, v.sel))
	top = max(top, v.sel-vis+1)
	lines := []string{tableHead.Render(layout.Fit(v.tableRow(v.table.Header()), lay.valueW))}
	for i := top; i < min(len(v.cells), top+vis); i++ {
		row := layout.Fit(v.tableRow(v.cells[i]), lay.valueW)
		if i == v.sel {
			row = tableSel.Render(row)
		}
		lines = append(lines, row)
	}
	return layout.Block(lines, lay.valueW, lay.bodyH)
}
