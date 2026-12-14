// Package keys is the keys list: SCAN paging, TYPE/TTL columns, selection.
package keys

import (
	"fmt"

	"github.com/VictorArsjad/tardis/internal/msg"
)

// FormatTTLShort is FormatTTL's shortest form, for minimal mode (MIN-5):
// the largest unit only, floored ("2h", "56m", "45s", "1d"), "-" for no TTL.
// A vanished key (-2) keeps its full "(gone)" so it is not confused with
// none.
func FormatTTLShort(secs int64) string {
	switch {
	case secs == -1:
		return "-"
	case secs < 0:
		return msg.TTLGone
	}
	for _, u := range []struct {
		name string
		size int64
	}{{"d", 86400}, {"h", 3600}, {"m", 60}, {"s", 1}} {
		if secs >= u.size {
			return fmt.Sprintf("%d%s", secs/u.size, u.name)
		}
	}
	return "0s"
}

// FormatTTL renders a TTL reply in Redis terms with a hint (KEYS-5):
// "-1 (none)", "7200 (2h)". The hint shows at most two units.
func FormatTTL(secs int64) string {
	switch {
	case secs == -1:
		return "-1 (none)"
	case secs < 0:
		return fmt.Sprintf("%d %s", secs, msg.TTLGone) // -2: the key vanished after SCAN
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
