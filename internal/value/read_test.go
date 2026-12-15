package value_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
	"github.com/VictorArsjad/tardis/internal/value"
)

func setup(t *testing.T, ks *testkit.Keyspace) (*executor.Fake, context.Context) {
	t.Helper()
	f := executor.NewFake(t)
	testkit.GuardValueReads(t, f) // no read of a value is ever unbounded, even after STRLEN says small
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

func open(t *testing.T, ctx context.Context, f *executor.Fake, key string) value.Opened {
	t.Helper()
	o, err := value.Open(ctx, f, key)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return o
}

// bytesOf is the window's text-format lines joined: the string's bytes for
// the ASCII values these tests use.
func bytesOf(w value.Window) string {
	lines, _ := w.(value.TextWindow).Lines(value.Text)
	return strings.Join(lines, "\n")
}

func TestVIEW1_OpenAsksTypeTTLAndSizeBeforeReadingAnything(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": "hello"}, TTLs: map[string]int64{"k": 60}}
	f, ctx := setup(t, ks)
	o := open(t, ctx, f, "k")
	if got := strings.Join(sent(f), " | "); got != "TYPE k | TTL k | STRLEN k | GETRANGE k 0 65535" {
		t.Errorf("sent %s", got)
	}
	if o.Info != (value.Info{Type: "string", TTL: 60}) || o.Info.Gone() {
		t.Fatalf("info = %+v", o.Info)
	}
	if o.Window.Title() != "STRLEN 5" || bytesOf(o.Window) != "hello" || o.Window.More() || o.Window.Empty() {
		t.Errorf("window = %q %q", o.Window.Title(), bytesOf(o.Window))
	}
}

func TestVIEW1_ProbeIsTheTypeAndTTLPipelineAlone(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": "v"}, TTLs: map[string]int64{"k": 9}}
	f, ctx := setup(t, ks)
	info, err := value.Probe(ctx, f, "k")
	if err != nil || info != (value.Info{Type: "string", TTL: 9}) {
		t.Errorf("Probe = %+v, %v", info, err)
	}
	if got := strings.Join(sent(f), " | "); got != "TYPE k | TTL k" {
		t.Errorf("sent %s", got)
	}
	f.Script("TTL", executor.Reply{Err: errString("LOADING")}, 0)
	if _, err := value.Probe(ctx, f, "k"); err == nil {
		t.Error("a failed TTL must be an error")
	}
}

func TestVIEW2_TypeAndTTLShareOnePipeline(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": "v"}}
	f, ctx := setup(t, ks)
	open(t, ctx, f, "k")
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
	w := open(t, ctx, f, "k").Window
	if got := strings.Join(sent(f), " | "); got != "TYPE k | TTL k | STRLEN k | GETRANGE k 0 65535" {
		t.Errorf("sent %s", got)
	}
	if w.Title() != "GETRANGE 0-65535 of 65537" || !w.More() || len(bytesOf(w)) != value.PageSize {
		t.Errorf("window: %s, %d bytes", w.Title(), len(bytesOf(w)))
	}
}

func TestVIEW3_AStringOfExactlyTheThresholdIsReadWholeWithOneGETRANGE(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": strings.Repeat("x", value.PageSize)}}
	f, ctx := setup(t, ks)
	w := open(t, ctx, f, "k").Window
	if got := sent(f); got[len(got)-1] != "GETRANGE k 0 65535" {
		t.Errorf("sent %v", got)
	}
	if w.More() || !strings.HasPrefix(w.Title(), "STRLEN ") {
		t.Errorf("window = %s more %v", w.Title(), w.More())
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
	w := open(t, ctx, f, "k").Window
	n := len(f.Records())

	w, err := w.Next(ctx, f, "k")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sent(f)[n:], " | "); got != "GETRANGE k 65536 131071" {
		t.Errorf("sent %s", got)
	}
	if w.Title() != "GETRANGE 65536-131071 of 131082" || !w.More() || bytesOf(w) != b.String()[65536:131072] {
		t.Errorf("second window: %s", w.Title())
	}
	w, _ = w.Next(ctx, f, "k")
	if w.Title() != "GETRANGE 131072-131081 of 131082" || w.More() || bytesOf(w) != b.String()[131072:] {
		t.Errorf("last window: %s more %v", w.Title(), w.More())
	}
	if _, err := w.Next(ctx, f, "k"); !errors.Is(err, value.ErrEnd) {
		t.Errorf("Next at the end = %v, want ErrEnd", err)
	}
}

func TestVIEW3_NextAfterTheStringShrankIsTheEnd(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": strings.Repeat("x", value.PageSize+10)}}
	f, ctx := setup(t, ks)
	w := open(t, ctx, f, "k").Window
	ks.Values["k"] = "short" // nothing is left at offset 65536
	w, err := w.Next(ctx, f, "k")
	if !errors.Is(err, value.ErrEnd) || w.More() || w.Title() != "STRLEN 65536" {
		t.Errorf("window %s more %v err %v", w.Title(), w.More(), err)
	}
}

func TestVIEW3_BinaryBytesSurviveTheRead(t *testing.T) {
	raw := "\x00\xff\xfe\x80abc"
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": raw}}
	f, ctx := setup(t, ks)
	w := open(t, ctx, f, "k").Window
	if w.Detect() != value.Hex {
		t.Errorf("Detect = %v", w.Detect())
	}
	lines, _ := w.(value.TextWindow).Lines(value.Hex)
	if !strings.Contains(lines[0], "00 ff fe 80 61 62 63") {
		t.Errorf("hex = %q", lines[0])
	}
}

func TestVIEW1_AnEmptyStringIsAnEmptyWindow(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": ""}}
	f, ctx := setup(t, ks)
	if w := open(t, ctx, f, "k").Window; !w.Empty() || w.Title() != "STRLEN 0" {
		t.Errorf("window = %v %s", w.Empty(), w.Title())
	}
}

func TestVIEW12_AKeyThatIsGoneIsReportedNotRead(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Types: map[string]string{"k": "none"}}
	f, ctx := setup(t, ks)
	o := open(t, ctx, f, "k")
	if !o.Info.Gone() || o.Window != nil {
		t.Errorf("opened = %+v", o)
	}
	if got := strings.Join(sent(f), " | "); got != "TYPE k | TTL k" {
		t.Errorf("sent %s", got)
	}
}

