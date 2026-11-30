package app

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/header"
	"github.com/VictorArsjad/tardis/internal/layout"
)

// refreshEvery is the header refresh period (HEAD-2). It is a tea.Tick that
// is re-armed when the previous refresh ends, so refreshes never overlap and
// there is no goroutine loop.
const refreshEvery = 5 * time.Second

// DialogMsg tells the root model a dialog opened or closed. The header does
// not refresh while one is open (HEAD-2).
type DialogMsg struct{ Open bool }

type (
	refreshTickMsg time.Time
	flashTickMsg   time.Time
	refreshedMsg   struct{ info, dbsize executor.Result }
)

type headerState struct {
	state  header.State
	flash  flash.Queue
	dialog bool
}

func newHeaderState() headerState { return headerState{} }

// refresh sends INFO and DBSIZE as auto commands in one pipeline.
func (m Model) refresh() tea.Cmd {
	return func() tea.Msg {
		rs := m.exec.Pipeline(context.Background(), []executor.Cmd{
			{Args: []any{"INFO"}, Auto: true},
			{Args: []any{"DBSIZE"}, Auto: true},
		})
		return refreshedMsg{rs[0], rs[1]}
	}
}

func (m Model) nextRefresh() tea.Cmd {
	return m.opts.Tick(refreshEvery, func(t time.Time) tea.Msg { return refreshTickMsg(t) })
}

// Flash queues a message at the right end of the header (HELP-5). It returns
// the repaint tick only when the queue was empty: while it is not, a tick chain
// is already running and re-arms itself on flashTickMsg.
func (m *Model) Flash(l flash.Level, text string) tea.Cmd {
	wasEmpty := m.hdr.flash.Len() == 0
	m.hdr.flash = m.hdr.flash.Push(m.opts.Now(), l, text)
	if !wasEmpty {
		return nil
	}
	return m.flashRepaint()
}

// flashRepaint ticks at the front message's deadline, if there is one.
func (m Model) flashRepaint() tea.Cmd {
	end, ok := m.hdr.flash.Deadline()
	if !ok {
		return nil
	}
	return m.opts.Tick(end.Sub(m.opts.Now()), func(t time.Time) tea.Msg { return flashTickMsg(t) })
}

// updateHeader handles the header's own messages; ok is false for any other.
func (m Model) updateHeader(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case DialogMsg:
		m.hdr.dialog = msg.Open
	case refreshTickMsg:
		if m.hdr.dialog {
			return m, m.nextRefresh(), true
		}
		return m, m.refresh(), true
	case refreshedMsg:
		var err error
		m.hdr.state, err = m.hdr.state.Apply(msg.info, msg.dbsize)
		cmds := []tea.Cmd{m.nextRefresh()}
		if err != nil {
			cmds = append(cmds, m.Flash(flash.Warn, err.Error()))
		}
		return m, tea.Batch(cmds...), true
	case flashTickMsg:
		m.hdr.flash = m.hdr.flash.Expire(m.opts.Now())
		return m, m.flashRepaint(), true
	default:
		return m, nil, false
	}
	return m, nil, true
}

var flashStyles = map[flash.Level]lipgloss.Style{
	flash.Info:  lipgloss.NewStyle().Foreground(lipgloss.Color("42")),
	flash.Warn:  lipgloss.NewStyle().Foreground(lipgloss.Color("214")),
	flash.Error: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("196")),
}

// headerLine joins the instance part (left) and the current flash (right end).
// It only reads the model: expiry happens in Update.
func (m Model) headerLine() string {
	left := headerStyle.Render(m.hdr.state.View(m.opts.Addr, m.opts.DB))
	right := ""
	if f, ok := m.hdr.flash.Front(); ok {
		right = flashStyles[f.Level].Render(f.Text) + " "
	}
	return layout.JoinEnds(left, right, m.w)
}
