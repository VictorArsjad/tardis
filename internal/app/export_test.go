package app

import "time"

// Exports for the external tests: the real constants, not copies of them.
const (
	RefreshEvery = refreshEvery
	RetryFirst   = retryFirst
	RetryMax     = retryMax
)

// Backoff is the wait before reconnect probe number attempt.
func Backoff(attempt int) time.Duration { return backoff(attempt) }
