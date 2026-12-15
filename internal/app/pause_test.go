package app

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
)

type tickRecorder struct{ waits []time.Duration }

func (*tickRecorder) Now() time.Time { return time.Time{} }
func (r *tickRecorder) Tick(d time.Duration, _ func(time.Time) tea.Msg) tea.Cmd {
	r.waits = append(r.waits, d)
	return func() tea.Msg { return nil }
}

// runAll runs cmd and, if it is a batch, every command in it (tea.Batch only
// bundles them; Bubble Tea runs the parts).
func runAll(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	if b, ok := cmd().(tea.BatchMsg); ok {
		for _, c := range b {
			runAll(c)
		}
	}
}

// Internal test: no dialog exists yet, so the open state is set directly.
func TestHEAD2_RefreshPausesWhileDialogIsOpen(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("INFO", executor.Reply{Value: "redis_version:7.4.1\r\n"}, time.Millisecond)
	f.Script("DBSIZE", executor.Reply{Value: int64(1)}, time.Millisecond)
	clk := &tickRecorder{}
	m := New(f, Options{Addr: "h:1", Clock: clk})

	m.hdr.dialog = true
	_, cmd, _ := m.updateHeader(refreshTickMsg{})
	runAll(cmd)
	if n := len(f.Records()); n != 0 {
		t.Errorf("no refresh while a dialog is open, got %d records", n)
	}
	if len(clk.waits) != 1 || clk.waits[0] != refreshEvery {
		t.Errorf("the tick must keep running while paused, waits = %v", clk.waits)
	}

	m.hdr.dialog = false
	_, cmd, _ = m.updateHeader(refreshTickMsg{})
	runAll(cmd)
	if n := len(f.Records()); n != 2 {
		t.Errorf("refresh must resume after the dialog closes, got %d records", n)
	}
}

func TestLineCount(t *testing.T) {
	for in, want := range map[string]int{"": 0, "a": 1, "a\nb": 2, "a\n\nb": 3} {
		if got := lineCount(in); got != want {
			t.Errorf("lineCount(%q) = %d, want %d", in, got, want)
		}
	}
}
