package app_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/testkit"
	"github.com/VictorArsjad/tardis/internal/theme"
)

func navDB() *db {
	return &db{
		Names: []string{"alpha", "user:1042", "user:1043", "zeta"},
		Hashes: map[string][]testkit.Field{
			"user:1042": {{Name: "name", Value: "ann"}},
			"user:1043": {{Name: "name", Value: "bob"}},
		},
		TTLs: map[string]int64{"user:1042": 7200},
	}
}

// startAt is startKeys on a w x h terminal.
func startAt(t *testing.T, d *db, w, h int) tea.Model {
	t.Helper()
	m, _ := startKeys(t, d)
	return resizeTo(t, m, w, h)
}

func borders(m tea.Model) (top, bottom string) {
	lines := strings.Split(screen(m), "\n")
	for _, l := range lines {
		if strings.HasPrefix(l, "╭") && top == "" {
			top = l
		}
		if strings.HasPrefix(l, "╰") {
			bottom = l
		}
	}
	return top, bottom
}

// bodyRow is the raw (styled) screen line inside the frame that holds s, not
// the border title.
func bodyRow(m tea.Model, s string) string {
	for _, l := range strings.Split(rawScreen(m), "\n") {
		if p := ansi.Strip(l); strings.HasPrefix(p, "│") && strings.Contains(p, s) {
			return l
		}
	}
	return ""
}

var faintOn = regexp.MustCompile(`\x1b\[(?:[0-9;]*;)?2(?:;[0-9;]*)?m`)

// ---- AC-19: narrow and wide layouts ----------------------------------------

func TestAC19_NarrowEnterReplacesTheListWithTheValuePaneAndEscComesBack(t *testing.T) {
	m, f := startKeys(t, navDB())
	m = press(t, m, "j") // user:1042
	n := len(f.Records())
	m = press(t, m, "enter")
	if got := strings.Join(cmdsAfter(f, n), " | "); got != "TYPE user:1042 | TTL user:1042 | HLEN user:1042 | HSCAN user:1042 0 COUNT 1000" {
		t.Errorf("Enter on a list sent %s: the row may be stale, so TYPE and TTL are read again", got)
	}
	n = len(f.Records())
	out := screen(m)
	if strings.Contains(out, "KEY ") || strings.Contains(out, "alpha") {
		t.Errorf("the keys list is still showing:\n%s", out)
	}
	for _, want := range []string{"hash", "7200 (2h)", "name   ann"} {
		if !strings.Contains(out, want) {
			t.Errorf("value pane lacks %q:\n%s", want, out)
		}
	}
	if top, _ := borders(m); !strings.HasPrefix(top, "╭─ user:1042  hash  HLEN 1  TTL 7200 (2h)  fmt text ") {
		t.Errorf("value title = %q", top)
	}
	m = press(t, m, "esc")
	if !strings.Contains(bodyRow(m, "user:1042"), "\x1b[7m") && !reverseOn.MatchString(bodyRow(m, "user:1042")) {
		t.Errorf("the selection was not kept: %q", bodyRow(m, "user:1042"))
	}
	if rowWith(screen(m), "alpha") == "" {
		t.Errorf("list not back:\n%s", screen(m))
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("Esc sent %v", got)
	}
}

func TestAC19_WideShowsBothPanesFromColumn100(t *testing.T) {
	for _, tc := range []struct {
		w     int
		split bool
	}{{99, false}, {100, true}, {120, true}} {
		m := startAt(t, navDB(), tc.w, 30)
		top, bottom := borders(m)
		if got := strings.Contains(top, "┬") && strings.Contains(bottom, "┴"); got != tc.split {
			t.Errorf("width %d: split = %v, want %v\n%s\n%s", tc.w, got, tc.split, top, bottom)
		}
		for _, l := range strings.Split(screen(m), "\n") {
			if w := visibleWidth(l); w > tc.w {
				t.Errorf("width %d: line is %d cells: %q", tc.w, w, l)
			}
		}
	}
}

