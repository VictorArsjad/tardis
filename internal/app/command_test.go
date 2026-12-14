package app_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
)

// bars returns the hint-bar line and the command-bar line (the last two).
func bars(m tea.Model) (hint, cmd string) {
	l := strings.Split(screen(m), "\n")
	return l[len(l)-2], l[len(l)-1]
}

// cmdsAfter are the displays of every command sent after the first n records,
// the user's and tardis's own. A refused command was not sent, so it is not here.
func cmdsAfter(f *executor.Fake, n int) []string {
	var out []string
	for _, r := range f.Records()[n:] {
		if r.Sent() {
			out = append(out, r.Display())
		}
	}
	return out
}

func selectOK(f *executor.Fake) {
	f.Script("SELECT", executor.Reply{Value: "OK"}, 0)
}

func TestRAW1_ColonOpensPromptOnTheHintLine(t *testing.T) {
	m, _ := startKeys(t, &db{Names: numbered(3)})
	m = press(t, m, ":", "d", "b", " ", "2")
	hint, cmd := bars(m)
	if hint != " :db 2█" {
		t.Errorf("prompt line = %q", hint)
	}
	if !strings.Contains(cmd, "PING") { // the last command the user caused
		t.Errorf("command bar should stay: %q", cmd)
	}
	if n := len(strings.Split(screen(m), "\n")); n != 24 {
		t.Errorf("frame height changed: %d lines", n)
	}
}

func TestRAW1_KeysGoToThePromptWhileItIsOpen(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(5)})
	before := rowWith(screen(m), "▶")
	n := len(f.Records())
	m = press(t, m, ":", "j", "j", "g", "m")
	if hint, _ := bars(m); hint != " :jjgm█" {
		t.Errorf("prompt line = %q", hint)
	}
	if got := rowWith(screen(m), "▶"); got != before {
		t.Errorf("the selection moved: %q -> %q", before, got)
	}
	if len(f.Records()) != n {
		t.Errorf("keys sent commands: %v", cmdsAfter(f, n))
	}
}

func TestRAW1_EscClosesThePromptWithoutACommand(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(3)})
	n := len(f.Records())
	m = press(t, m, ":", "d", "b", "esc")
	hint, _ := bars(m)
	if strings.Contains(hint, "█") || !strings.Contains(hint, ":q quit") {
		t.Errorf("hint bar should be back: %q", hint)
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("Esc sent %v", got)
	}
	m = press(t, m, "j") // the keys list has its keys again
	if hint, _ := bars(m); strings.Contains(hint, "█") {
		t.Errorf("prompt reopened: %q", hint)
	}
}

func TestRAW1_HintBarShowsHowToQuit(t *testing.T) {
	m, _ := startKeys(t, &db{Names: numbered(3)})
	hint, _ := bars(m)
	if !strings.Contains(hint, ": command") || !strings.Contains(hint, ":q quit") || strings.Contains(hint, " q quit") {
		t.Errorf("hint bar = %q", hint)
	}
}

func TestCONN6_DbSwitchesAndReloadsTheKeyspace(t *testing.T) {
	d := &db{Names: []string{"old:1", "old:2"}}
	m, f := startKeys(t, d)
	selectOK(f)
	d.Names = []string{"new:1"}
	n := len(f.Records())
	m = press(t, m, ":", "d", "b", " ", "2", "enter")

	var sel, scanAfter bool
	for _, c := range cmdsAfter(f, n) {
		switch {
		case c == "SELECT 2":
			sel = true
		case strings.HasPrefix(c, "SCAN 0 COUNT 200"):
			scanAfter = sel // the reload starts after the SELECT
		}
	}
	if !sel || !scanAfter {
		t.Errorf("want SELECT 2 then SCAN 0; trace = %v", cmdsAfter(f, n))
	}
	out := screen(m)
	if rowWith(out, "new:1") == "" || strings.Contains(out, "old:1") {
		t.Errorf("keyspace not reloaded:\n%s", out)
	}
	if h := strings.Split(out, "\n")[0]; !strings.Contains(h, "db2") {
		t.Errorf("header = %q", h)
	}
	if b := topBorder(m); !strings.HasPrefix(b, "╭─ KEYS  db2") {
		t.Errorf("border = %q", b)
	}
	hint, cmd := bars(m)
	if strings.Contains(hint, "█") {
		t.Errorf("prompt should close: %q", hint)
	}
	if !strings.Contains(cmd, "SELECT 2") {
		t.Errorf("command bar = %q", cmd)
	}
}

