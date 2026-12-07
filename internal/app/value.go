package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/keys"
	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/value"
)

// valueState is what the value pane shows of the open key. It talks to a
// value.Window and knows nothing of the key's type: a new type adds a reader
// in package value, not code here. Every read it starts carries gen, and a
// reply whose gen is no longer the current one is dropped: the user left the
// key, or opened another, while it was in flight.
type valueState struct {
	gen     int
	loading bool         // a read is in flight
	info    value.Info   // TYPE and TTL as of the open; ticket 13 re-reads the TTL
	win     value.Window // the page shown; nil until read, and for types without a reader yet
	format  value.Format // the format shown
	manual  bool         // the user picked the format with f: a new window keeps it
	lines   []string     // win in the current format, not yet wrapped
	rows    []string     // lines wrapped to rowsW cells: what View and scrolling slice
	rowsW   int
	top     int // first row shown

	// A window that is a value.Table (hash, set, ...) is cells in columns
	// with a selected row, not lines to wrap: see table.go.
	table value.Table
	cells [][]string // the rows' cell texts in the current format
	colW  []int      // the width of each column but the last, for rowsW
	sel   int        // selected row
}

// valueOpenedMsg is the reply to opening a key.
type valueOpenedMsg struct {
	gen int
	key string
	o   value.Opened
	err error
}

// valueMoreMsg is the reply to m: the next window, or why there is none.
type valueMoreMsg struct {
	gen int
	w   value.Window
	err error
}

// openValue reads the key the value pane just opened. The list row may be
// stale, so TYPE decides what the key is now.
func openValue(exec executor.Executor, gen int, key string) tea.Cmd {
	return func() tea.Msg {
		o, err := value.Open(context.Background(), exec, key)
		return valueOpenedMsg{gen: gen, key: key, o: o, err: err}
	}
}

func moreValue(exec executor.Executor, gen int, key string, w value.Window) tea.Cmd {
	return func() tea.Msg {
		next, err := w.Next(context.Background(), exec, key)
		return valueMoreMsg{gen: gen, w: next, err: err}
	}
}

// closeValue forgets the open key's state; replies still in flight are
// dropped when they arrive.
func (m Model) closeValue() Model {
	m.val = valueState{gen: m.val.gen + 1}
	return m
}

// opened is the reply to opening a key (VIEW-1, VIEW-12).
func (m Model) opened(rep valueOpenedMsg) (Model, tea.Cmd) {
	if rep.gen != m.val.gen || !m.nav.deep() {
		return m, nil
	}
	m.val.loading = false
	o := rep.o
	switch {
	case rep.err != nil:
		m.nav = m.nav.pop()
		return m.Show(msg.ReadFailed(rep.err))
	case o.Info.Gone():
		m.nav = m.nav.pop()
		return m.Show(msg.KeyGone(rep.key))
	case !keys.Supported(o.Info.Type):
		m.nav = m.nav.pop()
		return m.Show(msg.Unsupported(rep.key))
	}
	m.nav = m.nav.withEntry(keys.Entry{Name: rep.key, Type: o.Info.Type, TTL: o.Info.TTL, TTLKnown: true})
	m.val.info = o.Info
	if o.Window == nil { // a type whose reader comes later: the placeholder, with fresh facts
		return m, nil
	}
	m.val.win = o.Window
	return m.show().caveat()
}

// caveat tells the user what a table window is not: partial, or empty with
// more to read. Other windows have nothing to say.
func (m Model) caveat() (Model, tea.Cmd) {
	if m.val.table == nil || m.val.table.Caveat().Kind == value.CaveatNone {
		return m, nil
	}
	return m.Show(msg.WindowCaveat(m.val.table.Caveat()))
}

// show renders the window in the format the user chose, or the one it
// detects on its own, and starts at its top.
func (m Model) show() Model {
	v := m.val
	if !v.manual {
		v.format = v.win.Detect()
	}
	v.top, v.sel = 0, 0
	if v.table, _ = v.win.(value.Table); v.table != nil {
		v.cells, _ = v.table.Cells(v.format, v.manual)
	} else {
		v.lines, _ = v.win.Lines(v.format)
	}
	m.val = v.rewrap(m.layout().valueW)
	return m
}

// moved is the reply to m.
func (m Model) moved(rep valueMoreMsg) (Model, tea.Cmd) {
	if rep.gen != m.val.gen || !m.nav.deep() {
		return m, nil
	}
	m.val.loading = false
	switch {
	case errors.Is(rep.err, value.ErrEnd):
		m.val.win = rep.w // it may know the value is shorter than it thought
		return m.Show(msg.EndOfValue())
	case rep.err != nil:
		return m.Show(msg.ReadFailed(rep.err))
	}
	m.val.win = rep.w
	return m.show().caveat()
}

