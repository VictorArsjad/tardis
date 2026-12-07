package guard_test

import (
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/guard"
)

func args(line string) []string { return strings.Fields(line) }

func TestRAW5_UntilGuardsLandOnlyTheAllowlistRuns(t *testing.T) {
	for _, line := range []string{
		"PING", "ping", "ECHO hi", "TYPE k", "TTL k", "PTTL k", "EXISTS a b", "STRLEN k", "HLEN k",
		"LLEN k", "SCARD k", "ZCARD k", "XLEN k", "DBSIZE", "INFO", "INFO memory", "TIME",
		"OBJECT ENCODING k", "object freq k", "OBJECT IDLETIME k", "MEMORY USAGE k",
		"GETRANGE k 0 100", "HGET h f", "HMGET h a b", "HEXISTS h f", "SISMEMBER s m",
		"ZSCORE z m", "ZRANK z m", "LINDEX l 0", "SCAN 0", "SCAN 0 MATCH a* COUNT 100",
		"HSCAN h 0", "SSCAN s 0", "ZSCAN z 0",
		"COMMAND DOCS get", "COMMAND INFO get", "COMMAND COUNT", "CLIENT GETNAME", "client id",
	} {
		if v := guard.Classify(args(line)); v.Kind != guard.Allow {
			t.Errorf("%q: %+v, want Allow", line, v)
		}
	}
}

func TestRAW5_EverythingElseIsRefusedUntilGuardsLand(t *testing.T) {
	for _, line := range []string{
		"SET k v", "GET k", "DEL k", "UNLINK k", "KEYS *", "FLUSHDB", "FLUSHALL", "HGETALL h",
		"SMEMBERS s", "LRANGE l 0 -1", "CONFIG GET maxmemory", "CONFIG SET maxmemory 1", "AUTH pw",
		"BLPOP l 0", "SUBSCRIBE c", "MONITOR", "EVAL x 0", "FOO", "OBJECT HELP", "OBJECT",
		"MEMORY DOCTOR", "COMMAND", "COMMAND DOCS", "COMMAND INFO", "CLIENT KILL x", "CLIENT",
		"GETRANGE k 0 -1", "GETRANGE k 0", "GETRANGE k 0 x", "GETRANGE k 0 1000000", "GETRANGE k -5 -1",
		"MEMORY", "DEBUG SLEEP 5", "SHUTDOWN",
	} {
		v := guard.Classify(args(line))
		if v.Kind != guard.Refuse || v.Reason == "" {
			t.Errorf("%q: %+v, want Refuse with a reason", line, v)
		}
	}
	if v := guard.Classify(nil); v.Kind != guard.Refuse {
		t.Errorf("no words: %+v", v)
	}
}

func TestRAW5_RefusalReasons(t *testing.T) {
	got := guard.Classify(args("SET k v")).Reason
	if got != "not available yet: raw commands are limited to read-only ones until guards land" {
		t.Errorf("reason = %q", got)
	}
	if r := guard.Classify(args("GETRANGE k 0 -1")).Reason; !strings.Contains(r, "GETRANGE") {
		t.Errorf("GETRANGE reason = %q", r)
	}
}
