package value

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/VictorArsjad/tardis/internal/keys"
)

// Format is how bytes are shown. It is not the value's encoding: nothing here
// changes a stored byte or is ever written back (VIEW-11).
type Format int

const (
	Text Format = iota
	JSON
	Hex
)

func (f Format) String() string {
	switch f {
	case JSON:
		return "json"
	case Hex:
		return "hex"
	}
	return "text"
}

// Next is the format `f` switches to: text, JSON, hex, then text again.
func (f Format) Next() Format { return (f + 1) % 3 }

// tabWidth is how many spaces a tab is drawn as.
const tabWidth = 4

// Detect is the format b opens in (VIEW-10): JSON when it is a valid JSON
// object or array, hex when it is binary, else text. A lone number or word
// that happens to be valid JSON stays text. partial says b is a window cut out
// of a larger value: a rune cut at either edge is then not binary.
func Detect(b []byte, partial bool) Format {
	check := b
	if partial {
		check = trimPartialRunes(b)
	}
	if !utf8.Valid(check) || hasControl(check) {
		return Hex
	}
	if isJSONContainer(b) {
		return JSON
	}
	return Text
}

// trimPartialRunes drops the bytes of a rune cut by the window's start (up to
// three continuation bytes) and by its end (an incomplete sequence).
func trimPartialRunes(b []byte) []byte {
	for i := 0; i < 3 && len(b) > 0 && !utf8.RuneStart(b[0]); i++ {
		b = b[1:]
	}
	for i := 1; i <= 3 && i <= len(b); i++ {
		if utf8.RuneStart(b[len(b)-i]) {
			if !utf8.FullRune(b[len(b)-i:]) {
				b = b[:len(b)-i]
			}
			break
		}
	}
	return b
}

// hasControl reports bytes no text holds: C0 controls other than tab, newline
// and carriage return, and DEL.
func hasControl(b []byte) bool {
	for _, c := range b {
		if (c < 0x20 && c != '\t' && c != '\n' && c != '\r') || c == 0x7f {
			return true
		}
	}
	return false
}

func isJSONContainer(b []byte) bool {
	t := bytes.TrimLeft(b, " \t\r\n")
	return len(t) > 0 && (t[0] == '{' || t[0] == '[') && json.Valid(b)
}

// Render is the screen lines of b in format f, not yet wrapped to a width.
// base is where b starts in the value (a window's offset), for the hex
// offsets. ok is false when f is JSON and b is not valid JSON: the lines are
// then the text, and the caller says so.
func Render(b []byte, f Format, base int64) (lines []string, ok bool) {
	switch f {
	case JSON:
		if json.Valid(b) {
			var out bytes.Buffer
			if json.Indent(&out, b, "", "  ") == nil {
				return strings.Split(out.String(), "\n"), true
			}
		}
		return textLines(b), false
	case Hex:
		return hexLines(b, base), true
	}
	return textLines(b), true
}

// textLines splits b into lines, expands tabs, drops carriage returns and
// escapes every byte that would break the layout (a terminal escape, a bad
// UTF-8 byte), as key names are escaped (KEYS-10).
func textLines(b []byte) []string {
	lines := strings.Split(string(b), "\n")
	for i, l := range lines {
		l = strings.TrimSuffix(l, "\r")
		l = strings.ReplaceAll(l, "\t", strings.Repeat(" ", tabWidth))
		lines[i] = keys.EscapeName(l)
	}
	return lines
}

const hexRow = 16 // bytes per hex row

// hexLines is the hex dump of b: offset, the bytes in hex, then ASCII with a
// dot for what does not print. Offsets are 6 digits, 8 past 16 MB.
func hexLines(b []byte, base int64) []string {
	digits := 6
	if base+int64(len(b)) > 0xffffff {
		digits = 8
	}
	var lines []string
	for i := 0; i < len(b); i += hexRow {
		row := b[i:min(i+hexRow, len(b))]
		var hx, asc strings.Builder
		for j, c := range row {
			if j > 0 {
				hx.WriteByte(' ')
			}
			fmt.Fprintf(&hx, "%02x", c)
			if c >= 0x20 && c < 0x7f {
				asc.WriteByte(c)
			} else {
				asc.WriteByte('.')
			}
		}
		pad := strings.Repeat(" ", hexRow*3-1-hx.Len())
		lines = append(lines, fmt.Sprintf("%0*x  %s%s  %s", digits, base+int64(i), hx.String(), pad, asc.String()))
	}
	return lines
}
