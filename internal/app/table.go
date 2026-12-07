package app

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/value"
)

// The table pane's look: the header bold and grey, the selected row reversed
// across the whole pane, as in the keys list.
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

// tablePane is how the value pane shows a value.Table (a hash, a set, a list,
// a sorted set): a header row, then the rows with the selected one highlighted
// across the whole pane. j/k/g/G move the selection; what later tickets do to
// the selected element is theirs (selected says which it is). It is a pane
// (see pane.go).
type tablePane struct {
	tab   value.Table
	cells [][]string // the rows' cell texts in the current format
	colW  []int      // the width of each column but the last, for w
	w     int        // the pane width the columns are laid out for
	sel   int        // selected row
	top   int        // first row shown
}

// newTablePane lays t out in format f for a w-wide pane, at its first row.
func newTablePane(t value.Table, f value.Format, manual bool, w int) pane {
	p := tablePane{tab: t}
	p.cells, _ = t.Cells(f, manual)
	return p.resize(w)
}

func (p tablePane) resize(w int) pane {
	p.colW, p.w = columnWidths(p.tab.Header(), p.cells, max(1, w-2)), w
	return p
}

func (p tablePane) reformat(f value.Format, manual bool) (pane, value.Note) {
	var note value.Note
	p.cells, note = p.tab.Cells(f, manual) // the selected row stays where it is
	return p.resize(p.w), note
}

func (p tablePane) width() int { return p.w }

func (p tablePane) selected() (int, bool) { return p.sel, len(p.cells) > 0 }
func (p tablePane) place() position       { return position{sel: p.sel, top: p.top} }

func (p tablePane) placed(at position) pane {
	p.sel = max(0, min(at.sel, len(p.cells)-1))
	p.top = max(0, min(at.top, p.sel))
	return p
}

func (p tablePane) caveat() value.Caveat  { return p.tab.Caveat() }

// tableRow is one row's cells fitted to the columns.
func (p tablePane) tableRow(cells []string) string {
	var b strings.Builder
	b.WriteString(" ")
	for i, c := range cells {
		if i == len(cells)-1 {
			b.WriteString(c)
			break
		}
		b.WriteString(layout.Fit(c, p.colW[i]) + strings.Repeat(" ", columnGap)) // colW has an entry for every column but the last
	}
	return b.String()
}

// scroll is j/k/g/G on a table: the selection moves and the rows scroll to
// keep it in view.
func (p tablePane) scroll(a keymap.Action, lay screenLayout) pane {
	vis := lay.bodyH - 1 // the header takes a row

	switch a {
	case keymap.ScrollDown:
		p.sel++
	case keymap.ScrollUp:
		p.sel--
	case keymap.ScrollTop:
		p.sel = 0
	case keymap.ScrollBottom:
		p.sel = len(p.cells) - 1
	}
	p.sel = max(0, min(p.sel, len(p.cells)-1))
	vis = max(1, vis)
	if p.sel < p.top {
		p.top = p.sel
	}
	if p.sel >= p.top+vis {
		p.top = p.sel - vis + 1
	}
	return p
}

// body is the header and the visible rows: exactly lay.bodyH lines of
// lay.valueW cells.
func (p tablePane) body(lay screenLayout) []string {
	// p.colW is for lay.valueW: show and resize lay the columns out whenever
	// the window, the format or the width changes, so none is done per frame.
	vis := max(1, lay.bodyH-1)
	top := max(0, min(p.top, p.sel))
	top = max(top, p.sel-vis+1)
	lines := []string{tableHead.Render(layout.Fit(p.tableRow(p.tab.Header()), lay.valueW))}
	for i := top; i < min(len(p.cells), top+vis); i++ {
		row := layout.Fit(p.tableRow(p.cells[i]), lay.valueW)
		if i == p.sel {
			row = tableSel.Render(row)
		}
		lines = append(lines, row)
	}
	return layout.Block(lines, lay.valueW, lay.bodyH)
}
