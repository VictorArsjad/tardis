package layout

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Quote is s in double quotes with redis-cli's escapes: \" \\ \n \r \t \a \b,
// and \xNN for every byte that is not part of a printable character. Printable
// UTF-8 is kept as it is (redis-cli would escape it too; a Redis browser
// should not make text unreadable).
func Quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); {
		c, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case c == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteRune(c)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\t':
			b.WriteString(`\t`)
		case c == '\a':
			b.WriteString(`\a`)
		case c == '\b':
			b.WriteString(`\b`)
		case !unicode.IsPrint(c):
			for j := 0; j < size; j++ {
				fmt.Fprintf(&b, `\x%02x`, s[i+j])
			}
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	b.WriteByte('"')
	return b.String()
}

// CutBytes is the first n bytes of s or fewer: it never ends inside a UTF-8
// character. s is returned whole when it fits.
func CutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := max(n, 0)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
