//go:build integration

package app_test

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// pagesFlat opens key (a list or sorted set of n elements, already seeded)
// and presses m `pages` times, checking that each window advances and that the
// heap in use does not grow with the key (VIEW-2, NFR-4), like the 5M-hash
// test. cmd is the read command the windows must use (LRANGE or ZRANGE).
func pagesFlat(t *testing.T, key, sizeCmd, readCmd string, n int) {
	t.Helper()
	const pages = 30
	m, ex := realApp(t, 0)
	m = resizeTo(t, m, 160, 30)
	m = filterTo(t, m, key)
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	m = press(t, m, "enter")
	if top, _ := borders(m); !strings.Contains(top, fmt.Sprintf("%s %d  rows 1–1000", sizeCmd, n)) {
		t.Fatalf("title = %q\n%s", top, screen(m))
	}
	last := 1
	for range pages {
		m = press(t, m, "m")
		top, _ := borders(m)
		i := strings.Index(top, "rows ")
		if i < 0 {
			t.Fatalf("page title = %q", top)
		}
		var first int
		fmt.Sscanf(top[i:], "rows %d", &first)
		if first != last+1000 {
			t.Fatalf("window did not advance by 1000: %q after row %d", top, last)
		}
		last = first
	}
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	const limit = 4 << 20
	inuse := int64(after.HeapInuse) - int64(before.HeapInuse)
	t.Logf("opened a %d-element key and pressed m %d times (row %d): HeapInuse %+d KB, RSS %d KB", n, pages, last, inuse>>10, rssKB())
	if inuse > limit {
		t.Errorf("memory grew with the key: HeapInuse %+d KB over %d pages (limit %d KB)", inuse>>10, pages, limit>>10)
	}
	reads := 0
	for _, r := range ex.Records() {
		f := strings.Fields(r.Display())
		if len(f) < 4 || !strings.Contains(r.Display(), key) {
			continue
		}
		if strings.EqualFold(f[0], readCmd) {
			reads++
			if f[len(f)-1] == "-1" || f[3] == "-1" {
				t.Errorf("an unbounded read of the big key: %s", r.Display())
			}
		}
	}
	if reads < pages+1 {
		t.Errorf("%d %ss for %d windows", reads, readCmd, pages+1)
	}
}

// VIEW-5, AC-10 for lists: a 1M-item list opens with one LRANGE 0 999 and
// pages with m, with flat memory.
func TestAC10_MillionItemListOpensAndPagesWithFlatMemory(t *testing.T) {
	const n, batch = 1_000_000, 10_000
	ctx := context.Background()
	key := valueKey(t, "T12L", "big")
	c := rawClient(t, 0)
	seeded := time.Now()
	for from := 0; from < n; from += batch {
		items := make([]any, 0, batch)
		for i := from; i < from+batch; i++ {
			items = append(items, "item:"+strconv.Itoa(i))
		}
		if err := c.RPush(ctx, key, items...).Err(); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if got, _ := c.LLen(ctx, key).Result(); got != n {
		t.Fatalf("seeded %d items, LLEN says %d", n, got)
	}
	t.Logf("seeded %d items in %v", n, time.Since(seeded).Round(time.Millisecond))
	pagesFlat(t, key, "LLEN", "LRANGE", n)
}

// VIEW-7, AC-10 for sorted sets.
func TestAC10_MillionMemberSortedSetOpensAndPagesWithFlatMemory(t *testing.T) {
	const n, batch = 1_000_000, 10_000
	ctx := context.Background()
	key := valueKey(t, "T12Z", "big")
	c := rawClient(t, 0)
	seeded := time.Now()
	for from := 0; from < n; from += batch {
		zs := make([]redis.Z, 0, batch)
		for i := from; i < from+batch; i++ {
			zs = append(zs, redis.Z{Score: float64(i), Member: "member:" + strconv.Itoa(i)})
		}
		if err := c.ZAdd(ctx, key, zs...).Err(); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if got, _ := c.ZCard(ctx, key).Result(); got != n {
		t.Fatalf("seeded %d members, ZCARD says %d", n, got)
	}
	t.Logf("seeded %d members in %v", n, time.Since(seeded).Round(time.Millisecond))
	pagesFlat(t, key, "ZCARD", "ZRANGE", n)
}

// A real server's list and sorted set show indexes, items, ranks and scores
// as written, whatever protocol the connection speaks (VIEW-5, VIEW-7).
func TestVIEW7_RealServerListAndSortedSetRows(t *testing.T) {
	ctx := context.Background()
	lk, zk := valueKey(t, "T12R", "l"), valueKey(t, "T12R", "z")
	c := rawClient(t, 0)
	c.RPush(ctx, lk, "first", `{"a": 1}`, "third")
	c.ZAdd(ctx, zk,
		redis.Z{Score: 1.1, Member: "low"}, redis.Z{Score: 2, Member: "two"},
		redis.Z{Score: 1e20, Member: "huge"}, redis.Z{Score: -3.5, Member: "neg"},
		redis.Z{Score: 1e-5, Member: "tiny"})
	m, _ := realApp(t, 0)
	m = resizeTo(t, m, 99, 30)      // narrow: the value pane alone, so a row is only its own cells
	m = filterTo(t, m, "t12:T12R:") // both keys: the list sorts first
	m = press(t, m, "enter")
	for i, want := range [][]string{{"0", "first"}, {"1", `{"a":1}`}, {"2", "third"}} {
		if !hasCells(m, want...) {
			t.Errorf("list row %d %v missing:\n%s", i, want, screen(m))
		}
	}
	m = press(t, m, "esc", "j", "enter")
	// The server's own text over RESP2 (the connection's protocol), not a
	// float printed again: 1e20 is "1e+20", not 100000000000000000000.
	for _, want := range [][]string{{"neg", "-3.5"}, {"low", "1.1"}, {"two", "2"}, {"huge", "1e+20"}, {"tiny", "0.00001"}} {
		if !hasCells(m, want...) {
			t.Errorf("zset row %v missing:\n%s", want, screen(m))
		}
	}
}
