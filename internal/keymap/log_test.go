package keymap_test

import (
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/keymap"
)

// The log has its own table: its footer is generated from it (HELP-2) and L
// is a global row, so help lists it in every view.
func TestCMD2_LogHasItsOwnTableAndLIsGlobal(t *testing.T) {
	for _, v := range []keymap.View{keymap.KeysList, keymap.ValuePane} {
		if a, ok := keymap.Match(v, keymap.Ctx{}, "L"); !ok || a != keymap.ShowLog {
			t.Errorf("L in %v = %v, %v", v, a, ok)
		}
		if !strings.Contains(strings.Join(keysOf(keymap.For(v, keymap.Ctx{})), " "), "L") {
			t.Errorf("help of %v does not list L", v)
		}
	}
	for key, want := range map[string]keymap.Action{
		"j": keymap.MoveDown, "down": keymap.MoveDown, "k": keymap.MoveUp, "up": keymap.MoveUp,
		"g": keymap.Top, "G": keymap.Bottom, "a": keymap.ToggleAuto, "y": keymap.Copy,
		"esc": keymap.CloseLog, "L": keymap.CloseLog,
	} {
		if got, ok := keymap.Match(keymap.Log, keymap.Ctx{}, key); !ok || got != want {
			t.Errorf("log %q = %v, %v; want %v", key, got, ok, want)
		}
	}
	for _, key := range []string{"/", ":", "?", "enter", "x"} {
		if _, ok := keymap.Match(keymap.Log, keymap.Ctx{}, key); ok {
			t.Errorf("%q must do nothing in the log", key)
		}
	}
}

func TestCMD3_LogFooterIsGeneratedAndFollowsTheHideState(t *testing.T) {
	if got, want := keymap.FooterLine(keymap.Log, keymap.Ctx{}), "a hide auto   y copy command   Esc close"; got != want {
		t.Errorf("footer = %q, want %q", got, want)
	}
	if got, want := keymap.FooterLine(keymap.Log, keymap.Ctx{HideAuto: true}), "a show auto   y copy command   Esc close"; got != want {
		t.Errorf("footer = %q, want %q", got, want)
	}
	if a, ok := keymap.Match(keymap.Log, keymap.Ctx{HideAuto: true}, "a"); !ok || a != keymap.ToggleAuto {
		t.Errorf("a must route while auto is hidden: %v %v", a, ok)
	}
	for _, c := range []keymap.Ctx{{}, {HideAuto: true}} {
		for _, r := range keymap.For(keymap.Log, c) {
			if r.Key == "" || r.Label == "" || r.Redis == "" {
				t.Errorf("incomplete row %+v", r.Binding)
			}
		}
	}
}