func TestAC19_WideEnterOpensInTheRightPaneAndEscMovesFocusBack(t *testing.T) {
	m, f := startKeys(t, navDB())
	m = resizeTo(t, m, 120, 30)
	m = press(t, m, "j")
	m = press(t, m, "enter")
	n := len(f.Records())
	out := screen(m)
	if rowWith(out, "alpha") == "" {
		t.Errorf("the list must stay on screen:\n%s", out)
	}
	if top, _ := borders(m); !strings.Contains(top, "┬─ user:1042  hash  HLEN 1") || !strings.Contains(top, "KEYS  db0") {
		t.Errorf("border = %q", top)
	}
	if row := bodyRow(m, "user:1042"); !reverseOn.MatchString(row) || !faintOn.MatchString(row) {
		t.Errorf("the unfocused list's selection must be dim: %q", row)
	}
	// Focus is in the value pane: j does not move the list.
	m = press(t, m, "j")
	if row := bodyRow(m, "user:1042"); !reverseOn.MatchString(row) {
		t.Errorf("j moved the list while the value pane has focus: %q", row)
	}
	m = press(t, m, "esc")
	if top, _ := borders(m); strings.Contains(top, "user:1042") {
		t.Errorf("value title still shown after Esc: %q", top)
	}
	if row := bodyRow(m, "user:1042"); !reverseOn.MatchString(row) || faintOn.MatchString(row) {
		t.Errorf("the focused list's selection must be bright: %q", row)
	}
	m = press(t, m, "j")
	if !reverseOn.MatchString(bodyRow(m, "user:1043")) {
		t.Errorf("j should move the list again")
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("navigation sent %v", got)
	}
}

func TestAC19_WideWithNothingOpenShowsAnEmptyRightPane(t *testing.T) {
	m := startAt(t, navDB(), 120, 30)
	out := screen(m)
	if !strings.Contains(out, "Enter opens the selected key") {
		t.Errorf("right pane:\n%s", out)
	}
}

func TestAC19_EnterOnAnEmptyListOrAnUnsupportedKeyOpensNothing(t *testing.T) {
	m, _ := startKeys(t, &db{})
	m = press(t, m, "enter")
	if rowWith(screen(m), "(no keys)") == "" {
		t.Errorf("empty list left:\n%s", screen(m))
	}
	m, _ = startKeys(t, &db{Names: []string{"mod"}, Types: map[string]string{"mod": "ReJSON-RL"}})
	m = press(t, m, "enter")
	if rowWith(screen(m), "mod") == "" || !strings.Contains(screen(m), "unsupported type") {
		t.Errorf("an unsupported key must not open:\n%s", screen(m))
	}
}

func TestAC19_DbSwitchLeavesTheValuePane(t *testing.T) {
	m, f := startKeys(t, navDB())
	selectOK(f)
	m = press(t, m, "enter")
	if top, _ := borders(m); !strings.HasPrefix(top, "╭─ alpha  string") {
		t.Fatal("value pane did not open")
	}
	m = press(t, m, ":", "d", "b", " ", "1", "enter")
	if rowWith(screen(m), "alpha") == "" {
		t.Errorf("after :db the list should show:\n%s", screen(m))
	}
}

// ---- HELP-4: breadcrumb ------------------------------------------------------

func TestHELP4_KeysTitleIsKEYSWithTheDatabaseAndTheFilter(t *testing.T) {
	m := startAt(t, navDB(), 80, 24)
	if top, _ := borders(m); !strings.HasPrefix(top, "╭─ KEYS  db0 ─") {
		t.Errorf("border = %q", top)
	}
	m = press(t, m, "/", "u", "s", "e", "r", ":", "*", "enter")
	if top, _ := borders(m); !strings.HasPrefix(top, "╭─ KEYS  db0 › user:* ") {
		t.Errorf("border = %q", top)
	}
}

func TestHELP4_NarrowValuePaneShowsOnlyItsOwnTitleAndTheFlash(t *testing.T) {
	m := startAt(t, navDB(), 80, 24)
	m = press(t, m, "j", "enter")
	top, _ := borders(m)
	if strings.Contains(top, "KEYS") || strings.Contains(top, "┬") {
		t.Errorf("border = %q", top)
	}
	m = press(t, m, "esc", "j", "j", "j", "enter") // zeta is a string: opens
	if top, _ := borders(m); !strings.HasPrefix(top, "╭─ zeta  string  STRLEN 0") {
		t.Errorf("border = %q", top)
	}
}

