package value_test

import (
	"context"
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
	"github.com/VictorArsjad/tardis/internal/value"
)

func setup(t *testing.T, ks *testkit.Keyspace) (*executor.Fake, context.Context) {
	t.Helper()
	f := executor.NewFake(t)
	ks.Install(f)
	return f, context.Background()
}

func sent(f *executor.Fake) []string {
	var out []string
	for _, r := range f.Records() {
		out = append(out, r.Display())
	}
	return out
}

func TestVIEW1_OpenAsksTypeTTLAndSizeBeforeReadingAnything(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": "hello"}, TTLs: map[string]int64{"k": 60}}
	f, ctx := setup(t, ks)
	o := value.Open(ctx, f, "k")
	if got := strings.Join(sent(f), " | "); got != "TYPE k | TTL k | STRLEN k | GET k" {
		t.Errorf("sent %s", got)
	}
	if o.Err != nil || o.Gone || o.Type != "string" || o.TTL != 60 {
		t.Fatalf("opened = %+v", o)
	}
	if o.Str.Size != 5 || string(o.Str.Data) != "hello" || o.Str.Paged() || o.Str.More() {
		t.Errorf("string = %+v", o.Str)
	}
}

func TestVIEW2_TypeAndTTLShareOnePipeline(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": "v"}}
	f, ctx := setup(t, ks)
	value.Open(ctx, f, "k")
	recs := f.Records()
	if recs[0].Pipeline == 0 || recs[0].Pipeline != recs[1].Pipeline {
		t.Errorf("TYPE and TTL pipelines: %d, %d", recs[0].Pipeline, recs[1].Pipeline)
	}
	for _, r := range recs {
		if r.Auto {
			t.Errorf("%s is an auto command; the user caused it", r.Display())
		}
	}
}

func TestVIEW3_AStringOverTheThresholdIsPreviewedWithGETRANGENeverGET(t *testing.T) {
	big := strings.Repeat("x", value.PageSize+1)
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": big}}
	f, ctx := setup(t, ks)
	o := value.Open(ctx, f, "k")
	if got := strings.Join(sent(f), " | "); got != "TYPE k | TTL k | STRLEN k | GETRANGE k 0 65535" {
		t.Errorf("sent %s", got)
	}
	s := o.Str
	if len(s.Data) != value.PageSize || s.Size != int64(value.PageSize+1) || !s.Paged() || !s.More() || s.Start != 0 {
		t.Errorf("window: start %d len %d size %d", s.Start, len(s.Data), s.Size)
	}
}

func TestVIEW3_AStringOfExactlyTheThresholdIsReadWholeWithGET(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": strings.Repeat("x", value.PageSize)}}
	f, ctx := setup(t, ks)
	o := value.Open(ctx, f, "k")
	if got := sent(f); got[len(got)-1] != "GET k" {
		t.Errorf("sent %v", got)
	}
	if o.Str.Paged() || o.Str.More() {
		t.Errorf("string = %+v", o.Str)
	}
}

func TestVIEW3_NextReplacesTheWindowWithTheFollowingRangeAndStopsAtTheEnd(t *testing.T) {
	size := 2*value.PageSize + 10
	var b strings.Builder
	for i := range size {
		b.WriteByte(byte('a' + i%26))
	}
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": b.String()}}
	f, ctx := setup(t, ks)
	s := *value.Open(ctx, f, "k").Str
	n := len(f.Records())

	s, err := s.Next(ctx, f, "k")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sent(f)[n:], " | "); got != "GETRANGE k 65536 131071" {
		t.Errorf("sent %s", got)
	}
	if s.Start != 65536 || len(s.Data) != 65536 || !s.More() || string(s.Data[:3]) != b.String()[65536:65539] {
		t.Errorf("second window: start %d len %d", s.Start, len(s.Data))
	}
	s, _ = s.Next(ctx, f, "k")
	if s.Start != 131072 || len(s.Data) != 10 || s.More() {
		t.Errorf("last window: start %d len %d more %v", s.Start, len(s.Data), s.More())
	}
	if string(s.Data) != b.String()[131072:] {
		t.Error("last window has the wrong bytes")
	}
}

