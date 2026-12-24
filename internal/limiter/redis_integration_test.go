package limiter

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestRedisAlgorithmsEnforceLimits(t *testing.T) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("set REDIS_TEST_ADDR to run Redis integration tests")
	}

	client := redis.NewClient(&redis.Options{Addr: addr})
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatalf("ping test Redis: %v", err)
	}

	tests := []struct {
		name  string
		store Store
	}{
		{name: "token_bucket", store: NewTokenBucket(client)},
		{name: "sliding_window", store: NewSlidingWindow(client)},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			key := fmt.Sprintf("rate-limiter-test:%s:%d", test.name, time.Now().UnixNano())
			cfg := Config{Limit: 2, Window: 2 * time.Second}

			for i := 0; i < 2; i++ {
				result, err := test.store.Allow(ctx, key, cfg)
				if err != nil {
					t.Fatalf("request %d: %v", i+1, err)
				}
				if !result.Allowed {
					t.Fatalf("request %d unexpectedly denied", i+1)
				}
			}

			result, err := test.store.Allow(ctx, key, cfg)
			if err != nil {
				t.Fatal(err)
			}
			if result.Allowed {
				t.Fatal("third immediate request should be denied")
			}
			if result.RetryAfter <= 0 {
				t.Fatalf("RetryAfter = %s, want positive duration", result.RetryAfter)
			}
		})
	}
}

func TestRedisAlgorithmsAreAtomicUnderConcurrency(t *testing.T) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("set REDIS_TEST_ADDR to run Redis integration tests")
	}

	client := redis.NewClient(&redis.Options{Addr: addr})
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatalf("ping test Redis: %v", err)
	}

	tests := []struct {
		name  string
		store Store
	}{
		{name: "token_bucket", store: NewTokenBucket(client)},
		{name: "sliding_window", store: NewSlidingWindow(client)},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			key := fmt.Sprintf("rate-limiter-concurrency:%s:%d", test.name, time.Now().UnixNano())
			cfg := Config{Limit: 10, Window: 10 * time.Second}
			var allowed atomic.Int64
			var wg sync.WaitGroup
			for i := 0; i < 100; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					result, err := test.store.Allow(ctx, key, cfg)
					if err != nil {
						t.Errorf("Allow: %v", err)
						return
					}
					if result.Allowed {
						allowed.Add(1)
					}
				}()
			}
			wg.Wait()
			if got := allowed.Load(); got != int64(cfg.Limit) {
				t.Fatalf("allowed %d concurrent requests, want exactly %d", got, cfg.Limit)
			}
		})
	}
}
