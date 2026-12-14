package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/keys"
	"github.com/VictorArsjad/tardis/internal/msg"
)

// The key actions d t p r y (EDIT-2, 6, 7, 8). They act on the selected key in
// the keys list and on the open key in the value pane. Each write asks for its
// input if it needs one, then goes through the confirm dialog (confirm.go); the
// follow-up refreshes the header and the row (EDIT-11).

// askState is the open input of `t` or `r`: the bottom-line prompt (the same
// widget as `:` and `/`) and what its text is for.
type askState struct {
	Prompt
	kind keymap.Action // SetTTL or Rename
	name string        // the key the answer is for
	// submit, when set, takes the answer instead of kind (ticket 17's
	// prompts: a score, a key name). The prompt is closed when it runs.
	submit func(Model, string) (Model, tea.Cmd)
}

// target is the key a key action acts on.
func (m Model) target() (keys.Entry, bool) {
	if m.nav.deep() {
		return m.nav.top().entry, true
	}
	return m.keys.Selected()
}

// keyAction routes d t p r y.
func (m Model) keyAction(a keymap.Action) (Model, tea.Cmd) {
	e, ok := m.target()
	if !ok || (m.writing && a != keymap.CopyKey) { // a write is in flight: its reply may open the next dialog
		return m, nil
	}
	switch a {
	case keymap.Delete:
		return m.showOverlay(confirmContent{cmds: []executor.Cmd{{Args: []any{"UNLINK", e.Name}}}, done: unlinked(e.Name)}), nil
	case keymap.Persist:
		return m.showOverlay(m.persistDialog(e.Name)), nil
	case keymap.SetTTL:
		m.ask = askState{Prompt: NewPrompt(msg.TTLPrompt(e.Name)).Open(), kind: a, name: e.Name}
	case keymap.Rename:
		m.ask = askState{Prompt: NewPrompt(msg.RenamePrompt(e.Name)).Open(), kind: a, name: e.Name}
	case keymap.CopyKey:
		return m.copyText(e.Name, msg.KeyNameTooLong(len(e.Name)))
	}
	return m, nil
}

// askKey sends a key press to the open input and acts on its answer.
func (m Model) askKey(k tea.KeyPressMsg) (Model, tea.Cmd) {
	var res PromptResult
	m.ask.Prompt, res = m.ask.Update(k, nil)
	if res.Event != PromptSubmitted {
		return m, nil
	}
	if m.ask.submit != nil {
		return m.ask.submit(m, res.Text)
	}
	switch m.ask.kind {
	case keymap.AddElem:
		return m.submitFieldName(m.ask.name, res.Text)
	case keymap.SetTTL:
		return m.submitTTL(m.ask.name, res.Text)
	default:
		return m.submitRename(m.ask.name, res.Text)
	}
}

func (m Model) persistDialog(name string) confirmContent {
	return confirmContent{cmds: []executor.Cmd{{Args: []any{"PERSIST", name}}}, done: ttlChanged(name)}
}

