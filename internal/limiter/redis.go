package limiter

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

type redisStore struct { client *redis.Client; script *redis.Script }

func NewTokenBucket(client *redis.Client) Store {
	const script = `
local key = KEYS[1]
local capacity = tonumber(ARGV[1])
local refill_per_ms = tonumber(ARGV[2])
local now = tonumber(ARGV[3])
local ttl = tonumber(ARGV[4])
local values = redis.call('HMGET', key, 'tokens', 'updated')
local tokens = tonumber(values[1]) or capacity
local updated = tonumber(values[2]) or now
tokens = math.min(capacity, tokens + math.max(0, now - updated) * refill_per_ms)
local allowed = 0
if tokens >= 1 then tokens = tokens - 1; allowed = 1 end
redis.call('HSET', key, 'tokens', tokens, 'updated', now)
redis.call('PEXPIRE', key, ttl)
return {allowed, math.floor(tokens), now + math.ceil((capacity - tokens) / refill_per_ms)}
`
	return &redisStore{client: client, script: redis.NewScript(script)}
}

func NewSlidingWindow(client *redis.Client) Store {
	const script = `
local key = KEYS[1]
local limit = tonumber(ARGV[1])
local window = tonumber(ARGV[2])
local now = tonumber(ARGV[3])
redis.call('ZREMRANGEBYSCORE', key, 0, now - window)
local count = redis.call('ZCARD', key)
local allowed = 0
if count < limit then
  redis.call('ZADD', key, now, tostring(now) .. '-' .. tostring(redis.call('INCR', key .. ':seq')))
  allowed = 1
  count = count + 1
end
redis.call('PEXPIRE', key, window)
redis.call('PEXPIRE', key .. ':seq', window)
local oldest = redis.call('ZRANGE', key, 0, 0, 'WITHSCORES')
local reset = now + window
if #oldest == 2 then reset = tonumber(oldest[2]) + window end
return {allowed, math.max(0, limit - count), reset}
`
	return &redisStore{client: client, script: redis.NewScript(script)}
}

func (s *redisStore) Allow(ctx context.Context, key string, cfg Config) (Result, error) {
	if cfg.Limit <= 0 || cfg.Window <= 0 { return Result{}, fmt.Errorf("limit and window must be positive") }
	now := time.Now()
	windowMS := cfg.Window.Milliseconds()
	if windowMS < 1 { windowMS = 1 }
	var refill float64
	// Token bucket refills to the configured capacity over one window.
	refill = float64(cfg.Limit) / float64(windowMS)
	values, err := s.script.Run(ctx, s.client, []string{key}, cfg.Limit, refill, now.UnixMilli(), windowMS*2).Slice()
	if err != nil { return Result{}, err }
	if len(values) != 3 { return Result{}, fmt.Errorf("unexpected Redis limiter response") }
	allowed, err := redisInt(values[0]); if err != nil { return Result{}, err }
	remaining, err := redisInt(values[1]); if err != nil { return Result{}, err }
	resetMS, err := redisInt64(values[2]); if err != nil { return Result{}, err }
	return Result{Allowed: allowed == 1, Remaining: remaining, ResetAt: time.UnixMilli(resetMS)}, nil
}

func redisInt(v interface{}) (int, error) { n, err := redisInt64(v); return int(n), err }
func redisInt64(v interface{}) (int64, error) {
	switch n := v.(type) {
	case int64: return n, nil
	case string: var out int64; _, err := fmt.Sscan(n, &out); return out, err
	default: return 0, fmt.Errorf("unexpected Redis value type %T", v)
	}
}
