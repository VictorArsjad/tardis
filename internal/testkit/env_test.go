package testkit_test

import (
	"testing"

	"github.com/VictorArsjad/tardis/internal/testkit"
)

func TestEnv_SetVariableIsReturned(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv(testkit.EnvRedis, "127.0.0.1:16379")
	tb := &recTB{}
	if got := testkit.Server(tb, testkit.EnvRedis); got != "127.0.0.1:16379" {
		t.Errorf("got %q", got)
	}
	if tb.skipped != "" || tb.fatal != "" {
		t.Errorf("unexpected skip/fatal: %q %q", tb.skipped, tb.fatal)
	}
}

func TestEnv_MissingSkipsLocally(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv(testkit.EnvRedisTLS, "")
	tb := &recTB{}
	testkit.Server(tb, testkit.EnvRedisTLS)
	if tb.skipped == "" || tb.fatal != "" {
		t.Errorf("want skip only, got skipped=%q fatal=%q", tb.skipped, tb.fatal)
	}
}

func TestEnv_MissingFailsInCI(t *testing.T) {
	t.Setenv("CI", "true")
	t.Setenv(testkit.EnvRedisCluster, "")
	tb := &recTB{}
	testkit.Server(tb, testkit.EnvRedisCluster)
	if tb.fatal == "" || tb.skipped != "" {
		t.Errorf("want fatal only, got skipped=%q fatal=%q", tb.skipped, tb.fatal)
	}
}
