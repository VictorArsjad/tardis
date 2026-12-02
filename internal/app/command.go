package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/flash"
)

// databases is how many databases Tab offers after `:db `. Redis defaults to
// 16; reading `databases` with CONFIG GET would cost a round trip and fail
// where CONFIG is denied, so the real count is not asked for (a higher index
// can still be typed, and Redis answers for it).
const databases = 16

// internalCommands are the words reserved for tardis (RAW-4); everything else
// is for ticket 18's raw commands.
var internalCommands = []string{"db ", "q"}

// selectedMsg is the reply to a `:db` SELECT.
type selectedMsg struct {
	db  int
	err error
}

// completeCommand is the `:` prompt's Tab hook: command names first, then the
// database numbers after `:db `.
func completeCommand(text string) []string {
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
	for n := range databases {
		if s := strconv.Itoa(n); strings.HasPrefix(s, arg) {
			out = append(out, "db "+s)
		}
	}
	return out
}

// promptKey sends a key press to the open `:` prompt and acts on its result.
func (m Model) promptKey(k tea.KeyPressMsg) (Model, tea.Cmd) {
	var ev PromptEvent
	var text string
	m.cmd, ev, text = m.cmd.Update(k)
	if ev == PromptSubmitted {
		return m.runCommand(text)
	}
	return m, nil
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
	return m, func() tea.Msg {
		return selectedMsg{db: n, err: m.exec.Select(context.Background(), n).Err}
	}
}

// selected applies the SELECT reply: on success the keyspace reloads from
// cursor 0 and the header counts are refreshed; on error nothing changes.
func (m Model) selected(msg selectedMsg) (Model, tea.Cmd) {
	if msg.err != nil {
		return m.Flash(flash.Error, "SELECT failed: "+msg.err.Error())
	}
	m.db = msg.db
	var load tea.Cmd
	m.keys, load = m.keys.Restart()
	return m, tea.Batch(load, m.refreshOnce())
}
