package value

import (
	"context"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// openHash reads HLEN, then HSCAN windows (VIEW-4): a hash is never read with
// HGETALL. The window's rows are FIELD and VALUE.
func openHash(ctx context.Context, exec executor.Executor, key string) (Window, error) {
	return hashSpec.open(ctx, exec, key)
}
