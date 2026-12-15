package app_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/keymap"
)

// ctrl-c is the one hard-wired key: the root model quits on it before the
// keymap, in every state, so a bad table can never trap the user.
func TestHELP2_CtrlCIsHardWiredAndQuitsEverywhere(t *testing.T) {
	for name, setup := range map[string]func(tea.Model) tea.Model{
		"list":   func(m tea.Model) tea.Model { return m },
		"prompt": func(m tea.Model) tea.Model { return press(t, m, ":", "x") },
		"filter": func(m tea.Model) tea.Model { return press(t, m, "/", "x") },
		"help":   func(m tea.Model) tea.Model { return press(t, m, "?") },
		"value":  func(m tea.Model) tea.Model { return press(t, m, "enter") },
	} {
		t.Run(name, func(t *testing.T) {
			m := setup(startAt(t, &db{Names: numbered(1200)}, 80, 24))
			if _, quit := run(t, m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); !quit {
				t.Error("ctrl-c did not quit")
			}
		})
	}
	hard := 0
	for _, v := range []keymap.View{keymap.KeysList, keymap.ValuePane} {
		for _, b := range keymap.Routes(v, keymap.Ctx{}) {
			if b.HardWired {
				hard++
				if len(b.Keys) != 1 || b.Keys[0] != "ctrl+c" {
					t.Errorf("only ctrl-c may be hard-wired: %+v", b)
				}
			}
		}
	}
	if hard == 0 {
		t.Error("the ctrl-c row is missing")
	}
}

