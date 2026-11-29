package http

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestHealthHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := NewRouter()
	request := httptest.NewRequest(http.MethodGet, "/health", nil)
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, response.Code)
	}
	if contentType := response.Header().Get("Content-Type"); contentType != "application/json; charset=utf-8" {
		t.Fatalf("expected JSON content type, got %q", contentType)
	}
	if body := strings.TrimSpace(response.Body.String()); body != "{\"status\":\"ok\"}" {
		t.Fatalf("unexpected response body: %s", body)
	}
}

func TestRequestLoggerUsesRoutePattern(t *testing.T) {
	gin.SetMode(gin.TestMode)
	originalWriter := gin.DefaultWriter
	var logs bytes.Buffer
	gin.DefaultWriter = &logs
	t.Cleanup(func() { gin.DefaultWriter = originalWriter })

	router := gin.New()
	router.Use(requestLogger())
	router.GET("/users/:id", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	request := httptest.NewRequest(http.MethodGet, "/users/private-value?token=secret", nil)
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	output := logs.String()
	for _, want := range []string{"method=GET", "route=/users/:id", "status=204", "latency="} {
		if !strings.Contains(output, want) {
			t.Errorf("expected log output to contain %q, got %q", want, output)
		}
	}
	for _, forbidden := range []string{"private-value", "token", "secret"} {
		if strings.Contains(output, forbidden) {
			t.Errorf("log output must not contain %q, got %q", forbidden, output)
		}
	}
}

func TestRequestLoggerLabelsUnmatchedRoute(t *testing.T) {
	gin.SetMode(gin.TestMode)
	originalWriter := gin.DefaultWriter
	var logs bytes.Buffer
	gin.DefaultWriter = &logs
	t.Cleanup(func() { gin.DefaultWriter = originalWriter })

	router := gin.New()
	router.Use(requestLogger())
	request := httptest.NewRequest(http.MethodGet, "/private-value?token=secret", nil)
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	output := logs.String()
	if !strings.Contains(output, "route=unmatched") {
		t.Errorf("expected unmatched route label, got %q", output)
	}
	for _, forbidden := range []string{"private-value", "token", "secret"} {
		if strings.Contains(output, forbidden) {
			t.Errorf("log output must not contain %q, got %q", forbidden, output)
		}
	}
}

func TestPanicRecoveryDoesNotExposePanicDetails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(panicRecovery())
	router.GET("/panic", func(c *gin.Context) {
		panic("sensitive internal detail")
	})
	request := httptest.NewRequest(http.MethodGet, "/panic", nil)
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusInternalServerError {
		t.Fatalf("expected status %d, got %d", http.StatusInternalServerError, response.Code)
	}
	if strings.Contains(response.Body.String(), "sensitive internal detail") {
		t.Fatalf("panic details leaked in response: %s", response.Body.String())
	}
}
