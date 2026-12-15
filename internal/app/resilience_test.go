package app_test

import (
	"context"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/theme"
)

func refused() error {
	return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
}

// topLine is the frame's top border, where the flash is shown.
func topLine(m tea.Model) string {
	top, _ := borders(m)
	return top
}

// sends lists the commands the executor was sent after record n.
func sentAfter(f *executor.Fake, n int) []string {
	var out []string
	for _, r := range f.Records()[n:] {
		out = append(out, r.Display())
	}
	return out
}

// A command past the timeout flashes which command it was (NFR-15).
func TestNFR15_ACommandPastTheTimeoutFlashesTimedOut(t *testing.T) {
	m, f, _ := startKeysClock(t, keysDB())
	f.Script("SCAN", executor.Reply{Err: context.DeadlineExceeded}, 0)
	m = press(t, m, "ctrl+r")
	top := topLine(m)
	if !strings.Contains(top, "SCAN timed out after 5s") {
		t.Errorf("top border = %q", top)
	}
	if strings.Contains(top, "deadline exceeded") { // the command bar still shows the raw reply
		t.Errorf("a timeout is flashed in our words, not Go's: %q", top)
	}
}

// The UI never blocks on a command in flight: Update returns at once, and the
// model handles keys while the slow call is running in its goroutine (NFR-15).
func TestNFR15_KeysAreHandledWhileACommandIsInFlight(t *testing.T) {
	m, f, _ := startKeysClock(t, keysDB())
	release, entered := make(chan struct{}), make(chan struct{}, 1)
	f.ScriptFunc("SCAN", func([]any) executor.Reply {
		entered <- struct{}{}
		<-release
		return executor.Reply{Value: []any{"0", []any{}}}
	})
	m, cmd := m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}) // restarts the SCAN: a slow command
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }() // what Bubble Tea does with a command
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the slow command never started")
	}

	keyed := make(chan tea.Model, 1)
	go func() {
		m2, _ := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
		keyed <- m2
	}()
	select {
	case m2 := <-keyed:
		if !strings.Contains(screen(m2), "Help") {
			t.Errorf("help did not open while the command was in flight:\n%s", screen(m2))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a key press blocked behind a slow command")
	}
	close(release)
	<-done
}

type linkRig struct {
	m tea.Model
	f *executor.Fake
	c *clock
	d *db
}

func startLink(t *testing.T) *linkRig {
	t.Helper()
	d := keysDB()
	m, f, c := startKeysClock(t, d)
	return &linkRig{m, f, c, d}
}

// down makes every command fail like a server that is gone.
func (r *linkRig) down() {
	for _, name := range []string{"PING", "INFO", "DBSIZE", "SCAN"} {
		r.f.Script(name, executor.Reply{Err: refused()}, 0)
	}
}

func (r *linkRig) up() { installDB(r.f, r.d) }

// retryWaits are the retry ticks pending: every pending tick but the flash
// repaint (6 s for an error, 3 s for info) and the header refresh (5 s).
func (r *linkRig) retryWaits() []time.Duration {
	var out []time.Duration
	for _, w := range r.c.waits {
		if w != flash.ErrorFor && w != flash.InfoFor && w != app.RefreshEvery {
			out = append(out, w)
		}
	}
	return out
}

func (r *linkRig) press(t *testing.T, keys ...string) { r.m = press(t, r.m, keys...) }

func TestNFR17_ConnectionLossFlashesMarksStaleAndBacksOff(t *testing.T) {
	r := startLink(t)
	if strings.Contains(headerLine(r.m), "(stale)") {
		t.Fatal("stale before the loss")
	}
	r.down()
	r.press(t, "ctrl+r") // a read fails: the connection is gone
	if top := topLine(r.m); !strings.Contains(top, "connection lost, retrying…") {
		t.Errorf("top border = %q", top)
	}
	if !strings.Contains(headerLine(r.m), "(stale)") {
		t.Errorf("header not stale:\n%s", headerLine(r.m))
	}
	// Retries wait 1 s, 2 s, 4 s ... capped at 30 s, each a PING (Auto).
	n := len(r.f.Records())
	for _, d := range ms(1, 2, 4, 8, 16, 30, 30) {
		if got := r.retryWaits(); !slices.Equal(got, []time.Duration{d}) {
			t.Fatalf("pending retry = %v, want exactly [%v]", got, d)
		}
		r.m = r.c.fireWait(t, r.m, d)
	}
	pings := 0
	for _, rec := range r.f.Records()[n:] {
		if rec.Display() == "PING" {
			pings++
			if !rec.Auto {
				t.Error("a retry PING is Auto: the user did not send it")
			}
		}
	}
	if pings != 7 {
		t.Errorf("PINGs = %d, want 7", pings)
	}
}

