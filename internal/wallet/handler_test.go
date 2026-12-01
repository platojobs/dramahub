package wallet_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/repository"
	"github.com/platojobs/dramahub/internal/wallet"
)

const testDevice = "device-abc-123"

type stubWallet struct {
	result  repository.CheckinResult
	balance int64
	records []repository.CheckinRecord
}

func (s *stubWallet) CheckIn(_ context.Context, deviceID string, _ time.Time) (repository.CheckinResult, error) {
	result := s.result
	if result.Date == "" {
		result.Date = "2026-12-01"
		result.Streak = 1
		result.Reward = 10
		result.Balance = 10
		result.CreatedAt = time.Unix(1764576000, 0).UTC()
	}
	return result, nil
}

func (s *stubWallet) Summary(_ context.Context, _ string, _ int) (int64, []repository.CheckinRecord, error) {
	return s.balance, s.records, nil
}

func newEngine(store *stubWallet) *gin.Engine {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := wallet.NewHandler(store, logger)

	router := gin.New()
	router.POST("/api/v1/checkin", handler.CheckIn)
	router.GET("/api/v1/wallet", handler.Wallet)
	return router
}

func do(t *testing.T, router http.Handler, method, target, body string) (int, map[string]any, string) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	raw := rec.Body.String()
	var payload map[string]any
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatalf("decode body %q: %v", raw, err)
		}
	}
	return rec.Code, payload, raw
}

func TestCheckIn(t *testing.T) {
	status, payload, raw := do(t, newEngine(&stubWallet{}), http.MethodPost, "/api/v1/checkin",
		`{"device_id":"device-abc-123"}`)
	if status != http.StatusOK || payload["code"].(float64) != 0 {
		t.Fatalf("status = %d, body = %s", status, raw)
	}
	data := payload["data"].(map[string]any)
	if data["reward"].(float64) != 10 || data["balance"].(float64) != 10 || data["already_checked_in"] != false {
		t.Fatalf("data = %v", data)
	}
}

func TestCheckInRepeat(t *testing.T) {
	store := &stubWallet{result: repository.CheckinResult{
		CheckinRecord: repository.CheckinRecord{Date: "2026-12-01", Streak: 1, Reward: 10, CreatedAt: time.Unix(1764576000, 0).UTC()},
		Balance:       10,
		Already:       true,
	}}
	status, payload, raw := do(t, newEngine(store), http.MethodPost, "/api/v1/checkin",
		`{"device_id":"device-abc-123"}`)
	if status != http.StatusOK || payload["data"].(map[string]any)["already_checked_in"] != true {
		t.Fatalf("status = %d, body = %s", status, raw)
	}
}

func TestCheckInValidation(t *testing.T) {
	for _, body := range []string{`{`, `{"device_id":"short"}`, `{"device_id":"bad id!!"}`} {
		status, payload, raw := do(t, newEngine(&stubWallet{}), http.MethodPost, "/api/v1/checkin", body)
		if status != http.StatusBadRequest || payload["code"].(float64) != 40001 {
			t.Fatalf("body = %s: status = %d, raw = %s", body, status, raw)
		}
	}
}

func TestWallet(t *testing.T) {
	store := &stubWallet{
		balance: 25,
		records: []repository.CheckinRecord{
			{Date: "2026-12-01", Streak: 2, Reward: 15, CreatedAt: time.Unix(1764576000, 0).UTC()},
			{Date: "2026-11-30", Streak: 1, Reward: 10, CreatedAt: time.Unix(1764489600, 0).UTC()},
		},
	}
	status, payload, raw := do(t, newEngine(store), http.MethodGet, "/api/v1/wallet?device_id="+testDevice, "")
	if status != http.StatusOK || payload["code"].(float64) != 0 {
		t.Fatalf("status = %d, body = %s", status, raw)
	}
	data := payload["data"].(map[string]any)
	if data["balance"].(float64) != 25 || len(data["checkins"].([]any)) != 2 {
		t.Fatalf("data = %v", data)
	}

	status, payload, _ = do(t, newEngine(store), http.MethodGet, "/api/v1/wallet", "")
	if status != http.StatusBadRequest || payload["code"].(float64) != 40001 {
		t.Fatalf("缺少 device_id: status = %d", status)
	}
}
