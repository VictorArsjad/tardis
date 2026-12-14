package guard

import (
	"strconv"
	"strings"

	"github.com/VictorArsjad/tardis/internal/msg"
)

// The reads whose reply grows with the data (VIEW-2, NFR-10) and the calls
// that block the server for as long as the caller asks. A whole-value read is
// never sent as typed: it is size-checked, and sent in its bounded form (the key
// may grow between the check and the read). A read that already names a small
// window is sent as typed.

const (
	pageBytes = 64 << 10 // a string over this is paged (VIEW-2)
	pageElems = 1000     // so is a collection over this many elements
	pageEnd   = pageElems - 1
	// streamPage is the COUNT of a stream read (the paged view's own).
	streamPage = 100
)

func sizeCheck(typed, args []string, c Check) Verdict {
	v := send(SizeCheck, typed, args)
	v.Check = &c
	return v
}

func cmd(words ...string) []string { return words }

// sized judges the whole-value reads. ok is false for a command that is not
// one of them (or has the wrong number of words: the server will say so).
func sized(name string, a []string) (Verdict, bool) {
	n := len(a)
	switch {
	case name == "GET" && n == 2:
		return sizeCheck(a, cmd("GETRANGE", a[1], "0", strconv.Itoa(pageBytes-1)),
			Check{Key: a[1], Cmds: [][]string{cmd("STRLEN", a[1])}, Limit: pageBytes, Unit: "bytes"}), true
	case (name == "HGETALL" || name == "HKEYS" || name == "HVALS") && n == 2:
		return sizeCheck(a, cmd("HSCAN", a[1], "0", "COUNT", strconv.Itoa(pageElems)),
			Check{Key: a[1], Cmds: [][]string{cmd("HLEN", a[1])}, Limit: pageElems, Unit: "fields"}), true
	case name == "SMEMBERS" && n == 2:
		return sizeCheck(a, cmd("SSCAN", a[1], "0", "COUNT", strconv.Itoa(pageElems)),
			Check{Key: a[1], Cmds: [][]string{cmd("SCARD", a[1])}, Limit: pageElems, Unit: "members"}), true
	case name == "HGET" && n == 3:
		return sizeCheck(a, a, Check{Key: a[1], Field: a[2], Cmds: [][]string{cmd("HSTRLEN", a[1], a[2])}, Limit: pageBytes, Unit: "bytes"}), true
	case name == "HMGET" && n >= 3:
		c := Check{Key: a[1], Limit: pageBytes, Unit: "bytes"}
		for _, f := range a[2:] {
			c.Cmds = append(c.Cmds, cmd("HSTRLEN", a[1], f))
		}
		return sizeCheck(a, a, c), true
	case name == "LINDEX" && n == 3:
		// A list has no length-of-element call: the key's own size, sampled
		// from one element, is a bound for every element.
		return sizeCheck(a, a, Check{Key: a[1], Cmds: [][]string{cmd("MEMORY", "USAGE", a[1], "SAMPLES", "1")}, Limit: pageBytes, Unit: "bytes"}), true
	case name == "LRANGE" && n == 4:
		return indexRange(a, "LLEN", "items")
	case (name == "ZREVRANGE" && n >= 4) || (name == "ZRANGE" && n >= 4 && !hasAny(a[4:], "BYSCORE", "BYLEX")):
		return indexRange(a, "ZCARD", "members")
	case name == "ZRANGE" && n >= 4, (name == "ZRANGEBYSCORE" || name == "ZREVRANGEBYSCORE" || name == "ZRANGEBYLEX" || name == "ZREVRANGEBYLEX") && n >= 4:
		return limitRange(a)
	case (name == "XRANGE" || name == "XREVRANGE") && n >= 4:
		return streamRange(a)
	case name == "XREAD":
		return streamRead(a)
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

func countCheck(a []string, size, unit string) Check {
	return Check{Key: a[1], Cmds: [][]string{cmd(size, a[1])}, Limit: pageElems, Unit: unit}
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
	if (s < 0) != (e < 0) && !(s >= 0 && e < 0) {
		return refuse(msg.RawListRange), true
	}
	if (s < 0) == (e < 0) && e-s < pageElems { // same sign: the window is e-s+1 wide
		return send(Allow, a, a), true
	}
	out := append([]string(nil), a...)
	out[3] = strconv.FormatInt(s+pageEnd, 10)
	return sizeCheck(a, out, countCheck(a, size, unit)), true
}

// limitRange is ZRANGE ... BYSCORE|BYLEX and the ZRANGEBY* family: a LIMIT of
// 1 to pageElems goes as typed; otherwise the LIMIT is set to pageElems.
func limitRange(a []string) (Verdict, bool) {
	out := append([]string(nil), a...)
	for i, w := range a {
		if i < 3 || !strings.EqualFold(w, "LIMIT") || i+2 >= len(a) {
			continue
		}
		if c, err := strconv.ParseInt(a[i+2], 10, 64); err == nil && c >= 1 && c <= pageElems {
			return send(Allow, a, a), true
		}
		out[i+2] = strconv.Itoa(pageElems)
		return sizeCheck(a, out, countCheck(a, "ZCARD", "members")), true
	}
	out = append(out, "LIMIT", "0", strconv.Itoa(pageElems))
	return sizeCheck(a, out, countCheck(a, "ZCARD", "members")), true
}

// streamRange is XRANGE/XREVRANGE k a b [COUNT n]: a COUNT up to pageElems goes
// as typed; otherwise the COUNT is the paged view's.
func streamRange(a []string) (Verdict, bool) {
	out := append([]string(nil), a...)
	for i := 4; i+1 < len(a); i++ {
		if !strings.EqualFold(a[i], "COUNT") {
			continue
		}
		if c, err := strconv.ParseInt(a[i+1], 10, 64); err == nil && c >= 1 && c <= pageElems {
			return send(Allow, a, a), true
		}
		out[i+1] = strconv.Itoa(streamPage)
		return sizeCheck(a, out, countCheck(a, "XLEN", "entries")), true
	}
	out = append(out, "COUNT", strconv.Itoa(streamPage))
	return sizeCheck(a, out, countCheck(a, "XLEN", "entries")), true
}

// streamRead is XREAD (without BLOCK, which was refused before): it always
// gets a COUNT, so it reads one page of each stream at most. The streams
// are the user's own and there is no single key to size, so there is no check.
func streamRead(a []string) (Verdict, bool) {
	for i := 1; i < len(a); i++ {
		switch strings.ToUpper(a[i]) {
		case "STREAMS":
			out := append(append([]string{a[0], "COUNT", strconv.Itoa(streamPage)}, a[1:i]...), a[i:]...)
			return send(Allow, a, out), true
		case "COUNT":
			if i+1 < len(a) {
				if c, err := strconv.ParseInt(a[i+1], 10, 64); err == nil && c >= 1 && c <= pageElems {
					return send(Allow, a, a), true
				}
				out := append([]string(nil), a...)
				out[i+1] = strconv.Itoa(streamPage)
				return send(Allow, a, out), true
			}
		}
	}
	return Verdict{}, false
}

// bounded judges the calls that are cheap only when their numbers are small:
// the SCAN family's COUNT, GETRANGE's span and MEMORY USAGE's SAMPLES.
func bounded(name string, a []string) (Verdict, bool) {
	switch {
	case scanFamily[name]:
		if scanBounded(name, a) {
			return send(Allow, a, a), true
		}
		return refuse(msg.RawCountUnbounded), true
	case name == "GETRANGE" || name == "SUBSTR":
		if len(a) == 4 && boundedRange(a[2], a[3]) {
			return send(Allow, a, a), true
		}
		return refuse(msg.RawRangeUnbounded), true
	case name == "MEMORY" && len(a) > 2 && strings.EqualFold(a[1], "USAGE"):
		switch {
		case len(a) == 3:
			return send(Allow, a, a), true
		case len(a) == 5 && strings.EqualFold(a[3], "SAMPLES"):
			if n, err := strconv.ParseInt(a[4], 10, 64); err == nil && n >= 1 && n <= 1000 {
				return send(Allow, a, a), true
			}
		}
		return refuse(msg.RawSamples), true
	}
	return Verdict{}, false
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

// scanFamily are the cursor commands: SCAN cursor, and HSCAN/SSCAN/ZSCAN key cursor.
var scanFamily = set("SCAN", "HSCAN", "SSCAN", "ZSCAN")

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
			if n, err := strconv.ParseInt(args[i], 10, 64); err != nil || n < 1 || n > maxScanCount {
				return false
			}
		}
	}
	return true
}
