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
