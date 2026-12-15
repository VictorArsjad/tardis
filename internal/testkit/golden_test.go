package testkit_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/VictorArsjad/tardis/internal/testkit"
)

// setUpdate pins -update for one test and restores the caller's value, so the
// tests behave the same under `go test ./... -update`.
func setUpdate(t *testing.T, v bool) {
	old := *testkit.Update
	*testkit.Update = v
	t.Cleanup(func() { *testkit.Update = old })
}

func TestGolden_MatchPasses(t *testing.T) {
	setUpdate(t, false)
	path := filepath.Join(t.TempDir(), "a.golden")
	os.WriteFile(path, []byte("hello\n"), 0o644)
	tb := &recTB{}
	testkit.Golden(tb, path, "hello\n")
	if len(tb.errs) != 0 || tb.fatal != "" {
		t.Errorf("errs=%v fatal=%q", tb.errs, tb.fatal)
	}
}

func TestGolden_MismatchFails(t *testing.T) {
	setUpdate(t, false)
	path := filepath.Join(t.TempDir(), "a.golden")
	os.WriteFile(path, []byte("hello\n"), 0o644)
	tb := &recTB{}
	testkit.Golden(tb, path, "bye\n")
	if len(tb.errs) != 1 {
		t.Errorf("want one error, got %v", tb.errs)
	}
}

func TestGolden_MissingFileFails(t *testing.T) {
	setUpdate(t, false)
	tb := &recTB{}
	testkit.Golden(tb, filepath.Join(t.TempDir(), "nope.golden"), "x")
	if len(tb.errs)+len(tb.fatal) == 0 {
		t.Error("a missing golden file must fail")
	}
}

func TestGolden_UpdateRewrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "a.golden")
	setUpdate(t, true)
	tb := &recTB{}
	testkit.Golden(tb, path, "new\n")
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "new\n" {
		t.Errorf("file = %q, err = %v", got, err)
	}
	if len(tb.errs) != 0 || tb.fatal != "" {
		t.Errorf("errs=%v fatal=%q", tb.errs, tb.fatal)
	}
}
