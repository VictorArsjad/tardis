package testkit

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// The write commands of ticket 15, answered from the Keyspace with Redis's
// semantics: UNLINK, EXPIRE, PERSIST, RENAMENX and RENAME change Names, Types,
// TTLs and Values, so a test sees the rows and the header move after a write.

var errNoSuchKey = errors.New("ERR no such key")

func (k *Keyspace) installWrites(f *executor.Fake) {
	f.ScriptFunc("UNLINK", func(args []any) executor.Reply {
		n := int64(0)
		for _, a := range args[1:] {
			if k.has(fmt.Sprint(a)) {
				k.remove(fmt.Sprint(a))
				n++
			}
		}
		return executor.Reply{Value: n}
	})
	f.ScriptFunc("EXPIRE", func(args []any) executor.Reply {
		name := fmt.Sprint(args[1])
		secs, err := strconv.ParseInt(fmt.Sprint(args[2]), 10, 64)
		switch {
		case err != nil:
			return executor.Reply{Err: errors.New("ERR value is not an integer or out of range")}
		case !k.has(name):
			return executor.Reply{Value: int64(0)}
		case secs <= 0: // a TTL in the past deletes the key
			k.remove(name)
		default:
			k.setTTL(name, secs)
		}
		return executor.Reply{Value: int64(1)}
	})
	f.ScriptFunc("PERSIST", func(args []any) executor.Reply {
		name := fmt.Sprint(args[1])
		if t, ok := k.TTLs[name]; !k.has(name) || !ok || t < 0 {
			return executor.Reply{Value: int64(0)}
		}
		delete(k.TTLs, name)
		return executor.Reply{Value: int64(1)}
	})
	f.ScriptFunc("RENAMENX", func(args []any) executor.Reply {
		from, to := fmt.Sprint(args[1]), fmt.Sprint(args[2])
		switch {
		case !k.has(from):
			return executor.Reply{Err: errNoSuchKey}
		case k.has(to):
			return executor.Reply{Value: int64(0)}
		}
		k.move(from, to)
		return executor.Reply{Value: int64(1)}
	})
	f.ScriptFunc("SET", k.set)
	f.ScriptFunc("HSET", k.hset)
	f.ScriptFunc("HDEL", k.hdel)
	k.installCollectionWrites(f)
	f.ScriptFunc("RENAME", func(args []any) executor.Reply {
		from, to := fmt.Sprint(args[1]), fmt.Sprint(args[2])
		if !k.has(from) {
			return executor.Reply{Err: errNoSuchKey}
		}
		k.move(from, to)
		return executor.Reply{Value: "OK"}
	})
}

func (k *Keyspace) has(name string) bool { return slices.Contains(k.Names, name) }

// remove deletes name; TYPE and TTL then answer as for a gone key.
func (k *Keyspace) remove(name string) {
	k.Names = slices.DeleteFunc(slices.Clone(k.Names), func(n string) bool { return n == name })
	k.forget(name)
	k.setType(name, "none")
	k.setTTL(name, -2)
}

// forget drops everything the Keyspace holds about name besides its place in Names.
func (k *Keyspace) forget(name string) {
	delete(k.Types, name)
	delete(k.TTLs, name)
	delete(k.Values, name)
	delete(k.HLL, name)
	delete(k.Hashes, name)
	delete(k.Sets, name)
	delete(k.Lists, name)
	delete(k.ZSets, name)
	delete(k.Streams, name)
}

func (k *Keyspace) setType(name, typ string) {
	if k.Types == nil {
		k.Types = map[string]string{}
	}
	k.Types[name] = typ
}

func (k *Keyspace) setTTL(name string, secs int64) {
	if k.TTLs == nil {
		k.TTLs = map[string]int64{}
	}
	k.TTLs[name] = secs
}

