package middleware_test

import (
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/httpx"
	"github.com/platojobs/dramahub/internal/middleware"
)

const requestIDHeader = "X-Request-ID"

func newRequestIDEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middleware.RequestID())
	router.GET("/ping", func(c *gin.Context) {
		c.String(http.StatusOK, c.GetString(httpx.RequestIDKey))
	})
	return router
}

func TestRequestIDGenerated(t *testing.T) {
	rec := httptest.NewRecorder()
	newRequestIDEngine().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ping", nil))

	id := rec.Header().Get(requestIDHeader)
	if len(id) != 32 {
		t.Fatalf("X-Request-ID = %q, want 32 位十六进制", id)
	}
	if _, err := hex.DecodeString(id); err != nil {
		t.Fatalf("X-Request-ID = %q 不是合法十六进制: %v", id, err)
	}
	if body := rec.Body.String(); body != id {
		t.Errorf("context request_id = %q, want %q", body, id)
	}
}

func TestRequestIDEchoesValidInput(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.Header.Set(requestIDHeader, "trace-abc_123.456")
	newRequestIDEngine().ServeHTTP(rec, req)

	if got := rec.Header().Get(requestIDHeader); got != "trace-abc_123.456" {
		t.Errorf("X-Request-ID = %q, want 原值透传", got)
	}
}

func TestRequestIDRejectsInvalidInput(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.Header.Set(requestIDHeader, "bad id!")
	newRequestIDEngine().ServeHTTP(rec, req)

	id := rec.Header().Get(requestIDHeader)
	if id == "bad id!" || len(id) != 32 {
		t.Errorf("X-Request-ID = %q, want 重新生成的 32 位 ID", id)
	}
}
