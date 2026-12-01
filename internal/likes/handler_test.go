package likes_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/likes"
	"github.com/platojobs/dramahub/internal/repository"
)

const testDevice = "device-abc-123"

type stubLikes struct {
	counts  map[uint64]int64
	liked   map[uint64]bool
	added   []uint64
	deleted []uint64
}

func (s *stubLikes) Add(_ context.Context, _, _ string, targetID uint64) error {
	s.added = append(s.added, targetID)
	if s.liked == nil {
		s.liked = map[uint64]bool{}
	}
	if s.liked[targetID] {
		return nil
	}
	s.liked[targetID] = true
	s.counts[targetID]++
	return nil
}

func (s *stubLikes) Delete(_ context.Context, _, _ string, targetID uint64) error {
	s.deleted = append(s.deleted, targetID)
	if s.liked != nil {
		delete(s.liked, targetID)
	}
	s.counts[targetID] = 0
	return nil
}

func (s *stubLikes) Count(_ context.Context, _ string, targetID uint64) (int64, error) {
	return s.counts[targetID], nil
}

func (s *stubLikes) Counts(_ context.Context, _ string, ids []uint64) (map[uint64]int64, error) {
	result := make(map[uint64]int64, len(ids))
	for _, id := range ids {
		result[id] = s.counts[id]
	}
	return result, nil
}

type stubSeries struct{}

func (stubSeries) GetByID(_ context.Context, id uint64) (repository.SeriesDetail, error) {
	if id != 1 {
		return repository.SeriesDetail{}, repository.ErrNotFound
	}
	return repository.SeriesDetail{Series: repository.Series{ID: id}}, nil
}

type stubEpisodes struct{}

func (stubEpisodes) GetEpisodeByID(_ context.Context, id uint64) (repository.Episode, error) {
	if id != 1 {
		return repository.Episode{}, repository.ErrNotFound
	}
	return repository.Episode{ID: id, SeriesID: 1}, nil
}

func newEngine(store *stubLikes) *gin.Engine {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := likes.NewHandler(store, stubSeries{}, stubEpisodes{}, logger)

	router := gin.New()
	router.PUT("/api/v1/likes", handler.Add)
	router.DELETE("/api/v1/likes", handler.Delete)
	router.GET("/api/v1/likes/counts", handler.Counts)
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

func TestAddLikeIsIdempotent(t *testing.T) {
	store := &stubLikes{counts: map[uint64]int64{}}
	router := newEngine(store)
	body := `{"device_id":"device-abc-123","target_type":"series","target_id":1}`

	status, payload, raw := do(t, router, http.MethodPut, "/api/v1/likes", body)
	if status != http.StatusOK || payload["data"].(map[string]any)["like_count"].(float64) != 1 {
		t.Fatalf("status = %d, body = %s", status, raw)
	}
	status, payload, raw = do(t, router, http.MethodPut, "/api/v1/likes", body)
	if status != http.StatusOK || payload["data"].(map[string]any)["like_count"].(float64) != 1 {
		t.Fatalf("重复点赞 status = %d, body = %s", status, raw)
	}
	if len(store.added) != 2 {
		t.Fatalf("add 次数 = %d, want 2（由数据库唯一键保证幂等）", len(store.added))
	}
}

func TestAddLikeValidation(t *testing.T) {
	tests := []struct {
		name string
		body string
		want int
	}{
		{name: "非法 JSON", body: `{`, want: 400},
		{name: "device 非法", body: `{"device_id":"short","target_type":"series","target_id":1}`, want: 400},
		{name: "target_type 非法", body: `{"device_id":"device-abc-123","target_type":"comment","target_id":1}`, want: 400},
		{name: "target_id 为 0", body: `{"device_id":"device-abc-123","target_type":"series","target_id":0}`, want: 400},
		{name: "剧集不存在", body: `{"device_id":"device-abc-123","target_type":"series","target_id":9}`, want: 404},
		{name: "分集不存在", body: `{"device_id":"device-abc-123","target_type":"episode","target_id":9}`, want: 404},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, _, raw := do(t, newEngine(&stubLikes{counts: map[uint64]int64{}}), http.MethodPut, "/api/v1/likes", tt.body)
			if status != tt.want {
				t.Fatalf("status = %d, body = %s, want %d", status, raw, tt.want)
			}
		})
	}
}

func TestDeleteLikeIsIdempotent(t *testing.T) {
	store := &stubLikes{counts: map[uint64]int64{1: 1}}
	router := newEngine(store)
	target := "/api/v1/likes?device_id=" + testDevice + "&target_type=series&target_id=1"

	status, _, raw := do(t, router, http.MethodDelete, target, "")
	if status != http.StatusNoContent || raw != "" {
		t.Fatalf("status = %d, body = %q, want 204", status, raw)
	}
	// 再次取消（本来就没点赞）仍是 204。
	status, _, _ = do(t, router, http.MethodDelete, target, "")
	if status != http.StatusNoContent {
		t.Fatalf("重复取消 status = %d, want 204", status)
	}
}

func TestDeleteLikeValidation(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want int
	}{
		{name: "缺少 device_id", url: "/api/v1/likes?target_type=series&target_id=1", want: 400},
		{name: "target_type 非法", url: "/api/v1/likes?device_id=" + testDevice + "&target_type=x&target_id=1", want: 400},
		{name: "target_id 非法", url: "/api/v1/likes?device_id=" + testDevice + "&target_type=series&target_id=abc", want: 400},
		{name: "剧集不存在", url: "/api/v1/likes?device_id=" + testDevice + "&target_type=series&target_id=9", want: 404},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, _, raw := do(t, newEngine(&stubLikes{counts: map[uint64]int64{}}), http.MethodDelete, tt.url, "")
			if status != tt.want {
				t.Fatalf("status = %d, body = %s, want %d", status, raw, tt.want)
			}
		})
	}
}

func TestCountsBatch(t *testing.T) {
	store := &stubLikes{counts: map[uint64]int64{1: 2}}
	status, payload, raw := do(t, newEngine(store), http.MethodGet,
		"/api/v1/likes/counts?target_type=series&ids=1,2,3", "")

	if status != http.StatusOK || payload["code"].(float64) != 0 {
		t.Fatalf("status = %d, body = %s", status, raw)
	}
	items := payload["data"].(map[string]any)["items"].([]any)
	want := []float64{2, 0, 0}
	for i, item := range items {
		if item.(map[string]any)["like_count"].(float64) != want[i] {
			t.Fatalf("items = %v, want %v", items, want)
		}
	}
}

func TestCountsValidation(t *testing.T) {
	base := "/api/v1/likes/counts?target_type=series&ids="
	tests := []string{
		"/api/v1/likes/counts?target_type=x&ids=1",
		base,
		base + "1,0",
		base + "abc",
		base + strings.Repeat("1,", 100) + "1",
	}
	for _, url := range tests {
		status, _, raw := do(t, newEngine(&stubLikes{counts: map[uint64]int64{}}), http.MethodGet, url, "")
		if status != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, body = %s, want 400", url, status, raw)
		}
	}
}
