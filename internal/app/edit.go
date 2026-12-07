package app

import (
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/value"
)

// The element edits of the value pane (EDIT-3, 4, 5): `e` edits the open
// string or the selected hash field's value, `a` adds a hash field, `d` deletes
// one. Text goes through the editor (editor.go), then the confirm dialog
// (confirm.go); the write is sent only after y. After it the open value is read
// again (EDIT-11). Tickets 17 and 19 add their own types to editAct.
//
// Rules every edit keeps:
//   - the text is UTF-8 and was read whole: a binary value, a string larger
//     than one page and a hash value the window holds a prefix of are refused
//     with a message, and nothing is sent;
//   - the argument sent is exactly the text in the editor.

// restored puts the view back where it was before the re-read.
func (m Model) restored() Model {
	if p := m.val.restore; p != nil {
		m.val.restore = nil
		m.val.shown = m.val.shown.placed(*p)
	}
	return m
}

// editAct routes e, a and d of the value pane.
func (m Model) editAct(a keymap.Action) (Model, tea.Cmd) {
	if m.writing || m.val.loading || m.val.win == nil || !m.nav.deep() {
		return m, nil
	}
	key := m.nav.top().entry.Name
	switch m.val.info.Type {
	case "string":
		if a == keymap.EditValue {
			return m.editString(key)
		}
	case "hash":
		switch a {
		case keymap.EditValue:
			return m.editHashValue(key)
		case keymap.AddElem:
			m.ask = askState{NewPrompt(msg.FieldPrompt).Open(), a, key}
			return m, nil
		case keymap.DeleteElem:
			return m.deleteHashField(key)
		}
	}
	return m, nil
}

// editString is `e` on a string: SET key value KEEPTTL (EDIT-4).
func (m Model) editString(key string) (Model, tea.Cmd) {
	data, whole, size, ok := value.StringText(m.val.win)
	switch {
	case !ok:
		return m, nil
	case !whole:
		return m.Show(msg.TooLargeToEdit(size))
	case !utf8.Valid(data):
		return m.Show(msg.BinaryNoEdit())
	}
	e := newEditor(m, msg.EditTitle(key, "string"), data, false, func(m Model, text []byte) confirmContent {
		return confirmContent{
			cmds:   []executor.Cmd{{Args: []any{"SET", key, string(text), "KEEPTTL"}}},
			abbrev: true,
			done:   written(key),
		}
	})
	return m.showOverlay(e), nil
}

// selectedField is the hash field and value under the selection, whole, or
// the message that says why they cannot be acted on (nil with a nil field:
// nothing is selected).
func (m Model) selectedField() (field, val []byte, refuse func(Model) (Model, tea.Cmd)) {
	t, isTable := m.val.win.(value.Table)
	row, ok := m.val.shown.selected()
	if !isTable || !ok {
		return nil, nil, func(m Model) (Model, tea.Cmd) { return m, nil }
	}
	field, fieldOK := t.Element(row, 0)
	val, valOK := t.Element(row, 1)
	if !fieldOK || !valOK { // a prefix is never sent as if it were the value
		return nil, nil, func(m Model) (Model, tea.Cmd) { return m.Show(msg.PartialNoEdit()) }
	}
	return field, val, nil
}

// editHashValue is `e` on a hash row: HSET key field value (EDIT-3).
func (m Model) editHashValue(key string) (Model, tea.Cmd) {
	field, val, refuse := m.selectedField()
	switch {
	case refuse != nil:
		return refuse(m)
	case !utf8.Valid(val):
		return m.Show(msg.BinaryNoEdit())
	}
	e := newEditor(m, msg.EditFieldTitle(key, string(field)), val, false, hsetWrite(key, field, false))
	return m.showOverlay(e), nil
}

// hsetWrite builds the dialog of HSET key field text; for an added field that
// is already in the window it warns that it overwrites (EDIT-3).
func hsetWrite(key string, field []byte, add bool) func(Model, []byte) confirmContent {
	return func(m Model, text []byte) confirmContent {
		c := confirmContent{
			cmds:   []executor.Cmd{{Args: []any{"HSET", key, string(field), string(text)}}},
			abbrev: true,
			done:   written(key),
		}
		if add && m.hasField(field) {
			c.note = msg.Overwrite(string(field))
		}
		return c
	}
}

// hasField reports whether the window shows the hash field.
func (m Model) hasField(field []byte) bool {
	t, ok := m.val.win.(value.Table)
	if !ok {
		return false
	}
	_, found := t.Index(0, field)
	return found
}

// submitFieldName is the answer of the `a` prompt: the editor for the new
// field's value. An empty name is an error; any other text is the name as typed.
func (m Model) submitFieldName(key, name string) (Model, tea.Cmd) {
	if name == "" {
		return m.Show(msg.FieldEmpty())
	}
	e := newEditor(m, msg.EditFieldTitle(key, name), nil, true, hsetWrite(key, []byte(name), true))
	return m.showOverlay(e), nil
}

// deleteHashField is `d` on a hash row: HDEL key field (EDIT-5).
func (m Model) deleteHashField(key string) (Model, tea.Cmd) {
	field, _, refuse := m.selectedField()
	if refuse != nil {
		return refuse(m)
	}
	return m.showOverlay(confirmContent{
		cmds: []executor.Cmd{{Args: []any{"HDEL", key, string(field)}}},
		done: written(key),
	}), nil
}

// written is what follows an accepted edit (EDIT-11): the header refreshes and
// the open value is read again, with the view where it was. If the key is no
// longer the open one, only the header refreshes.
func written(key string) writeDone {
	return func(m Model, _ []executor.Result) (Model, tea.Cmd) {
		if !m.nav.deep() || m.nav.top().entry.Name != key {
			return m, m.refresh()
		}
		m.val.gen++ // replies of the read before are dropped
		m.val.loading = true
		p := m.val.shown.place()
		m.val.restore = &p
		return m, tea.Batch(m.refresh(), openValue(m.exec, m.val.gen, key))
	}
}
