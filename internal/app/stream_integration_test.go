//go:build integration

package app_test

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/redis/go-redis/v9"
)

func seedStream(t *testing.T, key string, n int) {
	t.Helper()
	ctx := context.Background()
	c := rawClient(t, 0)
	const batch = 5000
	for from := 0; from < n; from += batch {
		pipe := c.Pipeline()
		for i := from; i < min(from+batch, n); i++ {
			pipe.XAdd(ctx, &redis.XAddArgs{Stream: key, ID: fmt.Sprintf("%d-0", 1000+i), Values: []any{"n", i, "kind", "tick"}})
		}
		if _, err := pipe.Exec(ctx); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if got, _ := c.XLen(ctx, key).Result(); got != int64(n) {
		t.Fatalf("seeded %d entries, XLEN says %d", n, got)
	}
}

func rowsOf(top string) (first int) {
	if i := strings.Index(top, "rows "); i >= 0 {
		fmt.Sscanf(top[i:], "rows %d", &first)
	}
	return first
}

// AC-8, NFR-4: a 100k-entry stream opens with one bounded XRANGE and pages to
// its end and back (newest first) with flat memory. No "(" exclusive syntax is
// sent, so this runs on Redis 6.0 too.
func TestAC8_HundredThousandEntryStreamOpensAndPagesBothWaysWithFlatMemory(t *testing.T) {
	const n = 100_000
	key := valueKey(t, "T13", "big")
	seedStream(t, key, n)
	m, ex := realApp(t, 0)
	m = resizeTo(t, m, 160, 30)
	m = filterTo(t, m, key)
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	m = press(t, m, "enter")
	if top, _ := borders(m); !strings.Contains(top, "┬─ "+key+"  stream  XLEN 100000  rows 1–100  oldest first") {
		t.Fatalf("title = %q\n%s", top, screen(m))
	}
	if !strings.Contains(screen(m), "1000-0  n=0  kind=tick") {
		t.Errorf("first entry missing:\n%s", screen(m))
	}
	last := 1
	for page := 2; page <= n/100; page++ {
		m = press(t, m, "m")
		top, _ := borders(m)
		if first := rowsOf(top); first != last+100 {
			t.Fatalf("page %d did not advance by 100: %q after row %d", page, top, last)
		}
		last += 100
	}
	m = press(t, m, "m")
	if top, _ := borders(m); !strings.Contains(top, "rows 99901–100000") || !strings.Contains(top, "end of") {
		t.Errorf("past the last entry: %q", top)
	}
	m = press(t, m, "o")
	if top, _ := borders(m); !strings.Contains(top, "rows 1–100  newest first") || !strings.Contains(screen(m), "100999-0  n=99999  kind=tick") {
		t.Fatalf("newest first:\n%s", screen(m))
	}
	for range 50 {
		m = press(t, m, "m")
	}
	if top, _ := borders(m); !strings.Contains(top, "rows 5001–5100  newest first") || !strings.Contains(screen(m), "95999-0  n=94999  kind=tick") {
		t.Errorf("after 50 m, newest first:\n%s", screen(m))
	}
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	inuse := int64(after.HeapInuse) - int64(before.HeapInuse)
	t.Logf("a %d-entry stream, %d pages oldest first and 50 newest first: HeapInuse %+d KB, RSS %d KB", n, n/100, inuse>>10, rssKB())
	if inuse > 4<<20 {
		t.Errorf("memory grew with the key: HeapInuse %+d KB (limit 4096 KB)", inuse>>10)
	}
	for _, r := range ex.Records() {
		d := r.Display()
		if strings.Contains(d, key) && strings.HasPrefix(d, "X") && strings.Contains(d, "RANGE") && !strings.HasSuffix(d, "COUNT 100") {
			t.Errorf("unbounded stream read: %s", d)
		}
		if strings.Contains(d, " (") {
			t.Errorf("exclusive range syntax sent (Redis 6.0 lacks it): %s", d)
		}
	}
}

// VIEW-12 on a real server: the key is deleted while it is open and the next m
// says so and returns to the list.
func TestVIEW12_RealServerKeyDeletedWhileOpenIsGone(t *testing.T) {
	key := valueKey(t, "T13", "gone")
	seedStream(t, key, 250)
	m, _ := realApp(t, 0)
	m = filterTo(t, m, key)
	m = press(t, m, "enter")
	rawClient(t, 0).Unlink(context.Background(), key)
	m = press(t, m, "m")
	top, _ := borders(m)
	if !strings.Contains(top, "no longer exists") || !strings.Contains(top, "KEYS") {
		t.Errorf("border = %q\n%s", top, screen(m))
	}
}
