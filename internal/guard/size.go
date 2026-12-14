package guard

import (
	"strconv"
	"strings"

	"github.com/VictorArsjad/tardis/internal/msg"
)

// The reads whose reply or work grows with the data, or with a number the user
// types (VIEW-2, NFR-4, NFR-10). The rule for a raw read, in this order:
//
//  1. the value's size can be asked for (STRLEN, HLEN, SCARD, ZCARD, LLEN, XLEN,
//     MEMORY USAGE ... SAMPLES 1): it is size-checked, and read in a bounded
//     form (the key may grow between the check and the read);
//  2. a number the user types (COUNT, a range, a key count) is capped, and an
//     absent one is added, so the reply has a bound the user can read;
//  3. when neither is possible the command is refused.
//
// A command that is none of these, and that the server does not flag as a
// write, runs as typed: its reply is bounded by what the user names (TTL, TYPE,
// HGET of one field after its HSTRLEN...). PFCOUNT is the accepted residual: it
// is `readonly`-flagged and its work is bounded by the HyperLogLog's fixed
// size (12 KB per key) times the keys named.

const (
	pageBytes = 64 << 10 // a string over this is paged (VIEW-2)
	pageElems = 1000     // so is a collection over this many elements
	pageEnd   = pageElems - 1
	// streamPage is the largest COUNT a raw XREAD may ask for.
	streamPage = 100
	// maxKeys is the most keys one raw command may name when each is size-checked.
	maxKeys = 20
	// maxFull is the largest COUNT of XINFO STREAM FULL.
	maxFull = 100
)

func sizeCheck(typed, args []string, c Check) Verdict {
	v := send(SizeCheck, typed, args)
	v.Check = &c
	return v
}

func cmd(words ...string) []string { return words }

func upper(s string) string { return strings.ToUpper(s) }

