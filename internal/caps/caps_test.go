package caps_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/caps"
	"github.com/VictorArsjad/tardis/internal/executor"
)

const noperm = "NOPERM this user has no permissions to run the '%s' command"

// rec runs args on a fake scripted to answer errText, and returns the record.
func rec(t *testing.T, errText string, args ...any) executor.Record {
	t.Helper()
	f := executor.NewFake(t)
	f.Script(args[0].(string), executor.Reply{Err: errors.New(errText)}, 0)
	return f.Do(context.Background(), executor.Cmd{Args: args}).Record
}

func TestCAP1_FeatureOfCommand(t *testing.T) {
	cases := []struct {
		args []string
		want caps.Feature
		name string
	}{
		{[]string{"INFO"}, caps.Info, "INFO"},
		{[]string{"info", "cluster"}, caps.Info, "INFO"},
		{[]string{"DBSIZE"}, caps.DBSize, "DBSIZE"},
		{[]string{"SCAN", "0"}, caps.Scan, "SCAN"},
		{[]string{"TYPE", "k"}, caps.Type, "TYPE"},
		{[]string{"TTL", "k"}, caps.TTL, "TTL"},
		{[]string{"EXISTS", "k"}, caps.Exists, "EXISTS"},
		{[]string{"STRLEN", "k"}, caps.Size, "STRLEN"},
		{[]string{"HLEN", "k"}, caps.Size, "HLEN"},
		{[]string{"LLEN", "k"}, caps.Size, "LLEN"},
		{[]string{"SCARD", "k"}, caps.Size, "SCARD"},
		{[]string{"ZCARD", "k"}, caps.Size, "ZCARD"},
		{[]string{"XLEN", "k"}, caps.Size, "XLEN"},
		{[]string{"COMMAND", "DOCS"}, caps.CommandDocs, "COMMAND DOCS"},
		{[]string{"command", "info", "set"}, caps.CommandInfo, "COMMAND INFO"},
		{[]string{"UNLINK", "k"}, caps.Unlink, "UNLINK"},
		{[]string{"EXPIRE", "k", "9"}, caps.Expire, "EXPIRE"},
		{[]string{"PERSIST", "k"}, caps.Persist, "PERSIST"},
		{[]string{"RENAMENX", "a", "b"}, caps.RenameNX, "RENAMENX"},
		{[]string{"RENAME", "a", "b"}, caps.Rename, "RENAME"},
		{[]string{"SET", "k", "v"}, caps.Set, "SET"},
		{[]string{"HSET", "k", "f", "v"}, caps.HSet, "HSET"},
		{[]string{"HDEL", "k", "f"}, caps.HDel, "HDEL"},
		{[]string{"LSET", "k", "0", "v"}, caps.LSet, "LSET"},
		{[]string{"LREM", "k", "1", "v"}, caps.LRem, "LREM"},
		{[]string{"RPUSH", "k", "v"}, caps.RPush, "RPUSH"},
		{[]string{"SADD", "k", "m"}, caps.SAdd, "SADD"},
		{[]string{"SREM", "k", "m"}, caps.SRem, "SREM"},
		{[]string{"ZADD", "k", "1", "m"}, caps.ZAdd, "ZADD"},
		{[]string{"ZREM", "k", "m"}, caps.ZRem, "ZREM"},
	}
	for _, c := range cases {
		f, name, ok := caps.FeatureOf(c.args)
		if !ok || f != c.want || name != c.name {
			t.Errorf("FeatureOf(%v) = %q, %q, %v; want %q, %q", c.args, f, name, ok, c.want, c.name)
		}
	}
	for _, args := range [][]string{{"MEMORY", "USAGE", "k"}, {"COMMAND", "COUNT"}, {"GET", "k"}, {"PING"}, {}} {
		if f, _, ok := caps.FeatureOf(args); ok {
			t.Errorf("FeatureOf(%v) = %q, want no feature", args, f)
		}
	}
}

