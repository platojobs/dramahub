package playback

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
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
	store  episodeStore
	signer *Signer
	logger *slog.Logger
	now    func() time.Time
}

// NewHandler 创建播放地址处理器。
func NewHandler(store episodeStore, signer *Signer, logger *slog.Logger) *Handler {
	return &Handler{store: store, signer: signer, logger: logger, now: time.Now}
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
		PlayURL:   episode.PlayURL,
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

	rawExpires := strings.TrimSpace(c.Query("expires"))
	signature := strings.TrimSpace(c.Query("sig"))
	if rawExpires == "" || signature == "" {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "expires 与 sig 不能为空")
		return
	}
	expires, err := strconv.ParseInt(rawExpires, 10, 64)
	if err != nil {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "expires 必须为 Unix 时间戳")
		return
	}

	if err := h.signer.Verify(id, expires, signature, h.now()); err != nil {
		switch {
		case errors.Is(err, ErrExpired):
			httpx.Fail(c, http.StatusForbidden, httpx.CodePlayURLExpired, "播放地址已过期")
		default:
			httpx.Fail(c, http.StatusForbidden, httpx.CodeInvalidSignature, "播放签名无效")
		}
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

	httpx.OK(c, playVerifyResponse{EpisodeID: episode.ID, PlayURL: episode.PlayURL})
}

func parseEpisodeID(c *gin.Context) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "id 必须为正整数")
		return 0, false
	}
	return id, true
}
