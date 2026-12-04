package app_test

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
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
	return c.fireAt(t, m, 0, d)
}

// fireWait advances the clock by d and delivers the oldest pending tick that
// was scheduled to wait d, leaving the others pending.
func (c *clock) fireWait(t *testing.T, m tea.Model, d time.Duration) tea.Model {
	t.Helper()
	return c.fireAt(t, m, slices.Index(c.waits, d), d)
}

// fireAt advances the clock by d and delivers the pending tick at index i.
func (c *clock) fireAt(t *testing.T, m tea.Model, i int, d time.Duration) tea.Model {
	t.Helper()
	if i < 0 || i >= len(c.fns) {
		t.Fatalf("no such tick is pending, waits = %v", c.waits)
	}
	fn := c.fns[i]
	c.fns, c.waits = slices.Delete(c.fns, i, i+1), slices.Delete(c.waits, i, i+1)
	c.now = c.now.Add(d)
	m, _ = run(t, m, fn(c.now))
	return m
}

func headerFake(t *testing.T) *executor.Fake {
	t.Helper()
	f := executor.NewFake(t)
	f.Script("PING", executor.Reply{Value: "PONG"}, time.Millisecond)
	f.Script("INFO", executor.Reply{Value: infoReply}, time.Millisecond)
	f.Script("DBSIZE", executor.Reply{Value: int64(42)}, time.Millisecond)
	f.Script("SCAN", executor.Reply{Value: []any{"0", []any{}}}, time.Millisecond)
	return f
}

func startClock(t *testing.T, f *executor.Fake) (tea.Model, *clock) {
	t.Helper()
	return startClockAt(t, f, "127.0.0.1:6379")
}

func startClockAt(t *testing.T, f *executor.Fake, addr string) (tea.Model, *clock) {
	t.Helper()
	testkit.Guard(t, f)
	c := &clock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	var m tea.Model = app.New(f, app.Options{Addr: addr, Clock: c})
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
		if r.Auto && r.Display() == name {
			n++
		}
	}
	return n
}

