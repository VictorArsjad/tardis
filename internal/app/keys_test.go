package app_test

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
)

// reverseOn matches an SGR sequence that switches reverse video on.
var reverseOn = regexp.MustCompile(`\x1b\[[0-9;]*\b7[0-9;]*m`)

// db is a scripted keyspace: SCAN pages through names, TYPE/TTL/GETRANGE
// answer per key.
type db struct {
	names []string
	types map[string]string // default "string"
	ttls  map[string]int64  // default -1
	hll   map[string]bool
	dups  bool // every page repeats the previous page's last key
}

func numbered(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("key:%05d", i)
	}
	return out
}

func (d *db) typeOf(n string) string {
	if t, ok := d.types[n]; ok {
		return t
	}
	return "string"
}

// globMatch understands the patterns the tests send: "", "*x*", "x*" and a
// plain name.
func globMatch(pat, name string) bool {
	switch {
	case pat == "":
		return true
	case strings.HasPrefix(pat, "*") && strings.HasSuffix(pat, "*") && len(pat) > 1:
		return strings.Contains(name, pat[1:len(pat)-1])
	case strings.HasSuffix(pat, "*"):
		return strings.HasPrefix(name, pat[:len(pat)-1])
	}
	return name == pat
}

func (d *db) install(f *executor.Fake) {
	scriptServer(f)
	f.ScriptFunc("SCAN", func(args []any) executor.Reply {
		cur, _ := strconv.Atoi(fmt.Sprint(args[1]))
		count, match, typ := 0, "", ""
		for i := 2; i+1 < len(args); i += 2 {
			switch fmt.Sprint(args[i]) {
			case "COUNT":
				count, _ = strconv.Atoi(fmt.Sprint(args[i+1]))
			case "MATCH":
				match = fmt.Sprint(args[i+1])
			case "TYPE":
				typ = fmt.Sprint(args[i+1])
			}
		}
		// The scripted keyspace pages over d.names; MATCH and TYPE then drop
		// keys from a page, as Redis does (only *x*, x* and exact patterns).
		end := min(cur+count, len(d.names))
		page := []any{}
		if d.dups && cur > 0 {
			page = append(page, d.names[cur-1])
		}
		for _, n := range d.names[cur:end] {
			if typ != "" && d.typeOf(n) != typ || !globMatch(match, n) {
				continue
			}
			page = append(page, n)
		}
		next := "0"
		if end < len(d.names) {
			next = strconv.Itoa(end)
		}
		return executor.Reply{Value: []any{next, page}}
	})
	f.ScriptFunc("EXISTS", func(args []any) executor.Reply {
		if slices.Contains(d.names, fmt.Sprint(args[1])) {
			return executor.Reply{Value: int64(1)}
		}
		return executor.Reply{Value: int64(0)}
	})
	f.ScriptFunc("TYPE", func(args []any) executor.Reply {
		if t, ok := d.types[fmt.Sprint(args[1])]; ok {
			return executor.Reply{Value: t}
		}
		return executor.Reply{Value: "string"}
	})
	f.ScriptFunc("TTL", func(args []any) executor.Reply {
		if t, ok := d.ttls[fmt.Sprint(args[1])]; ok {
			return executor.Reply{Value: t}
		}
		return executor.Reply{Value: int64(-1)}
	})
	f.ScriptFunc("GETRANGE", func(args []any) executor.Reply {
		if d.hll[fmt.Sprint(args[1])] {
			return executor.Reply{Value: "HYLL"}
		}
		return executor.Reply{Value: "abc"}
	})
}

// scriptServer answers what the app asks besides the keys: PING and the
// header's INFO and DBSIZE, so no header warning gets in the way.
func scriptServer(f *executor.Fake) {
	f.Script("PING", executor.Reply{Value: "PONG"}, 0)
	f.Script("INFO", executor.Reply{Value: infoReply}, 0)
	f.Script("DBSIZE", executor.Reply{Value: int64(1204)}, 0)
}