func TestHELP4_ScanningAndFlashStayInTheBorderAndTheFlashIsCutFirstWhenNarrow(t *testing.T) {
	m, _ := startKeys(t, navDB())
	m = resizeTo(t, m, 40, 24)
	m = press(t, m, ":", "d", "b", " ", "x", "enter") // a flash: "x" is not a database number
	top, _ := borders(m)
	if !strings.HasPrefix(top, "╭─ KEYS  db0 ") {
		t.Errorf("the title is cut before the flash: %q", top)
	}
	if visibleWidth(top) != 40 {
		t.Errorf("border width %d", visibleWidth(top))
	}
}

func TestHELP4_WideFlashShowsAtTheEndOfTheRightPaneTitle(t *testing.T) {
	m := startAt(t, navDB(), 120, 30)
	m = press(t, m, "j", "enter", "esc", ":", "d", "b", " ", "x", "enter")
	top, _ := borders(m)
	i, j := strings.Index(top, "┬"), strings.Index(top, "not a database")
	if i < 0 || j < i {
		t.Errorf("flash should be in the right pane: %q", top)
	}
}

// ---- Esc priority ---------------------------------------------------------------

func TestAC19_EscPriority(t *testing.T) {
	t.Run("help first", func(t *testing.T) {
		m := startAt(t, navDB(), 80, 24)
		m = press(t, m, "j", "enter", "?")
		m = press(t, m, "esc")
		if strings.Contains(screen(m), "Help") {
			t.Error("help still open")
		}
		if rowWith(screen(m), "alpha") != "" {
			t.Error("Esc also went back: the value pane should still be open")
		}
	})
	t.Run("prompt before back", func(t *testing.T) {
		m := startAt(t, navDB(), 80, 24)
		m = press(t, m, "j", "enter", ":", "x")
		m = press(t, m, "esc")
		if hint, _ := bars(m); strings.Contains(hint, "█") {
			t.Error("prompt still open")
		}
		if rowWith(screen(m), "alpha") != "" {
			t.Error("Esc also went back")
		}
	})
	t.Run("back before the filter", func(t *testing.T) {
		m := startAt(t, navDB(), 80, 24)
		m = press(t, m, "/", "u", "s", "e", "r", "enter", "enter")
		m = press(t, m, "esc")
		top, _ := borders(m)
		if !strings.Contains(top, "› user") {
			t.Errorf("the first Esc must only go back, border = %q", top)
		}
		m = press(t, m, "esc")
		if top, _ := borders(m); strings.Contains(top, "›") {
			t.Errorf("the second Esc must clear the filter: %q", top)
		}
	})
	t.Run("then nothing", func(t *testing.T) {
		m, f := startKeys(t, navDB())
		n := len(f.Records())
		before := screen(m)
		m = press(t, m, "esc")
		if screen(m) != before || len(cmdsAfter(f, n)) != 0 {
			t.Error("Esc at the root must do nothing")
		}
	})
}

// ---- HELP-1..3, AC-18 -------------------------------------------------------------

// hasLinePrefix reports whether a line of out starts with prefix: the list's
// column header at the frame's left edge, which is not the help box's own.
func hasLinePrefix(out, prefix string) bool {
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, prefix) {
			return true
		}
	}
	return false
}

func TestHELP1_QuestionMarkOpensAModalOverTheDimmedViewAndEscClosesIt(t *testing.T) {
	m, f := startKeys(t, navDB())
	m = press(t, m, "j")
	n := len(f.Records())
	m = press(t, m, "?")
	out := screen(m)
	for _, want := range []string{"Help: keys list", "REDIS COMMAND", "SCAN 0 MATCH <pattern> COUNT 200"} {
		if !strings.Contains(out, want) {
			t.Errorf("help lacks %q:\n%s", want, out)
		}
	}
	// The table is longer than the box at 24 rows (ticket 17 added the `a` row):
	// the last rows come into view by scrolling.
	if s := screen(press(t, m, "j", "j", "j", "j", "j", "j")); !strings.Contains(s, "SELECT n") {
		t.Errorf("help lacks %q after scrolling:\n%s", "SELECT n", s)
	}
	if rowWith(out, "│ alph") == "" || rowWith(out, "│ zeta") == "" || !hasLinePrefix(out, "│ KEY ") || !strings.Contains(out, "╭─ KEYS  db0") {
		t.Errorf("the view must stay visible around the box:\n%s", out)
	}
	m = press(t, m, "esc")
	if strings.Contains(screen(m), "Help") || !reverseOn.MatchString(bodyRow(m, "user:1042")) {
		t.Errorf("Esc: modal still open or selection lost:\n%s", screen(m))
	}
	m = press(t, m, "?", "?")
	if strings.Contains(screen(m), "Help") {
		t.Error("? should close the modal")
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("help sent %v", got)
	}
}