// rewrite judges the reads above. ok is false for a command that is none of
// them: the caller then goes on to the write check. The verdict is a Refuse, a
// SizeCheck, or an Allow whose Args are the bounded form to send (the caller
// turns it into a confirmation when the command is a write).
func rewrite(name string, a []string) (Verdict, bool) {
	n := len(a)
	switch name {
	case "GET":
		if n == 2 {
			c := Check{Key: a[1], Cmds: [][]string{cmd("STRLEN", a[1])}, Exists: cmd("EXISTS", a[1]), Limit: pageBytes, Unit: "bytes"}
			return sizeCheck(a, cmd("GETRANGE", a[1], "0", strconv.Itoa(pageBytes-1)), c), true
		}
	case "HGETALL", "HKEYS", "HVALS":
		if n == 2 {
			v := sizeCheck(a, cmd("HSCAN", a[1], "0", "COUNT", strconv.Itoa(pageElems)), countCheck(a[1], "HLEN", "fields"))
			v.Shape = map[string]Shape{"HGETALL": ShapeHGetAll, "HKEYS": ShapeHKeys, "HVALS": ShapeHVals}[name]
			return v, true
		}
	case "SMEMBERS":
		if n == 2 {
			v := sizeCheck(a, cmd("SSCAN", a[1], "0", "COUNT", strconv.Itoa(pageElems)), countCheck(a[1], "SCARD", "members"))
			v.Shape = ShapeSMembers
			return v, true
		}
	case "HGET":
		if n == 3 {
			return sizeCheck(a, a, Check{Key: a[1], Field: a[2], Cmds: [][]string{cmd("HSTRLEN", a[1], a[2])}, Limit: pageBytes, Unit: "bytes"}), true
		}
	case "HMGET":
		if n >= 3 {
			c := Check{Key: a[1], Limit: pageBytes, Unit: "bytes"}
			for _, f := range a[2:] {
				c.Cmds = append(c.Cmds, cmd("HSTRLEN", a[1], f))
			}
			return sizeCheck(a, a, c), true
		}
	case "LINDEX", "DUMP":
		// A list has no length-of-element call, and DUMP's reply is the whole
		// serialized value: the key's own size, sampled from one element, bounds both.
		if (name == "LINDEX" && n == 3) || (name == "DUMP" && n == 2) {
			return sizeCheck(a, a, Check{Key: a[1], Cmds: [][]string{cmd("MEMORY", "USAGE", a[1], "SAMPLES", "1")}, Limit: pageBytes, Unit: "bytes"}), true
		}
	case "BITCOUNT", "BITPOS":
		if n >= 2 { // O(N) in the string's length
			return sizeCheck(a, a, Check{Key: a[1], Cmds: [][]string{cmd("STRLEN", a[1])}, Limit: pageBytes, Unit: "bytes"}), true
		}
	case "LPOS":
		return lpos(a)
	case "LRANGE":
		if n == 4 {
			return indexRange(a, "LLEN", "items")
		}
	case "ZREVRANGE":
		if n >= 4 {
			return indexRange(a, "ZCARD", "members")
		}
	case "ZRANGE":
		if n >= 4 && !hasAny(a[4:], "BYSCORE", "BYLEX") {
			return indexRange(a, "ZCARD", "members")
		}
		if n >= 4 {
			return limitRange(a)
		}
	case "ZRANGEBYSCORE", "ZREVRANGEBYSCORE", "ZRANGEBYLEX", "ZREVRANGEBYLEX":
		if n >= 4 {
			return limitRange(a)
		}
	case "XRANGE", "XREVRANGE":
		if n >= 4 {
			return streamRange(a)
		}
	case "XREAD", "XREADGROUP":
		return streamRead(a)
	case "XINFO":
		return xinfo(a)
	case "XPENDING":
		return xpending(a)
	case "SRANDMEMBER", "ZRANDMEMBER", "HRANDFIELD":
		return randCount(a)
	case "GEOSEARCH", "GEOSEARCHSTORE", "GEORADIUS", "GEORADIUS_RO", "GEORADIUSBYMEMBER", "GEORADIUSBYMEMBER_RO":
		return geo(a)
	case "CLUSTER":
		if n >= 2 && upper(a[1]) == "GETKEYSINSLOT" {
			if n == 4 && inRange(a[3], 1, pageElems) {
				return send(Allow, a, a), true
			}
			return refuse(msg.RawCountRange), true
		}
	case "MGET":
		return multi(a, a[1:], "STRLEN", "bytes", pageBytes)
	case "SUNION", "SINTER", "SDIFF":
		return multi(a, a[1:], "SCARD", "members", pageElems)
	case "SUNIONSTORE", "SINTERSTORE", "SDIFFSTORE":
		if n >= 3 {
			return multi(a, a[2:], "SCARD", "members", pageElems)
		}
	case "SINTERCARD":
		return numKeys(a, 1, "SCARD")
	case "ZUNION", "ZINTER", "ZDIFF", "ZINTERCARD":
		return numKeys(a, 1, "ZCARD")
	case "ZUNIONSTORE", "ZINTERSTORE", "ZDIFFSTORE":
		return numKeys(a, 2, "ZCARD")
	case "ZRANGESTORE":
		if n >= 5 { // the source is copied whole when the range is wide
			return sizeCheck(a, a, countCheck(a[2], "ZCARD", "members")), true
		}
	case "GETRANGE", "SUBSTR":
		if n == 4 && boundedRange(a[2], a[3]) {
			return send(Allow, a, a), true
		}
		return refuse(msg.RawRangeUnbounded), true
	case "SCAN", "HSCAN", "SSCAN", "ZSCAN":
		if scanBounded(name, a) {
			return send(Allow, a, a), true
		}
		return refuse(msg.RawCountUnbounded), true
	case "MEMORY":
		if n > 2 && upper(a[1]) == "USAGE" {
			switch {
			case n == 3:
				return send(Allow, a, a), true
			case n == 5 && upper(a[3]) == "SAMPLES" && inRange(a[4], 1, 1000):
				return send(Allow, a, a), true
			}
			return refuse(msg.RawSamples), true
		}
	}
	return Verdict{}, false
}

func hasAny(words []string, any ...string) bool {
	for _, w := range words {
		for _, a := range any {
			if strings.EqualFold(w, a) {
				return true
			}
		}
	}
	return false
}

// inRange reports that s is a whole number from lo to hi.
func inRange(s string, lo, hi int64) bool {
	n, err := strconv.ParseInt(s, 10, 64)
	return err == nil && n >= lo && n <= hi
}

func countCheck(key, size, unit string) Check {
	return Check{Key: key, Cmds: [][]string{cmd(size, key)}, Limit: pageElems, Unit: unit}
}

// multi size-checks every key a command reads together: the sizes add up.
func multi(a, keys []string, size, unit string, limit int64) (Verdict, bool) {
	if len(keys) == 0 {
		return Verdict{}, false // the server refuses it
	}
	if len(keys) > maxKeys {
		return refuse(msg.RawTooManyKeys), true
	}
	c := Check{Key: keys[0], Limit: limit, Unit: unit}
	for _, k := range keys {
		c.Cmds = append(c.Cmds, cmd(size, k))
	}
	if len(keys) > 1 {
		c.Keys = keys
	}
	return sizeCheck(a, a, c), true
}