func startKeys(t *testing.T, d *db) (tea.Model, *executor.Fake) {
	t.Helper()
	f := executor.NewFake(t)
	d.install(f)
	m := start(t, f)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	return m, f
}

// startKeysClock is startKeys with a hand-driven clock, to let flashes expire.
func startKeysClock(t *testing.T, d *db) (tea.Model, *executor.Fake, *clock) {
	t.Helper()
	f := executor.NewFake(t)
	d.install(f)
	c := &clock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	var m tea.Model = app.New(f, app.Options{Addr: "127.0.0.1:6379", Clock: c})
	m, _ = run(t, m, m.Init()())
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	return m, f, c
}

func press(t *testing.T, m tea.Model, keys ...string) tea.Model {
	t.Helper()
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "ctrl+r":
			msg = tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
		case "up":
			msg = tea.KeyPressMsg{Code: tea.KeyUp}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		case "ctrl+u":
			msg = tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
		case "backspace":
			msg = tea.KeyPressMsg{Code: tea.KeyBackspace}
		default:
			r := []rune(k)[0]
			msg = tea.KeyPressMsg{Code: r, Text: k}
		}
		m, _ = run(t, m, msg)
	}
	return m
}

// scans returns the displays of every SCAN sent.
func scans(f *executor.Fake) []string {
	var out []string
	for _, r := range f.Records() {
		if strings.HasPrefix(r.Display(), "SCAN ") {
			out = append(out, r.Display())
		}
	}
	return out
}

func rowWith(out, s string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, s) {
			return l
		}
	}
	return ""
}

func TestKEYS2_FirstPageIsOneScanCount200(t *testing.T) {
	m, f := startKeys(t, &db{names: numbered(500)})
	if got := scans(f); len(got) != 1 || got[0] != "SCAN 0 COUNT 200" {
		t.Fatalf("scans = %v", got)
	}
	out := screen(m)
	if !strings.Contains(out, "key:00000") || strings.Contains(out, "key:00200") {
		t.Errorf("first page not shown:\n%s", out)
	}
	for _, h := range []string{"KEY", "TYPE", "TTL"} {
		if !strings.Contains(out, h) {
			t.Errorf("column header %s missing:\n%s", h, out)
		}
	}
}

func TestKEYS3_TypeAndTTLShareOnePipelinePerPage(t *testing.T) {
	_, f := startKeys(t, &db{names: numbered(3)})
	pipes := map[int][]string{}
	for _, r := range f.Records() {
		if r.Pipeline != 0 {
			pipes[r.Pipeline] = append(pipes[r.Pipeline], r.Display())
		}
	}
	var typeTTL []string
	for _, cmds := range pipes {
		if strings.HasPrefix(cmds[0], "TYPE") {
			typeTTL = cmds
		}
	}
	want := "TYPE key:00000,TTL key:00000,TYPE key:00001,TTL key:00001,TYPE key:00002,TTL key:00002"
	if got := strings.Join(typeTTL, ","); got != want {
		t.Errorf("TYPE+TTL pipeline = %q, want %q", got, want)
	}
}

func TestKEYS5_TTLColumn(t *testing.T) {
	d := &db{
		names: []string{"a", "b", "c"},
		types: map[string]string{"b": "hash", "c": "zset"},
		ttls:  map[string]int64{"b": 7200},
	}
	m, _ := startKeys(t, d)
	out := screen(m)
	for key, want := range map[string][]string{
		"a": {"string", "-1 (none)"}, "b": {"hash", "7200 (2h)"}, "c": {"zset", "-1 (none)"},
	} {
		row := rowWith(out, " "+key+" ")
		if row == "" {
			row = rowWith(out, key+"  ")
		}
		for _, w := range want {
			if !strings.Contains(row, w) {
				t.Errorf("row for %s = %q, want %q", key, row, w)
			}
		}
	}
}

