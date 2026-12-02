package app_test

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// bars returns the hint-bar line and the command-bar line (the last two).
func bars(m tea.Model) (hint, cmd string) {
	l := strings.Split(screen(m), "\n")
	return l[len(l)-2], l[len(l)-1]
}

// userCmds are the displays of every command the user caused or tardis sent
// after the first n records.
func cmdsAfter(f *executor.Fake, n int) []string {
	var out []string
	for _, r := range f.Records()[n:] {
		out = append(out, r.Display())
	}
	return out
}

func selectOK(f *executor.Fake) {
	f.Script("SELECT", executor.Reply{Value: "OK"}, 0)
}

func TestRAW1_ColonOpensPromptOnTheHintLine(t *testing.T) {
	m, _ := startKeys(t, &db{names: numbered(3)})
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
	m, f := startKeys(t, &db{names: numbered(5)})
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
	m, f := startKeys(t, &db{names: numbered(3)})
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
	m, _ := startKeys(t, &db{names: numbered(3)})
	hint, _ := bars(m)
	if !strings.Contains(hint, ": command") || !strings.Contains(hint, ":q quit") || strings.Contains(hint, " q quit") {
		t.Errorf("hint bar = %q", hint)
	}
}

func TestCONN6_DbSwitchesAndReloadsTheKeyspace(t *testing.T) {
	d := &db{names: []string{"old:1", "old:2"}}
	m, f := startKeys(t, d)
	selectOK(f)
	d.names = []string{"new:1"}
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
	if b := topBorder(m); !strings.HasPrefix(b, "╭─ db2") {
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
	m, f := startKeys(t, &db{names: numbered(3)})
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
	m, f := startKeys(t, &db{names: numbered(3)})
	f.Script("SELECT", executor.Reply{Err: errors.New("ERR DB index is out of range")}, 0)
	n := len(f.Records())
	m = press(t, m, ":", "d", "b", " ", "9", "9", "enter")
	b := topBorder(m)
	if !strings.Contains(b, "✗") || !strings.Contains(b, "out of range") || !strings.HasPrefix(b, "╭─ db0") {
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
	m, f := startKeys(t, &db{names: numbered(3)})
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
	m, _ := startKeys(t, &db{names: numbered(3)})
	m = press(t, m, ":", "enter") // an empty line is not kept
	m = press(t, m, ":", "up")
	if hint, _ := bars(m); hint != " :█" {
		t.Errorf("prompt = %q", hint)
	}
}

func TestCONN6_TabCompletesDatabaseNumbers(t *testing.T) {
	m, _ := startKeys(t, &db{names: numbered(3)})
	m = press(t, m, ":", "d", "tab")
	if hint, _ := bars(m); hint != " :db █" {
		t.Errorf("command name completion: %q", hint)
	}
	m = press(t, m, "tab")
	if hint, _ := bars(m); hint != " :db 0█" {
		t.Errorf("first number: %q", hint)
	}
	m = press(t, m, "tab")
	if hint, _ := bars(m); hint != " :db 1█" {
		t.Errorf("next number: %q", hint)
	}
	// Typing narrows it: numbers starting with 1, cycling 1, 10..15, then back.
	m = press(t, m, "esc", ":", "d", "b", " ", "1", "tab", "tab")
	if hint, _ := bars(m); hint != " :db 10█" {
		t.Errorf("narrowed: %q", hint)
	}
	m = press(t, m, "tab", "tab", "tab", "tab", "tab", "tab")
	if hint, _ := bars(m); hint != " :db 1█" {
		t.Errorf("cycle should wrap: %q", hint)
	}
	// Nothing completes after a number that matches nothing.
	m = press(t, m, "9", "tab")
	if hint, _ := bars(m); hint != " :db 19█" {
		t.Errorf("no candidates: %q", hint)
	}
}

func TestRAW4_OtherInputIsNotImplementedYet(t *testing.T) {
	m, f := startKeys(t, &db{names: numbered(3)})
	n := len(f.Records())
	m = press(t, m, ":", "g", "e", "t", " ", "f", "o", "o", "enter")
	if b := topBorder(m); !strings.Contains(b, "ℹ not implemented yet") {
		t.Errorf("border = %q", b)
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
	if hint, _ := bars(m); strings.Contains(hint, "█") {
		t.Errorf("prompt should close: %q", hint)
	}
}