// numKeys is multi for the commands that give the number of keys first:
// SINTERCARD numkeys key..., ZUNION numkeys key..., ZUNIONSTORE dest numkeys key....
// The number must match the keys given, or the size could not be trusted.
func numKeys(a []string, at int, size string) (Verdict, bool) {
	if len(a) <= at+1 {
		return Verdict{}, false
	}
	k, err := strconv.Atoi(a[at])
	if err != nil || k < 1 || len(a) < at+1+k {
		return refuse(msg.RawNumKeys), true
	}
	return multi(a, a[at+1:at+1+k], size, "members", pageElems)
}

// lpos is LPOS key element [RANK r] [COUNT n] [MAXLEN m]: COUNT 0 means every
// match, and the scan is the length of the list.
func lpos(a []string) (Verdict, bool) {
	if len(a) < 3 {
		return Verdict{}, false
	}
	for i := 3; i+1 < len(a); i += 2 { // the options come in pairs
		if upper(a[i]) == "COUNT" && !inRange(a[i+1], 1, pageElems) {
			return refuse(msg.RawCountRange), true
		}
	}
	if len(a)%2 == 0 && upper(a[len(a)-1]) == "COUNT" { // COUNT with no number
		return refuse(msg.RawCountRange), true
	}
	return sizeCheck(a, a, countCheck(a[1], "LLEN", "items")), true
}

// randCount is SRANDMEMBER/ZRANDMEMBER/HRANDFIELD key [count ...]: a negative
// count repeats members, so its size is the number typed, not the data's.
func randCount(a []string) (Verdict, bool) {
	if len(a) >= 3 {
		if n, err := strconv.ParseInt(a[2], 10, 64); err == nil && (n > pageElems || n < -pageElems) {
			return refuse(msg.RawCountRange), true
		}
	}
	return send(Allow, a, a), true
}

// xinfo is XINFO STREAM key FULL [COUNT n]: FULL walks every entry unless COUNT is given.
func xinfo(a []string) (Verdict, bool) {
	if len(a) < 3 || upper(a[1]) != "STREAM" {
		return Verdict{}, false
	}
	for i := 3; i < len(a); i++ {
		if upper(a[i]) != "FULL" {
			continue
		}
		if len(a) == i+3 && upper(a[i+1]) == "COUNT" && inRange(a[i+2], 1, maxFull) {
			return send(Allow, a, a), true
		}
		return refuse(msg.RawXinfoFull), true
	}
	return send(Allow, a, a), true
}

// xpending is XPENDING key group [[IDLE min] start end count [consumer]]: the
// summary form is small; the range form needs a COUNT.
func xpending(a []string) (Verdict, bool) {
	if len(a) <= 3 {
		return Verdict{}, false
	}
	i := 3
	if upper(a[i]) == "IDLE" {
		i += 2
	}
	if i+2 >= len(a) || !inRange(a[i+2], 1, pageElems) {
		return refuse(msg.RawPending), true
	}
	return send(Allow, a, a), true
}

// geo adds COUNT to a geo search that has none, and refuses a COUNT that is not
// from 1 to 1,000 (the result of an unbounded search is every member in range).
func geo(a []string) (Verdict, bool) {
	for i := 2; i < len(a); i++ {
		if upper(a[i]) != "COUNT" {
			continue
		}
		if i+1 < len(a) && inRange(a[i+1], 1, pageElems) {
			return send(Allow, a, a), true
		}
		return refuse(msg.RawCountRange), true
	}
	out := append(append([]string(nil), a...), "COUNT", strconv.Itoa(pageElems))
	return send(Allow, a, out), true
}

// indexRange is LRANGE/ZRANGE/ZREVRANGE k start stop: a window of at most
// pageElems elements goes as typed; a wider one (or one that runs to the end
// of the key) is cut to pageElems from its start, after a size check.
func indexRange(a []string, size, unit string) (Verdict, bool) {
	s, err1 := strconv.ParseInt(a[2], 10, 64)
	e, err2 := strconv.ParseInt(a[3], 10, 64)
	if err1 != nil || err2 != nil {
		return Verdict{}, false // the server refuses it
	}
	if s < 0 && e >= 0 {
		return refuse(msg.RawListRange), true
	}
	if (s < 0) == (e < 0) && e-s < pageElems { // same sign: the window is e-s+1 wide
		return send(Allow, a, a), true
	}
	out := append([]string(nil), a...)
	out[3] = strconv.FormatInt(s+pageEnd, 10)
	return sizeCheck(a, out, countCheck(a[1], size, unit)), true
}

