package app_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/testkit"
)

func filterDB() *db {
	return &db{
		Names: []string{"order:1", "user", "user:1", "user:2", "zzz"},
		Types: map[string]string{"user": "hash", "user:1": "hash"},
		TTLs:  map[string]int64{"user": 7200},
	}
}

// typeKeys is s as one key name per rune, for press.
func typeKeys(s string) []string {
	var ks []string
	for _, r := range s {
		ks = append(ks, string(r))
	}
	return ks
}

func TestAC6_FilterShowsWrappedScanInCommandBar(t *testing.T) {
	m, f := startKeys(t, filterDB())
	m = press(t, m, "/", "o", "r", "d", "enter")
	_, cmd := bars(m)
	if !strings.Contains(cmd, "SCAN 0 MATCH *ord* COUNT 200") {
		t.Errorf("command bar = %q", cmd)
	}
	out := screen(m)
	if rowWith(out, "order:1") == "" || rowWith(out, "zzz") != "" {
		t.Errorf("list not filtered:\n%s", out)
	}
	if got := scans(f); got[len(got)-1] != "SCAN 0 MATCH *ord* COUNT 200" {
		t.Errorf("scans = %v", got)
	}
}

func TestKEYS4_SlashOpensTheFilterPromptOnTheHintLine(t *testing.T) {
	m, f := startKeys(t, filterDB())
	n := len(f.Records())
	before := rowWith(screen(m), "▶")
	m = press(t, m, "/", "j", "j", "g", "m")
	if hint, _ := bars(m); hint != " /jjgm█" {
		t.Errorf("prompt line = %q", hint)
	}
	if got := rowWith(screen(m), "▶"); got != before {
		t.Errorf("the selection moved: %q -> %q", before, got)
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("keys sent commands: %v", got)
	}
}

func TestKEYS4_HintBarShowsTheFilterKey(t *testing.T) {
	m, _ := startKeys(t, filterDB())
	if hint, _ := bars(m); !strings.Contains(hint, "/ filter") || !strings.Contains(hint, ": command") {
		t.Errorf("hint bar = %q", hint)
	}
}

