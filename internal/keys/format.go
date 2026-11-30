// Package keys is the keys list: SCAN paging, TYPE/TTL columns, selection.
package keys

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// FormatTTL renders a TTL reply in Redis terms with a hint (KEYS-5):
// "-1 (none)", "7200 (2h)". The hint shows at most two units.
func FormatTTL(secs int64) string {
	switch {
	case secs == -1:
		return "-1 (none)"
	case secs < 0:
		return fmt.Sprintf("%d (gone)", secs) // -2: the key vanished after SCAN
	}
	units := []struct {
		name string
		size int64
	}{{"d", 86400}, {"h", 3600}, {"m", 60}, {"s", 1}}
	rest := secs
	var hint string
	for i, u := range units {
		if rest < u.size && !(u.size == 1 && hint == "") {
			continue
		}
		n := rest / u.size
		rest -= n * u.size
		hint += fmt.Sprintf("%d%s", n, u.name)
		if next := i + 1; next < len(units) && rest >= units[next].size {
			hint += fmt.Sprintf("%d%s", rest/units[next].size, units[next].name)
		}
		break
	}
	return fmt.Sprintf("%d (%s)", secs, hint)
}

// EscapeName makes a key name safe to draw (KEYS-10): bytes that are not valid
// UTF-8, and control characters that would break the layout, become \xNN. The
// raw name is still what tardis sends to Redis.
func EscapeName(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); {
		r, size := utf8.DecodeRuneInString(name[i:])
		if (r == utf8.RuneError && size == 1) || r < 0x20 || r == 0x7f {
			fmt.Fprintf(&b, `\x%02x`, name[i])
		} else {
			b.WriteString(name[i : i+size])
		}
		i += size
	}
	return b.String()
}
