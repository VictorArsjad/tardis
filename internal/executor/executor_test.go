package executor_test

import (
	"context"
	"errors"
	"fmt"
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
	if r.Display() != "mget a b c" || !r.OK() || r.Items != 3 || !r.Auto || r.Latency != 2*time.Millisecond || r.Time.IsZero() {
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
	if res.Err == nil || res.Record.OK() {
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
	if res.Record.OK() || res.Record.Err() != "boom" {
		t.Errorf("record = %+v", res.Record)
	}
}

func TestNFR12_RecordsNeverHoldTheSessionSecret(t *testing.T) {
	f := executor.NewFake(t)
	f.SetSecret("s3cret")
	f.Script("HELLO", executor.Reply{Err: errors.New("WRONGPASS bad s3cret for user")}, 0)
	res := f.Do(context.Background(), executor.Cmd{Args: []any{"HELLO", "3", "AUTH", "u", "s3cret"}})
	for _, s := range []string{res.Record.Display(), res.Record.Err(), f.Records()[0].Display(), f.Records()[0].Err()} {
		if strings.Contains(s, "s3cret") {
			t.Errorf("record leaks the secret: %q", s)
		}
	}
	if res.Record.Err() == "" || !strings.Contains(res.Record.Err(), "WRONGPASS") {
		t.Errorf("error text should survive redaction: %q", res.Record.Err())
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
	if rec.OK() || !rec.Refused() || rec.Sent() || rec.Err() != "use SCAN 0 MATCH user:*" || rec.Full() != "KEYS user:*" || rec.Auto {
		t.Errorf("record = %+v", rec)
	}
	if got := f.Records(); len(got) != 1 || !got[0].Refused() {
		t.Errorf("Records() = %+v", got)
	}
	if last, ok := f.LastUser(); !ok || !last.Refused() {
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
		// No protover: the options start at the first argument.
		{[]any{"HELLO", "AUTH", "u", "hunter2"}, "HELLO AUTH *** ***"},
		{[]any{"hello", "auth", "u", "hunter2", "SETNAME", "x"}, "hello auth *** *** SETNAME x"},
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

// Records carry a sequence number that only grows, also once the ring wraps:
// a screen can keep its selection on a record whatever else falls off.
func TestCMD4_RecordsHaveAMonotonicSeqThatSurvivesTheRing(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("GET", executor.Reply{Value: "v"}, 0)
	var last uint64
	for i := 0; i < executor.HistoryCap+3; i++ {
		seq := f.Do(context.Background(), executor.Cmd{Args: []any{"GET", i}}).Record.Seq
		if seq <= last {
			t.Fatalf("seq %d after %d", seq, last)
		}
		last = seq
	}
	recs := f.Records()
	if recs[len(recs)-1].Seq != last || recs[0].Seq != last-executor.HistoryCap+1 {
		t.Errorf("ring holds seq %d..%d, newest sent was %d", recs[0].Seq, recs[len(recs)-1].Seq, last)
	}
	if ref := f.Refuse(executor.Cmd{Args: []any{"KEYS", "*"}}, "no"); ref.Seq != last+1 {
		t.Errorf("a refused record takes the next seq, got %d", ref.Seq)
	}
}

// A record is sent, failed or refused; only the recorder can make a refused one.
func TestCMD2_RecordStatusSentFailedRefused(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("GET", executor.Reply{Value: "v"}, 0)
	ok := f.Do(context.Background(), executor.Cmd{Args: []any{"GET", "k"}}).Record
	bad := f.Do(context.Background(), executor.Cmd{Args: []any{"NOPE"}}).Record
	ref := f.Refuse(executor.Cmd{Args: []any{"KEYS", "*"}}, "no")
	for _, tc := range []struct {
		r                  executor.Record
		st                 executor.Status
		okay, sent, refuse bool
		err                string
	}{
		{ok, executor.StatusOK, true, true, false, ""},
		{bad, executor.StatusError, false, true, false, bad.Err()},
		{ref, executor.StatusRefused, false, false, true, "no"},
	} {
		if tc.r.Status() != tc.st || tc.r.OK() != tc.okay || tc.r.Sent() != tc.sent || tc.r.Refused() != tc.refuse || tc.r.Err() != tc.err {
			t.Errorf("%s: status %v ok %v sent %v refused %v err %q", tc.r.Full(), tc.r.Status(), tc.r.OK(), tc.r.Sent(), tc.r.Refused(), tc.r.Err())
		}
	}
	if bad.Err() == "" {
		t.Error("a failed record keeps its error")
	}
}

// The guard looks at what was sent: a refused KEYS is not a violation, a sent one is.
func TestNFR10_ForbiddenInReadsOnlySentRecords(t *testing.T) {
	f := executor.NewFake(&quietTB{})
	f.Refuse(executor.Cmd{Args: []any{"KEYS", "a"}}, "no")
	if got := executor.ForbiddenIn(f.Records()); len(got) != 0 {
		t.Errorf("refused records flagged: %v", got)
	}
	f.Do(context.Background(), executor.Cmd{Args: []any{"KEYS", "b"}})
	if got := executor.ForbiddenIn(f.Records()); len(got) != 1 || got[0] != "KEYS b" {
		t.Errorf("sent KEYS not flagged: %v", got)
	}
}

// quietTB lets a test send a forbidden command to a Fake without failing itself.
type quietTB struct{}

func (*quietTB) Helper()               {}
func (*quietTB) Cleanup(func())        {}
func (*quietTB) Errorf(string, ...any) {}

// Quoted is the command as redis-cli takes it back: arguments with spaces,
// quotes, backslashes, control or non-UTF-8 bytes, and empty ones, are put in
// double quotes with redis-cli's escapes. Full stays the plain join.
func TestCMD5_QuotedIsPasteableIntoRedisCli(t *testing.T) {
	f := executor.NewFake(t)
	for _, tc := range []struct {
		args []any
		want string
	}{
		{[]any{"GET", "user:1042"}, "GET user:1042"},
		{[]any{"SET", "k", "a b"}, `SET k "a b"`},
		{[]any{"SET", "k", ""}, `SET k ""`},
		{[]any{"SET", "k", `say "hi"`}, `SET k "say \"hi\""`},
		{[]any{"SET", "k", `back\slash`}, `SET k "back\\slash"`},
		{[]any{"SET", "k", "it's"}, `SET k "it's"`},
		{[]any{"SET", "k", "line\nbreak\ttab\r"}, `SET k "line\nbreak\ttab\r"`},
		{[]any{"SET", "k", "bell\a\bx"}, `SET k "bell\a\bx"`},
		{[]any{"SET", "k", "nul\x00esc\x1b"}, `SET k "nul\x00esc\x1b"`},
		{[]any{"SET", "k", "bin\xff\xfe"}, `SET k "bin\xff\xfe"`},
		{[]any{"SET", "k", "héllo wörld ✓"}, `SET k "héllo wörld ✓"`},
		{[]any{"SET", "k", "héllo"}, "SET k héllo"},
		{[]any{"AUTH", "hunter2"}, "AUTH ***"},
	} {
		rec := f.Refuse(executor.Cmd{Args: tc.args}, "x")
		if got := rec.Quoted(); got != tc.want {
			t.Errorf("%q: Quoted %q, want %q", tc.args, got, tc.want)
		}
	}
	rec := f.Refuse(executor.Cmd{Args: []any{"SET", "k", "a b"}}, "x")
	if rec.Full() != "SET k a b" {
		t.Errorf("Full must stay the plain join (Forbidden re-parses it): %q", rec.Full())
	}
}

// Tx sends its commands between MULTI and EXEC. The records show all of it, in
// the order sent, in one pipeline; MULTI and EXEC are Auto (framing, not the
// user's command), so the command bar keeps showing the last real command.
func TestTx_RecordsMultiTheCommandsAndExecInOnePipeline(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("SREM", executor.Reply{Value: int64(1)}, time.Millisecond)
	f.Script("SADD", executor.Reply{Err: errors.New("WRONGTYPE nope")}, time.Millisecond)
	res := f.Tx(context.Background(), []executor.Cmd{{Args: []any{"SREM", "s", "a"}}, {Args: []any{"SADD", "s", "b"}}})
	if len(res) != 2 || res[0].Err != nil || res[1].Err == nil || res[0].Value != int64(1) {
		t.Fatalf("results = %+v", res)
	}
	var shown []string
	var autos []bool
	recs := f.Records()
	for _, r := range recs {
		shown = append(shown, r.Display())
		autos = append(autos, r.Auto)
		if r.Pipeline == 0 || r.Pipeline != recs[0].Pipeline {
			t.Errorf("records of one Tx share a pipeline id: %+v", r)
		}
	}
	if want := []string{"MULTI", "SREM s a", "SADD s b", "EXEC"}; !reflect.DeepEqual(shown, want) {
		t.Errorf("records = %v, want %v", shown, want)
	}
	if want := []bool{true, false, false, true}; !reflect.DeepEqual(autos, want) {
		t.Errorf("auto = %v, want %v", autos, want)
	}
	if last, _ := f.LastUser(); last.Display() != "SADD s b" {
		t.Errorf("the command bar shows %q", last.Display())
	}
}

func TestTx_NoCommandsSendsNothing(t *testing.T) {
	f := executor.NewFake(t)
	if res := f.Tx(context.Background(), nil); len(res) != 0 || len(f.Records()) != 0 {
		t.Errorf("results %v, records %v", res, f.Records())
	}
}

func TestRAW2_RedactsReportsACredentialInTheArguments(t *testing.T) {
	for line, want := range map[string]bool{
		"PING": false, "GET k": false, "ECHO hi": false, "AUTH pw": true, "AUTH user pw": true,
		"CONFIG SET requirepass x": true, "CONFIG SET maxmemory 1": false, "CONFIG GET requirepass": false,
		"ACL SETUSER bob >pw": true, "ACL SETUSER bob on": false, "HELLO 3 AUTH u p": true, "HELLO 3": false,
		"MIGRATE h 1 k 0 5 AUTH pw": true,
	} {
		if got := executor.Redacts(strings.Fields(line)); got != want {
			t.Errorf("Redacts(%q) = %v, want %v", line, got, want)
		}
	}
}

// A FLUSHDB or FLUSHALL the user confirmed by typing the database name (or
// "all") back is the one thing the NFR-10 check lets through (ticket 19).
func TestNFR10_ConfirmedFlushIsExemptAndUnconfirmedFails(t *testing.T) {
	type tb = quietTB
	f := executor.NewFake(&tb{})
	ctx := context.Background()
	f.Do(ctx, executor.Cmd{Args: []any{"FLUSHDB"}, Confirmed: true})
	f.Do(ctx, executor.Cmd{Args: []any{"flushall", "ASYNC"}, Confirmed: true})
	if got := executor.ForbiddenIn(f.Records()); len(got) != 0 {
		t.Errorf("confirmed flushes flagged: %v", got)
	}
	f.Do(ctx, executor.Cmd{Args: []any{"FLUSHDB"}})
	if got := executor.ForbiddenIn(f.Records()); len(got) != 1 || got[0] != "FLUSHDB" {
		t.Errorf("an unconfirmed FLUSHDB must still be flagged: %v", got)
	}
	// Confirmation covers the flushes only: KEYS and DEL stay forbidden, however sent.
	g := executor.NewFake(&tb{})
	g.Do(ctx, executor.Cmd{Args: []any{"DEL", "k"}, Confirmed: true})
	g.Do(ctx, executor.Cmd{Args: []any{"KEYS", "*"}, Confirmed: true})
	g.Do(ctx, executor.Cmd{Args: []any{"SHUTDOWN"}, Confirmed: true})
	if got := executor.ForbiddenIn(g.Records()); len(got) != 3 {
		t.Errorf("Confirmed exempts only FLUSHDB and FLUSHALL: %v", got)
	}
}

// The check is armed in NewFake: an unconfirmed FLUSHDB fails the test at cleanup.
func TestNFR10_NewFakeFailsTheTestOnAnUnconfirmedFlushdb(t *testing.T) {
	r := &recordingTB{}
	f := executor.NewFake(r)
	f.Do(context.Background(), executor.Cmd{Args: []any{"FLUSHDB"}})
	r.runCleanups()
	if len(r.errs) != 1 {
		t.Errorf("errors = %v", r.errs)
	}
	r = &recordingTB{}
	f = executor.NewFake(r)
	f.Do(context.Background(), executor.Cmd{Args: []any{"FLUSHDB"}, Confirmed: true})
	r.runCleanups()
	if len(r.errs) != 0 {
		t.Errorf("a confirmed FLUSHDB failed the test: %v", r.errs)
	}
}

type recordingTB struct {
	cleanups []func()
	errs     []string
}

func (r *recordingTB) Helper()          {}
func (r *recordingTB) Cleanup(f func()) { r.cleanups = append(r.cleanups, f) }
func (r *recordingTB) Errorf(format string, a ...any) {
	r.errs = append(r.errs, fmt.Sprintf(format, a...))
}
func (r *recordingTB) runCleanups() {
	for _, f := range r.cleanups {
		f()
	}
}

func TestNFR12_RedactArgsMasksCredentialsForDisplay(t *testing.T) {
	got := executor.RedactArgs([]string{"MIGRATE", "h", "6379", "k", "0", "1000", "AUTH", "hunter2"})
	if got[len(got)-1] != "***" || got[0] != "MIGRATE" {
		t.Errorf("RedactArgs = %v", got)
	}
	if plain := executor.RedactArgs([]string{"SET", "k", "v"}); plain[2] != "v" {
		t.Errorf("a plain command changed: %v", plain)
	}
}
