package app

import (
	"context"
	"errors"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/caps"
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
	info    value.Info   // TYPE and TTL as of the open; a TTL write re-reads the TTL
	win     value.Window // the page shown; nil until read
	format  value.Format // the format shown
	manual  bool         // the user picked the format with f: a new window keeps it
	shown   pane         // win laid out for the pane: set whenever win is, never otherwise
	restore *restore     // where to put the view after the re-read an edit started (edit.go)
}

// position is where the value pane's view was: the selected row (a table) and
// the first row shown. After a write the pane reads the value again and puts the
// view back (restore, edit.go).
type position struct{ sel, top int }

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
func openValue(ctx context.Context, exec executor.Executor, gen int, key string) tea.Cmd {
	return func() tea.Msg {
		o, err := value.Open(ctx, exec, key)
		return valueOpenedMsg{gen: gen, key: key, o: o, err: err}
	}
}

func moreValue(exec executor.Executor, gen int, key string, w value.Window) tea.Cmd {
	return func() tea.Msg {
		next, err := w.Next(context.Background(), exec, key)
		return valueMoreMsg{gen: gen, w: next, err: err}
	}
}

// reorderValue reads a stream from its start in the other order. Its reply is
// a window that replaces the one shown, as m's is.
func reorderValue(exec executor.Executor, gen int, key string, w value.Ordered) tea.Cmd {
	return func() tea.Msg {
		next, err := w.Reorder(context.Background(), exec, key)
		return valueMoreMsg{gen: gen, w: next, err: err}
	}
}

// keyRemoved is keyGone for a key the value pane does not show: its row goes
// and the user is told (VIEW-12).
func (m Model) keyRemoved(name string) (Model, tea.Cmd) {
	m.keys = m.keys.Remove(name)
	return m.Show(msg.KeyGone(name))
}

// keyGone is what every read of the open key does when it finds the key gone
// (VIEW-12): back to the keys list, without the row, with the warning.
func (m Model) keyGone(name string) (Model, tea.Cmd) {
	m.nav = m.nav.pop()
	m = m.closeValue()
	m.keys = m.keys.Remove(name)
	return m.Show(msg.KeyGone(name))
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
		return m.showFailure(rep.err, msg.ReadFailed)
	case o.Info.Gone():
		return m.keyGone(rep.key)
	case !keys.Supported(o.Info.Type), o.Window == nil: // no reader: never panic on a nil window
		m.nav = m.nav.pop()
		return m.Show(msg.Unsupported(rep.key))
	}
	m.nav = m.nav.withEntry(keys.Entry{Name: rep.key, Type: o.Info.Type, TTL: o.Info.TTL, TTLKnown: true})
	m.val.info = o.Info
	m.val.win = o.Window
	m, fl := m.show().restored() // restored: the read an edit started (edit.go)
	m, cv := m.caveat()
	return m, tea.Batch(fl, cv)
}

// caveat tells the user what a window is not: partial, or empty with more to
// read. A window with nothing to say shows nothing.
func (m Model) caveat() (Model, tea.Cmd) {
	c := m.val.shown.caveat()
	if c.Kind == value.CaveatNone {
		return m, nil
	}
	return m.Show(msg.WindowCaveat(c))
}

// show renders the window in the format the user chose, or the one it
// detects on its own, and starts at its top.
func (m Model) show() Model {
	v := m.val
	if !v.manual {
		v.format = v.win.Detect()
	}
	v.shown = newPane(v.win, v.format, v.manual, m.layout().valueW)
	m.val = v
	return m
}

// moved is the reply to m.
func (m Model) moved(rep valueMoreMsg) (Model, tea.Cmd) {
	if rep.gen != m.val.gen || !m.nav.deep() {
		return m, nil
	}
	m.val.loading = false
	switch {
	case errors.Is(rep.err, value.ErrGone):
		return m.keyGone(m.nav.top().entry.Name)
	case errors.Is(rep.err, value.ErrEnd):
		m.val.win = rep.w // it may know the value is shorter than it thought
		return m.Show(msg.EndOfValue())
	case rep.err != nil:
		return m.showFailure(rep.err, msg.ReadFailed)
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
	case keymap.ToggleOrder:
		return m.toggleOrder()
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
	m.val.shown, note = m.val.shown.reformat(m.val.format, true)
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

// openType is the type of the key the value pane shows, "" when none is open:
// the one place the keymap's Ctx.Type comes from.
func (m Model) openType() string {
	if !m.nav.deep() {
		return ""
	}
	return m.val.info.Type
}

// toggleOrder is o: a stream is read again from its start, in the other order.
func (m Model) toggleOrder() (Model, tea.Cmd) {
	w, ok := m.val.win.(value.Ordered)
	if !ok || m.val.loading || m.openType() != "stream" {
		return m, nil
	}
	m.val.loading = true
	return m, reorderValue(m.exec, m.val.gen, m.nav.top().entry.Name, w)
}

// scroll moves the value by one row, or to its top or bottom (j/k/g/G, as in
// every other list).
func (m Model) scroll(a keymap.Action) Model {
	if m.val.win == nil { // still reading
		return m
	}
	m.val.shown = m.val.shown.scroll(a, m.layout())
	return m
}

// windowTitle is the value pane's title once a window is read (VIEW-13): the
// key, its type, the window's size (and a stream's order), the TTL as of the
// open, and the format.
func (m Model) windowTitle(name string, minimal bool) string {
	v := m.val
	size := v.win.Title()                   // not the stream's order: see streamWindow.Title for why it is added here
	if o, ok := v.win.(value.Ordered); ok { // before the TTL: a narrow pane cuts the end of a long title
		size += "  " + msg.OrderLabel(o.Order())
	}
	ttl := keys.FormatTTL(v.info.TTL) // VIEW-13
	if minimal {
		ttl = keys.FormatTTLShort(v.info.TTL) // MIN-5
	}
	return fmt.Sprintf("%s  %s  %s  TTL %s  fmt %s", name, v.info.Type, size, ttl, v.format)
}

// windowBody is the window's rows in the pane, scrolled.
func (m Model) windowBody(lay screenLayout) []string {
	if m.val.win.Empty() {
		return layout.Block([]string{m.sty.Hint.Render(" " + msg.Empty)}, lay.valueW, lay.bodyH)
	}
	return m.val.shown.body(lay, m.sty)
}

// readCtx is the context of a value open: without a size read when the server
// refused every size command (CAP-6).
func (m Model) readCtx() context.Context {
	if m.cap.reg.Available(caps.Size) {
		return context.Background()
	}
	return value.WithoutSize(context.Background())
}
