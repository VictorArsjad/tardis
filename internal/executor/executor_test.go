package executor_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/VictorArsjad/tardis/internal/executor"
)

func TestRecordShape_FakeAndRecorderAgree(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("MGET", executor.Reply{Value: []any{"a", "b", "c"}}, 2*time.Millisecond)
	res := f.Do(context.Background(), executor.Cmd{Args: []any{"mget", "a", "b", "c"}, Auto: true})
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	r := res.Record
	if r.Display() != "mget a b c" || !r.OK || r.Items != 3 || !r.Auto || r.Latency != 2*time.Millisecond || r.Time.IsZero() {
		t.Errorf("record = %+v", r)
	}
	if got := f.Records(); len(got) != 1 || !reflect.DeepEqual(got[0], r) {
		t.Errorf("Records() = %+v", got)
	}
}

func TestPipelineRecordsEachCommand(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("TYPE", executor.Reply{Value: "string"}, time.Millisecond)
	f.Script("TTL", executor.Reply{Value: int64(-1)}, time.Millisecond)
	res := f.Pipeline(context.Background(), []executor.Cmd{
		{Args: []any{"TYPE", "k"}}, {Args: []any{"TTL", "k"}},
	})
	if len(res) != 2 {
		t.Fatalf("got %d results", len(res))
	}
	recs := f.Records()
	if len(recs) != 2 || recs[0].Display() != "TYPE k" || recs[1].Display() != "TTL k" {
		t.Errorf("records = %+v", recs)
	}
}

func TestUnscriptedCommandFails(t *testing.T) {
	f := executor.NewFake(t)
	res := f.Do(context.Background(), executor.Cmd{Args: []any{"GET", "k"}})
	if res.Err == nil || res.Record.OK {
		t.Errorf("unscripted command must fail: %+v", res)
	}
}

func TestRecordDisplay_RedactsAuthAndShortensLongArgs(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("AUTH", executor.Reply{Value: "OK"}, 0)
	f.Script("SET", executor.Reply{Value: "OK"}, 0)
	pw := f.Do(context.Background(), executor.Cmd{Args: []any{"AUTH", "user", "hunter2"}})
	if strings.Contains(pw.Record.Display(), "hunter2") {
		t.Errorf("password leaked: %q", pw.Record.Display())
	}
	long := f.Do(context.Background(), executor.Cmd{Args: []any{"SET", "k", strings.Repeat("x", 500)}})
	if len(long.Record.Display()) > 140 || !strings.Contains(long.Record.Display(), "…") {
		t.Errorf("long arg not shortened: %q", long.Record.Display())
	}
}

func TestErrorRecord(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("PING", executor.Reply{Err: errors.New("boom")}, time.Millisecond)
	res := f.Do(context.Background(), executor.Cmd{Args: []any{"PING"}})
	if res.Record.OK || res.Record.Err != "boom" {
		t.Errorf("record = %+v", res.Record)
	}
}

func TestNFR12_RecordsNeverHoldTheSessionSecret(t *testing.T) {
	f := executor.NewFake(t)
	f.SetSecret("s3cret")
	f.Script("HELLO", executor.Reply{Err: errors.New("WRONGPASS bad s3cret for user")}, 0)
	res := f.Do(context.Background(), executor.Cmd{Args: []any{"HELLO", "3", "AUTH", "u", "s3cret"}})
	for _, s := range []string{res.Record.Display(), res.Record.Err, f.Records()[0].Display(), f.Records()[0].Err} {
		if strings.Contains(s, "s3cret") {
			t.Errorf("record leaks the secret: %q", s)
		}
	}
	if res.Record.Err == "" || !strings.Contains(res.Record.Err, "WRONGPASS") {
		t.Errorf("error text should survive redaction: %q", res.Record.Err)
	}
	// The caller still sees the real reply error; only records are redacted.
	if res.Err == nil {
		t.Error("reply error lost")
	}
}

// KEYS-3: a pipeline's records share an id, so "one round trip" is observable.
func TestPipelineRecordsShareAnID(t *testing.T) {
	f := executor.NewFake(t)
	f.ScriptFunc("TYPE", func(args []any) executor.Reply { return executor.Reply{Value: "hash"} })
	f.Script("TTL", executor.Reply{Value: int64(5)}, 0)
	f.Script("PING", executor.Reply{Value: "PONG"}, 0)
	ctx := context.Background()
	f.Pipeline(ctx, []executor.Cmd{{Args: []any{"TYPE", "a"}}, {Args: []any{"TTL", "a"}}})
	f.Do(ctx, executor.Cmd{Args: []any{"PING"}})
	f.Pipeline(ctx, []executor.Cmd{{Args: []any{"TYPE", "b"}}})
	r := f.Records()
	if r[0].Pipeline == 0 || r[0].Pipeline != r[1].Pipeline {
		t.Errorf("first pipeline records must share a non-zero id: %+v", r[:2])
	}
	if r[2].Pipeline != 0 {
		t.Errorf("a single Do has pipeline id 0, got %d", r[2].Pipeline)
	}
	if r[3].Pipeline == r[0].Pipeline || r[3].Pipeline == 0 {
		t.Errorf("second pipeline needs its own id: %+v", r)
	}
}

