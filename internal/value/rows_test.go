package value_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/testkit"
	"github.com/VictorArsjad/tardis/internal/value"
)

func hashKS(fs ...testkit.Field) *testkit.Keyspace {
	return &testkit.Keyspace{Names: []string{"h"}, Hashes: map[string][]testkit.Field{"h": fs}}
}

func table(t *testing.T, w value.Window) value.Table {
	t.Helper()
	tb, ok := w.(value.Table)
	if !ok {
		t.Fatalf("%T is not a Table", w)
	}
	return tb
}

// A single huge value arrives whole from HSCAN (known limit), but what is
// held and drawn is bounded.
func TestVIEW4_AHugeValueIsCutToACapWhenTheWindowIsBuilt(t *testing.T) {
	huge := strings.Repeat("é", 1<<20) // 2 MB
	f, ctx := setup(t, hashKS(testkit.Field{Name: "f", Value: huge}))
	tb := table(t, open(t, ctx, f, "h").Window)
	rows, _ := tb.Cells(value.Text, false)
	if got := rows[0][1]; len(got) > 1100 || !strings.HasSuffix(got, "…") || !strings.HasPrefix(got, "éé") {
		t.Errorf("cell = %d bytes, %q…", len(got), got[:min(20, len(got))])
	}
	rows, _ = tb.Cells(value.Hex, true)
	if got := rows[0][1]; !strings.HasSuffix(got, "…") || len(got) > 32*3+4 {
		t.Errorf("hex cell = %q", got)
	}
}

// The size can be stale: a key HLEN called small may have grown. The window
// stops at ~1,000 elements and the rest pages.
func TestVIEW4_AHashThatGrewAfterHLENIsStillOneWindow(t *testing.T) {
	fs := make([]testkit.Field, 3000)
	for i := range fs {
		fs[i] = testkit.Field{Name: fmt.Sprintf("f%d", i), Value: "v"}
	}
	ks := hashKS(fs...)
	f, ctx := setup(t, ks)
	f.ScriptFunc("HLEN", func([]any) executorReply { return executorReply{Value: int64(5)} })
	w := open(t, ctx, f, "h").Window
	if !w.More() || len(table(t, w).Header()) != 2 {
		t.Fatalf("window = %+v", w)
	}
	if rows, _ := table(t, w).Cells(value.Text, false); len(rows) != 1000 {
		t.Errorf("%d rows", len(rows))
	}
	if !strings.HasPrefix(w.Title(), "HLEN 5  rows 1–1000") {
		t.Errorf("title = %q", w.Title())
	}
}

func TestVIEW4_NextAtTheEndIsErrEndAndNothingIsSent(t *testing.T) {
	f, ctx := setup(t, hashKS(testkit.Field{Name: "a", Value: "1"}))
	w := open(t, ctx, f, "h").Window
	n := len(sent(f))
	got, err := w.Next(ctx, f, "h")
	if !errors.Is(err, value.ErrEnd) || got.More() || len(sent(f)) != n {
		t.Errorf("Next = %v, %v; sent %v", got, err, sent(f)[n:])
	}
}

func TestVIEW10_DetectIsTheCommonFormatOrText(t *testing.T) {
	f, ctx := setup(t, hashKS(testkit.Field{Name: "a", Value: `{"x":1}`}, testkit.Field{Name: "b", Value: `[1]`}))
	if got := open(t, ctx, f, "h").Window.Detect(); got != value.JSON {
		t.Errorf("all JSON: %v", got)
	}
	f, ctx = setup(t, hashKS(testkit.Field{Name: "a", Value: `{"x":1}`}, testkit.Field{Name: "b", Value: "plain"}))
	if got := open(t, ctx, f, "h").Window.Detect(); got != value.Text {
		t.Errorf("mixed: %v", got)
	}
}