func TestVIEW3_BinaryBytesSurviveTheRead(t *testing.T) {
	raw := "\x00\xff\xfe\x80abc"
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": raw}}
	f, ctx := setup(t, ks)
	if got := string(value.Open(ctx, f, "k").Str.Data); got != raw {
		t.Errorf("data = %q", got)
	}
}

func TestVIEW12_AKeyThatIsGoneIsReportedNotRead(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Types: map[string]string{"k": "none"}}
	f, ctx := setup(t, ks)
	o := value.Open(ctx, f, "k")
	if !o.Gone || o.Err != nil {
		t.Errorf("opened = %+v", o)
	}
	if got := strings.Join(sent(f), " | "); got != "TYPE k | TTL k" {
		t.Errorf("sent %s", got)
	}
}

func TestVIEW12_AKeyThatExpiresBetweenSizeAndReadIsGone(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": "v"}}
	f, ctx := setup(t, ks)
	f.ScriptFunc("GET", func([]any) executor.Reply { return executor.Reply{} }) // nil bulk reply
	if o := value.Open(ctx, f, "k"); !o.Gone {
		t.Errorf("opened = %+v", o)
	}
}

func TestVIEW9_OtherTypesAreReportedWithoutReadingTheValue(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"h"}, Types: map[string]string{"h": "hash"}, TTLs: map[string]int64{"h": 30}}
	f, ctx := setup(t, ks)
	o := value.Open(ctx, f, "h")
	if o.Type != "hash" || o.TTL != 30 || o.Str != nil {
		t.Errorf("opened = %+v", o)
	}
	if got := strings.Join(sent(f), " | "); got != "TYPE h | TTL h" {
		t.Errorf("sent %s", got)
	}
}

func TestVIEW3_AFailedReadIsAnError(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": "v"}}
	f, ctx := setup(t, ks)
	f.Script("STRLEN", executor.Reply{Err: errString("LOADING")}, 0)
	if o := value.Open(ctx, f, "k"); o.Err == nil || !strings.Contains(o.Err.Error(), "LOADING") {
		t.Errorf("opened = %+v", o)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

// STRLEN said small, then the string grew before GET: the reply may be far
// over PageSize. Only the first PageSize bytes are kept, shown as a window of
// the real length, and m continues with GETRANGE.
func TestVIEW2_AStringThatGrewAfterSTRLENIsCutToOneWindow(t *testing.T) {
	grown := strings.Repeat("x", value.PageSize+4000)
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": "tiny"}}
	f, ctx := setup(t, ks)
	f.ScriptFunc("GET", func([]any) executor.Reply { return executor.Reply{Value: grown} })
	f.ScriptFunc("GETRANGE", func(args []any) executor.Reply {
		return executor.Reply{Value: grown[value.PageSize:]}
	})
	s := *value.Open(ctx, f, "k").Str
	if len(s.Data) != value.PageSize || s.Size != int64(len(grown)) || !s.Paged() || !s.More() {
		t.Fatalf("window: len %d size %d paged %v more %v", len(s.Data), s.Size, s.Paged(), s.More())
	}
	if s.RangeText() != "0-65535" {
		t.Errorf("range = %s", s.RangeText())
	}
	n := len(f.Records())
	next, err := s.Next(ctx, f, "k")
	if err != nil || strings.Join(sent(f)[n:], "") != "GETRANGE k 65536 131071" || len(next.Data) != 4000 {
		t.Errorf("next: %v %v len %d", err, sent(f)[n:], len(next.Data))
	}
}

// An empty first window of a string STRLEN called large means the key
// vanished or shrank between the two: it is gone, not a 0--1 window.
func TestVIEW12_AnEmptyWindowOfANonEmptyStringMeansTheKeyIsGone(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": strings.Repeat("x", value.PageSize+1)}}
	f, ctx := setup(t, ks)
	f.ScriptFunc("GETRANGE", func([]any) executor.Reply { return executor.Reply{Value: ""} })
	if o := value.Open(ctx, f, "k"); !o.Gone || o.Str != nil {
		t.Errorf("opened = %+v", o)
	}
}
