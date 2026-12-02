package app

import (
	"fmt"

	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/keys"
)

// splitWidth is the terminal width from which the keys list and the value pane
// sit side by side (AC-19); narrower, one pane shows at a time.
const splitWidth = 100

// page is one level of the navigation stack: a view, and for the value pane
// the key it shows.
type page struct {
	view  keymap.View
	entry keys.Entry // the open key, for the value pane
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

// open pushes the value pane for the selected key and reports whether it did.
// A key of an unsupported type does not open; the keys list says why.
func (m Model) open() (Model, bool) {
	e, ok := m.keys.Selected()
	if !ok || e.Unsupported {
		return m, false
	}
	m.nav = m.nav.push(page{view: keymap.ValuePane, entry: e})
	return m, true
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
func (m Model) valueTitle() string {
	if !m.nav.deep() {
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

// valueBody is the value pane's content, h lines. It is a placeholder until
// the value readers land: the key's type and TTL, which the list already knows.
func (m Model) valueBody(w, h int) []string {
	var lines []string
	if !m.nav.deep() {
		lines = []string{hintStyle.Render(" Enter opens the selected key")}
	} else {
		e := m.nav.top().entry
		ttl := "?"
		if e.TTLKnown {
			ttl = keys.FormatTTL(e.TTL)
		}
		lines = []string{" TYPE  " + typeLabel(e), " TTL   " + ttl, "", hintStyle.Render(" (the value itself is not shown yet)")}
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	for i := range lines[:h] {
		lines[i] = fit(lines[i], w)
	}
	return lines[:h]
}
