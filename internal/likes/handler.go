// Package likes 提供剧集/分集点赞与批量计数接口。
package likes

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/httpx"
	"github.com/platojobs/dramahub/internal/repository"
)

const (
	targetSeries  = "series"
	targetEpisode = "episode"
	maxQueryIDs   = 100
)

var deviceIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{7,63}$`)

type likeStore interface {
	Add(ctx context.Context, deviceID, targetType string, targetID uint64) error
	Delete(ctx context.Context, deviceID, targetType string, targetID uint64) error
	Count(ctx context.Context, targetType string, targetID uint64) (int64, error)
	Counts(ctx context.Context, targetType string, ids []uint64) (map[uint64]int64, error)
}

type seriesStore interface {
	GetByID(ctx context.Context, id uint64) (repository.SeriesDetail, error)
}

type episodeStore interface {
	GetEpisodeByID(ctx context.Context, id uint64) (repository.Episode, error)
}

// Handler 处理点赞相关请求。
type Handler struct {
	likes    likeStore
	series   seriesStore
	episodes episodeStore
	logger   *slog.Logger
}

// NewHandler 创建点赞处理器。
func NewHandler(likes likeStore, series seriesStore, episodes episodeStore, logger *slog.Logger) *Handler {
	return &Handler{likes: likes, series: series, episodes: episodes, logger: logger}
}

type likeRequest struct {
	DeviceID   string `json:"device_id"`
	TargetType string `json:"target_type"`
	TargetID   uint64 `json:"target_id"`
}

type likeResponse struct {
	DeviceID   string `json:"device_id"`
	TargetType string `json:"target_type"`
	TargetID   uint64 `json:"target_id"`
	LikeCount  int64  `json:"like_count"`
}

type countItem struct {
	TargetID  uint64 `json:"target_id"`
	LikeCount int64  `json:"like_count"`
}

type countsResponse struct {
	TargetType string      `json:"target_type"`
	Items      []countItem `json:"items"`
}

// Add 处理 PUT /api/v1/likes；重复点赞幂等。
func (h *Handler) Add(c *gin.Context) {
	var req likeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "请求体需为合法 JSON")
		return
	}
	req.DeviceID = strings.TrimSpace(req.DeviceID)
	req.TargetType = strings.TrimSpace(req.TargetType)
	if !validDeviceID(req.DeviceID) {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "device_id 需为 8-64 位字母、数字或 ._-:")
		return
	}
	if !validTargetType(req.TargetType) {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "target_type 仅支持 series 或 episode")
		return
	}
	if req.TargetID == 0 {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "target_id 必须为正整数")
		return
	}

	exists, err := h.targetExists(c.Request.Context(), req.TargetType, req.TargetID)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "check like target failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	if !exists {
		httpx.Fail(c, http.StatusNotFound, httpx.CodeNotFound, "target not found")
		return
	}

	if err := h.likes.Add(c.Request.Context(), req.DeviceID, req.TargetType, req.TargetID); err != nil {
		h.logger.ErrorContext(c.Request.Context(), "add like failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	count, err := h.likes.Count(c.Request.Context(), req.TargetType, req.TargetID)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "count likes failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	httpx.OK(c, likeResponse{
		DeviceID:   req.DeviceID,
		TargetType: req.TargetType,
		TargetID:   req.TargetID,
		LikeCount:  count,
	})
}

// Delete 处理 DELETE /api/v1/likes?device_id=&target_type=&target_id=；未点赞也返回 204。
func (h *Handler) Delete(c *gin.Context) {
	deviceID := strings.TrimSpace(c.Query("device_id"))
	targetType := strings.TrimSpace(c.Query("target_type"))
	targetID, err := strconv.ParseUint(strings.TrimSpace(c.Query("target_id")), 10, 64)
	if !validDeviceID(deviceID) {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "device_id 需为 8-64 位字母、数字或 ._-:")
		return
	}
	if !validTargetType(targetType) {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "target_type 仅支持 series 或 episode")
		return
	}
	if err != nil || targetID == 0 {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "target_id 必须为正整数")
		return
	}

	exists, err := h.targetExists(c.Request.Context(), targetType, targetID)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "check like target failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	if !exists {
		httpx.Fail(c, http.StatusNotFound, httpx.CodeNotFound, "target not found")
		return
	}

	if err := h.likes.Delete(c.Request.Context(), deviceID, targetType, targetID); err != nil {
		h.logger.ErrorContext(c.Request.Context(), "delete like failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	c.Status(http.StatusNoContent)
}

// Counts 处理 GET /api/v1/likes/counts?target_type=&ids=1,2,3，未点赞的 id 返回 0。
func (h *Handler) Counts(c *gin.Context) {
	targetType := strings.TrimSpace(c.Query("target_type"))
	if !validTargetType(targetType) {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "target_type 仅支持 series 或 episode")
		return
	}
	ids, err := parseIDs(c.Query("ids"))
	if err != nil {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "ids 需为 1-100 个逗号分隔的正整数")
		return
	}

	counts, err := h.likes.Counts(c.Request.Context(), targetType, ids)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "count likes batch failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	items := make([]countItem, 0, len(ids))
	for _, id := range ids {
		items = append(items, countItem{TargetID: id, LikeCount: counts[id]})
	}
	httpx.OK(c, countsResponse{TargetType: targetType, Items: items})
}

func (h *Handler) targetExists(ctx context.Context, targetType string, id uint64) (bool, error) {
	if targetType == targetSeries {
		if _, err := h.series.GetByID(ctx, id); errors.Is(err, repository.ErrNotFound) {
			return false, nil
		} else if err != nil {
			return false, err
		}
		return true, nil
	}
	if _, err := h.episodes.GetEpisodeByID(ctx, id); errors.Is(err, repository.ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, nil
}

func validDeviceID(id string) bool {
	return deviceIDPattern.MatchString(id)
}

func validTargetType(t string) bool {
	return t == targetSeries || t == targetEpisode
}

func parseIDs(raw string) ([]uint64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("empty ids")
	}
	parts := strings.Split(raw, ",")
	if len(parts) > maxQueryIDs {
		return nil, errors.New("too many ids")
	}
	ids := make([]uint64, 0, len(parts))
	seen := make(map[uint64]struct{}, len(parts))
	for _, part := range parts {
		id, err := strconv.ParseUint(strings.TrimSpace(part), 10, 64)
		if err != nil || id == 0 {
			return nil, errors.New("invalid id")
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids, nil
}
