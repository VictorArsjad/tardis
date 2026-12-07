// Package raw is what the `:` raw command pane needs from a command line and
// a reply: splitting the line into arguments the way redis-cli does
// (Tokenize) and drawing the reply the way redis-cli does (Render). It sends
// nothing and knows no screen.
package raw

import (
	"errors"
	"strings"
)

// Tokenize errors, redis-cli's own two.
var (
	ErrUnbalanced = errors.New("unbalanced quotes in the command")
	ErrQuoteSpace = errors.New("a closing quote must be followed by a space")
)

// Tokenize splits a command line like redis-cli (sdssplitargs): arguments are
// separated by whitespace; a double-quoted part takes the escapes \" \\
// \n \r \t \a \b and \xNN (any other \c is c); a single-quoted part is
// literal except for \'. Quotes may start inside a word (a"b c" is one
// argument, ab c), and a closing quote must be followed by whitespace or the
// end of the line. An empty line is no arguments, not an error.
func Tokenize(line string) ([]string, error) {
	var args []string
	for p := 0; ; {
		for p < len(line) && isSpace(line[p]) {
			p++
		}
		if p >= len(line) {
			return args, nil
		}
		var cur []byte
		inq, insq := false, false // inside double quotes, inside single quotes
		for done := false; !done; {
			if p >= len(line) {
				if inq || insq {
					return nil, ErrUnbalanced
				}
				break
			}
			c := line[p]
			switch {
			case inq:
				switch {
				case c == '\\' && p+3 < len(line) && line[p+1] == 'x' && isHex(line[p+2]) && isHex(line[p+3]):
					cur = append(cur, unhex(line[p+2])<<4|unhex(line[p+3]))
					p += 3
				case c == '\\' && p+1 < len(line):
					p++
					cur = append(cur, escape(line[p]))
				case c == '"':
					if p+1 < len(line) && !isSpace(line[p+1]) {
						return nil, ErrQuoteSpace
					}
					inq, done = false, true
				default:
					cur = append(cur, c)
				}
			case insq:
				switch {
				case c == '\\' && p+1 < len(line) && line[p+1] == '\'':
					p++
					cur = append(cur, '\'')
				case c == '\'':
					if p+1 < len(line) && !isSpace(line[p+1]) {
						return nil, ErrQuoteSpace
					}
					insq, done = false, true
				default:
					cur = append(cur, c)
				}
			default:
				switch {
				case isSpace(c):
					done = true
				case c == '"':
					inq = true
				case c == '\'':
					insq = true
				default:
					cur = append(cur, c)
				}
			}
			p++
		}
		args = append(args, string(cur))
	}
}

func isSpace(c byte) bool { return strings.IndexByte(" \t\n\r\v\f", c) >= 0 }

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	}
	return c - '0'
}

func escape(c byte) byte {
	switch c {
	case 'n':
		return '\n'
	case 'r':
		return '\r'
	case 't':
		return '\t'
	case 'b':
		return '\b'
	case 'a':
		return '\a'
	}
	return c
}
