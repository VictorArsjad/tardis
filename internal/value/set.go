package value

import (
	"context"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// openSet reads SCARD, then SSCAN windows (VIEW-6): a set is never read with
// SMEMBERS. The window's rows are MEMBER.
func openSet(ctx context.Context, exec executor.Executor, key string) (Window, error) {
	return setSpec.open(ctx, exec, key)
}
