package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"github.com/krishnagupta-007/Distributed-API-Rate-Limiter/internal/limiter"
	"github.com/krishnagupta-007/Distributed-API-Rate-Limiter/internal/middleware"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	redisAddr := env("REDIS_ADDR", "localhost:6379")
	client := redis.NewClient(&redis.Options{
		Addr:         redisAddr,
		DialTimeout:  3 * time.Second,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
	})
	defer client.Close()

	startupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Ping(startupCtx).Err(); err != nil {
		return fmt.Errorf("connect to Redis at %s: %w", redisAddr, err)
	}

	limit, err := envInt("RATE_LIMIT", 10)
	if err != nil {
		return err
	}
	windowSeconds, err := envInt("RATE_WINDOW_SECONDS", 60)
	if err != nil {
		return err
	}
	cfg := limiter.Config{Limit: limit, Window: time.Duration(windowSeconds) * time.Second}

	algorithmName := env("RATE_LIMIT_ALGORITHM", "token_bucket")
	var store limiter.Store
	switch algorithmName {
	case "token_bucket":
		store = limiter.NewTokenBucket(client)
	case "sliding_window":
		store = limiter.NewSlidingWindow(client)
	default:
		return fmt.Errorf("unsupported RATE_LIMIT_ALGORITHM %q (use token_bucket or sliding_window)", algorithmName)
	}

	gin.SetMode(env("GIN_MODE", gin.ReleaseMode))
	router := gin.New()
	// Do not trust forwarded client-IP headers by default. Configure trusted
	// proxies explicitly when deploying behind a known reverse proxy.
	if err := router.SetTrustedProxies(nil); err != nil {
		return fmt.Errorf("configure trusted proxies: %w", err)
	}
	router.Use(gin.Logger(), gin.Recovery())
	router.GET("/health", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), time.Second)
		defer cancel()
		if err := client.Ping(ctx).Err(); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unhealthy", "dependency": "redis"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "distributed-api-rate-limiter"})
	})

	api := router.Group("/api")
	api.Use(middleware.RateLimit(store, cfg))
	api.GET("/resource", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"message": "request allowed"})
	})

	server := &http.Server{
		Addr:              ":" + env("PORT", "8080"),
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("rate limiter listening on %s (algorithm=%s, limit=%d, window=%s)",
			server.Addr, algorithmName, cfg.Limit, cfg.Window)
		serverErrors <- server.ListenAndServe()
	}()

	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("HTTP server: %w", err)
		}
		return nil
	case <-signalCtx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		return nil
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) (int, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer", key)
	}
	return parsed, nil
}
