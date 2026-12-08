package testkit_test

import (
	"fmt"
	"testing"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

func streamKS() (*testkit.Keyspace, *executor.Fake) {
	f := executor.NewFake(&recTB{})
	k := &testkit.Keyspace{Names: []string{"s"}, Streams: map[string][]testkit.StreamEntry{"s": {
		{ID: "1-0", Fields: []testkit.Field{{Name: "a", Value: "1"}}},
		{ID: "1-1", Fields: []testkit.Field{{Name: "b", Value: "2"}, {Name: "c", Value: "3"}}},
		{ID: "2-0"},
		{ID: "3-5"},
	}}}
	k.Install(f)
	return k, f
}

func ids(v any) []string {
	var out []string
	for _, e := range v.([]any) {
		out = append(out, e.([]any)[0].(string))
	}
	return out
}

// The Keyspace answers XLEN, XRANGE and XREVRANGE as Redis does.
func TestVIEW8_KeyspaceStreamRanges(t *testing.T) {
	k, f := streamKS()
	if k.TypeOf("s") != "stream" || do(f, "XLEN", "s").Value != int64(4) || do(f, "XLEN", "nope").Value != int64(0) {
		t.Errorf("type %s", k.TypeOf("s"))
	}
	for _, tc := range []struct {
		args []any
		want string
	}{
		{[]any{"XRANGE", "s", "-", "+"}, "[1-0 1-1 2-0 3-5]"},
		{[]any{"XRANGE", "s", "-", "+", "COUNT", 2}, "[1-0 1-1]"},
		{[]any{"XRANGE", "s", "1-1", "+", "COUNT", 2}, "[1-1 2-0]"},
		{[]any{"XRANGE", "s", "1-2", "+"}, "[2-0 3-5]"},
		{[]any{"XRANGE", "s", "1", "2"}, "[1-0 1-1 2-0]"}, // a bare ms is ms-0 as a start, ms-max as an end
		{[]any{"XREVRANGE", "s", "+", "-", "COUNT", 2}, "[3-5 2-0]"},
		{[]any{"XREVRANGE", "s", "2-0", "-", "COUNT", 2}, "[2-0 1-1]"},
		{[]any{"XREVRANGE", "s", "2-0", "1-1"}, "[2-0 1-1]"},
		{[]any{"XRANGE", "nope", "-", "+"}, "[]"},
		{[]any{"XRANGE", "s", "3-6", "+"}, "[]"},
	} {
		if got := fmt.Sprint(ids(do(f, tc.args...).Value)); got != tc.want {
			t.Errorf("%v = %s, want %s", tc.args, got, tc.want)
		}
	}
	e := do(f, "XRANGE", "s", "1-1", "1-1").Value.([]any)[0].([]any)
	if fmt.Sprint(e[1]) != "[b 2 c 3]" {
		t.Errorf("fields = %v", e[1])
	}
	// Redis 6.0 has no "(" exclusive ranges, so the fake refuses them: tardis must never send one.
	if r := do(f, "XRANGE", "s", "(1-0", "+"); r.Err == nil {
		t.Errorf("( was accepted: %v", r.Value)
	}
	if r := do(f, "XRANGE", "s", "oops", "+"); r.Err == nil {
		t.Errorf("a bad ID was accepted: %v", r.Value)
	}
}

func TestVIEW12_KeyspaceXLENOfAGoneKeyIsZero(t *testing.T) {
	k, f := streamKS()
	k.Types = map[string]string{"s": "none"}
	if got := do(f, "XLEN", "s").Value; got != int64(0) {
		t.Errorf("XLEN of a gone key = %v", got)
	}
}
