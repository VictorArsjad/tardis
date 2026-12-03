package app_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// startLog is a model over a fake whose records are stamped one second apart
// from 10:41:01, so screens with times are stable.
func startLog(t *testing.T, w, h int) (tea.Model, *executor.Fake) {
	t.Helper()
	f := executor.NewFake(t)
	installDB(f, &db{Names: numbered(3)})
	tick := 0
	f.SetNow(func() time.Time {
		tick++
		return time.Date(2026, 5, 1, 10, 41, 0, 0, time.Local).Add(time.Duration(tick) * time.Second)
	})
	m := start(t, f)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	return m, f
}

// userDo sends a command as the user's, scripting its reply first.
func userDo(f *executor.Fake, rep executor.Reply, lat time.Duration, args ...any) {
	f.Script(fmt.Sprint(args[0]), rep, lat)
	f.Do(context.Background(), executor.Cmd{Args: args})
}

// logRows are the lines of the open log box, without its border: the title
// row first, then the column header, the commands and the footer.
func logRows(t *testing.T, m tea.Model) []string {
	t.Helper()
	var out []string
	col := -1
	for _, l := range strings.Split(screen(m), "\n") {
		r := []rune(l)
		if col < 0 {
			if i := strings.Index(l, "┌─ Command log"); i >= 0 {
				col = len([]rune(l[:i]))
				head, _, _ := strings.Cut(string(r[col:]), "┐")
				out = append(out, strings.TrimRight(strings.TrimPrefix(head, "┌─ "), "─ "))
			}
			continue
		}
		if len(r) <= col {
			t.Fatalf("the log box ended without a bottom border:\n%s", screen(m))
		}
		if r[col] == '└' {
			return out
		}
		row := strings.TrimPrefix(string(r[col:]), "│ ")
		body, _, _ := strings.Cut(row, " │") // the box's right border; the view goes on after it
		out = append(out, strings.TrimSpace(body))
	}
	t.Fatalf("the log is not open:\n%s", screen(m))
	return nil
}

// dataRows are the log's command rows (between the column header and the footer).
func dataRows(t *testing.T, m tea.Model) []string {
	t.Helper()
	rows := logRows(t, m)
	return rows[2 : len(rows)-1]
}

// selectedRow is the log row drawn in reverse video, as single-spaced text.
func selectedRow(t *testing.T, m tea.Model) string {
	t.Helper()
	var got []string
	for _, l := range strings.Split(rawScreen(m), "\n") {
		if loc := reverseOn.FindStringIndex(l); loc != nil {
			row, _, _ := strings.Cut(ansi.Strip(l[loc[0]:]), "│")
			got = append(got, strings.Join(strings.Fields(row), " "))
		}
	}
	if len(got) != 1 {
		t.Fatalf("want one selected row, got %q in:\n%s", got, screen(m))
	}
	return got[0]
}

// msgsOf runs cmd and returns the messages it produces, batches flattened.
func msgsOf(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch v := cmd().(type) {
	case nil:
		return nil
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range v {
			out = append(out, msgsOf(c)...)
		}
		return out
	default:
		return []tea.Msg{v}
	}
}

// pressCmd presses key and returns the model and the command it asked for.
func pressCmd(m tea.Model, key string) (tea.Model, tea.Cmd) {
	return m.Update(tea.KeyPressMsg{Code: []rune(key)[0], Text: key})
}

// clipboardOf is what a command copies: the one setClipboardMsg it produces.
// Bubble Tea keeps that message type private, so it is told by its type name.
func clipboardOf(t *testing.T, cmd tea.Cmd) (string, bool) {
	t.Helper()
	for _, msg := range msgsOf(cmd) {
		if fmt.Sprintf("%T", msg) == "tea.setClipboardMsg" {
			return fmt.Sprint(msg), true
		}
	}
	return "", false
}

var rowRE = regexp.MustCompile(`^(\d\d:\d\d:\d\d)\s+(.*?)\s+([✓✗])\s+(\S+)\s+(\S+)(\s+auto)?$`)

// parsed splits a data row into time, command, status, items, latency, auto.
func parsed(t *testing.T, row string) (tm, cmd, st, items, lat string, auto bool) {
	t.Helper()
	g := rowRE.FindStringSubmatch(row)
	if g == nil {
		t.Fatalf("not a log row: %q", row)
	}
	return g[1], g[2], g[3], g[4], g[5], g[6] != ""
}

