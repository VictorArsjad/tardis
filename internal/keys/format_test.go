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
