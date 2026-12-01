// Package favorites 提供匿名设备追剧（收藏）同步接口。
package favorites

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

type favoriteStore interface {
	Add(ctx context.Context, deviceID string, seriesID uint64) (repository.Favorite, error)
	Delete(ctx context.Context, deviceID string, seriesID uint64) error
	ListByDevice(ctx context.Context, deviceID string, page, pageSize int) ([]repository.Favorite, int64, error)
}

type seriesStore interface {
	GetByID(ctx context.Context, id uint64) (repository.SeriesDetail, error)
}

// Handler 处理追剧收藏请求。
type Handler struct {
	favorites favoriteStore
	series    seriesStore
	logger    *slog.Logger
}

// NewHandler 创建收藏处理器。
func NewHandler(favorites favoriteStore, series seriesStore, logger *slog.Logger) *Handler {
	return &Handler{favorites: favorites, series: series, logger: logger}
}

type addRequest struct {
	DeviceID string `json:"device_id"`
	SeriesID uint64 `json:"series_id"`
}

type favoriteResponse struct {
	DeviceID  string    `json:"device_id"`
	SeriesID  uint64    `json:"series_id"`
	CreatedAt time.Time `json:"created_at"`
}

type favoriteListResponse struct {
	Items    []favoriteResponse `json:"items"`
	Page     int                `json:"page"`
	PageSize int                `json:"page_size"`
	Total    int64              `json:"total"`
	HasMore  bool               `json:"has_more"`
}

// Add 处理 POST /api/v1/favorites；重复收藏返回同一记录，幂等。
func (h *Handler) Add(c *gin.Context) {
	var req addRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "请求体需为合法 JSON")
		return
	}
	req.DeviceID = strings.TrimSpace(req.DeviceID)
	if !validDeviceID(req.DeviceID) {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "device_id 需为 8-64 位字母、数字或 ._-:")
		return
	}
	if req.SeriesID == 0 {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "series_id 必须为正整数")
		return
	}
	if _, err := h.series.GetByID(c.Request.Context(), req.SeriesID); errors.Is(err, repository.ErrNotFound) {
		httpx.Fail(c, http.StatusNotFound, httpx.CodeNotFound, "series not found")
		return
	} else if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "get series failed", slog.Uint64("series_id", req.SeriesID), slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}

	saved, err := h.favorites.Add(c.Request.Context(), req.DeviceID, req.SeriesID)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "add favorite failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	httpx.OK(c, toFavoriteResponse(saved))
}

// Delete 处理 DELETE /api/v1/favorites/:series_id?device_id=。
// 语义：取消收藏成功与「本来就没收藏」都返回 204（幂等）；剧集不存在返回 404。
func (h *Handler) Delete(c *gin.Context) {
	deviceID := strings.TrimSpace(c.Query("device_id"))
	if !validDeviceID(deviceID) {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "device_id 需为 8-64 位字母、数字或 ._-:")
		return
	}
	seriesID, err := strconv.ParseUint(c.Param("series_id"), 10, 64)
	if err != nil || seriesID == 0 {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "series_id 必须为正整数")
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

	if err := h.favorites.Delete(c.Request.Context(), deviceID, seriesID); err != nil {
		h.logger.ErrorContext(c.Request.Context(), "delete favorite failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	c.Status(http.StatusNoContent)
}

// List 处理 GET /api/v1/favorites?device_id=，按收藏时间倒序分页。
// 带有效 Bearer token 时按账号数据键读取，忽略 device_id；未登录时按 device_id 读取。
func (h *Handler) List(c *gin.Context) {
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

	items, total, err := h.favorites.ListByDevice(c.Request.Context(), deviceID, page, pageSize)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "list favorites failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}

	resp := make([]favoriteResponse, 0, len(items))
	for _, item := range items {
		resp = append(resp, toFavoriteResponse(item))
	}
	httpx.OK(c, favoriteListResponse{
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

func toFavoriteResponse(f repository.Favorite) favoriteResponse {
	return favoriteResponse{DeviceID: f.DeviceID, SeriesID: f.SeriesID, CreatedAt: f.CreatedAt}
}

func parseQueryInt(raw string, fallback int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	return strconv.Atoi(raw)
}
