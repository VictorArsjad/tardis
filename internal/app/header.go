package app

import (
	"context"
	"strings"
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

type (
	refreshTickMsg time.Time
	flashTickMsg   time.Time
	refreshedMsg   struct{ info, dbsize executor.Result }
)

type headerState struct {
	state  header.State
	flash  flash.Queue
	dialog bool // set by the dialog ticket; nothing opens a dialog yet
}

func newHeaderState() headerState { return headerState{} }

// dialogOpen reports whether a dialog is showing; the header does not refresh
// while one is (HEAD-2). No dialog exists yet: the dialog ticket decides where
// this comes from and sets hdr.dialog (or replaces this method).
func (m Model) dialogOpen() bool { return m.hdr.dialog }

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
	return m.opts.Clock.Tick(refreshEvery, func(t time.Time) tea.Msg { return refreshTickMsg(t) })
}

// Flash queues a message at the right end of the header (HELP-5). It returns
// the repaint tick only when the queue was empty: while it is not, a tick chain
// is already running and re-arms itself on flashTickMsg.
func (m *Model) Flash(l flash.Level, text string) tea.Cmd {
	wasEmpty := m.hdr.flash.Len() == 0
	m.hdr.flash = m.hdr.flash.Push(m.opts.Clock.Now(), l, text)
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
	return m.opts.Clock.Tick(end.Sub(m.opts.Clock.Now()), func(t time.Time) tea.Msg { return flashTickMsg(t) })
}

// updateHeader handles the header's own messages; ok is false for any other.
func (m Model) updateHeader(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case refreshTickMsg:
		if m.dialogOpen() {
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
		m.hdr.flash = m.hdr.flash.Expire(m.opts.Clock.Now())
		return m, m.flashRepaint(), true
	default:
		return m, nil, false
	}
}

var (
	staleStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))

	flashStyles = map[flash.Level]lipgloss.Style{
		flash.Info:  lipgloss.NewStyle().Foreground(lipgloss.Color("42")),
		flash.Warn:  lipgloss.NewStyle().Foreground(lipgloss.Color("11")),
		flash.Error: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("9")),
	}
	flashIcons = map[flash.Level]string{flash.Info: "ℹ", flash.Warn: "⚠", flash.Error: "✗"}
)

const (
	// fullHeaderRows is the screen height from which the header has its full layout.
	fullHeaderRows = 24
	headerGap      = 3 // columns between the left block and the right column
)

// headerView is the header as screen lines joined by newlines (empty: no
// header). It is the one place the header layout is chosen, and render sizes
// the body from what it returns. It only reads the model: flash expiry happens
// in Update.
func (m Model) headerView() string {
	if m.h < fullHeaderRows {
		// Fallback: one line on a short terminal. Ticket 24 (minimal mode)
		// replaces this condition with the minimal-mode toggle.
		return m.headerLine()
	}
	left := m.hdr.state.Rows(m.opts.Addr, m.opts.DB)
	for i, row := range left {
		left[i] = headerStyle.Render(row)
	}
	rightW := m.w - layout.MaxWidth(left) - headerGap
	return strings.Join(layout.JoinBlocks(left, m.rightColumn(rightW, len(left)), m.w, headerGap), "\n")
}

// lineCount is the number of screen lines in s; an empty string has none.
func lineCount(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

// rightColumn is rows lines: the flash (the last line is left to (stale) while
// stale) and (stale) on the last line. Continuation lines sit under the flash text, two
// columns right of its icon.
func (m Model) rightColumn(width, nrows int) []string {
	rows := make([]string, nrows)
	lines := nrows
	if m.hdr.state.Stale {
		lines--
		rows[nrows-1] = staleStyle.Render("(stale)")
	}
	if f, ok := m.hdr.flash.Front(); ok && width > 2 {
		st := flashStyles[f.Level]
		for i, l := range layout.Wrap(f.Text, width-2, lines) {
			if i == 0 {
				rows[0] = st.Render(flashIcons[f.Level]) + " " + st.Render(l)
			} else {
				rows[i] = "  " + st.Render(l)
			}
		}
	}
	return rows
}

// headerLine is the one-line header: the instance part and the current flash
// at the right end.
func (m Model) headerLine() string {
	left := headerStyle.Render(m.hdr.state.View(m.opts.Addr, m.opts.DB))
	right := ""
	if f, ok := m.hdr.flash.Front(); ok {
		right = flashStyles[f.Level].Render(f.Text) + " "
	}
	return layout.JoinEnds(left, right, m.w)
}
