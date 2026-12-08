//go:build integration

package app_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/testkit"
	"github.com/VictorArsjad/tardis/internal/value"
)

// valueKey is a key of this test's own in DB 0: the prefix t10:<test>: (t11: for
// the hash and set tests) is unique to the test (kept short so the pane title
// shows it), and Cleanup UNLINKs it through a raw client, never through the
// executor under test. DB 0 is shared and FLUSHDB is never used on it.
func valueKey(t *testing.T, test, suffix string) string {
	t.Helper()
	prefix := "t10:"
	switch {
	case strings.HasPrefix(test, "T11"):
		prefix = "t11:"
	case strings.HasPrefix(test, "T12"):
		prefix = "t12:"
	case strings.HasPrefix(test, "T13"):
		prefix = "t13:"
	}
	key := prefix + test + ":" + suffix
	c := rawClient(t, 0)
	t.Cleanup(func() { c.Unlink(context.Background(), key) })
	return key
}

// filterTo types /<name> and Enter, so the key is the list's selected row.
func filterTo(t *testing.T, m tea.Model, name string) tea.Model {
	t.Helper()
	keys := []string{"/"}
	for _, r := range name {
		keys = append(keys, string(r))
	}
	return press(t, m, append(keys, "enter")...)
}

// AC-10, string part (VIEW-2, NFR-4): a 100 MB string opens with one bounded
// GETRANGE and pages with m, and the process's memory stays flat. What is
// measured: the growth of HeapInuse (after a GC) since before the key was
// opened, over the open and 20 m presses. A 100 MB value read whole, or pages
// that add up, would grow it by 100 MB or more. HeapSys is not asserted: the
// runtime keeps and returns spans on its own schedule, so it is noise. The
// process RSS and live heap are logged only: under -race the detector's shadow
// memory dominates the RSS.
func TestAC10_HundredMegabyteStringOpensAndPagesWithFlatMemory(t *testing.T) {
	const size, pages = 100 << 20, 20
	ctx := context.Background()
	key := valueKey(t, "AC10", "big")
	c := rawClient(t, 0)
	chunk := strings.Repeat("0123456789abcdef", 1<<16) // 1 MiB
	for off := 0; off < size; off += len(chunk) {
		if err := c.SetRange(ctx, key, int64(off), chunk).Err(); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if n, _ := c.StrLen(ctx, key).Result(); n != size {
		t.Fatalf("seeded %d bytes, STRLEN says %d", n, size)
	}
	chunk = ""

	m, ex := realApp(t, 0)
	m = resizeTo(t, m, 160, 30) // wide enough for the whole title
	m = filterTo(t, m, key)
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	rssBefore := rssKB()

	m = press(t, m, "enter")
	top, _ := borders(m)
	if !strings.Contains(top, fmt.Sprintf("GETRANGE 0-65535 of %d", size)) {
		t.Fatalf("title = %q\n%s", top, screen(m))
	}
	for i := 1; i <= pages; i++ {
		m = press(t, m, "m")
		want := fmt.Sprintf("GETRANGE %d-%d of %d", i*value.PageSize, (i+1)*value.PageSize-1, size)
		if top, _ := borders(m); !strings.Contains(top, want) {
			t.Fatalf("page %d title = %q, want it to contain %q", i, top, want)
		}
	}

	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	// Growth of the in-use heap (spans holding objects, after a GC): the
	// first window and the pages after it, 20 m presses in all. The value is
	// 100 MB; one window is 64 KB and its lines a few times that.
	const limit = 4 << 20
	inuse := int64(after.HeapInuse) - int64(before.HeapInuse)
	live := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("opened a %d MB string and pressed m %d times: HeapInuse %+d KB, live heap %+d KB, RSS %d -> %d KB", size>>20, pages, inuse>>10, live>>10, rssBefore, rssKB())
	if inuse > limit {
		t.Errorf("memory grew with the value: HeapInuse %+d KB over %d pages (limit %d KB)", inuse>>10, pages, limit>>10)
	}

	if v := testkit.UnboundedReadsIn(ex.Records()); len(v) != 0 {
		t.Errorf("unbounded value reads: %v", v)
	}
	for _, r := range ex.Records() {
		fields := strings.Fields(r.Display())
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "GETRANGE":
			start, _ := strconv.Atoi(fields[2])
			end, _ := strconv.Atoi(fields[3])
			if strings.Contains(r.Display(), key) && end-start+1 > value.PageSize {
				t.Errorf("a window over %d bytes: %s", value.PageSize, r.Display())
			}
		}
	}
}

// rssKB is the test process's resident set size, from ps (works on Linux and
// macOS); 0 when ps is not there.
func rssKB() int {
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}

