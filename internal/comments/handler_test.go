package comments_test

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

	"github.com/platojobs/dramahub/internal/comments"
	"github.com/platojobs/dramahub/internal/repository"
)

const testDevice = "device-abc-123"

type stubComments struct {
	byID    map[uint64]repository.Comment
	top     []repository.Comment
	total   int64
	counts  map[uint64]int64
	replies map[uint64][]repository.Comment
	deleted bool
	created repository.Comment
}

func (s *stubComments) Create(_ context.Context, c repository.Comment) (repository.Comment, error) {
	s.created = c
	c.ID = 100
	c.CreatedAt = time.Unix(1764576000, 0).UTC()
	return c, nil
}

func (s *stubComments) GetByID(_ context.Context, id uint64) (repository.Comment, error) {
	c, ok := s.byID[id]
	if !ok {
		return repository.Comment{}, repository.ErrNotFound
	}
	return c, nil
}

func (s *stubComments) DeleteByOwner(_ context.Context, _ uint64, _ string) (bool, error) {
	return s.deleted, nil
}

func (s *stubComments) ListTopLevel(_ context.Context, _ uint64, _, _ int) ([]repository.Comment, int64, error) {
	return s.top, s.total, nil
}

func (s *stubComments) ReplyCounts(_ context.Context, _ []uint64) (map[uint64]int64, error) {
	return s.counts, nil
}

func (s *stubComments) ListReplies(_ context.Context, _ []uint64, _ int) (map[uint64][]repository.Comment, error) {
	return s.replies, nil
}

type stubSeries struct{}

func (stubSeries) GetByID(_ context.Context, id uint64) (repository.SeriesDetail, error) {
	if id != 1 && id != 2 {
		return repository.SeriesDetail{}, repository.ErrNotFound
	}
	return repository.SeriesDetail{Series: repository.Series{ID: id}}, nil
}

type stubEpisodes struct{}

func (stubEpisodes) GetEpisodeByID(_ context.Context, id uint64) (repository.Episode, error) {
	switch id {
	case 1:
		return repository.Episode{ID: 1, SeriesID: 1}, nil
	case 2:
		return repository.Episode{ID: 2, SeriesID: 2}, nil
	default:
		return repository.Episode{}, repository.ErrNotFound
	}
}

func newEngine(store *stubComments) *gin.Engine {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := comments.NewHandler(store, stubSeries{}, stubEpisodes{}, logger)

	router := gin.New()
	router.GET("/api/v1/series/:id/comments", handler.List)
	router.POST("/api/v1/series/:id/comments", handler.Create)
	router.DELETE("/api/v1/comments/:id", handler.Delete)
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

func topLevelComment(id uint64) repository.Comment {
	return repository.Comment{ID: id, SeriesID: 1, DeviceID: testDevice, Content: "顶层", CreatedAt: time.Unix(1764576000, 0).UTC()}
}

func TestCreateComment(t *testing.T) {
	store := &stubComments{}
	status, payload, raw := do(t, newEngine(store), http.MethodPost, "/api/v1/series/1/comments",
		`{"device_id":"device-abc-123","content":"  你好，第一条  "}`)

	if status != http.StatusOK || payload["code"].(float64) != 0 {
		t.Fatalf("status = %d, body = %s", status, raw)
	}
	if store.created.Content != "你好，第一条" {
		t.Fatalf("content = %q, want 去除首尾空白", store.created.Content)
	}
	if store.created.ParentID != nil || store.created.EpisodeID != nil {
		t.Fatalf("created = %+v, want 顶层评论", store.created)
	}
}

func TestCreateReply(t *testing.T) {
	store := &stubComments{byID: map[uint64]repository.Comment{1: topLevelComment(1)}}
	status, _, raw := do(t, newEngine(store), http.MethodPost, "/api/v1/series/1/comments",
		`{"device_id":"device-abc-123","parent_id":1,"content":"回复"}`)

	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", status, raw)
	}
	if store.created.ParentID == nil || *store.created.ParentID != 1 {
		t.Fatalf("ParentID = %v, want 1", store.created.ParentID)
	}
}

