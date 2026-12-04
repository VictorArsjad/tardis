package app

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/overlay"
)

// The confirm dialog (EDIT-1, ADR-0003) is the one way a write reaches Redis
// from a key: every write builds a confirmContent with the commands it wants
// sent. The dialog shows exactly cmds, and y sends exactly cmds (the same
// slice), so what the user read is what the executor gets. Default is No: Enter
// and Esc cancel. Tickets 16, 17 and 19 reuse it with their own commands.

// writeDone runs once every command of a confirmed write was accepted by
// Redis, with their results: it refreshes what the write changed (EDIT-11) or,
// for a RENAMENX that found the name taken, asks the next question.
type writeDone func(Model, []executor.Result) (Model, tea.Cmd)

// confirmContent is the confirm dialog overlay.
type confirmContent struct {
	cmds []executor.Cmd
	note string // a warning shown above the commands, empty for none
	done writeDone
}

// confirm opens the dialog for c. The header refresh pauses while it is open.
func (m Model) confirm(c confirmContent) Model { return m.showOverlay(c) }

// cmdText is a command as the dialog shows it: arguments escaped to be safe to
// draw, as the log and the command bar show them.
func cmdText(c executor.Cmd) string {
	parts := make([]string, len(c.Args))
	for i, a := range c.Args {
		parts[i] = layout.EscapeName(fmt.Sprint(a))
	}
	return strings.Join(parts, " ")
}

const confirmIndent = "  "

// Rebuild is the dialog: the warning, if any, then each command, the last one
// followed by the question. Long lines wrap so that no part of a command is cut.
func (c confirmContent) Rebuild(m Model) overlay.Box {
	wrapW := max(10, m.w-12)
	var lines []string
	add := func(text string) {
		for _, l := range strings.Split(ansi.Hardwrap(text, wrapW, true), "\n") {
			lines = append(lines, confirmIndent+l)
		}
	}
	lines = append(lines, "")
	if c.note != "" {
		add(c.note)
		lines = append(lines, "")
	}
	for i, cmd := range c.cmds {
		text := cmdText(cmd)
		if i == len(c.cmds)-1 {
			text += " " + msg.ConfirmQuestion
		}
		add(text)
	}
	lines = append(lines, "")
	return overlay.New(msg.ConfirmTitle, keymap.FooterLine(keymap.Confirm, m.keyCtx()), lines)
}

// Key: y sends the commands; n, Enter and Esc cancel; every other key does
// nothing.
func (c confirmContent) Key(m Model, k tea.KeyPressMsg) (Model, tea.Cmd) {
	switch a, _ := keymap.Match(keymap.Confirm, m.keyCtx(), k.String()); a {
	case keymap.ConfirmYes:
		return m.closeOverlay(), c.send(m.exec)
	case keymap.ConfirmNo:
		return m.closeOverlay(), nil
	}
	return m, nil
}

// wroteMsg is the outcome of a confirmed write: the results of the commands
// that were sent, in order. A command that fails ends the run, so the last
// result is the error when there is one (a LSET that fails must not be
// followed by its LREM).
type wroteMsg struct {
	done    writeDone
	results []executor.Result
}

func (c confirmContent) send(exec executor.Executor) tea.Cmd {
	cmds, done := c.cmds, c.done
	return func() tea.Msg {
		var rs []executor.Result
		for _, cmd := range cmds {
			r := exec.Do(context.Background(), cmd)
			rs = append(rs, r)
			if r.Err != nil {
				break
			}
		}
		return wroteMsg{done, rs}
	}
}

// wrote handles the outcome of a write: an error is a flash and changes
// nothing; otherwise the write's own follow-up runs.
func (m Model) wrote(w wroteMsg) (Model, tea.Cmd) {
	if n := len(w.results); n > 0 && w.results[n-1].Err != nil {
		return m.Show(msg.WriteFailed(w.results[n-1].Err))
	}
	if w.done == nil {
		return m, m.refresh()
	}
	return w.done(m, w.results)
}
