package keymap_test

import (
	"testing"

	"github.com/VictorArsjad/tardis/internal/keymap"
)

func TestRAW5_LargeReadDialogOpensOnYAndEnterAndCancelsOnNAndEsc(t *testing.T) {
	for key, want := range map[string]keymap.Action{"y": keymap.ConfirmYes, "enter": keymap.ConfirmYes, "n": keymap.ConfirmNo, "esc": keymap.ConfirmNo} {
		if a, ok := keymap.Match(keymap.LargeRead, keymap.Ctx{}, key); !ok || a != want {
			t.Errorf("%s: %v %v", key, a, ok)
		}
	}
	if _, ok := keymap.Match(keymap.LargeRead, keymap.Ctx{}, "j"); ok {
		t.Error("j is not a key of the dialog")
	}
	if got := keymap.FooterLine(keymap.LargeRead, keymap.Ctx{}); got != "y / Enter open   n / Esc cancel" {
		t.Errorf("footer = %q", got)
	}
}

func TestRAW5_TypeBackDialogFooter(t *testing.T) {
	if got := keymap.FooterLine(keymap.TypeBack, keymap.Ctx{}); got != "Enter confirm   Esc cancel" {
		t.Errorf("footer = %q", got)
	}
	if keymap.TypeBack.String() != "confirm flush" || keymap.LargeRead.String() != "large value" {
		t.Error("view names")
	}
}