// Records keep the full command; only Display is shortened (ticket 14 moves
// the shortening to the log view).
func TestRecordKeepsFullCommand(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("SET", executor.Reply{Value: "OK"}, 0)
	long := strings.Repeat("x", 500)
	res := f.Do(context.Background(), executor.Cmd{Args: []any{"SET", "k", long}})
	if res.Record.Full() != "SET k "+long {
		t.Errorf("Full = %q", res.Record.Full())
	}
}

// CMD-4: the history is a ring of 5,000 records; the oldest fall off.
func TestCMD4_HistoryKeepsTheLast5000Records(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("GET", executor.Reply{Value: "v"}, 0)
	for i := 0; i < 5001; i++ {
		f.Do(context.Background(), executor.Cmd{Args: []any{"GET", i}})
	}
	recs := f.Records()
	if len(recs) != 5000 {
		t.Fatalf("kept %d records, want 5000", len(recs))
	}
	if recs[0].Full() != "GET 1" || recs[4999].Full() != "GET 5000" {
		t.Errorf("want oldest-first GET 1..GET 5000, got %q .. %q", recs[0].Full(), recs[4999].Full())
	}
}

// CMD-4: arguments over 128 bytes are shortened in the display only.
func TestCMD4_DisplayShortensArgsOver128BytesButFullKeepsThem(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("SET", executor.Reply{Value: "OK"}, 0)
	run := func(v string) executor.Record {
		return f.Do(context.Background(), executor.Cmd{Args: []any{"SET", "k", v}}).Record
	}
	exact := strings.Repeat("x", 128)
	if r := run(exact); r.Display() != "SET k "+exact {
		t.Errorf("128 bytes must not be shortened: %q", r.Display())
	}
	long := strings.Repeat("x", 129)
	r := run(long)
	if r.Display() != "SET k "+exact+"…" {
		t.Errorf("Display = %q", r.Display())
	}
	if r.Full() != "SET k "+long {
		t.Errorf("Full = %q", r.Full())
	}
	// A cut never splits a multi-byte character.
	snow := strings.Repeat("☃", 60) // 180 bytes
	if d := run(snow).Display(); !utf8.ValidString(d) || len(d) > len("SET k ")+128+len("…") {
		t.Errorf("Display = %q", d)
	}
}

// The command bar reads the last command the user caused, never a background one.
func TestLastUserSkipsAutoRecords(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("PING", executor.Reply{Value: "PONG"}, 0)
	f.Script("TTL", executor.Reply{Value: int64(1)}, 0)
	if _, ok := f.LastUser(); ok {
		t.Fatal("empty history has no last user record")
	}
	ctx := context.Background()
	f.Do(ctx, executor.Cmd{Args: []any{"PING"}})
	f.Do(ctx, executor.Cmd{Args: []any{"TTL", "k"}, Auto: true})
	r, ok := f.LastUser()
	if !ok || r.Display() != "PING" {
		t.Errorf("LastUser = %v, %v; want PING", r.Display(), ok)
	}
}

// NFR-10: the primitive works on arguments; a key named like a command is fine.
func TestNFR10_ForbiddenArgs(t *testing.T) {
	for _, c := range []struct {
		args []any
		want bool
	}{
		{[]any{"keys", "*"}, true},
		{[]any{"CONFIG", "set", "maxmemory", 1}, true},
		{[]any{"CLIENT", "KILL", "x"}, true},
		{[]any{"CONFIG", "GET", "maxmemory"}, false},
		{[]any{"GET", "DEL"}, false},
		{[]any{"CLIENT"}, false},
		{[]any{}, false},
	} {
		if got := executor.ForbiddenArgs(c.args); got != c.want {
			t.Errorf("ForbiddenArgs(%v) = %v, want %v", c.args, got, c.want)
		}
	}
	if !executor.Forbidden("FLUSHALL") || executor.Forbidden("SCAN 0 COUNT 200") {
		t.Error("Forbidden(string) must agree with ForbiddenArgs")
	}
}

// Refuse records a command that was not sent (ticket 19 calls it): it is a
// user-caused record, failed, marked Refused, with the reason as its error.
func TestCMD2_RefuseRecordsACommandThatWasNotSent(t *testing.T) {
	f := executor.NewFake(t)
	rec := f.Refuse(executor.Cmd{Args: []any{"KEYS", "user:*"}}, "use SCAN 0 MATCH user:*")
	if rec.OK || !rec.Refused || rec.Err != "use SCAN 0 MATCH user:*" || rec.Full() != "KEYS user:*" || rec.Auto {
		t.Errorf("record = %+v", rec)
	}
	if got := f.Records(); len(got) != 1 || !got[0].Refused {
		t.Errorf("Records() = %+v", got)
	}
	if last, ok := f.LastUser(); !ok || !last.Refused {
		t.Errorf("a refused command is the user's last command: %+v %v", last, ok)
	}
	// NewFake's cleanup would fail the test if KEYS counted as sent (NFR-10).
}

