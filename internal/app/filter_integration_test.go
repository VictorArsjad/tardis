//go:build integration

package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/redis/go-redis/v9"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/keys"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// filterSettle runs cmd and the messages it leads to, as the root model would.
func filterSettle(m keys.Model, cmd tea.Cmd) keys.Model {
	pending := []tea.Cmd{cmd}
	for len(pending) > 0 {
		c := pending[0]
		pending = pending[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case nil:
		case tea.BatchMsg:
			pending = append(pending, msg...)
		default:
			var next tea.Cmd
			m, next = m.Update(msg)
			pending = append(pending, next)
		}
	}
	return m
}

// AC-6b: on 1M keys, an exact name is answered by EXISTS before the SCAN
// walk, and the key is pinned at the top with its TYPE and TTL. The latency is
// logged, never asserted (ADR-0004).
func TestAC6b_ExactNameOnAMillionKeysPinsTheKeyAfterExists(t *testing.T) {
	seedMillion(t, 1_000_000)
	ctx := context.Background()
	c := rawClient(t, dbMillion)
	const name = "needle:ac6b"
	if err := c.HSet(ctx, name, "f", "v").Err(); err != nil {
		t.Fatal(err)
	}
	c.Expire(ctx, name, 2*time.Hour)

	ex := executor.NewRedis(redis.NewClient(&redis.Options{Addr: testkit.Server(t, testkit.EnvRedis), DB: dbMillion}))
	t.Cleanup(func() { ex.Close() })
	testkit.Guard(t, ex)

	m := keys.New(ex).Resize(100, 20)
	start := time.Now()
	m, cmd := m.SetFilter(name)
	m = filterSettle(m, cmd)
	t.Logf("EXISTS + wrapped SCAN + TYPE/TTL: %v", time.Since(start))

	var sent []string
	for _, r := range ex.Records() {
		if d := r.Display(); strings.HasPrefix(d, "EXISTS ") || strings.HasPrefix(d, "SCAN ") {
			sent = append(sent, d)
		}
	}
	if len(sent) < 2 || sent[0] != "EXISTS "+name || sent[1] != "SCAN 0 MATCH *"+name+"* COUNT 200" {
		t.Fatalf("trace = %v, want EXISTS before the wrapped SCAN", sent)
	}
	rows := strings.Split(ansi.Strip(m.View()), "\n")
	if row := rows[1]; !strings.Contains(row, name) || !strings.Contains(row, "hash") || !strings.Contains(row, "7200 (2h)") {
		t.Errorf("first row should pin the key with TYPE and TTL: %q", row)
	}
}