func TestKEYS8_MLoadsNextPageFromReturnedCursor(t *testing.T) {
	m, f := startKeys(t, &db{names: numbered(450)})
	m = press(t, m, "G")
	if !strings.Contains(screen(m), "key:00199") {
		t.Fatalf("G should reach the last loaded key:\n%s", screen(m))
	}
	m = press(t, m, "m", "G")
	if got := scans(f); len(got) != 2 || got[1] != "SCAN 200 COUNT 200" {
		t.Errorf("scans = %v", got)
	}
	if !strings.Contains(screen(m), "key:00399") {
		t.Errorf("second page not appended:\n%s", screen(m))
	}
}

func TestKEYS8_MAtEndOfKeyspaceSendsNothing(t *testing.T) {
	m, f := startKeys(t, &db{names: numbered(5)})
	press(t, m, "m")
	if got := scans(f); len(got) != 1 {
		t.Errorf("cursor 0 means done, scans = %v", got)
	}
}

func TestKEYS8_CtrlRRestartsFromCursorZero(t *testing.T) {
	m, f := startKeys(t, &db{names: numbered(450)})
	m = press(t, m, "m", "ctrl+r", "G")
	got := scans(f)
	if len(got) != 3 || got[2] != "SCAN 0 COUNT 200" {
		t.Errorf("scans = %v", got)
	}
	out := screen(m)
	if !strings.Contains(out, "key:00199") || strings.Contains(out, "key:00200") {
		t.Errorf("list should hold only the first page again:\n%s", out)
	}
}

func TestKEYS9_ListCappedAt10000WithFlash(t *testing.T) {
	m, f, c := startKeysClock(t, &db{names: numbered(10600)})
	for i := 0; i < 60; i++ {
		m = press(t, m, "m")
	}
	if b := topBorder(m); !strings.Contains(b, "⚠ list capped, narrow your filter") {
		t.Errorf("border = %q, want the capped warning (HELP-5)", b)
	}
	m = press(t, m, "G")
	if out := screen(m); !strings.Contains(out, "key:09999") || strings.Contains(out, "key:10000") {
		t.Errorf("list should stop at 10,000 keys:\n%s", out)
	}
	n := len(scans(f))
	m = c.fireWait(t, m, flash.InfoFor) // the flash repaint, not the header refresh
	if b := topBorder(m); strings.Contains(b, "list capped") {
		t.Fatalf("the flash should be gone after its time: %q", b)
	}
	m = press(t, m, "m")
	if b := topBorder(m); !strings.Contains(b, "⚠ list capped") {
		t.Errorf("m past the cap should repeat the flash: %q", b)
	}
	if len(scans(f)) != n {
		t.Error("m past the cap must not send another SCAN")
	}
}

func TestKEYS10_NonUTF8NameEscapedAndSelectable(t *testing.T) {
	bin := "bin\xff\x00z"
	m, _ := startKeys(t, &db{names: []string{"a", bin, "c"}})
	m = press(t, m, "j")
	row := rowWith(rawScreen(m), `bin\xff\x00z`)
	if row == "" {
		t.Fatalf("escaped name not shown:\n%s", screen(m))
	}
	if !reverseOn.MatchString(row) {
		t.Errorf("escaped key should be the selected row: %q", row)
	}
	if !utf8.ValidString(screen(m)) || strings.Contains(screen(m), "\x00") {
		t.Error("raw bytes leaked to the screen")
	}
}

func TestKEYS7_UnsupportedTypesLabelledAndFlashOnEnter(t *testing.T) {
	d := &db{
		names: []string{"s", "mod", "hll"},
		types: map[string]string{"mod": "ReJSON-RL"},
		hll:   map[string]bool{"hll": true},
	}
	m, f := startKeys(t, d)
	out := screen(m)
	for _, k := range []string{"mod", "hll"} {
		if row := rowWith(out, k); !strings.Contains(row, "unsupported type") {
			t.Errorf("%s row = %q, want unsupported type", k, row)
		}
	}
	if row := rowWith(out, "string"); strings.Contains(row, "unsupported") {
		t.Errorf("plain string flagged: %q", row)
	}
	for _, r := range f.Records() {
		if strings.HasPrefix(r.Display(), "GETRANGE") && !strings.HasPrefix(r.Display(), "GETRANGE s ") && !strings.HasPrefix(r.Display(), "GETRANGE hll ") {
			t.Errorf("GETRANGE sent for a non-string key: %s", r.Display())
		}
	}
	m = press(t, m, "j", "enter")
	if b := topBorder(m); !strings.Contains(b, "ℹ mod has an unsupported type") {
		t.Errorf("Enter on a module key should flash in the top border: %q", b)
	}
	if hint := lastLines(screen(m), 2); !strings.Contains(hint, ":q quit") {
		t.Errorf("the flash must not replace the hint bar: %q", hint)
	}
}

