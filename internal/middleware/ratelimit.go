package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/krishnagupta-007/Distributed-API-Rate-Limiter/internal/limiter"
)

func RateLimit(store limiter.Store, cfg limiter.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		identity := strings.TrimSpace(c.GetHeader("X-API-Key"))
		if identity == "" { identity = c.ClientIP() }
		result, err := store.Allow(c.Request.Context(), "rate-limit:"+identity, cfg)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rate limiter temporarily unavailable"})
			c.Abort()
			return
		}
		c.Header("X-RateLimit-Limit", fmt.Sprint(cfg.Limit))
		c.Header("X-RateLimit-Remaining", fmt.Sprint(result.Remaining))
		c.Header("X-RateLimit-Reset", fmt.Sprint(result.ResetAt.Unix()))
		if !result.Allowed {
			c.Header("Retry-After", fmt.Sprint(max(1, int(time.Until(result.ResetAt).Seconds()))))
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "rate limit exceeded"})
			c.Abort()
			return
		}
		c.Next()
	}
}