func TestCMD2_LOpensTheLogOldestFirstTheNewestSelectedAndSendsNothing(t *testing.T) {
	m, f := startLog(t, 120, 40)
	recs := f.Records()
	m = press(t, m, "L")
	if len(f.Records()) != len(recs) {
		t.Errorf("opening the log sent %v", cmdsAfter(f, len(recs)))
	}
	rows := logRows(t, m)
	if !strings.HasPrefix(rows[0], "Command log (session)") {
		t.Errorf("title = %q", rows[0])
	}
	for _, col := range []string{"TIME", "COMMAND", "ST", "ITEMS", "LATENCY"} {
		if !strings.Contains(rows[1], col) {
			t.Errorf("column header %q lacks %s", rows[1], col)
		}
	}
	data := dataRows(t, m)
	if len(data) != len(recs) {
		t.Fatalf("%d rows for %d records:\n%s", len(data), len(recs), screen(m))
	}
	for i, r := range recs {
		tm, cmd, _, _, _, _ := parsed(t, data[i])
		if cmd != r.Display() || tm != r.Time.Format("15:04:05") {
			t.Errorf("row %d = %q, want %s %s (oldest at the top)", i, data[i], r.Time.Format("15:04:05"), r.Display())
		}
	}
	if got, want := selectedRow(t, m), strings.Join(strings.Fields(data[len(data)-1]), " "); got != want {
		t.Errorf("selected %q, want the newest %q", got, want)
	}
}

func TestCMD2_TheNewestRowStaysInViewWhenTheLogIsLongerThanTheScreen(t *testing.T) {
	m, f := startLog(t, 80, 24)
	for i := 0; i < 40; i++ {
		userDo(f, executor.Reply{Value: "v"}, time.Millisecond, "GET", fmt.Sprintf("k%02d", i))
	}
	m = press(t, m, "L")
	rows := dataRows(t, m)
	if _, cmd, _, _, _, _ := parsed(t, rows[len(rows)-1]); cmd != "GET k39" {
		t.Errorf("last visible row = %q", rows[len(rows)-1])
	}
	if got := logRows(t, m)[1]; !strings.Contains(got, "TIME") {
		t.Errorf("the column header must stay pinned, got %q", got)
	}
	if strings.Contains(selectedRow(t, m), "PING") || !strings.Contains(selectedRow(t, m), "GET k39") {
		t.Errorf("selected %q", selectedRow(t, m))
	}
	m = press(t, m, "g")
	if !strings.Contains(selectedRow(t, m), "PING") {
		t.Errorf("g: selected %q", selectedRow(t, m))
	}
	m = press(t, m, "G", "k", "k")
	if !strings.Contains(selectedRow(t, m), "GET k37") {
		t.Errorf("G k k: selected %q", selectedRow(t, m))
	}
	m = press(t, m, "j")
	if !strings.Contains(selectedRow(t, m), "GET k38") {
		t.Errorf("j: selected %q", selectedRow(t, m))
	}
}

func TestCMD2_StatusItemsAndLatencyColumns(t *testing.T) {
	m, f := startLog(t, 120, 40)
	userDo(f, executor.Reply{Value: []any{"a", "b", "c", "d"}}, 1200*time.Microsecond, "HGETALL", "user:1")
	userDo(f, executor.Reply{Err: errors.New("WRONGTYPE nope")}, 3*time.Millisecond, "LLEN", "user:1")
	userDo(f, executor.Reply{}, 2*time.Second+250*time.Millisecond, "GET", "gone")
	m = press(t, m, "L")
	want := map[string][4]string{ // command: status, items, latency, auto
		"HGETALL user:1": {"✓", "4", "1.2ms"},
		"LLEN user:1":    {"✗", "-", "3.0ms"},
		"GET gone":       {"✓", "-", "2.25s"},
	}
	for _, row := range dataRows(t, m) {
		_, cmd, st, items, lat, _ := parsed(t, row)
		if w, ok := want[cmd]; ok {
			if st != w[0] || items != w[1] || lat != w[2] {
				t.Errorf("%s: %q", cmd, row)
			}
			delete(want, cmd)
		}
	}
	if len(want) != 0 {
		t.Errorf("rows missing: %v", want)
	}
}