func TestCONN6_NotANumberIsAnErrorFlash(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(3)})
	selectOK(f)
	n := len(f.Records())
	m = press(t, m, ":", "d", "b", " ", "x", "enter")
	if b := topBorder(m); !strings.Contains(b, "✗") || !strings.Contains(b, "db0") {
		t.Errorf("want an error flash and db0: %q", b)
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
	if h := strings.Split(screen(m), "\n")[0]; !strings.Contains(h, "db0") {
		t.Errorf("header = %q", h)
	}
}

func TestCONN6_RedisRefusalKeepsTheDatabase(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(3)})
	f.Script("SELECT", executor.Reply{Err: errors.New("ERR DB index is out of range")}, 0)
	n := len(f.Records())
	m = press(t, m, ":", "d", "b", " ", "9", "9", "enter")
	b := topBorder(m)
	if !strings.Contains(b, "✗") || !strings.Contains(b, "out of range") || !strings.HasPrefix(b, "╭─ KEYS  db0") {
		t.Errorf("border = %q", b)
	}
	if got := cmdsAfter(f, n); len(got) != 1 || got[0] != "SELECT 99" {
		t.Errorf("trace = %v, want only SELECT 99 (no reload)", got)
	}
	if h := strings.Split(screen(m), "\n")[0]; !strings.Contains(h, "db0") {
		t.Errorf("header = %q", h)
	}
}

func TestRAW2_UpDownWalkTheSessionHistory(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(3)})
	selectOK(f)
	m = press(t, m, ":", "d", "b", " ", "1", "enter")
	m = press(t, m, ":", "d", "b", " ", "3", "enter")
	m = press(t, m, ":")
	want := func(line string) {
		t.Helper()
		if hint, _ := bars(m); hint != line {
			t.Errorf("prompt = %q, want %q", hint, line)
		}
	}
	m = press(t, m, "up")
	want(" :db 3█")
	m = press(t, m, "up")
	want(" :db 1█")
	m = press(t, m, "up") // the oldest stays
	want(" :db 1█")
	m = press(t, m, "down")
	want(" :db 3█")
	m = press(t, m, "down") // past the newest: what was being typed (nothing)
	want(" :█")
}

func TestRAW2_HistoryDoesNotMoveTheKeysSelectionOrKeepEmptyLines(t *testing.T) {
	m, _ := startKeys(t, &db{Names: numbered(3)})
	m = press(t, m, ":", "enter") // an empty line is not kept
	m = press(t, m, ":", "up")
	if hint, _ := bars(m); hint != " :█" {
		t.Errorf("prompt = %q", hint)
	}
}

// keyspaceInfo is an INFO reply whose # Keyspace lists the given databases.
func keyspaceInfo(dbs ...int) string {
	out := infoReply + "# Keyspace\r\n"
	for _, n := range dbs {
		out += fmt.Sprintf("db%d:keys=3,expires=0,avg_ttl=0\r\n", n)
	}
	return out
}

// startDB is startKeys on database current, with INFO listing keyspace.
func startDB(t *testing.T, current int, keyspace ...int) (tea.Model, *executor.Fake) {
	t.Helper()
	f := executor.NewFake(t)
	installDB(f, &db{Names: numbered(3)})
	f.Script("INFO", executor.Reply{Value: keyspaceInfo(keyspace...)}, 0)
	var m tea.Model = app.New(f, app.Options{Addr: "127.0.0.1:6379", DB: current, Clock: noTick})
	m, _ = run(t, m, m.Init()())
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	return m, f
}

// PRD A9: Tab after `:db ` cycles through the databases that hold keys (from
// the INFO the header refresh sends) and the current one, ascending.
func TestA9_TabCompletesDatabasesThatHoldKeys(t *testing.T) {
	m, _ := startDB(t, 3, 0, 5, 9)
	line := func(want string) {
		t.Helper()
		if hint, _ := bars(m); hint != want {
			t.Errorf("prompt = %q, want %q", hint, want)
		}
	}
	m = press(t, m, ":", "d", "tab")
	line(" :db █")
	m = press(t, m, "tab")
	line(" :db 0█")
	m = press(t, m, "tab")
	line(" :db 3█") // the current database is always offered
	m = press(t, m, "tab", "tab")
	line(" :db 9█")
	m = press(t, m, "tab")
	line(" :db 0█") // wraps
	// A typed number narrows the candidates; no match leaves the text alone.
	m = press(t, m, "ctrl+u", "d", "b", " ", "9", "tab")
	line(" :db 9█")
	m = press(t, m, "7", "tab")
	line(" :db 97█")
}

// With nothing in the keyspace the current database is still offered.
func TestA9_TabOffersTheCurrentDatabaseWhenKeyspaceIsEmpty(t *testing.T) {
	m, _ := startDB(t, 4)
	m = press(t, m, ":", "d", "b", " ", "tab")
	if hint, _ := bars(m); hint != " :db 4█" {
		t.Errorf("prompt = %q", hint)
	}
}

