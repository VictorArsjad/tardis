//go:build integration

package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// rawKey is a key of this test's own in DB 0 under t18:, unlinked in Cleanup
// through a raw client, never through the executor under test. DB 0 is shared
// and nothing here FLUSHDBs it.
func rawKey(t *testing.T, name string) string {
	t.Helper()
	key := "t18:" + name
	c := rawClient(t, 0)
	t.Cleanup(func() { c.Unlink(context.Background(), key) })
	return key
}

func TestRAW3_RealServerAllowlistedCommandsRenderLikeRedisCLI(t *testing.T) {
	ctx := context.Background()
	str, h, l := rawKey(t, "str"), rawKey(t, "hash"), rawKey(t, "list")
	c := rawClient(t, 0)
	if err := c.Set(ctx, str, "he\"llo\n", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if err := c.HSet(ctx, h, "name", "Ana", "plan", "pro").Err(); err != nil {
		t.Fatal(err)
	}
	if err := c.RPush(ctx, l, "a", "b").Err(); err != nil {
		t.Fatal(err)
	}
	m, ex := realApp(t, 0)
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"PING", []string{`"PONG"`}},
		{"TYPE " + str, []string{`"string"`}},
		{"STRLEN " + str, []string{"(integer) 7"}},
		{"GETRANGE " + str + " 0 3", []string{`"he\"l"`}},
		{"HLEN " + h, []string{"(integer) 2"}},
		{"LLEN " + l, []string{"(integer) 2"}},
		{"TTL " + str, []string{"(integer) -1"}},
		{"HSCAN " + h + " 0 COUNT 100", []string{`1) "0"`, `"name"`, `"Ana"`}},
		{"TYPE", []string{"(error) ERR wrong number of arguments"}},
		{"OBJECT ENCODING " + h, []string{"(error) "}}, // listpack on 7, ziplist on 6: only the shape is asserted below
	} {
		m = rawRun(t, m, tc.line)
		out := screen(m)
		if strings.HasPrefix(tc.line, "OBJECT") {
			if !strings.Contains(out, ": OBJECT ENCODING") || strings.Contains(out, "✗ not available") {
				t.Errorf("%s:\n%s", tc.line, out)
			}
			continue
		}
		for _, want := range append([]string{": " + tc.line}, tc.want...) {
			if !strings.Contains(out, want) {
				t.Errorf("%s: screen lacks %q:\n%s", tc.line, want, out)
			}
		}
	}
	if bad := executor.ForbiddenIn(ex.Records()); len(bad) != 0 {
		t.Errorf("forbidden: %v", bad)
	}
}

func TestRAW5_RealServerRefusedAndUnconfirmedCommandsNeverReachRedis(t *testing.T) {
	key := rawKey(t, "keep")
	c := rawClient(t, 0)
	if err := c.Set(context.Background(), key, "v", 0).Err(); err != nil {
		t.Fatal(err)
	}
	m, ex := realApp(t, 0)
	n := len(ex.Records())
	m = rawRun(t, m, "KEYS t18:*")
	if out := screen(m); !strings.Contains(out, "✗ KEYS scans") || !strings.Contains(out, "Try: SCAN 0 MATCH t18:* COUNT 200") {
		t.Errorf("KEYS:\n%s", out)
	}
	// A write and a DEL stop at their dialog; n cancels. FLUSHDB stops at the
	// type-back and Esc cancels (the type-back itself runs on the fake: no test
	// may FLUSHDB a shared database).
	for _, tc := range []struct{ line, want, cancel string }{
		{"SET " + key + " changed", "Confirm write", "n"},
		{"UNLINK " + key, "Confirm write", "n"},
		{"DEL " + key, "UNLINK " + key, "n"},
		{"FLUSHDB", "Type db0 to confirm", "esc"},
	} {
		m = rawRun(t, m, tc.line)
		m = settle(t, m)
		if out := screen(m); !strings.Contains(out, tc.want) {
			t.Errorf("%s:\n%s", tc.line, out)
		}
		m = press(t, m, tc.cancel)
	}
	for _, r := range ex.Records()[n:] {
		if r.Sent() && !r.Auto {
			t.Errorf("sent: %s", r.Display())
		}
	}
	if got, err := c.Get(context.Background(), key).Result(); err != nil || got != "v" {
		t.Errorf("the key was touched: %q %v", got, err)
	}
}

// RAW-2: Redis 7+ answers COMMAND DOCS and its names complete; Redis 6.0 has no
// COMMAND DOCS, errors, and the built-in list completes instead.
func TestRAW2_RealServerTabCompletesWithOrWithoutCommandDocs(t *testing.T) {
	m, ex := realApp(t, 0)
	m = press(t, m, ":", "h", "g", "e", "t", "a", "tab") // the first Tab: built-in list while the names load
	if hint := hintOf(m); hint != " :HGETALL█" {
		t.Errorf("first Tab = %q", hint)
	}
	var docs *executor.Record
	for _, r := range ex.Records() {
		if r.Display() == "COMMAND DOCS" {
			r := r
			docs = &r
		}
	}
	if docs == nil || !docs.Auto {
		t.Fatalf("COMMAND DOCS was not sent as an auto command: %+v", docs)
	}
	t.Logf("COMMAND DOCS: ok=%v err=%q items=%d", docs.OK(), docs.Err(), docs.Items)
	m = press(t, m, "ctrl+u", "z", "r", "e", "v", "r", "a", "n", "g", "e", "b", "y", "l", "tab")
	if hint := hintOf(m); hint != " :ZREVRANGEBYLEX█" {
		t.Errorf("second completion = %q", hint)
	}
	if !docs.OK() { // 6.0: not retried
		press(t, m, "esc", ":", "z", "tab")
		n := 0
		for _, r := range ex.Records() {
			if r.Display() == "COMMAND DOCS" {
				n++
			}
		}
		if n != 1 {
			t.Errorf("COMMAND DOCS sent %d times after a failure", n)
		}
	}
}

// realApp dials with RESP2 (the connection protocol): SCAN is a two-element
// array of the cursor and a nested list, INFO one bulk string.
func TestRAW3_RealServerScanAndInfoRenderSensiblyOverRESP2(t *testing.T) {
	a, b := rawKey(t, "scan:a"), rawKey(t, "scan:b")
	c := rawClient(t, 0)
	for _, k := range []string{a, b} {
		if err := c.Set(context.Background(), k, "v", 0).Err(); err != nil {
			t.Fatal(err)
		}
	}
	m, _ := realApp(t, 0)
	m = rawRun(t, m, "SCAN 0 MATCH t18:scan:* COUNT 1000")
	out := screen(m)
	if !strings.Contains(out, ": SCAN 0 MATCH t18:scan:* COUNT 1000") || !strings.Contains(out, `1) "`) || !strings.Contains(out, `2) 1) "t18:scan:`) {
		t.Errorf("SCAN:\n%s", out)
	}
	m = rawRun(t, m, "INFO server")
	out = screen(m)
	if !strings.Contains(out, "# Server") || !strings.Contains(out, "redis_version:") || strings.Contains(out, `\r\n`) {
		t.Errorf("INFO:\n%s", out)
	}
}
