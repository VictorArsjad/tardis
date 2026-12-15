//go:build integration

package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/redis/go-redis/v9"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/config"
	"github.com/VictorArsjad/tardis/internal/connection"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// The 1M-key seed runs on every integration run (a few seconds on loopback:
// 100 pipelines of 10,000 SETs through a raw client). The databases come from
// testkit/dbs.go, where every integration test's database is listed: packages
// run in parallel against one server, so a FLUSHDB must never hit another's.
const (
	dbMillion = testkit.DBMillion
	dbTypes   = testkit.DBTypes
)

// rawClient is the test's own go-redis client. Seeding and cleanup go through
// it, never through the executor under test, so DEBUG/FLUSHDB can never be
// mistaken for something tardis sent (NFR-10).
func rawClient(t testkit.TB, db int) *redis.Client {
	t.Helper()
	c := redis.NewClient(&redis.Options{Addr: testkit.Server(t, testkit.EnvRedis), DB: db})
	t.Cleanup(func() { c.Close() })
	return c
}

func seedMillion(t testkit.TB, n int) {
	t.Helper()
	ctx := context.Background()
	c := rawClient(t, dbMillion)
	if err := c.FlushDB(ctx).Err(); err != nil {
		t.Fatalf("flush: %v", err)
	}
	t.Cleanup(func() { c.FlushDB(ctx) })
	const batch = 10000
	for i := 0; i < n; i += batch {
		p := c.Pipeline()
		for j := i; j < min(i+batch, n); j++ {
			p.Set(ctx, fmt.Sprintf("key:%07d", j), "v", 0)
		}
		if _, err := p.Exec(ctx); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if got, _ := c.DBSize(ctx).Result(); got != int64(n) {
		t.Fatalf("seeded %d keys, DBSIZE says %d", n, got)
	}
}

// realApp starts the root model on a real executor over database db and runs
// its Init chain (PING, then the first keys page) to completion.
func realApp(t *testing.T, db int) (tea.Model, *executor.Redis) {
	t.Helper()
	// The options tardis itself dials with (RESP2: replies are the server's
	// own text), pointed at the test server.
	opts, err := connection.Options(config.Config{DB: db})
	if err != nil {
		t.Fatal(err)
	}
	opts.Addr = testkit.Server(t, testkit.EnvRedis)
	ex := executor.NewRedis(redis.NewClient(opts))
	t.Cleanup(func() { ex.Close() })
	testkit.Guard(t, ex)
	testkit.GuardValueReads(t, ex) // the hash and string readers never send an unbounded read
	var m tea.Model = app.New(ex, app.Options{Addr: "test", DB: db, Clock: noTick})
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m, _ = run(t, m, m.Init()())
	return m, ex
}

func TestAC5_FirstPageAndMOnAMillionKeys(t *testing.T) {
	seedMillion(t, 1_000_000)
	start := time.Now()
	m, ex := realApp(t, dbMillion)
	first := time.Since(start)
	t.Logf("first page (PING + SCAN + TYPE/TTL pipeline + GETRANGE pipeline): %v", first)

	out := screen(m)
	if !strings.Contains(out, "key:") || !strings.Contains(out, "string") || !strings.Contains(out, "-1 (none)") {
		t.Fatalf("first page not on screen:\n%s", out)
	}
	scansSent := func() []string {
		var s []string
		for _, r := range ex.Records() {
			if strings.HasPrefix(r.Display(), "SCAN ") {
				s = append(s, r.Display())
			}
		}
		return s
	}
	if got := scansSent(); len(got) != 1 || got[0] != "SCAN 0 COUNT 200" {
		t.Fatalf("scans = %v", got)
	}

	m = press(t, m, "m", "m")
	got := scansSent()
	if len(got) != 3 || got[1] == "SCAN 0 COUNT 200" || got[2] == got[1] {
		t.Errorf("m should continue from the returned cursor: %v", got)
	}
	m = press(t, m, "G")
	if !strings.Contains(screen(m), "SCAN ") {
		t.Errorf("command bar should show the last SCAN:\n%s", screen(m))
	}
}

// AC-9 on a real server: a HyperLogLog is a string to TYPE, so only its
// "HYLL" header tells it apart.
func TestAC9_RealHyperLogLogListedAsUnsupported(t *testing.T) {
	ctx := context.Background()
	c := rawClient(t, dbTypes)
	c.FlushDB(ctx)
	t.Cleanup(func() { c.FlushDB(ctx) })
	c.Set(ctx, "plain", "hello", 0)
	c.HSet(ctx, "user:1", "name", "ada")
	c.PFAdd(ctx, "visitors", "a", "b")
	c.Set(ctx, "bin\xff\x00", "x", 0)
	c.Set(ctx, "ttl", "x", 2*time.Hour)

	m, _ := realApp(t, dbTypes)
	out := screen(m)
	if row := rowWith(out, "visitors"); !strings.Contains(row, "unsupported type") {
		t.Errorf("HLL row = %q\n%s", row, out)
	}
	for k, want := range map[string]string{"plain": "string", "user:1": "hash", `bin\xff\x00`: "string", "ttl": "7200 (2h)"} {
		if row := rowWith(out, k); !strings.Contains(row, want) {
			t.Errorf("row %s = %q, want %q", k, row, want)
		}
	}
}

// BenchmarkAC5_FirstPage reports how long the first keys page takes on a
// 1M-key database (target < 200 ms on a LAN, NFR-13). It reports, it never gates.
func BenchmarkAC5_FirstPage(b *testing.B) {
	seedMillion(b, 1_000_000)
	ex := executor.NewRedis(redis.NewClient(&redis.Options{Addr: testkit.Server(b, testkit.EnvRedis), DB: dbMillion}))
	defer ex.Close()
	b.ResetTimer()
	for b.Loop() {
		var m tea.Model = app.New(ex, app.Options{Addr: "bench", DB: dbMillion, Clock: noTick})
		ping := m.Init()().(tea.BatchMsg)[0] // the header refresh is not timed
		m, c := m.Update(ping())
		if msg := c(); msg != nil { // SCAN + TYPE/TTL + GETRANGE
			m.Update(msg)
		}
	}
}