func TestAC4_HeaderShowsAllFieldsFromInfoAndDbsize(t *testing.T) {
	f := headerFake(t)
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
	f := headerFake(t)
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
	f := headerFake(t)
	m, c := startClock(t, f)
	f.Script("INFO", executor.Reply{Err: errors.New("LOADING Redis is loading")}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	got := headerLine(m)
	for _, want := range []string{"Keys:    42", "Clients: 3", "(stale)"} {
		if !strings.Contains(got, want) {
			t.Errorf("header = %q, want it to contain %q", got, want)
		}
	}
	if strings.Contains(got, "LOADING") {
		t.Errorf("the flash is in the border, not the header:\n%s", got)
	}
	if b := topBorder(m); !strings.HasPrefix(b, "╭─ KEYS  db0 ") || !strings.Contains(b, "⚠ INFO: LOADING Redis is loading ─") {
		t.Errorf("border = %q, want the flash in its title", b)
	}
	f.Script("INFO", executor.Reply{Value: infoReply}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	if got := headerLine(m); strings.Contains(got, "stale") {
		t.Errorf("a good refresh clears stale: %q", got)
	}
}

func TestHELP5_FlashDisappearsWhenItsTimeIsUp(t *testing.T) {
	f := headerFake(t)
	m, c := startClock(t, f)
	f.Script("DBSIZE", executor.Reply{Err: errors.New("boom")}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second) // refresh fails, warn flash starts
	if !strings.Contains(topBorder(m), "boom") {
		t.Fatalf("flash not shown: %q", topBorder(m))
	}
	// One pending tick is the next refresh, the other is the flash expiry.
	if len(c.waits) != 2 || c.waits[1] != 3*time.Second {
		t.Fatalf("a repaint must be scheduled for when the flash ends, waits = %v", c.waits)
	}
	c.fns, c.waits = c.fns[1:], c.waits[1:] // drop the refresh tick; fire the flash one
	m = c.fire(t, m, 3*time.Second)
	if strings.Contains(topBorder(m), "boom") {
		t.Errorf("flash must be gone after 3s: %q", topBorder(m))
	}
}

func TestCMD1_AutoCommandsDoNotReplaceCommandBar(t *testing.T) {
	f := headerFake(t)
	m, _ := startClock(t, f)
	lines := strings.Split(screen(m), "\n")
	if got := strings.TrimSpace(lines[len(lines)-1]); !strings.HasPrefix(got, "PING") {
		t.Errorf("command bar = %q, want the last user command, not INFO/DBSIZE", got)
	}
}

func TestHELP5_ManyFlashesShareOneRepaintTickChain(t *testing.T) {
	f := headerFake(t)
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
	m, _ := width80(t, headerFake(t))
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
	f := headerFake(t)
	m, c := width80(t, f)
	f.Script("INFO", executor.Reply{Err: errors.New("LOADING dataset")}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	rows := headerRows(m)
	want := []string{
		" Server:  127.0.0.1:6379 db0    Keys:    42",
		" Version: Redis 7.4.1           Memory:  1.00M",
		" Role:    master                Clients: 3       (stale)",
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("header row %d = %q\nwant          %q", i, rows[i], want[i])
		}
	}
	if b := topBorder(m); !strings.HasPrefix(b, "╭─ KEYS  db0 ── ⚠ INFO: LOADING dataset ─") || ansi.StringWidth(b) != 80 {
		t.Errorf("border = %q", b)
	}
}

func TestHEAD1_BorderTitleShowsDatabaseWithoutFlash(t *testing.T) {
	m, _ := width80(t, headerFake(t))
	want := "╭─ KEYS  db0 ─" + strings.Repeat("─", 80-15) + "╮"
	if got := topBorder(m); got != want {
		t.Errorf("border = %q\nwant     %q", got, want)
	}
}

func TestHELP5_LongFlashIsCutInTheBorderAt80Columns(t *testing.T) {
	f := headerFake(t)
	m, c := width80(t, f)
	long := "LOADING the dataset is still being loaded into memory please wait for it to finish"
	f.Script("INFO", executor.Reply{Err: errors.New(long)}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	b := topBorder(m)
	if w := ansi.StringWidth(b); w != 80 {
		t.Errorf("border is %d columns, want 80: %q", w, b)
	}
	if !strings.HasPrefix(b, "╭─ KEYS  db0 ── ⚠ INFO: LOADING the dataset") || !strings.HasSuffix(b, "… ─╮") {
		t.Errorf("flash must be one line cut with … inside the border: %q", b)
	}
	if rows := headerRows(m); strings.Contains(strings.Join(rows, ""), "…") {
		t.Errorf("no flash text in the header:\n%s", headerLine(m))
	}
}

func TestHEAD1_FallsBackToOneLineBelow24Rows(t *testing.T) {
	m, _ := startClock(t, headerFake(t))
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 120, Height: 23})
	lines := strings.Split(screen(m), "\n")
	if len(lines) != 23 {
		t.Fatalf("want 23 lines, got %d", len(lines))
	}
	want := " 127.0.0.1:6379  db0  Redis 7.4.1  master  keys 42  mem 1.00M  clients 3"
	if strings.TrimRight(lines[0], " ") != want || !strings.HasPrefix(lines[1], "╭─ KEYS  db0 ─") {
		t.Errorf("below 24 rows the header is one line:\n%s", strings.Join(lines[:3], "\n"))
	}
}

func TestHELP5_FallbackFlashesInTheBorderTitleAndStaleStaysInTheLine(t *testing.T) {
	f := headerFake(t)
	m, c := startClock(t, f)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 120, Height: 23})
	f.Script("INFO", executor.Reply{Err: errors.New("LOADING dataset")}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	lines := strings.Split(screen(m), "\n")
	if !strings.HasPrefix(lines[1], "╭─ KEYS  db0 ") || !strings.Contains(lines[1], "⚠ INFO: LOADING dataset ─") {
		t.Errorf("flash must be in the border title: %q", lines[1])
	}
	if l := strings.TrimRight(lines[0], " "); strings.Contains(l, "LOADING") || !strings.HasSuffix(l, "(stale)") {
		t.Errorf("one-line header has (stale) at its end and no flash: %q", l)
	}
}