func TestAC17_AutoCommandsAreMarkedAndATogglesHidingThemAndItSticks(t *testing.T) {
	m, f := startLog(t, 120, 40)
	m = press(t, m, "L")
	autos := 0 // the header's INFO and DBSIZE, and the keys list's own loading calls
	for i, row := range dataRows(t, m) {
		_, _, _, _, _, auto := parsed(t, row)
		if want := f.Records()[i].Auto; auto != want {
			t.Errorf("auto mark of %q is %v, the record says %v", row, auto, want)
		}
		if auto {
			autos++
		}
	}
	if autos < 2 || autos == len(f.Records()) {
		t.Fatalf("want some commands auto and some not, got %d of %d", autos, len(f.Records()))
	}
	if rows := logRows(t, m); !strings.Contains(rows[len(rows)-1], "a hide auto") {
		t.Errorf("footer = %q", rows[len(rows)-1])
	}
	n := len(f.Records())
	m = press(t, m, "a")
	rows := logRows(t, m)
	if !strings.Contains(rows[0], "auto hidden") || !strings.Contains(rows[len(rows)-1], "a show auto") {
		t.Errorf("title %q, footer %q", rows[0], rows[len(rows)-1])
	}
	for _, row := range dataRows(t, m) {
		if _, cmd, _, _, _, auto := parsed(t, row); auto || cmd == "INFO" || cmd == "DBSIZE" {
			t.Errorf("auto row still shown: %q", row)
		}
	}
	if len(dataRows(t, m)) != len(f.Records())-autos || len(f.Records()) != n {
		t.Errorf("rows %d of %d records", len(dataRows(t, m)), len(f.Records()))
	}
	// The choice outlives the overlay: reopening keeps auto hidden.
	m = press(t, m, "esc", "L")
	if rows := logRows(t, m); !strings.Contains(rows[0], "auto hidden") {
		t.Errorf("reopened title = %q", rows[0])
	}
	m = press(t, m, "a")
	if len(dataRows(t, m)) != len(f.Records()) {
		t.Errorf("a again must show them all: %d rows", len(dataRows(t, m)))
	}
}

func TestAC17_HidingAutoMovesASelectedAutoRowToTheNearestShownOne(t *testing.T) {
	m, f := startLog(t, 120, 40)
	userDo(f, executor.Reply{Value: "OK"}, 0, "SET", "k", "v")
	f.Do(context.Background(), executor.Cmd{Args: []any{"INFO"}, Auto: true}) // the newest, so selected
	m = press(t, m, "L")
	if !strings.Contains(selectedRow(t, m), "INFO") {
		t.Fatalf("selected %q", selectedRow(t, m))
	}
	m = press(t, m, "a")
	if !strings.Contains(selectedRow(t, m), "SET k v") {
		t.Errorf("selected %q after hiding", selectedRow(t, m))
	}
}

func TestCMD4_TheLogShowsTheRingAndNoMore(t *testing.T) {
	m, f := startLog(t, 120, 40)
	f.Script("GET", executor.Reply{Value: "v"}, 0)
	for i := 0; i < executor.HistoryCap+100; i++ {
		f.Do(context.Background(), executor.Cmd{Args: []any{"GET", fmt.Sprintf("k%d", i)}})
	}
	recs := f.Records()
	if len(recs) != executor.HistoryCap {
		t.Fatalf("the ring holds %d", len(recs))
	}
	m = press(t, m, "L", "g")
	if got, want := selectedRow(t, m), recs[0].Display(); !strings.Contains(got, want) || strings.Contains(got, "PING") {
		t.Errorf("oldest = %q, want %q: what fell off the ring is not shown", got, want)
	}
	m = press(t, m, "G")
	if got, want := selectedRow(t, m), recs[len(recs)-1].Display(); !strings.Contains(got, want) {
		t.Errorf("newest = %q, want %q", got, want)
	}
}

func TestCMD4_ArgumentsOver128BytesAreShortenedInTheLog(t *testing.T) {
	m, f := startLog(t, 200, 24)
	long := strings.Repeat("x", 300)
	userDo(f, executor.Reply{Value: "OK"}, 0, "SET", "k", long)
	m = press(t, m, "L")
	row := dataRows(t, m)[len(dataRows(t, m))-1]
	if want := strings.Repeat("x", 128) + "…"; !strings.Contains(row, want) || strings.Contains(row, strings.Repeat("x", 129)) {
		t.Errorf("row = %q", row)
	}
}