func TestAC9_HyperLogLogIsUnsupported(t *testing.T) {
	m, _ := startKeys(t, &db{names: []string{"visitors"}, hll: map[string]bool{"visitors": true}})
	if row := rowWith(screen(m), "visitors"); !strings.Contains(row, "unsupported type") {
		t.Errorf("HLL row = %q", row)
	}
}

func TestKEYS_SelectionIsFullWidthHighlight(t *testing.T) {
	m, _ := startKeys(t, &db{names: []string{"alpha", "beta"}})
	m = press(t, m, "j")
	row := rawRow(m, "beta")
	loc := reverseOn.FindStringIndex(row)
	if loc == nil {
		t.Fatalf("beta is not highlighted: %q", row)
	}
	if reverseOn.MatchString(rawRow(m, "alpha")) {
		t.Error("alpha must not be highlighted")
	}
	// From the highlight to the right border: the whole 78-cell body.
	if w := visibleWidth(row[loc[0]:strings.LastIndex(row, "│")]); w != 78 {
		t.Errorf("highlight spans %d cells, want the full 78-cell body", w)
	}
}

func TestKEYS_Navigation(t *testing.T) {
	m, _ := startKeys(t, &db{names: numbered(100)})
	selected := func() string {
		for _, l := range strings.Split(rawScreen(m), "\n") {
			if reverseOn.MatchString(l) {
				return l
			}
		}
		return ""
	}
	if !strings.Contains(selected(), "key:00000") {
		t.Fatalf("first row should start selected: %q", selected())
	}
	m = press(t, m, "j", "j", "k")
	if !strings.Contains(selected(), "key:00001") {
		t.Errorf("j j k: %q", selected())
	}
	m = press(t, m, "down", "down", "up")
	if !strings.Contains(selected(), "key:00002") {
		t.Errorf("down down up: %q", selected())
	}
	m = press(t, m, "G")
	if !strings.Contains(selected(), "key:00099") {
		t.Errorf("G: %q", selected())
	}
	m = press(t, m, "j") // stays on the last row
	if !strings.Contains(selected(), "key:00099") {
		t.Errorf("j past the end: %q", selected())
	}
	m = press(t, m, "g")
	if !strings.Contains(selected(), "key:00000") {
		t.Errorf("g: %q", selected())
	}
	m = press(t, m, "k")
	if !strings.Contains(selected(), "key:00000") {
		t.Errorf("k before the start: %q", selected())
	}
}

func TestKEYS2_ScanDuplicatesAreListedOnce(t *testing.T) {
	m, _ := startKeys(t, &db{names: numbered(205), dups: true})
	m = press(t, m, "m", "G")
	out := screen(m)
	if n := strings.Count(out, "key:00199"); n != 1 {
		t.Errorf("key:00199 shown %d times:\n%s", n, out)
	}
}

func TestKEYS2_EmptyScanPageKeepsScanning(t *testing.T) {
	f := executor.NewFake(t)
	scriptServer(f)
	calls := 0
	f.ScriptFunc("SCAN", func(args []any) executor.Reply {
		calls++
		if calls < 3 {
			return executor.Reply{Value: []any{strconv.Itoa(calls), []any{}}}
		}
		return executor.Reply{Value: []any{"0", []any{"late"}}}
	})
	f.Script("TYPE", executor.Reply{Value: "string"}, 0)
	f.Script("TTL", executor.Reply{Value: int64(-1)}, 0)
	f.Script("GETRANGE", executor.Reply{Value: "abc"}, 0)
	m := start(t, f)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(screen(m), "late") {
		t.Errorf("first page should wait for a non-empty SCAN reply:\n%s", screen(m))
	}
}

