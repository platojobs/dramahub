package favorites_test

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

	"github.com/platojobs/dramahub/internal/favorites"
	"github.com/platojobs/dramahub/internal/repository"
)

type stubFavorites struct {
	items  []repository.Favorite
	total  int64
	err    error
	added  []uint64
	delete []uint64
}

func (s *stubFavorites) Add(_ context.Context, deviceID string, seriesID uint64) (repository.Favorite, error) {
	s.added = append(s.added, seriesID)
	if s.err != nil {
		return repository.Favorite{}, s.err
	}
	return repository.Favorite{DeviceID: deviceID, SeriesID: seriesID, CreatedAt: time.Unix(1764576000, 0).UTC()}, nil
}

func (s *stubFavorites) Delete(_ context.Context, _ string, seriesID uint64) error {
	s.delete = append(s.delete, seriesID)
	return s.err
}

func (s *stubFavorites) ListByDevice(_ context.Context, _ string, _, _ int) ([]repository.Favorite, int64, error) {
	return s.items, s.total, s.err
}

type stubSeries struct {
	existing map[uint64]repository.SeriesDetail
}

func (s stubSeries) GetByID(_ context.Context, id uint64) (repository.SeriesDetail, error) {
	series, ok := s.existing[id]
	if !ok {
		return repository.SeriesDetail{}, repository.ErrNotFound
	}
	return series, nil
}

const testDevice = "device-abc-123"

func newEngine(store *stubFavorites) *gin.Engine {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	series := stubSeries{existing: map[uint64]repository.SeriesDetail{1: {Series: repository.Series{ID: 1}}, 2: {Series: repository.Series{ID: 2}}}}
	handler := favorites.NewHandler(store, series, logger)

	router := gin.New()
	router.POST("/api/v1/favorites", handler.Add)
	router.DELETE("/api/v1/favorites/:series_id", handler.Delete)
	router.GET("/api/v1/favorites", handler.List)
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

func TestAddFavorite(t *testing.T) {
	store := &stubFavorites{}
	status, payload, raw := do(t, newEngine(store), http.MethodPost, "/api/v1/favorites",
		`{"device_id":"device-abc-123","series_id":1}`)

	if status != http.StatusOK || payload["code"].(float64) != 0 {
		t.Fatalf("status = %d, body = %s", status, raw)
	}
	data := payload["data"].(map[string]any)
	if data["series_id"].(float64) != 1 || data["device_id"] != testDevice {
		t.Fatalf("data = %v", data)
	}
	if len(store.added) != 1 || store.added[0] != 1 {
		t.Fatalf("add 入参 = %v", store.added)
	}
}

func TestAddFavoriteValidation(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		want     int
		wantCode float64
	}{
		{name: "非法 JSON", body: `{`, want: 400, wantCode: 40001},
		{name: "device_id 过短", body: `{"device_id":"short","series_id":1}`, want: 400, wantCode: 40001},
		{name: "device_id 非法字符", body: `{"device_id":"bad id!!","series_id":1}`, want: 400, wantCode: 40001},
		{name: "series_id 为 0", body: `{"device_id":"device-abc-123","series_id":0}`, want: 400, wantCode: 40001},
		{name: "剧集不存在", body: `{"device_id":"device-abc-123","series_id":99}`, want: 404, wantCode: 40401},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, payload, raw := do(t, newEngine(&stubFavorites{}), http.MethodPost, "/api/v1/favorites", tt.body)
			if status != tt.want || payload["code"].(float64) != tt.wantCode {
				t.Fatalf("status = %d, body = %s", status, raw)
			}
		})
	}
}

func TestDeleteFavoriteIsIdempotent(t *testing.T) {
	store := &stubFavorites{}
	router := newEngine(store)

	status, _, raw := do(t, router, http.MethodDelete, "/api/v1/favorites/1?device_id="+testDevice, "")
	if status != http.StatusNoContent || raw != "" {
		t.Fatalf("status = %d, body = %q, want 204 空响应", status, raw)
	}
	// 再次取消同一收藏仍是 204。
	status, _, _ = do(t, router, http.MethodDelete, "/api/v1/favorites/1?device_id="+testDevice, "")
	if status != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", status)
	}
}

func TestDeleteFavoriteValidation(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want int
	}{
		{name: "缺少 device_id", url: "/api/v1/favorites/1", want: 400},
		{name: "device_id 非法", url: "/api/v1/favorites/1?device_id=bad%20id", want: 400},
		{name: "series_id 非法", url: "/api/v1/favorites/abc?device_id=" + testDevice, want: 400},
		{name: "剧集不存在", url: "/api/v1/favorites/99?device_id=" + testDevice, want: 404},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, _, raw := do(t, newEngine(&stubFavorites{}), http.MethodDelete, tt.url, "")
			if status != tt.want {
				t.Fatalf("status = %d, body = %s, want %d", status, raw, tt.want)
			}
		})
	}
}

func TestListFavorites(t *testing.T) {
	store := &stubFavorites{
		total: 3,
		items: []repository.Favorite{
			{DeviceID: testDevice, SeriesID: 2, CreatedAt: time.Unix(1764576000, 0).UTC()},
		},
	}
	status, payload, raw := do(t, newEngine(store), http.MethodGet,
		"/api/v1/favorites?device_id="+testDevice+"&page=1&page_size=1", "")

	if status != http.StatusOK || payload["code"].(float64) != 0 {
		t.Fatalf("status = %d, body = %s", status, raw)
	}
	data := payload["data"].(map[string]any)
	if data["total"].(float64) != 3 || data["has_more"] != true || len(data["items"].([]any)) != 1 {
		t.Fatalf("data = %v", data)
	}
}

func TestListFavoritesValidation(t *testing.T) {
	tests := []string{
		"/api/v1/favorites",
		"/api/v1/favorites?device_id=bad%20id",
		"/api/v1/favorites?device_id=" + testDevice + "&page=0",
		"/api/v1/favorites?device_id=" + testDevice + "&page_size=101",
	}
	for _, url := range tests {
		status, payload, raw := do(t, newEngine(&stubFavorites{}), http.MethodGet, url, "")
		if status != http.StatusBadRequest || payload["code"].(float64) != 40001 {
			t.Fatalf("%s: status = %d, body = %s", url, status, raw)
		}
	}
}
