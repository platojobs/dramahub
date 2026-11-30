package middleware_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/httpx"
	"github.com/platojobs/dramahub/internal/middleware"
)

func newBodyLimitEngine(maxBytes int64) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middleware.BodyLimit(maxBytes))
	router.POST("/echo", func(c *gin.Context) {
		if _, err := io.ReadAll(c.Request.Body); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				httpx.Fail(c, http.StatusRequestEntityTooLarge, httpx.CodePayloadTooLarge, "request body too large")
				return
			}
			httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
			return
		}
		c.Status(http.StatusNoContent)
	})
	return router
}

func TestBodyLimitAllowsSmallBody(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader("12345678"))
	newBodyLimitEngine(8).ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestBodyLimitRejectsOversizeBody(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader("0123456789abcdef"))
	newBodyLimitEngine(8).ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusRequestEntityTooLarge)
	}
	if !strings.Contains(rec.Body.String(), "\"code\":41301") {
		t.Errorf("body = %q, want code 41301", rec.Body.String())
	}
}
