//go:build integration

package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// AC-7, string and hash: edit, add and delete against a real server, in DB 0
// under the prefix t16:. Cleanup UNLINKs each key through a raw client; DB 0
// is shared and FLUSHDB is never used on it.
func editKey(t *testing.T, c *redis.Client, test string) string {
	t.Helper()
	key := "t16:" + test
	t.Cleanup(func() { c.Unlink(context.Background(), key) })
	return key
}

func TestAC7_EditAStringKeepsItsTTLAndTheBytes(t *testing.T) {
	ctx := context.Background()
	c := rawClient(t, 0)
	key := editKey(t, c, "str")
	if err := c.Set(ctx, key, "hello", time.Hour).Err(); err != nil {
		t.Fatal(err)
	}
	m, _ := realApp(t, 0)
	m = filterTo(t, m, key)
	m = press(t, m, "enter", "e")
	typed := " \r\n\ttab é日本  "
	m = paste(t, m, typed)
	m = ctrlS(t, m)
	time.Sleep(350 * time.Millisecond) // the real clock: the dialog ignores y for its first 300 ms
	if v, _ := c.Get(ctx, key).Result(); v != "hello" {
		t.Fatalf("the value changed before y: %q", v)
	}
	m = press(t, m, "y")
	if v, _ := c.Get(ctx, key).Result(); v != "hello"+typed {
		t.Errorf("GET = %q, want %q", v, "hello"+typed)
	}
	if d, _ := c.TTL(ctx, key).Result(); d <= 0 || d > time.Hour {
		t.Errorf("TTL = %v after SET KEEPTTL, want it kept", d)
	}
	if !strings.Contains(screen(m), "tab") {
		t.Errorf("the pane does not show the new value:\n%s", screen(m))
	}
}

func TestAC7_EditAddAndDeleteAHashFieldAgainstARealServer(t *testing.T) {
	ctx := context.Background()
	c := rawClient(t, 0)
	key := editKey(t, c, "hash")
	if err := c.HSet(ctx, key, "name", "Ada", "plan", "pro").Err(); err != nil {
		t.Fatal(err)
	}
	m, _ := realApp(t, 0)
	m = filterTo(t, m, key)
	m = press(t, m, "enter")

	// edit: the first row is name
	m = press(t, m, "e", "!")
	m = ctrlS(t, m)
	time.Sleep(350 * time.Millisecond) // the real clock: the dialog ignores y for its first 300 ms
	m = press(t, m, "y")
	if v, _ := c.HGet(ctx, key, "name").Result(); v != "Ada!" {
		t.Errorf("HGET name = %q", v)
	}

	// add
	m = press(t, m, "a", "c", "i", "t", "y", "enter", "P", "a", "r", "i", "s")
	m = ctrlS(t, m)
	time.Sleep(350 * time.Millisecond) // the real clock: the dialog ignores y for its first 300 ms
	m = press(t, m, "y")
	if v, _ := c.HGet(ctx, key, "city").Result(); v != "Paris" {
		t.Errorf("HGET city = %q", v)
	}
	if n, _ := c.HLen(ctx, key).Result(); n != 3 {
		t.Errorf("HLEN = %d, want 3", n)
	}
	if !strings.Contains(screen(m), "HLEN 3") {
		t.Errorf("the title does not show the new count:\n%s", screen(m))
	}

	// delete the selected row (the selection followed the added field)
	m = press(t, m, "d", "y")
	if n, _ := c.HLen(ctx, key).Result(); n != 2 {
		t.Errorf("HLEN = %d after HDEL, want 2", n)
	}
	if ok, _ := c.HExists(ctx, key, "city").Result(); ok {
		t.Error("the field is still there")
	}
}
