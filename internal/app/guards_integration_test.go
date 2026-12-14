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

// conservative are the commands the built-in list confirms (or refuses) though
// the server does not flag them `write`: the safe direction (one more
// confirmation, never one less), kept here so a new one shows in the log. Each
// holds on Redis 6.0, 7.4 and Valkey 7.2 and 8.
var conservative = map[string]string{
	"host:":    "Redis's cross-protocol guard: a command that only answers an error, not a write; unknown to the list, so confirmed",
	"post":     "the same guard, for HTTP POST",
	"publish":  "deliberate: it acts on every subscriber though it is not flagged write (writes.go: sideEffects)",
	"spublish": "the same, for sharded channels",
}

// since is the first Redis version (as major*100+minor of INFO's redis_version,
// which Valkey also reports as its compatibility version) that has a refused
// command; before it the name is missing on the server and that is fine.
var since = map[string]int{
	"blmove": 602, "failover": 602, "reset": 602,
	"quit":    700, // Redis 6.x does not list QUIT in COMMAND (it is handled before the command table); 7.0 does
	"eval_ro": 700, "evalsha_ro": 700, "fcall": 700, "fcall_ro": 700, "function": 700, "sort_ro": 700, "lcs": 700,
	"blmpop": 700, "bzmpop": 700, "ssubscribe": 700, "sunsubscribe": 700, "waitaof": 702,
}

// containers are the commands whose meaning is in their subcommand. Their bare
// name carries no subcommand, so the built-in list confirms it (a bare XGROUP is
// a write on 6.0): the one-word comparison would only log noise for them, and the
// subcommand walk below is the real one. The dangerous check still applies to
// the bare name: XGROUP on 6.0, flagged write as a whole, must stay confirmed.
var containers = map[string]bool{
	"object": true, "memory": true, "xinfo": true, "xgroup": true, "pubsub": true, "command": true, "config": true,
	"client": true, "cluster": true, "acl": true, "slowlog": true, "latency": true, "module": true, "script": true,
	"function": true, "debug": true,
}

// removedIn are refused commands the server dropped: STRALGO went in 7.0 (LCS replaced it).
var removedIn = map[string]int{"stralgo": 700}

func serverVersion(t *testing.T, ex *executor.Redis) int {
	t.Helper()
	res := ex.Do(context.Background(), executor.Cmd{Args: []any{"INFO", "server"}, Auto: true})
	text, _ := res.Value.(string)
	for _, l := range strings.Split(text, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "redis_version:"); ok {
			var maj, min int
			if _, err := fmt.Sscanf(v, "%d.%d", &maj, &min); err == nil {
				return maj*100 + min
			}
		}
	}
	t.Fatalf("no redis_version in INFO: %q", text)
	return 0
}

// RAW-8 against the real server: COMMAND INFO exists since Redis 2.8, so every
// supported server answers it, and its flags agree with the built-in tables.
// Only the dangerous direction fails: a command the server flags `write` (or
// `blocking`) that the tables would let through as a read. The other direction
// is the `conservative` list above; a name that is not on it is only logged.
// The refused tables are checked the other way: each name exists on the server,
// or is older/newer than it (since, removedIn).
func TestRAW8_RealServerWriteFlagsAgreeWithTheBuiltInList(t *testing.T) {
	_, ex := realApp(t, 0)
	ver := serverVersion(t, ex)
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
	onServer := map[string]bool{}
	classify := func(words ...string) guard.Verdict {
		g := guard.Guard{Info: map[string]guard.Info{strings.ToLower(words[0]): {State: guard.InfoUnavailable}}}
		return g.Classify(words)
	}
	safe := func(v guard.Verdict) bool {
		return v.Kind == guard.ConfirmWrite || v.Kind == guard.TypeBack || v.Kind == guard.Refuse
	}
	for _, e := range cmds {
		fields, _ := e.([]any)
		if len(fields) == 0 {
			continue
		}
		name := strings.ToLower(fmt.Sprint(fields[0]))
		onServer[name] = true
		info := guard.ParseInfo([]any{e})
		if info.State != guard.InfoOK {
			t.Errorf("%s: COMMAND's own entry is not understood: %v", name, e)
			continue
		}
		v := classify(name)
		switch {
		case info.Write && !safe(v):
			t.Errorf("%s has the write flag but the built-in list says %+v", name, v)
		case info.Blocking && v.Kind != guard.Refuse:
			t.Errorf("%s has the blocking flag but is not refused: %+v", name, v)
		case !info.Write && v.Kind == guard.ConfirmWrite && !containers[name] && !hasSubs(fields):
			if _, ok := conservative[name]; !ok {
				t.Logf("%s is not a write on this server but the built-in list confirms it (add it to conservative, or to the read table)", name)
			}
		}
		// Redis 7 containers: walk the subcommands the entry lists.
		if len(fields) > 9 {
			subs, _ := fields[9].([]any)
			for _, k := range subs {
				kf, _ := k.([]any)
				if len(kf) == 0 {
					continue
				}
				_, sub, _ := strings.Cut(strings.ToLower(fmt.Sprint(kf[0])), "|")
				ki := guard.ParseInfo([]any{k})
				kv := classify(name, sub)
				switch {
				case ki.State != guard.InfoOK:
					t.Errorf("%s %s: entry not understood: %v", name, sub, k)
				case ki.Write && !safe(kv):
					t.Errorf("%s %s has the write flag but the built-in list says %+v", name, sub, kv)
				case !ki.Write && kv.Kind == guard.ConfirmWrite:
					t.Logf("%s %s is not a write on this server but the built-in list confirms it", name, sub)
				}
			}
		}
	}
	for _, name := range guard.RefusedNames() {
		switch {
		case onServer[name]:
		case since[name] > ver, removedIn[name] != 0 && ver >= removedIn[name]:
		default:
			t.Errorf("%q is in a refused table but this server (%d) has no such command: a typo, or add it to since/removedIn", name, ver)
		}
	}
}

// hasSubs reports a COMMAND entry that lists subcommands (Redis 7 and later).
func hasSubs(fields []any) bool {
	if len(fields) <= 9 {
		return false
	}
	subs, _ := fields[9].([]any)
	return len(subs) > 0
}