func TestHEAD1_BodyHeightFollowsHeaderHeight(t *testing.T) {
	for _, tc := range []struct{ rows, header int }{{23, 1}, {24, 3}, {30, 3}, {50, 3}} {
		m, _ := startClock(t, headerFake(t))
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

// longAddr is long enough that the header does not fit in 80 columns.
const longAddr = "redis-primary.payments.svc.cluster.local:6379"

// staleAt fails one refresh at the given height, 80 columns wide, with a long
// address, and returns the screen lines.
func staleAt(t *testing.T, height int) []string {
	t.Helper()
	f := headerFake(t)
	f.Script("DBSIZE", executor.Reply{Value: int64(1204)}, time.Millisecond)
	m, c := startClockAt(t, f, longAddr)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: height})
	f.Script("INFO", executor.Reply{Err: errors.New("LOADING dataset")}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	return strings.Split(screen(m), "\n")
}

func assertFits(t *testing.T, lines []string, width, height int) {
	t.Helper()
	if len(lines) != height {
		t.Errorf("screen has %d lines, want %d", len(lines), height)
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w > width {
			t.Errorf("line %d is %d columns, want at most %d: %q", i, w, width, l)
		}
	}
}

func TestHEAD3_StaleVisibleInNarrowFallbackHeader(t *testing.T) {
	lines := staleAt(t, 23)
	assertFits(t, lines, 80, 23)
	if l := strings.TrimRight(lines[0], " "); !strings.HasSuffix(l, "… (stale)") {
		t.Errorf("header = %q, want it cut with … and ending in (stale)", l)
	}
}

func TestHEAD3_StaleVisibleWithLongAddress(t *testing.T) {
	lines := staleAt(t, 24)
	assertFits(t, lines, 80, 24)
	if l := strings.TrimRight(lines[2], " "); !strings.HasSuffix(l, "(stale)") {
		t.Errorf("header row 3 = %q, want (stale) at its end\n%s", l, strings.Join(lines[:3], "\n"))
	}
}

// assertValuesVisible checks that the second header column is shown whole.
func assertValuesVisible(t *testing.T, lines []string) {
	t.Helper()
	for i, want := range []string{"Keys:    1204", "Memory:  1.00M", "Clients: 3"} {
		if !strings.Contains(lines[i], want) {
			t.Errorf("header row %d = %q, want %q fully on screen", i, lines[i], want)
		}
	}
}

func TestHEAD3_StaleKeepsValuesVisibleWithLongAddress(t *testing.T) {
	lines := staleAt(t, 24)
	assertFits(t, lines, 80, 24)
	assertValuesVisible(t, lines)
	if l := strings.TrimRight(lines[2], " "); !strings.HasSuffix(l, "(stale)") {
		t.Errorf("header row 3 = %q, want (stale) at its end", l)
	}
}

func TestHEAD1_LongAddressFitsWidth(t *testing.T) {
	for name, addr := range map[string]string{
		"fits as it is": longAddr,
		"too long":      "redis-primary-replica-0.payments.svc.cluster.local.example:6379",
	} {
		t.Run(name, func(t *testing.T) {
			f := headerFake(t)
			f.Script("DBSIZE", executor.Reply{Value: int64(1204)}, time.Millisecond)
			m, _ := startClockAt(t, f, addr)
			m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
			lines := strings.Split(screen(m), "\n")
			assertFits(t, lines, 80, 24)
			assertValuesVisible(t, lines)
		})
	}
}

func TestHELP5_MultiLineFlashStaysOneLine(t *testing.T) {
	f := headerFake(t)
	m, c := width80(t, f)
	f.Script("INFO", executor.Reply{Err: errors.New("ERR first\nsecond\tthird")}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	assertFits(t, strings.Split(screen(m), "\n"), 80, 24)
	if b := topBorder(m); !strings.HasPrefix(b, "╭─ KEYS  db0 ── ⚠ INFO: ERR first second third ─") || !strings.HasSuffix(b, "╮") {
		t.Errorf("border = %q, want the whole flash on one line", b)
	}
}

func TestHELP5_BorderKeepsItsColourAfterFlash(t *testing.T) {
	f := headerFake(t)
	m, c := width80(t, f)
	f.Script("INFO", executor.Reply{Err: errors.New("boom")}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	var line string
	for _, l := range strings.Split(m.View().Content, "\n") {
		if strings.Contains(l, "╭") {
			line = l
			break
		}
	}
	before, after, found := strings.Cut(line, "boom")
	if !found {
		t.Fatalf("no flash in the top border: %q", line)
	}
	border := strings.SplitN(lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render("x"), "x", 2)[0]
	// Walk the escapes: every border rune, on both sides of the flash title,
	// must be drawn while the border colour is the active style.
	active, runs := "", 0
	for _, part := range []string{before, after} {
		for _, tok := range regexp.MustCompile("\x1b\\[[0-9;]*m|[╭─╮]").FindAllString(part, -1) {
			switch {
			case tok == "\x1b[m" || tok == "\x1b[0m":
				active = ""
			case strings.HasPrefix(tok, "\x1b"):
				active = tok
			default:
				runs++
				if active != border {
					t.Fatalf("border rune %q has style %q, want %q in %q", tok, active, border, line)
				}
			}
		}
	}
	if runs == 0 || !strings.Contains(after, "╮") {
		t.Errorf("no border runs after the flash: %q", line)
	}
}

func TestHELP5_FlashIconPerLevel(t *testing.T) {
	for level, icon := range map[flash.Level]string{flash.Info: "ℹ", flash.Warn: "⚠", flash.Error: "✗"} {
		m, _ := width80(t, headerFake(t))
		model := m.(app.Model)
		model, _ = model.Show(flash.Message{Level: level, Text: "msg"})
		if b, want := topBorder(model), "╭─ KEYS  db0 ── "+icon+" msg ─"; !strings.HasPrefix(b, want) {
			t.Errorf("level %d: border = %q, want prefix %q", level, b, want)
		}
	}
}

// topBorder is the first screen line that starts the frame.
func topBorder(m tea.Model) string {
	for _, l := range strings.Split(screen(m), "\n") {
		if strings.HasPrefix(l, "╭") {
			return l
		}
	}
	return ""
}
