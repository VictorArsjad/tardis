package app_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

const infoReply = "# Server\r\nredis_version:7.4.1\r\n# Clients\r\nconnected_clients:3\r\n" +
	"# Memory\r\nused_memory_human:1.00M\r\n# Replication\r\nrole:master\r\n"

// clock is a hand-driven Tick and Now: scheduled ticks are recorded, not
// slept on, and a test fires them when it wants.
type clock struct {
	now   time.Time
	waits []time.Duration
	fns   []func(time.Time) tea.Msg
}

func (c *clock) Tick(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
	c.waits = append(c.waits, d)
	c.fns = append(c.fns, fn)
	return nil
}
func (c *clock) Now() time.Time { return c.now }

// fire advances the clock by d and delivers the oldest pending tick.
func (c *clock) fire(t *testing.T, m tea.Model, d time.Duration) tea.Model {
	t.Helper()
	if len(c.fns) == 0 {
		t.Fatal("no tick is pending")
	}
	fn := c.fns[0]
	c.fns, c.waits = c.fns[1:], c.waits[1:]
	c.now = c.now.Add(d)
	m, _ = run(t, m, fn(c.now))
	return m
}

func headerFake() *executor.Fake {
	f := executor.NewFake()
	f.Script("PING", executor.Reply{Value: "PONG"}, time.Millisecond)
	f.Script("INFO", executor.Reply{Value: infoReply}, time.Millisecond)
	f.Script("DBSIZE", executor.Reply{Value: int64(42)}, time.Millisecond)
	return f
}

func startClock(t *testing.T, f *executor.Fake) (tea.Model, *clock) {
	t.Helper()
	testkit.Guard(t, f)
	c := &clock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	var m tea.Model = app.New(f, app.Options{Addr: "127.0.0.1:6379", Clock: c})
	m, _ = run(t, m, m.Init()())
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 120, Height: 24})
	return m, c
}

// headerLine is the three header rows (the screen above the border).
func headerLine(m tea.Model) string { return strings.Join(headerRows(m), "\n") }

func headerRows(m tea.Model) []string {
	rows := strings.Split(screen(m), "\n")[:3]
	for i := range rows {
		rows[i] = strings.TrimRight(rows[i], " ")
	}
	return rows
}

func autoCount(f *executor.Fake, name string) int {
	n := 0
	for _, r := range f.Records() {
		if r.Auto && r.Display == name {
			n++
		}
	}
	return n
}

func TestAC4_HeaderShowsAllFieldsFromInfoAndDbsize(t *testing.T) {
	f := headerFake()
	m, _ := startClock(t, f)
	want := []string{
		" Server:  127.0.0.1:6379 db0    Keys:    42",
		" Version: Redis 7.4.1           Memory:  1.00M",
		" Role:    master                Clients: 3",
	}
	got := headerRows(m)
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("header row %d = %q\nwant         %q", i, got[i], want[i])
		}
	}
	if lines := strings.Split(screen(m), "\n"); !strings.HasPrefix(lines[3], "╭") {
		t.Errorf("the border must follow the 3 header lines: %q", lines[3])
	}
	if autoCount(f, "INFO") != 1 || autoCount(f, "DBSIZE") != 1 {
		t.Errorf("INFO and DBSIZE must be sent once, as auto commands: %+v", f.Records())
	}
}

