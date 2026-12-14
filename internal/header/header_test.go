package header_test

import (
	"context"
	"errors"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/header"
)

const info74 = "redis_version:7.4.1\r\nrole:master\r\nconnected_clients:3\r\nused_memory_human:1.00M\r\n"

func ok(v any) executor.Result { return executor.Result{Reply: executor.Reply{Value: v}} }
func bad(msg string) executor.Result {
	return executor.Result{Reply: executor.Reply{Err: errors.New(msg)}}
}

func TestHEAD1_ViewShowsEveryField(t *testing.T) {
	s, err := header.State{}.Apply(ok(info74), ok(int64(1204)))
	if err != nil {
		t.Fatal(err)
	}
	got := s.View("localhost:6379", 0, "")
	want := " localhost:6379  db0  Redis 7.4.1  master  keys 1204  mem 1.00M  clients 3"
	if strings.TrimRight(got, " ") != want {
		t.Errorf("view = %q\nwant   %q", got, want)
	}
}

func TestHEAD1_MissingFieldsShowDash(t *testing.T) {
	got := header.State{}.View("h:1", 2, "")
	want := " h:1  db2  -  -  keys -  mem -  clients -"
	if strings.TrimRight(got, " ") != want {
		t.Errorf("view = %q\nwant   %q", got, want)
	}
}

func TestHEAD3_FailedRefreshKeepsValuesAndMarksStale(t *testing.T) {
	s, _ := header.State{}.Apply(ok(info74), ok(int64(7)))
	s2, err := s.Apply(bad("LOADING"), ok(int64(9)))
	if err == nil || !strings.Contains(err.Error(), "LOADING") {
		t.Fatalf("err = %v, want it to carry the server message", err)
	}
	got := s2.View("h:1", 0, "")
	if !strings.Contains(got, "keys 7") || !s2.Stale {
		t.Errorf("view = %q, stale = %v; want old key count and stale", got, s2.Stale)
	}
	if strings.Contains(got, "stale") { // the app draws the one (stale) mark
		t.Errorf("view = %q, must not draw the stale mark itself", got)
	}
	s3, err := s2.Apply(ok(info74), ok(int64(9)))
	if err != nil || s3.Stale {
		t.Errorf("a good refresh must clear stale: %v %v", err, s3.Stale)
	}
}

func TestHEAD1_MalformedDbsizeShowsDashNotZero(t *testing.T) {
	for name, v := range map[string]any{"string": "oops", "nil": nil, "int": 5} {
		t.Run(name, func(t *testing.T) {
			s, err := header.State{}.Apply(ok(info74), ok(v))
			if err != nil {
				t.Fatal(err)
			}
			if got := s.View("h:1", 0, ""); !strings.Contains(got, "keys -  ") {
				t.Errorf("view = %q, want keys -", got)
			}
		})
	}
}

func TestHEAD1_RowsAreTwoAlignedLabelledColumns(t *testing.T) {
	s, _ := header.State{}.Apply(ok(info74), ok(int64(42)))
	got := s.Rows("127.0.0.1:6379", 0, 80, "")
	want := []string{
		" Server:  127.0.0.1:6379 db0    Keys:    42",
		" Version: Redis 7.4.1           Memory:  1.00M",
		" Role:    master                Clients: 3",
	}
	if len(got) != 3 {
		t.Fatalf("rows = %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %q\nwant    %q", i, got[i], want[i])
		}
	}
}

func TestHEAD1_RowsShowDashForMissingValues(t *testing.T) {
	got := header.State{}.Rows("h:1", 2, 80, "")
	want := []string{" Server:  h:1 db2    Keys:    -", " Version: -          Memory:  -", " Role:    -          Clients: -"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %q\nwant    %q", i, got[i], want[i])
		}
	}
}

