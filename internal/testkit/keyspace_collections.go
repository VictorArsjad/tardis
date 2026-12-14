package testkit

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// The collection writes of ticket 17 (LSET, LREM, RPUSH, SADD, SREM, ZADD,
// ZREM) and the read that checks them (LINDEX), with Redis's semantics: a
// reply counts what changed, a key that is emptied is gone, a key of another
// type is WRONGTYPE, and a new key is added to Names.

var (
	errIndexRange = errors.New("ERR index out of range")
	errNotFloat   = errors.New("ERR value is not a valid float")
	errSyntax     = errors.New("ERR syntax error")
	errNotInt     = errors.New("ERR value is not an integer or out of range")
)

func (k *Keyspace) installCollectionWrites(f *executor.Fake) {
	f.ScriptFunc("LINDEX", k.lindex)
	f.ScriptFunc("LSET", k.lset)
	f.ScriptFunc("LREM", k.lrem)
	f.ScriptFunc("RPUSH", k.rpush)
	f.ScriptFunc("SADD", k.sadd)
	f.ScriptFunc("SREM", k.srem)
	f.ScriptFunc("ZADD", k.zadd)
	f.ScriptFunc("ZREM", k.zrem)
	f.ScriptFunc("ZSCORE", k.zscore)
}

// kind checks that name is absent or of type typ: ok is false with the reply
// to send when it is another type.
func (k *Keyspace) kind(name, typ string) (executor.Reply, bool) {
	if k.has(name) && k.TypeOf(name) != typ {
		return executor.Reply{Err: errWrongType}, false
	}
	return executor.Reply{}, true
}

// touch adds name to Names when it is new.
func (k *Keyspace) touch(name string) {
	if !k.has(name) {
		k.Names = append(slices.Clone(k.Names), name)
	}
}

func (k *Keyspace) lindex(args []any) executor.Reply {
	l := k.Lists[fmt.Sprint(args[1])]
	i, err := strconv.Atoi(fmt.Sprint(args[2]))
	if err != nil {
		return executor.Reply{Err: errNotInt}
	}
	if i < 0 {
		i += len(l)
	}
	if i < 0 || i >= len(l) {
		return executor.Reply{}
	}
	return executor.Reply{Value: l[i]}
}

func (k *Keyspace) lset(args []any) executor.Reply {
	name := fmt.Sprint(args[1])
	if !k.has(name) {
		return executor.Reply{Err: errNoSuchKey}
	}
	if r, ok := k.kind(name, "list"); !ok {
		return r
	}
	l := slices.Clone(k.Lists[name])
	i, err := strconv.Atoi(fmt.Sprint(args[2]))
	if err != nil {
		return executor.Reply{Err: errNotInt}
	}
	if i < 0 {
		i += len(l)
	}
	if i < 0 || i >= len(l) {
		return executor.Reply{Err: errIndexRange}
	}
	l[i] = fmt.Sprint(args[3])
	k.Lists[name] = l
	return executor.Reply{Value: "OK"}
}

// lrem answers LREM key count element: count > 0 removes from the head, < 0
// from the tail, 0 all of them.
func (k *Keyspace) lrem(args []any) executor.Reply {
	name := fmt.Sprint(args[1])
	if !k.has(name) {
		return executor.Reply{Value: int64(0)}
	}
	if r, ok := k.kind(name, "list"); !ok {
		return r
	}
	count, err := strconv.Atoi(fmt.Sprint(args[2]))
	if err != nil {
		return executor.Reply{Err: errNotInt}
	}
	want := fmt.Sprint(args[3])
	l := slices.Clone(k.Lists[name])
	limit := count
	if limit < 0 {
		limit = -limit
	}
	removed := 0
	drop := func(i int) bool {
		if l[i] == want && (count == 0 || removed < limit) {
			removed++
			return true
		}
		return false
	}
	var keep []string
	if count >= 0 {
		for i := range l {
			if !drop(i) {
				keep = append(keep, l[i])
			}
		}
	} else {
		for i := len(l) - 1; i >= 0; i-- {
			if !drop(i) {
				keep = append(keep, l[i])
			}
		}
		slices.Reverse(keep)
	}
	k.Lists[name] = keep
	if len(keep) == 0 {
		k.remove(name)
	}
	return executor.Reply{Value: int64(removed)}
}

func (k *Keyspace) rpush(args []any) executor.Reply {
	name := fmt.Sprint(args[1])
	if r, ok := k.kind(name, "list"); !ok {
		return r
	}
	if len(args) < 3 {
		return executor.Reply{Err: errors.New("ERR wrong number of arguments for 'rpush' command")}
	}
	k.touch(name)
	if k.Lists == nil {
		k.Lists = map[string][]string{}
	}
	l := slices.Clone(k.Lists[name])
	for _, a := range args[2:] {
		l = append(l, fmt.Sprint(a))
	}
	k.Lists[name] = l
	return executor.Reply{Value: int64(len(l))}
}

