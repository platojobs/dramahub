// Package wallet 提供每日签到与金币钱包接口。
package wallet

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/auth"
	"github.com/platojobs/dramahub/internal/httpx"
	"github.com/platojobs/dramahub/internal/repository"
)

const recentCheckinLimit = 30

var deviceIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{7,63}$`)

type walletStore interface {
	CheckIn(ctx context.Context, deviceID string, now time.Time) (repository.CheckinResult, error)
	Summary(ctx context.Context, deviceID string, limit int) (int64, []repository.CheckinRecord, error)
}

// Handler 处理签到与钱包请求。
type Handler struct {
	wallet walletStore
	logger *slog.Logger
	now    func() time.Time
}

// NewHandler 创建钱包处理器。
func NewHandler(wallet walletStore, logger *slog.Logger) *Handler {
	return &Handler{wallet: wallet, logger: logger, now: time.Now}
}

type checkinRequest struct {
	DeviceID string `json:"device_id"`
}

type checkinResponse struct {
	DeviceID         string    `json:"device_id"`
	Date             string    `json:"date"`
	Streak           int       `json:"streak"`
	Reward           int       `json:"reward"`
	Balance          int64     `json:"balance"`
	AlreadyCheckedIn bool      `json:"already_checked_in"`
	CreatedAt        time.Time `json:"created_at"`
}

type recordResponse struct {
	Date      string    `json:"date"`
	Streak    int       `json:"streak"`
	Reward    int       `json:"reward"`
	CreatedAt time.Time `json:"created_at"`
}

type walletResponse struct {
	DeviceID string           `json:"device_id"`
	Balance  int64            `json:"balance"`
	Checkins []recordResponse `json:"checkins"`
}

// CheckIn 处理 POST /api/v1/checkin：自然日按东八区计算，同日重复不入账。
func (h *Handler) CheckIn(c *gin.Context) {
	var req checkinRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "请求体需为合法 JSON")
		return
	}
	req.DeviceID = strings.TrimSpace(req.DeviceID)
	if !validDeviceID(req.DeviceID) {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "device_id 需为 8-64 位字母、数字或 ._-:")
		return
	}

	result, err := h.wallet.CheckIn(c.Request.Context(), req.DeviceID, h.now())
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "checkin failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	httpx.OK(c, checkinResponse{
		DeviceID:         req.DeviceID,
		Date:             result.Date,
		Streak:           result.Streak,
		Reward:           result.Reward,
		Balance:          result.Balance,
		AlreadyCheckedIn: result.Already,
		CreatedAt:        result.CreatedAt,
	})
}

// Wallet 处理 GET /api/v1/wallet?device_id=：余额与最近签到记录。
// 带有效 Bearer token 时按账号数据键读取，忽略 device_id；未登录时按 device_id 读取。
func (h *Handler) Wallet(c *gin.Context) {
	deviceID := strings.TrimSpace(c.Query("device_id"))
	if account, ok := auth.AccountFrom(c); ok {
		deviceID = account.DataKey
	} else if !validDeviceID(deviceID) {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "device_id 需为 8-64 位字母、数字或 ._-:")
		return
	}

	balance, records, err := h.wallet.Summary(c.Request.Context(), deviceID, recentCheckinLimit)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "get wallet failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}

	items := make([]recordResponse, 0, len(records))
	for _, record := range records {
		items = append(items, recordResponse{
			Date:      record.Date,
			Streak:    record.Streak,
			Reward:    record.Reward,
			CreatedAt: record.CreatedAt,
		})
	}
	httpx.OK(c, walletResponse{DeviceID: deviceID, Balance: balance, Checkins: items})
}

func validDeviceID(id string) bool {
	return deviceIDPattern.MatchString(id)
}
