package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/executor"
)

type stillClock struct{}

func (stillClock) Now() time.Time                                      { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
func (stillClock) Tick(time.Duration, func(time.Time) tea.Msg) tea.Cmd { return nil }

// drive feeds msg to m and runs every command to completion.
func drive(m Model, msg tea.Msg) Model {
	pending := []tea.Msg{msg}
	for len(pending) > 0 {
		next := pending[0]
		pending = pending[1:]
		if b, ok := next.(tea.BatchMsg); ok {
			for _, c := range b {
				if c != nil {
					pending = append(pending, c())
				}
			}
			continue
		}
		if next == nil {
			continue
		}
		m2, c := m.Update(next)
		m = m2.(Model)
		if c != nil {
			pending = append(pending, c())
		}
	}
	return m
}

func ykey() tea.Msg { return tea.KeyPressMsg{Code: 'y', Text: "y"} }

func sent(f *executor.Fake) []string {
	var out []string
	for _, r := range f.Records() {
		out = append(out, r.Display())
	}
	return out
}

func twoCommands(f *executor.Fake, second executor.Reply) []executor.Cmd {
	f.Script("PERSIST", executor.Reply{Value: int64(1)}, 0)
	f.Script("EXPIRE", second, 0)
	f.Script("INFO", executor.Reply{Value: "# Server\r\n"}, 0)
	f.Script("DBSIZE", executor.Reply{Value: int64(1)}, 0)
	return []executor.Cmd{{Args: []any{"PERSIST", "k"}}, {Args: []any{"EXPIRE", "k", 5}}}
}

// A write that fails after an earlier command went through still refreshes: the
// first command changed the key.
func TestEDIT11_AWriteThatFailsPartwayStillRefreshes(t *testing.T) {
	f := executor.NewFake(t)
	cmds := twoCommands(f, executor.Reply{Err: errors.New("ERR boom")})
	m := New(f, Options{Clock: stillClock{}})
	refreshed := false
	m = m.showOverlay(confirmContent{
		cmds: cmds,
		done: func(m Model, _ []executor.Result) (Model, tea.Cmd) {
			t.Error("done ran after a failure")
			return m, nil
		},
		partial: func(m Model, _ []executor.Result) (Model, tea.Cmd) { refreshed = true; return m, nil },
	})
	m = drive(m, ykey())
	if !slices.Equal(sent(f), []string{"PERSIST k", "EXPIRE k 5"}) {
		t.Errorf("sent %v", sent(f))
	}
	if !refreshed {
		t.Error("the partial refresh did not run")
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "ERR boom") {
		t.Errorf("no error flash:\n%s", ansi.Strip(m.View().Content))
	}
}

// Without its own refresh, a partial failure refreshes the header at least.
func TestEDIT11_APartialFailureWithoutAHookRefreshesTheHeader(t *testing.T) {
	f := executor.NewFake(t)
	cmds := twoCommands(f, executor.Reply{Err: errors.New("ERR boom")})
	m := New(f, Options{Clock: stillClock{}})
	m = m.showOverlay(confirmContent{cmds: cmds, done: func(m Model, _ []executor.Result) (Model, tea.Cmd) { return m, nil }})
	drive(m, ykey())
	if got := sent(f); !slices.Equal(got, []string{"PERSIST k", "EXPIRE k 5", "INFO", "DBSIZE"}) {
		t.Errorf("sent %v", got)
	}
}

// A failure of the first command refreshes nothing: nothing changed.
func TestEDIT11_AFirstCommandFailureRefreshesNothing(t *testing.T) {
	f := executor.NewFake(t)
	cmds := twoCommands(f, executor.Reply{Value: int64(1)})
	f.Script("PERSIST", executor.Reply{Err: errors.New("ERR boom")}, 0)
	m := New(f, Options{Clock: stillClock{}})
	m = m.showOverlay(confirmContent{cmds: cmds, done: func(m Model, _ []executor.Result) (Model, tea.Cmd) { return m, nil }})
	drive(m, ykey())
	if got := sent(f); !slices.Equal(got, []string{"PERSIST k"}) {
		t.Errorf("sent %v", got)
	}
}

// Sequential is the default: the commands go one by one and stop at an error.
// atomic sends them between MULTI and EXEC.
func TestEDIT1_AtomicConfirmsSendAMultiExecTransactionAndTheDefaultIsSequential(t *testing.T) {
	for _, atomic := range []bool{false, true} {
		f := executor.NewFake(t)
		cmds := twoCommands(f, executor.Reply{Value: int64(1)})
		m := New(f, Options{Clock: stillClock{}})
		done := false
		m = m.showOverlay(confirmContent{cmds: cmds, atomic: atomic, done: func(m Model, _ []executor.Result) (Model, tea.Cmd) { done = true; return m, nil }})
		drive(m, ykey())
		want := []string{"PERSIST k", "EXPIRE k 5"}
		if atomic {
			want = []string{"MULTI", "PERSIST k", "EXPIRE k 5", "EXEC"}
		}
		if got := sent(f); !slices.Equal(got, want) || !done {
			t.Errorf("atomic=%v: sent %v (done %v), want %v", atomic, got, done, want)
		}
	}
}

func TestEDIT1_AnAtomicConfirmWhoseCommandFailsFlashesAndRefreshes(t *testing.T) {
	f := executor.NewFake(t)
	cmds := twoCommands(f, executor.Reply{Err: errors.New("ERR boom")})
	m := New(f, Options{Clock: stillClock{}})
	m = m.showOverlay(confirmContent{cmds: cmds, atomic: true, done: func(m Model, _ []executor.Result) (Model, tea.Cmd) { t.Error("done ran"); return m, nil }})
	m = drive(m, ykey())
	if got := sent(f); !slices.Equal(got, []string{"MULTI", "PERSIST k", "EXPIRE k 5", "EXEC", "INFO", "DBSIZE"}) {
		t.Errorf("sent %v", got)
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "ERR boom") {
		t.Error("no error flash")
	}
	_ = context.Background
}
