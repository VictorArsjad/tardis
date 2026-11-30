package header_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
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
	got := s.View("localhost:6379", 0, nil, 100)
	want := " localhost:6379  db0  Redis 7.4.1  master  keys 1204  mem 1.00M  clients 3"
	if strings.TrimRight(got, " ") != want {
		t.Errorf("view = %q\nwant   %q", got, want)
	}
}

func TestHEAD1_MissingFieldsShowDash(t *testing.T) {
	got := header.State{}.View("h:1", 2, nil, 100)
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
	got := s2.View("h:1", 0, nil, 100)
	if !strings.Contains(got, "keys 7") || !strings.Contains(got, "(stale)") {
		t.Errorf("view = %q, want old key count and (stale)", got)
	}
	s3, err := s2.Apply(ok(info74), ok(int64(9)))
	if err != nil || strings.Contains(s3.View("h:1", 0, nil, 100), "stale") {
		t.Errorf("a good refresh must clear stale: %v %q", err, s3.View("h:1", 0, nil, 100))
	}
}

func TestHELP5_FlashAtRightEndOfHeader(t *testing.T) {
	s, _ := header.State{}.Apply(ok(info74), ok(int64(1)))
	got := s.View("h:1", 0, &flash.Message{Level: flash.Info, Text: "key deleted"}, 90)
	if len([]rune(got)) != 90 || !strings.HasSuffix(got, "key deleted ") {
		t.Errorf("flash must end the %d-column line: %q", 90, got)
	}
}

func TestHELP5_FlashIsCutToFitNarrowTerminal(t *testing.T) {
	s, _ := header.State{}.Apply(ok(info74), ok(int64(1)))
	got := s.View("h:1", 0, &flash.Message{Level: flash.Error, Text: strings.Repeat("x", 200)}, 80)
	if n := len([]rune(got)); n > 80 {
		t.Errorf("view is %d columns wide, want at most 80", n)
	}
}

func TestHEAD1_MalformedDbsizeShowsDashNotZero(t *testing.T) {
	for name, v := range map[string]any{"string": "oops", "nil": nil, "int": 5} {
		t.Run(name, func(t *testing.T) {
			s, err := header.State{}.Apply(ok(info74), ok(v))
			if err != nil {
				t.Fatal(err)
			}
			if got := s.View("h:1", 0, nil, 100); !strings.Contains(got, "keys -  ") {
				t.Errorf("view = %q, want keys -", got)
			}
		})
	}
}