func TestKEYS2_ScanErrorIsShownAndListStaysUsable(t *testing.T) {
	f := executor.NewFake(t)
	scriptServer(f)
	f.Script("SCAN", executor.Reply{Err: errString("NOPERM no permissions to run scan")}, 0)
	m := start(t, f)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if b := topBorder(m); !strings.Contains(b, "✗ SCAN failed: NOPERM") {
		t.Errorf("border = %q, want the SCAN error flash (HELP-5)", b)
	}
	press(t, m, "j", "G", "m") // no panic on an empty list
}

type errString string

func (e errString) Error() string { return string(e) }

func lastLines(s string, n int) string {
	l := strings.Split(s, "\n")
	return strings.Join(l[len(l)-n:], "\n")
}

// CMD-3: what the user did is not auto; everything tardis adds is. The first
// page and the TYPE/TTL/GETRANGE lookups are background; m and ctrl-r are the user's.
func TestCMD3_KeysBackgroundCommandsAreAuto(t *testing.T) {
	m, f := startKeys(t, &db{names: numbered(450)})
	autoOf := func(from int) map[string]bool {
		out := map[string]bool{}
		for _, r := range f.Records()[from:] {
			verb, _, _ := strings.Cut(r.Display(), " ")
			if prev, seen := out[verb]; seen && prev != r.Auto {
				t.Errorf("%s records disagree on Auto", verb)
			}
			out[verb] = r.Auto
		}
		return out
	}
	for verb, auto := range map[string]bool{"SCAN": true, "TYPE": true, "TTL": true, "GETRANGE": true} {
		if got := autoOf(1)[verb]; got != auto {
			t.Errorf("first page: %s Auto = %v, want %v", verb, got, auto)
		}
	}
	n := len(f.Records())
	m = press(t, m, "m")
	k := len(f.Records())
	got := autoOf(n)
	if got["SCAN"] || !got["TYPE"] || !got["TTL"] || !got["GETRANGE"] {
		t.Errorf("m: Auto by verb = %v, want SCAN false, the rest true", got)
	}
	press(t, m, "ctrl+r")
	if got := autoOf(k); got["SCAN"] || !got["TYPE"] {
		t.Errorf("ctrl-r: Auto by verb = %v", got)
	}
}

// The command bar shows the last command the user caused: PING at startup,
// then the SCAN of m.
func TestCMD1_BarIgnoresAutoKeysCommands(t *testing.T) {
	m, _ := startKeys(t, &db{names: numbered(450)})
	bar := func() string { return strings.TrimSpace(lastLines(screen(m), 1)) }
	if got := bar(); !strings.HasPrefix(got, "PING") {
		t.Errorf("after the first page the bar should still show PING, got %q", got)
	}
	m = press(t, m, "m")
	if got := bar(); !strings.HasPrefix(got, "SCAN 200 COUNT 200") {
		t.Errorf("after m the bar = %q", got)
	}
}

// The keys load only once PING has worked; a failed PING sends no SCAN.
func TestKEYS2_NoScanWhenPingFails(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("PING", executor.Reply{Err: errString("NOAUTH Authentication required.")}, 0)
	f.Script("SCAN", executor.Reply{Value: []any{"0", []any{}}}, 0)
	m := start(t, f)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if got := scans(f); len(got) != 0 {
		t.Errorf("SCAN sent after a failed PING: %v", got)
	}
	if !strings.Contains(lastLines(screen(m), 1), "✗ NOAUTH") {
		t.Errorf("the failed PING should show in the command bar:\n%s", screen(m))
	}
}