func TestCreateCommentValidation(t *testing.T) {
	reply := topLevelComment(1)
	reply.ParentID = ptr(uint64(9))
	otherSeries := repository.Comment{ID: 2, SeriesID: 2, DeviceID: testDevice, Content: "x"}

	tests := []struct {
		name     string
		url      string
		body     string
		want     int
		wantCode float64
	}{
		{name: "空白内容", url: "/api/v1/series/1/comments", body: `{"device_id":"device-abc-123","content":"   "}`, want: 400, wantCode: 40001},
		{name: "内容超 500 字", url: "/api/v1/series/1/comments", body: `{"device_id":"device-abc-123","content":"` + strings.Repeat("字", 501) + `"}`, want: 400, wantCode: 40001},
		{name: "device 非法", url: "/api/v1/series/1/comments", body: `{"device_id":"short","content":"x"}`, want: 400, wantCode: 40001},
		{name: "剧集不存在", url: "/api/v1/series/99/comments", body: `{"device_id":"device-abc-123","content":"x"}`, want: 404, wantCode: 40401},
		{name: "episode 不属于剧集", url: "/api/v1/series/1/comments", body: `{"device_id":"device-abc-123","episode_id":2,"content":"x"}`, want: 400, wantCode: 40001},
		{name: "episode 不存在", url: "/api/v1/series/1/comments", body: `{"device_id":"device-abc-123","episode_id":9,"content":"x"}`, want: 404, wantCode: 40401},
		{name: "父评论不存在", url: "/api/v1/series/1/comments", body: `{"device_id":"device-abc-123","parent_id":8,"content":"x"}`, want: 404, wantCode: 40401},
		{name: "父评论属于其他剧集", url: "/api/v1/series/1/comments", body: `{"device_id":"device-abc-123","parent_id":2,"content":"x"}`, want: 400, wantCode: 40001},
		{name: "回复的回复", url: "/api/v1/series/1/comments", body: `{"device_id":"device-abc-123","parent_id":1,"content":"x"}`, want: 400, wantCode: 40001},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &stubComments{byID: map[uint64]repository.Comment{1: reply, 2: otherSeries}}
			status, payload, raw := do(t, newEngine(store), http.MethodPost, tt.url, tt.body)
			if status != tt.want || payload["code"].(float64) != tt.wantCode {
				t.Fatalf("status = %d, body = %s", status, raw)
			}
		})
	}
}

func TestListComments(t *testing.T) {
	store := &stubComments{
		top:    []repository.Comment{topLevelComment(1)},
		total:  2,
		counts: map[uint64]int64{1: 4},
		replies: map[uint64][]repository.Comment{
			1: {topLevelComment(2)},
		},
	}
	status, payload, raw := do(t, newEngine(store), http.MethodGet, "/api/v1/series/1/comments?page=1&page_size=1", "")

	if status != http.StatusOK || payload["code"].(float64) != 0 {
		t.Fatalf("status = %d, body = %s", status, raw)
	}
	data := payload["data"].(map[string]any)
	item := data["items"].([]any)[0].(map[string]any)
	if data["total"].(float64) != 2 || data["has_more"] != true {
		t.Fatalf("data = %v", data)
	}
	if item["reply_count"].(float64) != 4 || len(item["replies"].([]any)) != 1 {
		t.Fatalf("item = %v, want reply_count=4 replies=1", item)
	}
}

func TestDeleteComment(t *testing.T) {
	own := topLevelComment(1)
	other := topLevelComment(2)
	other.DeviceID = "someone-else-1"

	t.Run("删除他人评论", func(t *testing.T) {
		store := &stubComments{byID: map[uint64]repository.Comment{2: other}}
		status, payload, raw := do(t, newEngine(store), http.MethodDelete,
			"/api/v1/comments/2?device_id="+testDevice, "")
		if status != http.StatusForbidden || payload["code"].(float64) != 40304 {
			t.Fatalf("status = %d, body = %s", status, raw)
		}
	})

	t.Run("删除本人评论", func(t *testing.T) {
		store := &stubComments{byID: map[uint64]repository.Comment{1: own}, deleted: true}
		status, _, raw := do(t, newEngine(store), http.MethodDelete,
			"/api/v1/comments/1?device_id="+testDevice, "")
		if status != http.StatusNoContent || raw != "" {
			t.Fatalf("status = %d, body = %q, want 204", status, raw)
		}
	})

	t.Run("评论不存在", func(t *testing.T) {
		status, _, _ := do(t, newEngine(&stubComments{}), http.MethodDelete,
			"/api/v1/comments/9?device_id="+testDevice, "")
		if status != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", status)
		}
	})

	t.Run("device_id 非法", func(t *testing.T) {
		status, _, _ := do(t, newEngine(&stubComments{}), http.MethodDelete,
			"/api/v1/comments/1?device_id=bad%20id", "")
		if status != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", status)
		}
	})
}

func ptr[T any](v T) *T { return &v }
