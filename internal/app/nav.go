package app

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/keys"
	"github.com/VictorArsjad/tardis/internal/layout"
)

// page is one level of the navigation stack: a view, and for the value pane
// the key it shows.
type page struct {
	view keymap.View
	// entry is a snapshot of the list row at the moment of Enter. The value
	// readers (ticket 10) must read the key again from Redis, never trust it:
	// the key may have changed type or expired since the list was loaded.
	entry keys.Entry
}

// navStack is the navigation stack (HELP-4). Its bottom is always the keys
// list; Enter pushes the value pane and Esc pops it. The breadcrumb, the
// hint bar and the key routing all read its top.
type navStack []page

func newNav() navStack { return navStack{{view: keymap.KeysList}} }

func (s navStack) top() page { return s[len(s)-1] }

// deep reports whether the stack is above the keys list.
func (s navStack) deep() bool { return len(s) > 1 }

// push returns the stack with p on top; the receiver is not changed.
func (s navStack) push(p page) navStack { return append(append(navStack(nil), s...), p) }

// pop returns the stack without its top; the keys list stays.
func (s navStack) pop() navStack {
	if len(s) <= 1 {
		return s
	}
	return s[: len(s)-1 : len(s)-1]
}

// open is Enter: push the value pane for the selected key. keys.Open decides
// what opens; when nothing does, the command it returns says why.
func (m Model) open() (Model, tea.Cmd) {
	e, ok, cmd := m.keys.Open()
	if ok {
		m.nav = m.nav.push(page{view: keymap.ValuePane, entry: e})
	}
	return m, cmd
}

// keysTitle is the keys pane's breadcrumb: KEYS, the database and the filter.
func (m Model) keysTitle() string {
	title := fmt.Sprintf("KEYS  db%d", m.db)
	if f := m.keys.Filter(); f != "" {
		title += " › " + keys.EscapeName(f) // as typed; control bytes are made safe to draw
	}
	return title
}

// valueTitle is the value pane's title: the open key and its type. The size,
// TTL and format come with the value readers.
func (m Model) valueTitle(lay screenLayout) string {
	if lay.focus != focusValue {
		return "VALUE"
	}
	e := m.nav.top().entry
	return fmt.Sprintf("%s  (%s)", keys.EscapeName(e.Name), typeLabel(e))
}

func typeLabel(e keys.Entry) string {
	if e.Type == "" {
		return "?"
	}
	return e.Type
}

// valueBody is the value pane's content, exactly lay.bodyH lines of
// lay.valueW cells. It is a placeholder until the value readers land: the
// key's type and TTL, which the list already knows.
func (m Model) valueBody(lay screenLayout) []string {
	var lines []string
	if lay.focus != focusValue {
		lines = []string{hintStyle.Render(" Enter opens the selected key")}
	} else {
		e := m.nav.top().entry
		ttl := "?"
		if e.TTLKnown {
			ttl = keys.FormatTTL(e.TTL)
		}
		lines = []string{" TYPE  " + typeLabel(e), " TTL   " + ttl, "", hintStyle.Render(" (the value itself is not shown yet)")}
	}
	return layout.Block(lines, lay.valueW, lay.bodyH)
}
