package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/flash"
)

// internalCommands are the words reserved for tardis (RAW-4); everything else
// is for ticket 18's raw commands.
var internalCommands = []string{"db ", "q"}

// selectedMsg is the reply to a `:db` SELECT.
type selectedMsg struct {
	db  int
	err error
}

// selectingText is the flash for a `:db` typed while a SELECT is in flight.
const selectingText = "SELECT in progress"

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
	var res PromptResult
	m.cmd, res = m.cmd.Update(k, m.completeCommand())
	if res.Event == PromptSubmitted {
		return m.runCommand(res.Text)
	}
	return m, nil
}

// filterKey sends a key press to the open `/` prompt. Enter applies the text
// as the filter (an empty text clears it); Esc closes the prompt and leaves
// the filter as it was.
func (m Model) filterKey(k tea.KeyPressMsg) (Model, tea.Cmd) {
	var res PromptResult
	m.flt, res = m.flt.Update(k, nil)
	if res.Event != PromptSubmitted {
		return m, nil
	}
	if strings.TrimSpace(res.Text) == "" && m.keys.Filter() == "" {
		return m, nil
	}
	var cmd tea.Cmd
	m.keys, cmd = m.keys.SetFilter(res.Text)
	return m, cmd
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
	// Reserved for raw commands (RAW-4, ticket 18).
	return m.Flash(flash.Info, "not implemented yet")
}

// selectDB starts `:db <n>`: Redis answers in selectedMsg, and only then does
// the model change database.
func (m Model) selectDB(args []string) (Model, tea.Cmd) {
	if len(args) != 1 {
		return m.Flash(flash.Error, "usage: :db <n>")
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 0 {
		return m.Flash(flash.Error, fmt.Sprintf("%q is not a database number", args[0]))
	}
	if m.selecting {
		return m.Flash(flash.Info, selectingText)
	}
	m.selecting = true
	return m, func() tea.Msg {
		return selectedMsg{db: n, err: m.exec.Select(context.Background(), n).Err}
	}
}

// selected applies the SELECT reply: on success the keyspace reloads from
// cursor 0 and the header counts are refreshed; on error nothing changes.
func (m Model) selected(msg selectedMsg) (Model, tea.Cmd) {
	m.selecting = false
	if msg.err != nil {
		return m.Flash(flash.Error, "SELECT failed: "+msg.err.Error())
	}
	m.db = msg.db
	var load tea.Cmd
	m.keys, load = m.keys.Restart()
	return m, tea.Batch(load, m.refresh())
}
