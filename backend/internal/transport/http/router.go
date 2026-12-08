package http

import (
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// NewRouter builds the HTTP routes and middleware for the API.
type RouterConfig struct {
	Authentication authService
	LoginLimiter   loginLimiter
	SecureCookie   bool
}

func NewRouter(config ...RouterConfig) *gin.Engine {
	router := gin.New()
	router.Use(requestLogger(), panicRecovery())
	router.GET("/health", healthHandler)
	if len(config) > 0 && config[0].Authentication != nil {
		registerAuthRoutes(router, config[0].Authentication, config[0].LoginLimiter, config[0].SecureCookie)
	}
	return router
}

func requestLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		startedAt := time.Now()
		c.Next()

		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}

		fmt.Fprintf(gin.DefaultWriter, "method=%s route=%s status=%d latency=%s\n",
			c.Request.Method,
			route,
			c.Writer.Status(),
			time.Since(startedAt).Round(time.Millisecond),
		)
	}
}

func panicRecovery() gin.HandlerFunc {
	return gin.CustomRecovery(func(c *gin.Context, _ any) {
		log.Print("http request failed: internal server error")
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
	})
}
