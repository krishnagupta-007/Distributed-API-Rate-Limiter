package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"github.com/krishnagupta-007/Distributed-API-Rate-Limiter/internal/limiter"
	"github.com/krishnagupta-007/Distributed-API-Rate-Limiter/internal/middleware"
)

func main() {
	redisAddr := env("REDIS_ADDR", "localhost:6379")
	client := redis.NewClient(&redis.Options{Addr: redisAddr})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		log.Fatalf("connect to Redis at %s: %v", redisAddr, err)
	}

	algorithm := env("RATE_LIMIT_ALGORITHM", "token_bucket")
	var store limiter.Store
	switch algorithm {
	case "token_bucket":
		store = limiter.NewTokenBucket(client)
	case "sliding_window":
		store = limiter.NewSlidingWindow(client)
	default:
		log.Fatalf("unsupported RATE_LIMIT_ALGORITHM %q (use token_bucket or sliding_window)", algorithm)
	}

	r := gin.Default()
	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "distributed-api-rate-limiter"})
	})
	api := r.Group("/api")
	api.Use(middleware.RateLimit(store, limiter.Config{
		Limit: envInt("RATE_LIMIT", 10),
		Window: time.Duration(envInt("RATE_WINDOW_SECONDS", 60)) * time.Second,
	}))
	api.GET("/resource", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"message": "request allowed"})
	})

	if err := r.Run(":" + env("PORT", "8080")); err != nil {
		log.Fatal(err)
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" { return value }
	return fallback
}

func envInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" { return fallback }
	var parsed int
	if _, err := fmt.Sscanf(value, "%d", &parsed); err != nil || parsed <= 0 { return fallback }
	return parsed
}
