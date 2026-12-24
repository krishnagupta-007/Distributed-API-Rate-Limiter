package middleware

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/krishnagupta-007/Distributed-API-Rate-Limiter/internal/limiter"
)

// RateLimit applies a shared rate limit. An authenticated upstream middleware
// may set "api_key_id" in the Gin context; otherwise the client IP is used.
// Do not trust a raw client-supplied X-API-Key header as an identity.
func RateLimit(store limiter.Store, cfg limiter.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		identity := ""
		if value, exists := c.Get("api_key_id"); exists {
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

		c.Header("RateLimit-Limit", strconv.Itoa(cfg.Limit))
		c.Header("RateLimit-Remaining", strconv.Itoa(result.Remaining))
		c.Header("RateLimit-Reset", strconv.FormatInt(result.ResetAt.Unix(), 10))
		// Keep legacy headers for clients that still consume them.
		c.Header("X-RateLimit-Limit", strconv.Itoa(cfg.Limit))
		c.Header("X-RateLimit-Remaining", strconv.Itoa(result.Remaining))
		c.Header("X-RateLimit-Reset", strconv.FormatInt(result.ResetAt.Unix(), 10))

		if !result.Allowed {
			retrySeconds := int(result.RetryAfter.Seconds())
			if result.RetryAfter > 0 && retrySeconds == 0 {
				retrySeconds = 1
			}
			if retrySeconds < 1 {
				retrySeconds = 1
			}
			c.Header("Retry-After", strconv.Itoa(retrySeconds))
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "rate limit exceeded"})
			c.Abort()
			return
		}

		c.Next()
	}
}
