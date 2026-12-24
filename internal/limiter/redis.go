package limiter

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

type algorithm string

const (
	tokenBucket   algorithm = "token_bucket"
	slidingWindow algorithm = "sliding_window"
)

type redisStore struct {
	client    *redis.Client
	script    *redis.Script
	algorithm algorithm
}

// NewTokenBucket creates a Redis-backed token bucket limiter.
func NewTokenBucket(client *redis.Client) Store {
	return &redisStore{client: client, algorithm: tokenBucket, script: redis.NewScript(tokenBucketScript)}
}

// NewSlidingWindow creates a Redis-backed exact sliding-window limiter.
func NewSlidingWindow(client *redis.Client) Store {
	return &redisStore{client: client, algorithm: slidingWindow, script: redis.NewScript(slidingWindowScript)}
}

// Redis TIME is used inside each Lua script so all application instances share
// one clock. Each script performs its read/decision/write sequence atomically.
const tokenBucketScript = `
local key = KEYS[1]
local capacity = tonumber(ARGV[1])
local window_ms = tonumber(ARGV[2])
local ttl_ms = tonumber(ARGV[3])
local clock = redis.call('TIME')
local now = tonumber(clock[1]) * 1000 + math.floor(tonumber(clock[2]) / 1000)
local refill_per_ms = capacity / window_ms

local values = redis.call('HMGET', key, 'tokens', 'updated')
local tokens = tonumber(values[1]) or capacity
local updated = tonumber(values[2]) or now
tokens = math.min(capacity, tokens + math.max(0, now - updated) * refill_per_ms)

local allowed = 0
if tokens >= 1 then
  tokens = tokens - 1
  allowed = 1
end

redis.call('HSET', key, 'tokens', tokens, 'updated', now)
redis.call('PEXPIRE', key, ttl_ms)

local remaining = math.floor(tokens)
local reset_ms = now + math.ceil((capacity - tokens) / refill_per_ms)
local retry_ms = 0
if allowed == 0 then
  retry_ms = math.ceil((1 - tokens) / refill_per_ms)
end
return {allowed, remaining, reset_ms, retry_ms, math.max(0, reset_ms - now)}
`

const slidingWindowScript = `
local key = KEYS[1]
local sequence_key = key .. ':sequence'
local limit = tonumber(ARGV[1])
local window_ms = tonumber(ARGV[2])
local ttl_ms = tonumber(ARGV[3])
local clock = redis.call('TIME')
local now = tonumber(clock[1]) * 1000 + math.floor(tonumber(clock[2]) / 1000)

redis.call('ZREMRANGEBYSCORE', key, '-inf', now - window_ms)
local count = redis.call('ZCARD', key)
local allowed = 0

if count < limit then
  local sequence = redis.call('INCR', sequence_key)
  redis.call('ZADD', key, now, tostring(now) .. '-' .. tostring(sequence))
  count = count + 1
  allowed = 1
end

redis.call('PEXPIRE', key, ttl_ms)
redis.call('PEXPIRE', sequence_key, ttl_ms)

local oldest = redis.call('ZRANGE', key, 0, 0, 'WITHSCORES')
local reset_ms = now + window_ms
local retry_ms = 0
if #oldest == 2 then
  reset_ms = tonumber(oldest[2]) + window_ms
  if allowed == 0 then
    retry_ms = math.max(1, reset_ms - now)
  end
end

return {allowed, math.max(0, limit - count), reset_ms, retry_ms, math.max(0, reset_ms - now)}
`

func (s *redisStore) Allow(ctx context.Context, key string, cfg Config) (Result, error) {
	if s.client == nil {
		return Result{}, fmt.Errorf("redis client is nil")
	}
	if key == "" {
		return Result{}, fmt.Errorf("rate-limit key must not be empty")
	}
	if cfg.Limit <= 0 || cfg.Window <= 0 {
		return Result{}, fmt.Errorf("limit and window must be positive")
	}

	windowMS := cfg.Window.Milliseconds()
	if windowMS < 1 {
		return Result{}, fmt.Errorf("window must be at least one millisecond")
	}
	ttlMS := windowMS * 2
	if ttlMS < windowMS { // guard duration overflow
		ttlMS = windowMS
	}

	var args []interface{}
	switch s.algorithm {
	case tokenBucket:
		args = []interface{}{cfg.Limit, windowMS, ttlMS}
	case slidingWindow:
		args = []interface{}{cfg.Limit, windowMS, ttlMS}
	default:
		return Result{}, fmt.Errorf("unknown rate-limit algorithm %q", s.algorithm)
	}

	values, err := s.script.Run(ctx, s.client, []string{key}, args...).Slice()
	if err != nil {
		return Result{}, fmt.Errorf("execute %s rate-limit script: %w", s.algorithm, err)
	}
	if len(values) != 5 {
		return Result{}, fmt.Errorf("unexpected Redis limiter response: got %d values", len(values))
	}

	allowed, err := redisInt(values[0])
	if err != nil {
		return Result{}, err
	}
	remaining, err := redisInt(values[1])
	if err != nil {
		return Result{}, err
	}
	resetMS, err := redisInt64(values[2])
	if err != nil {
		return Result{}, err
	}
	retryMS, err := redisInt64(values[3])
	if err != nil {
		return Result{}, err
	}
	resetAfterMS, err := redisInt64(values[4])
	if err != nil {
		return Result{}, err
	}

	return Result{
		Allowed:    allowed == 1,
		Remaining:  remaining,
		ResetAt:    time.UnixMilli(resetMS),
		ResetAfter: time.Duration(resetAfterMS) * time.Millisecond,
		RetryAfter: time.Duration(retryMS) * time.Millisecond,
	}, nil
}

func redisInt(v interface{}) (int, error) {
	n, err := redisInt64(v)
	return int(n), err
}

func redisInt64(v interface{}) (int64, error) {
	switch n := v.(type) {
	case int64:
		return n, nil
	case string:
		var out int64
		_, err := fmt.Sscan(n, &out)
		return out, err
	default:
		return 0, fmt.Errorf("unexpected Redis value type %T", v)
	}
}
