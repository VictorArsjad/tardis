package testkit_test

import (
	"context"
	"testing"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

func do(f *executor.Fake, args ...any) executor.Reply {
	return f.Do(context.Background(), executor.Cmd{Args: args}).Reply
}

// The Keyspace answers the write commands with Redis's semantics (EDIT-2, 6, 7).
func TestKeyspaceWrites(t *testing.T) {
	f := executor.NewFake(t)
	k := &testkit.Keyspace{
		Names: []string{"a", "b", "c"},
		Types: map[string]string{"b": "hash"},
		TTLs:  map[string]int64{"a": 100},
	}
	k.Install(f)

	if r := do(f, "EXPIRE", "a", 50); r.Value != int64(1) || k.TTLs["a"] != 50 {
		t.Errorf("EXPIRE a = %v, TTL %d", r.Value, k.TTLs["a"])
	}
	if r := do(f, "EXPIRE", "nope", 50); r.Value != int64(0) {
		t.Errorf("EXPIRE of a missing key = %v", r.Value)
	}
	if r := do(f, "PERSIST", "a"); r.Value != int64(1) || do(f, "TTL", "a").Value != int64(-1) {
		t.Errorf("PERSIST a = %v", r.Value)
	}
	if r := do(f, "PERSIST", "a"); r.Value != int64(0) {
		t.Errorf("PERSIST without a TTL = %v", r.Value)
	}
	if r := do(f, "RENAMENX", "a", "b"); r.Value != int64(0) || len(k.Names) != 3 {
		t.Errorf("RENAMENX onto an existing key = %v, names %v", r.Value, k.Names)
	}
	if r := do(f, "RENAMENX", "nope", "z"); r.Err == nil || r.Err.Error() != "ERR no such key" {
		t.Errorf("RENAMENX of a missing key = %+v", r)
	}
	if r := do(f, "RENAMENX", "a", "z"); r.Value != int64(1) || do(f, "EXISTS", "a").Value != int64(0) || do(f, "EXISTS", "z").Value != int64(1) {
		t.Errorf("RENAMENX a z = %v, names %v", r.Value, k.Names)
	}
	if r := do(f, "RENAME", "b", "c"); r.Err != nil || k.TypeOf("c") != "hash" || len(k.Names) != 2 {
		t.Errorf("RENAME b c = %+v, names %v, type %s", r, k.Names, k.TypeOf("c"))
	}
	if r := do(f, "UNLINK", "c", "c"); r.Value != int64(1) || do(f, "TYPE", "c").Value != "none" || do(f, "TTL", "c").Value != int64(-2) {
		t.Errorf("UNLINK c = %v, names %v", r.Value, k.Names)
	}
	if got := len(k.Names); got != 1 {
		t.Errorf("names = %v, want just z", k.Names)
	}
}
