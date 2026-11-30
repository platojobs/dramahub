package httpserver_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestErrorResponseCarriesRequestID(t *testing.T) {
	router := newRouter(t, nil)
	rec := serve(t, router, http.MethodGet, "/api/v1/series?page=0")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	var body struct {
		Code      int    `json:"code"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	if body.Code != 40001 {
		t.Errorf("code = %d, want 40001", body.Code)
	}
	if body.RequestID == "" {
		t.Error("request_id 为空，错误响应应包含请求 ID")
	}
	if header := rec.Header().Get("X-Request-ID"); header != body.RequestID {
		t.Errorf("X-Request-ID = %q, body.request_id = %q，二者应一致", header, body.RequestID)
	}
}

func TestRequestIDHeaderEchoed(t *testing.T) {
	router := newRouter(t, nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("X-Request-ID", "trace-001")
	router.ServeHTTP(rec, req)

	if got := rec.Header().Get("X-Request-ID"); got != "trace-001" {
		t.Errorf("X-Request-ID = %q, want trace-001", got)
	}
}