func TestHEAD2_RefreshesEveryFiveSecondsWithTick(t *testing.T) {
	f := headerFake()
	m, c := startClock(t, f)
	if len(c.waits) != 1 || c.waits[0] != 5*time.Second {
		t.Fatalf("after the first refresh a 5s tick must be scheduled, got %v", c.waits)
	}
	f.Script("DBSIZE", executor.Reply{Value: int64(43)}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	if autoCount(f, "INFO") != 2 || autoCount(f, "DBSIZE") != 2 {
		t.Errorf("a tick must refresh: %+v", f.Records())
	}
	if got := headerLine(m); !strings.Contains(got, "Keys:    43") {
		t.Errorf("header = %q, want the new key count", got)
	}
	if len(c.waits) != 1 || c.waits[0] != 5*time.Second {
		t.Errorf("the next tick must be scheduled, got %v", c.waits)
	}
}

func TestHEAD3_FailedRefreshFlashesWarningAndKeepsStaleValues(t *testing.T) {
	f := headerFake()
	m, c := startClock(t, f)
	f.Script("INFO", executor.Reply{Err: errors.New("LOADING Redis is loading")}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	got := headerLine(m)
	for _, want := range []string{"Keys:    42", "Clients: 3", "(stale)", "⚠ INFO: LOADING Redis is loading"} {
		if !strings.Contains(got, want) {
			t.Errorf("header = %q, want it to contain %q", got, want)
		}
	}
	rows := headerRows(m)
	if !strings.Contains(rows[0], "⚠ INFO: LOADING") || !strings.HasSuffix(rows[2], "(stale)") {
		t.Errorf("flash must be on row 1 and (stale) on row 3 of the right column:\n%s", got)
	}
	f.Script("INFO", executor.Reply{Value: infoReply}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	if got := headerLine(m); strings.Contains(got, "stale") {
		t.Errorf("a good refresh clears stale: %q", got)
	}
}

func TestHELP5_FlashDisappearsWhenItsTimeIsUp(t *testing.T) {
	f := headerFake()
	m, c := startClock(t, f)
	f.Script("DBSIZE", executor.Reply{Err: errors.New("boom")}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second) // refresh fails, warn flash starts
	if !strings.Contains(headerLine(m), "boom") {
		t.Fatalf("flash not shown: %q", headerLine(m))
	}
	// One pending tick is the next refresh, the other is the flash expiry.
	if len(c.waits) != 2 || c.waits[1] != 3*time.Second {
		t.Fatalf("a repaint must be scheduled for when the flash ends, waits = %v", c.waits)
	}
	c.fns, c.waits = c.fns[1:], c.waits[1:] // drop the refresh tick; fire the flash one
	m = c.fire(t, m, 3*time.Second)
	if strings.Contains(headerLine(m), "boom") {
		t.Errorf("flash must be gone after 3s: %q", headerLine(m))
	}
}

func TestCMD1_AutoCommandsDoNotReplaceCommandBar(t *testing.T) {
	f := headerFake()
	m, _ := startClock(t, f)
	lines := strings.Split(screen(m), "\n")
	if got := strings.TrimSpace(lines[len(lines)-1]); !strings.HasPrefix(got, "PING") {
		t.Errorf("command bar = %q, want the last user command, not INFO/DBSIZE", got)
	}
}

func TestHELP5_ManyFlashesShareOneRepaintTickChain(t *testing.T) {
	f := headerFake()
	m, c := startClock(t, f)
	for i := 0; i < 4; i++ {
		f.Script("INFO", executor.Reply{Err: errors.New("boom " + string(rune('a'+i)))}, time.Millisecond)
		// Fire the pending refresh tick (the 5 s one), not a flash repaint.
		for j, d := range c.waits {
			if d == 5*time.Second {
				c.fns[0], c.fns[j] = c.fns[j], c.fns[0]
				c.waits[0], c.waits[j] = c.waits[j], c.waits[0]
				break
			}
		}
		m = c.fire(t, m, time.Millisecond) // the refresh fails with a new message
		// c.fns holds the one refresh tick plus the flash repaint ticks.
		if i == 0 {
			continue
		}
		flashTicks := 0
		for _, d := range c.waits {
			if d != 5*time.Second {
				flashTicks++
			}
		}
		if flashTicks != 1 {
			t.Fatalf("after %d flashes there are %d repaint ticks pending (waits %v), want 1", i+1, flashTicks, c.waits)
		}
	}
}

// width80 starts the clock model at 80 columns (the narrowest common terminal).
func width80(t *testing.T, f *executor.Fake) (tea.Model, *clock) {
	m, c := startClock(t, f)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	return m, c
}

func TestHEAD1_ThreeLinesAt80Columns(t *testing.T) {
	m, _ := width80(t, headerFake())
	want := []string{
		" Server:  127.0.0.1:6379 db0    Keys:    42",
		" Version: Redis 7.4.1           Memory:  1.00M",
		" Role:    master                Clients: 3",
	}
	got := headerRows(m)
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("header row %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestHEAD3_StaleAndFlashShowTogether(t *testing.T) {
	f := headerFake()
	m, c := width80(t, f)
	f.Script("INFO", executor.Reply{Err: errors.New("LOADING dataset")}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	rows := headerRows(m)
	want := []string{
		" Server:  127.0.0.1:6379 db0    Keys:    42      ⚠ INFO: LOADING dataset",
		" Version: Redis 7.4.1           Memory:  1.00M",
		" Role:    master                Clients: 3       (stale)",
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("header row %d = %q\nwant          %q", i, rows[i], want[i])
		}
	}
}

func TestHELP5_LongFlashWrapsAndAlignsUnderItsText(t *testing.T) {
	f := headerFake()
	m, c := width80(t, f)
	long := "LOADING the dataset is still being loaded into memory please wait"
	f.Script("INFO", executor.Reply{Err: errors.New(long)}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	rows := headerRows(m)
	col := strings.Index(rows[0], "⚠")
	if col < 0 {
		t.Fatalf("no flash icon:\n%s", headerLine(m))
	}
	// Second flash line sits under the text, two columns right of the icon.
	cont := []rune(rows[1])
	if len(cont) <= col+2 || strings.TrimSpace(string(cont[:col+2])) != strings.TrimSpace(" Version: Redis 7.4.1           Memory:  1.00M") {
		t.Errorf("row 2 must keep the left column and continue the flash at column %d:\n%s", col+2, headerLine(m))
	}
	for i, r := range rows {
		if n := len([]rune(r)); n > 80 {
			t.Errorf("row %d is %d columns, over 80: %q", i, n, r)
		}
	}
	// Row 3 is reserved for (stale): the flash gets two lines and is cut with …
	if !strings.Contains(rows[1], "…") || !strings.HasSuffix(rows[2], "(stale)") {
		t.Errorf("flash must wrap to 2 lines ending in … with (stale) on row 3:\n%s", headerLine(m))
	}
}

func TestHEAD1_FallsBackToOneLineBelow24Rows(t *testing.T) {
	m, _ := startClock(t, headerFake())
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 120, Height: 23})
	lines := strings.Split(screen(m), "\n")
	if len(lines) != 23 {
		t.Fatalf("want 23 lines, got %d", len(lines))
	}
	want := " 127.0.0.1:6379  db0  Redis 7.4.1  master  keys 42  mem 1.00M  clients 3"
	if strings.TrimRight(lines[0], " ") != want || !strings.HasPrefix(lines[1], "╭") {
		t.Errorf("below 24 rows the header is one line:\n%s", strings.Join(lines[:3], "\n"))
	}
}

func TestHEAD1_BodyHeightFollowsHeaderHeight(t *testing.T) {
	for _, tc := range []struct{ rows, header int }{{23, 1}, {24, 3}, {30, 3}, {50, 3}} {
		m, _ := startClock(t, headerFake())
		m, _ = run(t, m, tea.WindowSizeMsg{Width: 100, Height: tc.rows})
		lines := strings.Split(screen(m), "\n")
		if len(lines) != tc.rows {
			t.Errorf("%d rows: screen has %d lines", tc.rows, len(lines))
			continue
		}
		top, bottom := tc.header, tc.rows-3 // hint and command bars sit below the border
		if !strings.HasPrefix(lines[top], "╭") || !strings.HasPrefix(lines[bottom], "╰") {
			t.Errorf("%d rows: border must span lines %d..%d:\n%s", tc.rows, top, bottom, strings.Join(lines, "\n"))
		}
	}
}
