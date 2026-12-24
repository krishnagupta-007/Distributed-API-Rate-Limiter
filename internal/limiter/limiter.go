package limiter

import (
	"context"
	"time"
)

type Config struct {
	Limit  int
	Window time.Duration
}

type Result struct {
	Allowed   bool
	Remaining int
	ResetAt   time.Time
}

type Store interface {
	Allow(ctx context.Context, key string, cfg Config) (Result, error)
}