// CAP-1: the first denied reply marks the feature unavailable for the session,
// and it never comes back (a mid-session ACL change needs a restart).
func TestCAP1_FirstDeniedReplyMarksUnavailableForever(t *testing.T) {
	r := caps.New()
	if !r.Available(caps.Info) {
		t.Fatal("a feature starts available")
	}
	ev, first := r.Observe(rec(t, "NOPERM this user has no permissions to run the 'info' command", "INFO"))
	if !first || ev.Feature != caps.Info || ev.Command != "INFO" || r.Available(caps.Info) {
		t.Fatalf("Observe = %+v, %v; available = %v", ev, first, r.Available(caps.Info))
	}
	if got := r.Reason(caps.Info); got != "NOPERM this user has no permissions to run the 'info' command" {
		t.Errorf("reason = %q", got)
	}
	// a second denial of the same feature is not news (CAP-2) and keeps the first reason
	if _, again := r.Observe(rec(t, "ERR unknown command 'INFO'", "INFO", "cluster")); again {
		t.Error("the second denial of a feature is reported again")
	}
	if got := r.Reason(caps.Info); got[:6] != "NOPERM" {
		t.Errorf("the reason was replaced: %q", got)
	}
	// a good reply does not bring it back
	f := executor.NewFake(t)
	f.Script("INFO", executor.Reply{Value: "# Server"}, 0)
	if _, flipped := r.Observe(f.Do(context.Background(), executor.Cmd{Args: []any{"INFO"}}).Record); flipped || r.Available(caps.Info) {
		t.Error("a good reply flipped the feature back")
	}
	if got := r.Reasons(); len(got) != 1 || got["info"] == "" {
		t.Errorf("Reasons() = %v", got)
	}
}

// CAP-1: only the server's "not served" replies count. A network fault, a
// WRONGTYPE, a refusal by tardis and a command that is no feature do not.
func TestCAP1_OnlyDeniedRepliesCount(t *testing.T) {
	r := caps.New()
	for _, c := range []struct {
		errText string
		args    []any
	}{
		{"WRONGTYPE Operation against a key holding the wrong kind of value", []any{"STRLEN", "k"}},
		{"READONLY You can't write against a read only replica.", []any{"UNLINK", "k"}},
		{"LOADING Redis is loading the dataset in memory", []any{"INFO"}},
		{"read tcp 127.0.0.1:1->127.0.0.1:2: connection reset by peer", []any{"DBSIZE"}},
		{"EOF", []any{"SCAN", "0"}},
		{"NOPERM No permissions to access a key", []any{"EXISTS", "k"}},
		{"ERR unknown command 'MEMORY'", []any{"MEMORY", "USAGE", "k"}}, // denied, but no feature of tardis
	} {
		if _, news := r.Observe(rec(t, c.errText, c.args...)); news {
			t.Errorf("%q on %v marked a feature", c.errText, c.args)
		}
	}
	f := executor.NewFake(t)
	refused := f.Refuse(executor.Cmd{Args: []any{"UNLINK", "k"}}, "NOPERM this user has no permissions to run the 'unlink' command")
	if _, news := r.Observe(refused); news {
		t.Error("a refusal by tardis marked a feature")
	}
	if len(r.Reasons()) != 0 {
		t.Errorf("Reasons() = %v, want none", r.Reasons())
	}
}

func TestCAP1_ReasonIsShortAndPlain(t *testing.T) {
	long := "ERR unknown command 'MEMORY', with args beginning with: 'USAGE' 'a-very-long-key-name' 'and' 'more'"
	if got := caps.Shorten(long); got != "ERR unknown command 'MEMORY'" {
		t.Errorf("Shorten kept the arguments: %q", got)
	}
	if got := caps.Shorten("NOPERM x\x1b[31m   y\n z"); got != `NOPERM x\x1b[31m y z` {
		t.Errorf("Shorten left a control character or a run of blanks: %q", got)
	}
	s := caps.Shorten("NOPERM abcdefghijklmnopqrstuvwxyz abcdefghijklmnopqrstuvwxyz abcdefghijklmnopqrstuvwxyz abc")
	if n := len([]rune(s)); n != caps.MaxReason || !strings.HasSuffix(s, "…") {
		t.Errorf("Shorten kept %d runes: %q", n, s)
	}
}

func TestCAP1_UnavailableIsSafeToShare(t *testing.T) {
	r := caps.New()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 200; i++ {
			r.Observe(rec(t, "ERR unknown command 'X'", "SCAN", "0"))
		}
		close(done)
	}()
	for i := 0; i < 200; i++ {
		_ = r.Available(caps.Scan)
		_ = r.Reasons()
	}
	<-done
}