func TestKEYS4_SlashWhileColonIsOpenTypesASlash(t *testing.T) {
	m, f := startKeys(t, filterDB())
	n := len(f.Records())
	m = press(t, m, ":", "/", "a")
	if hint, _ := bars(m); hint != " :/a█" {
		t.Errorf("prompt line = %q", hint)
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
}

func TestKEYS4_ColonWhileSlashIsOpenTypesAColon(t *testing.T) {
	m, _ := startKeys(t, filterDB())
	m = press(t, m, "/", ":", "q")
	if hint, _ := bars(m); hint != " /:q█" {
		t.Errorf("prompt line = %q", hint)
	}
}

func TestKEYS4_ActiveFilterShowsInTheTopBorder(t *testing.T) {
	m, _ := startKeys(t, filterDB())
	m = press(t, m, "/", "u", "s", "e", "r", ":", "*", "enter")
	if b := topBorder(m); !strings.HasPrefix(b, "╭─ KEYS  db0 › user:* ") {
		t.Errorf("border = %q", b)
	}
}

func TestKEYS4_NarrowBorderCutsTheFilterTitle(t *testing.T) {
	m, _ := startKeys(t, filterDB())
	m = press(t, m, "/")
	m = press(t, m, typeKeys("a-very-long-filter-text-that-cannot-fit-in-a-narrow-border*")...)
	m = press(t, m, "enter")
	m = resizeTo(t, m, 30, 24) // full mode at a narrow width (below 24 rows is minimal, ticket 24)
	b := topBorder(m)
	if !strings.HasPrefix(b, "╭─ KEYS  db0 › a-very") || strings.Contains(b, "narrow-border*") {
		t.Errorf("border = %q", b)
	}
}

func TestKEYS4_EscInThePromptKeepsTheActiveFilter(t *testing.T) {
	m, f := startKeys(t, filterDB())
	m = press(t, m, "/", "u", "s", "e", "r", ":", "*", "enter")
	n := len(f.Records())
	m = press(t, m, "/", "x", "esc")
	if hint, _ := bars(m); strings.Contains(hint, "█") {
		t.Errorf("prompt should close: %q", hint)
	}
	if b := topBorder(m); !strings.Contains(b, "› user:*") {
		t.Errorf("filter lost: %q", b)
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("Esc sent %v", got)
	}
}

func TestKEYS4_ReopeningThePromptPrefillsTheFilter(t *testing.T) {
	m, _ := startKeys(t, filterDB())
	m = press(t, m, "/", "u", "s", "e", "r", "enter")
	m = press(t, m, "/")
	if hint, _ := bars(m); hint != " /user█" {
		t.Errorf("prompt line = %q", hint)
	}
	m = press(t, m, ":", "*", "enter")
	if b := topBorder(m); !strings.Contains(b, "› user:*") {
		t.Errorf("border = %q", b)
	}
}

func TestKEYS4_SlashPromptHistoryIsSeparateFromColon(t *testing.T) {
	m, f := startKeys(t, filterDB())
	selectOK(f)
	m = press(t, m, ":", "d", "b", " ", "1", "enter")
	m = press(t, m, "/", "a", "enter")
	m = press(t, m, "/", "ctrl+u", "up")
	if hint, _ := bars(m); hint != " /a█" {
		t.Errorf("/ history = %q", hint)
	}
	m = press(t, m, "esc", ":", "up")
	if hint, _ := bars(m); hint != " :db 1█" {
		t.Errorf(": history = %q", hint)
	}
}

func TestKEYS4_EscInTheListClearsTheFilter(t *testing.T) {
	m, f := startKeys(t, filterDB())
	m = press(t, m, "/", "o", "r", "d", "enter")
	n := len(f.Records())
	m = press(t, m, "esc")
	got := cmdsAfter(f, n)
	if len(got) == 0 || got[0] != "SCAN 0 COUNT 200" {
		t.Errorf("trace after Esc = %v, want an unfiltered SCAN from 0", got)
	}
	if b := topBorder(m); strings.Contains(b, "›") {
		t.Errorf("border still shows a filter: %q", b)
	}
	if rowWith(screen(m), "zzz") == "" {
		t.Errorf("list not unfiltered:\n%s", screen(m))
	}
}

func TestKEYS4_EscInTheListWithoutAFilterDoesNothing(t *testing.T) {
	m, f := startKeys(t, filterDB())
	n := len(f.Records())
	press(t, m, "esc")
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
}

func TestKEYS8_CtrlRKeepsTheFilterThroughTheApp(t *testing.T) {
	m, f := startKeys(t, filterDB())
	m = press(t, m, "/", "u", "s", "e", "r", "enter")
	n := len(f.Records())
	m = press(t, m, "ctrl+r")
	var cmds []string
	for _, c := range cmdsAfter(f, n) {
		if strings.HasPrefix(c, "SCAN ") || strings.HasPrefix(c, "EXISTS ") {
			cmds = append(cmds, c)
		}
	}
	if strings.Join(cmds, "|") != "EXISTS user|SCAN 0 MATCH *user* COUNT 200" {
		t.Errorf("trace after ctrl-r = %v", cmds)
	}
	if b := topBorder(m); !strings.Contains(b, "› user") {
		t.Errorf("border = %q", b)
	}
}

func TestKEYS11_MissingKeyFlashShowsInTheTopBorder(t *testing.T) {
	m, f := startKeys(t, filterDB())
	m = press(t, m, "/", "g", "h", "o", "s", "t", "enter")
	if b := topBorder(m); !strings.Contains(b, "key ghost does not exist (EXISTS → 0)") {
		t.Errorf("border = %q", b)
	}
	var seq []string
	for _, c := range cmdsAfter(f, 0) {
		if strings.HasPrefix(c, "EXISTS ") || strings.HasPrefix(c, "SCAN 0 MATCH") {
			seq = append(seq, c)
		}
	}
	if strings.Join(seq, "|") != "EXISTS ghost|SCAN 0 MATCH *ghost* COUNT 200" {
		t.Errorf("trace = %v", seq)
	}
}

func TestKEYS11_ExistingKeyIsPinnedFirstThroughTheApp(t *testing.T) {
	m, _ := startKeys(t, filterDB())
	m = press(t, m, "/", "u", "s", "e", "r", "enter")
	lines := strings.Split(screen(m), "\n")
	var rows []string
	for _, l := range lines {
		if strings.Contains(l, "hash") || strings.Contains(l, "string") {
			rows = append(rows, l)
		}
	}
	if len(rows) < 2 || !strings.Contains(rows[0], " user ") || !strings.Contains(rows[0], "7200 (2h)") {
		t.Errorf("rows = %q", rows)
	}
	if n := strings.Count(strings.Join(rows, "\n"), " user "); n != 1 {
		t.Errorf("pinned key listed %d times", n)
	}
}

func TestCONN6_DbSwitchKeepsTheFilterAndRescansInTheNewDatabase(t *testing.T) {
	d := filterDB()
	m, f := startKeys(t, d)
	selectOK(f)
	m = press(t, m, "/", "o", "r", "d", "enter")
	d.Names = []string{"order:9", "zzz"}
	n := len(f.Records())
	m = press(t, m, ":", "d", "b", " ", "2", "enter")
	var scanned string
	for _, c := range cmdsAfter(f, n) {
		if strings.HasPrefix(c, "SCAN ") {
			scanned = c
		}
	}
	if scanned != "SCAN 0 MATCH *ord* COUNT 200" {
		t.Errorf("rescan = %q", scanned)
	}
	if b := topBorder(m); !strings.HasPrefix(b, "╭─ KEYS  db2 › ord") {
		t.Errorf("border = %q", b)
	}
	if out := screen(m); rowWith(out, "order:9") == "" || rowWith(out, "zzz") != "" {
		t.Errorf("new db not filtered:\n%s", out)
	}
}

func TestGolden_ActiveFilter80x24(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m, _ := startKeys(t, filterDB())
	m = press(t, m, "/", "u", "s", "e", "r", "enter")
	testkit.Golden(t, "testdata/filter_80x24.golden", screen(m)+"\n")
}

func resizeTo(t *testing.T, m tea.Model, w, h int) tea.Model {
	t.Helper()
	m, _ = run(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	return m
}
