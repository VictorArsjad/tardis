package app

import (
	"context"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/msg"
)

// internalCommands are the words reserved for tardis (RAW-4), from the keymap's
// command rows; everything else is for ticket 18's raw commands.
var internalCommands = keymap.Commands()

// selectedMsg is the reply to a `:db` SELECT.
type selectedMsg struct {
	db  int
	err error
}

// completeCommand is the `:` prompt's Tab hook: command names first, then, after
// `:db `, the databases that hold keys (the latest INFO) and the current one
// (PRD A9). It is built per key press from the model's current state.
func (m Model) completeCommand() func(string) []string {
	return func(text string) []string {
		name, arg, hasArg := strings.Cut(text, " ")
		var out []string
		if !hasArg {
			for _, c := range internalCommands {
				if strings.HasPrefix(c, text) {
					out = append(out, c)
				}
			}
			if len(out) == 0 && text != "" { // a prefix of an internal command stays that command's (`d` is db, not DEL)
				out = m.rawNames(text) // RAW-2
			}
			return out
		}
		if name != "db" {
			return nil
		}
		dbs := append(slices.Clone(m.hdr.state.Info.Databases), m.db)
		slices.Sort(dbs)
		for _, n := range slices.Compact(dbs) {
			if s := strconv.Itoa(n); strings.HasPrefix(s, arg) {
				out = append(out, "db "+s)
			}
		}
		return out
	}
}

// promptKey sends a key press to the open `:` prompt and acts on its result.
func (m Model) promptKey(k tea.KeyPressMsg) (Model, tea.Cmd) {
	var fetch tea.Cmd
	if k.String() == "tab" && m.raw.fetch == namesIdle && !strings.Contains(m.cmd.Text(), " ") {
		m.raw.fetch, fetch = namesLoading, m.fetchNames() // the first Tab asks for the names, once
	}
	var res PromptResult
	m.cmd, res = m.cmd.Update(k, m.completeCommand())
	if res.Event == PromptSubmitted {
		return m.runCommand(res.Text)
	}
	return m, fetch
}

// runCommand runs a line submitted at the `:` prompt.
func (m Model) runCommand(line string) (Model, tea.Cmd) {
	words := strings.Fields(line)
	switch {
	case len(words) == 0:
		return m, nil
	case len(words) == 1 && words[0] == "q":
		m.keys.Stop()
		return m, tea.Quit
	case words[0] == "db":
		return m.selectDB(words[1:])
	}
	return m.runRaw(line) // everything else is a raw command (RAW-4)
}

// selectDB starts `:db <n>`: Redis answers in selectedMsg, and only then does
// the model change database.
func (m Model) selectDB(args []string) (Model, tea.Cmd) {
	if len(args) != 1 {
		return m.Show(msg.DBUsage())
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 0 {
		return m.Show(msg.NotADatabase(args[0]))
	}
	if m.selecting {
		return m.Show(msg.SelectInProgress())
	}
	m.selecting = true
	return m, func() tea.Msg {
		return selectedMsg{db: n, err: m.exec.Select(context.Background(), n).Err}
	}
}

// selected applies the SELECT reply: on success the keyspace reloads from
// cursor 0 and the header counts are refreshed; on error nothing changes.
func (m Model) selected(rep selectedMsg) (Model, tea.Cmd) {
	m.selecting = false
	if rep.err != nil {
		return m.showFailure(rep.err, msg.SelectFailed)
	}
	m.db = rep.db
	m.raw.gen++      // commands typed before this switch are not meant for this database
	m.nav = newNav() // the open key belongs to the old database
	m = m.closeValue()
	var load tea.Cmd
	m.keys, load = m.keys.Restart()
	return m, tea.Batch(load, m.refresh())
}