// While a page is loading the screen says so.
func TestKEYS2_ScanningShownWhileLoading(t *testing.T) {
	f := executor.NewFake(t)
	(&db{names: numbered(3)}).install(f)
	var m tea.Model = app.New(f, app.Options{Addr: "x", Clock: noTick})
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	ping := m.Init()().(tea.BatchMsg)[0] // Init also starts the header refresh
	m, load := m.Update(ping())          // the PING reply starts the page load; hold it back
	if load == nil || !strings.Contains(topBorder(m), "scanning…") {
		t.Fatalf("a loading list should show scanning…:\n%s", screen(m))
	}
	m, _ = run(t, m, load())
	if strings.Contains(screen(m), "scanning…") || !strings.Contains(screen(m), "key:00000") {
		t.Errorf("scanning… should go once the page is in:\n%s", screen(m))
	}
}

// A sparse keyspace can answer 100 empty pages in a row; the walk stops there
// and tells the user to press m.
func TestKEYS2_EmptyPageBoundFlashesPressM(t *testing.T) {
	f := executor.NewFake(t)
	scriptServer(f)
	f.Script("SCAN", executor.Reply{Value: []any{"7", []any{}}}, 0)
	m := start(t, f)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if n := len(scans(f)); n != 100 {
		t.Errorf("sent %d SCANs, want the bound of 100", n)
	}
	if b := topBorder(m); !strings.Contains(b, "ℹ no keys in this stretch, press m") {
		t.Errorf("border = %q, want the press-m flash (HELP-5)", b)
	}
	if strings.Contains(screen(m), "scanning…") {
		t.Error("still scanning after the bound")
	}
}

// A key SCAN repeats is not looked up again: no TYPE, TTL or GETRANGE for it.
func TestKEYS3_DuplicateKeysCostNoLookups(t *testing.T) {
	m, f := startKeys(t, &db{names: numbered(205), dups: true})
	press(t, m, "m")
	for _, verb := range []string{"TYPE", "TTL", "GETRANGE"} {
		n := 0
		for _, r := range f.Records() {
			if strings.HasPrefix(r.Display(), verb+" key:00199") {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s key:00199 sent %d times, want 1", verb, n)
		}
	}
}

// The keys list fills the frame under both header layouts: after G the last
// key sits on the row right above the bottom border.
func TestHEAD1_KeysListFillsTheFrameUnderEitherHeader(t *testing.T) {
	for _, rows := range []int{23, 24, 30} {
		m, _ := startKeys(t, &db{names: numbered(100)})
		m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: rows})
		m = press(t, m, "G")
		lines := strings.Split(screen(m), "\n")
		if len(lines) != rows {
			t.Errorf("%d rows: screen has %d lines", rows, len(lines))
			continue
		}
		last, bottom := lines[rows-4], lines[rows-3]
		if !strings.Contains(last, "key:00099") || !strings.HasPrefix(bottom, "╰") {
			t.Errorf("%d rows: want key:00099 right above the bottom border:\n%s", rows, strings.Join(lines, "\n"))
		}
	}
}

// A flash raised by the keys list goes into the app's flash queue: it expires
// by time, not on the next key press (HELP-5).
func TestHELP5_KeysFlashStaysUntilItsTimeIsUp(t *testing.T) {
	m, _, c := startKeysClock(t, &db{names: []string{"mod", "s"}, types: map[string]string{"mod": "ReJSON-RL"}})
	m = press(t, m, "enter", "j")
	if b := topBorder(m); !strings.Contains(b, "ℹ mod has an unsupported type") {
		t.Fatalf("a key press must not clear the flash: %q", b)
	}
	m = c.fireWait(t, m, flash.InfoFor) // the flash repaint, not the header refresh
	if b := topBorder(m); strings.Contains(b, "unsupported") {
		t.Errorf("flash must be gone after %v: %q", flash.InfoFor, b)
	}
}

