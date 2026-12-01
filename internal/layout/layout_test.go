package layout_test

import (
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/layout"
	_ "github.com/VictorArsjad/tardis/internal/testkit" // defines the -update flag
)

func TestJoinEnds(t *testing.T) {
	tests := []struct {
		name, left, right string
		width             int
		want              string
	}{
		{"right sits at the far end", " host:6379", "saved ", 20, " host:6379    saved "},
		{"no right part pads left", " host", "", 10, " host     "},
		{"exactly full", "abcd", "efgh", 8, "abcdefgh"},
		{"right is cut with an ellipsis to leave a gap", "abcd", "0123456789", 10, "abcd  012…"},
		{"right dropped when no room for it", "abcdefgh", "xyz", 10, "abcdefgh  "},
		{"left alone is cut to the width", "abcdefghij", "xyz", 6, "abcdef"},
		{"wide runes count two columns", "ab", "日本語", 12, "ab    日本語"},
		{"wide right part is cut by columns, not runes", "ab", "日本語日本語", 10, "ab   日本…"},
		{"wide left part is cut by columns", "日本語", "x", 5, "日本 "},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := layout.JoinEnds(tc.left, tc.right, tc.width)
			if got != tc.want {
				t.Errorf("JoinEnds(%q, %q, %d) = %q, want %q", tc.left, tc.right, tc.width, got, tc.want)
			}
			if w := ansi.StringWidth(got); w != tc.width {
				t.Errorf("width = %d, want %d", w, tc.width)
			}
		})
	}
}

func TestJoinEnds_StyledTextKeepsItsEscapes(t *testing.T) {
	right := "\x1b[31mboom\x1b[m"
	got := layout.JoinEnds("ab", right, 10)
	if ansi.StringWidth(got) != 10 || ansi.Strip(got) != "ab    boom" {
		t.Errorf("got %q", got)
	}
}

func TestWrap(t *testing.T) {
	tests := []struct {
		name, text string
		width, max int
		want       []string
	}{
		{"fits on one line", "in memory", 20, 3, []string{"in memory"}},
		{"wraps at spaces", "INFO: LOADING dataset in memory", 14, 3, []string{"INFO: LOADING", "dataset in", "memory"}},
		{"extra spaces collapse", "a   b", 10, 3, []string{"a b"}},
		{"long word is cut by columns", "abcdefghij", 4, 3, []string{"abcd", "efgh", "ij"}},
		{"too long: last line ends with an ellipsis", "one two three four five six", 7, 2, []string{"one two", "three…"}},
		{"wide runes by columns", "日本語日本語", 6, 3, []string{"日本語", "日本語"}},
		{"empty text", "", 10, 3, nil},
		{"no room", "abc", 0, 3, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := layout.Wrap(tc.text, tc.width, tc.max)
			if len(got) != len(tc.want) {
				t.Fatalf("Wrap = %q, want %q", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("Wrap = %q, want %q", got, tc.want)
				}
				if w := ansi.StringWidth(got[i]); w > tc.width {
					t.Errorf("line %q is %d columns, over %d", got[i], w, tc.width)
				}
			}
		})
	}
}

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
