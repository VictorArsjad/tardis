package app_test

import (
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
	keymap.Open: func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) {
		if !strings.Contains(screen(after), "TYPE  string") {
			t.Errorf("the value pane did not open:\n%s", screen(after))
		}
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
	keymap.Help: func(t *testing.T, _, after tea.Model, _ *executor.Fake, _ int) {
		if !strings.Contains(screen(after), "Help: ") {
			t.Errorf("help did not open:\n%s", screen(after))
		}
	},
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
	m, f := startKeys(t, &db{Names: numbered(1200)})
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

func TestHELP2_EveryRowRoutesAndEveryRoutedKeyHasARow(t *testing.T) {
	for _, v := range []keymap.View{keymap.KeysList, keymap.ValuePane} {
		for _, filtered := range []bool{false, true} {
			ctx := keymap.Ctx{Filter: filtered}
			for _, b := range keymap.Routes(v, ctx) {
				if b.HardWired {
					continue // ctrl-c: TestHELP2_CtrlCIsHardWiredAndQuitsEverywhere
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
}

func TestHELP2_AKeyWithoutARowDoesNothing(t *testing.T) {
	for _, v := range []keymap.View{keymap.KeysList, keymap.ValuePane} {
		for _, k := range []string{"x", "w", "z", "d", "e", "t", "a", "p", "r", "y", "f", "q", "L"} {
			if _, ok := keymap.Match(v, keymap.Ctx{}, k); ok {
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