func (k *Keyspace) sadd(args []any) executor.Reply {
	name := fmt.Sprint(args[1])
	if r, ok := k.kind(name, "set"); !ok {
		return r
	}
	if len(args) < 3 {
		return executor.Reply{Err: errors.New("ERR wrong number of arguments for 'sadd' command")}
	}
	k.touch(name)
	if k.Sets == nil {
		k.Sets = map[string][]string{}
	}
	s := slices.Clone(k.Sets[name])
	added := int64(0)
	for _, a := range args[2:] {
		if m := fmt.Sprint(a); !slices.Contains(s, m) {
			s = append(s, m)
			added++
		}
	}
	k.Sets[name] = s
	return executor.Reply{Value: added}
}

func (k *Keyspace) srem(args []any) executor.Reply {
	name := fmt.Sprint(args[1])
	if !k.has(name) {
		return executor.Reply{Value: int64(0)}
	}
	if r, ok := k.kind(name, "set"); !ok {
		return r
	}
	s := slices.Clone(k.Sets[name])
	n := int64(0)
	for _, a := range args[2:] {
		if i := slices.Index(s, fmt.Sprint(a)); i >= 0 {
			s = slices.Delete(s, i, i+1)
			n++
		}
	}
	k.Sets[name] = s
	if len(s) == 0 {
		k.remove(name)
	}
	return executor.Reply{Value: n}
}

// score is a sorted set score as Redis reads it: a float, "inf" and "-inf"
// included, NaN refused.
func score(s string) (float64, bool) {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) {
		return 0, false
	}
	return f, true
}

// zadd answers ZADD key [NX|XX] score member [score member ...]: the number of
// members added. The set stays in rank order: by score, then by member.
func (k *Keyspace) zadd(args []any) executor.Reply {
	name := fmt.Sprint(args[1])
	if r, ok := k.kind(name, "zset"); !ok {
		return r
	}
	i, nx, xx := 2, false, false
flags:
	for ; i < len(args); i++ {
		switch strings.ToUpper(fmt.Sprint(args[i])) {
		case "NX":
			nx = true
		case "XX":
			xx = true
		default:
			break flags
		}
	}
	rest := args[i:]
	if len(rest) == 0 || len(rest)%2 != 0 || nx && xx {
		return executor.Reply{Err: errSyntax}
	}
	for j := 0; j < len(rest); j += 2 {
		if _, ok := score(fmt.Sprint(rest[j])); !ok {
			return executor.Reply{Err: errNotFloat}
		}
	}
	z := slices.Clone(k.ZSets[name])
	added := int64(0)
	for j := 0; j < len(rest); j += 2 {
		sc, member := fmt.Sprint(rest[j]), fmt.Sprint(rest[j+1])
		at := slices.IndexFunc(z, func(m ZMember) bool { return m.Member == member })
		switch {
		case at >= 0 && nx, at < 0 && xx:
		case at >= 0:
			z[at].Score = sc
		default:
			z = append(z, ZMember{member, sc})
			added++
		}
	}
	if len(z) == 0 { // XX on nothing creates nothing
		return executor.Reply{Value: added}
	}
	slices.SortStableFunc(z, func(a, b ZMember) int {
		fa, _ := score(a.Score)
		fb, _ := score(b.Score)
		switch {
		case fa < fb:
			return -1
		case fa > fb:
			return 1
		}
		return strings.Compare(a.Member, b.Member)
	})
	k.touch(name)
	if k.ZSets == nil {
		k.ZSets = map[string][]ZMember{}
	}
	k.ZSets[name] = z
	return executor.Reply{Value: added}
}

func (k *Keyspace) zrem(args []any) executor.Reply {
	name := fmt.Sprint(args[1])
	if !k.has(name) {
		return executor.Reply{Value: int64(0)}
	}
	if r, ok := k.kind(name, "zset"); !ok {
		return r
	}
	z := slices.Clone(k.ZSets[name])
	n := int64(0)
	for _, a := range args[2:] {
		member := fmt.Sprint(a)
		if i := slices.IndexFunc(z, func(m ZMember) bool { return m.Member == member }); i >= 0 {
			z = slices.Delete(z, i, i+1)
			n++
		}
	}
	k.ZSets[name] = z
	if len(z) == 0 {
		k.remove(name)
	}
	return executor.Reply{Value: n}
}

// zscore answers ZSCORE key member: the score as written, nil for a member or
// key that is not there.
func (k *Keyspace) zscore(args []any) executor.Reply {
	member := fmt.Sprint(args[2])
	for _, m := range k.ZSets[fmt.Sprint(args[1])] {
		if m.Member == member {
			return executor.Reply{Value: m.Score}
		}
	}
	return executor.Reply{}
}