// valueAct routes the value pane's keys, one method each.
func (m Model) valueAct(a keymap.Action) (Model, tea.Cmd) {
	switch a {
	case keymap.ScrollDown, keymap.ScrollUp, keymap.ScrollTop, keymap.ScrollBottom:
		return m.scroll(a), nil
	case keymap.CycleFormat:
		return m.cycleFormat()
	case keymap.ValueMore:
		return m.loadMore()
	}
	return m, nil
}

// cycleFormat is f: show the same window in the next format. It reads nothing.
func (m Model) cycleFormat() (Model, tea.Cmd) {
	if m.val.win == nil {
		return m, nil
	}
	m.val.format, m.val.manual = m.val.format.Next(), true
	var note value.Note
	if m.val.table != nil { // the selected row stays where it is
		m.val.cells, note = m.val.table.Cells(m.val.format, true)
	} else {
		m.val.lines, note = m.val.win.Lines(m.val.format)
		m.val.top = 0
	}
	m.val = m.val.rewrap(m.layout().valueW)
	if note != value.NoteNone {
		return m.Show(msg.FormatNote(note))
	}
	return m, nil
}

// loadMore is m: read the page after the one shown, which replaces it.
func (m Model) loadMore() (Model, tea.Cmd) {
	w := m.val.win
	switch {
	case w == nil || m.val.loading:
		return m, nil
	case !w.More():
		return m.Show(msg.EndOfValue())
	}
	m.val.loading = true
	return m, moreValue(m.exec, m.val.gen, m.nav.top().entry.Name, w)
}

// scroll moves the value by one row, or to its top or bottom (j/k/g/G, as in
// every other list).
func (m Model) scroll(a keymap.Action) Model {
	lay := m.layout()
	if m.val.table != nil {
		m.val = m.val.moveSel(a, lay.bodyH-1) // the header takes a row
		return m
	}
	last := max(0, len(m.val.rowsFor(lay.valueW))-lay.bodyH)
	switch a {
	case keymap.ScrollDown:
		m.val.top++
	case keymap.ScrollUp:
		m.val.top--
	case keymap.ScrollTop:
		m.val.top = 0
	case keymap.ScrollBottom:
		m.val.top = last
	}
	m.val.top = max(0, min(m.val.top, last))
	return m
}

// rewrap wraps the lines to a pane w cells wide, with one blank cell on each
// side. It runs when the window or the format changes and when the width does
// (resize); drawing and scrolling only slice rows. Hex rows are not wrapped: a
// half row would not be readable.
func (v valueState) rewrap(w int) valueState {
	if v.table != nil {
		v.colW, v.rowsW = columnWidths(v.table.Header(), v.cells, max(1, w-2)), w
		return v
	}
	inner := max(1, w-2)
	v.rows = v.rows[:0:0]
	for _, l := range v.lines {
		if v.format == value.Hex || l == "" {
			v.rows = append(v.rows, " "+l)
			continue
		}
		for _, part := range strings.Split(ansi.Hardwrap(l, inner, true), "\n") {
			v.rows = append(v.rows, " "+part)
		}
	}
	v.rowsW = w
	return v
}

// rowsFor is the wrapped rows for a w-wide pane: the cache, which resize keeps
// current. If it is not (a path that skipped resize), it wraps again rather
// than draw a wrong width.
func (v valueState) rowsFor(w int) []string {
	if v.rowsW != w {
		return v.rewrap(w).rows
	}
	return v.rows
}

// windowTitle is the value pane's title once a window is read (VIEW-13): the
// key, its type, the window's size, the TTL as of the open, and the format.
func (m Model) windowTitle(name string) string {
	v := m.val
	return fmt.Sprintf("%s  %s  %s  TTL %s  fmt %s", name, v.info.Type, v.win.Title(), keys.FormatTTL(v.info.TTL), v.format)
}

// windowBody is the window's rows in the pane, scrolled.
func (m Model) windowBody(lay screenLayout) []string {
	if m.val.win.Empty() {
		return layout.Block([]string{hintStyle.Render(" " + msg.Empty)}, lay.valueW, lay.bodyH)
	}
	if m.val.table != nil {
		return m.val.tableBody(lay)
	}
	rows := m.val.rowsFor(lay.valueW)
	top := max(0, min(m.val.top, len(rows)-lay.bodyH))
	return layout.Block(rows[top:], lay.valueW, lay.bodyH)
}