func ms(secs ...int) []time.Duration {
	out := make([]time.Duration, len(secs))
	for i, s := range secs {
		out[i] = time.Duration(s) * time.Second
	}
	return out
}

func TestNFR17_OneReconnectLoopAtATime(t *testing.T) {
	r := startLink(t)
	r.down()
	r.press(t, "ctrl+r")
	r.press(t, "ctrl+r") // more failing reads, same loss
	r.press(t, "ctrl+r")
	if got := r.retryWaits(); !slices.Equal(got, ms(1)) {
		t.Errorf("retry ticks = %v, want exactly one pending", got)
	}
}

func TestNFR17_ReconnectingFlashesRefreshesTheHeaderAndRestartsAFailedScan(t *testing.T) {
	r := startLink(t)
	r.down()
	r.press(t, "ctrl+r")
	r.m = r.c.fireWait(t, r.m, time.Second) // still down
	r.up()
	n := len(r.f.Records())
	r.m = r.c.fireWait(t, r.m, 2*time.Second)
	if top := topLine(r.m); !strings.Contains(top, "reconnected") {
		t.Errorf("top border = %q", top)
	}
	got := sentAfter(r.f, n)
	for _, want := range []string{"PING", "INFO", "DBSIZE", "SCAN 0 COUNT 200"} {
		if !slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, want) }) {
			t.Errorf("after reconnecting want %q sent, got %v", want, got)
		}
	}
	if strings.Contains(headerLine(r.m), "(stale)") {
		t.Errorf("still stale:\n%s", headerLine(r.m))
	}
	if !strings.Contains(screen(r.m), "session:1042") {
		t.Errorf("keys not reloaded:\n%s", screen(r.m))
	}
	if w := r.retryWaits(); len(w) != 0 {
		t.Errorf("the loop is over, yet retries are pending: %v", w)
	}
}

func TestNFR17_ReconnectDoesNotRescanWhenTheListLoaded(t *testing.T) {
	r := startLink(t)
	f := r.f
	f.Script("INFO", executor.Reply{Err: io.EOF}, 0) // only the header sees the loss
	f.Script("DBSIZE", executor.Reply{Err: io.EOF}, 0)
	r.m = r.c.fireWait(t, r.m, app.RefreshEvery) // the header refresh tick
	if top := topLine(r.m); !strings.Contains(top, "connection lost, retrying…") {
		t.Fatalf("top border = %q", top)
	}
	r.up()
	n := len(f.Records())
	r.m = r.c.fireWait(t, r.m, time.Second)
	for _, s := range sentAfter(f, n) {
		if strings.HasPrefix(s, "SCAN") {
			t.Errorf("the keys list was fine, yet %q was sent", s)
		}
	}
	if !strings.Contains(topLine(r.m), "reconnected") {
		t.Errorf("top border = %q", topLine(r.m))
	}
}

func TestNFR17_TheUIStaysUsableWhileTheConnectionIsLost(t *testing.T) {
	r := startLink(t)
	r.down()
	r.press(t, "ctrl+r")
	r.press(t, "j") // navigation
	r.press(t, "?")
	if !strings.Contains(screen(r.m), "Help") {
		t.Errorf("help does not open while lost:\n%s", screen(r.m))
	}
	r.press(t, "esc", "L")
	if !strings.Contains(screen(r.m), "Command log") {
		t.Errorf("the log does not open while lost:\n%s", screen(r.m))
	}
	r.press(t, "esc", "enter") // a read fails: a flash, not a crash
	if strings.TrimSpace(screen(r.m)) == "" {
		t.Error("blank screen")
	}
	if top := topLine(r.m); !strings.Contains(top, "connection lost, retrying…") {
		t.Errorf("a read that fails while lost says so; top border = %q", top)
	}
}

