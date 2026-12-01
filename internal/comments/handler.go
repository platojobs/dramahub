// Package comments 提供剧集评论与一级回复接口。
package comments

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/httpx"
	"github.com/platojobs/dramahub/internal/repository"
)

const (
	defaultPage       = 1
	defaultPageSize   = 20
	maxPageSize       = 100
	maxContentRunes   = 500
	replyPreviewLimit = 3
)

// deviceIDPattern 限定设备标识为 8-64 位字母、数字与 ._:-
var deviceIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{7,63}$`)

type commentStore interface {
	Create(ctx context.Context, c repository.Comment) (repository.Comment, error)
	GetByID(ctx context.Context, id uint64) (repository.Comment, error)
	DeleteByOwner(ctx context.Context, id uint64, deviceID string) (bool, error)
	ListTopLevel(ctx context.Context, seriesID uint64, page, pageSize int) ([]repository.Comment, int64, error)
	ReplyCounts(ctx context.Context, parentIDs []uint64) (map[uint64]int64, error)
	ListReplies(ctx context.Context, parentIDs []uint64, limit int) (map[uint64][]repository.Comment, error)
}

type seriesStore interface {
	GetByID(ctx context.Context, id uint64) (repository.SeriesDetail, error)
}

type episodeStore interface {
	GetEpisodeByID(ctx context.Context, id uint64) (repository.Episode, error)
}

// Handler 处理评论相关请求。
type Handler struct {
	comments commentStore
	series   seriesStore
	episodes episodeStore
	logger   *slog.Logger
}

// NewHandler 创建评论处理器。
func NewHandler(comments commentStore, series seriesStore, episodes episodeStore, logger *slog.Logger) *Handler {
	return &Handler{comments: comments, series: series, episodes: episodes, logger: logger}
}

type createRequest struct {
	DeviceID  string  `json:"device_id"`
	EpisodeID *uint64 `json:"episode_id"`
	ParentID  *uint64 `json:"parent_id"`
	Content   string  `json:"content"`
}

type commentResponse struct {
	ID        uint64    `json:"id"`
	SeriesID  uint64    `json:"series_id"`
	EpisodeID *uint64   `json:"episode_id"`
	DeviceID  string    `json:"device_id"`
	ParentID  *uint64   `json:"parent_id"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

type topLevelResponse struct {
	commentResponse
	ReplyCount int64             `json:"reply_count"`
	Replies    []commentResponse `json:"replies"`
}

type commentListResponse struct {
	Items    []topLevelResponse `json:"items"`
	Page     int                `json:"page"`
	PageSize int                `json:"page_size"`
	Total    int64              `json:"total"`
	HasMore  bool               `json:"has_more"`
}

// Create 处理 POST /api/v1/series/:id/comments。
func (h *Handler) Create(c *gin.Context) {
	seriesID, ok := parseID(c.Param("id"))
	if !ok {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "series id 必须为正整数")
		return
	}

	var req createRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "请求体需为合法 JSON")
		return
	}
	req.DeviceID = strings.TrimSpace(req.DeviceID)
	if !validDeviceID(req.DeviceID) {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "device_id 需为 8-64 位字母、数字或 ._-:")
		return
	}
	content := strings.TrimSpace(req.Content)
	if n := utf8.RuneCountInString(content); n < 1 || n > maxContentRunes {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "评论内容需为 1-500 个字符且不能为空白")
		return
	}

	if _, err := h.series.GetByID(c.Request.Context(), seriesID); errors.Is(err, repository.ErrNotFound) {
		httpx.Fail(c, http.StatusNotFound, httpx.CodeNotFound, "series not found")
		return
	} else if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "get series failed", slog.Uint64("series_id", seriesID), slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}

	var episodeID *uint64
	if req.EpisodeID != nil && *req.EpisodeID != 0 {
		episode, err := h.episodes.GetEpisodeByID(c.Request.Context(), *req.EpisodeID)
		if errors.Is(err, repository.ErrNotFound) {
			httpx.Fail(c, http.StatusNotFound, httpx.CodeNotFound, "episode not found")
			return
		}
		if err != nil {
			h.logger.ErrorContext(c.Request.Context(), "get episode failed", slog.Any("error", err))
			httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
			return
		}
		if episode.SeriesID != seriesID {
			httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "episode 不属于该剧集")
			return
		}
		episodeID = req.EpisodeID
	}

	var parentID *uint64
	if req.ParentID != nil && *req.ParentID != 0 {
		parent, err := h.comments.GetByID(c.Request.Context(), *req.ParentID)
		if errors.Is(err, repository.ErrNotFound) {
			httpx.Fail(c, http.StatusNotFound, httpx.CodeNotFound, "parent comment not found")
			return
		}
		if err != nil {
			h.logger.ErrorContext(c.Request.Context(), "get parent comment failed", slog.Any("error", err))
			httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
			return
		}
		if parent.SeriesID != seriesID {
			httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "父评论不属于该剧集")
			return
		}
		if parent.ParentID != nil {
			httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "仅支持一级回复，不能回复回复")
			return
		}
		parentID = req.ParentID
	}

	saved, err := h.comments.Create(c.Request.Context(), repository.Comment{
		SeriesID:  seriesID,
		EpisodeID: episodeID,
		DeviceID:  req.DeviceID,
		ParentID:  parentID,
		Content:   content,
	})
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "create comment failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	httpx.OK(c, toCommentResponse(saved))
}