// While a SCAN page is in flight the top border shows scanning… between the
// database title and the flash; the column header row no longer carries it.
func TestKEYS12_ScanningShowsInTopBorder(t *testing.T) {
	// loading returns the app with the first SCAN page held back and a failed
	// header refresh flashing; land delivers the page.
	loading := func(t *testing.T, width int) (m tea.Model, land func(tea.Model) tea.Model) {
		f := executor.NewFake(t)
		(&db{names: numbered(450)}).install(f)
		f.Script("INFO", executor.Reply{Err: errString("LOADING dataset")}, 0)
		m = app.New(f, app.Options{Addr: "x", Clock: noTick})
		m, _ = run(t, m, tea.WindowSizeMsg{Width: width, Height: 24})
		start := m.Init()().(tea.BatchMsg) // PING and the header refresh
		m, page := m.Update(start[0]())
		if page == nil {
			t.Fatal("the PING reply should start the first page")
		}
		m, _ = run(t, m, start[1]())
		return m, func(m tea.Model) tea.Model {
			m, _ = run(t, m, page())
			return m
		}
	}
	columnRow := func(m tea.Model) string {
		_, below, _ := strings.Cut(screen(m), topBorder(m)+"\n")
		row, _, _ := strings.Cut(below, "\n")
		return row
	}

	t.Run("between the database title and the flash", func(t *testing.T) {
		m, land := loading(t, 80)
		if b, want := topBorder(m), "╭─ db0 ── scanning… ── ⚠ INFO: LOADING dataset ─"; !strings.HasPrefix(b, want) {
			t.Errorf("border = %q\nwant prefix %q", b, want)
		}
		if row := columnRow(m); !strings.Contains(row, "KEY") || strings.Contains(row, "scanning") {
			t.Errorf("column header row = %q, want the columns without scanning…", row)
		}
		m = land(m)
		if strings.Contains(screen(m), "scanning") {
			t.Errorf("scanning… should go once the page is in:\n%s", screen(m))
		}
		if b, want := topBorder(m), "╭─ db0 ── ⚠ INFO: LOADING dataset ─"; !strings.HasPrefix(b, want) {
			t.Errorf("border = %q\nwant prefix %q", b, want)
		}
		m, more := m.Update(tea.KeyPressMsg{Code: 'm', Text: "m"}) // the next page, held back
		if b := topBorder(m); more == nil || !strings.Contains(b, "db0 ── scanning… ──") {
			t.Errorf("m loads a page, border = %q", b)
		}
	})

	t.Run("narrow border cuts the flash first", func(t *testing.T) {
		m, _ := loading(t, 40)
		if b, want := topBorder(m), "╭─ db0 ── scanning… ── ⚠ INFO: LOADI… ─╮"; b != want {
			t.Errorf("border = %q\nwant     %q", b, want)
		}
	})
}

// Empty pages do not prove an empty keyspace: "(no keys)" waits for the SCAN to
// return cursor 0, also while the next m is walking.
func TestKEYS2_SparseWalkDoesNotClaimNoKeys(t *testing.T) {
	f := executor.NewFake(t)
	scriptServer(f)
	cursor := "7" // every page is empty; "7" means the walk is not over
	f.ScriptFunc("SCAN", func([]any) executor.Reply {
		return executor.Reply{Value: []any{cursor, []any{}}}
	})
	m := start(t, f) // stops at the 100-page bound
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if out := screen(m); strings.Contains(out, "(no keys)") {
		t.Errorf("after the empty-page bound the walk is not done:\n%s", out)
	}
	m, more := m.Update(tea.KeyPressMsg{Code: 'm', Text: "m"}) // held back
	if out := screen(m); more == nil || strings.Contains(out, "(no keys)") {
		t.Errorf("while m is scanning nothing is known yet:\n%s", out)
	}
	cursor = "0"
	m, _ = run(t, m, more())
	if out := screen(m); !strings.Contains(out, "(no keys)") {
		t.Errorf("cursor 0 and no keys: want (no keys):\n%s", out)
	}
}