func TestHELP1_ModalShowsTheValueViewsKeysInTheValueView(t *testing.T) {
	m := startAt(t, navDB(), 80, 24)
	m = press(t, m, "enter", "?")
	out := screen(m)
	if !strings.Contains(out, "Help: value") || strings.Contains(out, "filter keys") {
		t.Errorf("help:\n%s", out)
	}
}

func TestHELP1_ModalTakesEveryKeyExceptCtrlC(t *testing.T) {
	m, f := startKeys(t, navDB())
	n := len(f.Records())
	m = press(t, m, "?", ":", "/", "j", "enter", "m", "G")
	if hint, _ := bars(m); strings.Contains(hint, "█") {
		t.Errorf("a prompt opened under the modal: %q", hint)
	}
	if !strings.Contains(screen(m), "Help") {
		t.Error("an ordinary key closed the modal")
	}
	m = press(t, m, "esc")
	if !reverseOn.MatchString(bodyRow(m, "alph")) {
		t.Errorf("a key reached the list through the modal: %q", bodyRow(m, "alph"))
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
	m = press(t, m, "?")
	if _, quit := run(t, m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); !quit {
		t.Error("ctrl-c must still quit")
	}
}

func TestHELP1_QuestionMarkTypesWhileAPromptIsOpen(t *testing.T) {
	m := startAt(t, navDB(), 80, 24)
	m = press(t, m, ":", "?")
	if hint, _ := bars(m); hint != " :?█" || strings.Contains(screen(m), "Help") {
		t.Errorf("hint = %q", hint)
	}
	m = press(t, m, "esc", "/", "?")
	if hint, _ := bars(m); hint != " /?█" || strings.Contains(screen(m), "Help") {
		t.Errorf("hint = %q", hint)
	}
}

func TestHELP1_JAndKScrollALongList(t *testing.T) {
	m := startAt(t, navDB(), 80, 12)
	m = press(t, m, "?")
	if strings.Contains(screen(m), "ctrl-c") {
		t.Fatalf("the list should not fit at 12 rows:\n%s", screen(m))
	}
	// Enough presses to scroll past every line of the box, whatever the table grows to.
	scrolls := len(keymap.For(keymap.KeysList, keymap.Ctx{})) + 2
	m = press(t, m, strings.Split(strings.Repeat("j", scrolls), "")...)
	if !strings.Contains(screen(m), "ctrl-c") {
		t.Errorf("j did not scroll to the end:\n%s", screen(m))
	}
	m = press(t, m, strings.Split(strings.Repeat("k", scrolls), "")...)
	if strings.Contains(screen(m), "ctrl-c") || !strings.Contains(screen(m), "move selection") {
		t.Errorf("k did not scroll back:\n%s", screen(m))
	}
}

func TestHELP1_OnATinyTerminalTheModalFillsTheScreen(t *testing.T) {
	m := startAt(t, navDB(), 40, 10)
	m = press(t, m, "?")
	lines := strings.Split(screen(m), "\n")
	if len(lines) != 10 || !strings.HasPrefix(lines[0], "┌") || !strings.HasPrefix(lines[len(lines)-1], "└") {
		t.Errorf("not full screen:\n%s", screen(m))
	}
}

func TestHEAD2_HeaderRefreshPausesWhileHelpIsOpen(t *testing.T) {
	m, f, c := startKeysClock(t, navDB())
	m = press(t, m, "?")
	n := len(f.Records())
	m = c.fire(t, m, 5*time.Second)
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("refresh while help is open: %v", got)
	}
	m = press(t, m, "esc")
	_ = c.fire(t, m, 5*time.Second)
	got := cmdsAfter(f, n)
	if len(got) != 2 || got[0] != "INFO" || got[1] != "DBSIZE" {
		t.Errorf("after help closes the refresh must resume: %v", got)
	}
}