// List 处理 GET /api/v1/series/:id/comments，顶层评论倒序，带回复数与最早若干条回复。
func (h *Handler) List(c *gin.Context) {
	seriesID, ok := parseID(c.Param("id"))
	if !ok {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "series id 必须为正整数")
		return
	}
	page, err := parseQueryInt(c.Query("page"), defaultPage)
	if err != nil || page < 1 {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "page 必须为正整数")
		return
	}
	pageSize, err := parseQueryInt(c.Query("page_size"), defaultPageSize)
	if err != nil || pageSize < 1 || pageSize > maxPageSize {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "page_size 需在 1-100 之间")
		return
	}

	if _, err := h.series.GetByID(c.Request.Context(), seriesID); errors.Is(err, repository.ErrNotFound) {
		httpx.Fail(c, http.StatusNotFound, httpx.CodeNotFound, "series not found")
		return
	} else if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "get series failed", slog.Uint64("series_id", seriesID), slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}

	items, total, err := h.comments.ListTopLevel(c.Request.Context(), seriesID, page, pageSize)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "list comments failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}

	ids := make([]uint64, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	counts, err := h.comments.ReplyCounts(c.Request.Context(), ids)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "count replies failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	replies, err := h.comments.ListReplies(c.Request.Context(), ids, replyPreviewLimit)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "list replies failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}

	resp := make([]topLevelResponse, 0, len(items))
	for _, item := range items {
		replyItems := make([]commentResponse, 0, len(replies[item.ID]))
		for _, reply := range replies[item.ID] {
			replyItems = append(replyItems, toCommentResponse(reply))
		}
		resp = append(resp, topLevelResponse{
			commentResponse: toCommentResponse(item),
			ReplyCount:      counts[item.ID],
			Replies:         replyItems,
		})
	}
	httpx.OK(c, commentListResponse{
		Items:    resp,
		Page:     page,
		PageSize: pageSize,
		Total:    total,
		HasMore:  int64(page)*int64(pageSize) < total,
	})
}

// Delete 处理 DELETE /api/v1/comments/:id?device_id=，仅允许删除本人评论。
func (h *Handler) Delete(c *gin.Context) {
	deviceID := strings.TrimSpace(c.Query("device_id"))
	if !validDeviceID(deviceID) {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "device_id 需为 8-64 位字母、数字或 ._-:")
		return
	}
	commentID, ok := parseID(c.Param("id"))
	if !ok {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "评论 id 必须为正整数")
		return
	}

	comment, err := h.comments.GetByID(c.Request.Context(), commentID)
	if errors.Is(err, repository.ErrNotFound) {
		httpx.Fail(c, http.StatusNotFound, httpx.CodeNotFound, "comment not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "get comment failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	if comment.DeviceID != deviceID {
		httpx.Fail(c, http.StatusForbidden, httpx.CodeNotOwner, "只能删除自己的评论")
		return
	}

	deleted, err := h.comments.DeleteByOwner(c.Request.Context(), commentID, deviceID)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "delete comment failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	if !deleted {
		httpx.Fail(c, http.StatusNotFound, httpx.CodeNotFound, "comment not found")
		return
	}
	c.Status(http.StatusNoContent)
}

func toCommentResponse(c repository.Comment) commentResponse {
	return commentResponse{
		ID:        c.ID,
		SeriesID:  c.SeriesID,
		EpisodeID: c.EpisodeID,
		DeviceID:  c.DeviceID,
		ParentID:  c.ParentID,
		Content:   c.Content,
		CreatedAt: c.CreatedAt,
	}
}

func validDeviceID(id string) bool {
	return deviceIDPattern.MatchString(id)
}

func parseID(raw string) (uint64, bool) {
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		return 0, false
	}
	return id, true
}

func parseQueryInt(raw string, fallback int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	return strconv.Atoi(raw)
}
