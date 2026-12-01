package layout_test

import (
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

func TestTopBorder(t *testing.T) {
	tests := []struct {
		name   string
		width  int
		titles []string
		want   string
	}{
		{"no title is a plain line", 6, nil, "╭────╮"},
		{"one title", 14, []string{"db0"}, "╭─ db0 ──────╮"},
		{"two titles follow each other", 24, []string{"db0", "⚠ INFO: x"}, "╭─ db0 ── ⚠ INFO: x ───╮"},
		{"last title is cut with an ellipsis", 14, []string{"db0", "abcdefgh"}, "╭─ db0 ── … ─╮"},
		{"wide runes are cut by columns", 11, []string{"日本語"}, "╭─ 日本… ─╮"},
		{"title that fits exactly", 12, []string{"日本語"}, "╭─ 日本語 ─╮"},
		{"no room for a title drops it", 10, []string{"db0", "abc"}, "╭─ db0 ──╮"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := layout.TopBorder(tc.width, tc.titles...)
			if got != tc.want {
				t.Errorf("TopBorder = %q, want %q", got, tc.want)
			}
			if w := ansi.StringWidth(got); w != tc.width {
				t.Errorf("width = %d, want %d", w, tc.width)
			}
		})
	}
}
