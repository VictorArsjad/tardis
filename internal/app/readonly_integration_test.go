//go:build integration

package app_test

import (
	"context"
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

// realAppRO is realApp in read-only mode (--readonly), on database db.
func realAppRO(t *testing.T, db int) (tea.Model, *executor.Redis) {
	t.Helper()
	opts, err := connection.Options(config.Config{DB: db})
	if err != nil {
		t.Fatal(err)
	}
	opts.Addr = testkit.Server(t, testkit.EnvRedis)
	ex := executor.NewRedis(redis.NewClient(opts))
	t.Cleanup(func() { ex.Close() })
	testkit.Guard(t, ex)
	testkit.GuardValueReads(t, ex)
	var m tea.Model = app.New(ex, app.Options{Addr: "test", DB: db, Clock: noTick, ReadOnly: true})
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m, _ = run(t, m, m.Init()())
	return m, ex
}

// TestAC15_RealServerNothingChangesInReadOnlyMode is the real proof of AC-15:
// the read-only app, driven through every write key and raw writes, changes
// nothing on a real server. DB 0, keys under t20:, cleaned up through a raw
// client (never through the executor under test).
func TestAC15_RealServerNothingChangesInReadOnlyMode(t *testing.T) {
	ctx := context.Background()
	c := rawClient(t, 0)
	str, h := "t20:k", "t20:h"
	for _, k := range []string{str, h, "t20:new"} {
		c.Unlink(ctx, k)
		t.Cleanup(func() { c.Unlink(ctx, k) })
	}
	if err := c.Set(ctx, str, "v1", time.Hour).Err(); err != nil {
		t.Fatal(err)
	}
	if err := c.HSet(ctx, h, "name", "ada").Err(); err != nil {
		t.Fatal(err)
	}

	m, _ := realAppRO(t, 0)
	// Filter to our string key, then press every write key of the keys list.
	m = press(t, m, "/", "t", "2", "0", ":", "k", "enter")
	m = press(t, m, "d", "a", "t", "p", "r", "e")
	// Open it and press every write key of the value view.
	m = press(t, m, "enter", "e", "a", "d", "t", "p", "r")
	// The same in a hash's value view.
	m = press(t, m, "esc", "/", "t", "2", "0", ":", "h", "enter", "enter", "e", "a", "d", "t", "p", "r")
	// And the raw prompt.
	for _, line := range []string{"SET t20:k hacked", "DEL t20:k", "SET t20:new x", "FLUSHDB"} {
		m = rawRun(t, m, line)
	}

	if got, err := c.Get(ctx, str).Result(); err != nil || got != "v1" {
		t.Errorf("t20:k = %q, %v; want v1", got, err)
	}
	if ttl, err := c.TTL(ctx, str).Result(); err != nil || ttl <= 0 || ttl > time.Hour {
		t.Errorf("t20:k TTL = %v, %v; want (0, 1h] from the seed", ttl, err)
	}
	if got, err := c.HGetAll(ctx, h).Result(); err != nil || len(got) != 1 || got["name"] != "ada" {
		t.Errorf("t20:h = %v, %v; want map[name:ada] (the one seeded field)", got, err)
	}
	if n, err := c.Exists(ctx, "t20:new").Result(); err != nil || n != 0 {
		t.Errorf("t20:new exists = %d, %v; want 0", n, err)
	}
}
