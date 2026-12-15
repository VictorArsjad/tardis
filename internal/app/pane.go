package app

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/theme"
	"github.com/VictorArsjad/tardis/internal/value"
)

// pane is how the value pane shows one kind of window: a textPane for a
// value.TextWindow (a string), a tablePane for a value.Table (every other
// type). A pane is a value: its methods return the changed pane. valueState
// holds one and never asks which kind it is.
type pane interface {
	// reformat shows the window in f; manual is true once the user picked it
	// with f. note is set when f could not be honoured.
	reformat(f value.Format, manual bool) (pane, value.Note)
	// resize lays the pane out again for a w-wide pane.
	resize(w int) pane
	// width is the pane width the layout is for.
	width() int
	// scroll is j/k/g/G.
	scroll(a keymap.Action, lay screenLayout) pane
	// body is the window's content: exactly lay.bodyH lines of lay.valueW
	// cells. The window is not empty.
	body(lay screenLayout, sty theme.Styles) []string
	// selected is the row the selection is on, for what acts on an element
	// (tickets 16 and 17); ok is false when no row is selected, always for a
	// text pane.
	selected() (row int, ok bool)
	// place is where the view is: the selected row and the first row shown.
	place() position
	// placed puts the view at p, kept inside the window (an edit's re-read
	// puts the view back where it was, EDIT-11).
	placed(p position) pane
	// caveat is what the user should be told about the window, if anything.
	caveat() value.Caveat
}

// newPane makes the pane for a window, in format f, at its top. A window that
// is neither kind is a programming error: it panics.
func newPane(win value.Window, f value.Format, manual bool, w int) pane {
	switch x := win.(type) {
	case value.Table:
		return newTablePane(x, f, manual, w)
	case value.TextWindow:
		return newTextPane(x, f, w)
	}
	panic(fmt.Sprintf("app: window %T is neither a value.Table nor a value.TextWindow", win))
}

// textPane is the lines of a value.TextWindow wrapped to the pane, scrolled
// by row.
type textPane struct {
	win    value.TextWindow
	format value.Format
	lines  []string // win in the current format, not yet wrapped
	rows   []string // lines wrapped to w cells: what drawing and scrolling slice
	w      int
	top    int // first row shown
}

func newTextPane(t value.TextWindow, f value.Format, w int) pane {
	p := textPane{win: t, format: f}
	p.lines, _ = t.Lines(f)
	return p.wrap(w)
}

func (p textPane) reformat(f value.Format, manual bool) (pane, value.Note) {
	var note value.Note
	p.format = f
	p.lines, note = p.win.Lines(f)
	p.top = 0
	return p.wrap(p.w), note
}

func (p textPane) resize(w int) pane     { return p.wrap(w) }
func (p textPane) width() int            { return p.w }
func (p textPane) selected() (int, bool) { return 0, false }
func (p textPane) place() position       { return position{top: p.top} }

func (p textPane) placed(at position) pane {
	p.top = max(0, min(at.top, max(0, len(p.rows)-1)))
	return p
}
func (p textPane) caveat() value.Caveat { return value.Caveat{} }

// wrap wraps the lines to a pane w cells wide, with one blank cell on each
// side. It runs when the window or the format changes and when the width does
// (resize); drawing and scrolling only slice rows. Hex rows are not wrapped: a
// half row would not be readable.
func (p textPane) wrap(w int) textPane {
	inner := max(1, w-2)
	p.rows = p.rows[:0:0]
	for _, l := range p.lines {
		if p.format == value.Hex || l == "" {
			p.rows = append(p.rows, " "+l)
			continue
		}
		for _, part := range strings.Split(ansi.Hardwrap(l, inner, true), "\n") {
			p.rows = append(p.rows, " "+part)
		}
	}
	p.w = w
	return p
}

// rowsFor is the wrapped rows for a w-wide pane: the cache, which resize keeps
// current. If it is not (a path that skipped resize), it wraps again rather
// than draw a wrong width.
func (p textPane) rowsFor(w int) []string {
	if p.w != w {
		return p.wrap(w).rows
	}
	return p.rows
}

func (p textPane) scroll(a keymap.Action, lay screenLayout) pane {
	last := max(0, len(p.rowsFor(lay.valueW))-lay.bodyH)
	switch a {
	case keymap.ScrollDown:
		p.top++
	case keymap.ScrollUp:
		p.top--
	case keymap.ScrollTop:
		p.top = 0
	case keymap.ScrollBottom:
		p.top = last
	}
	p.top = max(0, min(p.top, last))
	return p
}

func (p textPane) body(lay screenLayout, _ theme.Styles) []string {
	rows := p.rowsFor(lay.valueW)
	top := max(0, min(p.top, len(rows)-lay.bodyH))
	return layout.Block(rows[top:], lay.valueW, lay.bodyH)
}
