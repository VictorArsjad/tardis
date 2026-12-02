package app_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
)

// run feeds msg to the model, then runs the returned commands to completion
// (feeding their messages back in). It reports whether a quit was requested.
func run(t *testing.T, m tea.Model, msg tea.Msg) (tea.Model, bool) {
	t.Helper()
	quit := false
	var drain func(tea.Cmd)
	pending := []tea.Msg{msg}
	drain = func(c tea.Cmd) {
		if c == nil {
			return
		}
		out := c()
		switch o := out.(type) {
		case nil:
		case tea.QuitMsg:
			quit = true
		case tea.BatchMsg:
			for _, sub := range o {
				drain(sub)
			}
		default:
			pending = append(pending, o)
		}
	}
	for len(pending) > 0 {
		next := pending[0]
		pending = pending[1:]
		if b, ok := next.(tea.BatchMsg); ok {
			for _, sub := range b {
				drain(sub)
			}
			continue
		}
		var c tea.Cmd
		m, c = m.Update(next)
		drain(c)
	}
	return m, quit
}

// noTick is a Clock that never schedules anything: old tests drain commands to
// completion, and a real tea.Tick would sleep and re-arm forever.
var noTick app.Clock = noClock{}

type noClock struct{}

func (noClock) Now() time.Time                                      { return time.Now() }
func (noClock) Tick(time.Duration, func(time.Time) tea.Msg) tea.Cmd { return nil }

func start(t *testing.T, f *executor.Fake) tea.Model {
	t.Helper()
	var m tea.Model = app.New(f, app.Options{Addr: "127.0.0.1:6379", Clock: noTick})
	// Init commands run once, as Bubble Tea does at startup.
	if c := m.Init(); c != nil {
		m, _ = run(t, m, c())
	}
	return m
}

func screen(m tea.Model) string { return ansi.Strip(m.View().Content) }

func TestCMD1_PingShownInCommandBar(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("PING", executor.Reply{Value: "PONG"}, 1200*time.Microsecond)
	f.Script("SCAN", executor.Reply{Value: []any{"0", []any{}}}, 1200*time.Microsecond)

	m := start(t, f)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	out := screen(m)

	lines := strings.Split(out, "\n")
	if len(lines) != 24 {
		t.Fatalf("want 24 lines at 80x24, got %d:\n%s", len(lines), out)
	}
	if !strings.Contains(lines[0], "127.0.0.1:6379") {
		t.Errorf("header missing address: %q", lines[0])
	}
	if !strings.HasPrefix(lines[3], "╭") || !strings.HasPrefix(lines[len(lines)-3], "╰") {
		t.Errorf("body not framed by a border:\n%s", out)
	}
	if !strings.Contains(lines[len(lines)-2], ":q quit") {
		t.Errorf("hint bar missing: %q", lines[len(lines)-2])
	}
	if got, want := strings.TrimSpace(lines[len(lines)-1]), "PING   ✓ 1 item  1.2ms"; got != want {
		t.Errorf("command bar = %q, want %q", got, want)
	}

	var recs []executor.Record // the header's auto INFO/DBSIZE are not what this test is about
	for _, r := range f.Records() {
		if !r.Auto {
			recs = append(recs, r)
		}
	}
	if len(recs) != 1 || recs[0].Display() != "PING" || !recs[0].OK() || recs[0].Items != 1 {
		t.Errorf("records = %+v", recs)
	}
}

func TestCMD1_FailedCommandShowsCross(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("PING", executor.Reply{Err: errors.New("NOAUTH Authentication required.")}, 3*time.Millisecond)
	f.Script("SCAN", executor.Reply{Err: errors.New("NOAUTH Authentication required.")}, 3*time.Millisecond)

	m := start(t, f)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	lines := strings.Split(screen(m), "\n")
	got := strings.TrimSpace(lines[len(lines)-1])
	if !strings.HasPrefix(got, "PING   ✗ NOAUTH Authentication required.") || !strings.HasSuffix(got, "3.0ms") {
		t.Errorf("command bar = %q", got)
	}
	if recs := f.Records(); len(recs) == 0 || recs[0].Display() != "PING" || recs[0].OK() {
		t.Errorf("records = %+v", recs)
	}
}

func TestNFR5_RendersAt80x24WithoutWindowSize(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("PING", executor.Reply{Value: "PONG"}, time.Millisecond)
	m := start(t, f)
	if n := len(strings.Split(screen(m), "\n")); n != 24 {
		t.Errorf("fallback size: want 24 lines, got %d", n)
	}
}

func TestNFR15_UpdateDoesNotCallRedis(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("PING", executor.Reply{Value: "PONG"}, time.Millisecond)
	var m tea.Model = app.New(f, app.Options{Addr: "x", Clock: noTick})
	cmd := m.Init()
	if cmd == nil {
		t.Fatal("Init must return the PING command")
	}
	if n := len(f.Records()); n != 0 {
		t.Fatalf("Init sent %d commands synchronously", n)
	}
	for _, sub := range cmd().(tea.BatchMsg) {
		sub()
	}
	if n := len(f.Records()); n != 3 { // PING plus the header's INFO and DBSIZE
		t.Fatalf("running the commands should send PING, INFO, DBSIZE; got %d records", n)
	}
}

func TestQuitKeys(t *testing.T) {
	for name, key := range map[string]tea.KeyPressMsg{
		"ctrl-c": {Code: 'c', Mod: tea.ModCtrl},
	} {
		t.Run(name, func(t *testing.T) {
			f := executor.NewFake(t)
			f.Script("PING", executor.Reply{Value: "PONG"}, time.Millisecond)
			m := start(t, f)
			m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
			_, quit := run(t, m, key)
			if !quit {
				t.Error("expected quit")
			}
		})
	}
}

// RAW-4: `:q` + Enter quits, as k9s does.
func TestRAW4_ColonQQuits(t *testing.T) {
	m, _ := startKeys(t, &db{Names: numbered(3)})
	m = press(t, m, ":", "q")
	_, quit := run(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !quit {
		t.Error(":q + Enter should quit")
	}
}

// Bare q no longer quits (the PRD moved it to :q).
func TestRAW4_BareQDoesNothing(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(3)})
	before := len(f.Records())
	m2, quit := run(t, m, tea.KeyPressMsg{Code: 'q', Text: "q"})
	if quit {
		t.Error("bare q must not quit")
	}
	if screen(m2) != screen(m) || len(f.Records()) != before {
		t.Error("bare q must change nothing")
	}
}

func TestAC1_HeaderShowsSelectedDatabase(t *testing.T) {
	for _, db := range []int{0, 2} {
		f := executor.NewFake(t)
		f.Script("PING", executor.Reply{Value: "PONG"}, time.Millisecond)
		var m tea.Model = app.New(f, app.Options{Addr: "db.example:6380", DB: db, Clock: noTick})
		m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
		header := strings.Split(screen(m), "\n")[0]
		want := "db.example:6380 db" + string(rune('0'+db))
		if !strings.Contains(header, want) {
			t.Errorf("header = %q, want it to contain %q", header, want)
		}
	}
}

// rawScreen is the screen with its styling kept, to look at highlights.
func rawScreen(m tea.Model) string { return m.View().Content }

func rawRow(m tea.Model, s string) string { return rowWith(rawScreen(m), s) }

// visibleWidth counts the cells of a styled line.
func visibleWidth(s string) int { return ansi.StringWidth(s) }
