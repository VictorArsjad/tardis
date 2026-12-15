package flash_test

import (
	"testing"
	"time"

	"github.com/VictorArsjad/tardis/internal/flash"
	_ "github.com/VictorArsjad/tardis/internal/testkit" // defines the -update flag
)

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

// at expires what is due at the given time, then reads the front message.
func at(q *flash.Queue, now time.Time) string {
	*q = q.Expire(now)
	m, ok := q.Front()
	if !ok {
		return ""
	}
	return m.Text
}

func TestHELP5_InfoShownForAboutThreeSeconds(t *testing.T) {
	var q flash.Queue
	q = q.Push(t0, flash.Info, "key deleted")
	if got := at(&q, t0); got != "key deleted" {
		t.Fatalf("at push: %q", got)
	}
	if got := at(&q, t0.Add(2900*time.Millisecond)); got != "key deleted" {
		t.Errorf("at 2.9s: %q, want still shown", got)
	}
	if got := at(&q, t0.Add(3*time.Second)); got != "" {
		t.Errorf("at 3s: %q, want gone", got)
	}
}

func TestHELP5_ErrorShownForAboutSixSeconds(t *testing.T) {
	var q flash.Queue
	q = q.Push(t0, flash.Error, "boom")
	if got := at(&q, t0.Add(5900*time.Millisecond)); got != "boom" {
		t.Errorf("at 5.9s: %q, want still shown", got)
	}
	if got := at(&q, t0.Add(6*time.Second)); got != "" {
		t.Errorf("at 6s: %q, want gone", got)
	}
}

func TestHELP5_QueuedMessagesShowOneAfterAnother(t *testing.T) {
	var q flash.Queue
	q = q.Push(t0, flash.Info, "first")
	q = q.Push(t0, flash.Info, "second")
	if got := at(&q, t0.Add(time.Second)); got != "first" {
		t.Errorf("at 1s: %q", got)
	}
	if got := at(&q, t0.Add(3*time.Second)); got != "second" {
		t.Errorf("at 3s: %q", got)
	}
	if got := at(&q, t0.Add(5900*time.Millisecond)); got != "second" {
		t.Errorf("second must get its own full 3s, at 5.9s: %q", got)
	}
	if got := at(&q, t0.Add(6*time.Second)); got != "" {
		t.Errorf("at 6s: %q", got)
	}
}

func TestHELP5_DeadlineSaysWhenToExpire(t *testing.T) {
	var q flash.Queue
	if _, ok := q.Deadline(); ok {
		t.Fatal("empty queue has no deadline")
	}
	q = q.Push(t0, flash.Error, "boom")
	d, ok := q.Deadline()
	if !ok || !d.Equal(t0.Add(6*time.Second)) {
		t.Errorf("Deadline = %v, %v; want t0+6s", d, ok)
	}
}

func TestHELP5_QueueIsBounded(t *testing.T) {
	var q flash.Queue
	for i := 0; i < 50; i++ {
		q = q.Push(t0, flash.Info, "m"+string(rune('a'+i%26)))
	}
	if n := q.Len(); n > 8 {
		t.Errorf("Len = %d, want a small cap", n)
	}
}

func TestHELP5_PushDropsRepeatOfTheLastMessage(t *testing.T) {
	var q flash.Queue
	q = q.Push(t0, flash.Warn, "INFO: LOADING")
	q = q.Push(t0, flash.Warn, "INFO: LOADING")
	q = q.Push(t0, flash.Error, "INFO: LOADING") // other level: kept
	q = q.Push(t0, flash.Error, "other")
	if n := q.Len(); n != 3 {
		t.Errorf("Len = %d, want 3 (one repeat dropped)", n)
	}
}

func TestHELP5_FrontAndPushDoNotChangeTheReceiver(t *testing.T) {
	var q flash.Queue
	q = q.Push(t0, flash.Info, "a")
	_ = q.Push(t0, flash.Info, "b")
	_, _ = q.Front()
	if q.Len() != 1 {
		t.Errorf("Len = %d, a pushed copy must not leak into the original", q.Len())
	}
	if m, _ := q.Front(); m.Text != "a" {
		t.Errorf("front = %q", m.Text)
	}
}

// MIN-3: each entry carries its own command-bar qualifier to the front;
// expiry never recomputes it from whatever is newest then.
func TestMIN3_FrontBarIsPerEntry(t *testing.T) {
	var q flash.Queue
	if q.FrontBar() {
		t.Fatal("empty queue has no qualifier")
	}
	q = q.PushBar(t0, flash.Warn, "capped", false)
	q = q.PushBar(t0, flash.Info, "created", true)
	if q.FrontBar() {
		t.Error("the front (capped) entry must not carry the queued entry's qualifier")
	}
	if got := at(&q, t0.Add(3*time.Second)); got != "created" || !q.FrontBar() {
		t.Errorf("after expiry front = %q bar = %v, want the queued entry with its own qualifier", got, q.FrontBar())
	}
	if got := at(&q, t0.Add(6*time.Second)); got != "" || q.FrontBar() {
		t.Errorf("after the second expiry front = %q bar = %v, want empty", got, q.FrontBar())
	}
	q = q.Push(t0, flash.Info, "plain")
	if q.FrontBar() {
		t.Error("Push without PushBar carries no qualifier")
	}
	q = q.PushBar(t0, flash.Info, "written", true).Clear()
	if q.Len() != 0 || q.FrontBar() {
		t.Error("Clear must empty the queue and its qualifier")
	}
}

func TestHELP5_PushKeepsOnlyTheOneLineOfTextShown(t *testing.T) {
	var q flash.Queue
	q = q.Push(t0, flash.Error, " \x1b[31mERR\x1b[0m first\r\n\tsecond \n")
	if m, _ := q.Front(); m.Text != "ERR first second" {
		t.Errorf("text = %q, want one line without escapes", m.Text)
	}
	q = q.Push(t0, flash.Error, "ERR first second") // shows the same: a repeat
	if n := q.Len(); n != 1 {
		t.Errorf("Len = %d, want 1: duplicates are compared as shown", n)
	}
}