// submitTTL: whole seconds from 1 are EXPIRE; empty or -1 is PERSIST (EDIT-6).
func (m Model) submitTTL(name, text string) (Model, tea.Cmd) {
	text = strings.TrimSpace(text)
	if text == "" || text == "-1" {
		return m.showOverlay(m.persistDialog(name)), nil
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || n < 1 {
		return m.Show(msg.BadTTL())
	}
	return m.showOverlay(confirmContent{cmds: []executor.Cmd{{Args: []any{"EXPIRE", name, n}}}, done: ttlChanged(name)}), nil
}

// submitRename asks RENAMENX first; a taken name is the next question (EDIT-7).
func (m Model) submitRename(old, to string) (Model, tea.Cmd) {
	switch to {
	case "":
		return m.Show(msg.RenameEmpty())
	case old:
		return m.Show(msg.RenameSame())
	}
	return m.showOverlay(confirmContent{cmds: []executor.Cmd{{Args: []any{"RENAMENX", old, to}}}, done: renamedNX(old, to)}), nil
}

// renamedNX: RENAMENX answered 1, the key is renamed; 0, the name is taken and
// RENAME, which overwrites it, needs its own confirmation.
func renamedNX(old, to string) writeDone {
	return func(m Model, rs []executor.Result) (Model, tea.Cmd) {
		n, err := intOf(rs[0])
		switch {
		case err == nil && n == 0:
			return m.confirmFromReply(confirmContent{
				cmds: []executor.Cmd{{Args: []any{"RENAME", old, to}}},
				note: msg.Overwrite(to),
				done: renamed(old, to),
			}, msg.RenameTaken(to))
		case err == nil && n == 1:
			return renamed(old, to)(m, rs)
		}
		return m.Show(msg.UnexpectedReply("RENAMENX", rs[0].Value))
	}
}

// unlinked removes the row, and closes the value pane if it shows the key.
func unlinked(name string) writeDone {
	return func(m Model, _ []executor.Result) (Model, tea.Cmd) {
		m.keys = m.keys.Remove(name)
		cmds := []tea.Cmd{m.refresh()}
		if m.nav.deep() && m.nav.top().entry.Name == name {
			m.nav = m.nav.pop()
			m = m.closeValue()
			var fl tea.Cmd
			m, fl = m.Show(msg.KeyDeleted(name))
			cmds = append(cmds, fl)
		}
		return m, tea.Batch(cmds...)
	}
}

// ttlChanged re-reads the TTL of the key (EXPIRE and PERSIST), and refreshes the header.
func ttlChanged(name string) writeDone {
	return func(m Model, _ []executor.Result) (Model, tea.Cmd) {
		return m, tea.Batch(m.refresh(), readTTL(m.exec, m.db, name))
	}
}

// renamed re-reads TYPE and TTL of the new name, and refreshes the header.
func renamed(old, to string) writeDone {
	return func(m Model, _ []executor.Result) (Model, tea.Cmd) {
		return m, tea.Batch(m.refresh(), readRenamed(m.exec, m.db, old, to))
	}
}

// ttlReadMsg is the TTL a write left a key with.
type ttlReadMsg struct {
	db   int
	name string
	ttl  int64
	err  error
}

// renamedMsg is what a renamed key is now.
type renamedMsg struct {
	db      int
	old, to string
	typ     string
	ttl     int64
	err     error
}

var errReply = errors.New("unexpected reply")

func intOf(r executor.Result) (int64, error) {
	if r.Err != nil {
		return 0, r.Err
	}
	if n, ok := r.Value.(int64); ok {
		return n, nil
	}
	return 0, errReply
}

// The row refreshes are Auto: the command bar keeps showing the write.
func readTTL(exec executor.Executor, db int, name string) tea.Cmd {
	return func() tea.Msg {
		ttl, err := intOf(exec.Do(context.Background(), executor.Cmd{Args: []any{"TTL", name}, Auto: true}))
		return ttlReadMsg{db, name, ttl, err}
	}
}

func readRenamed(exec executor.Executor, db int, old, to string) tea.Cmd {
	return func() tea.Msg {
		rs := exec.Pipeline(context.Background(), []executor.Cmd{
			{Args: []any{"TYPE", to}, Auto: true},
			{Args: []any{"TTL", to}, Auto: true},
		})
		ttl, err := intOf(rs[1])
		if err == nil && rs[0].Err != nil {
			err = rs[0].Err
		}
		return renamedMsg{db: db, old: old, to: to, typ: fmt.Sprint(rs[0].Value), ttl: ttl, err: err}
	}
}

// ttlRead updates the row, and the value pane if it shows the key.
func (m Model) ttlRead(r ttlReadMsg) (Model, tea.Cmd) {
	if r.db != m.db {
		return m, nil
	}
	if r.err != nil {
		return m.showFailure(r.err, msg.ReadFailed)
	}
	if r.ttl == -2 { // the key is gone: it expired right after the write (VIEW-12)
		if m.nav.deep() && m.nav.top().entry.Name == r.name {
			return m.keyGone(r.name)
		}
		return m.keyRemoved(r.name)
	}
	m.keys = m.keys.SetTTL(r.name, r.ttl)
	if e := m.nav.top().entry; m.nav.deep() && e.Name == r.name {
		e.TTL, e.TTLKnown = r.ttl, true
		m.nav = m.nav.withEntry(e)
		m.val.info.TTL = r.ttl
	}
	return m, nil
}

// renameRead puts the new name on the row, and on the value pane if it shows the key.
func (m Model) renameRead(r renamedMsg) (Model, tea.Cmd) {
	if r.db != m.db {
		return m, nil
	}
	if r.err != nil {
		return m.showFailure(r.err, msg.ReadFailed)
	}
	if r.typ == "none" { // the renamed key is gone already (VIEW-12)
		if m.nav.deep() && m.nav.top().entry.Name == r.old {
			return m.keyGone(r.old)
		}
		return m.keyRemoved(r.old)
	}
	m.keys = m.keys.Rename(r.old, r.to, r.typ, r.ttl)
	if e := m.nav.top().entry; m.nav.deep() && e.Name == r.old {
		e.Name, e.Type, e.TTL, e.TTLKnown = r.to, r.typ, r.ttl, true
		m.nav = m.nav.withEntry(e)
		m.val.info.Type, m.val.info.TTL = r.typ, r.ttl
	}
	return m, nil
}