// effects say what each action does, seen through the screen and the trace.
// The routing test below fails for a binding whose action has no entry here,
// so a row cannot exist without a working route.
var effects = map[keymap.Action]func(t *testing.T, before, after tea.Model, f *executor.Fake, n int){
	keymap.MoveDown: func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) { wantSelected(t, after, "key:00003") },
	keymap.MoveUp:   func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) { wantSelected(t, after, "key:00001") },
	keymap.Top:      func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) { wantSelected(t, after, "key:00000") },
	keymap.Bottom: func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) {
		for _, l := range strings.Split(rawScreen(after), "\n") {
			if reverseOn.MatchString(l) && (strings.Contains(l, "key:00002") || strings.Contains(l, "key:00000")) {
				t.Errorf("G did not move to the last row: %q", l)
			}
		}
	},
	// The key actions open a dialog or a prompt and send nothing yet (ticket 15).
	keymap.Delete: func(t *testing.T, _, after tea.Model, f *executor.Fake, n int) {
		wantDialog(t, after, "UNLINK key:00002 ?  [y/N]", f, n)
	},
	keymap.Persist: func(t *testing.T, _, after tea.Model, f *executor.Fake, n int) {
		wantDialog(t, after, "PERSIST key:00002 ?  [y/N]", f, n)
	},
	keymap.SetTTL: func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) {
		if !strings.Contains(screen(after), "TTL seconds for key:00002: █") {
			t.Errorf("t did not open the TTL prompt:\n%s", screen(after))
		}
	},
	keymap.Rename: func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) {
		if !strings.Contains(screen(after), "rename key:00002 to: █") {
			t.Errorf("r did not open the rename prompt:\n%s", screen(after))
		}
	},
	keymap.AddKey: func(t *testing.T, _, after tea.Model, f *executor.Fake, n int) {
		if !strings.Contains(screen(after), "new key name: █") || len(cmdsAfter(f, n)) != 0 {
			t.Errorf("a did not open the key name prompt:\n%s", screen(after))
		}
	},
	keymap.CopyKey: func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) {
		// The flash slot may still hold the filter's "does not exist" note, and
		// "copied" waits behind it; TestEDIT8 reads the clipboard itself.
		if s := screen(after); !strings.Contains(s, "copied") && !strings.Contains(s, "does not exist (EXISTS") {
			t.Errorf("y did not copy:\n%s", screen(after))
		}
	},
	keymap.Open: func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) {
		if top, _ := borders(after); !strings.HasPrefix(top, "╭─ key:00002  string  STRLEN ") {
			t.Errorf("the value pane did not open:\n%s", screen(after))
		}
	},
	keymap.ScrollDown: func(t *testing.T, before, after tea.Model, f *executor.Fake, n int) {
		if !strings.Contains(screen(before), "line 000") || strings.Contains(screen(after), "line 000") || !strings.Contains(screen(after), "line 001") {
			t.Errorf("j did not scroll the value by one line:\n%s", screen(after))
		}
		noCommands(t, f, n)
	},
	keymap.ScrollUp: func(t *testing.T, _, after tea.Model, f *executor.Fake, n int) {
		noCommands(t, f, n) // at the top already: k leaves the value where it is
		if !strings.Contains(screen(after), "line 000") {
			t.Errorf("k lost the top of the value:\n%s", screen(after))
		}
	},
	keymap.ScrollTop: func(t *testing.T, _, after tea.Model, f *executor.Fake, n int) {
		if !strings.Contains(screen(after), "line 000") {
			t.Errorf("g did not show the top:\n%s", screen(after))
		}
		noCommands(t, f, n)
	},
	keymap.ScrollBottom: func(t *testing.T, _, after tea.Model, f *executor.Fake, n int) {
		if !strings.Contains(screen(after), "line 099") {
			t.Errorf("G did not show the end:\n%s", screen(after))
		}
		noCommands(t, f, n)
	},
	keymap.CycleFormat: func(t *testing.T, _, after tea.Model, f *executor.Fake, n int) {
		// text -> json (not valid JSON: still the text) -> hex. An older flash may
		// be on show, so the format is read off the body rather than the title.
		if !strings.Contains(screen(after), "line 000") {
			t.Errorf("f on text valid as no JSON must keep the text:\n%s", screen(after))
		}
		if hex := press(t, after, "f"); !strings.Contains(screen(hex), "000000  6c 69 6e 65 20 30 30 30") {
			t.Errorf("a second f did not reach hex:\n%s", screen(hex))
		}
		noCommands(t, f, n)
	},
	keymap.ValueMore: func(t *testing.T, _, after tea.Model, f *executor.Fake, n int) {
		if !strings.Contains(screen(after), "line 000") { // the value is small: nothing more to load
			t.Errorf("m on a small value changed the screen:\n%s", screen(after))
		}
		noCommands(t, f, n)
	},
	keymap.Filter: func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) {
		if hint, _ := bars(after); !strings.HasPrefix(hint, " /") || !strings.HasSuffix(hint, "█") {
			t.Errorf("the filter prompt did not open: %q", hint)
		}
	},
	keymap.ClearFilter: func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) {
		if top, _ := borders(after); strings.Contains(top, "›") {
			t.Errorf("the filter is still on: %q", top)
		}
	},
	keymap.LoadMore: func(t *testing.T, _, _ tea.Model, f *executor.Fake, n int) {
		if got := scans(f)[scanCount(f, n):]; len(got) != 1 || strings.HasPrefix(got[0], "SCAN 0 ") {
			t.Errorf("m should continue the SCAN from the cursor: %v", got)
		}
	},
	keymap.Refresh: func(t *testing.T, _, _ tea.Model, f *executor.Fake, n int) {
		if got := scans(f)[scanCount(f, n):]; len(got) != 1 || !strings.HasPrefix(got[0], "SCAN 0 ") {
			t.Errorf("ctrl-r should restart the SCAN: %v", got)
		}
	},
	keymap.Back: func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) {
		if !strings.Contains(screen(after), "KEY ") {
			t.Errorf("Esc did not go back to the keys list:\n%s", screen(after))
		}
	},
	keymap.Command: func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) {
		if hint, _ := bars(after); hint != " :█" {
			t.Errorf("the command prompt did not open: %q", hint)
		}
	},
	keymap.ShowLog: func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) {
		if !strings.Contains(screen(after), "Command log (session)") {
			t.Errorf("L did not open the log:\n%s", screen(after))
		}
	},
	keymap.Help: func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) {
		if !strings.Contains(screen(after), "Help: ") {
			t.Errorf("help did not open:\n%s", screen(after))
		}
	},
	keymap.ToggleMinimal: func(t *testing.T, _, after tea.Model, f *executor.Fake, n int) {
		if strings.Contains(screen(after), "╭") {
			t.Errorf("z did not go minimal:\n%s", screen(after))
		}
		if !strings.Contains(screen(after), "key:00002") {
			t.Errorf("z lost the selection or the open key:\n%s", screen(after))
		}
		noCommands(t, f, n)
	},
}

