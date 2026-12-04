package keymap_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/keymap"
)

func keysOf(rs []keymap.Row) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Key)
	}
	return out
}

func TestHELP3_OnlyKeysValidInTheViewAppear(t *testing.T) {
	keysList := strings.Join(keysOf(keymap.For(keymap.KeysList, keymap.Ctx{})), " ")
	value := strings.Join(keysOf(keymap.For(keymap.ValuePane, keymap.Ctx{})), " ")
	hasSlash := func(s string) bool { return slices.Contains(strings.Fields(s), "/") }
	if !hasSlash(keysList) || hasSlash(value) {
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
	got := keymap.HintLine(keymap.KeysList, keymap.Ctx{}, 0)
	want := "j/k move  Enter open  / filter  : command  ? help  :q quit"
	if got != want {
		t.Errorf("hint line = %q, want %q", got, want)
	}
}

// Every listed row names its key, label and Redis command; every row routes.
func TestHELP2_EveryRowIsCompleteAndRoutable(t *testing.T) {
	for _, v := range []keymap.View{keymap.KeysList, keymap.ValuePane} {
		for _, r := range keymap.For(v, keymap.Ctx{Filter: true}) {
			if r.Key == "" || r.Label == "" || r.Redis == "" {
				t.Errorf("incomplete row %+v", r.Binding)
			}
			if len(r.Keys) == 0 && r.Command == "" && !r.HardWired {
				t.Errorf("row %q has no key, no command and is not hard-wired", r.Key)
			}
		}
	}
}

func TestHELP2_MatchFindsTheActionOfAKeyInItsView(t *testing.T) {
	for _, tc := range []struct {
		v    keymap.View
		c    keymap.Ctx
		key  string
		want keymap.Action
		ok   bool
	}{
		{keymap.KeysList, keymap.Ctx{}, "j", keymap.MoveDown, true},
		{keymap.KeysList, keymap.Ctx{}, "down", keymap.MoveDown, true},
		{keymap.KeysList, keymap.Ctx{}, "enter", keymap.Open, true},
		{keymap.KeysList, keymap.Ctx{}, "?", keymap.Help, true},
		{keymap.KeysList, keymap.Ctx{}, "esc", keymap.None, false},
		{keymap.KeysList, keymap.Ctx{Filter: true}, "esc", keymap.ClearFilter, true},
		{keymap.ValuePane, keymap.Ctx{}, "esc", keymap.Back, true},
		{keymap.ValuePane, keymap.Ctx{}, "/", keymap.None, false},
		{keymap.ValuePane, keymap.Ctx{}, "j", keymap.ScrollDown, true},
		{keymap.ValuePane, keymap.Ctx{}, "k", keymap.ScrollUp, true},
		{keymap.ValuePane, keymap.Ctx{}, "g", keymap.ScrollTop, true},
		{keymap.ValuePane, keymap.Ctx{}, "G", keymap.ScrollBottom, true},
		{keymap.ValuePane, keymap.Ctx{}, "f", keymap.CycleFormat, true},
		{keymap.ValuePane, keymap.Ctx{}, "m", keymap.ValueMore, true},
		{keymap.KeysList, keymap.Ctx{}, "f", keymap.None, false},
		{keymap.KeysList, keymap.Ctx{}, "x", keymap.None, false},
	} {
		got, ok := keymap.Match(tc.v, tc.c, tc.key)
		if got != tc.want || ok != tc.ok {
			t.Errorf("Match(%v, %+v, %q) = %v, %v; want %v, %v", tc.v, tc.c, tc.key, got, ok, tc.want, tc.ok)
		}
	}
}

func TestHELP2_HintLineDropsWholeEntriesAndKeepsHelp(t *testing.T) {
	full := keymap.HintLine(keymap.KeysList, keymap.Ctx{}, 0)
	entries := strings.Split(full, "  ")
	for w := 1; w <= len(full)+2; w++ {
		got := keymap.HintLine(keymap.KeysList, keymap.Ctx{}, w)
		if ansi.StringWidth(got) > w {
			t.Errorf("width %d: %q is %d cells", w, got, ansi.StringWidth(got))
		}
		if got == "" {
			continue
		}
		for _, e := range strings.Split(got, "  ") {
			found := false
			for _, f := range entries {
				found = found || e == f
			}
			if !found {
				t.Errorf("width %d: %q is not a whole entry of %q", w, e, full)
			}
		}
		if w >= len("? help") && !strings.Contains(got, "? help") {
			t.Errorf("width %d: ? help was dropped: %q", w, got)
		}
	}
	if got := keymap.HintLine(keymap.KeysList, keymap.Ctx{}, 30); got != "j/k move  Enter open  ? help" {
		t.Errorf("width 30: %q", got)
	}
}

func TestHELP2_CommandsAreTheNamesTheColonPromptCompletes(t *testing.T) {
	got := strings.Join(keymap.Commands(), "|")
	if got != "db |q" {
		t.Errorf("Commands() = %q", got)
	}
}

// The value pane's m is not only for strings: its row is type-neutral and
// names every command it can send.
func TestVIEW4_TheValueMoreRowIsTypeNeutral(t *testing.T) {
	for _, r := range keymap.For(keymap.ValuePane, keymap.Ctx{}) {
		if r.Key != "m" {
			continue
		}
		if r.Label != "load more" || r.Redis != "GETRANGE key <start> <end> / HSCAN|SSCAN key <cursor> COUNT 1000" {
			t.Errorf("m row = %q, %q", r.Label, r.Redis)
		}
		return
	}
	t.Error("no m row")
}