func TestVIEW12_AKeyThatExpiresBetweenSizeAndReadIsGone(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": "v"}}
	f, ctx := setup(t, ks)
	f.ScriptFunc("GETRANGE", func([]any) executor.Reply { return executor.Reply{Value: ""} }) // GETRANGE of a missing key is ""
	if o := open(t, ctx, f, "k"); !o.Info.Gone() || o.Window != nil {
		t.Errorf("opened = %+v", o)
	}
}

func TestVIEW9_OtherTypesAreReportedWithoutReadingTheValue(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"h"}, Types: map[string]string{"h": "ReJSON-RL"}, TTLs: map[string]int64{"h": 30}}
	f, ctx := setup(t, ks)
	o := open(t, ctx, f, "h")
	if o.Info != (value.Info{Type: "ReJSON-RL", TTL: 30}) || o.Window != nil {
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
	if _, err := value.Open(ctx, f, "k"); err == nil || !strings.Contains(err.Error(), "LOADING") {
		t.Errorf("err = %v", err)
	}
}

// STRLEN said small, then the string grew before the read. Redis answers
// GETRANGE key 0 65535 with at most PageSize bytes whatever the key grew to,
// so the window is one page and tardis never holds more. (The window is sized
// by STRLEN's answer: the grown tail pages in only after a fresh look.)
func TestVIEW2_AStringThatGrewAfterSTRLENIsStillReadAsOneBoundedWindow(t *testing.T) {
	grown := strings.Repeat("x", 3*value.PageSize)
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": "tiny"}}
	f, ctx := setup(t, ks)
	f.ScriptFunc("GETRANGE", func(args []any) executor.Reply {
		var start, end int
		fmt.Sscan(fmt.Sprint(args[2]), &start)
		fmt.Sscan(fmt.Sprint(args[3]), &end)
		return executor.Reply{Value: grown[start : end+1]} // Redis semantics: bounded by the range
	})
	w := open(t, ctx, f, "k").Window
	if len(bytesOf(w)) > value.PageSize {
		t.Fatalf("a window of %d bytes, over one page", len(bytesOf(w)))
	}
	if got := strings.Join(sent(f), " | "); got != "TYPE k | TTL k | STRLEN k | GETRANGE k 0 65535" {
		t.Errorf("sent %s", got)
	}
}

// An empty first window of a string STRLEN called large means the key
// vanished or shrank between the two: it is gone, not a 0--1 window.
func TestVIEW12_AnEmptyWindowOfANonEmptyStringMeansTheKeyIsGone(t *testing.T) {
	ks := &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": strings.Repeat("x", value.PageSize+1)}}
	f, ctx := setup(t, ks)
	f.ScriptFunc("GETRANGE", func([]any) executor.Reply { return executor.Reply{Value: ""} })
	if o := open(t, ctx, f, "k"); !o.Info.Gone() || o.Window != nil {
		t.Errorf("opened = %+v", o)
	}
}

type errString string

func (e errString) Error() string { return string(e) }