// move renames from to to as RENAME does: to is overwritten and takes from's
// type, value and TTL (none if from had none). The new key keeps to's place
// in Names when it existed, otherwise it goes last.
func (k *Keyspace) move(from, to string) {
	typ, hasTyp := k.Types[from]
	ttl, hasTTL := k.TTLs[from]
	val, hasVal := k.Values[from]
	hll := k.HLL[from]
	hash, hasHash := k.Hashes[from]
	set, hasSet := k.Sets[from]
	list, hasList := k.Lists[from]
	zset, hasZSet := k.ZSets[from]
	stream, hasStream := k.Streams[from]
	existed := k.has(to)
	k.remove(from)
	k.forget(to)
	if !existed {
		k.Names = append(slices.Clone(k.Names), to)
	}
	if hasTyp {
		k.setType(to, typ)
	}
	if hasTTL {
		k.setTTL(to, ttl)
	}
	if hasVal {
		if k.Values == nil {
			k.Values = map[string]string{}
		}
		k.Values[to] = val
	}
	if hll {
		k.HLL[to] = true
	}
	if hasHash {
		k.Hashes[to] = hash
	}
	if hasSet {
		k.Sets[to] = set
	}
	if hasList {
		k.Lists[to] = list
	}
	if hasZSet {
		k.ZSets[to] = zset
	}
	if hasStream {
		k.Streams[to] = stream
	}
}

// set answers SET key value [KEEPTTL] [NX|XX]: the value replaces whatever the
// key held (a hash too, as in Redis) and the TTL is dropped unless KEEPTTL is
// given. NX sets only a key that is not there, XX only one that is; when it
// does not set, the reply is nil. The value is stored exactly as sent, so a
// test can compare bytes.
func (k *Keyspace) set(args []any) executor.Reply {
	name := fmt.Sprint(args[1])
	keep, nx, xx := false, false, false
	for _, a := range args[3:] {
		switch strings.ToUpper(fmt.Sprint(a)) {
		case "KEEPTTL":
			keep = true
		case "NX":
			nx = true
		case "XX":
			xx = true
		default:
			return executor.Reply{Err: errors.New("ERR syntax error")}
		}
	}
	existed := k.has(name)
	if nx && existed || xx && !existed {
		return executor.Reply{}
	}
	ttl, hadTTL := k.TTLs[name]
	k.forget(name)
	if !existed {
		k.Names = append(slices.Clone(k.Names), name)
	}
	if k.Values == nil {
		k.Values = map[string]string{}
	}
	k.Values[name] = fmt.Sprint(args[2])
	if keep && hadTTL && existed {
		k.setTTL(name, ttl)
	}
	return executor.Reply{Value: "OK"}
}

// hset answers HSET key field value [field value ...]: the number of fields
// that are new. A key of another type is WRONGTYPE.
func (k *Keyspace) hset(args []any) executor.Reply {
	name := fmt.Sprint(args[1])
	if len(args) < 4 || len(args)%2 != 0 {
		return executor.Reply{Err: errors.New("ERR wrong number of arguments for 'hset' command")}
	}
	if k.has(name) && k.TypeOf(name) != "hash" {
		return executor.Reply{Err: errWrongType}
	}
	if !k.has(name) {
		k.Names = append(slices.Clone(k.Names), name)
	}
	if k.Hashes == nil {
		k.Hashes = map[string][]Field{}
	}
	h := slices.Clone(k.Hashes[name])
	added := int64(0)
	for i := 2; i < len(args); i += 2 {
		field, val := fmt.Sprint(args[i]), fmt.Sprint(args[i+1])
		if j := slices.IndexFunc(h, func(f Field) bool { return f.Name == field }); j >= 0 {
			h[j].Value = val
		} else {
			h = append(h, Field{field, val})
			added++
		}
	}
	k.Hashes[name] = h
	return executor.Reply{Value: added}
}

// hdel answers HDEL key field [field ...]: the number removed. A hash left
// empty is gone, as in Redis.
func (k *Keyspace) hdel(args []any) executor.Reply {
	name := fmt.Sprint(args[1])
	if !k.has(name) {
		return executor.Reply{Value: int64(0)}
	}
	if k.TypeOf(name) != "hash" {
		return executor.Reply{Err: errWrongType}
	}
	h := slices.Clone(k.Hashes[name])
	n := int64(0)
	for _, a := range args[2:] {
		field := fmt.Sprint(a)
		if j := slices.IndexFunc(h, func(f Field) bool { return f.Name == field }); j >= 0 {
			h = slices.Delete(h, j, j+1)
			n++
		}
	}
	k.Hashes[name] = h
	if len(h) == 0 {
		k.remove(name)
	}
	return executor.Reply{Value: n}
}

var errWrongType = errors.New("WRONGTYPE Operation against a key holding the wrong kind of value")
