//go:build integration

package app_test

import (
	"context"
	"strings"
	"testing"
	"time"
)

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

	m, ex := realApp(t, dbMillion) // the unfiltered first page is already loaded

	start := time.Now()
	m = press(t, m, "/")
	for _, r := range name {
		m = press(t, m, string(r))
	}
	m = press(t, m, "enter")
	t.Logf("/ + name + Enter: EXISTS + wrapped SCAN + TYPE/TTL: %v", time.Since(start))

	var sent []string
	for _, r := range ex.Records() {
		if d := r.Display(); strings.HasPrefix(d, "EXISTS ") || strings.HasPrefix(d, "SCAN 0 MATCH") {
			sent = append(sent, d)
		}
	}
	if len(sent) < 2 || sent[0] != "EXISTS "+name || sent[1] != "SCAN 0 MATCH *"+name+"* COUNT 200" {
		t.Fatalf("trace = %v, want EXISTS before the wrapped SCAN", sent)
	}
	out := screen(m)
	row := ""
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "│") && strings.Contains(l, name+" ") {
			row = l
			break
		}
	}
	if !strings.Contains(row, "hash") || !strings.Contains(row, "7200 (2h)") {
		t.Errorf("the key should be pinned with TYPE and TTL: %q\n%s", row, out)
	}
	if strings.Contains(out, "key:0") {
		t.Errorf("the unfiltered page is still showing:\n%s", out)
	}
	if _, cmd := bars(m); !strings.Contains(cmd, " MATCH *"+name+"* COUNT 200") {
		t.Errorf("command bar = %q", cmd)
	}
}
