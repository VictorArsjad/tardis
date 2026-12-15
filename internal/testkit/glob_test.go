package testkit_test

import (
	"testing"

	"github.com/VictorArsjad/tardis/internal/testkit"
)

func TestGlob_FollowsRedisStringmatch(t *testing.T) {
	for _, c := range []struct {
		pat, name string
		want      bool
	}{
		{"*", "anything", true},
		{"*", "", false}, // as in Redis' stringmatchlen
		{"", "", true},
		{"", "a", false},
		{"user:*", "user:1", true},
		{"user:*", "user", false},
		{"*user*", "xxuserxx", true},
		{"*a*b*", "xaxxbx", true},
		{"*a*b*", "xbxax", false},
		{"**a", "ba", true},
		{"h?llo", "hello", true},
		{"h?llo", "hllo", false},
		{"h[ae]llo", "hello", true},
		{"h[ae]llo", "hillo", false},
		{"h[^e]llo", "hallo", true},
		{"h[^e]llo", "hello", false},
		{"h[a-b]llo", "hbllo", true},
		{"h[b-a]llo", "hallo", true}, // a reversed range is swapped
		{"h[a-b]llo", "hcllo", false},
		{`h\?llo`, "h?llo", true},
		{`h\?llo`, "hello", false},
		{`h\*`, "h*", true},
		{`h\*`, "hxx", false},
		{`a\`, `a\`, true}, // a trailing backslash is itself
		{`[\]]`, "]", true},
		{`[\^]`, "^", true},
		{"[a-c]*", "bxyz", true},
		{"[ab", "a", true}, // an unclosed set ends with the pattern
		{"[ab", "c", false},
		{"bin\xff*", "bin\xff1", true}, // binary-safe
		{"bin?1", "bin\xff1", true},
		{"[\xf0-\xff]", "\xff", true},
		{"a[]", "a", false},
	} {
		if got := testkit.Glob(c.pat, c.name); got != c.want {
			t.Errorf("Glob(%q, %q) = %v, want %v", c.pat, c.name, got, c.want)
		}
	}
}