func TestHEAD1_RowsAlignByScreenColumnsWithWideRunes(t *testing.T) {
	s, _ := header.State{}.Apply(ok(info74), ok(int64(42)))
	rows := s.Rows("日本語:6379", 0, 80, "") // 3 wide runes are 6 columns
	col := func(row, label string) int {
		i := strings.Index(row, label)
		if i < 0 {
			t.Fatalf("row %q has no %q", row, label)
		}
		return ansi.StringWidth(row[:i])
	}
	a, b, c := col(rows[0], "Keys:"), col(rows[1], "Memory:"), col(rows[2], "Clients:")
	if a != b || b != c {
		t.Errorf("second column starts at columns %d, %d, %d; want one column\n%s", a, b, c, strings.Join(rows, "\n"))
	}
}

// HEAD-4: the padlock (2 cells) or [RO] sits after db<N> on the Server row,
// and the second column stays aligned: they are placed before the join.
func TestHEAD4_PadlockKeepsTheSecondColumnAligned(t *testing.T) {
	s, _ := header.State{}.Apply(ok(info74), ok(int64(42)))
	col := func(row, label string) int {
		i := strings.Index(row, label)
		if i < 0 {
			t.Fatalf("row %q has no %q", row, label)
		}
		return ansi.StringWidth(row[:i])
	}
	for _, lock := range []string{" 🔒", " [RO]"} {
		rows := s.Rows("127.0.0.1:6379", 0, 80, lock)
		if !strings.Contains(rows[0], "db0"+lock) {
			t.Errorf("lock %q: server row = %q", lock, rows[0])
		}
		a, b, c := col(rows[0], "Keys:"), col(rows[1], "Memory:"), col(rows[2], "Clients:")
		if a != b || b != c {
			t.Errorf("lock %q: second column starts at %d, %d, %d; want one column\n%s", lock, a, b, c, strings.Join(rows, "\n"))
		}
		if v := s.View("h:1", 0, lock); !strings.Contains(v, "db0"+lock+"  ") {
			t.Errorf("lock %q: one-line view = %q", lock, v)
		}
	}
}

func TestHEAD1_RowsCutOnlyFirstColumn(t *testing.T) {
	s, _ := header.State{}.Apply(ok(info74), ok(int64(42)))
	got := s.Rows("redis-primary.payments:6379", 0, 36, "")
	// 36 columns less the gap (4) and the second column (14) leave 18.
	want := []string{
		" Server:  redis-p…    Keys:    42",
		" Version: Redis 7…    Memory:  1.00M",
		" Role:    master      Clients: 3",
	}
	if len(got) != len(want) {
		t.Fatalf("rows = %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %q\nwant    %q", i, got[i], want[i])
		}
		if w := ansi.StringWidth(got[i]); w > 36 {
			t.Errorf("row %d is %d columns, want at most 36", i, w)
		}
	}
}

// CAP-3: a part the server does not serve (skipped, or answered denied) shows
// "-"; it is not a failed refresh, so it is neither stale nor an error.
func TestCAP3_UnservedPartsShowDashAndAreNotStale(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("INFO", executor.Reply{Err: errors.New("NOPERM this user has no permissions to run the 'info' command")}, 0)
	denied := f.Do(context.Background(), executor.Cmd{Args: []any{"INFO"}})
	dbs := ok(int64(12))

	for name, info := range map[string]*executor.Result{"skipped": nil, "denied": &denied} {
		t.Run(name, func(t *testing.T) {
			s, err := header.State{}.ApplyParts(info, &dbs)
			if err != nil || s.Stale {
				t.Fatalf("err = %v, stale = %v; want neither", err, s.Stale)
			}
			want := " h:1  db0  -  -  keys 12  mem -  clients -"
			if got := strings.TrimRight(s.View("h:1", 0, ""), " "); got != want {
				t.Errorf("view = %q\nwant   %q", got, want)
			}
		})
	}
	// the other part still updates, and a real failure of it is still stale
	s, _ := header.State{}.ApplyParts(nil, &dbs)
	s, err := s.ApplyParts(nil, ptr(bad("LOADING")))
	if err == nil || !s.Stale || !strings.Contains(s.View("h:1", 0, ""), "keys 12") {
		t.Errorf("err = %v, stale = %v, view = %q", err, s.Stale, s.View("h:1", 0, ""))
	}
}

func ptr(r executor.Result) *executor.Result { return &r }
