package playback_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/playback"
	"github.com/platojobs/dramahub/internal/repository"
)

type stubEpisodes struct {
	items map[uint64]repository.Episode
}

func (s stubEpisodes) GetEpisodeByID(_ context.Context, id uint64) (repository.Episode, error) {
	ep, ok := s.items[id]
	if !ok {
		return repository.Episode{}, repository.ErrNotFound
	}
	return ep, nil
}

func newPlaybackEngine(store playbackStore, signer *playback.Signer) *gin.Engine {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := playback.NewHandler(store, signer, logger)

	router := gin.New()
	router.GET("/api/v1/episodes/:id/play", handler.Issue)
	router.GET("/api/v1/episodes/:id/play/verify", handler.Verify)
	return router
}

type playbackStore interface {
	GetEpisodeByID(ctx context.Context, id uint64) (repository.Episode, error)
}

func testStore() stubEpisodes {
	return stubEpisodes{items: map[uint64]repository.Episode{
		1: {ID: 1, PlayURL: "https://cdn.example.com/videos/1.m3u8", IsLocked: false},
		2: {ID: 2, PlayURL: "https://cdn.example.com/videos/2.m3u8", IsLocked: true},
	}}
}

type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

type ticket struct {
	EpisodeID uint64 `json:"episode_id"`
	PlayURL   string `json:"play_url"`
	Expires   int64  `json:"expires"`
	Signature string `json:"signature"`
}

func doGet(t *testing.T, router http.Handler, path string) (int, envelope) {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	var env envelope
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode body %q: %v", rec.Body.String(), err)
		}
	}
	return rec.Code, env
}

func TestIssuePlayTicket(t *testing.T) {
	router := newPlaybackEngine(testStore(), playback.NewSigner(testSecret, time.Minute))
	status, env := doGet(t, router, "/api/v1/episodes/1/play")

	if status != http.StatusOK || env.Code != 0 {
		t.Fatalf("status = %d, code = %d, want 200/0", status, env.Code)
	}
	var tk ticket
	if err := json.Unmarshal(env.Data, &tk); err != nil {
		t.Fatalf("decode ticket: %v", err)
	}
	if tk.EpisodeID != 1 || tk.PlayURL == "" || tk.Signature == "" || tk.Expires == 0 {
		t.Fatalf("ticket = %+v, 字段不完整", tk)
	}
}

func TestIssueRejectsLockedEpisode(t *testing.T) {
	router := newPlaybackEngine(testStore(), playback.NewSigner(testSecret, time.Minute))
	status, env := doGet(t, router, "/api/v1/episodes/2/play")

	if status != http.StatusForbidden || env.Code != 40301 {
		t.Fatalf("status = %d, code = %d, want 403/40301", status, env.Code)
	}
	if env.Message == "" {
		t.Error("错误信息为空，应说明锁定原因")
	}
}

func TestIssueUnknownEpisode(t *testing.T) {
	router := newPlaybackEngine(testStore(), playback.NewSigner(testSecret, time.Minute))
	status, env := doGet(t, router, "/api/v1/episodes/99/play")

	if status != http.StatusNotFound || env.Code != 40401 {
		t.Fatalf("status = %d, code = %d, want 404/40401", status, env.Code)
	}
}

func TestVerifyPlayTicket(t *testing.T) {
	signer := playback.NewSigner(testSecret, time.Minute)
	router := newPlaybackEngine(testStore(), signer)
	expires := signer.Expiry(time.Now())
	sig := signer.Sign(1, expires)

	path := "/api/v1/episodes/1/play/verify?expires=" + strconv.FormatInt(expires, 10) + "&sig=" + sig
	status, env := doGet(t, router, path)
	if status != http.StatusOK || env.Code != 0 {
		t.Fatalf("status = %d, code = %d, want 200/0 (%s)", status, env.Code, env.Message)
	}
}

func TestVerifyRejectsTamperedTicket(t *testing.T) {
	signer := playback.NewSigner(testSecret, time.Minute)
	router := newPlaybackEngine(testStore(), signer)
	expires := signer.Expiry(time.Now())
	sig := signer.Sign(1, expires)

	tests := []struct {
		name    string
		path    string
		wantErr int
	}{
		{
			name:    "篡改签名",
			path:    "/api/v1/episodes/1/play/verify?expires=" + strconv.FormatInt(expires, 10) + "&sig=" + flipLast(sig),
			wantErr: 40303,
		},
		{
			name:    "修改过期时间",
			path:    "/api/v1/episodes/1/play/verify?expires=" + strconv.FormatInt(expires+60, 10) + "&sig=" + sig,
			wantErr: 40303,
		},
		{
			name:    "过期地址",
			path:    "/api/v1/episodes/1/play/verify?expires=" + strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10) + "&sig=" + signer.Sign(1, time.Now().Add(-time.Minute).Unix()),
			wantErr: 40302,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, env := doGet(t, router, tt.path)
			if status != http.StatusForbidden || env.Code != tt.wantErr {
				t.Fatalf("status = %d, code = %d, want 403/%d", status, env.Code, tt.wantErr)
			}
		})
	}
}

func TestVerifyRequiresParams(t *testing.T) {
	router := newPlaybackEngine(testStore(), playback.NewSigner(testSecret, time.Minute))
	status, env := doGet(t, router, "/api/v1/episodes/1/play/verify?expires=123")

	if status != http.StatusBadRequest || env.Code != 40001 {
		t.Fatalf("status = %d, code = %d, want 400/40001", status, env.Code)
	}
}

func TestVerifyRejectsLockedEpisode(t *testing.T) {
	signer := playback.NewSigner(testSecret, time.Minute)
	router := newPlaybackEngine(testStore(), signer)
	expires := signer.Expiry(time.Now())
	path := "/api/v1/episodes/2/play/verify?expires=" + strconv.FormatInt(expires, 10) + "&sig=" + signer.Sign(2, expires)

	status, env := doGet(t, router, path)
	if status != http.StatusForbidden || env.Code != 40301 {
		t.Fatalf("status = %d, code = %d, want 403/40301", status, env.Code)
	}
}
