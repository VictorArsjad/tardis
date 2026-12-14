package app

import (
	"bytes"
	"math"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/value"
)

// The set and sorted set edits (EDIT-4, 5). The identity of an element is its
// member, which the window always holds whole (value.Table), so none of these
// can send a prefix. Like the other edits they are last-write-wins.

// inWindow reports whether the window shows member in its first column. A
// member on another page of a large key is not found: the note this feeds is
// best effort, as the hash overwrite warning is.
func (m Model) inWindow(member []byte) bool {
	t, ok := m.val.win.(value.Table)
	if !ok {
		return false
	}
	_, found := t.Index(0, member)
	return found
}

// addSetMember is `a` on a set: SADD key member.
func (m Model) addSetMember(key string) (Model, tea.Cmd) {
	return m.showOverlay(newEditor(m, editSpec{
		Title: msg.AddTitle(key, "set member"),
		Fresh: true,
		Write: func(m Model, text []byte) confirmContent {
			c := confirmContent{
				cmds:      []executor.Cmd{{Args: []any{"SADD", key, string(text)}}},
				abbrevArg: 2, // SADD key member
				done:      written(key, text),
			}
			if m.inWindow(text) {
				c.note = msg.MemberInSet()
			}
			return c
		},
	})), nil
}

// deleteSetMember is `d` on a set row: SREM key member.
func (m Model) deleteSetMember(key string) (Model, tea.Cmd) {
	member, ok, why := m.selectedElement(0)
	if !ok {
		return m.refuse(why)
	}
	return m.showOverlay(confirmContent{
		cmds: []executor.Cmd{{Args: []any{"SREM", key, string(member)}}},
		done: written(key, nil),
	}), nil
}

// editSetMember is `e` on a set row: a member has no value, so editing it is
// removing the old and adding the new, in one dialog and one MULTI/EXEC: no
// other client sees the set with both or neither. A member that was not
// changed sends nothing.
func (m Model) editSetMember(key string) (Model, tea.Cmd) {
	old, ok, why := m.selectedElement(0)
	if !ok {
		return m.refuse(why)
	}
	if why := editableText(old); why != nil {
		return m.refuse(why)
	}
	return m.showOverlay(newEditor(m, editSpec{
		Title: msg.EditTitle(key, "set member"),
		Text:  old,
		Write: func(m Model, text []byte) confirmContent {
			c := confirmContent{
				cmds: []executor.Cmd{
					{Args: []any{"SREM", key, string(old)}},
					{Args: []any{"SADD", key, string(text)}},
				},
				atomic:    true,
				abbrevArg: 2, // SREM key member, SADD key member
				done:      written(key, text),
			}
			if m.inWindow(text) {
				c.note = msg.MemberInSetOnEdit()
			}
			return c
		},
	})), nil
}

// validScore reports whether text is a number Redis takes as a score: a
// float, or inf, +inf, -inf. NaN and anything else is refused. The text is
// only checked: what is sent is exactly what the user typed.
func validScore(text string) bool {
	f, err := strconv.ParseFloat(text, 64)
	return err == nil && !math.IsNaN(f)
}

// editZScore is `e` on a sorted set row: the score of the member, asked on the
// bottom line with the current one in it, then ZADD key XX score member (XX:
// only a member that is still there is changed, never created).
func (m Model) editZScore(key string) (Model, tea.Cmd) {
	member, ok, why := m.selectedElement(0)
	if !ok {
		return m.refuse(why)
	}
	old, ok, why := m.selectedElement(1)
	if !ok {
		return m.refuse(why)
	}
	m.ask = askState{
		Prompt: NewPrompt(msg.ScorePrompt(string(member))).OpenWith(string(old)),
		submit: func(m Model, text string) (Model, tea.Cmd) {
			switch {
			case !validScore(text):
				return m.Show(msg.ScoreBad())
			case bytes.Equal([]byte(text), old):
				return m.Show(msg.Unchanged())
			}
			return m.showOverlay(confirmContent{
				cmds: []executor.Cmd{{Args: []any{"ZADD", key, "XX", text, string(member)}}},
				done: written(key, member),
			}), nil
		},
	}
	return m, nil
}

// addZMember is `a` on a sorted set: the score on the bottom line, then the
// member in the editor (its bytes stay exact), then ZADD key score member.
func (m Model) addZMember(key string) (Model, tea.Cmd) {
	m.ask = askState{
		Prompt: NewPrompt(msg.ScoreNewPrompt).Open(),
		submit: func(m Model, score string) (Model, tea.Cmd) {
			if !validScore(score) {
				return m.Show(msg.ScoreBad())
			}
			return m.showOverlay(newEditor(m, editSpec{
				Title: msg.AddTitle(key, "sorted set member"),
				Fresh: true,
				Write: func(m Model, member []byte) confirmContent {
					c := confirmContent{
						cmds:      []executor.Cmd{{Args: []any{"ZADD", key, score, string(member)}}},
						abbrevArg: 3, // ZADD key score member
						done:      written(key, member),
					}
					if m.inWindow(member) {
						c.note = msg.MemberInZSet(score)
					}
					return c
				},
			})), nil
		},
	}
	return m, nil
}

// deleteZMember is `d` on a sorted set row: ZREM key member.
func (m Model) deleteZMember(key string) (Model, tea.Cmd) {
	member, ok, why := m.selectedElement(0)
	if !ok {
		return m.refuse(why)
	}
	return m.showOverlay(confirmContent{
		cmds: []executor.Cmd{{Args: []any{"ZREM", key, string(member)}}},
		done: written(key, nil),
	}), nil
}