func TestRAW4_CtrlCQuitsWhileThePromptIsOpen(t *testing.T) {
	m, _ := startKeys(t, &db{Names: numbered(3)})
	m = press(t, m, ":", "d")
	if _, quit := run(t, m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); !quit {
		t.Error("ctrl-c must quit with the prompt open")
	}
}

// `:q` takes no arguments: `:q extra` is not an internal command, so it is a
// raw command (RAW-4): an unknown command is a write, so it is confirmed; never a quit.
func TestRAW4_QWithArgumentsIsNotQuit(t *testing.T) {
	m, _ := startKeys(t, &db{Names: numbered(3)})
	m = press(t, m, ":", "q", " ", "x")
	m, quit := run(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if quit {
		t.Error(":q extra must not quit")
	}
	if out := screen(m); !strings.Contains(out, "Confirm write") || !strings.Contains(out, "q x ?") {
		t.Errorf("screen:\n%s", out)
	}
}

// While a SELECT is in flight another :db is refused, so the replies cannot
// arrive in an order that disagrees with the executor's.
func TestCONN6_DbIsIgnoredWhileASelectIsInFlight(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(3)})
	selectOK(f)
	n := len(f.Records())
	m, _ = m.Update(tea.KeyPressMsg{Code: ':', Text: ":"})
	for _, k := range []string{"d", "b", " ", "2"} {
		m, _ = m.Update(tea.KeyPressMsg{Code: rune(k[0]), Text: k})
	}
	m, held := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter}) // SELECT 2 starts, unanswered
	if held == nil {
		t.Fatal("Enter should start the SELECT")
	}
	m = press(t, m, ":", "d", "b", " ", "3", "enter")
	if b := topBorder(m); !strings.Contains(b, "ℹ SELECT in progress") {
		t.Errorf("border = %q", b)
	}
	m, _ = run(t, m, held()) // now the first SELECT's reply arrives
	if got := cmdsAfter(f, n); !slices.Contains(got, "SELECT 2") || slices.Contains(got, "SELECT 3") {
		t.Errorf("trace = %v", got)
	}
	if b := topBorder(m); !strings.Contains(b, "db2") {
		t.Errorf("border = %q", b)
	}
	m = press(t, m, ":", "d", "b", " ", "3", "enter") // and now a new one is accepted
	if b := topBorder(m); !strings.Contains(b, "db3") {
		t.Errorf("after the reply: border = %q", b)
	}
}

// A header refresh that started under the old database and lands after the
// switch is dropped: its counts belong to the wrong database.
func TestCONN6_StaleHeaderRefreshIsDroppedAfterDbSwitch(t *testing.T) {
	f := executor.NewFake(t)
	installDB(f, &db{Names: numbered(3)})
	selectOK(f)
	var m tea.Model = app.New(f, app.Options{Addr: "x", Clock: noTick})
	batch := m.Init()().(tea.BatchMsg)
	stale := batch[1]() // the refresh runs now, under db0: DBSIZE 1204
	m, _ = run(t, m, batch[0]())
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 120, Height: 24})
	f.Script("DBSIZE", executor.Reply{Value: int64(7)}, 0) // what db2 holds
	m = press(t, m, ":", "d", "b", " ", "2", "enter")
	if h := headerLine(m); !strings.Contains(h, "7") || !strings.Contains(h, "db2") {
		t.Fatalf("after the switch: %s", h)
	}
	m, _ = run(t, m, stale)
	if h := headerLine(m); strings.Contains(h, "1204") || !strings.Contains(h, "7") {
		t.Errorf("a stale refresh overwrote the header:\n%s", h)
	}
}

func TestRAW4_OtherInputIsARawCommand(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(3)})
	n := len(f.Records())
	m = press(t, m, ":", "g", "e", "t", " ", "k", "e", "y", ":", "0", "0", "0", "0", "1", "enter")
	if out := screen(m); !strings.Contains(out, ": get key:00001") || !strings.Contains(out, "→ GETRANGE key:00001 0 65535") { // sent in its bounded form (VIEW-2)
		t.Errorf("screen:\n%s", out)
	}
	if got := cmdsAfter(f, n); !slices.Equal(got, []string{"STRLEN key:00001", "EXISTS key:00001", "GETRANGE key:00001 0 65535"}) {
		t.Errorf("sent %v", got)
	}
	if hint, _ := bars(m); strings.Contains(hint, "█") {
		t.Errorf("prompt should close: %q", hint)
	}
}
