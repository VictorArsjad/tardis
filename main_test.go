package main

import (
	"bytes"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/msg"
	_ "github.com/VictorArsjad/tardis/internal/testkit"
)

type outcome struct {
	code           int
	stdout, stderr string
	started        bool
	screen         bool // the cluster screen was shown
	opts           app.Options
}

// runWith runs tardis with a stub UI. The optional onStart hook sees the
// executor and options the UI would have been started with.
func runWith(args []string, env map[string]string, onStart ...func(executor.Executor, app.Options)) outcome {
	var o outcome
	var out, errb bytes.Buffer
	o.code = run(args, env, &out, &errb, func(ex executor.Executor, opts app.Options) error {
		o.started, o.opts = true, opts
		for _, f := range onStart {
			f(ex, opts)
		}
		return nil
	}, func() error {
		o.screen = true
		return nil
	})
	o.stdout, o.stderr = out.String(), errb.String()
	return o
}

func refusedPort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, p, _ := net.SplitHostPort(ln.Addr().String())
	ln.Close()
	return p
}

func TestCONN10_VersionPrintsLogoAndExitsWithoutConnecting(t *testing.T) {
	o := runWith([]string{"--version"}, map[string]string{"TERM": "xterm", "LANG": "en_US.UTF-8"})
	if o.code != 0 || o.started || !strings.Contains(o.stdout, "████████╗") || !strings.Contains(o.stdout, "vdev") {
		t.Errorf("%+v", o)
	}
	o = runWith([]string{"--version"}, map[string]string{"TERM": "dumb"})
	if o.stdout != "tardis vdev\n" {
		t.Errorf("ascii version = %q", o.stdout)
	}
}

func TestCONN2_HelpIsLongFlagAndHIsHost(t *testing.T) {
	o := runWith([]string{"--help"}, nil)
	if o.code != 0 || !strings.Contains(o.stdout, "Usage: tardis") || o.started {
		t.Errorf("%+v", o)
	}
}

func TestCONN_BadArgsExitTwoWithOneLine(t *testing.T) {
	o := runWith([]string{"-p", "nope"}, nil)
	if o.code != 2 || o.started || strings.Count(o.stderr, "\n") != 1 || !strings.HasPrefix(o.stderr, "tardis: ") {
		t.Errorf("%+v", o)
	}
}

func TestCONN9_RefusedConnectionExitsOneWithoutStartingUI(t *testing.T) {
	o := runWith([]string{"-p", refusedPort(t), "-a", "s3cret"}, nil)
	if o.code != 1 || o.started {
		t.Errorf("code=%d started=%v", o.code, o.started)
	}
	lines := strings.Split(strings.TrimSpace(o.stderr), "\n")
	// First line is the -a warning (CONN-11), last is the single error line.
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, "tardis: cannot connect to 127.0.0.1:") || !strings.Contains(last, "connection refused") {
		t.Errorf("stderr = %q", o.stderr)
	}
	if len(lines) != 2 || !strings.Contains(lines[0], "process list") {
		t.Errorf("want warning + one error line, got %q", o.stderr)
	}
	if o.stdout != "" {
		t.Errorf("stdout = %q", o.stdout)
	}
	if strings.Contains(o.stderr, "s3cret") {
		t.Errorf("stderr leaks the password: %q", o.stderr)
	}
}

func TestCONN9_RefusedViaURLNeverEchoesPassword(t *testing.T) {
	o := runWith([]string{"redis://u:s3cret@127.0.0.1:" + refusedPort(t)}, nil)
	if o.code != 1 || strings.Contains(o.stderr, "s3cret") || o.stderr == "" {
		t.Errorf("%+v", o)
	}
}

func TestCONN10_VersionWorksWithBrokenREDIS_URL(t *testing.T) {
	o := runWith([]string{"--version"}, map[string]string{"REDIS_URL": "garbage", "TERM": "dumb"})
	if o.code != 0 || o.stdout != "tardis vdev\n" || o.stderr != "" {
		t.Errorf("%+v", o)
	}
}

func TestNFR16_UnsetTERMMeansNoColourButUnicode(t *testing.T) {
	o := uiOptions("h:1", 0, false, false, map[string]string{})
	if !o.Theme.NoColor || o.Theme.ASCII {
		t.Errorf("TERM unset: %+v", o.Theme)
	}
}

func TestNFR16_UIOptionsDecideTheThemeOnce(t *testing.T) {
	if o := uiOptions("h:1", 2, true, true, map[string]string{"TERM": "xterm", "NO_COLOR": "1"}); !o.Theme.NoColor || o.Addr != "h:1" || o.DB != 2 || !o.ReadOnly || !o.Minimal {
		t.Errorf("%+v", o)
	}
	if o := uiOptions("h:1", 0, false, false, map[string]string{"TERM": "xterm"}); o.Theme.NoColor || o.ReadOnly || o.Minimal {
		t.Errorf("%+v", o)
	}
	if o := uiOptions("h:1", 0, false, false, map[string]string{"TERM": "xterm", "NO_COLOR": ""}); o.Theme.NoColor {
		t.Errorf("an empty NO_COLOR is not set: %+v", o)
	}
}

// CONN-8: any key leaves the cluster screen; resizes do not.
func TestCONN8_ClusterScreenLeavesOnAnyKey(t *testing.T) {
	var m tea.Model = clusterScreen{}
	m, cmd := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if cmd != nil {
		t.Errorf("a resize must not leave the screen")
	}
	if _, cmd = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"}); cmd == nil {
		t.Fatal("a key must leave the screen")
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Errorf("a key returned %T, want tea.QuitMsg", cmd())
	}
}

// CONN-8: the screen shows the two lines of msg, nothing else.
func TestCONN8_ClusterScreenShowsTheMessage(t *testing.T) {
	var m tea.Model = clusterScreen{}
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	got := ansi.Strip(m.View().Content)
	for _, want := range []string{msg.ClusterNode, msg.PressAnyKey} {
		if !strings.Contains(got, want) {
			t.Errorf("screen = %q, missing %q", got, want)
		}
	}
}

type noTicks struct{}

func (noTicks) Now() time.Time                                      { return time.Time{} }
func (noTicks) Tick(time.Duration, func(time.Time) tea.Msg) tea.Cmd { return nil }

// CAP-5: the program exits non-zero after the SCAN-refused screen, and the
// reason is what main prints on stderr.
func TestCAP5_ARefusedScanMakesTheExitCodeOne(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("PING", executor.Reply{Value: "PONG"}, 0)
	f.Script("INFO", executor.Reply{Value: "# Server\r\n"}, 0)
	f.Script("DBSIZE", executor.Reply{Value: int64(1)}, 0)
	f.Script("SCAN", executor.Reply{Err: errors.New("NOPERM this user has no permissions to run the 'scan' command")}, 0)
	var m tea.Model = app.New(f, app.Options{Addr: "h:1", Clock: noTicks{}})
	pending := []tea.Msg{m.Init()()}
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
		var c tea.Cmd
		if m, c = m.Update(next); c != nil {
			pending = append(pending, c())
		}
	}
	err := finish(m, nil)
	if err == nil || !strings.Contains(err.Error(), "SCAN is not available") || !strings.Contains(err.Error(), "NOPERM") {
		t.Fatalf("finish = %v, want the SCAN refusal", err)
	}
	if got := finish(nil, io.EOF); got != io.EOF {
		t.Errorf("a program error is passed through, got %v", got)
	}
	if got := finish(clusterScreen{}, nil); got != nil {
		t.Errorf("a normal end is no error, got %v", got)
	}
}