func noCommands(t *testing.T, f *executor.Fake, n int) {
	t.Helper()
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
}

// scanCount is how many SCANs were sent within the first n records.
func scanCount(f *executor.Fake, n int) int {
	c := 0
	for _, r := range f.Records()[:n] {
		if strings.HasPrefix(r.Display(), "SCAN ") {
			c++
		}
	}
	return c
}

// commandExamples type each `:` command; a command row needs an example here.
var commandExamples = map[string]struct {
	typed string
	check func(t *testing.T, m tea.Model, f *executor.Fake, quit bool)
}{
	"db <n>": {"db 1", func(t *testing.T, m tea.Model, f *executor.Fake, _ bool) {
		if top, _ := borders(m); !strings.Contains(top, "db1") {
			t.Errorf(":db 1 did not switch database: %q", top)
		}
	}},
	"q": {"q", func(t *testing.T, _ tea.Model, _ *executor.Fake, quit bool) {
		if !quit {
			t.Error(":q did not quit")
		}
	}},
}

func wantSelected(t *testing.T, m tea.Model, name string) {
	t.Helper()
	for _, l := range strings.Split(rawScreen(m), "\n") {
		if reverseOn.MatchString(l) {
			if !strings.Contains(l, name) {
				t.Errorf("selected row = %q, want %s", l, name)
			}
			return
		}
	}
	t.Errorf("no selected row for %s", name)
}

// setup puts the app in view v (with the filter 00 on when ctx asks) and
// the selection on the third key (key:00002), so moves can go both ways.
func routeSetup(t *testing.T, v keymap.View, filtered bool) (tea.Model, *executor.Fake) {
	t.Helper()
	d := &db{Names: numbered(1200), Values: map[string]string{"key:00002": hundredLines}}
	m, f := startKeys(t, d)
	selectOK(f)
	if filtered {
		m = press(t, m, "/", "0", "0", "enter")
	}
	m = press(t, m, "j", "j")
	if v == keymap.ValuePane {
		m = press(t, m, "enter")
	}
	return m, f
}

// logEffects are the log view's effects, by action: the same keys mean other
// things there than in the keys list (j/k, g/G), so they have their own table.
var logEffects = map[keymap.Action]func(t *testing.T, before, after tea.Model){
	keymap.MoveDown: func(t *testing.T, before, after tea.Model) { wantLogRow(t, after, logRowIndex(t, before)+1) },
	keymap.MoveUp:   func(t *testing.T, before, after tea.Model) { wantLogRow(t, after, logRowIndex(t, before)-1) },
	keymap.Top:      func(t *testing.T, _, after tea.Model) { wantLogRow(t, after, 0) },
	keymap.Bottom:   func(t *testing.T, _, after tea.Model) { wantLogRow(t, after, len(dataRows(t, after))-1) },
	keymap.ToggleAuto: func(t *testing.T, before, after tea.Model) {
		if strings.Contains(screen(before), "auto hidden") == strings.Contains(screen(after), "auto hidden") {
			t.Errorf("a did not toggle hiding auto commands:\n%s", screen(after))
		}
	},
	keymap.Copy: func(t *testing.T, _, after tea.Model) {
		if !strings.Contains(screen(after), "copied") {
			t.Errorf("y did not copy:\n%s", screen(after))
		}
	},
	keymap.CloseLog: func(t *testing.T, _, after tea.Model) {
		if strings.Contains(screen(after), "Command log") {
			t.Errorf("the log is still open:\n%s", screen(after))
		}
	},
}

// logRowIndex is the position of the selected row among the rows shown.
func logRowIndex(t *testing.T, m tea.Model) int {
	t.Helper()
	sel := selectedRow(t, m)
	for i, r := range dataRows(t, m) {
		if strings.Join(strings.Fields(r), " ") == sel {
			return i
		}
	}
	t.Fatalf("selected row %q is not among the rows:\n%s", sel, screen(m))
	return -1
}

func wantLogRow(t *testing.T, m tea.Model, want int) {
	t.Helper()
	if got := logRowIndex(t, m); got != want {
		t.Errorf("selected row %d, want %d:\n%s", got, want, screen(m))
	}
}

