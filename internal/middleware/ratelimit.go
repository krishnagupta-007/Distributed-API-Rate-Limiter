package middleware

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/krishnagupta-007/Distributed-API-Rate-Limiter/internal/limiter"
)

// RateLimit applies a shared rate limit. An authenticated upstream middleware
// may set "api_key_id" in the Gin context; otherwise the client IP is used.
// Do not trust a raw client-supplied X-API-Key header as an identity.
func RateLimit(store limiter.Store, cfg limiter.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		identity := ""
		if value, exists := c.Get("api_key_id"); exists && value != nil {
			identity = strings.TrimSpace(fmt.Sprint(value))
		}
		if identity == "" {
			identity = c.ClientIP()
		}
		if identity == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "unable to determine client identity"})
			c.Abort()
			return
		}

		result, err := store.Allow(c.Request.Context(), "rate-limit:"+identity, cfg)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rate limiter temporarily unavailable"})
			c.Abort()
			return
		}

		resetSeconds := int64((result.ResetAfter + time.Second - 1) / time.Second)
		if resetSeconds < 0 {
			resetSeconds = 0
		}
		c.Header("RateLimit-Limit", strconv.Itoa(cfg.Limit))
		c.Header("RateLimit-Remaining", strconv.Itoa(result.Remaining))
		c.Header("RateLimit-Reset", strconv.FormatInt(resetSeconds, 10))
		// Legacy X-RateLimit-Reset convention uses a Unix timestamp.
		c.Header("X-RateLimit-Limit", strconv.Itoa(cfg.Limit))
		c.Header("X-RateLimit-Remaining", strconv.Itoa(result.Remaining))
		c.Header("X-RateLimit-Reset", strconv.FormatInt(result.ResetAt.Unix(), 10))

		if !result.Allowed {
			retrySeconds := int64((result.RetryAfter + time.Second - 1) / time.Second)
			if retrySeconds < 1 {
				retrySeconds = 1
			}
			c.Header("Retry-After", strconv.FormatInt(retrySeconds, 10))
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "rate limit exceeded"})
			c.Abort()
			return
		}

		c.Next()
	}
}
