package keymap

import (
	"strings"
	"testing"
)

// A fake table: no real write keys exist yet, so READ-1 and CAP-4 are tested
// against one built here.
var fake = []Binding{
	{Key: "x", Label: "read thing", Redis: "GET", Hint: "read", Keys: []string{"x"}, Action: Open},
	{Key: "d", Label: "delete key", Redis: "UNLINK key", Hint: "delete", Keys: []string{"d"}, Action: Filter, Write: true},
	{Key: "s", Label: "show size", Redis: "MEMORY USAGE key", Hint: "size", Keys: []string{"s"}, Action: LoadMore, Cap: "MEMORY USAGE"},
}

func keyList(rs []Row) string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Key)
	}
	return strings.Join(out, ",")
}

func TestREAD1_WriteKeysAreHiddenInReadOnlyModeAndDoNothing(t *testing.T) {
	if got := keyList(rowsOf(fake, Ctx{})); got != "x,d,s" {
		t.Errorf("rows = %s", got)
	}
	c := Ctx{ReadOnly: true}
	if got := keyList(rowsOf(fake, c)); got != "x,s" {
		t.Errorf("read-only rows = %s", got)
	}
	if a, ok := matchIn(fake, c, "d"); !ok || a != ReadOnlyBlocked {
		t.Errorf("a write key in read-only mode = %v, %v; want ReadOnlyBlocked (the flash)", a, ok)
	}
	if a, ok := matchIn(fake, Ctx{}, "d"); !ok || a != Filter {
		t.Errorf("write key outside read-only: %v %v", a, ok)
	}
	if got := hintKeys(rowsOf(fake, c)); got != "x s" {
		t.Errorf("hints = %q", got)
	}
}

func TestCAP4_UnavailableFeatureShowsInHelpWithItsReasonAndNotInTheHintBar(t *testing.T) {
	c := Ctx{Caps: map[string]string{"MEMORY USAGE": "not available on this instance"}}
	rs := rowsOf(fake, c)
	var s Row
	for _, r := range rs {
		if r.Key == "s" {
			s = r
		}
	}
	if s.Unavailable != "not available on this instance" {
		t.Fatalf("row s = %+v", s)
	}
	if got := hintKeys(rs); got != "x d" {
		t.Errorf("hints = %q: an unavailable key must leave the hint bar", got)
	}
	if _, ok := matchIn(fake, c, "s"); ok {
		t.Error("an unavailable key must not match")
	}
	if a, ok := matchIn(fake, Ctx{}, "s"); !ok || a != LoadMore {
		t.Errorf("available: %v %v", a, ok)
	}
	if got := s.RedisText(); got != "unavailable here: not available on this instance" {
		t.Errorf("RedisText = %q", got)
	}
}

func hintKeys(rs []Row) string {
	var out []string
	for _, r := range hintRows(rs) {
		out = append(out, r.Key)
	}
	return strings.Join(out, " ")
}
