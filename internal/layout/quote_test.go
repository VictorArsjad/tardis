package layout_test

import (
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/layout"
)

func TestRAW3_QuoteMatchesRedisCLIEscapes(t *testing.T) {
	for in, want := range map[string]string{
		"plain":  `"plain"`,
		"a b":    `"a b"`,
		"\a\b":   `"\a\b"`,
		"\xe4":   `"\xe4"`,
		" x":     `"\xe2\x80\xa8x"`, // invisible separators are escaped bytewise
		"\x7f":   `"\x7f"`,
		"snow ☃": `"snow ☃"`,
	} {
		if got := layout.Quote(in); got != want {
			t.Errorf("Quote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestCutBytesStopsOnARuneBoundary(t *testing.T) {
	for _, tc := range []struct {
		in   string
		n    int
		want string
	}{
		{"abc", 5, "abc"}, {"abc", 3, "abc"}, {"abc", 2, "ab"}, {"€€", 4, "€"}, {"€€", 6, "€€"},
		{"a€", 2, "a"}, {"€", 0, ""}, {"\xff\xff", 1, "\xff"},
	} {
		if got := layout.CutBytes(tc.in, tc.n); got != tc.want {
			t.Errorf("CutBytes(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
		}
	}
	if got := layout.CutBytes(strings.Repeat("é", 10), 5); got != "éé" {
		t.Errorf("got %q", got)
	}
}