func TestCMD2_RecordsThatArriveWhileTheLogIsOpenAppear(t *testing.T) {
	m, f := startLog(t, 120, 40)
	m = press(t, m, "L")
	userDo(f, executor.Reply{Value: "v"}, 0, "GET", "late")
	m = press(t, m, "x") // any message: the log reads the history again
	rows := dataRows(t, m)
	if _, cmd, _, _, _, _ := parsed(t, rows[len(rows)-1]); cmd != "GET late" {
		t.Errorf("last row = %q", rows[len(rows)-1])
	}
}

func TestCMD5_YCopiesTheSelectedCommandWholeWithOSC52AndFlashesCopied(t *testing.T) {
	m, f := startLog(t, 200, 24)
	long := strings.Repeat("y", 300)
	userDo(f, executor.Reply{Value: "OK"}, 0, "SET", "k", long)
	userDo(f, executor.Reply{Value: "v"}, 0, "GET", "k")
	m = press(t, m, "L", "k") // SET k <300 y>
	n := len(f.Records())
	m, cmd := pressCmd(m, "y")
	got, ok := clipboardOf(t, cmd)
	if !ok || got != "SET k "+long {
		t.Errorf("copied %q (%v), want the command whole", got, ok)
	}
	if !strings.Contains(screen(m), "copied") {
		t.Errorf("no copied flash:\n%s", screen(m))
	}
	if len(f.Records()) != n {
		t.Errorf("copying sent %v", cmdsAfter(f, n))
	}
	if rows := logRows(t, m); len(rows) == 0 {
		t.Error("the log must stay open after a copy")
	}
}

func TestCMD5_AnEmptyLogShowsNoCommandsAndYCopiesNothing(t *testing.T) {
	f := executor.NewFake(t)
	var m tea.Model = app.New(f, app.Options{Addr: "127.0.0.1:6379", Clock: noTick}) // Init not run: nothing sent yet
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m = press(t, m, "L")
	if rows := dataRows(t, m); len(rows) != 1 || rows[0] != "(no commands)" {
		t.Errorf("rows = %q", rows)
	}
	m, cmd := pressCmd(m, "y")
	if _, ok := clipboardOf(t, cmd); ok {
		t.Error("nothing is selected, so nothing is copied")
	}
	m = press(t, m, "j", "k", "g", "G", "a", "a")
	if !strings.Contains(screen(m), "Command log") {
		t.Error("the empty log must survive every key")
	}
}

func TestCMD6_NFR12_NoPasswordEverAppearsInTheLogOrItsCopy(t *testing.T) {
	m, f := startLog(t, 200, 40)
	ctx := context.Background()
	for _, args := range [][]any{
		{"AUTH", "hunter2"},
		{"AUTH", "bob", "hunter2"},
		{"HELLO", 3, "AUTH", "bob", "hunter2"},
		{"MIGRATE", "h", 6379, "k", 0, 1000, "AUTH", "hunter2"},
	} {
		f.Do(ctx, executor.Cmd{Args: args})
	}
	f.Refuse(executor.Cmd{Args: []any{"CONFIG", "SET", "masterauth", "hunter2"}}, "not available in tardis v1")
	m = press(t, m, "L")
	if strings.Contains(screen(m), "hunter2") {
		t.Errorf("a password is on screen:\n%s", screen(m))
	}
	rows := strings.Join(dataRows(t, m), "\n")
	for _, want := range []string{"AUTH *** ***", "HELLO 3 AUTH *** ***", "MIGRATE h 6379 k 0 1000 AUTH ***", "CONFIG SET masterauth ***"} {
		if !strings.Contains(rows, want) {
			t.Errorf("the log lacks %q:\n%s", want, rows)
		}
	}
	for i := 0; i < 5; i++ { // copy each of the five rows, newest first
		var cmd tea.Cmd
		m, cmd = pressCmd(m, "y")
		if got, ok := clipboardOf(t, cmd); !ok || strings.Contains(got, "hunter2") {
			t.Errorf("copy %d = %q", i, got)
		}
		m = press(t, m, "k")
	}
}

