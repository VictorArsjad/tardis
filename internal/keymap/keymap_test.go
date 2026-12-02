package keymap_test

import (
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/keymap"
)

func keysOf(bs []keymap.Binding) []string {
	var out []string
	for _, b := range bs {
		out = append(out, b.Key)
	}
	return out
}

func TestHELP2_HintsAreASubsetOfTheHelpRows(t *testing.T) {
	for _, v := range []keymap.View{keymap.KeysList, keymap.ValuePane} {
		for _, c := range []keymap.Ctx{{}, {Filter: true}} {
			all := keymap.For(v, c)
			help := strings.Join(keysOf(all), "\n")
			for _, h := range keymap.HintBindings(v, c) {
				if !strings.Contains(help, h.Key) {
					t.Errorf("view %v ctx %+v: hint key %q is not in the help rows", v, c, h.Key)
				}
			}
		}
	}
}

func TestHELP3_OnlyKeysValidInTheViewAppear(t *testing.T) {
	keysList := strings.Join(keysOf(keymap.For(keymap.KeysList, keymap.Ctx{})), " ")
	value := strings.Join(keysOf(keymap.For(keymap.ValuePane, keymap.Ctx{})), " ")
	if !strings.Contains(keysList, "/") || strings.Contains(value, "/") {
		t.Errorf("`/` is a keys-list key: list %q value %q", keysList, value)
	}
	if !strings.Contains(value, "Esc") || !strings.Contains(keysList, "?") || !strings.Contains(value, "?") {
		t.Errorf("value %q", value)
	}
	if strings.Contains(keysList, "Esc") {
		t.Errorf("Esc does nothing in the keys list without a filter: %q", keysList)
	}
	withFilter := strings.Join(keysOf(keymap.For(keymap.KeysList, keymap.Ctx{Filter: true})), " ")
	if !strings.Contains(withFilter, "Esc") {
		t.Errorf("Esc clears an active filter: %q", withFilter)
	}
}

func TestHELP2_HintLineIsGeneratedFromTheTable(t *testing.T) {
	got := keymap.HintLine(keymap.KeysList, keymap.Ctx{})
	want := "j/k move  Enter open  / filter  : command  ? help  :q quit"
	if got != want {
		t.Errorf("hint line = %q, want %q", got, want)
	}
}

func TestHELP2_EveryBindingHasKeyLabelAndRedis(t *testing.T) {
	for _, v := range []keymap.View{keymap.KeysList, keymap.ValuePane} {
		for _, b := range keymap.For(v, keymap.Ctx{Filter: true}) {
			if b.Key == "" || b.Label == "" || b.Redis == "" {
				t.Errorf("incomplete binding %+v", b)
			}
		}
	}
}
