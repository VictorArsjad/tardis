package executor_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

func TestRecordShape_FakeAndRecorderAgree(t *testing.T) {
	f := executor.NewFake()
	testkit.Guard(t, f)
	f.Script("MGET", executor.Reply{Value: []any{"a", "b", "c"}}, 2*time.Millisecond)
	res := f.Do(context.Background(), executor.Cmd{Args: []any{"mget", "a", "b", "c"}, Auto: true})
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	r := res.Record
	if r.Display != "mget a b c" || !r.OK || r.Items != 3 || !r.Auto || r.Latency != 2*time.Millisecond || r.Time.IsZero() {
		t.Errorf("record = %+v", r)
	}
	if got := f.Records(); len(got) != 1 || got[0] != r {
		t.Errorf("Records() = %+v", got)
	}
}

func TestPipelineRecordsEachCommand(t *testing.T) {
	f := executor.NewFake()
	testkit.Guard(t, f)
	f.Script("TYPE", executor.Reply{Value: "string"}, time.Millisecond)
	f.Script("TTL", executor.Reply{Value: int64(-1)}, time.Millisecond)
	res := f.Pipeline(context.Background(), []executor.Cmd{
		{Args: []any{"TYPE", "k"}}, {Args: []any{"TTL", "k"}},
	})
	if len(res) != 2 {
		t.Fatalf("got %d results", len(res))
	}
	recs := f.Records()
	if len(recs) != 2 || recs[0].Display != "TYPE k" || recs[1].Display != "TTL k" {
		t.Errorf("records = %+v", recs)
	}
}

func TestUnscriptedCommandFails(t *testing.T) {
	f := executor.NewFake()
	testkit.Guard(t, f)
	res := f.Do(context.Background(), executor.Cmd{Args: []any{"GET", "k"}})
	if res.Err == nil || res.Record.OK {
		t.Errorf("unscripted command must fail: %+v", res)
	}
}

func TestRecordDisplay_RedactsAuthAndShortensLongArgs(t *testing.T) {
	f := executor.NewFake()
	testkit.Guard(t, f)
	f.Script("AUTH", executor.Reply{Value: "OK"}, 0)
	f.Script("SET", executor.Reply{Value: "OK"}, 0)
	pw := f.Do(context.Background(), executor.Cmd{Args: []any{"AUTH", "user", "hunter2"}})
	if strings.Contains(pw.Record.Display, "hunter2") {
		t.Errorf("password leaked: %q", pw.Record.Display)
	}
	long := f.Do(context.Background(), executor.Cmd{Args: []any{"SET", "k", strings.Repeat("x", 500)}})
	if len(long.Record.Display) > 100 || !strings.Contains(long.Record.Display, "…") {
		t.Errorf("long arg not shortened: %q", long.Record.Display)
	}
}

func TestErrorRecord(t *testing.T) {
	f := executor.NewFake()
	testkit.Guard(t, f)
	f.Script("PING", executor.Reply{Err: errors.New("boom")}, time.Millisecond)
	res := f.Do(context.Background(), executor.Cmd{Args: []any{"PING"}})
	if res.Record.OK || res.Record.Err != "boom" {
		t.Errorf("record = %+v", res.Record)
	}
}