func TestCMD2_ARefusedCommandIsInTheLogAndOnTheCommandBar(t *testing.T) {
	m, f := startLog(t, 120, 40)
	f.Refuse(executor.Cmd{Args: []any{"KEYS", "user:*"}}, "use SCAN 0 MATCH user:*")
	m = press(t, m, "j") // any message: the bar follows the executor
	if _, bar := bars(m); strings.TrimSpace(bar) != "KEYS user:*   ✗ refused: use SCAN 0 MATCH user:*" {
		t.Errorf("command bar = %q", bar)
	}
	m = press(t, m, "L")
	rows := dataRows(t, m)
	_, cmd, st, items, lat, auto := parsed(t, rows[len(rows)-1])
	if cmd != "KEYS user:*" || st != "✗" || items != "-" || lat != "refused" || auto {
		t.Errorf("row = %q", rows[len(rows)-1])
	}
}

func TestCMD2_TheLogOwnsItsKeysAndEscOrLClosesIt(t *testing.T) {
	m, f := startLog(t, 120, 40)
	n := len(f.Records())
	m = press(t, m, "L")
	before := screen(m)
	for _, k := range []string{":", "/", "?", "enter", "x", "m", "ctrl+r"} {
		m = press(t, m, k)
		if screen(m) != before {
			t.Errorf("key %q changed the open log:\n%s", k, screen(m))
		}
	}
	if len(f.Records()) != n {
		t.Errorf("keys in the log sent %v", cmdsAfter(f, n))
	}
	for _, k := range []string{"esc", "L"} {
		m = press(t, m, k)
		if strings.Contains(screen(m), "Command log") {
			t.Errorf("%s did not close the log", k)
		}
		m = press(t, m, "L")
		if !strings.Contains(screen(m), "Command log") {
			t.Errorf("L did not reopen the log")
		}
	}
	if _, quit := run(t, m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); !quit {
		t.Error("ctrl-c must quit with the log open")
	}
}

func TestCMD2_LIsATypedLetterWhileAPromptIsOpen(t *testing.T) {
	m, _ := startLog(t, 120, 40)
	if hint, _ := bars(press(t, m, ":", "L")); hint != " :L█" {
		t.Errorf("the `:` prompt = %q", hint)
	}
	if hint, _ := bars(press(t, m, "/", "L")); hint != " /L█" {
		t.Errorf("the `/` prompt = %q", hint)
	}
}

func TestCMD2_LOpensFromTheValuePaneAndEscComesBackToIt(t *testing.T) {
	m, _ := startLog(t, 120, 40)
	m = press(t, m, "enter", "L")
	if !strings.Contains(screen(m), "Command log (session)") {
		t.Fatalf("not open:\n%s", screen(m))
	}
	m = press(t, m, "esc")
	if !strings.Contains(screen(m), "TYPE  ") || strings.Contains(screen(m), "Command log") {
		t.Errorf("the value pane must be back:\n%s", screen(m))
	}
}

func TestHEAD2_TheHeaderDoesNotRefreshWhileTheLogIsOpen(t *testing.T) {
	m, f, c := startKeysClock(t, &db{Names: numbered(3)})
	m = press(t, m, "L")
	n := len(f.Records())
	m = c.fireWait(t, m, 5*time.Second)
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("refresh while the log is open: %v", got)
	}
	m = press(t, m, "esc")
	c.fireWait(t, m, 5*time.Second)
	if got := cmdsAfter(f, n); len(got) != 2 {
		t.Errorf("refresh must resume once it closes: %v", got)
	}
}

func TestAC17_CommandBarAndLogShowTheWholeSession(t *testing.T) {
	m, f := startLog(t, 120, 40)
	userDo(f, executor.Reply{Value: []any{"a", "b"}}, 1200*time.Microsecond, "HSCAN", "user:1", 0, "COUNT", 200)
	m = press(t, m, "j")
	if _, bar := bars(m); strings.TrimSpace(bar) != "HSCAN user:1 0 COUNT 200   ✓ 2 items  1.2ms" {
		t.Errorf("command bar = %q", bar)
	}
	m = press(t, m, "L")
	if rows := dataRows(t, m); len(rows) != len(f.Records()) {
		t.Errorf("the log lists %d of %d commands", len(rows), len(f.Records()))
	}
}

