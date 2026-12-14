package app

import (
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/value"
)

// The element edits of the value pane (EDIT-3, 4, 5): `e` edits the open
// string or the selected element, `a` adds an element, `d` deletes one. Strings
// and hashes are here; lists are in listedit.go, sets and sorted sets in
// collections.go and new keys in addkey.go. Text goes through the editor
// (editor.go), then the confirm dialog (confirm.go); the write is sent only
// after y. After it the open value is read again (EDIT-11).
//
// Rules every edit keeps:
//   - the text is UTF-8 and was read whole: a binary value, a string larger
//     than one page and a hash value the window holds a prefix of are refused
//     with a message, and nothing is sent;
//   - the argument sent is exactly the text in the editor;
//   - the write is last-write-wins: nothing checks that the value is still
//     what the pane showed when it was read.

// elemOp is one element action of one key type: it gets the open key's name.
type elemOp func(m Model, key string) (Model, tea.Cmd)

// elemOps is what e, a and d do for one key type; a nil op does nothing.
type elemOps struct{ edit, add, del elemOp }

// elemTable is the per-type table behind editAct. Its keys and the actions
// each type has are the keymap's (keymap.ElemTypes, keymap.ElemActions), which
// shows the rows and hints; edit_internal_test.go checks they agree.
var elemTable = map[string]elemOps{
	"string": {edit: Model.editString},
	"hash":   {edit: Model.editHashValue, add: Model.addHashField, del: Model.deleteHashField},
	"list":   {edit: Model.editListItem, add: Model.addListItem, del: Model.deleteListItem},
	"set":    {edit: Model.editSetMember, add: Model.addSetMember, del: Model.deleteSetMember},
	"zset":   {edit: Model.editZScore, add: Model.addZMember, del: Model.deleteZMember},
}

// editAct routes e, a and d of the value pane through elemTable.
func (m Model) editAct(a keymap.Action) (Model, tea.Cmd) {
	if m.writing || m.val.loading || m.val.win == nil || !m.nav.deep() {
		return m, nil
	}
	ops := elemTable[m.val.info.Type]
	var op elemOp
	switch a {
	case keymap.EditValue:
		op = ops.edit
	case keymap.AddElem:
		op = ops.add
	case keymap.DeleteElem:
		op = ops.del
	}
	if op == nil {
		return m, nil
	}
	return op(m, m.nav.top().entry.Name)
}

// refuse shows why an element cannot be acted on; a nil why is "nothing is
// selected", which does nothing.
func (m Model) refuse(why *flash.Message) (Model, tea.Cmd) {
	if why == nil {
		return m, nil
	}
	return m.Show(*why)
}

// selectedElement is the whole bytes of column col of the selected row. ok is
// false when it cannot be acted on: why says so, or is nil when no row is
// selected. A cell the window holds only a prefix of is refused, never sent.
func (m Model) selectedElement(col int) (raw []byte, ok bool, why *flash.Message) {
	t, isTable := m.val.win.(value.Table)
	row, sel := m.val.shown.selected()
	if !isTable || !sel {
		return nil, false, nil
	}
	raw, complete := t.Element(row, col)
	if !complete {
		w := msg.PartialNoEdit()
		return nil, false, &w
	}
	return raw, true, nil
}

// editableText is the text of a value for the editor, or the message that
// says it cannot be edited as text.
func editableText(raw []byte) *flash.Message {
	if utf8.Valid(raw) {
		return nil
	}
	w := msg.BinaryNoEdit()
	return &w
}

// editString is `e` on a string: SET key value KEEPTTL (EDIT-4).
func (m Model) editString(key string) (Model, tea.Cmd) {
	data, whole, size, ok := value.StringText(m.val.win)
	switch {
	case !ok:
		return m, nil
	case !whole:
		return m.Show(msg.TooLargeToEdit(size))
	}
	if why := editableText(data); why != nil {
		return m.refuse(why)
	}
	return m.showOverlay(newEditor(m, editSpec{
		Title: msg.EditTitle(key, "string"),
		Text:  data,
		Write: func(m Model, text []byte) confirmContent {
			return confirmContent{
				cmds:      []executor.Cmd{{Args: []any{"SET", key, string(text), "KEEPTTL"}}},
				abbrevArg: 2, // SET key value
				done:      written(key, nil),
			}
		},
	})), nil
}

// hashWrite is the HSET of one field of a hash.
type hashWrite struct {
	key   string
	field []byte
	add   bool // the field is being added: warn if the window shows it already
}

