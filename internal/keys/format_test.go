package keys_test

import (
	"testing"

	"github.com/VictorArsjad/tardis/internal/keys"
)

func TestKEYS5_FormatTTL(t *testing.T) {
	for _, c := range []struct {
		secs int64
		want string
	}{
		{-1, "-1 (none)"},
		{-2, "-2 (gone)"},
		{0, "0 (0s)"},
		{45, "45 (45s)"},
		{60, "60 (1m)"},
		{90, "90 (1m30s)"},
		{3600, "3600 (1h)"},
		{3700, "3700 (1h1m)"},
		{7200, "7200 (2h)"},
		{86400, "86400 (1d)"},
		{90000, "90000 (1d1h)"},
		{31536000, "31536000 (365d)"},
	} {
		if got := keys.FormatTTL(c.secs); got != c.want {
			t.Errorf("FormatTTL(%d) = %q, want %q", c.secs, got, c.want)
		}
	}
}

func TestKEYS10_EscapeName(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"user:1", "user:1"},
		{"héllo ☃", "héllo ☃"},
		{"a\xffb", `a\xffb`},
		{"\x00\x80", `\x00\x80`},
		{"line\nbreak\ttab", `line\x0abreak\x09tab`},
		{"\x7f", `\x7f`},
		{"", ""},
	} {
		if got := keys.EscapeName(c.in); got != c.want {
			t.Errorf("EscapeName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// EscapeName also guards values now, so it escapes the runes that move or hide
// text on a terminal: C1 controls (U+009B is CSI in some terminals), line and
// paragraph separators, the bidi controls and the BOM. They are written \uXXXX,
// as bad bytes are written \xNN.
func TestKEYS10_EscapeNameEscapesInvisibleAndBidiRunes(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"a\u0080b", `a\u0080b`},
		{"\u0085", `\u0085`},
		{"\u009b[2J", `\u009b[2J`},
		{"\u009f", `\u009f`},
		{"x\u2028y\u2029z", `x\u2028y\u2029z`},
		{"\u202eevil\u202c", `\u202eevil\u202c`},
		{"\u202a\u202b\u202d", `\u202a\u202b\u202d`},
		{"\u2066\u2067\u2068\u2069", `\u2066\u2067\u2068\u2069`},
		{"\u200e\u200f", `\u200e\u200f`},
		{"\ufeffbom", `\ufeffbom`},
		{"ok \u00a0 \u00e9 \u2603 \u4e2d \U0001F600", "ok \u00a0 \u00e9 \u2603 \u4e2d \U0001F600"}, // NBSP, accents, symbols, CJK, emoji stay
	} {
		if got := keys.EscapeName(c.in); got != c.want {
			t.Errorf("EscapeName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
