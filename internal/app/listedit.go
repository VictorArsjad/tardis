package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/value"
)

// The list edits (EDIT-3): `e` LSET, `a` RPUSH, `d` the selected index.
//
// A list is addressed by index, and the index moves under the window: another
// client's push or pop shifts every item. LSET and LREM act on what is at the
// index now, so each action first reads the item at the index again (LINDEX)
// and refuses with "item changed, reload" when it is not the one the row
// showed, and the write reads it once more just before its first command
// (confirmContent.verify). This is best effort: the list can still change
// between that last LINDEX and the commands. The refusal makes a stale window
// harmless in the usual case; it cannot make a list edit atomic.
//
// An item the window holds only a prefix of is refused for edit and delete: its
// bytes cannot be compared or sent.

// tombstonePrefix starts the placeholder a list delete writes at the index.
const tombstonePrefix = "__tardis_del_"

// newTombstone is a placeholder no item has: the prefix and 128 random bits.
// LREM key 1 <tombstone> then removes the one item that holds it, at the
// index, whatever equal values come before it.
func newTombstone() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // the system's random source is gone: no safe placeholder
	}
	return tombstonePrefix + hex.EncodeToString(b[:])
}

// listItem is the selected row's index, as the text a command takes, and its
// item. ok is false when it cannot be acted on: why says so, or is nil when no
// row is selected.
func (m Model) listItem(deleting bool) (idx string, item []byte, ok bool, why *flash.Message) {
	t, isTable := m.val.win.(value.Table)
	row, sel := m.val.shown.selected()
	if !isTable || !sel {
		return "", nil, false, nil
	}
	i, _ := t.Element(row, 0)
	item, complete := t.Element(row, 1)
	if !complete {
		w := msg.PartialNoEdit()
		if deleting {
			w = msg.ItemTooLargeToDelete()
		}
		return "", nil, false, &w
	}
	return string(i), item, true, nil
}

// replyBytes is a bulk reply as bytes; nil for a nil reply.
func replyBytes(v any) []byte {
	switch x := v.(type) {
	case string:
		return []byte(x)
	case []byte:
		return x
	}
	return nil
}

// itemIs reports whether the item at idx of key is want. A missing key or an
// index out of range is not.
func itemIs(exec executor.Executor, key, idx string, want []byte) (bool, error) {
	r := exec.Do(context.Background(), executor.Cmd{Args: []any{"LINDEX", key, idx}, Auto: true})
	if r.Err != nil {
		return false, r.Err
	}
	return r.Value != nil && bytes.Equal(replyBytes(r.Value), want), nil
}

// errItemChanged and errKeyTaken are what a verify answers when the thing the
// dialog assumed is no longer so; any other error is a failed read.
var (
	errItemChanged = errors.New("list item changed")
	errKeyTaken    = errors.New("key exists")
)

// itemVerify is the write's last look at the item (confirmContent.verify).
func itemVerify(key, idx string, want []byte) func(executor.Executor) error {
	return func(exec executor.Executor) error {
		same, err := itemIs(exec, key, idx, want)
		switch {
		case err != nil:
			return err
		case !same:
			return errItemChanged
		}
		return nil
	}
}

// itemCheckedMsg is the answer to the LINDEX that an action of the list starts:
// then runs when the item is as the row showed it.
type itemCheckedMsg struct {
	db   int
	gen  int // the value read it was started on
	key  string
	same bool
	err  error
	then func(Model) (Model, tea.Cmd)
}

// checkItem starts the LINDEX; then is the rest of the action.
func (m Model) checkItem(key, idx string, item []byte, then func(Model) (Model, tea.Cmd)) tea.Cmd {
	exec, db, gen := m.exec, m.db, m.val.gen
	return func() tea.Msg {
		same, err := itemIs(exec, key, idx, item)
		return itemCheckedMsg{db: db, gen: gen, key: key, same: same, err: err, then: then}
	}
}

