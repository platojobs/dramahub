// Package progress 提供匿名设备观看进度的同步接口。
package progress

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/auth"
	"github.com/platojobs/dramahub/internal/httpx"
	"github.com/platojobs/dramahub/internal/repository"
)

const (
	defaultPage     = 1
	defaultPageSize = 20
	maxPageSize     = 100
)

// deviceIDPattern 限定设备标识为 8-64 位字母、数字与 ._:-
var deviceIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{7,63}$`)

type progressStore interface {
	Upsert(ctx context.Context, p repository.WatchProgress) (repository.WatchProgress, error)
	ListByDevice(ctx context.Context, deviceID string, page, pageSize int) ([]repository.WatchProgress, int64, error)
}

type episodeStore interface {
	GetEpisodeByID(ctx context.Context, id uint64) (repository.Episode, error)
}

// Handler 处理观看进度同步请求。
type Handler struct {
	progress progressStore
	series   episodeStore
	logger   *slog.Logger
}

// NewHandler 创建观看进度处理器。
func NewHandler(progress progressStore, series episodeStore, logger *slog.Logger) *Handler {
	return &Handler{progress: progress, series: series, logger: logger}
}

type putRequest struct {
	DeviceID    string `json:"device_id"`
	SeriesID    uint64 `json:"series_id"`
	EpisodeID   uint64 `json:"episode_id"`
	PositionSec int    `json:"position_sec"`
	DurationSec int    `json:"duration_sec"`
}

type progressResponse struct {
	DeviceID    string    `json:"device_id"`
	SeriesID    uint64    `json:"series_id"`
	EpisodeID   uint64    `json:"episode_id"`
	PositionSec int       `json:"position_sec"`
	DurationSec int       `json:"duration_sec"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type progressListResponse struct {
	Items    []progressResponse `json:"items"`
	Page     int                `json:"page"`
	PageSize int                `json:"page_size"`
	Total    int64              `json:"total"`
	HasMore  bool               `json:"has_more"`
}

// Put 处理 PUT /api/v1/progress。
// 规则：同一 device_id + series_id 以服务端最后收到的一次上报为准（last-write-wins），
// 允许用户回退进度，updated_at 使用服务端时间。
func (h *Handler) Put(c *gin.Context) {
	var req putRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "请求体需为合法 JSON")
		return
	}
	req.DeviceID = strings.TrimSpace(req.DeviceID)
	if !validDeviceID(req.DeviceID) {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "device_id 需为 8-64 位字母、数字或 ._-:")
		return
	}
	if req.SeriesID == 0 || req.EpisodeID == 0 {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "series_id 与 episode_id 必须为正整数")
		return
	}
	if req.DurationSec <= 0 || req.PositionSec < 0 || req.PositionSec > req.DurationSec {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "position_sec 需在 0-duration_sec 之间且 duration_sec 大于 0")
		return
	}

	episode, err := h.series.GetEpisodeByID(c.Request.Context(), req.EpisodeID)
	if errors.Is(err, repository.ErrNotFound) {
		httpx.Fail(c, http.StatusNotFound, httpx.CodeNotFound, "episode not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "get episode failed", slog.Uint64("episode_id", req.EpisodeID), slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	if episode.SeriesID != req.SeriesID {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "episode 不属于该剧集")
		return
	}

	saved, err := h.progress.Upsert(c.Request.Context(), repository.WatchProgress{
		DeviceID:    req.DeviceID,
		SeriesID:    req.SeriesID,
		EpisodeID:   req.EpisodeID,
		PositionSec: req.PositionSec,
		DurationSec: req.DurationSec,
	})
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "upsert progress failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	httpx.OK(c, toProgressResponse(saved))
}

// Get 处理 GET /api/v1/progress?device_id=，按更新时间倒序分页返回。
// 带有效 Bearer token 时按账号数据键读取，忽略 device_id；未登录时按 device_id 读取。
func (h *Handler) Get(c *gin.Context) {
	deviceID := strings.TrimSpace(c.Query("device_id"))
	if account, ok := auth.AccountFrom(c); ok {
		deviceID = account.DataKey
	} else if !validDeviceID(deviceID) {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "device_id 需为 8-64 位字母、数字或 ._-:")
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

	items, total, err := h.progress.ListByDevice(c.Request.Context(), deviceID, page, pageSize)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "list progress failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}

	resp := make([]progressResponse, 0, len(items))
	for _, item := range items {
		resp = append(resp, toProgressResponse(item))
	}
	httpx.OK(c, progressListResponse{
		Items:    resp,
		Page:     page,
		PageSize: pageSize,
		Total:    total,
		HasMore:  int64(page)*int64(pageSize) < total,
	})
}

func validDeviceID(id string) bool {
	return deviceIDPattern.MatchString(id)
}

func toProgressResponse(p repository.WatchProgress) progressResponse {
	return progressResponse{
		DeviceID:    p.DeviceID,
		SeriesID:    p.SeriesID,
		EpisodeID:   p.EpisodeID,
		PositionSec: p.PositionSec,
		DurationSec: p.DurationSec,
		UpdatedAt:   p.UpdatedAt,
	}
}

func parseQueryInt(raw string, fallback int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	return strconv.Atoi(raw)
}
