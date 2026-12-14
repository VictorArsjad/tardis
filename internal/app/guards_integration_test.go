//go:build integration

package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/guard"
)

// settle waits out the grace period of a dialog that a COMMAND INFO reply
// opened (the integration app runs on the real clock).
func settle(t *testing.T, m tea.Model) tea.Model {
	t.Helper()
	time.Sleep(350 * time.Millisecond)
	return m
}

// guardKey is a key of this ticket's own in DB 0 under t19:, unlinked in Cleanup
// through a raw client. DB 0 is shared and nothing here FLUSHDBs it.
func guardKey(t *testing.T, name string) string {
	t.Helper()
	key := "t19:" + name
	c := rawClient(t, 0)
	t.Cleanup(func() { c.Unlink(context.Background(), key) })
	return key
}

func userCmds(ex *executor.Redis, n int) []string {
	var out []string
	for _, r := range ex.Records()[n:] {
		if r.Sent() && !r.Auto {
			out = append(out, r.Display())
		}
	}
	return out
}

func TestAC13_RealServerDelRunsAsUnlink(t *testing.T) {
	ctx := context.Background()
	a, b := guardKey(t, "a"), guardKey(t, "b")
	c := rawClient(t, 0)
	if err := c.MSet(ctx, a, "1", b, "2").Err(); err != nil {
		t.Fatal(err)
	}
	m, ex := realApp(t, 0)
	n := len(ex.Records())
	m = rawRun(t, m, "DEL "+a+" "+b)
	if out := screen(m); !strings.Contains(out, "UNLINK "+a+" "+b) {
		t.Fatalf("dialog:\n%s", out)
	}
	m = press(t, m, "y")
	if got := userCmds(ex, n); !slices.Equal(got, []string{"UNLINK " + a + " " + b}) {
		t.Errorf("sent = %v", got)
	}
	if out := screen(m); !strings.Contains(out, ": DEL "+a) || !strings.Contains(out, "→ UNLINK") || !strings.Contains(out, "(integer) 2") {
		t.Errorf("pane:\n%s", out)
	}
	if n, _ := c.Exists(ctx, a, b).Result(); n != 0 {
		t.Errorf("%d keys left", n)
	}
	if bad := executor.ForbiddenIn(ex.Records()); len(bad) != 0 {
		t.Errorf("forbidden: %v", bad)
	}
}

func TestVIEW2_RealServerSmallHashIsReadWithABoundedHscanAndALargeOneGetsTheDialog(t *testing.T) {
	ctx := context.Background()
	h := guardKey(t, "hash")
	c := rawClient(t, 0)
	if err := c.HSet(ctx, h, "name", "Ana", "plan", "pro").Err(); err != nil {
		t.Fatal(err)
	}
	m, ex := realApp(t, 0)
	n := len(ex.Records())
	m = rawRun(t, m, "HGETALL "+h)
	if got := userCmds(ex, n); !slices.Equal(got, []string{"HSCAN " + h + " 0 COUNT 1000"}) {
		t.Errorf("sent = %v", got)
	}
	if out := screen(m); !strings.Contains(out, `"Ana"`) || !strings.Contains(out, "→ HSCAN") {
		t.Errorf("pane:\n%s", out)
	}
	// 1,003 fields (the two above and 1,001 more): over the paging threshold.
	p := c.Pipeline()
	for i := 0; i < 1001; i++ {
		p.HSet(ctx, h, fmt.Sprintf("f%04d", i), "v")
	}
	if _, err := p.Exec(ctx); err != nil {
		t.Fatal(err)
	}
	n = len(ex.Records())
	m = rawRun(t, m, "HGETALL "+h)
	m = settle(t, m)
	if out := screen(m); !strings.Contains(out, "has 1,003 fields") {
		t.Errorf("dialog:\n%s", out)
	}
	if got := userCmds(ex, n); len(got) != 0 {
		t.Errorf("sent = %v", got)
	}
}

func TestVIEW2_RealServerGetReadsOnePageOfAGrowingString(t *testing.T) {
	ctx := context.Background()
	k := guardKey(t, "str")
	c := rawClient(t, 0)
	if err := c.Set(ctx, k, strings.Repeat("x", 100), 0).Err(); err != nil {
		t.Fatal(err)
	}
	m, ex := realApp(t, 0)
	n := len(ex.Records())
	m = rawRun(t, m, "GET "+k)
	if got := userCmds(ex, n); !slices.Equal(got, []string{"GETRANGE " + k + " 0 65535"}) {
		t.Errorf("sent = %v", got)
	}
	if err := c.Set(ctx, k, strings.Repeat("x", 70000), 0).Err(); err != nil {
		t.Fatal(err)
	}
	n = len(ex.Records())
	m = rawRun(t, m, "GET "+k)
	if out := screen(m); !strings.Contains(out, "is 70,000 bytes") || len(userCmds(ex, n)) != 0 {
		t.Errorf("dialog:\n%s", out)
	}
}

// RAW-8 against the real server: COMMAND INFO exists since Redis 2.8, so every
// supported server answers it, and its `write` flag agrees with the built-in
// list for the commands the list knows. A write the list would take for a read
// fails the test (that is the dangerous drift); a read it takes for a write is
// only logged, as it costs a confirmation, not data.
func TestRAW8_RealServerWriteFlagsAgreeWithTheBuiltInList(t *testing.T) {
	_, ex := realApp(t, 0)
	res := ex.Do(context.Background(), executor.Cmd{Args: []any{"COMMAND", "INFO", "set", "get", "lpush", "nosuchcommand"}, Auto: true})
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	entries, _ := res.Value.([]any)
	if len(entries) != 4 {
		t.Fatalf("COMMAND INFO of 4 names: %v", res.Value)
	}
	for i, want := range []guard.Info{{State: guard.InfoOK, Write: true}, {State: guard.InfoOK}, {State: guard.InfoOK, Write: true}, {State: guard.InfoUnknown}} {
		if got := guard.ParseInfo([]any{entries[i]}); got.State != want.State || got.Write != want.Write {
			t.Errorf("entry %d: %+v, want %+v", i, got, want)
		}
	}
	all := ex.Do(context.Background(), executor.Cmd{Args: []any{"COMMAND"}, Auto: true})
	if all.Err != nil {
		t.Fatal(all.Err)
	}
	cmds, _ := all.Value.([]any)
	if len(cmds) < 100 {
		t.Fatalf("COMMAND listed %d commands", len(cmds))
	}
	for _, e := range cmds {
		fields, _ := e.([]any)
		if len(fields) == 0 {
			continue
		}
		name := strings.ToLower(fmt.Sprint(fields[0]))
		info := guard.ParseInfo([]any{e})
		g := guard.Guard{Info: map[string]guard.Info{name: {State: guard.InfoUnavailable}}}
		v := g.Classify([]string{name})
		builtinWrite := v.Kind == guard.ConfirmWrite
		switch {
		case info.State == guard.InfoOK && info.Write && !builtinWrite && v.Kind != guard.Refuse && v.Kind != guard.TypeBack:
			t.Errorf("%s has the write flag but the built-in list says %+v", name, v)
		case info.State == guard.InfoOK && !info.Write && builtinWrite:
			t.Logf("%s is not a write on this server but the built-in list confirms it", name)
		}
	}
}