// itemChecked finishes an action after its LINDEX. A reply for another
// database, another read of the value or another key is dropped, as is one
// that arrives while the user is in something else: it never takes the screen.
func (m Model) itemChecked(r itemCheckedMsg) (Model, tea.Cmd) {
	if r.db != m.db || r.gen != m.val.gen || !m.nav.deep() || m.nav.top().entry.Name != r.key {
		return m, nil
	}
	if m.over != nil || m.cmd.Active() || m.flt.Active() || m.ask.Active() {
		return m, nil
	}
	switch {
	case r.err != nil:
		return m.showFailure(r.err, msg.ReadFailed)
	case !r.same:
		return m.Show(msg.ItemChanged())
	}
	return r.then(m)
}

// editListItem is `e` on a list row: LSET key index value (EDIT-3).
func (m Model) editListItem(key string) (Model, tea.Cmd) {
	idx, item, ok, why := m.listItem(false)
	if !ok {
		return m.refuse(why)
	}
	if why := editableText(item); why != nil {
		return m.refuse(why)
	}
	return m, m.checkItem(key, idx, item, func(m Model) (Model, tea.Cmd) {
		return m.showOverlay(newEditor(m, editSpec{
			Title: msg.EditItemTitle(key, idx),
			Text:  item,
			Write: func(_ Model, text []byte) confirmContent {
				return confirmContent{
					cmds:      []executor.Cmd{{Args: []any{"LSET", key, idx, string(text)}}},
					abbrevArg: 3, // LSET key index value
					verify:    itemVerify(key, idx, item),
					done:      written(key, []byte(idx)),
				}
			},
		})), nil
	})
}

// addListItem is `a` on a list: RPUSH key value (EDIT-3). The re-read selects
// the new item when the window has it: RPUSH answers the new length.
func (m Model) addListItem(key string) (Model, tea.Cmd) {
	return m.showOverlay(newEditor(m, editSpec{
		Title: msg.AddTitle(key, "list item"),
		Fresh: true,
		Write: func(_ Model, text []byte) confirmContent {
			return confirmContent{
				cmds:      []executor.Cmd{{Args: []any{"RPUSH", key, string(text)}}},
				abbrevArg: 2, // RPUSH key value
				done: func(m Model, rs []executor.Result) (Model, tea.Cmd) {
					var at []byte
					if n, err := intOf(rs[0]); err == nil && n > 0 {
						at = strconv.AppendInt(nil, n-1, 10)
					}
					return written(key, at)(m, rs)
				},
			}
		},
	})), nil
}

// deleteListItem is `d` on a list row: the item at exactly this index goes
// (EDIT-3). LREM removes by value, and a value can be in the list more than
// once, so the item is first overwritten with a tombstone no other item has,
// and then that is removed. Both commands are in one dialog and one
// MULTI/EXEC: other clients never see the tombstone, and if LSET fails inside
// the transaction the tombstone was never written, so the LREM removes nothing.
//
// What remains is the window between the last LINDEX (the check at y) and the
// MULTI, which is inherent: if the list shifts in it, LSET overwrites a
// different item at the index and LREM then deletes that one. Best effort.
func (m Model) deleteListItem(key string) (Model, tea.Cmd) {
	idx, item, ok, why := m.listItem(true)
	if !ok {
		return m.refuse(why)
	}
	return m, m.checkItem(key, idx, item, func(m Model) (Model, tea.Cmd) {
		tomb := newTombstone()
		return m.showOverlay(confirmContent{
			cmds: []executor.Cmd{
				{Args: []any{"LSET", key, idx, tomb}},
				{Args: []any{"LREM", key, 1, tomb}},
			},
			atomic:    true,
			verify:    itemVerify(key, idx, item),
			done:      written(key, nil),
			notBefore: m.opts.Clock.Now().Add(replyGrace), // a reply opened it: see replyGrace
		}), nil
	})
}
