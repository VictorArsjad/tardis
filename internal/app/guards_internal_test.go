package app

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// S6: the command a type-back dialog holds is not Confirmed when the plan is
// built; only the Enter that matches the typed text makes it so.
func TestRAW5_TheFlushIsConfirmedOnlyByTheMatchingEnter(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("FLUSHDB", executor.Reply{Value: "OK"}, 0)
	f.Script("INFO", executor.Reply{Value: "# Server\r\n"}, 0)
	f.Script("DBSIZE", executor.Reply{Value: int64(0)}, 0)
	clk := &handClock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	m := New(f, Options{Clock: clk})
	m, _ = m.rawClassify(rawPlan{typed: []string{"FLUSHDB"}}, false)
	tb, ok := m.over.content.(typeBackContent)
	if !ok {
		t.Fatalf("no type-back dialog: %T", m.over.content)
	}
	if tb.cmd.Confirmed {
		t.Error("the plan's command was Confirmed before the user typed anything")
	}
	clk.now = clk.now.Add(time.Second)
	key := func(s string) tea.KeyPressMsg {
		if s == "enter" {
			return tea.KeyPressMsg{Code: tea.KeyEnter}
		}
		return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
	}
	for _, k := range []string{"d", "b", "1", "enter"} { // the wrong text cancels
		m = drive(m, key(k))
	}
	if len(f.Records()) != 0 {
		t.Fatalf("a wrong text sent %v", sent(f))
	}
	m, _ = m.rawClassify(rawPlan{typed: []string{"FLUSHDB"}}, false)
	clk.now = clk.now.Add(time.Second)
	for _, k := range []string{"d", "b", "0", "enter"} {
		m = drive(m, key(k))
	}
	var flush *executor.Record
	for _, r := range f.Records() {
		if r.Display() == "FLUSHDB" {
			r := r
			flush = &r
		}
	}
	if flush == nil || !flush.Confirmed {
		t.Errorf("the typed-back FLUSHDB is not Confirmed: %+v", flush)
	}
	if bad := executor.ForbiddenIn(f.Records()); len(bad) != 0 {
		t.Errorf("forbidden: %v", bad)
	}
}

type handClock struct{ now time.Time }

func (c *handClock) Now() time.Time                                    { return c.now }
func (*handClock) Tick(time.Duration, func(time.Time) tea.Msg) tea.Cmd { return nil }
