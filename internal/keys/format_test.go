package keys_test

import (
	"testing"

	"github.com/VictorArsjad/tardis/internal/keys"
)

// MIN-5: the shortest form for minimal mode: the largest unit only, floor,
// `-` for none. The full form (KEYS-5) is untouched.
func TestMIN5_FormatTTLShort(t *testing.T) {
	for _, c := range []struct {
		secs int64
		want string
	}{
		{-1, "-"},
		{-2, "(gone)"},
		{0, "0s"},
		{45, "45s"},
		{59, "59s"},
		{60, "1m"},
		{90, "1m"},
		{3412, "56m"},
		{3600, "1h"},
		{3661, "1h"},
		{7200, "2h"},
		{86400, "1d"},
		{90000, "1d"},
		{31536000, "365d"},
	} {
		if got := keys.FormatTTLShort(c.secs); got != c.want {
			t.Errorf("FormatTTLShort(%d) = %q, want %q", c.secs, got, c.want)
		}
	}
}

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
