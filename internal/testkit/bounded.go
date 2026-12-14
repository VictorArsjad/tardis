package testkit

import (
	"strings"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// UnboundedReadsIn returns the display of every sent command that reads a
// whole value in one go: GET, HGETALL, SMEMBERS, LRANGE/ZRANGE ending at -1, or XRANGE/XREVRANGE without COUNT.
// The value readers never send these, even after a size check says "small",
// because the key may grow between the check and the read (VIEW-2, NFR-4,
// ADR-0003). It is not part of the suite-wide NFR-10 list: the raw prompt may
// still send GET.
func UnboundedReadsIn(recs []executor.Record) []string {
	var out []string
	for _, r := range recs {
		if r.Sent() && unboundedRead(r.Full()) {
			out = append(out, r.Display())
		}
	}
	return out
}

func unboundedRead(full string) bool {
	f := strings.Fields(full)
	if len(f) == 0 {
		return false
	}
	switch strings.ToUpper(f[0]) {
	case "GET", "HGETALL", "SMEMBERS":
		return true
	case "XRANGE", "XREVRANGE": // bounded only by COUNT n
		return len(f) < 6 || !strings.EqualFold(f[len(f)-2], "COUNT")
	case "LRANGE", "ZRANGE":
		for len(f) > 1 && strings.EqualFold(f[len(f)-1], "WITHSCORES") {
			f = f[:len(f)-1]
		}
		return len(f) >= 4 && f[len(f)-1] == "-1"
	}
	return false
}

// GuardValueReads fails the test at cleanup if ex was ever sent an unbounded
// value read. Call it in value-reader tests, next to Guard.
func GuardValueReads(t TB, ex executor.Executor) {
	t.Helper()
	t.Cleanup(func() {
		for _, v := range UnboundedReadsIn(ex.Records()) {
			t.Errorf("unbounded value read sent (VIEW-2): %s", v)
		}
	})
}
