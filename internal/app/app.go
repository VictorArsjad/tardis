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
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/keys"
	"github.com/VictorArsjad/tardis/internal/overlay"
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
	DB   int // database selected at start; the model tracks later `:db` switches

	// Clock is the source of time and ticks. Nil uses the real one; tests pass
	// their own so no test waits on real time.
	Clock Clock
}

// Model is the root model.
type Model struct {
	exec      executor.Executor
	opts      Options
	w, h      int
	last      *executor.Record // last recorded command, nil before the first reply
	hdr       headerState      // header values, refresh pause and flash queue (header.go)
	keys      keys.Model       // the keys list, drawn as the frame's body
	db        int              // selected database, shown in the header and the top border
	selecting bool             // a `:db` SELECT is in flight (command.go)
	cmd       Prompt           // the `:` prompt (command.go); while open it takes the hint bar's line
	flt       Prompt           // the `/` filter prompt; it has its own history and shares the hint bar's line
	nav       navStack         // the navigation stack: the keys list, then the open key (nav.go)
	over      *overlay.Box     // the open overlay (the help modal), nil when none (help.go)
}

// New builds the root model around an executor.
func New(exec executor.Executor, opts Options) Model {
	if opts.Clock == nil {
		opts.Clock = realClock{}
	}
	m := Model{exec: exec, opts: opts, w: defaultWidth, h: defaultHeight, hdr: newHeaderState(), keys: keys.New(exec), db: opts.DB, cmd: NewPrompt(":"), flt: NewPrompt("/"), nav: newNav()}
	return m.resize(defaultWidth, defaultHeight)
}

// resize sets the window size and gives the keys list the bordered body.
func (m Model) resize(w, h int) Model {
	m.w, m.h = w, h
	m.keys = m.keys.Resize(m.bodySize())
	return m.fitOverlay()
}

// pingedMsg is the PING reply; the command bar reads the executor, not the msg.
type pingedMsg struct{ ok bool }

func (m Model) ping() tea.Cmd {
	return func() tea.Msg {
		res := m.exec.Do(context.Background(), executor.Cmd{Args: []any{"PING"}})
		return pingedMsg{ok: res.Err == nil}
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.ping(), m.refresh(), m.nextRefresh())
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
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m.resize(msg.Width, msg.Height), nil
	case pingedMsg:
		if msg.ok { // the connection works: load the keys
			m.keys, cmd = m.keys.Start()
		}
		return m, cmd
	case flash.Message:
		return m.Flash(msg.Level, msg.Text)
	case selectedMsg:
		return m.selected(msg)
	case tea.KeyPressMsg:
		switch {
		case msg.String() == "ctrl+c":
			m.keys.Stop()
			return m, tea.Quit
		case m.over != nil: // an overlay takes every key but ctrl-c
			return m.overlayKey(msg)
		case m.cmd.Active(): // the prompt owns every other key while it is open
			return m.promptKey(msg)
		case m.flt.Active():
			return m.filterKey(msg)
		case msg.String() == ":":
			m.cmd = m.cmd.Open()
			return m, nil
		case msg.String() == "?":
			return m.showOverlay(m.helpBox()), nil
		case msg.String() == "esc" && m.nav.deep(): // back, before the list's own Esc clears the filter
			m.nav = m.nav.pop()
			return m, nil
		case m.nav.deep():
			return m, nil // the value pane has no other keys yet
		case msg.String() == "/":
			m.flt = m.flt.OpenWith(m.keys.Filter())
			return m, nil
		case msg.String() == "enter":
			if m2, ok := m.open(); ok {
				return m2, nil
			}
		}
	}
	m.keys, cmd = m.keys.Update(msg) // everything else is the keys list's
	return m, cmd
}

func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m Model) render() string {
	hdr := m.headerView()
	// The two lines after the frame are the bars that barRows counts.
	parts := []string{m.frame(m.frameHeight(hdr)), " " + m.hintBar(), " " + cmdStyle.Render(m.commandBar())}
	if hdr != "" {
		parts = append([]string{hdr}, parts...)
	}
	screen := strings.Join(parts, "\n")
	if m.over != nil {
		screen = m.over.Render(screen, dim())
	}
	return screen
}

// hintBar is the line above the command bar: the open prompt, or the hints.
// The hints come from the keymap, as the help modal's rows do (HELP-2).
func (m Model) hintBar() string {
	if m.cmd.Active() {
		return m.cmd.View()
	}
	if m.flt.Active() {
		return m.flt.View()
	}
	return hintStyle.Render(ansi.Truncate(keymap.HintLine(m.nav.top().view, m.keyCtx()), max(0, m.w-1), "…"))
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
