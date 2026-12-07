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
// separated by whitespace; a double-quoted argument takes the escapes \" \\
// \n \r \t \a \b and \xNN (any other \c is c); a single-quoted argument is
// literal except for \'. An empty line is no arguments, not an error.
func Tokenize(line string) ([]string, error) {
	var args []string
	for i := 0; i < len(line); {
		if isSpace(line[i]) {
			i++
			continue
		}
		var cur []byte
		switch line[i] {
		case '"':
			i++
			closed := false
			for i < len(line) && !closed {
				c := line[i]
				switch {
				case c == '\\' && i+3 < len(line) && line[i+1] == 'x' && isHex(line[i+2]) && isHex(line[i+3]):
					cur = append(cur, unhex(line[i+2])<<4|unhex(line[i+3]))
					i += 4
				case c == '\\' && i+1 < len(line):
					cur = append(cur, escape(line[i+1]))
					i += 2
				case c == '"':
					closed = true
					i++
				default:
					cur = append(cur, c)
					i++
				}
			}
			if !closed {
				return nil, ErrUnbalanced
			}
			if i < len(line) && !isSpace(line[i]) {
				return nil, ErrQuoteSpace
			}
		case '\'':
			i++
			closed := false
			for i < len(line) && !closed {
				switch {
				case line[i] == '\\' && i+1 < len(line) && line[i+1] == '\'':
					cur = append(cur, '\'')
					i += 2
				case line[i] == '\'':
					closed = true
					i++
				default:
					cur = append(cur, line[i])
					i++
				}
			}
			if !closed {
				return nil, ErrUnbalanced
			}
			if i < len(line) && !isSpace(line[i]) {
				return nil, ErrQuoteSpace
			}
		default:
			start := i
			for i < len(line) && !isSpace(line[i]) {
				i++
			}
			cur = []byte(line[start:i])
		}
		args = append(args, string(cur))
	}
	return args, nil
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
