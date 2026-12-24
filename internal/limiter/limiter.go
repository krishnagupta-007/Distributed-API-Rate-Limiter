package limiter

import (
	"context"
	"time"
)

// Config defines the maximum number of requests allowed in a time window.
type Config struct {
	Limit  int
	Window time.Duration
}

// Result describes one atomic rate-limit decision.
type Result struct {
	Allowed    bool
	Remaining  int
	ResetAt    time.Time
	ResetAfter time.Duration
	RetryAfter time.Duration
}

// Store is the shared contract implemented by Redis-backed algorithms.
type Store interface {
	Allow(ctx context.Context, key string, cfg Config) (Result, error)
}