// A taller window scrolls the list back: no blank rows open up below the last
// key while there are keys above to fill them.
func TestHEAD1_ResizeAfterGLeavesNoBlankRows(t *testing.T) {
	m, _ := startKeys(t, &db{names: numbered(100)})
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 23})
	m = press(t, m, "G")
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 30})
	lines := strings.Split(screen(m), "\n")
	// 3 header lines, the top border and the column row above; the bottom
	// border and the two bars below.
	rows := lines[5 : len(lines)-3]
	for i, row := range rows {
		if want := fmt.Sprintf("key:%05d", 100-len(rows)+i); !strings.Contains(row, want) {
			t.Fatalf("list row %d = %q, want %s:\n%s", i, row, want, screen(m))
		}
	}
}

// 24 rows is where the header grows to 3 lines and the list loses a row: the
// selected key stays on screen in both directions.
func TestHEAD1_SelectionStaysVisibleAcross23To24Rows(t *testing.T) {
	for name, tc := range map[string]struct {
		keys []string
		want string
	}{
		"last visible row at 23": {strings.Split(strings.Repeat("j", 16), ""), "key:00016"},
		"end of the list":        {[]string{"G"}, "key:00099"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := startKeys(t, &db{names: numbered(100)})
			m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 23})
			m = press(t, m, tc.keys...)
			for _, rows := range []int{23, 24, 23} {
				m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: rows})
				if row := rawRow(m, tc.want); !reverseOn.MatchString(row) {
					t.Errorf("%d rows: %s should be on screen and selected:\n%s", rows, tc.want, screen(m))
				}
			}
		})
	}
}

// holdFirstPage starts the app and returns it with the first SCAN page in
// flight; page runs that load.
func holdFirstPage(t *testing.T, f *executor.Fake) (m tea.Model, page tea.Cmd) {
	t.Helper()
	m = app.New(f, app.Options{Addr: "x", Clock: noTick})
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m, page = m.Update(m.Init()().(tea.BatchMsg)[0]()) // the PING reply
	if page == nil {
		t.Fatal("the PING reply should start the first page")
	}
	return m, page
}

// A failed page is no longer in flight: scanning… goes and the error flashes.
func TestKEYS12_ScanErrorClearsScanning(t *testing.T) {
	f := executor.NewFake(t)
	scriptServer(f)
	f.Script("SCAN", executor.Reply{Err: errString("NOPERM no permissions to run scan")}, 0)
	m, page := holdFirstPage(t, f)
	if b := topBorder(m); !strings.Contains(b, "scanning…") {
		t.Fatalf("loading: border = %q", b)
	}
	m, _ = run(t, m, page())
	if b := topBorder(m); strings.Contains(b, "scanning…") || !strings.Contains(b, "✗ SCAN failed: NOPERM") {
		t.Errorf("border = %q, want the error flash and no scanning…", b)
	}
}

// After ctrl-r the page of the old walk is stale: whether it finished or was
// cancelled, it must not clear scanning… or put its keys on screen.
func TestKEYS12_StalePageAfterCtrlRKeepsScanning(t *testing.T) {
	for name, finishedBefore := range map[string]bool{"finished before ctrl-r": true, "cancelled by ctrl-r": false} {
		t.Run(name, func(t *testing.T) {
			f := executor.NewFake(t)
			(&db{names: numbered(3)}).install(f)
			m, page := holdFirstPage(t, f)
			var stale tea.Msg
			if finishedBefore {
				stale = page()
			}
			m, fresh := m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
			if fresh == nil {
				t.Fatal("ctrl-r should start a new page")
			}
			if !finishedBefore {
				stale = page()
			}
			m, _ = run(t, m, stale)
			if b := topBorder(m); !strings.Contains(b, "scanning…") {
				t.Errorf("a stale page cleared scanning…: %q", b)
			}
			if out := screen(m); strings.Contains(out, "key:") {
				t.Errorf("a stale page listed its keys:\n%s", out)
			}
			m, _ = run(t, m, fresh())
			if b := topBorder(m); strings.Contains(b, "scanning…") || !strings.Contains(screen(m), "key:00002") {
				t.Errorf("the new page should land and end scanning…:\n%s", screen(m))
			}
		})
	}
}
