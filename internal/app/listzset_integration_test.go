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

	tea "charm.land/bubbletea/v2"
	"github.com/redis/go-redis/v9"

	"github.com/VictorArsjad/tardis/internal/testkit"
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
	if top, _ := borders(m); !strings.Contains(top, "┬─ "+key+"  ") || !strings.Contains(top, fmt.Sprintf("%s %d  rows 1–1000", sizeCmd, n)) {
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
	// Each key is opened by its exact name in an app of its own: the order a
	// SCAN returns keys in is not guaranteed, so no position is assumed, and
	// the title says which key opened before any row is checked.
	open := func(key string) tea.Model {
		m, _ := realApp(t, 0)
		m = resizeTo(t, m, 99, 30) // narrow: the value pane alone, so a row is only its own cells
		m = filterTo(t, m, key)
		m = press(t, m, "enter")
		if top, _ := borders(m); !strings.HasPrefix(top, "╭─ "+key+"  ") {
			t.Fatalf("opened another key than %s:\n%s", key, screen(m))
		}
		return m
	}
	m := open(lk)
	for i, want := range [][]string{{"0", "first"}, {"1", `{"a":1}`}, {"2", "third"}} {
		if !hasCells(m, want...) {
			t.Errorf("list row %d %v missing:\n%s", i, want, screen(m))
		}
	}
	m = open(zk)
	// The server's own text, whatever its version writes (6.0 prints 1.1 as
	// 1.1000000000000001, 7.x as 1.1): read it over RESP2, as tardis does, and
	// expect exactly that, not a double printed again. 1e20 is "1e+20" for
	// every version, not 100000000000000000000.
	r2 := redis.NewClient(&redis.Options{Addr: testkit.Server(t, testkit.EnvRedis), Protocol: 2})
	t.Cleanup(func() { r2.Close() })
	raw, err := r2.Do(ctx, "ZRANGE", zk, 0, 9, "WITHSCORES").Slice()
	if err != nil || len(raw) != 10 {
		t.Fatalf("ZRANGE over RESP2 = %v, %v", raw, err)
	}
	scores := map[string]string{}
	for i := 0; i < len(raw); i += 2 {
		scores[fmt.Sprint(raw[i])] = fmt.Sprint(raw[i+1])
	}
	if scores["huge"] != "1e+20" {
		t.Errorf("the server says huge is %q", scores["huge"])
	}
	for member, score := range scores {
		if !hasCells(m, member, score) {
			t.Errorf("zset row %s %s missing:\n%s", member, score, screen(m))
		}
	}
}
