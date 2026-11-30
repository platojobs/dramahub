package progress_test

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

	"github.com/platojobs/dramahub/internal/progress"
	"github.com/platojobs/dramahub/internal/repository"
)

type stubProgress struct {
	items []repository.WatchProgress
	total int64
	err   error
	last  repository.WatchProgress
}

func (s *stubProgress) Upsert(_ context.Context, p repository.WatchProgress) (repository.WatchProgress, error) {
	s.last = p
	if s.err != nil {
		return repository.WatchProgress{}, s.err
	}
	p.ID = 1
	p.UpdatedAt = time.Unix(1764576000, 0).UTC()
	return p, nil
}

func (s *stubProgress) ListByDevice(_ context.Context, _ string, _, _ int) ([]repository.WatchProgress, int64, error) {
	return s.items, s.total, s.err
}

type stubEpisodes struct {
	episodes map[uint64]repository.Episode
}

func (s stubEpisodes) GetEpisodeByID(_ context.Context, id uint64) (repository.Episode, error) {
	ep, ok := s.episodes[id]
	if !ok {
		return repository.Episode{}, repository.ErrNotFound
	}
	return ep, nil
}

const testDevice = "device-abc-123"

func newEngine(t *testing.T, store *stubProgress) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	episodes := stubEpisodes{episodes: map[uint64]repository.Episode{
		1: {ID: 1, SeriesID: 1, IsLocked: false},
		2: {ID: 2, SeriesID: 1, IsLocked: true},
	}}
	handler := progress.NewHandler(store, episodes, logger)

	router := gin.New()
	router.PUT("/api/v1/progress", handler.Put)
	router.GET("/api/v1/progress", handler.Get)
	return router
}

func do(t *testing.T, router http.Handler, method, target, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	var payload map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode body %q: %v", rec.Body.String(), err)
		}
	}
	return rec.Code, payload
}

func TestPutProgress(t *testing.T) {
	store := &stubProgress{}
	router := newEngine(t, store)
	body := `{"device_id":"device-abc-123","series_id":1,"episode_id":1,"position_sec":42,"duration_sec":1420}`

	status, payload := do(t, router, http.MethodPut, "/api/v1/progress", body)
	if status != http.StatusOK || payload["code"].(float64) != 0 {
		t.Fatalf("status = %d, payload = %v, want 200/0", status, payload)
	}
	data := payload["data"].(map[string]any)
	if data["position_sec"].(float64) != 42 || data["device_id"] != testDevice {
		t.Fatalf("data = %v, 与请求不一致", data)
	}
	if store.last.DeviceID != testDevice || store.last.PositionSec != 42 {
		t.Fatalf("upsert 入参 = %+v", store.last)
	}
}

func TestPutProgressValidation(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		want     int
		wantCode float64
	}{
		{name: "非法 JSON", body: `{`, want: http.StatusBadRequest, wantCode: 40001},
		{name: "device_id 过短", body: `{"device_id":"short","series_id":1,"episode_id":1,"position_sec":1,"duration_sec":10}`, want: http.StatusBadRequest, wantCode: 40001},
		{name: "device_id 含非法字符", body: `{"device_id":"bad id!!","series_id":1,"episode_id":1,"position_sec":1,"duration_sec":10}`, want: http.StatusBadRequest, wantCode: 40001},
		{name: "position 超过 duration", body: `{"device_id":"device-abc-123","series_id":1,"episode_id":1,"position_sec":11,"duration_sec":10}`, want: http.StatusBadRequest, wantCode: 40001},
		{name: "duration 非正", body: `{"device_id":"device-abc-123","series_id":1,"episode_id":1,"position_sec":0,"duration_sec":0}`, want: http.StatusBadRequest, wantCode: 40001},
		{name: "episode 不属于剧集", body: `{"device_id":"device-abc-123","series_id":2,"episode_id":1,"position_sec":1,"duration_sec":10}`, want: http.StatusBadRequest, wantCode: 40001},
		{name: "episode 不存在", body: `{"device_id":"device-abc-123","series_id":1,"episode_id":99,"position_sec":1,"duration_sec":10}`, want: http.StatusNotFound, wantCode: 40401},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, payload := do(t, newEngine(t, &stubProgress{}), http.MethodPut, "/api/v1/progress", tt.body)
			if status != tt.want || payload["code"].(float64) != tt.wantCode {
				t.Fatalf("status = %d, code = %v, want %d/%v", status, payload["code"], tt.want, tt.wantCode)
			}
		})
	}
}

func TestGetProgress(t *testing.T) {
	updated := time.Unix(1764576000, 0).UTC()
	store := &stubProgress{
		total: 3,
		items: []repository.WatchProgress{
			{DeviceID: testDevice, SeriesID: 2, EpisodeID: 3, PositionSec: 30, DurationSec: 100, UpdatedAt: updated},
		},
	}
	router := newEngine(t, store)

	status, payload := do(t, router, http.MethodGet, "/api/v1/progress?device_id="+testDevice+"&page=1&page_size=1", "")
	if status != http.StatusOK || payload["code"].(float64) != 0 {
		t.Fatalf("status = %d, payload = %v", status, payload)
	}
	data := payload["data"].(map[string]any)
	if data["total"].(float64) != 3 || data["has_more"] != true || len(data["items"].([]any)) != 1 {
		t.Fatalf("data = %v, want total=3 has_more=true items=1", data)
	}
}

func TestGetProgressValidation(t *testing.T) {
	tests := []struct {
		name string
		url  string
	}{
		{name: "缺少 device_id", url: "/api/v1/progress"},
		{name: "device_id 非法", url: "/api/v1/progress?device_id=bad%20id"},
		{name: "page 非法", url: "/api/v1/progress?device_id=" + testDevice + "&page=0"},
		{name: "page_size 非法", url: "/api/v1/progress?device_id=" + testDevice + "&page_size=101"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, payload := do(t, newEngine(t, &stubProgress{}), http.MethodGet, tt.url, "")
			if status != http.StatusBadRequest || payload["code"].(float64) != 40001 {
				t.Fatalf("status = %d, payload = %v, want 400/40001", status, payload)
			}
		})
	}
}
