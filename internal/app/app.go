// Package app is the root Bubble Tea model: frame layout, key handling and
// the Redis calls it starts as tea.Cmds (Update never blocks).
package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/keys"
)

// Fallback size used until the terminal reports one (TERM unset or dumb).
const (
	defaultWidth  = 80
	defaultHeight = 24
)

var (
	headerStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	hintStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	cmdStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
)

// Clock is the model's only view of time: Now for stamps, Tick to schedule a
// message (tea.Tick in production).
type Clock interface {
	Now() time.Time
	Tick(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) Tick(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
	return tea.Tick(d, fn)
}

// Options are the session facts the root model displays.
type Options struct {
	Addr string
	DB   int // selected database, shown in the header (AC-1)

	// Clock is the source of time and ticks. Nil uses the real one; tests pass
	// their own so no test waits on real time.
	Clock Clock
}

// Model is the root model.
type Model struct {
	exec executor.Executor
	opts Options
	w, h int
	last *executor.Record // last recorded command, nil before the first reply
	hdr  headerState      // header values, refresh pause and flash queue (header.go)

	keys    keys.Model
	started bool   // the keys list has been asked to load
	flash   string // stopgap until the flash queue (ticket 05) takes keys.FlashMsg
}

// New builds the root model around an executor.
func New(exec executor.Executor, opts Options) Model {
	if opts.Clock == nil {
		opts.Clock = realClock{}
	}
	m := Model{exec: exec, opts: opts, w: defaultWidth, h: defaultHeight, hdr: newHeaderState(), keys: keys.New(exec)}
	return m.resize(defaultWidth, defaultHeight)
}

// resize sets the window size and gives the keys list the bordered body.
func (m Model) resize(w, h int) Model {
	m.w, m.h = w, h
	m.keys = m.keys.Resize(max(1, w-2), max(1, m.frameHeight()-2))
	return m
}

// frameHeight is the frame, borders included: the screen less the header and
// the hint and command bars.
func (m Model) frameHeight() int { return max(3, m.h-lineCount(m.headerView())-2) }

// pingedMsg is the PING reply; the command bar reads the executor, not the msg.
type pingedMsg struct{}

func (m Model) ping() tea.Cmd {
	return func() tea.Msg {
		m.exec.Do(context.Background(), executor.Cmd{Args: []any{"PING"}})
		return pingedMsg{}
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.ping(), m.refresh())
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m2, cmd := m.update(msg)
	return m2.syncBar(), cmd
}

// syncBar points the command bar at the executor's last user-caused command,
// whichever message just arrived: one path for every Redis call.
func (m Model) syncBar() Model {
	if r, ok := m.exec.LastUser(); ok {
		m.last = &r
	}
	return m
}

func (m Model) update(msg tea.Msg) (Model, tea.Cmd) {
	if m2, cmd, ok := m.updateHeader(msg); ok {
		return m2, cmd
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m = m.resize(msg.Width, msg.Height)
	case pingedMsg:
		if !m.started { // first reply: the connection works, load the keys
			m.started = true
			var c tea.Cmd
			m.keys, c = m.keys.Start()
			return m, c
		}
	case keys.PageMsg:
		var c tea.Cmd
		m.keys, c = m.keys.Update(msg)
		return m, c
	case keys.FlashMsg:
		m.flash = msg.Text
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		}
		m.flash = ""
		var c tea.Cmd
		m.keys, c = m.keys.Update(msg)
		return m, c
	}
	return m, nil
}

func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m Model) render() string {
	hdr := m.headerView()
	hint := hintStyle.Render("q quit")
	if m.flash != "" {
		hint = hintStyle.Render(m.flash)
	}
	parts := []string{m.frame(m.frameHeight()), " " + hint, " " + cmdStyle.Render(m.commandBar())}
	if hdr != "" {
		parts = append([]string{hdr}, parts...)
	}
	return strings.Join(parts, "\n")
}

func (m Model) commandBar() string {
	if m.last == nil {
		return ""
	}
	r := m.last
	if !r.OK {
		return fmt.Sprintf("%s   ✗ %s  %s", r.Display(), r.Err, latency(r.Latency))
	}
	noun := "items"
	if r.Items == 1 {
		noun = "item"
	}
	return fmt.Sprintf("%s   ✓ %d %s  %s", r.Display(), r.Items, noun, latency(r.Latency))
}

func latency(d time.Duration) string {
	if d >= time.Second {
		return fmt.Sprintf("%.2fs", d.Seconds())
	}
	return fmt.Sprintf("%.1fms", float64(d)/float64(time.Millisecond))
}
