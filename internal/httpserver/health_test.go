package httpserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/httpserver"
)

type healthBody struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
}

func TestHealthz(t *testing.T) {
	router := newRouter(t, nil)
	rec := serve(t, router, http.MethodGet, "/healthz")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	body := decodeBody(t, rec)
	if body.Status != "ok" {
		t.Errorf("status = %q, want %q", body.Status, "ok")
	}
}

func TestReadyzWithoutChecks(t *testing.T) {
	router := newRouter(t, nil)
	rec := serve(t, router, http.MethodGet, "/readyz")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	body := decodeBody(t, rec)
	if body.Status != "ok" {
		t.Errorf("status = %q, want %q", body.Status, "ok")
	}
	if len(body.Checks) != 0 {
		t.Errorf("checks = %v, want empty", body.Checks)
	}
}

func TestReadyzWithPassingCheck(t *testing.T) {
	checks := []httpserver.ReadinessCheck{{
		Name:  "database",
		Check: func(context.Context) error { return nil },
	}}
	router := newRouter(t, checks)
	rec := serve(t, router, http.MethodGet, "/readyz")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	body := decodeBody(t, rec)
	if body.Status != "ok" {
		t.Errorf("status = %q, want %q", body.Status, "ok")
	}
	if got := body.Checks["database"]; got != "ok" {
		t.Errorf("checks[database] = %q, want %q", got, "ok")
	}
}

func TestReadyzWithFailingCheck(t *testing.T) {
	checks := []httpserver.ReadinessCheck{{
		Name:  "database",
		Check: func(context.Context) error { return errors.New("connection refused") },
	}}
	router := newRouter(t, checks)
	rec := serve(t, router, http.MethodGet, "/readyz")

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}

	body := decodeBody(t, rec)
	if body.Status != "unavailable" {
		t.Errorf("status = %q, want %q", body.Status, "unavailable")
	}
	if got := body.Checks["database"]; got != "connection refused" {
		t.Errorf("checks[database] = %q, want %q", got, "connection refused")
	}
}

func newRouter(t *testing.T, checks []httpserver.ReadinessCheck) *gin.Engine {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return httpserver.NewRouter(httpserver.Dependencies{
		Logger:          logger,
		ReadinessChecks: checks,
	})
}

func serve(t *testing.T, router http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, nil)
	router.ServeHTTP(rec, req)
	return rec
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder) healthBody {
	t.Helper()
	var body healthBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response body %q: %v", rec.Body.String(), err)
	}
	return body
}
