//go:build integration

package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// writeKey is a string key of this test's own in DB 0 under the prefix t15:,
// set to value. Cleanup UNLINKs it through a raw client, never through the
// executor under test; DB 0 is shared and FLUSHDB is never used on it.
func writeKey(t *testing.T, c *redis.Client, test, suffix, value string) string {
	t.Helper()
	key := "t15:" + test + ":" + suffix
	if err := c.Set(context.Background(), key, value, 0).Err(); err != nil {
		t.Fatalf("seed: %v", err)
	}
	t.Cleanup(func() { c.Unlink(context.Background(), key) })
	return key
}

func TestEDIT2_UnlinkAgainstARealServer(t *testing.T) {
	c := rawClient(t, 0)
	key := writeKey(t, c, "EDIT2", "k", "v")
	m, _ := realApp(t, 0)
	m = filterTo(t, m, key)
	m = press(t, m, "d")
	if !hasDialog(m) {
		t.Fatalf("no dialog:\n%s", screen(m))
	}
	if n, _ := c.Exists(context.Background(), key).Result(); n != 1 {
		t.Fatal("the key went before y")
	}
	m = press(t, m, "y")
	if n, _ := c.Exists(context.Background(), key).Result(); n != 0 {
		t.Errorf("EXISTS = %d after UNLINK", n)
	}
	if strings.Contains(bodyText(m), key) {
		t.Errorf("the row stays:\n%s", screen(m))
	}
}

func TestEDIT6_ExpireAndPersistAgainstARealServer(t *testing.T) {
	ctx := context.Background()
	c := rawClient(t, 0)
	key := writeKey(t, c, "EDIT6", "k", "v")
	m, _ := realApp(t, 0)
	m = filterTo(t, m, key)

	m = press(t, m, "t", "1", "2", "0", "enter", "y")
	if d, _ := c.TTL(ctx, key).Result(); d <= 0 || d > 120*time.Second {
		t.Errorf("TTL = %v after EXPIRE 120", d)
	}
	if !strings.Contains(bodyText(m), "2m") {
		t.Errorf("the row does not show the new TTL:\n%s", screen(m))
	}

	m = press(t, m, "p", "y")
	if d, _ := c.TTL(ctx, key).Result(); d != -1 {
		t.Errorf("TTL = %v after PERSIST", d)
	}
	if !strings.Contains(bodyText(m), "-1 (none)") {
		t.Errorf("the row still shows a TTL:\n%s", screen(m))
	}

	if err := c.Expire(ctx, key, time.Hour).Err(); err != nil {
		t.Fatal(err)
	}
	press(t, m, "t", "enter", "y") // an empty input is PERSIST too
	if d, _ := c.TTL(ctx, key).Result(); d != -1 {
		t.Errorf("TTL = %v after an empty t input", d)
	}
}

func TestEDIT7_RenamenxAndRenameAgainstARealServer(t *testing.T) {
	ctx := context.Background()
	c := rawClient(t, 0)
	src := writeKey(t, c, "EDIT7", "src", "from-src")
	taken := writeKey(t, c, "EDIT7", "taken", "from-taken")
	free := "t15:EDIT7:free"
	t.Cleanup(func() { c.Unlink(ctx, free) })

	m, _ := realApp(t, 0)
	m = filterTo(t, m, src)

	// a free name: RENAMENX renames, and the row follows
	m = press(t, m, "r")
	m = press(t, m, strings.Split(free, "")...)
	m = press(t, m, "enter", "y")
	if v, err := c.Get(ctx, free).Result(); err != nil || v != "from-src" {
		t.Fatalf("GET %s = %q, %v", free, v, err)
	}
	if n, _ := c.Exists(ctx, src).Result(); n != 0 {
		t.Error("the old name is still there")
	}
	if s := bodyText(m); !strings.Contains(s, free) || strings.Contains(s, src) {
		t.Errorf("the row is not renamed:\n%s", screen(m))
	}

	// a taken name: RENAMENX answers 0, nothing changes until the second y
	m = press(t, m, "r")
	m = press(t, m, strings.Split(taken, "")...)
	m = press(t, m, "enter", "y")
	if !strings.Contains(strings.Join(dialogLines(m), "\n"), "(data loss)") {
		t.Fatalf("no overwrite dialog:\n%s", screen(m))
	}
	if v, _ := c.Get(ctx, taken).Result(); v != "from-taken" {
		t.Fatalf("%s changed before the second confirmation: %q", taken, v)
	}
	time.Sleep(350 * time.Millisecond) // the real clock: the dialog ignores y for its first 300 ms
	m = press(t, m, "y")
	if v, _ := c.Get(ctx, taken).Result(); v != "from-src" {
		t.Errorf("GET %s = %q after RENAME, want from-src", taken, v)
	}
	if n, _ := c.Exists(ctx, free).Result(); n != 0 {
		t.Error("the renamed key is still under its old name")
	}
	_ = m
}
