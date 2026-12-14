//go:build integration

package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/redis/go-redis/v9"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/config"
	"github.com/VictorArsjad/tardis/internal/connection"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// BenchmarkNFR14_OpenKey reports how long opening a medium key of each data
// type takes (target < 200 ms on a LAN, NFR-14): Enter on the selected key,
// the value read, and the drawn value view; Esc (which sends nothing) puts
// the model back on the filtered keys list for the next iteration. The keys
// live in DB 0 under a t23: prefix and are UNLINKed in Cleanup: DB 0 is
// shared, so this never FLUSHDBs (see testkit/dbs.go). LIKE
// BenchmarkAC5_FirstPage, it reports and never gates (ADR-0004).
func BenchmarkNFR14_OpenKey(b *testing.B) {
	ctx := context.Background()
	const medium = 200 // elements; the string is 16 KiB. All well under the paging thresholds.
	for _, typ := range []string{"string", "hash", "list", "set", "zset", "stream"} {
		b.Run(typ, func(b *testing.B) {
			key := "t23:nfr14:" + typ
			c := rawClient(b, 0)
			b.Cleanup(func() { c.Unlink(ctx, key) })
			switch typ {
			case "string":
				if err := c.Set(ctx, key, strings.Repeat("0123456789abcdef", 1024), 0).Err(); err != nil {
					b.Fatalf("seed %s: %v", key, err)
				}
			case "hash":
				args := make([]any, 0, 2*medium)
				for i := range medium {
					args = append(args, fmt.Sprintf("field:%03d", i), fmt.Sprintf("value:%03d", i))
				}
				if err := c.HSet(ctx, key, args...).Err(); err != nil {
					b.Fatalf("seed %s: %v", key, err)
				}
			case "list":
				args := make([]any, 0, medium)
				for i := range medium {
					args = append(args, fmt.Sprintf("item:%03d", i))
				}
				if err := c.RPush(ctx, key, args...).Err(); err != nil {
					b.Fatalf("seed %s: %v", key, err)
				}
			case "set":
				args := make([]any, 0, medium)
				for i := range medium {
					args = append(args, fmt.Sprintf("member:%03d", i))
				}
				if err := c.SAdd(ctx, key, args...).Err(); err != nil {
					b.Fatalf("seed %s: %v", key, err)
				}
			case "zset":
				p := c.Pipeline()
				for i := range medium {
					p.ZAdd(ctx, key, redis.Z{Score: float64(i), Member: fmt.Sprintf("member:%03d", i)})
				}
				if _, err := p.Exec(ctx); err != nil {
					b.Fatalf("seed %s: %v", key, err)
				}
			case "stream":
				p := c.Pipeline()
				for i := range medium {
					p.XAdd(ctx, &redis.XAddArgs{Stream: key, Values: map[string]any{"f": fmt.Sprintf("v%03d", i)}})
				}
				if _, err := p.Exec(ctx); err != nil {
					b.Fatalf("seed %s: %v", key, err)
				}
			}
			if got, err := c.Type(ctx, key).Result(); err != nil || got != typ {
				b.Fatalf("seeded %s as type %q (%v)", key, got, err)
			}

			// The options tardis itself dials with, pointed at the test
			// server (as realApp does); the keypress helpers only call
			// t.Helper(), so a zero testing.T drives them here.
			ft := &testing.T{}
			opts, err := connection.Options(config.Config{})
			if err != nil {
				b.Fatal(err)
			}
			opts.Addr = testkit.Server(b, testkit.EnvRedis)
			ex := executor.NewRedis(redis.NewClient(opts))
			b.Cleanup(func() { ex.Close() })
			testkit.Guard(b, ex)
			testkit.GuardValueReads(b, ex)
			var m tea.Model = app.New(ex, app.Options{Addr: "bench", Clock: noTick})
			m, _ = run(ft, m, tea.WindowSizeMsg{Width: 120, Height: 30})
			m, _ = run(ft, m, m.Init()())
			m = filterTo(ft, m, key)

			// One untimed open proves the navigation the loop relies on.
			m = press(ft, m, "enter")
			if !strings.Contains(screen(m), key) {
				b.Fatalf("open did not show %s:\n%s", key, screen(m))
			}
			m = press(ft, m, "esc")
			if !strings.Contains(screen(m), key) {
				b.Fatalf("back on the keys list the filtered key is gone:\n%s", screen(m))
			}

			b.ResetTimer()
			for b.Loop() {
				m = press(ft, m, "enter")
				_ = m.View()
				m = press(ft, m, "esc")
			}
		})
	}
}