// hintKeys are the keys on the hint bar: the first word of each pair.
func hintKeys(m tea.Model) []string {
	hint, _ := bars(m)
	var out []string
	for _, p := range strings.Split(strings.TrimSpace(hint), "  ") {
		out = append(out, strings.Fields(p)[0])
	}
	return out
}

func TestAC18_HelpListsEveryKeyOnTheHintBarWithItsRedisCommand(t *testing.T) {
	for name, setup := range map[string]func(tea.Model) tea.Model{
		"keys list":         func(m tea.Model) tea.Model { return m },
		"keys list, filter": func(m tea.Model) tea.Model { return press(t, m, "/", "u", "s", "e", "r", "enter") },
		"value pane":        func(m tea.Model) tea.Model { return press(t, m, "j", "enter") },
	} {
		t.Run(name, func(t *testing.T) {
			m := setup(startAt(t, navDB(), 100, 30))
			keys := hintKeys(m)
			if len(keys) < 3 {
				t.Fatalf("hint keys = %v", keys)
			}
			out := screen(press(t, m, "?"))
			for _, k := range keys {
				row := regexp.MustCompile(`│ ` + regexp.QuoteMeta(k) + ` +\S.*\S +│`)
				if !row.MatchString(out) {
					t.Errorf("hint key %q has no row in the help:\n%s", k, out)
				}
			}
			if !strings.Contains(out, "none") && !strings.Contains(out, "SCAN") {
				t.Errorf("no Redis commands in the help:\n%s", out)
			}
		})
	}
}

func TestHELP3_HintBarShowsOnlyKeysValidInTheView(t *testing.T) {
	m := startAt(t, navDB(), 100, 30)
	if hint, _ := bars(m); strings.Contains(hint, "Esc") || !strings.Contains(hint, "Enter open") || !strings.Contains(hint, "? help") {
		t.Errorf("keys list hint = %q", hint)
	}
	m = press(t, m, "/", "u", "enter")
	if hint, _ := bars(m); !strings.Contains(hint, "Esc clear filter") {
		t.Errorf("with a filter: %q", hint)
	}
	m = press(t, m, "enter")
	hint, _ := bars(m)
	if !strings.Contains(hint, "Esc back") || strings.Contains(hint, "/ filter") || strings.Contains(hint, "Enter open") {
		t.Errorf("value pane hint = %q", hint)
	}
}

func TestHELP2_HintBarIsCutToTheWidth(t *testing.T) {
	m := startAt(t, navDB(), 30, 24)
	if hint, _ := bars(m); visibleWidth(hint) > 30 {
		t.Errorf("hint is %d cells", visibleWidth(hint))
	}
}

// ---- Golden screens -------------------------------------------------------------------

func TestGolden_Navigation(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		sz := sizeName(size)
		t.Run(sz, func(t *testing.T) {
			m := startAt(t, navDB(), size[0], size[1])
			m = press(t, m, "j")
			testkit.Golden(t, "testdata/nav_list_"+sz+".golden", screen(m)+"\n")
			m = press(t, m, "?")
			testkit.Golden(t, "testdata/nav_help_"+sz+".golden", screen(m)+"\n")
			m = press(t, m, "esc", "enter")
			testkit.Golden(t, "testdata/nav_value_"+sz+".golden", screen(m)+"\n")
		})
	}
}

func sizeName(s [2]int) string {
	return fmt.Sprintf("%dx%d", s[0], s[1])
}

// ---- review round: layout and routing details --------------------------------

func longKeyDB() *db {
	long := "session:" + strings.Repeat("abcdefghij", 7)
	return &db{Names: []string{long, "user:1042"}}
}

