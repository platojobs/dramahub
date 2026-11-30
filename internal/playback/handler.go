package playback

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/httpx"
	"github.com/platojobs/dramahub/internal/repository"
)

type episodeStore interface {
	GetEpisodeByID(ctx context.Context, id uint64) (repository.Episode, error)
}

// Handler 处理播放地址的签发与校验。
type Handler struct {
	store    episodeStore
	signer   *Signer
	baseURL  string
	mediaDir string
	logger   *slog.Logger
	now      func() time.Time
}

// NewHandler 创建播放地址处理器。baseURL 用于拼装绝对地址，mediaDir 是本地媒体根目录。
func NewHandler(store episodeStore, signer *Signer, baseURL, mediaDir string, logger *slog.Logger) *Handler {
	return &Handler{store: store, signer: signer, baseURL: baseURL, mediaDir: mediaDir, logger: logger, now: time.Now}
}

type playTicketResponse struct {
	EpisodeID uint64    `json:"episode_id"`
	PlayURL   string    `json:"play_url"`
	Expires   int64     `json:"expires"`
	ExpiresAt time.Time `json:"expires_at"`
	Signature string    `json:"signature"`
}

type playVerifyResponse struct {
	EpisodeID uint64 `json:"episode_id"`
	PlayURL   string `json:"play_url"`
}

// Issue 处理 GET /api/v1/episodes/:id/play，签发带过期时间的播放地址。
func (h *Handler) Issue(c *gin.Context) {
	id, ok := parseEpisodeID(c)
	if !ok {
		return
	}

	episode, err := h.store.GetEpisodeByID(c.Request.Context(), id)
	if errors.Is(err, repository.ErrNotFound) {
		httpx.Fail(c, http.StatusNotFound, httpx.CodeNotFound, "episode not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "get episode failed", slog.Uint64("episode_id", id), slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	if episode.IsLocked {
		httpx.Fail(c, http.StatusForbidden, httpx.CodeEpisodeLocked, "该集已锁定，无法获取播放地址")
		return
	}

	expires := h.signer.Expiry(h.now())
	httpx.OK(c, playTicketResponse{
		EpisodeID: episode.ID,
		PlayURL:   h.signedURL(episode, expires),
		Expires:   expires,
		ExpiresAt: time.Unix(expires, 0).UTC(),
		Signature: h.signer.Sign(episode.ID, expires),
	})
}

// Verify 处理 GET /api/v1/episodes/:id/play/verify，校验签名与有效期。
func (h *Handler) Verify(c *gin.Context) {
	id, ok := parseEpisodeID(c)
	if !ok {
		return
	}
	if err := h.verifyQuery(c, id); err != nil {
		return
	}

	rawExpires := strings.TrimSpace(c.Query("expires"))
	expires, _ := strconv.ParseInt(rawExpires, 10, 64)

	episode, err := h.store.GetEpisodeByID(c.Request.Context(), id)
	if errors.Is(err, repository.ErrNotFound) {
		httpx.Fail(c, http.StatusNotFound, httpx.CodeNotFound, "episode not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "get episode failed", slog.Uint64("episode_id", id), slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	if episode.IsLocked {
		httpx.Fail(c, http.StatusForbidden, httpx.CodeEpisodeLocked, "该集已锁定，无法获取播放地址")
		return
	}

	httpx.OK(c, playVerifyResponse{EpisodeID: episode.ID, PlayURL: h.signedURL(episode, expires)})
}

// Media 处理 GET /api/v1/episodes/:id/media，校验签名后返回媒体字节（支持 Range）。
func (h *Handler) Media(c *gin.Context) {
	id, ok := parseEpisodeID(c)
	if !ok {
		return
	}
	if err := h.verifyQuery(c, id); err != nil {
		return
	}

	episode, err := h.store.GetEpisodeByID(c.Request.Context(), id)
	if errors.Is(err, repository.ErrNotFound) {
		httpx.Fail(c, http.StatusNotFound, httpx.CodeNotFound, "episode not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "get episode failed", slog.Uint64("episode_id", id), slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	if episode.IsLocked {
		httpx.Fail(c, http.StatusForbidden, httpx.CodeEpisodeLocked, "该集已锁定，无法获取播放地址")
		return
	}

	if strings.HasPrefix(episode.PlayURL, "http://") || strings.HasPrefix(episode.PlayURL, "https://") {
		c.Redirect(http.StatusFound, episode.PlayURL)
		return
	}

	rel := strings.TrimPrefix(episode.PlayURL, "/media/")
	rel = strings.TrimPrefix(rel, "/")
	full := filepath.Join(h.mediaDir, filepath.Clean("/"+rel))
	if info, err := os.Stat(full); err != nil || info.IsDir() {
		httpx.Fail(c, http.StatusNotFound, httpx.CodeNotFound, "media file not found")
		return
	}
	http.ServeFile(c.Writer, c.Request, full)
}

// signedURL 生成指向本服务媒体代理接口的签名播放地址。
func (h *Handler) signedURL(episode repository.Episode, expires int64) string {
	return h.baseURL + "/api/v1/episodes/" + strconv.FormatUint(episode.ID, 10) + "/media" +
		"?expires=" + strconv.FormatInt(expires, 10) + "&sig=" + h.signer.Sign(episode.ID, expires)
}

// verifyQuery 校验 expires 与 sig 参数，失败时已写出错误响应并返回错误。
func (h *Handler) verifyQuery(c *gin.Context, id uint64) error {
	rawExpires := strings.TrimSpace(c.Query("expires"))
	signature := strings.TrimSpace(c.Query("sig"))
	if rawExpires == "" || signature == "" {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "expires 与 sig 不能为空")
		return ErrInvalidSignature
	}
	expires, err := strconv.ParseInt(rawExpires, 10, 64)
	if err != nil {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "expires 必须为 Unix 时间戳")
		return ErrInvalidSignature
	}
	if err := h.signer.Verify(id, expires, signature, h.now()); err != nil {
		switch {
		case errors.Is(err, ErrExpired):
			httpx.Fail(c, http.StatusForbidden, httpx.CodePlayURLExpired, "播放地址已过期")
		default:
			httpx.Fail(c, http.StatusForbidden, httpx.CodeInvalidSignature, "播放签名无效")
		}
		return err
	}
	return nil
}

func parseEpisodeID(c *gin.Context) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "id 必须为正整数")
		return 0, false
	}
	return id, true
}
