package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/keys"
	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/value"
)

// valueState is what the value pane shows of the open key. Every read it
// starts carries gen, and a reply whose gen is no longer the current one is
// dropped: the user left the key, or opened another, while it was in flight.
type valueState struct {
	gen     int
	loading bool          // a read is in flight
	str     *value.String // the string as read; nil for the other types, until their tickets
	ttl     int64         // TTL as of the last read
	format  value.Format  // the format shown
	manual  bool          // the user picked the format with f: a new window keeps it
	lines   []string      // str's window in the current format, not yet wrapped
	top     int           // first wrapped line shown
}

// valueOpenedMsg is the reply to opening a key.
type valueOpenedMsg struct {
	gen int
	key string
	o   value.Opened
}

// valueMoreMsg is the reply to m: the next window, or why there is none.
type valueMoreMsg struct {
	gen int
	s   value.String
	err error
}

// openValue reads the key the value pane just opened. The list row may be
// stale, so TYPE decides what the key is now.
func openValue(exec executor.Executor, gen int, key string) tea.Cmd {
	return func() tea.Msg {
		return valueOpenedMsg{gen: gen, key: key, o: value.Open(context.Background(), exec, key)}
	}
}

func moreValue(exec executor.Executor, gen int, key string, s value.String) tea.Cmd {
	return func() tea.Msg {
		next, err := s.Next(context.Background(), exec, key)
		return valueMoreMsg{gen: gen, s: next, err: err}
	}
}

// closeValue forgets the open key's state; replies still in flight are
// dropped when they arrive.
func (m Model) closeValue() Model {
	m.val = valueState{gen: m.val.gen + 1}
	return m
}

// opened is the reply to opening a key (VIEW-1, VIEW-12).
func (m Model) opened(msg valueOpenedMsg) (Model, tea.Cmd) {
	if msg.gen != m.val.gen || !m.nav.deep() {
		return m, nil
	}
	m.val.loading = false
	name := keys.EscapeName(msg.key)
	switch o := msg.o; {
	case o.Err != nil:
		m.nav = m.nav.pop()
		return m.Flash(flash.Error, o.Err.Error())
	case o.Gone:
		m.nav = m.nav.pop()
		return m.Flash(flash.Warn, fmt.Sprintf("key %s no longer exists", name))
	case !keys.Supported(o.Type):
		m.nav = m.nav.pop()
		return m.Flash(flash.Info, keys.UnsupportedText(msg.key))
	case o.Str == nil: // a type whose view comes later: the placeholder, with fresh facts
		m.nav = m.nav.withEntry(keys.Entry{Name: msg.key, Type: o.Type, TTL: o.TTL, TTLKnown: true})
		return m, nil
	default:
		m.nav = m.nav.withEntry(keys.Entry{Name: msg.key, Type: o.Type, TTL: o.TTL, TTLKnown: true})
		m.val.ttl = o.TTL
		m.val.str = o.Str
		return m.show(), nil
	}
}

// show renders the window in the format the user chose, or the one detected
// on its own bytes, and starts at its top.
func (m Model) show() Model {
	v := m.val
	if !v.manual {
		v.format = value.Detect(v.str.Data, v.str.Paged())
	}
	v.lines, _ = value.Render(v.str.Data, v.format, v.str.Start)
	v.top = 0
	m.val = v
	return m
}

// moved is the reply to m.
func (m Model) moved(msg valueMoreMsg) (Model, tea.Cmd) {
	if msg.gen != m.val.gen || !m.nav.deep() {
		return m, nil
	}
	m.val.loading = false
	switch {
	case errors.Is(msg.err, value.ErrEnd):
		m.val.str = &msg.s // Size may have shrunk
		return m.Flash(flash.Info, "end of value")
	case msg.err != nil:
		return m.Flash(flash.Error, msg.err.Error())
	}
	m.val.str = &msg.s
	return m.show(), nil
}

// valueAct is a key of the value pane that is not Esc or a prompt.
func (m Model) valueAct(a keymap.Action) (Model, tea.Cmd) {
	switch a {
	case keymap.ScrollDown, keymap.ScrollUp, keymap.ScrollTop, keymap.ScrollBottom:
		return m.scroll(a), nil
	case keymap.CycleFormat:
		if m.val.str == nil {
			return m, nil
		}
		m.val.format, m.val.manual = m.val.format.Next(), true
		var note string
		m.val.lines, note = value.Render(m.val.str.Data, m.val.format, m.val.str.Start)
		m.val.top = 0
		if note != "" {
			return m.Flash(flash.Info, note)
		}
	case keymap.ValueMore:
		s := m.val.str
		switch {
		case s == nil || m.val.loading:
		case !s.More():
			return m.Flash(flash.Info, "end of value")
		default:
			m.val.loading = true
			return m, moreValue(m.exec, m.val.gen, m.nav.top().entry.Name, *s)
		}
	}
	return m, nil
}

// scroll moves the value by one line, or to its top or bottom (j/k/g/G, as in
// every other list).
func (m Model) scroll(a keymap.Action) Model {
	lay := m.layout()
	last := max(0, len(m.val.rows(lay.valueW))-lay.bodyH)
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

// rows is the value's lines wrapped to a pane w cells wide, one blank cell on
// each side. Hex rows are not wrapped: a half row would not be readable.
func (v valueState) rows(w int) []string {
	inner := max(1, w-2)
	var out []string
	for _, l := range v.lines {
		if v.format == value.Hex || l == "" {
			out = append(out, " "+l)
			continue
		}
		for _, part := range strings.Split(ansi.Hardwrap(l, inner, true), "\n") {
			out = append(out, " "+part)
		}
	}
	return out
}

// valueSummary is the title's part after the key: type, size, TTL and format
// (VIEW-13). It is empty until the value is read.
func (m Model) stringTitle(name string) string {
	s := m.val.str
	size := fmt.Sprintf("STRLEN %d", s.Size)
	if s.Paged() {
		size = fmt.Sprintf("GETRANGE %s of %d", s.RangeText(), s.Size)
	}
	return fmt.Sprintf("%s  string  %s  TTL %s  fmt %s", name, size, keys.FormatTTL(m.val.ttl), m.val.format)
}

// stringBody is the string's lines in the pane, scrolled.
func (m Model) stringBody(lay screenLayout) []string {
	if len(m.val.str.Data) == 0 {
		return layout.Block([]string{hintStyle.Render(" (empty string)")}, lay.valueW, lay.bodyH)
	}
	rows := m.val.rows(lay.valueW)
	top := max(0, min(m.val.top, len(rows)-lay.bodyH))
	return layout.Block(rows[top:], lay.valueW, lay.bodyH)
}