// logRouteSetup opens the log (auto commands hidden when hide) with the
// selection on the third newest of several user commands, so the keys can move
// it both ways.
func logRouteSetup(t *testing.T, hide bool) tea.Model {
	t.Helper()
	m, f := startLog(t, 120, 40)
	for i := 0; i < 5; i++ {
		userDo(f, executor.Reply{Value: "v"}, 0, "GET", fmt.Sprintf("k%d", i))
	}
	m = press(t, m, "L", "k", "k")
	if hide {
		m = press(t, m, "a")
	}
	return m
}

func TestHELP2_EveryRowRoutesAndEveryRoutedKeyHasARow(t *testing.T) {
	type routeCase struct {
		v      keymap.View
		filter bool // the keys list has a filter
		hide   bool // the log hides auto commands
	}
	cases := []routeCase{{keymap.KeysList, false, false}, {keymap.KeysList, true, false}, {keymap.ValuePane, false, false}, {keymap.ValuePane, true, false}, {keymap.Log, false, false}, {keymap.Log, false, true}}
	for _, c := range cases {
		v, filtered := c.v, c.filter
		for _, b := range keymap.Routes(v, keymap.Ctx{Filter: c.filter, HideAuto: c.hide}) {
			if b.HardWired {
				continue // ctrl-c: TestHELP2_CtrlCIsHardWiredAndQuitsEverywhere
			}
			if v == keymap.Log {
				effect, ok := logEffects[b.Action]
				if !ok {
					t.Errorf("log action %v (key %q) has no effect test", b.Action, b.Key)
					continue
				}
				for _, k := range b.Keys {
					m := logRouteSetup(t, c.hide)
					after := press(t, m, k)
					t.Run(fmt.Sprintf("log/hide=%v/%s", c.hide, k), func(t *testing.T) { effect(t, m, after) })
				}
				continue
			}
			if b.Command != "" {
				ex, ok := commandExamples[b.Command]
				if !ok {
					t.Errorf("command %q has no example in commandExamples", b.Command)
					continue
				}
				m, f := routeSetup(t, v, filtered)
				m, quit := run(t, m, tea.KeyPressMsg{Code: ':', Text: ":"})
				for _, k := range ex.typed {
					m, _ = run(t, m, tea.KeyPressMsg{Code: k, Text: string(k)})
				}
				m, q2 := run(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
				ex.check(t, m, f, quit || q2)
				continue
			}
			effect, ok := effects[b.Action]
			if !ok {
				t.Errorf("action %v (key %q) has no effect test", b.Action, b.Key)
				continue
			}
			for _, k := range b.Keys {
				m, f := routeSetup(t, v, filtered)
				n := len(f.Records())
				after := press(t, m, k)
				t.Run(v.String()+"/"+k, func(t *testing.T) {
					effect(t, m, after, f, n)
				})
			}
		}
	}
}

func TestHELP2_AKeyWithoutARowDoesNothing(t *testing.T) {
	for _, v := range []keymap.View{keymap.KeysList, keymap.ValuePane} {
		for _, k := range []string{"x", "w", "z", "d", "e", "t", "a", "p", "r", "y", "f", "q", "L"} {
			// The value pane of routeSetup holds a string: e is its edit key (ticket 16).
			if _, ok := keymap.Match(v, keymap.Ctx{ValueType: "string"}, k); ok {
				continue // a row exists: the test above covers it
			}
			m, f := routeSetup(t, v, false)
			before, n := screen(m), len(f.Records())
			m = press(t, m, k)
			if screen(m) != before || len(cmdsAfter(f, n)) != 0 {
				t.Errorf("view %v: key %q without a row changed something", v, k)
			}
		}
	}
}

// hundredLines is the value of key:00002 in the routing tests: long enough to
// scroll, and plain text.
var hundredLines = func() string {
	var b strings.Builder
	for i := range 100 {
		fmt.Fprintf(&b, "line %03d\n", i)
	}
	return strings.TrimSuffix(b.String(), "\n")
}()

// wantDialog checks that the confirm dialog shows line and nothing was sent.
func wantDialog(t *testing.T, m tea.Model, line string, f *executor.Fake, n int) {
	t.Helper()
	if !slices.Contains(dialogLines(m), line) {
		t.Errorf("no dialog with %q:\n%s", line, screen(m))
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("opening the dialog sent %v", got)
	}
}
