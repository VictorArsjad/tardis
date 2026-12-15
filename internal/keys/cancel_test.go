package keys_test

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/keys"
)

// A walk over empty pages stops when the user restarts with ctrl-r or quits.
func TestKEYS8_EmptyPageWalkStopsOnCtrlRAndOnStop(t *testing.T) {
	for name, interrupt := range map[string]func(m keys.Model) keys.Model{
		"ctrl-r": func(m keys.Model) keys.Model {
			m, _ = m.Act(keymap.Refresh)
			return m
		},
		"quit": func(m keys.Model) keys.Model { m.Stop(); return m },
	} {
		t.Run(name, func(t *testing.T) {
			f := executor.NewFake(t)
			var m keys.Model
			calls := 0
			f.ScriptFunc("SCAN", func([]any) executor.Reply {
				calls++
				if calls == 3 {
					m = interrupt(m)
				}
				return executor.Reply{Value: []any{"7", []any{}}}
			})
			m = keys.New(f)
			var cmd tea.Cmd
			m, cmd = m.Start()
			msg := cmd()
			if calls != 3 {
				t.Errorf("walk sent %d SCANs after the interrupt at call 3, want 3", calls)
			}
			if _, c := m.Update(msg); c != nil {
				t.Error("a cancelled walk must not flash")
			}
		})
	}
}