// A flash is never dropped because its text happens to read like a network
// error: a key can be called anything.
func TestNFR17_AFlashThatMentionsAConnectionErrorIsShown(t *testing.T) {
	d := &db{Names: []string{"connection reset"}, Types: map[string]string{"connection reset": "ReJSON-RL"}}
	m, _ := startThemed(t, d, theme.Theme{}, 80, 24)
	m = press(t, m, "enter") // unsupported type: a flash that names the key
	if top := topLine(m); !strings.Contains(top, "connection reset has an unsupported type") {
		t.Errorf("top border = %q", top)
	}
}

// One pipeline that times out is one flash, not one per command (NFR-15).
func TestNFR15_ATimedOutPipelineFlashesOnce(t *testing.T) {
	r := startLink(t)
	r.f.Script("INFO", executor.Reply{Err: context.DeadlineExceeded}, 0)
	r.f.Script("DBSIZE", executor.Reply{Err: context.DeadlineExceeded}, 0)
	r.m = r.c.fireWait(t, r.m, app.RefreshEvery) // the header refresh: INFO and DBSIZE, one pipeline
	if top := topLine(r.m); !strings.Contains(top, "INFO timed out after 5s") {
		t.Fatalf("top border = %q", top)
	}
	r.m = r.c.fireWait(t, r.m, flash.ErrorFor) // the first flash expires
	if top := topLine(r.m); strings.Contains(top, "timed out") {
		t.Errorf("a second flash was queued for the same pipeline: %q", top)
	}
}

// A write that hit a fault says it may or may not have happened (EDIT).
func TestNFR15_AWriteThatTimedOutSaysItMayNotHaveApplied(t *testing.T) {
	m, f := startKeys(t, writeDB())
	f.Script("UNLINK", executor.Reply{Err: context.DeadlineExceeded}, 0)
	m = press(t, m, "d", "y")
	if top := topLine(m); !strings.Contains(top, "UNLINK may not have applied (timed out)") {
		t.Errorf("top border = %q", top)
	}
}

func TestNFR17_AWriteOnALostConnectionSaysItMayNotHaveApplied(t *testing.T) {
	m, f := startKeys(t, writeDB())
	f.Script("UNLINK", executor.Reply{Err: refused()}, 0)
	m = press(t, m, "d", "y")
	if top := topLine(m); !strings.Contains(top, "UNLINK may not have applied (connection lost)") {
		t.Errorf("top border = %q", top)
	}
}

// While the connection is lost the probe is the only traffic: the header does
// not refresh (NFR-17).
func TestNFR17_TheHeaderDoesNotRefreshWhileLost(t *testing.T) {
	r := startLink(t)
	r.down()
	r.press(t, "ctrl+r")
	n := len(r.f.Records())
	r.m = r.c.fireWait(t, r.m, app.RefreshEvery)
	for _, s := range sentAfter(r.f, n) {
		if s == "INFO" || s == "DBSIZE" {
			t.Errorf("the header refreshed while lost: %q sent", s)
		}
	}
	if len(r.retryWaits()) != 1 || len(r.c.waits) == 0 {
		t.Errorf("pending ticks = %v", r.c.waits)
	}
}

// A good probe clears (stale) at once, before the refresh it starts answers.
func TestNFR17_AGoodProbeClearsTheStaleMark(t *testing.T) {
	r := startLink(t)
	r.down()
	r.press(t, "ctrl+r")
	if !strings.Contains(headerLine(r.m), "(stale)") {
		t.Fatal("not stale after the loss")
	}
	r.up()
	i := slices.Index(r.c.waits, app.Backoff(0))
	fn := r.c.fns[i]
	m, cmd := r.m.Update(fn(r.c.now)) // the retry tick: starts the PING
	m, _ = m.Update(cmd())            // the probe's reply
	if strings.Contains(headerLine(m), "(stale)") {
		t.Errorf("still stale after a good probe:\n%s", headerLine(m))
	}
}
