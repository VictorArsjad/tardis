package testkit_test

import (
	"context"
	"fmt"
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

// UNLINK and RENAME of a list or a sorted set leave nothing behind and take
// the elements along.
func TestKeyspaceWritesListsAndSortedSets(t *testing.T) {
	f := executor.NewFake(t)
	k := &testkit.Keyspace{
		Names: []string{"l", "z", "other"},
		Lists: map[string][]string{"l": {"a", "b"}},
		ZSets: map[string][]testkit.ZMember{"z": {{Member: "x", Score: "1"}}},
	}
	k.Install(f)
	if r := do(f, "RENAME", "l", "l2"); r.Err != nil || k.TypeOf("l2") != "list" || len(k.Lists["l"]) != 0 || len(k.Lists["l2"]) != 2 {
		t.Errorf("RENAME l l2 = %+v, lists %v", r, k.Lists)
	}
	if r := do(f, "LLEN", "l2"); r.Value != int64(2) {
		t.Errorf("LLEN l2 = %v", r.Value)
	}
	if r := do(f, "RENAME", "z", "z2"); r.Err != nil || k.TypeOf("z2") != "zset" || len(k.ZSets["z"]) != 0 || do(f, "ZCARD", "z2").Value != int64(1) {
		t.Errorf("RENAME z z2 = %+v, zsets %v", r, k.ZSets)
	}
	if r := do(f, "RENAME", "other", "l2"); r.Err != nil || len(k.Lists["l2"]) != 0 {
		t.Errorf("RENAME onto a list left its elements: %v", k.Lists)
	}
	if r := do(f, "UNLINK", "z2"); r.Value != int64(1) || len(k.ZSets) != 0 || k.TypeOf("z2") != "none" {
		t.Errorf("UNLINK z2 = %v, zsets %v", r.Value, k.ZSets)
	}
	k.Lists["l3"], k.Names = []string{"q"}, append(k.Names, "l3")
	if r := do(f, "UNLINK", "l3"); r.Value != int64(1) || len(k.Lists["l3"]) != 0 || k.TypeOf("l3") != "none" {
		t.Errorf("UNLINK l3 = %v, lists %v", r.Value, k.Lists)
	}
}

// The fake's LRANGE and ZRANGE follow Redis: both ends inclusive, negative
// indexes from the end, out-of-range ends clamped, start past the end empty.
func TestVIEW5_KeyspaceRangesFollowRedisSemantics(t *testing.T) {
	ks := &testkit.Keyspace{
		Lists: map[string][]string{"l": {"a", "b", "c", "d", "e"}},
		ZSets: map[string][]testkit.ZMember{"z": {{Member: "x", Score: "1"}, {Member: "y", Score: "2"}}},
	}
	f := executor.NewFake(t)
	ks.Install(f)
	for _, c := range []struct {
		start, stop int
		want        string
	}{
		{0, 1, "[a b]"}, {1, 1, "[b]"}, {0, 999, "[a b c d e]"}, {-2, -1, "[d e]"}, {0, -1, "[a b c d e]"},
		{3, 1, "[]"}, {5, 9, "[]"}, {-100, 1, "[a b]"},
	} {
		r := f.Do(context.Background(), executor.Cmd{Args: []any{"LRANGE", "l", c.start, c.stop}})
		if got := fmt.Sprint(r.Value); got != c.want {
			t.Errorf("LRANGE %d %d = %s, want %s", c.start, c.stop, got, c.want)
		}
	}
	r := f.Do(context.Background(), executor.Cmd{Args: []any{"ZRANGE", "z", 0, 5, "WITHSCORES"}})
	if got := fmt.Sprint(r.Value); got != "[x 1 y 2]" {
		t.Errorf("ZRANGE WITHSCORES = %s", got)
	}
}

// SET, HSET and HDEL (ticket 16) answer with Redis's semantics.
func TestKeyspaceSetHsetHdel(t *testing.T) {
	f := executor.NewFake(t)
	k := &testkit.Keyspace{
		Names:  []string{"s", "t", "h"},
		Values: map[string]string{"s": "old", "t": "old"},
		TTLs:   map[string]int64{"s": 100, "t": 100},
		Hashes: map[string][]testkit.Field{"h": {{Name: "a", Value: "1"}}},
	}
	k.Install(f)

	if r := do(f, "SET", "s", "new  \r\n", "KEEPTTL"); r.Value != "OK" || k.Values["s"] != "new  \r\n" || k.TTLs["s"] != 100 {
		t.Errorf("SET KEEPTTL = %v, value %q, TTL %d", r.Value, k.Values["s"], k.TTLs["s"])
	}
	if do(f, "SET", "t", "new"); do(f, "TTL", "t").Value != int64(-1) {
		t.Errorf("SET without KEEPTTL kept the TTL")
	}
	if r := do(f, "HSET", "h", "a", "2"); r.Value != int64(0) || k.Hashes["h"][0].Value != "2" {
		t.Errorf("HSET of an existing field = %v, %v", r.Value, k.Hashes["h"])
	}
	if r := do(f, "HSET", "h", "b", "3"); r.Value != int64(1) || len(k.Hashes["h"]) != 2 {
		t.Errorf("HSET of a new field = %v, %v", r.Value, k.Hashes["h"])
	}
	if r := do(f, "HDEL", "h", "a", "zz"); r.Value != int64(1) || len(k.Hashes["h"]) != 1 {
		t.Errorf("HDEL = %v, %v", r.Value, k.Hashes["h"])
	}
	if do(f, "HDEL", "h", "b"); do(f, "TYPE", "h").Value != "none" || len(k.Names) != 2 {
		t.Errorf("an emptied hash is not gone: names %v", k.Names)
	}
	if r := do(f, "HSET", "s", "a", "1"); r.Err == nil {
		t.Errorf("HSET on a string = %v, want WRONGTYPE", r.Value)
	}
}

// The collection writes of ticket 17 answer with Redis's semantics.
func TestKeyspaceCollectionWrites(t *testing.T) {
	f := executor.NewFake(t)
	k := &testkit.Keyspace{
		Names: []string{"l", "s", "z"},
		Lists: map[string][]string{"l": {"a", "b", "a", "c"}},
		Sets:  map[string][]string{"s": {"x", "y"}},
		ZSets: map[string][]testkit.ZMember{"z": {{Member: "m", Score: "1"}, {Member: "n", Score: "2"}}},
	}
	k.Install(f)

	// Lists.
	if r := do(f, "LINDEX", "l", 2); r.Value != "a" {
		t.Errorf("LINDEX l 2 = %v", r.Value)
	}
	if r := do(f, "LINDEX", "l", 9); r.Value != nil || r.Err != nil {
		t.Errorf("LINDEX out of range = %+v", r)
	}
	if r := do(f, "LSET", "l", 9, "x"); r.Err == nil || r.Err.Error() != "ERR index out of range" {
		t.Errorf("LSET out of range = %+v", r)
	}
	if r := do(f, "LSET", "nope", 0, "x"); r.Err == nil || r.Err.Error() != "ERR no such key" {
		t.Errorf("LSET of a missing key = %+v", r)
	}
	if r := do(f, "LSET", "l", 2, "T"); r.Value != "OK" || fmt.Sprint(k.Lists["l"]) != "[a b T c]" {
		t.Errorf("LSET = %v, %v", r.Value, k.Lists["l"])
	}
	if r := do(f, "LREM", "l", 1, "a"); r.Value != int64(1) || fmt.Sprint(k.Lists["l"]) != "[b T c]" {
		t.Errorf("LREM 1 a = %v, %v", r.Value, k.Lists["l"])
	}
	if r := do(f, "RPUSH", "l", "d", "e"); r.Value != int64(5) || fmt.Sprint(k.Lists["l"]) != "[b T c d e]" {
		t.Errorf("RPUSH = %v, %v", r.Value, k.Lists["l"])
	}
	if r := do(f, "RPUSH", "newl", "v"); r.Value != int64(1) || !contains(k.Names, "newl") || k.TypeOf("newl") != "list" {
		t.Errorf("RPUSH of a new key = %v, names %v", r.Value, k.Names)
	}
	if r := do(f, "LREM", "newl", 1, "v"); r.Value != int64(1) || contains(k.Names, "newl") {
		t.Errorf("LREM of the last item = %v, names %v: an empty list is gone", r.Value, k.Names)
	}
	if r := do(f, "RPUSH", "s", "v"); r.Err == nil {
		t.Errorf("RPUSH onto a set = %+v, want WRONGTYPE", r)
	}

	// Sets.
	if r := do(f, "SADD", "s", "y", "w"); r.Value != int64(1) || fmt.Sprint(k.Sets["s"]) != "[x y w]" {
		t.Errorf("SADD = %v, %v", r.Value, k.Sets["s"])
	}
	if r := do(f, "SREM", "s", "x", "nope"); r.Value != int64(1) || fmt.Sprint(k.Sets["s"]) != "[y w]" {
		t.Errorf("SREM = %v, %v", r.Value, k.Sets["s"])
	}
	do(f, "SADD", "news", "m")
	if k.TypeOf("news") != "set" || !contains(k.Names, "news") {
		t.Errorf("SADD of a new key: type %s, names %v", k.TypeOf("news"), k.Names)
	}

	// Sorted sets.
	if r := do(f, "ZADD", "z", "XX", "5", "m"); r.Value != int64(0) || fmt.Sprint(k.ZSets["z"]) != "[{n 2} {m 5}]" {
		t.Errorf("ZADD XX = %v, %v", r.Value, k.ZSets["z"])
	}
	if r := do(f, "ZADD", "z", "XX", "5", "ghost"); r.Value != int64(0) || len(k.ZSets["z"]) != 2 {
		t.Errorf("ZADD XX of a missing member = %v, %v", r.Value, k.ZSets["z"])
	}
	if r := do(f, "ZADD", "z", "NX", "9", "m"); r.Value != int64(0) || fmt.Sprint(k.ZSets["z"]) != "[{n 2} {m 5}]" {
		t.Errorf("ZADD NX of an existing member = %v, %v", r.Value, k.ZSets["z"])
	}
	if r := do(f, "ZADD", "z", "-inf", "o"); r.Value != int64(1) || fmt.Sprint(k.ZSets["z"]) != "[{o -inf} {n 2} {m 5}]" {
		t.Errorf("ZADD = %v, %v (rank order: by score, then member)", r.Value, k.ZSets["z"])
	}
	if r := do(f, "ZADD", "z", "junk", "p"); r.Err == nil || r.Err.Error() != "ERR value is not a valid float" {
		t.Errorf("ZADD junk = %+v", r)
	}
	if r := do(f, "ZSCORE", "z", "m"); r.Value != "5" {
		t.Errorf("ZSCORE m = %v", r.Value)
	}
	if r := do(f, "ZSCORE", "z", "ghost"); r.Value != nil || r.Err != nil {
		t.Errorf("ZSCORE of a missing member = %+v, want nil", r)
	}
	if r := do(f, "ZREM", "z", "n", "ghost"); r.Value != int64(1) || len(k.ZSets["z"]) != 2 {
		t.Errorf("ZREM = %v, %v", r.Value, k.ZSets["z"])
	}
	do(f, "ZADD", "newz", "1", "a")
	if k.TypeOf("newz") != "zset" || !contains(k.Names, "newz") {
		t.Errorf("ZADD of a new key: type %s", k.TypeOf("newz"))
	}

	// SET NX and XX.
	if r := do(f, "SET", "l", "x", "NX"); r.Value != nil || r.Err != nil || k.TypeOf("l") != "list" {
		t.Errorf("SET NX of an existing key = %+v, type %s", r, k.TypeOf("l"))
	}
	if r := do(f, "SET", "fresh", "x", "NX"); r.Value != "OK" || k.Values["fresh"] != "x" {
		t.Errorf("SET NX of a new key = %+v", r)
	}
	if r := do(f, "SET", "ghost", "x", "XX"); r.Value != nil || contains(k.Names, "ghost") {
		t.Errorf("SET XX of a missing key = %+v", r)
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