// limitRange is ZRANGE ... BYSCORE|BYLEX and the ZRANGEBY* family: a LIMIT of
// 1 to pageElems goes as typed; otherwise the LIMIT is set to pageElems.
func limitRange(a []string) (Verdict, bool) {
	out := append([]string(nil), a...)
	for i, w := range a {
		if i < 3 || !strings.EqualFold(w, "LIMIT") || i+2 >= len(a) {
			continue
		}
		if inRange(a[i+2], 1, pageElems) {
			return send(Allow, a, a), true
		}
		out[i+2] = strconv.Itoa(pageElems)
		return sizeCheck(a, out, countCheck(a[1], "ZCARD", "members")), true
	}
	out = append(out, "LIMIT", "0", strconv.Itoa(pageElems))
	return sizeCheck(a, out, countCheck(a[1], "ZCARD", "members")), true
}

// streamRange is XRANGE/XREVRANGE k a b [COUNT n]: a COUNT up to pageElems goes
// as typed. Otherwise the stream is size-checked and read with COUNT 1,000: a
// stream of 1,000 entries or fewer comes whole, a bigger one gets the dialog.
func streamRange(a []string) (Verdict, bool) {
	out := append([]string(nil), a...)
	for i := 4; i+1 < len(a); i++ {
		if !strings.EqualFold(a[i], "COUNT") {
			continue
		}
		if inRange(a[i+1], 1, pageElems) {
			return send(Allow, a, a), true
		}
		out[i+1] = strconv.Itoa(pageElems)
		return sizeCheck(a, out, countCheck(a[1], "XLEN", "entries")), true
	}
	out = append(out, "COUNT", strconv.Itoa(pageElems))
	return sizeCheck(a, out, countCheck(a[1], "XLEN", "entries")), true
}

// streamOpts reads the options of XREAD and XREADGROUP where Redis does: from
// the front, each option and its values in turn, up to STREAMS. Words after
// STREAMS are key names and ids, whatever they are called. ok is false for
// anything that is not an option tardis knows: it is then refused, not guessed.
//
//	XREAD [COUNT n] [BLOCK ms] STREAMS key... id...
//	XREADGROUP GROUP g c [COUNT n] [BLOCK ms] [NOACK] STREAMS key... id...
func streamOpts(a []string, group bool) (count int, block bool, streams int, ok bool) {
	count = -1
	for i := 1; i < len(a); {
		switch upper(a[i]) {
		case "STREAMS":
			return count, block, i, true
		case "COUNT", "BLOCK":
			if i+1 >= len(a) {
				return 0, false, 0, false
			}
			if upper(a[i]) == "BLOCK" {
				block = true
			} else {
				count = i + 1
			}
			i += 2
		case "GROUP":
			if !group || i+2 >= len(a) {
				return 0, false, 0, false
			}
			i += 3
		case "NOACK":
			if !group {
				return 0, false, 0, false
			}
			i++
		default:
			return 0, false, 0, false
		}
	}
	return 0, false, 0, false
}

// streamRead bounds XREAD and XREADGROUP: COUNT is at most streamPage, and is
// added when missing. There is no size check: there may be several streams, and
// no single key to ask about. (Their BLOCK was refused before this.)
func streamRead(a []string) (Verdict, bool) {
	count, _, streams, ok := streamOpts(a, upper(a[0]) == "XREADGROUP")
	if !ok {
		return refuse(msg.RawStreamArgs), true
	}
	out := append([]string(nil), a...)
	switch {
	case count < 0:
		out = append(append(append([]string(nil), a[:streams]...), "COUNT", strconv.Itoa(streamPage)), a[streams:]...)
	case !inRange(a[count], 1, streamPage):
		out[count] = strconv.Itoa(streamPage)
	}
	return send(Allow, a, out), true
}

// boundedRange: a GETRANGE of under one page, counted forwards from a start.
func boundedRange(start, end string) bool {
	s, err1 := strconv.ParseInt(start, 10, 64)
	e, err2 := strconv.ParseInt(end, 10, 64)
	return err1 == nil && err2 == nil && s >= 0 && e >= s && e-s < pageBytes
}

// maxScanCount is the largest COUNT a SCAN-family call may ask for. Redis
// walks COUNT buckets in one blocking call and its default is 10.
const maxScanCount = 1000

// scanBounded reports that a SCAN-family call has its cursor, and that every
// COUNT in it is a whole number from 1 to maxScanCount. COUNT absent is fine.
func scanBounded(name string, args []string) bool {
	i := 2 // SCAN cursor [options]
	if name != "SCAN" {
		i = 3 // XSCAN key cursor [options]
	}
	if len(args) < i {
		return false
	}
	for ; i < len(args); i++ {
		switch strings.ToUpper(args[i]) {
		case "MATCH", "TYPE": // their value is a pattern or a type name, never an option
			i++
		case "COUNT":
			i++
			if i >= len(args) {
				return false
			}
			if !inRange(args[i], 1, maxScanCount) {
				return false
			}
		}
	}
	return true
}
