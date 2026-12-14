package testkit_test

import (
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

func TestVIEW2_UnboundedReadCheckFiresOnWholeValueReads(t *testing.T) {
	for _, args := range [][]any{
		{"GET", "k"}, {"get", "k"}, {"HGETALL", "h"}, {"SMEMBERS", "s"},
		{"LRANGE", "l", 0, -1}, {"ZRANGE", "z", 0, -1, "WITHSCORES"},
		{"XRANGE", "s", "-", "+"}, {"xrevrange", "s", "+", "-"}, {"XRANGE", "s", "-", "+", "COUNT"},
	} {
		f := executor.NewFake(&recTB{})
		send(f, args...)
		if v := testkit.UnboundedReadsIn(f.Records()); len(v) != 1 {
			t.Errorf("%v: want 1 violation, got %v", args, v)
		}
	}
}

func TestVIEW2_UnboundedReadCheckAllowsBoundedReads(t *testing.T) {
	f := executor.NewFake(&recTB{})
	for _, args := range [][]any{
		{"GETRANGE", "k", 0, 65535}, {"HSCAN", "h", 0, "COUNT", 1000}, {"SSCAN", "s", 0, "COUNT", 1000},
		{"LRANGE", "l", 0, 999}, {"ZRANGE", "z", 0, 999, "WITHSCORES"}, {"STRLEN", "GET"},
		{"XLEN", "s"}, {"XRANGE", "s", "-", "+", "COUNT", 100}, {"XREVRANGE", "s", "+", "-", "COUNT", 100},
	} {
		send(f, args...)
	}
	if v := testkit.UnboundedReadsIn(f.Records()); len(v) != 0 {
		t.Errorf("unexpected: %v", v)
	}
}

func TestVIEW2_GuardValueReadsFailsAtCleanup(t *testing.T) {
	tb := &recTB{}
	f := executor.NewFake(&recTB{})
	testkit.GuardValueReads(tb, f)
	send(f, "GET", "k")
	for _, c := range tb.cleanups {
		c()
	}
	if len(tb.errs) != 1 || !strings.Contains(tb.errs[0], "GET k") {
		t.Errorf("errs = %v", tb.errs)
	}
}
