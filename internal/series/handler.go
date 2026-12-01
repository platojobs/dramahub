// Package series 提供剧集目录的 HTTP 接口。
package series

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/httpx"
	"github.com/platojobs/dramahub/internal/repository"
)

const (
	defaultPage     = 1
	defaultPageSize = 20
	maxPageSize     = 100
	maxQueryRunes   = 100
)

// Handler 处理剧集目录相关请求。
type Handler struct {
	repo   *repository.SeriesRepository
	logger *slog.Logger
}

// NewHandler 创建剧集接口处理器。
func NewHandler(repo *repository.SeriesRepository, logger *slog.Logger) *Handler {
	return &Handler{repo: repo, logger: logger}
}

type seriesResponse struct {
	ID          uint64    `json:"id"`
	Title       string    `json:"title"`
	CoverURL    string    `json:"cover_url"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	Category    string    `json:"category"`
	LikeCount   int64     `json:"like_count"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type episodeResponse struct {
	ID              uint64    `json:"id"`
	EpisodeNumber   int       `json:"episode_number"`
	Title           string    `json:"title"`
	DurationSeconds int       `json:"duration_seconds"`
	PlayURL         string    `json:"play_url"`
	IsLocked        bool      `json:"is_locked"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type seriesListResponse struct {
	Items    []seriesResponse `json:"items"`
	Page     int              `json:"page"`
	PageSize int              `json:"page_size"`
	Total    int64            `json:"total"`
	HasMore  bool             `json:"has_more"`
}

type categoryResponse struct {
	Category    string `json:"category"`
	SeriesCount int64  `json:"series_count"`
}

type categoryListResponse struct {
	Items []categoryResponse `json:"items"`
}

type seriesDetailResponse struct {
	seriesResponse
	Episodes []episodeResponse `json:"episodes"`
}

// List 处理 GET /api/v1/series。
func (h *Handler) List(c *gin.Context) {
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

	query := strings.TrimSpace(c.Query("q"))
	if utf8.RuneCountInString(query) > maxQueryRunes {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "q 长度不能超过 100 个字符")
		return
	}

	result, err := h.repo.List(c.Request.Context(), repository.ListFilter{
		Category: strings.TrimSpace(c.Query("category")),
		Query:    query,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "list series failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}

	items := make([]seriesResponse, 0, len(result.Items))
	for _, item := range result.Items {
		items = append(items, toSeriesResponse(item))
	}

	httpx.OK(c, seriesListResponse{
		Items:    items,
		Page:     page,
		PageSize: pageSize,
		Total:    result.Total,
		HasMore:  int64(page)*int64(pageSize) < result.Total,
	})
}

// Categories 处理 GET /api/v1/categories，返回分类及其剧集数量。
func (h *Handler) Categories(c *gin.Context) {
	items, err := h.repo.Categories(c.Request.Context())
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "count categories failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}

	resp := make([]categoryResponse, 0, len(items))
	for _, item := range items {
		resp = append(resp, categoryResponse{Category: item.Category, SeriesCount: item.Count})
	}
	httpx.OK(c, categoryListResponse{Items: resp})
}

// Get 处理 GET /api/v1/series/:id。
func (h *Handler) Get(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "id 必须为正整数")
		return
	}

	detail, err := h.repo.GetByID(c.Request.Context(), id)
	if errors.Is(err, repository.ErrNotFound) {
		httpx.Fail(c, http.StatusNotFound, httpx.CodeNotFound, "series not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "get series failed", slog.Uint64("series_id", id), slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}

	episodes := make([]episodeResponse, 0, len(detail.Episodes))
	for _, item := range detail.Episodes {
		episodes = append(episodes, toEpisodeResponse(item))
	}

	httpx.OK(c, seriesDetailResponse{
		seriesResponse: toSeriesResponse(detail.Series),
		Episodes:       episodes,
	})
}

func toSeriesResponse(item repository.Series) seriesResponse {
	return seriesResponse{
		ID:          item.ID,
		Title:       item.Title,
		CoverURL:    item.CoverURL,
		Description: item.Description,
		Status:      item.Status,
		Category:    item.Category,
		LikeCount:   item.LikeCount,
		CreatedAt:   item.CreatedAt,
		UpdatedAt:   item.UpdatedAt,
	}
}

func toEpisodeResponse(item repository.Episode) episodeResponse {
	return episodeResponse{
		ID:              item.ID,
		EpisodeNumber:   item.EpisodeNumber,
		Title:           item.Title,
		DurationSeconds: item.DurationSeconds,
		PlayURL:         item.PlayURL,
		IsLocked:        item.IsLocked,
		CreatedAt:       item.CreatedAt,
		UpdatedAt:       item.UpdatedAt,
	}
}

func parseQueryInt(raw string, fallback int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	return strconv.Atoi(raw)
}
