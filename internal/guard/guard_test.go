package guard_test

import (
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/guard"
)

var g guard.Guard

func args(line string) []string { return strings.Fields(line) }

func TestRAW5_UntilGuardsLandOnlyTheAllowlistRuns(t *testing.T) {
	for _, line := range []string{
		"PING", "ping", "ECHO hi", "TYPE k", "TTL k", "PTTL k", "EXISTS a b", "STRLEN k", "HLEN k",
		"LLEN k", "SCARD k", "ZCARD k", "XLEN k", "DBSIZE", "INFO", "INFO memory", "TIME",
		"OBJECT ENCODING k", "object freq k", "OBJECT IDLETIME k", "MEMORY USAGE k",
		"GETRANGE k 0 100", "HEXISTS h f", "SISMEMBER s m",
		"ZSCORE z m", "ZRANK z m", "SCAN 0", "SCAN 0 MATCH a* COUNT 100",
		"HSCAN h 0", "SSCAN s 0", "ZSCAN z 0", "SCAN 0 COUNT 1", "scan 0 count 1000", "HSCAN h 0 MATCH a* COUNT 10 NOVALUES", "SCAN 0 MATCH COUNT COUNT 5",
		"MEMORY USAGE k", "COMMAND DOCS get hget",
		"COMMAND DOCS get", "COMMAND INFO get", "COMMAND COUNT", "CLIENT GETNAME", "client id",
	} {
		if v := g.Classify(args(line)); v.Kind != guard.Allow {
			t.Errorf("%q: %+v, want Allow", line, v)
		}
	}
}

func TestRAW5_EverythingElseIsRefusedUntilGuardsLand(t *testing.T) {
	for _, line := range []string{
		"SET k v", "GET k", "DEL k", "UNLINK k", "KEYS *", "FLUSHDB", "FLUSHALL", "HGETALL h",
		"SMEMBERS s", "LRANGE l 0 -1", "CONFIG GET maxmemory", "CONFIG SET maxmemory 1", "AUTH pw",
		"BLPOP l 0", "SUBSCRIBE c", "MONITOR", "EVAL x 0", "FOO", "OBJECT HELP", "OBJECT",
		"MEMORY DOCTOR", "COMMAND", "COMMAND DOCS",
		// A blocking or unbounded call hidden in an allowed command (the 18 review).
		"SCAN 0 COUNT 99999999", "scan 0 count 1000000", "HSCAN h 0 COUNT 1e9", "SCAN 0 COUNT 1001", "SCAN 0 COUNT 0",
		"SCAN 0 COUNT -1", "SCAN 0 COUNT", "SSCAN s 0 COUNT 5 COUNT 5000", "SCAN", "HSCAN h", "ZSCAN z",
		"MEMORY USAGE k SAMPLES 0", "OBJECT ENCODING k x", "OBJECT FREQ k k2", "CLIENT ID x", "CLIENT GETNAME x", "COMMAND COUNT x",
		// One element of any size: allowed once 19 size-checks them.
		"HGET h f", "HMGET h a b", "LINDEX l 0", "COMMAND INFO", "CLIENT KILL x", "CLIENT",
		"GETRANGE k 0 -1", "GETRANGE k 0", "GETRANGE k 0 x", "GETRANGE k 0 1000000", "GETRANGE k -5 -1",
		"MEMORY", "DEBUG SLEEP 5", "SHUTDOWN",
	} {
		v := g.Classify(args(line))
		if v.Kind != guard.Refuse || v.Reason == "" {
			t.Errorf("%q: %+v, want Refuse with a reason", line, v)
		}
	}
	if v := g.Classify(nil); v.Kind != guard.Refuse {
		t.Errorf("no words: %+v", v)
	}
}

func TestRAW5_RefusalReasons(t *testing.T) {
	got := g.Classify(args("SET k v")).Reason
	if got != "not available yet: raw commands are limited to read-only ones until guards land" {
		t.Errorf("reason = %q", got)
	}
	if r := g.Classify(args("GETRANGE k 0 -1")).Reason; !strings.Contains(r, "GETRANGE") {
		t.Errorf("GETRANGE reason = %q", r)
	}
	if r := g.Classify(args("GETRANGE k 0")).Reason; !strings.Contains(r, "GETRANGE") {
		t.Errorf("GETRANGE reason = %q", r)
	}
	if r := g.Classify(args("SCAN 0 COUNT 99999999")).Reason; !strings.Contains(r, "COUNT") {
		t.Errorf("SCAN reason = %q", r)
	}
}
