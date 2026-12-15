package raw_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/VictorArsjad/tardis/internal/raw"
)

func TestRAW4_TokenizeLikeRedisCLI(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []string
		err  error
	}{
		{"PING", []string{"PING"}, nil},
		{"  GET   user:1  ", []string{"GET", "user:1"}, nil},
		{"\tSET\ta\tb", []string{"SET", "a", "b"}, nil},
		{`SET k "hello world"`, []string{"SET", "k", "hello world"}, nil},
		{`SET k "a\"b"`, []string{"SET", "k", `a"b`}, nil},
		{`SET k "a\\b"`, []string{"SET", "k", `a\b`}, nil},
		{`SET k "a\nb\tc\rd"`, []string{"SET", "k", "a\nb\tc\rd"}, nil},
		{`SET k "\x41\x7a\xff"`, []string{"SET", "k", "Az\xff"}, nil},
		{`SET k "\xZZ"`, []string{"SET", "k", "xZZ"}, nil}, // not hex: the backslash drops, as in redis-cli
		{`SET k "\q"`, []string{"SET", "k", "q"}, nil},
		{`SET k 'it\'s'`, []string{"SET", "k", "it's"}, nil},
		{`SET k 'a\nb "x"'`, []string{"SET", "k", `a\nb "x"`}, nil},
		{`SET k ""`, []string{"SET", "k", ""}, nil},
		{`SET k ''`, []string{"SET", "k", ""}, nil},
		{`"GET" k`, []string{"GET", "k"}, nil},
		{`a"b c"`, []string{"ab c"}, nil},     // outside quotes only whitespace ends a token
		{`a"b c"d e`, nil, raw.ErrQuoteSpace}, // after a closing quote: whitespace or the end
		{`a'b c'`, []string{"ab c"}, nil},
		{`x "a" 'b'`, []string{"x", "a", "b"}, nil},
		{"", nil, nil},
		{"   ", nil, nil},
		{`SET k "open`, nil, raw.ErrUnbalanced},
		{`SET k 'open`, nil, raw.ErrUnbalanced},
		{`SET k "a"b`, nil, raw.ErrQuoteSpace},
		{`SET k 'a'b`, nil, raw.ErrQuoteSpace},
		{`SET k "a\"`, nil, raw.ErrUnbalanced},
	} {
		got, err := raw.Tokenize(tc.in)
		if !errors.Is(err, tc.err) {
			t.Errorf("Tokenize(%q) error = %v, want %v", tc.in, err, tc.err)
		}
		if err == nil && !reflect.DeepEqual(got, tc.want) && !(len(got) == 0 && len(tc.want) == 0) {
			t.Errorf("Tokenize(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if err != nil && got != nil {
			t.Errorf("Tokenize(%q) returned %q with an error", tc.in, got)
		}
	}
}
