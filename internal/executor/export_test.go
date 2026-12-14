package executor

import "time"

// SetRetireDelay shortens the life of a retired client without touching the
// call timeout, so a test can watch retirement happen while its calls keep a
// timeout that -race cannot trip.
func (r *Redis) SetRetireDelay(d time.Duration) { r.retireAfter = d }

// Retired is how many replaced clients are still waiting to be closed.
func (r *Redis) Retired() int {
	r.clientMu.Lock()
	defer r.clientMu.Unlock()
	return len(r.retired)
}

// SetTimeout shortens the call timeout, so a test can watch one expire.
func (r *Redis) SetTimeout(d time.Duration) { r.timeout = d }
