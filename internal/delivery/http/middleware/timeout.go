package middleware

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
)

// Timeout adds a deadline to the request context. Handlers and repositories
// must keep using c.Request.Context() for cancellation to propagate.
func Timeout(timeout time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
		defer cancel()

		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}