func TestCMD6_RedactsEverySecretBearingCommand(t *testing.T) {
	f := executor.NewFake(t)
	for _, tc := range []struct {
		args []any
		want string
	}{
		{[]any{"AUTH", "hunter2"}, "AUTH ***"},
		{[]any{"auth", "bob", "hunter2"}, "auth *** ***"},
		{[]any{"HELLO", 3, "AUTH", "bob", "hunter2", "SETNAME", "x"}, "HELLO 3 AUTH *** *** SETNAME x"},
		{[]any{"HELLO", 3}, "HELLO 3"},
		{[]any{"MIGRATE", "h", 6379, "k", 0, 1000, "AUTH", "hunter2"}, "MIGRATE h 6379 k 0 1000 AUTH ***"},
		{[]any{"MIGRATE", "h", 6379, "", 0, 1000, "AUTH2", "bob", "hunter2", "KEYS", "AUTH", "b"}, "MIGRATE h 6379  0 1000 AUTH2 *** *** KEYS AUTH b"},
		{[]any{"CONFIG", "SET", "masterauth", "hunter2"}, "CONFIG SET masterauth ***"},
		{[]any{"config", "set", "maxmemory", "1", "RequirePass", "hunter2"}, "config set maxmemory 1 RequirePass ***"},
		{[]any{"CONFIG", "GET", "masterauth"}, "CONFIG GET masterauth"},
		// Review round: positional MIGRATE arguments are never options.
		{[]any{"MIGRATE", "h", 6379, "KEYS", 0, 1000, "AUTH", "hunter2"}, "MIGRATE h 6379 KEYS 0 1000 AUTH ***"},
		{[]any{"MIGRATE", "h", 6379, "KEYS", 0, 1000, "AUTH2", "bob", "hunter2"}, "MIGRATE h 6379 KEYS 0 1000 AUTH2 *** ***"},
		{[]any{"MIGRATE", "h", 6379, "", 0, 1000, "AUTH", "KEYS", "KEYS", "a"}, "MIGRATE h 6379  0 1000 AUTH *** KEYS a"},
		// HELLO is parsed by its options: SETNAME's value may be the word AUTH.
		{[]any{"HELLO", 3, "SETNAME", "AUTH", "AUTH", "bob", "hunter2"}, "HELLO 3 SETNAME AUTH AUTH *** ***"},
		{[]any{"HELLO", 3, "AUTH", "bob", "hunter2", "SETNAME", "x"}, "HELLO 3 AUTH *** *** SETNAME x"},
		{[]any{"HELLO", 3, "AUTH", "bob"}, "HELLO 3 AUTH ***"},
		// ACL SETUSER: password and hash rules (>pw <pw #hash !hash); the rest stays.
		{[]any{"ACL", "SETUSER", "bob", "on", ">hunter2", "<old", "#abc123", "!def456", "~key:*", "+@read"}, "ACL SETUSER bob on *** *** *** *** ~key:* +@read"},
		{[]any{"acl", "setuser", "bob", "resetpass", ">hunter2"}, "acl setuser bob resetpass ***"},
		{[]any{"ACL", "GETUSER", ">bob"}, "ACL GETUSER >bob"},
		// CONFIG SET: every secret name, case-insensitive, any pair.
		{[]any{"CONFIG", "SET", "primaryauth", "hunter2"}, "CONFIG SET primaryauth ***"},
		{[]any{"CONFIG", "SET", "TLS-KEY-FILE-PASS", "hunter2", "tls-client-key-file-pass", "hunter2", "maxmemory", "1"}, "CONFIG SET TLS-KEY-FILE-PASS *** tls-client-key-file-pass *** maxmemory 1"},
		{[]any{"CONFIG", "SET", "masteruser", "bob"}, "CONFIG SET masteruser bob"},
	} {
		rec := f.Refuse(executor.Cmd{Args: tc.args}, "refused")
		if rec.Full() != tc.want || rec.Display() != tc.want || strings.Contains(rec.Full(), "hunter2") {
			t.Errorf("%v: Full %q Display %q, want %q", tc.args, rec.Full(), rec.Display(), tc.want)
		}
	}
}

func TestCMD2_FakeStampsRecordsFromItsClock(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("PING", executor.Reply{Value: "PONG"}, 0)
	at := time.Date(2026, 5, 1, 10, 41, 2, 0, time.Local)
	f.SetNow(func() time.Time { return at })
	if got := f.Do(context.Background(), executor.Cmd{Args: []any{"PING"}}).Record.Time; !got.Equal(at) {
		t.Errorf("time = %v", got)
	}
}