// AC-11 on a real server: bytes that are not UTF-8 come back whole through the
// executor, and JSON and binary pick their formats.
func TestAC11_RealServerJSONAndBinaryValues(t *testing.T) {
	ctx := context.Background()
	c := rawClient(t, 0)
	jkey, bkey := valueKey(t, "AC11", "json"), valueKey(t, "AC11", "bin")
	c.Set(ctx, jkey, `{"id":1042,"tags":["a","b"]}`, 0)
	raw := "\x00\x01\xfe\xffraw"
	c.Set(ctx, bkey, raw, 0)

	m, ex := realApp(t, 0)
	m = resizeTo(t, m, 160, 30) // wide enough for the whole title
	m = filterTo(t, m, jkey)
	m = press(t, m, "enter")
	if top, _ := borders(m); !strings.Contains(top, "fmt json") || !strings.Contains(screen(m), `"id": 1042,`) {
		t.Errorf("JSON value:\n%s", screen(m))
	}
	m = press(t, m, "esc", "esc")
	m = filterTo(t, m, bkey)
	m = press(t, m, "enter")
	if top, _ := borders(m); !strings.Contains(top, "fmt hex") || !strings.Contains(screen(m), "000000  00 01 fe ff 72 61 77") {
		t.Errorf("binary value:\n%s", screen(m))
	}
	for _, r := range ex.Records() {
		if strings.HasPrefix(r.Display(), "SET ") {
			t.Errorf("a write was sent: %s", r.Display())
		}
	}
	if got, _ := c.Get(ctx, bkey).Result(); got != raw {
		t.Errorf("stored bytes changed: %q", got)
	}
}

// AC-10, hash part (VIEW-4, NFR-4): a 5M-field hash opens with HLEN and one
// bounded HSCAN, and pages with m with flat memory. Measured as in the string
// test: the growth of HeapInuse after a GC over the open and the m presses.
// A read of every field (HGETALL), or windows that add up, would grow it by
// hundreds of MB.
func TestAC10_FiveMillionFieldHashOpensAndPagesWithFlatMemory(t *testing.T) {
	const fields, batch, pages = 5_000_000, 10_000, 30
	ctx := context.Background()
	key := valueKey(t, "T11AC10", "big")
	c := rawClient(t, 0)
	seeded := time.Now()
	for from := 0; from < fields; from += batch {
		args := make([]any, 0, 2*batch)
		for i := from; i < from+batch; i++ {
			args = append(args, "field:"+strconv.Itoa(i), "value:"+strconv.Itoa(i))
		}
		if err := c.HSet(ctx, key, args...).Err(); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if n, _ := c.HLen(ctx, key).Result(); n != fields {
		t.Fatalf("seeded %d fields, HLEN says %d", n, fields)
	}
	t.Logf("seeded %d fields in %v", fields, time.Since(seeded).Round(time.Millisecond))

	m, ex := realApp(t, 0)
	m = resizeTo(t, m, 160, 30)
	m = filterTo(t, m, key)
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	m = press(t, m, "enter")
	if top, _ := borders(m); !strings.Contains(top, fmt.Sprintf("HLEN %d  rows 1–", fields)) {
		t.Fatalf("title = %q\n%s", top, screen(m))
	}
	lastRow := 0
	for i := 1; i <= pages; i++ {
		m = press(t, m, "m")
		top, _ := borders(m)
		i := strings.Index(top, "rows ")
		if i < 0 {
			t.Fatalf("page title = %q", top)
		}
		var first int
		fmt.Sscanf(top[i:], "rows %d", &first)
		if first <= lastRow {
			t.Fatalf("window did not advance: %q after row %d", top, lastRow)
		}
		lastRow = first
	}
	if out := screen(m); !strings.Contains(out, "FIELD  ") || !strings.Contains(out, "field:") {
		t.Errorf("after paging:\n%s", screen(m))
	}

	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	const limit = 4 << 20
	inuse := int64(after.HeapInuse) - int64(before.HeapInuse)
	t.Logf("opened a %d-field hash and pressed m %d times (row %d): HeapInuse %+d KB, RSS %d KB", fields, pages, lastRow, inuse>>10, rssKB())
	if inuse > limit {
		t.Errorf("memory grew with the hash: HeapInuse %+d KB over %d pages (limit %d KB)", inuse>>10, pages, limit>>10)
	}

	hscans := 0
	for _, r := range ex.Records() {
		fields := strings.Fields(r.Display())
		if len(fields) == 0 || !strings.Contains(r.Display(), key) {
			continue
		}
		switch strings.ToUpper(fields[0]) {
		case "HGETALL", "HKEYS", "HVALS":
			t.Errorf("an unbounded read of the big hash: %s", r.Display())
		case "HSCAN":
			hscans++
			if got := fields[len(fields)-1]; got != "1000" {
				t.Errorf("HSCAN with COUNT %s: %s", got, r.Display())
			}
		}
	}
	if hscans < pages+1 {
		t.Errorf("%d HSCANs for %d windows", hscans, pages+1)
	}
}
