package app

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/overlay"
)

// The new-key wizard (EDIT-5): `a` in the keys list asks for the key name on
// the bottom line, the data type in a chooser, and then the first value (a
// string) or first element (the other types) in the editor or on the bottom
// line. Then the usual confirm dialog shows the exact command. Esc at any step
// stops, and nothing is sent before the dialog's y.
//
// A key that exists is never written to by a create:
//   - a string uses SET key value NX, which Redis answers nil for a taken name;
//   - the other types have no NX, so an EXISTS check (confirmContent.verify)
//     runs just before the write. It is best effort, like the list's item
//     check: another client can create the key between EXISTS and the write.
//
// The new key is not selected: the keys list is scanned again with the
// filter the user has, and a flash says "created". A stream cannot be created
// here (v1).

// newKeyTypes are the types the wizard creates, in the chooser's order.
var newKeyTypes = []string{"string", "hash", "list", "set", "zset"}

// addKey is `a` in the keys list.
func (m Model) addKey() (Model, tea.Cmd) {
	m.ask = askState{Prompt: NewPrompt(msg.NewKeyPrompt).Open(), submit: Model.submitKeyName}
	return m, nil
}

// submitKeyName is the answer of the name prompt: the type chooser. The name
// is what the user typed, as UTF-8 text.
func (m Model) submitKeyName(name string) (Model, tea.Cmd) {
	if name == "" {
		return m.Show(msg.KeyNameEmpty())
	}
	return m.showOverlay(chooserContent{name: name}), nil
}

// chooserContent is the type chooser overlay.
type chooserContent struct {
	name string
	sel  int
}

func (c chooserContent) Rebuild(m Model) overlay.Box {
	lines := make([]string, len(newKeyTypes))
	for i, typ := range newKeyTypes {
		marker := "  "
		if i == c.sel {
			marker = "> "
		}
		lines[i] = marker + msg.TypeLabel(typ)
	}
	return overlay.New(msg.ChooserTitle(c.name), keymap.FooterLine(keymap.Chooser, m.keyCtx()), lines)
}

// Key: j/k move, Enter chooses, Esc cancels; no other key does anything.
func (c chooserContent) Key(m Model, k tea.KeyPressMsg) (Model, tea.Cmd) {
	switch a, _ := keymap.Match(keymap.Chooser, m.keyCtx(), k.String()); a {
	case keymap.ChooseDown:
		c.sel = min(c.sel+1, len(newKeyTypes)-1)
		return m.keepOverlay(c), nil
	case keymap.ChooseUp:
		c.sel = max(c.sel-1, 0)
		return m.keepOverlay(c), nil
	case keymap.ChooseOK:
		return m.closeOverlay().firstElement(c.name, newKeyTypes[c.sel])
	case keymap.ChooseCancel:
		return m.closeOverlay(), nil
	}
	return m, nil
}

// freshWrite is the dialog of the first write of a new key: cmd is its command,
// value the index of the argument that is abbreviated when long.
func freshWrite(name string, cmd executor.Cmd, value int, nx bool) confirmContent {
	c := confirmContent{cmds: []executor.Cmd{cmd}, abbrevArg: value, done: created(name)}
	if !nx {
		c.verify = absent(name)
	}
	return c
}

// firstElement opens the input for the first element of the new key.
func (m Model) firstElement(name, typ string) (Model, tea.Cmd) {
	edit := func(m Model, title string, write func(text []byte) confirmContent) Model {
		return m.showOverlay(newEditor(m, editSpec{
			Title: msg.NewKeyTitle(name, title),
			Fresh: true,
			Write: func(_ Model, text []byte) confirmContent { return write(text) },
		}))
	}
	switch typ {
	case "string":
		return edit(m, "string value", func(text []byte) confirmContent {
			return freshWrite(name, executor.Cmd{Args: []any{"SET", name, string(text), "NX"}}, 2, true)
		}), nil
	case "list":
		return edit(m, "first list item", func(text []byte) confirmContent {
			return freshWrite(name, executor.Cmd{Args: []any{"RPUSH", name, string(text)}}, 2, false)
		}), nil
	case "set":
		return edit(m, "first set member", func(text []byte) confirmContent {
			return freshWrite(name, executor.Cmd{Args: []any{"SADD", name, string(text)}}, 2, false)
		}), nil
	case "hash":
		m.ask = askState{Prompt: NewPrompt(msg.FieldPrompt).Open(), submit: func(m Model, field string) (Model, tea.Cmd) {
			if field == "" {
				return m.Show(msg.FieldEmpty())
			}
			return edit(m, "hash field "+field, func(text []byte) confirmContent {
				return freshWrite(name, executor.Cmd{Args: []any{"HSET", name, field, string(text)}}, 3, false)
			}), nil
		}}
	case "zset":
		m.ask = askState{Prompt: NewPrompt(msg.ScoreNewPrompt).Open(), submit: func(m Model, score string) (Model, tea.Cmd) {
			if !validScore(score) {
				return m.Show(msg.ScoreBad())
			}
			return edit(m, "first sorted set member, score "+strings.TrimSpace(score), func(text []byte) confirmContent {
				return freshWrite(name, executor.Cmd{Args: []any{"ZADD", name, score, string(text)}}, 3, false)
			}), nil
		}}
	}
	return m, nil
}

// absent is the verify of a create without NX: the name must be free.
func absent(name string) func(executor.Executor) *flash.Message {
	return func(exec executor.Executor) *flash.Message {
		n, err := intOf(exec.Do(context.Background(), executor.Cmd{Args: []any{"EXISTS", name}, Auto: true}))
		switch {
		case err != nil:
			w := msg.ReadFailed(err)
			return &w
		case n != 0:
			w := msg.KeyExists()
			return &w
		}
		return nil
	}
}

// created is what follows a create: SET NX answering nil means the name was
// taken and nothing was written; otherwise the header refreshes, the keys list
// is scanned again (with the user's filter, which is not touched) and the user
// is told.
func created(name string) writeDone {
	return func(m Model, rs []executor.Result) (Model, tea.Cmd) {
		if rs[0].Value == nil {
			return m.Show(msg.KeyExists())
		}
		m, fl := m.Show(msg.KeyCreated(name))
		var scan tea.Cmd
		m.keys, scan = m.keys.Act(keymap.Refresh)
		return m, tea.Batch(fl, m.refresh(), scan)
	}
}
