package playback_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

func newPlaybackEngine(t *testing.T, store playbackStore, signer *playback.Signer) *gin.Engine {
	t.Helper()
	return newPlaybackEngineWithDir(t, store, signer, t.TempDir())
}

func newPlaybackEngineWithDir(t *testing.T, store playbackStore, signer *playback.Signer, mediaDir string) *gin.Engine {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := playback.NewHandler(store, signer, "http://127.0.0.1:8080", mediaDir, logger)

	router := gin.New()
	router.GET("/api/v1/episodes/:id/play", handler.Issue)
	router.GET("/api/v1/episodes/:id/play/verify", handler.Verify)
	router.GET("/api/v1/episodes/:id/media", handler.Media)
	return router
}

type playbackStore interface {
	GetEpisodeByID(ctx context.Context, id uint64) (repository.Episode, error)
}

func testStore() stubEpisodes {
	return stubEpisodes{items: map[uint64]repository.Episode{
		1: {ID: 1, PlayURL: "/media/videos/1.mp4", IsLocked: false},
		2: {ID: 2, PlayURL: "/media/videos/2.mp4", IsLocked: true},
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
	router := newPlaybackEngine(t, testStore(), playback.NewSigner(testSecret, time.Minute))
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
	if !strings.HasPrefix(tk.PlayURL, "http://127.0.0.1:8080/api/v1/episodes/1/media?") ||
		!strings.Contains(tk.PlayURL, "expires=") || !strings.Contains(tk.PlayURL, "sig=") {
		t.Fatalf("play_url = %q, want 带签名参数的绝对地址", tk.PlayURL)
	}
}

func TestIssueRejectsLockedEpisode(t *testing.T) {
	router := newPlaybackEngine(t, testStore(), playback.NewSigner(testSecret, time.Minute))
	status, env := doGet(t, router, "/api/v1/episodes/2/play")

	if status != http.StatusForbidden || env.Code != 40301 {
		t.Fatalf("status = %d, code = %d, want 403/40301", status, env.Code)
	}
	if env.Message == "" {
		t.Error("错误信息为空，应说明锁定原因")
	}
}

func TestIssueUnknownEpisode(t *testing.T) {
	router := newPlaybackEngine(t, testStore(), playback.NewSigner(testSecret, time.Minute))
	status, env := doGet(t, router, "/api/v1/episodes/99/play")

	if status != http.StatusNotFound || env.Code != 40401 {
		t.Fatalf("status = %d, code = %d, want 404/40401", status, env.Code)
	}
}

func TestVerifyPlayTicket(t *testing.T) {
	signer := playback.NewSigner(testSecret, time.Minute)
	router := newPlaybackEngine(t, testStore(), signer)
	expires := signer.Expiry(time.Now())
	sig := signer.Sign(1, expires)

	path := "/api/v1/episodes/1/play/verify?expires=" + strconv.FormatInt(expires, 10) + "&sig=" + sig
	status, env := doGet(t, router, path)
	if status != http.StatusOK || env.Code != 0 {
		t.Fatalf("status = %d, code = %d, want 200/0 (%s)", status, env.Code, env.Message)
	}
	var data struct {
		PlayURL string `json:"play_url"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	want := "http://127.0.0.1:8080/api/v1/episodes/1/media?expires=" + strconv.FormatInt(expires, 10) + "&sig=" + sig
	if data.PlayURL != want {
		t.Errorf("play_url = %q, want %q", data.PlayURL, want)
	}
}

func TestVerifyRejectsTamperedTicket(t *testing.T) {
	signer := playback.NewSigner(testSecret, time.Minute)
	router := newPlaybackEngine(t, testStore(), signer)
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
	router := newPlaybackEngine(t, testStore(), playback.NewSigner(testSecret, time.Minute))
	status, env := doGet(t, router, "/api/v1/episodes/1/play/verify?expires=123")

	if status != http.StatusBadRequest || env.Code != 40001 {
		t.Fatalf("status = %d, code = %d, want 400/40001", status, env.Code)
	}
}

func TestVerifyRejectsLockedEpisode(t *testing.T) {
	signer := playback.NewSigner(testSecret, time.Minute)
	router := newPlaybackEngine(t, testStore(), signer)
	expires := signer.Expiry(time.Now())
	path := "/api/v1/episodes/2/play/verify?expires=" + strconv.FormatInt(expires, 10) + "&sig=" + signer.Sign(2, expires)

	status, env := doGet(t, router, path)
	if status != http.StatusForbidden || env.Code != 40301 {
		t.Fatalf("status = %d, code = %d, want 403/40301", status, env.Code)
	}
}

func TestMediaServesSignedRange(t *testing.T) {
	signer := playback.NewSigner(testSecret, time.Minute)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "videos"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "videos", "1.mp4"), []byte(strings.Repeat("a", 2048)), 0o644); err != nil {
		t.Fatalf("write media: %v", err)
	}

	router := newPlaybackEngineWithDir(t, testStore(), signer, dir)
	expires := signer.Expiry(time.Now())
	path := "/api/v1/episodes/1/media?expires=" + strconv.FormatInt(expires, 10) + "&sig=" + signer.Sign(1, expires)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Range", "bytes=0-1023")
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206 (%s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "video/mp4" {
		t.Errorf("Content-Type = %q, want video/mp4", ct)
	}
	if rec.Body.Len() != 1024 {
		t.Errorf("body 长度 = %d, want 1024", rec.Body.Len())
	}
	if cr := rec.Header().Get("Content-Range"); !strings.HasPrefix(cr, "bytes 0-1023/") {
		t.Errorf("Content-Range = %q, want bytes 0-1023/2048", cr)
	}
}

func TestMediaRejectsTamperedAndExpired(t *testing.T) {
	signer := playback.NewSigner(testSecret, time.Minute)
	router := newPlaybackEngine(t, testStore(), signer)
	expires := signer.Expiry(time.Now())
	sig := signer.Sign(1, expires)
	expired := time.Now().Add(-time.Minute).Unix()

	tests := []struct {
		name string
		path string
		code int
	}{
		{
			name: "篡改签名",
			path: "/api/v1/episodes/1/media?expires=" + strconv.FormatInt(expires, 10) + "&sig=" + flipLast(sig),
			code: 40303,
		},
		{
			name: "过期地址",
			path: "/api/v1/episodes/1/media?expires=" + strconv.FormatInt(expired, 10) + "&sig=" + signer.Sign(1, expired),
			code: 40302,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, env := doGet(t, router, tt.path)
			if status != http.StatusForbidden || env.Code != tt.code {
				t.Fatalf("status = %d, code = %d, want 403/%d", status, env.Code, tt.code)
			}
		})
	}
}