func TestAC19_OddAndBoundaryWidthsFitWithALongKey(t *testing.T) {
	for _, w := range []int{99, 100, 101, 121} {
		m := startAt(t, longKeyDB(), w, 30)
		for step, view := range []func(tea.Model) tea.Model{
			func(m tea.Model) tea.Model { return m },
			func(m tea.Model) tea.Model { return press(t, m, "enter") },
		} {
			m = view(m)
			lines := strings.Split(screen(m), "\n")
			if len(lines) != 30 {
				t.Errorf("width %d step %d: %d lines", w, step, len(lines))
			}
			for i, l := range lines {
				if got := visibleWidth(l); i >= 3 && i < 28 && got != w {
					t.Errorf("width %d step %d: line %d is %d cells: %q", w, step, i, got, l)
				}
			}
			top, bottom := borders(m)
			if (strings.Contains(top, "┬") != (w >= 100)) || (strings.Contains(bottom, "┴") != (w >= 100)) {
				t.Errorf("width %d: tee mismatch:\n%s\n%s", w, top, bottom)
			}
		}
	}
}

func TestAC19_ResizeAcrossTheBoundaryWithTheValuePaneOpenKeepsFocusAndStack(t *testing.T) {
	m := startAt(t, navDB(), 120, 30)
	m = press(t, m, "j", "enter")
	m = resizeTo(t, m, 99, 30) // narrow: the value pane alone
	if out := screen(m); rowWith(out, "alpha") != "" || !strings.Contains(out, "name   ann") {
		t.Errorf("narrow after resize:\n%s", out)
	}
	if hint, _ := bars(m); !strings.Contains(hint, "Esc back") {
		t.Errorf("hint = %q", hint)
	}
	m = resizeTo(t, m, 100, 30) // wide again: both panes, focus still on the value
	if out := screen(m); rowWith(out, "alpha") == "" || !strings.Contains(out, "name   ann") {
		t.Errorf("wide after resize:\n%s", out)
	}
	if row := bodyRow(m, "user:1042"); !faintOn.MatchString(row) {
		t.Errorf("the list must be dim while the value has the focus: %q", row)
	}
	m = press(t, m, "j") // swallowed by the value pane
	if row := bodyRow(m, "user:1042"); !reverseOn.MatchString(row) {
		t.Errorf("j moved the list: %q", row)
	}
	m = press(t, m, "esc")
	if top, _ := borders(m); strings.Contains(top, "user:1042  (") {
		t.Errorf("Esc should have popped the value pane: %q", top)
	}
}

func TestHELP5_FlashKeepsRoomInTheWideBorderWhenTheKeyNameIsLong(t *testing.T) {
	for _, w := range []int{100, 101} {
		m := startAt(t, longKeyDB(), w, 30)
		m = press(t, m, "enter", ":", "d", "b", " ", "x", "enter")
		top, _ := borders(m)
		if !strings.Contains(top, "┬─ session:") || !strings.Contains(top, "✗ ") {
			t.Errorf("width %d: key title and flash must both show: %q", w, top)
		}
		if visibleWidth(top) != w {
			t.Errorf("width %d: border is %d cells", w, visibleWidth(top))
		}
	}
}

func TestHELP2_HintBarDropsWholeEntriesWhenNarrow(t *testing.T) {
	full, _ := bars(startAt(t, navDB(), 120, 30))
	entries := strings.Split(strings.TrimSpace(full), "  ")
	m := startAt(t, navDB(), 30, 24)
	hint, _ := bars(m)
	if visibleWidth(hint) > 30 || !strings.Contains(hint, "? help") {
		t.Errorf("hint = %q", hint)
	}
	for _, e := range strings.Split(strings.TrimSpace(hint), "  ") {
		ok := false
		for _, f := range entries {
			ok = ok || e == f
		}
		if !ok {
			t.Errorf("%q is not a whole hint entry (%q)", e, entries)
		}
	}
}

func TestHELP1_ViewIsDimmedUnlessOptionsSayNoColor(t *testing.T) {
	for _, noColor := range []bool{false, true} {
		f := executor.NewFake(t)
		installDB(f, navDB())
		var m tea.Model = app.New(f, app.Options{Addr: "127.0.0.1:6379", Clock: noTick, Theme: theme.Theme{NoColor: noColor}})
		m, _ = run(t, m, m.Init()())
		m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
		m = press(t, m, "?")
		if got := faintOn.MatchString(bodyRow(m, "alph")); got == noColor {
			t.Errorf("NoColor=%v: dimmed = %v", noColor, got)
		}
	}
}
