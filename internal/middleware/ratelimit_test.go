package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/krishnagupta-007/Distributed-API-Rate-Limiter/internal/limiter"
)

type fakeStore struct {
	result limiter.Result
	err    error
	key    string
}

func (f *fakeStore) Allow(_ context.Context, key string, _ limiter.Config) (limiter.Result, error) {
	f.key = key
	return f.result, f.err
}

func TestRateLimitAllowsRequestAndUsesAuthenticatedIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &fakeStore{result: limiter.Result{
		Allowed: true, Remaining: 4, ResetAt: time.Now().Add(time.Minute),
	}}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("api_key_id", "customer-123")
		c.Next()
	})
	router.Use(RateLimit(store, limiter.Config{Limit: 5, Window: time.Minute}))
	router.GET("/", func(c *gin.Context) { c.Status(http.StatusOK) })

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if store.key != "rate-limit:customer-123" {
		t.Fatalf("key = %q, want authenticated identity", store.key)
	}
	if recorder.Header().Get("RateLimit-Remaining") != "4" {
		t.Fatalf("unexpected remaining header: %q", recorder.Header().Get("RateLimit-Remaining"))
	}
}

func TestRateLimitRejectsAndSetsRetryAfter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &fakeStore{result: limiter.Result{
		Allowed: false, Remaining: 0, ResetAt: time.Now().Add(time.Second),
		RetryAfter: 250 * time.Millisecond,
	}}
	router := gin.New()
	router.Use(RateLimit(store, limiter.Config{Limit: 1, Window: time.Minute}))
	router.GET("/", func(c *gin.Context) { c.Status(http.StatusOK) })

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))

	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusTooManyRequests)
	}
	if recorder.Header().Get("Retry-After") != "1" {
		t.Fatalf("Retry-After = %q, want 1", recorder.Header().Get("Retry-After"))
	}
}

func TestRateLimitFailsClosedWhenStoreErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &fakeStore{err: errors.New("redis unavailable")}
	router := gin.New()
	router.Use(RateLimit(store, limiter.Config{Limit: 1, Window: time.Minute}))
	router.GET("/", func(c *gin.Context) { c.Status(http.StatusOK) })

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
}
