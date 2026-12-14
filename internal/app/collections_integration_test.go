//go:build integration

package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/redis/go-redis/v9"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// AC-7 for lists, sets and sorted sets, and the new-key wizard (ticket 17),
// against a real server in DB 0 under the prefix t17:. Cleanup UNLINKs each key
// through a raw client; DB 0 is shared and FLUSHDB is never used on it.

func t17Key(t *testing.T, c *redis.Client, test string) string {
	t.Helper()
	key := "t17:" + test
	ctx := context.Background()
	c.Unlink(ctx, key) // a run that was killed may have left it
	t.Cleanup(func() { c.Unlink(ctx, key) })
	return key
}

// confirm presses y after the real clock's grace period for a dialog that a
// reply or the editor opened.
func confirm(t *testing.T, m tea.Model) tea.Model {
	t.Helper()
	time.Sleep(350 * time.Millisecond)
	return press(t, m, "y")
}

func TestAC7_EditAddAndDeleteAListItemAgainstARealServer(t *testing.T) {
	ctx := context.Background()
	c := rawClient(t, 0)
	key := t17Key(t, c, "list")
	if err := c.RPush(ctx, key, "a", "b", "c").Err(); err != nil {
		t.Fatal(err)
	}
	m, _ := realApp(t, 0)
	m = filterTo(t, m, key)
	m = press(t, m, "enter")

	m = press(t, m, "j", "e", "!") // b → b!
	m = confirm(t, ctrlS(t, m))
	if got, _ := c.LRange(ctx, key, 0, -1).Result(); !slices.Equal(got, []string{"a", "b!", "c"}) {
		t.Errorf("after LSET: %v", got)
	}

	m = press(t, m, "a", "d")
	m = confirm(t, ctrlS(t, m))
	if got, _ := c.LRange(ctx, key, 0, -1).Result(); !slices.Equal(got, []string{"a", "b!", "c", "d"}) {
		t.Errorf("after RPUSH: %v", got)
	}
	if !strings.Contains(screen(m), "LLEN 4") {
		t.Errorf("the title does not show the new length:\n%s", screen(m))
	}
}

func TestAC7_DeletingAListItemRemovesTheSelectedIndexNotAnEarlierDuplicate(t *testing.T) {
	ctx := context.Background()
	c := rawClient(t, 0)
	key := t17Key(t, c, "listdup")
	if err := c.RPush(ctx, key, "x", "y", "x", "z").Err(); err != nil {
		t.Fatal(err)
	}
	m, _ := realApp(t, 0)
	m = filterTo(t, m, key)
	m = press(t, m, "enter", "j", "j", "d") // the second x
	m = confirm(t, m)
	got, _ := c.LRange(ctx, key, 0, -1).Result()
	if !slices.Equal(got, []string{"x", "y", "z"}) {
		t.Errorf("list = %v, want [x y z]: the first x must stay", got)
	}
	for _, v := range got {
		if strings.HasPrefix(v, "__tardis_del_") {
			t.Errorf("a tombstone is left: %v", got)
		}
	}
}

func TestAC7_AListItemThatMovedIsNotWrittenAgainstARealServer(t *testing.T) {
	ctx := context.Background()
	c := rawClient(t, 0)
	key := t17Key(t, c, "listmoved")
	if err := c.RPush(ctx, key, "a", "b", "c").Err(); err != nil {
		t.Fatal(err)
	}
	m, ex := realApp(t, 0)
	m = filterTo(t, m, key)
	m = press(t, m, "enter", "j") // b, index 1
	if err := c.LPush(ctx, key, "new").Err(); err != nil {
		t.Fatal(err)
	}
	n := len(ex.Records())
	m = press(t, m, "d")
	// The flash is cut to the room the border has at 100 columns, so the safety
	// property is read from the trace: nothing that writes was sent.
	for _, sent := range redisSentAfter(ex, n) {
		if w, _, _ := strings.Cut(sent, " "); slices.Contains([]string{"LSET", "LREM", "MULTI", "EXEC"}, w) {
			t.Errorf("sent %q after the item moved: %v", sent, redisSentAfter(ex, n))
		}
	}
	if hasDialog(m) || !strings.Contains(screen(m), "item chan") { // what survives the cut
		t.Errorf("screen:\n%s", screen(m))
	}
	if got, _ := c.LRange(ctx, key, 0, -1).Result(); !slices.Equal(got, []string{"new", "a", "b", "c"}) {
		t.Errorf("list = %v", got)
	}
}

func TestAC7_EditAddAndDeleteASetMemberAgainstARealServer(t *testing.T) {
	ctx := context.Background()
	c := rawClient(t, 0)
	key := t17Key(t, c, "set")
	if err := c.SAdd(ctx, key, "red").Err(); err != nil {
		t.Fatal(err)
	}
	m, _ := realApp(t, 0)
	m = filterTo(t, m, key)
	m = press(t, m, "enter")

	// edit red → red!: SREM + SADD in one MULTI
	m = press(t, m, "e", "!")
	m = confirm(t, ctrlS(t, m))
	if got, _ := c.SMembers(ctx, key).Result(); !slices.Equal(got, []string{"red!"}) {
		t.Fatalf("members = %v after the edit", got)
	}

	m = press(t, m, "a", "g", "r", "e", "e", "n")
	m = confirm(t, ctrlS(t, m))
	if ok, _ := c.SIsMember(ctx, key, "green").Result(); !ok {
		t.Error("green was not added")
	}
	if n, _ := c.SCard(ctx, key).Result(); n != 2 {
		t.Errorf("SCARD = %d", n)
	}

	m = press(t, m, "d", "y") // the selected member: the one added
	if ok, _ := c.SIsMember(ctx, key, "green").Result(); ok {
		t.Error("green is still there")
	}
	if n, _ := c.SCard(ctx, key).Result(); n != 1 {
		t.Errorf("SCARD = %d after SREM, want 1", n)
	}
}

