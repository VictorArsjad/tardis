package flash_test

import (
	"testing"
	"time"

	"github.com/VictorArsjad/tardis/internal/flash"
	_ "github.com/VictorArsjad/tardis/internal/testkit" // defines the -update flag
)

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func current(q *flash.Queue, at time.Time) string {
	m, ok := q.Current(at)
	if !ok {
		return ""
	}
	return m.Text
}

func TestHELP5_InfoShownForAboutThreeSeconds(t *testing.T) {
	q := flash.New()
	q.Push(t0, flash.Info, "key deleted")
	if got := current(q, t0); got != "key deleted" {
		t.Fatalf("at push: %q", got)
	}
	if got := current(q, t0.Add(2900*time.Millisecond)); got != "key deleted" {
		t.Errorf("at 2.9s: %q, want still shown", got)
	}
	if got := current(q, t0.Add(3*time.Second)); got != "" {
		t.Errorf("at 3s: %q, want gone", got)
	}
}

func TestHELP5_ErrorShownForAboutSixSeconds(t *testing.T) {
	q := flash.New()
	q.Push(t0, flash.Error, "boom")
	if got := current(q, t0.Add(5900*time.Millisecond)); got != "boom" {
		t.Errorf("at 5.9s: %q, want still shown", got)
	}
	if got := current(q, t0.Add(6*time.Second)); got != "" {
		t.Errorf("at 6s: %q, want gone", got)
	}
}

func TestHELP5_QueuedMessagesShowOneAfterAnother(t *testing.T) {
	q := flash.New()
	q.Push(t0, flash.Info, "first")
	q.Push(t0, flash.Info, "second")
	if got := current(q, t0.Add(time.Second)); got != "first" {
		t.Errorf("at 1s: %q", got)
	}
	if got := current(q, t0.Add(3*time.Second)); got != "second" {
		t.Errorf("at 3s: %q", got)
	}
	if got := current(q, t0.Add(5900*time.Millisecond)); got != "second" {
		t.Errorf("second must get its own full 3s, at 5.9s: %q", got)
	}
	if got := current(q, t0.Add(6*time.Second)); got != "" {
		t.Errorf("at 6s: %q", got)
	}
}

func TestHELP5_NextChangeSaysWhenToRepaint(t *testing.T) {
	q := flash.New()
	if _, ok := q.NextChange(t0); ok {
		t.Fatal("empty queue has no next change")
	}
	q.Push(t0, flash.Error, "boom")
	d, ok := q.NextChange(t0.Add(time.Second))
	if !ok || d != 5*time.Second {
		t.Errorf("NextChange = %v, %v; want 5s", d, ok)
	}
}

func TestHELP5_QueueIsBounded(t *testing.T) {
	q := flash.New()
	for i := 0; i < 50; i++ {
		q.Push(t0, flash.Info, "m")
	}
	if n := q.Len(); n > 8 {
		t.Errorf("Len = %d, want a small cap", n)
	}
}

func TestHELP5_PushDropsRepeatOfTheLastMessage(t *testing.T) {
	q := flash.New()
	q.Push(t0, flash.Warn, "INFO: LOADING")
	q.Push(t0, flash.Warn, "INFO: LOADING")
	q.Push(t0, flash.Error, "INFO: LOADING") // other level: kept
	q.Push(t0, flash.Error, "other")
	if n := q.Len(); n != 3 {
		t.Errorf("Len = %d, want 3 (one repeat dropped)", n)
	}
}
