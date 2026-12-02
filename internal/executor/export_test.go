package executor

import "time"

// SetTimeout shortens the call timeout (and with it the life of a retired
// client) for tests.
func (r *Redis) SetTimeout(d time.Duration) { r.timeout = d }

// Retired is how many replaced clients are still waiting to be closed.
func (r *Redis) Retired() int {
	r.clientMu.Lock()
	defer r.clientMu.Unlock()
	return len(r.retired)
}
