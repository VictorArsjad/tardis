package testkit

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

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
}
