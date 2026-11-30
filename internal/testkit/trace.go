// Package testkit holds helpers shared by every test package: the suite-wide
// forbidden-command trace check, the integration-server env lookup and golden
// file comparison.
package testkit

import "github.com/VictorArsjad/tardis/internal/executor"

// TB is the subset of testing.TB the helpers use, so they can be tested. It
// is a superset of executor.TB, so any testkit.TB can be given to NewFake.
type TB interface {
	Helper()
	Cleanup(func())
	Errorf(format string, args ...any)
	Skipf(format string, args ...any)
	Fatalf(format string, args ...any)
}

// ForbiddenSent returns the display of every recorded command that NFR-10 forbids.
func ForbiddenSent(ex executor.Executor) []string {
	return executor.ForbiddenIn(ex.Records())
}

// Guard fails the test at cleanup if ex was ever sent a forbidden command.
// Call it right after creating an executor in any test.
func Guard(t TB, ex executor.Executor) {
	t.Helper()
	t.Cleanup(func() {
		for _, v := range ForbiddenSent(ex) {
			t.Errorf("forbidden command sent (NFR-10): %s", v)
		}
	})
}
