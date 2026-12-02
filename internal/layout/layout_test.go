package layout_test

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/layout"
	_ "github.com/VictorArsjad/tardis/internal/testkit" // defines the -update flag
)

func TestJoinBlocks(t *testing.T) {
	tests := []struct {
		name        string
		left, right []string
		width, gap  int
		want        []string
	}{
		{"right column starts after the widest left line",
			[]string{"ab", "abcd", "a"}, []string{"X", "Y", "Z"}, 20, 3,
			[]string{"ab     X", "abcd   Y", "a      Z"}},
		{"row without a right part has no trailing spaces",
			[]string{"ab", "abcd"}, []string{"X", ""}, 20, 3,
			[]string{"ab     X", "abcd"}},
		{"right block taller than the left adds rows",
			[]string{"ab"}, []string{"X", "Y"}, 20, 2,
			[]string{"ab  X", "    Y"}},
		{"right part is cut to the width",
			[]string{"ab"}, []string{"0123456789"}, 10, 2,
			[]string{"ab  01234…"}},
		{"wide runes count two columns",
			[]string{"日本", "a"}, []string{"X", "Y"}, 20, 2,
			[]string{"日本  X", "a     Y"}},
		{"no room for the right block drops it",
			[]string{"abcdefgh"}, []string{"X"}, 10, 3,
			[]string{"abcdefgh"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := layout.JoinBlocks(tc.left, tc.right, tc.width, tc.gap)
			if len(got) != len(tc.want) {
				t.Fatalf("JoinBlocks = %q, want %q", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("row %d = %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestMaxWidth(t *testing.T) {
	if got := layout.MaxWidth([]string{"ab", "日本語", "\x1b[1mabcd\x1b[m"}); got != 6 {
		t.Errorf("MaxWidth = %d, want 6", got)
	}
}

func TestHELP5_TopBorder(t *testing.T) {
	// paint marks the runs TopBorder draws itself, so the cases can show that
	// titles are left unpainted.
	paint := func(s ...string) string { return "<" + strings.Join(s, " ") + ">" }
	plain := func(s ...string) string { return strings.Join(s, " ") }
	const bold, reset = "\x1b[1m", "\x1b[m"
	tests := []struct {
		name    string
		width   int
		titles  []string
		want    string
		painted string
	}{
		{"width 0 draws nothing", 0, []string{"db0"}, "", "<>"},
		{"width 1 is a bare line", 1, []string{"db0"}, "─", "<─>"},
		{"no title is a plain line", 6, nil, "╭────╮", "<╭────╮>"},
		{"one title", 14, []string{"db0"}, "╭─ db0 ──────╮", "<╭─ >db0< ──────╮>"},
		{"two titles follow each other", 24, []string{"db0", "⚠ INFO: x"}, "╭─ db0 ── ⚠ INFO: x ───╮", "<╭─ >db0< ── >⚠ INFO: x< ───╮>"},
		{"last title is cut with an ellipsis", 14, []string{"db0", "abcdefgh"}, "╭─ db0 ── … ─╮", "<╭─ >db0< ── >…< ─╮>"},
		{"wide runes are cut by columns", 11, []string{"日本語"}, "╭─ 日本… ─╮", "<╭─ >日本…< ─╮>"},
		{"title that fits exactly", 12, []string{"日本語"}, "╭─ 日本語 ─╮", "<╭─ >日本語< ─╮>"},
		{"no room for a title drops it", 10, []string{"db0", "abc"}, "╭─ db0 ──╮", "<╭─ >db0< ──╮>"},
		{"styled title is cut and keeps its reset", 11, []string{bold + "abcdefgh" + reset},
			"╭─ " + bold + "abcd…" + reset + " ─╮", "<╭─ >" + bold + "abcd…" + reset + "< ─╮>"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := layout.TopBorder(tc.width, plain, tc.titles...)
			if got != tc.want {
				t.Errorf("TopBorder = %q, want %q", got, tc.want)
			}
			if w := ansi.StringWidth(got); w != tc.width {
				t.Errorf("width = %d, want %d", w, tc.width)
			}
			if got := layout.TopBorder(tc.width, paint, tc.titles...); got != tc.painted {
				t.Errorf("painted = %q, want %q", got, tc.painted)
			}
		})
	}
}

func TestAC19_SplitTopBorderJoinsTheTwoPanesWithATee(t *testing.T) {
	plain := func(s ...string) string { return strings.Join(s, " ") }
	got := layout.SplitTopBorder(30, 10, plain, []string{"KEYS"}, []string{"user:1", "hi"})
	want := "╭─ KEYS ───┬─ user:1 ── hi ──╮"
	if got != want {
		t.Errorf("SplitTopBorder = %q, want %q", got, want)
	}
	if w := ansi.StringWidth(got); w != 30 {
		t.Errorf("width = %d", w)
	}
	cut := layout.SplitTopBorder(20, 10, plain, []string{"KEYS-LONG-TITLE"}, []string{"abcdefghijkl"})
	if ansi.StringWidth(cut) != 20 || !strings.Contains(cut, "┬") || !strings.HasSuffix(cut, "╮") {
		t.Errorf("cut border = %q", cut)
	}
}

func TestFit_CutsWithAnEllipsisOrPadsToExactlyTheWidth(t *testing.T) {
	for _, tc := range []struct {
		in   string
		w    int
		want string
	}{
		{"abc", 5, "abc  "},
		{"abcdef", 4, "abc…"},
		{"日本語", 5, "日本…"},
		{"abc", 0, ""},
		{"abc", -2, ""},
	} {
		if got := layout.Fit(tc.in, tc.w); got != tc.want {
			t.Errorf("Fit(%q, %d) = %q, want %q", tc.in, tc.w, got, tc.want)
		}
	}
}

func TestBlock_IsExactlyHLinesOfWCells(t *testing.T) {
	got := layout.Block([]string{"ab", "abcdef"}, 4, 4)
	want := []string{"ab  ", "abc…", "    ", "    "}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("padded = %q", got)
	}
	got = layout.Block([]string{"a", "b", "c"}, 2, 2)
	if len(got) != 2 || got[1] != "b " {
		t.Errorf("cut = %q", got)
	}
	if got := layout.Block(nil, 3, 0); len(got) != 0 {
		t.Errorf("zero rows = %q", got)
	}
}
