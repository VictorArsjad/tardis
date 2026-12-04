package value

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/VictorArsjad/tardis/internal/layout"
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

// Detect is the format a whole value opens in (VIEW-10): JSON when it is a
// valid JSON object or array that can be pretty-printed, hex when it is binary
// or not UTF-8, else text. A lone number or word that happens to be valid JSON
// stays text. Elements (a hash value, a set member) are whole values: use
// Detect for them, DetectWindow only for a range of bytes.
func Detect(b []byte) Format { return detect(b, false) }

// DetectWindow is Detect for b that is a range cut out of a larger string: a
// rune cut at either edge is not binary, and a half of a JSON document is
// text.
func DetectWindow(b []byte) Format { return detect(b, true) }

func detect(b []byte, partial bool) Format {
	check := b
	if partial {
		check = trimPartialRunes(b)
	}
	if !utf8.Valid(check) || hasControl(check) {
		return Hex
	}
	if isJSONContainer(b) {
		if _, err := pretty(b); err == nil {
			return JSON
		}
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

// Note says why Render showed the text although JSON was asked for. The
// wording is package msg's.
type Note int

const (
	NoteNone Note = iota
	NoteNotJSON
	NoteTooBig
)

const (
	maxJSONDepth = 64
	maxJSONOut   = 1 << 20
)

// Render is the screen lines of b in format f, not yet wrapped to a width.
// base is where b starts in the value (a window's offset), for the hex
// offsets. When f is JSON and b cannot be shown as JSON, the lines are the
// text and note says why (NoteNotJSON, NoteTooBig); otherwise note is NoteNone.
func Render(b []byte, f Format, base int64) (lines []string, note Note) {
	if f == Hex {
		return hexLines(b, base), NoteNone
	}
	if f == JSON {
		switch out, err := pretty(b); {
		case !json.Valid(b):
			note = NoteNotJSON
		case err != nil:
			note = NoteTooBig
		default:
			return escapeLines(strings.Split(string(out), "\n")), NoteNone
		}
	}
	return escapeLines(textLines(b)), note
}

// escapeLines is the one escape step of every non-hex view: whatever the
// format, no byte of a value reaches the screen as a control character.
// json.Valid accepts raw DEL, C1 and bad UTF-8 inside strings, so the JSON
// view needs it as much as the text view.
func escapeLines(lines []string) []string {
	for i, l := range lines {
		lines[i] = layout.EscapeName(l)
	}
	return lines
}

var errTooBig = errors.New("JSON too deep or large")

// pretty indents valid JSON with two spaces, keeping every token as written.
// Valid JSON can indent to far more than it is (9000 brackets make 160 MB), so
// it gives up past maxJSONDepth levels, or when the output would pass four
// times the input (at least 4 KB, at most maxJSONOut).
func pretty(b []byte) ([]byte, error) {
	limit := min(max(4*len(b), 4096), maxJSONOut)
	out := make([]byte, 0, min(2*len(b), limit))
	depth := 0
	nl := func() {
		out = append(out, '\n')
		for range depth {
			out = append(out, ' ', ' ')
		}
	}
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch c {
		case '"':
			start := i
			for i++; i < len(b) && b[i] != '"'; i++ {
				if b[i] == '\\' {
					i++
				}
			}
			out = append(out, b[start:min(i+1, len(b))]...)
		case '{', '[':
			out = append(out, c)
			j := i + 1
			for j < len(b) && isSpace(b[j]) {
				j++
			}
			if j < len(b) && (b[j] == '}' || b[j] == ']') { // empty container stays {} or []
				out = append(out, b[j])
				i = j
				break
			}
			if depth++; depth > maxJSONDepth {
				return nil, errTooBig
			}
			nl()
		case '}', ']':
			depth--
			nl()
			out = append(out, c)
		case ',':
			out = append(out, c)
			nl()
		case ':':
			out = append(out, ':', ' ')
		default:
			if !isSpace(c) {
				out = append(out, c)
			}
		}
		if len(out) > limit {
			return nil, errTooBig
		}
	}
	return out, nil
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }

// textLines splits b into lines, expands tabs and drops carriage returns.
func textLines(b []byte) []string {
	lines := strings.Split(string(b), "\n")
	for i, l := range lines {
		l = strings.TrimSuffix(l, "\r")
		l = strings.ReplaceAll(l, "\t", strings.Repeat(" ", tabWidth))
		lines[i] = l
	}
	return lines
}

const hexRow = 16 // bytes per hex row

const hexDigits = "0123456789abcdef"

// hexLines is the hex dump of b: offset, the bytes in hex, then ASCII with a
// dot for what does not print. Offsets are 6 digits, 8 past 16 MB. A 64 KB
// window is 4096 rows, so it writes digits straight into one buffer rather
// than format each byte.
func hexLines(b []byte, base int64) []string {
	digits := 6
	if base+int64(len(b)) > 0xffffff {
		digits = 8
	}
	lines := make([]string, 0, (len(b)+hexRow-1)/hexRow)
	row := make([]byte, digits+2+hexRow*3-1+2+hexRow)
	for i := 0; i < len(b); i += hexRow {
		for j := range row {
			row[j] = ' '
		}
		off := base + int64(i)
		for d := digits - 1; d >= 0; d-- {
			row[d] = hexDigits[off&0xf]
			off >>= 4
		}
		hx, asc := digits+2, digits+2+hexRow*3-1+2
		n := min(hexRow, len(b)-i)
		for j, c := range b[i : i+n] {
			row[hx+j*3], row[hx+j*3+1] = hexDigits[c>>4], hexDigits[c&0xf]
			if c >= 0x20 && c < 0x7f {
				row[asc+j] = c
			} else {
				row[asc+j] = '.'
			}
		}
		lines = append(lines, string(row[:asc+n])) // the bytes missing from a last row leave blanks before the ASCII
	}
	return lines
}