// Golden screens: the log over the keys list, with auto rows and a refused
// one (ADR-0004), colour off.
func TestGolden_CommandLog(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, f := startLog(t, size[0], size[1])
			userDo(f, executor.Reply{Value: []any{"a", "b", "c", "d"}}, 1200*time.Microsecond, "HSCAN", "user:1042", 0, "COUNT", 200)
			userDo(f, executor.Reply{Err: errors.New("WRONGTYPE Operation against a key holding the wrong kind of value")}, 600*time.Microsecond, "LLEN", "user:1042")
			f.Refuse(executor.Cmd{Args: []any{"KEYS", "user:*"}}, "use SCAN 0 MATCH <pattern>")
			m = press(t, m, "L")
			testkit.Golden(t, fmt.Sprintf("testdata/log_%dx%d.golden", size[0], size[1]), screen(m)+"\n")
		})
	}
}

// The selection follows its record, not its place: with the ring full, new
// records push the oldest out and the row selected stays the same command.
func TestCMD4_TheSelectionStaysOnItsRecordWhenAFullRingDropsOlderOnes(t *testing.T) {
	m, f := startLog(t, 120, 40)
	f.Script("GET", executor.Reply{Value: "v"}, 0)
	get := func(i int) { f.Do(context.Background(), executor.Cmd{Args: []any{"GET", fmt.Sprintf("k%d", i)}}) }
	for i := 0; len(f.Records()) < executor.HistoryCap; i++ {
		get(i)
	}
	m = press(t, m, "L", "k", "k", "k")
	want := selectedRow(t, m)
	for i := 0; i < 7; i++ {
		get(100000 + i) // seven oldest records fall off the ring
	}
	m = press(t, m, "x")
	if got := selectedRow(t, m); got != want {
		t.Errorf("selected %q, was %q: the selection drifted", got, want)
	}
	// Once the selected record itself falls off, the oldest row is selected.
	for i := 0; i < executor.HistoryCap; i++ {
		get(200000 + i)
	}
	m = press(t, m, "x")
	if got, want := selectedRow(t, m), "GET k200000"; !strings.Contains(got, want) {
		t.Errorf("selected %q, want the oldest left, %q", got, want)
	}
}

func TestCMD5_YCopiesWhatRedisCliCanTakeBack(t *testing.T) {
	m, f := startLog(t, 120, 40)
	userDo(f, executor.Reply{Value: "OK"}, 0, "SET", "k", "a b\n\"c\"")
	m = press(t, m, "L")
	_, cmd := pressCmd(m, "y")
	if got, ok := clipboardOf(t, cmd); !ok || got != `SET k "a b\n\"c\""` {
		t.Errorf("copied %q (%v)", got, ok)
	}
}

func TestCMD5_YRefusesToCopyWhatOSC52CannotCarry(t *testing.T) {
	m, f := startLog(t, 200, 24)
	const prefix = "SET k "
	userDo(f, executor.Reply{Value: "OK"}, 0, "SET", "k", strings.Repeat("z", 74_000-len(prefix)))
	m = press(t, m, "L")
	if _, cmd := pressCmd(m, "y"); cmd == nil {
		t.Error("a command of exactly 74,000 bytes still copies")
	} else if _, ok := clipboardOf(t, cmd); !ok {
		t.Error("a command of exactly 74,000 bytes still copies")
	}
	userDo(f, executor.Reply{Value: "OK"}, 0, "SET", "k", strings.Repeat("z", 74_001-len(prefix)))
	m = press(t, m, "x") // the log reads the new record; the newest is selected only on open
	m = press(t, m, "G")
	m, cmd := pressCmd(m, "y")
	if got, ok := clipboardOf(t, cmd); ok {
		t.Errorf("copied %d bytes, want a warning", len(got))
	}
	if !strings.Contains(screen(m), "command too long to copy (74001 bytes)") {
		t.Errorf("no warning:\n%s", screen(m))
	}
}

func TestCMD1_TheCommandBarEscapesARefusedCommandAndItsReason(t *testing.T) {
	m, f := startLog(t, 120, 40)
	f.Refuse(executor.Cmd{Args: []any{"GET", "a\nb"}}, "bad\x1b[31m\nthing")
	m = press(t, m, "j")
	if _, bar := bars(m); strings.TrimSpace(bar) != `GET a\x0ab   ✗ refused: bad\x1b[31m\x0athing` {
		t.Errorf("command bar = %q", bar)
	}
}
