package app

import (
	"bytes"
	"context"
	"errors"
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
// changed sends nothing. If another client removed the old member meanwhile,
// SREM answers 0 and SADD still adds: the net effect is an add, which is what
// the user typed.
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
//
// Go's ParseFloat and Redis's strtod-based parser differ in two corners, and
// the server has the last word (its error is flashed as any write error):
//   - 1e-400 underflows to 0: Go accepts it, Redis refuses it (ERANGE with a
//     zero result). It passes this check and the server turns it down;
//   - hexadecimal without an exponent, such as 0x10: Go refuses it, strtod
//     reads 16, so a score Redis would take is refused here.
//
// The first lets a bad score reach the dialog (the server refuses it, nothing
// is written); the second refuses a good one. Neither writes a wrong score.
func validScore(text string) bool {
	f, err := strconv.ParseFloat(text, 64)
	return err == nil && !math.IsNaN(f)
}

// errMemberGone is what memberStill answers for a member that is not there.
var errMemberGone = errors.New("sorted set member gone")

// memberStill is the score edit's last look (confirmContent.verify). XX makes
// ZADD change a member that is there and never create one, but its reply is 0
// both for a member that is gone and for a score that did not change, and with
// CH it would still be 0 when the typed score equals the old one. ZSCORE tells
// them apart: a member that is gone stops the write, and nothing is sent. Best
// effort: it can go between ZSCORE and ZADD, and then XX creates nothing.
func memberStill(key string, member []byte) func(executor.Executor) error {
	return func(exec executor.Executor) error {
		r := exec.Do(context.Background(), executor.Cmd{Args: []any{"ZSCORE", key, string(member)}, Auto: true})
		switch {
		case r.Err != nil:
			return r.Err
		case r.Value == nil:
			return errMemberGone
		}
		return nil
	}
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
				cmds:   []executor.Cmd{{Args: []any{"ZADD", key, "XX", text, string(member)}}},
				verify: memberStill(key, member),
				done:   written(key, member),
			}), nil
		},
	}
	return m, nil
}

// askScoreThen is the score prompt followed by the editor for the member (its
// bytes stay exact, which a second prompt would not keep): `a` on a sorted set
// and the first member of a new one are these two steps with another title and
// command. A score Redis would refuse is an error and no editor opens.
func (m Model) askScoreThen(title string, build func(m Model, score string, member []byte) confirmContent) (Model, tea.Cmd) {
	m.ask = askState{Prompt: NewPrompt(msg.ScoreNewPrompt).Open(), submit: func(m Model, score string) (Model, tea.Cmd) {
		if !validScore(score) {
			return m.Show(msg.ScoreBad())
		}
		return m.showOverlay(newEditor(m, editSpec{
			Title: title,
			Fresh: true,
			Write: func(m Model, member []byte) confirmContent { return build(m, score, member) },
		})), nil
	}}
	return m, nil
}

// addZMember is `a` on a sorted set: ZADD key score member.
func (m Model) addZMember(key string) (Model, tea.Cmd) {
	return m.askScoreThen(msg.AddTitle(key, "sorted set member"), func(m Model, score string, member []byte) confirmContent {
		c := confirmContent{
			cmds:      []executor.Cmd{{Args: []any{"ZADD", key, score, string(member)}}},
			abbrevArg: 3, // ZADD key score member
			done:      written(key, member),
		}
		if m.inWindow(member) {
			c.note = msg.MemberInZSet(score)
		}
		return c
	})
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
