package testkit

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// StreamEntry is one entry of a stream in Keyspace.Streams: an ID "ms-seq"
// and its fields in order. Entries are kept in ID order, oldest first.
type StreamEntry struct {
	ID     string
	Fields []Field
}

type streamID struct{ ms, seq uint64 }

func (a streamID) less(b streamID) bool { return a.ms < b.ms || (a.ms == b.ms && a.seq < b.seq) }

// parseStreamID reads an ID as XRANGE does: "ms-seq", or "ms" alone, whose
// missing sequence is seqDefault (0 for a start, max for an end).
func parseStreamID(s string, seqDefault uint64) (streamID, error) {
	msText, seqText, hasSeq := strings.Cut(s, "-")
	ms, err := strconv.ParseUint(msText, 10, 64)
	if err != nil {
		return streamID{}, errors.New("ERR Invalid stream ID specified as stream command argument")
	}
	if !hasSeq {
		return streamID{ms, seqDefault}, nil
	}
	seq, err := strconv.ParseUint(seqText, 10, 64)
	if err != nil {
		return streamID{}, errors.New("ERR Invalid stream ID specified as stream command argument")
	}
	return streamID{ms, seq}, nil
}

// streamBound is the start or end of a range: "-" and "+" are the ends of the
// stream. A "(" prefix (exclusive) is refused, as Redis 6.0 does: tardis
// never sends one, so it also works on 6.0.
func streamBound(arg any, seqDefault uint64) (streamID, error) {
	switch s := fmt.Sprint(arg); s {
	case "-":
		return streamID{}, nil
	case "+":
		return streamID{^uint64(0), ^uint64(0)}, nil
	default:
		return parseStreamID(s, seqDefault)
	}
}

func (k *Keyspace) installStreams(f *executor.Fake) {
	f.ScriptFunc("XLEN", func(args []any) executor.Reply {
		name := fmt.Sprint(args[1])
		if k.Types[name] == "none" {
			return executor.Reply{Value: int64(0)} // a gone key
		}
		return executor.Reply{Value: int64(len(k.Streams[name]))}
	})
	f.ScriptFunc("XRANGE", func(args []any) executor.Reply { return k.xrange(args, false) })
	f.ScriptFunc("XREVRANGE", func(args []any) executor.Reply { return k.xrange(args, true) })
}

// xrange answers XRANGE key start end [COUNT n] and, with rev, XREVRANGE key
// end start [COUNT n]: the entries with IDs in the inclusive range, oldest
// first (newest first for XREVRANGE), at most n of them.
func (k *Keyspace) xrange(args []any, rev bool) executor.Reply {
	lo, hi := args[2], args[3]
	if rev {
		lo, hi = hi, lo
	}
	from, err := streamBound(lo, 0)
	if err != nil {
		return executor.Reply{Err: err}
	}
	to, err := streamBound(hi, ^uint64(0))
	if err != nil {
		return executor.Reply{Err: err}
	}
	count := -1
	if len(args) >= 6 && strings.EqualFold(fmt.Sprint(args[4]), "COUNT") {
		count, _ = strconv.Atoi(fmt.Sprint(args[5]))
	}
	entries := k.Streams[fmt.Sprint(args[1])]
	out := []any{}
	for i := range entries {
		e := entries[i]
		if rev {
			e = entries[len(entries)-1-i]
		}
		if count >= 0 && len(out) >= count {
			break
		}
		id, _ := parseStreamID(e.ID, 0)
		if id.less(from) || to.less(id) {
			continue
		}
		fields := []any{}
		for _, fv := range e.Fields {
			fields = append(fields, fv.Name, fv.Value)
		}
		out = append(out, []any{e.ID, fields})
	}
	return executor.Reply{Value: out}
}
