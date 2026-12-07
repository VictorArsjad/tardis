package keymap_test

import (
	"testing"

	"github.com/VictorArsjad/tardis/internal/keymap"
)

// The raw command pane has its own table: its footer is generated from it
// (HELP-2) and every row routes.
func TestRAW1_RawPaneHasItsOwnTable(t *testing.T) {
	for key, want := range map[string]keymap.Action{
		"j": keymap.MoveDown, "down": keymap.MoveDown, "k": keymap.MoveUp, "up": keymap.MoveUp,
		"g": keymap.Top, "G": keymap.Bottom, "pgdown": keymap.PageDown, "pgup": keymap.PageUp,
		":": keymap.Command, "esc": keymap.CloseRaw,
	} {
		if got, ok := keymap.Match(keymap.RawPane, keymap.Ctx{}, key); !ok || got != want {
			t.Errorf("raw pane %q = %v, %v; want %v", key, got, ok, want)
		}
	}
	for _, key := range []string{"/", "?", "L", "enter", "x"} {
		if _, ok := keymap.Match(keymap.RawPane, keymap.Ctx{}, key); ok {
			t.Errorf("%q must do nothing in the raw pane", key)
		}
	}
	if got, want := keymap.FooterLine(keymap.RawPane, keymap.Ctx{}), "j/k scroll   : command   Esc close"; got != want {
		t.Errorf("footer = %q, want %q", got, want)
	}
	for _, r := range keymap.For(keymap.RawPane, keymap.Ctx{}) {
		if r.Key == "" || r.Label == "" || r.Redis == "" {
			t.Errorf("incomplete row %+v", r.Binding)
		}
	}
}
