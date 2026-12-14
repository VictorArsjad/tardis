package app

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/caps"
	"github.com/VictorArsjad/tardis/internal/executor"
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

// newKeyType is one type the wizard creates: how its first element is asked
// for and the one command that writes it. lead is what the bottom line asks
// before the editor: "" nothing, "field" a hash field, "score" a sorted set
// score. cmd gets that answer and the text of the editor; value is the index
// of the command's argument that the dialog cuts when it is long.
type newKeyType struct {
	typ   string
	what  string // the editor's title: what is being written
	lead  string
	value int
	cmd   func(name, lead string, text []byte) executor.Cmd
}

// newKeyTypes are the types the wizard creates, in the chooser's order.
var newKeyTypes = []newKeyType{
	{typ: "string", what: "string value", value: 2, cmd: func(name, _ string, text []byte) executor.Cmd {
		return executor.Cmd{Args: []any{"SET", name, string(text), "NX"}}
	}},
	{typ: "hash", what: "hash field", lead: "field", value: 3, cmd: func(name, field string, text []byte) executor.Cmd {
		return executor.Cmd{Args: []any{"HSET", name, field, string(text)}}
	}},
	{typ: "list", what: "first list item", value: 2, cmd: func(name, _ string, text []byte) executor.Cmd {
		return executor.Cmd{Args: []any{"RPUSH", name, string(text)}}
	}},
	{typ: "set", what: "first set member", value: 2, cmd: func(name, _ string, text []byte) executor.Cmd {
		return executor.Cmd{Args: []any{"SADD", name, string(text)}}
	}},
	{typ: "zset", what: "first sorted set member", lead: "score", value: 3, cmd: func(name, score string, text []byte) executor.Cmd {
		return executor.Cmd{Args: []any{"ZADD", name, score, string(text)}}
	}},
}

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
	for i, nt := range newKeyTypes {
		lines[i] = "  " + msg.TypeLabel(nt.typ)
		if i == c.sel { // the marker is for terminals without styles, the theme's selection for the rest
			lines[i] = m.sty.Sel.Render("> " + msg.TypeLabel(nt.typ))
		}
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
		nt := newKeyTypes[c.sel]
		if cmd, why := m.refusedType(nt); why != "" { // its command is refused here: say why, stay in the chooser (CAP-4)
			m2, fl := m.Show(msg.KeyUnavailable("a", cmd, why))
			return m2, fl
		}
		return m.closeOverlay().firstElement(c.name, nt)
	case keymap.ChooseCancel:
		return m.closeOverlay(), nil
	}
	return m, nil
}

// refusedType is the command that creates nt and why the server refuses it;
// why is empty when it works.
func (m Model) refusedType(nt newKeyType) (cmd, why string) {
	name := fmt.Sprint(nt.cmd("", "", nil).Args[0])
	f, _, ok := caps.FeatureOf([]string{name})
	if !ok {
		return name, ""
	}
	return name, m.cap.reg.Reason(f)
}

// firstElement opens the input for the first element of the new key: the
// dialog of a string is SET NX; every other type has no NX, so its dialog also
// checks that the name is free (absent).
func (m Model) firstElement(name string, nt newKeyType) (Model, tea.Cmd) {
	build := func(lead string, text []byte) confirmContent {
		c := confirmContent{cmds: []executor.Cmd{nt.cmd(name, lead, text)}, abbrevArg: nt.value, done: created(name)}
		if nt.typ != "string" {
			c.verify = absent(name)
		}
		return c
	}
	title := func(extra string) string { return msg.NewKeyTitle(name, nt.what+extra) }
	switch nt.lead {
	case "field":
		return m.askFieldThen(
			func(field string) string { return msg.NewKeyTitle(name, nt.what+" "+field) },
			func(_ Model, field string, text []byte) confirmContent { return build(field, text) })
	case "score":
		return m.askScoreThen(msg.NewKeyTitle(name, nt.what), func(_ Model, score string, text []byte) confirmContent { return build(score, text) })
	}
	return m.showOverlay(newEditor(m, editSpec{
		Title: title(""),
		Fresh: true,
		Write: func(_ Model, text []byte) confirmContent { return build("", text) },
	})), nil
}

// absent is the verify of a create without NX: the name must be free.
func absent(name string) func(executor.Executor) error {
	return func(exec executor.Executor) error {
		n, err := intOf(exec.Do(context.Background(), executor.Cmd{Args: []any{"EXISTS", name}, Auto: true}))
		switch {
		case err != nil:
			return err
		case n != 0:
			return errKeyTaken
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