// dialog is the confirm dialog of HSET key field text (EDIT-3). The overwrite
// warning for an added field is best effort: it knows only the fields of the
// window on screen, so a field on another page of a large hash is overwritten
// without the note.
func (w hashWrite) dialog(m Model, text []byte) confirmContent {
	c := confirmContent{
		cmds:      []executor.Cmd{{Args: []any{"HSET", w.key, string(w.field), string(text)}}},
		abbrevArg: 3, // HSET key field value
		done:      written(w.key, w.field),
	}
	if t, ok := m.val.win.(value.Table); ok && w.add {
		if _, found := t.Index(0, w.field); found {
			c.note = msg.Overwrite(string(w.field))
		}
	}
	return c
}

// editHashValue is `e` on a hash row: HSET key field value (EDIT-3).
func (m Model) editHashValue(key string) (Model, tea.Cmd) {
	field, ok, why := m.selectedElement(0)
	if !ok {
		return m.refuse(why)
	}
	val, ok, why := m.selectedElement(1)
	if !ok {
		return m.refuse(why)
	}
	if why := editableText(val); why != nil {
		return m.refuse(why)
	}
	return m.showOverlay(newEditor(m, editSpec{
		Title: msg.EditFieldTitle(key, string(field)),
		Text:  val,
		Write: hashWrite{key: key, field: field}.dialog,
	})), nil
}

// askFieldThen is the field-name prompt followed by the editor for the field's
// value: `a` on a hash and the first field of a new hash are the same two steps
// with another title and another command. An empty name is an error; any other
// text is the name as typed.
func (m Model) askFieldThen(title func(field string) string, build func(m Model, field string, text []byte) confirmContent) (Model, tea.Cmd) {
	m.ask = askState{Prompt: NewPrompt(msg.FieldPrompt).Open(), submit: func(m Model, name string) (Model, tea.Cmd) {
		if name == "" {
			return m.Show(msg.FieldEmpty())
		}
		return m.showOverlay(newEditor(m, editSpec{
			Title: title(name),
			Fresh: true,
			Write: func(m Model, text []byte) confirmContent { return build(m, name, text) },
		})), nil
	}}
	return m, nil
}

// addHashField is `a` on a hash (EDIT-3).
func (m Model) addHashField(key string) (Model, tea.Cmd) {
	return m.askFieldThen(
		func(field string) string { return msg.EditFieldTitle(key, field) },
		func(m Model, field string, text []byte) confirmContent {
			return hashWrite{key: key, field: []byte(field), add: true}.dialog(m, text)
		})
}

// deleteHashField is `d` on a hash row: HDEL key field (EDIT-5).
func (m Model) deleteHashField(key string) (Model, tea.Cmd) {
	field, ok, why := m.selectedElement(0)
	if !ok {
		return m.refuse(why)
	}
	return m.showOverlay(confirmContent{
		cmds: []executor.Cmd{{Args: []any{"HDEL", key, string(field)}}},
		done: written(key, nil),
	}), nil
}

// restore is what the re-read after a write puts back: the view's position,
// the field to select again (nil: the position), and whether the view was on a
// later page of a large value.
type restore struct {
	pos   position
	field []byte
	later bool
}

// written is what follows an accepted edit (EDIT-11): the header refreshes and
// the open value is read again, with the view where it was. field is the one
// that was written (nil for a delete or a string): if the re-read window has it
// the selection goes to it, whatever row it is on now. A re-read starts at the
// first page, so when the view was on a later page and the field is not there,
// the user is told. If the key is no longer the open one, only the header
// refreshes.
func written(key string, field []byte) writeDone {
	return func(m Model, _ []executor.Result) (Model, tea.Cmd) {
		if !m.nav.deep() || m.nav.top().entry.Name != key {
			return m, m.refresh()
		}
		m.val.gen++ // replies of the read before are dropped
		m.val.loading = true
		r := restore{pos: m.val.shown.place(), field: field}
		if t, ok := m.val.win.(value.Table); ok {
			r.later = t.Offset() > 0
		}
		m.val.restore = &r
		return m, tea.Batch(m.refresh(), openValue(m.readCtx(), m.exec, m.val.gen, key))
	}
}

// restored puts the view back after the re-read: where it was, or on the field
// that was written when the window has it.
func (m Model) restored() (Model, tea.Cmd) {
	r := m.val.restore
	if r == nil {
		return m, nil
	}
	m.val.restore = nil
	m.val.shown = m.val.shown.placed(r.pos)
	if t, ok := m.val.win.(value.Table); ok && r.field != nil {
		if row, found := t.Index(0, r.field); found {
			m.val.shown = m.val.shown.placed(position{sel: row, top: r.pos.top})
			return m, nil
		}
	}
	if r.later {
		return m.Show(msg.BackOnFirstPage())
	}
	return m, nil
}