func TestAC7_EditAddAndDeleteASortedSetMemberAgainstARealServer(t *testing.T) {
	ctx := context.Background()
	c := rawClient(t, 0)
	key := t17Key(t, c, "zset")
	if err := c.ZAdd(ctx, key, redis.Z{Score: 1, Member: "ada"}, redis.Z{Score: 2, Member: "bob"}).Err(); err != nil {
		t.Fatal(err)
	}
	m, _ := realApp(t, 0)
	m = filterTo(t, m, key)
	m = press(t, m, "enter")

	// ada's score 1 → inf, sent as typed.
	m = press(t, m, "e", "backspace", "i", "n", "f", "enter")
	m = press(t, m, "y")
	if s, _ := c.ZScore(ctx, key, "ada").Result(); s < 1e300 {
		t.Errorf("ZSCORE ada = %v, want +inf", s)
	}

	// add cy with score 5
	m = press(t, m, "a", "5", "enter", "c", "y")
	m = confirm(t, ctrlS(t, m))
	if s, err := c.ZScore(ctx, key, "cy").Result(); err != nil || s != 5 {
		t.Errorf("ZSCORE cy = %v, %v", s, err)
	}

	// delete the selected row: the added member
	m = press(t, m, "d", "y")
	if n, _ := c.ZCard(ctx, key).Result(); n != 2 {
		t.Errorf("ZCARD = %d after ZREM, want 2", n)
	}
	if _, err := c.ZScore(ctx, key, "cy").Result(); err == nil {
		t.Error("cy is still there")
	}
}

func TestEDIT5_TheWizardCreatesAKeyOfEachTypeAgainstARealServer(t *testing.T) {
	ctx := context.Background()
	c := rawClient(t, 0)
	names := map[string]string{}
	for _, typ := range []string{"string", "hash", "list", "set", "zset"} {
		names[typ] = t17Key(t, c, "new:"+typ)
	}
	m, _ := realApp(t, 0)
	create := func(typ string, down int, then func(tea.Model) tea.Model) {
		m = typed(t, press(t, m, "a"), names[typ])
		m = press(t, m, "enter")
		for range down {
			m = press(t, m, "j")
		}
		m = press(t, m, "enter")
		m = then(m)
		m = confirm(t, ctrlS(t, m))
	}
	create("string", 0, func(m tea.Model) tea.Model { return typed(t, m, "hello") })
	create("hash", 1, func(m tea.Model) tea.Model { return typed(t, press(t, typed(t, m, "f"), "enter"), "v") })
	create("list", 2, func(m tea.Model) tea.Model { return typed(t, m, "first") })
	create("set", 3, func(m tea.Model) tea.Model { return typed(t, m, "member") })
	create("zset", 4, func(m tea.Model) tea.Model { return typed(t, press(t, typed(t, m, "2.5"), "enter"), "m") })

	if v, _ := c.Get(ctx, names["string"]).Result(); v != "hello" {
		t.Errorf("string = %q", v)
	}
	if v, _ := c.HGet(ctx, names["hash"], "f").Result(); v != "v" {
		t.Errorf("hash f = %q", v)
	}
	if v, _ := c.LRange(ctx, names["list"], 0, -1).Result(); !slices.Equal(v, []string{"first"}) {
		t.Errorf("list = %v", v)
	}
	if v, _ := c.SMembers(ctx, names["set"]).Result(); !slices.Equal(v, []string{"member"}) {
		t.Errorf("set = %v", v)
	}
	if s, _ := c.ZScore(ctx, names["zset"], "m").Result(); s != 2.5 {
		t.Errorf("zset score = %v", s)
	}
	if !strings.Contains(screen(m), "created") {
		t.Errorf("no flash:\n%s", screen(m))
	}
}

func TestEDIT5_TheWizardNeverOverwritesOrAddsToAnExistingKeyAgainstARealServer(t *testing.T) {
	ctx := context.Background()
	c := rawClient(t, 0)
	key := t17Key(t, c, "taken")
	if err := c.Set(ctx, key, "keep", 0).Err(); err != nil {
		t.Fatal(err)
	}
	m, _ := realApp(t, 0) // 100 columns: the flash is cut, so its start is asserted
	// string: SET NX answers nil
	m = typed(t, press(t, m, "a"), key)
	m = press(t, m, "enter", "enter")
	m = confirm(t, ctrlS(t, typed(t, m, "x")))
	if v, _ := c.Get(ctx, key).Result(); v != "keep" || !strings.Contains(screen(m), "key already") {
		t.Errorf("value %q:\n%s", v, screen(m))
	}
	// a hash onto a string: the EXISTS check stops it before a WRONGTYPE
	m = typed(t, press(t, m, "a"), key)
	m = press(t, m, "enter", "j", "enter")
	m = typed(t, press(t, typed(t, m, "f"), "enter"), "v")
	m = confirm(t, ctrlS(t, m))
	if v, _ := c.Get(ctx, key).Result(); v != "keep" || !strings.Contains(screen(m), "key already") {
		t.Errorf("value %q:\n%s", v, screen(m))
	}
}

// sentAfter is the display of every command sent after the first n records.
func redisSentAfter(ex *executor.Redis, n int) []string {
	var out []string
	for _, r := range ex.Records()[n:] {
		if r.Sent() {
			out = append(out, r.Display())
		}
	}
	return out
}
