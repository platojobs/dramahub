package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/httpx"
	"github.com/platojobs/dramahub/internal/repository"
)

var deviceIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{7,63}$`)

type accountStore interface {
	Create(ctx context.Context, email, passwordHash, dataKey string) (repository.Account, error)
	GetByEmail(ctx context.Context, email string) (repository.Account, error)
	GetByID(ctx context.Context, id uint64) (repository.Account, error)
	BindDevice(ctx context.Context, accountID uint64, deviceID string) (repository.Account, error)
}

type tokenIssuer interface {
	Issue(accountID uint64) (string, time.Time, error)
}

// Handler 处理账号注册、登录、当前账号与设备归集请求。
type Handler struct {
	accounts accountStore
	tokens   tokenIssuer
	logger   *slog.Logger
}

// NewHandler 创建账号处理器。
func NewHandler(accounts accountStore, tokens tokenIssuer, logger *slog.Logger) *Handler {
	return &Handler{accounts: accounts, tokens: tokens, logger: logger}
}

type credentialsRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type bindRequest struct {
	DeviceID string `json:"device_id"`
}

type accountResponse struct {
	ID            uint64    `json:"id"`
	Email         string    `json:"email"`
	BoundDeviceID string    `json:"bound_device_id"`
	CreatedAt     time.Time `json:"created_at"`
}

type loginResponse struct {
	Token     string          `json:"token"`
	TokenType string          `json:"token_type"`
	ExpiresAt time.Time       `json:"expires_at"`
	Account   accountResponse `json:"account"`
}

// Register 处理 POST /api/v1/auth/register：邮箱唯一，密码使用 bcrypt 慢哈希。
func (h *Handler) Register(c *gin.Context) {
	var req credentialsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "请求体需为合法 JSON")
		return
	}
	email, err := NormalizeEmail(req.Email)
	if err != nil {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "邮箱格式不合法")
		return
	}
	if err := ValidatePassword(req.Password); err != nil {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, err.Error())
		return
	}

	passwordHash, err := HashPassword(req.Password)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "hash password failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	dataKey, err := NewDataKey()
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "generate data key failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}

	account, err := h.accounts.Create(c.Request.Context(), email, passwordHash, dataKey)
	if errors.Is(err, repository.ErrEmailExists) {
		httpx.Fail(c, http.StatusConflict, httpx.CodeConflict, "该邮箱已注册")
		return
	}
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "create account failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	httpx.OK(c, toAccountResponse(account))
}

// Login 处理 POST /api/v1/auth/login：校验邮箱与密码，签发短期 JWT。
func (h *Handler) Login(c *gin.Context) {
	var req credentialsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "请求体需为合法 JSON")
		return
	}
	email, err := NormalizeEmail(req.Email)
	if err != nil {
		httpx.Fail(c, http.StatusUnauthorized, httpx.CodeUnauthorized, "邮箱或密码错误")
		return
	}

	account, err := h.accounts.GetByEmail(c.Request.Context(), email)
	if errors.Is(err, repository.ErrNotFound) {
		httpx.Fail(c, http.StatusUnauthorized, httpx.CodeUnauthorized, "邮箱或密码错误")
		return
	}
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "get account failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	if !VerifyPassword(account.PasswordHash, req.Password) {
		httpx.Fail(c, http.StatusUnauthorized, httpx.CodeUnauthorized, "邮箱或密码错误")
		return
	}

	token, expiresAt, err := h.tokens.Issue(account.ID)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "issue token failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	httpx.OK(c, loginResponse{
		Token:     token,
		TokenType: "Bearer",
		ExpiresAt: expiresAt,
		Account:   toAccountResponse(account),
	})
}

// Me 处理 GET /api/v1/me，依赖 Required 中间件注入账号。
func (h *Handler) Me(c *gin.Context) {
	account, ok := AccountFrom(c)
	if !ok {
		httpx.Fail(c, http.StatusUnauthorized, httpx.CodeUnauthorized, "缺少有效的登录凭证")
		return
	}
	httpx.OK(c, toAccountResponse(account))
}

// Bind 处理 POST /api/v1/auth/bind：把设备已有进度、收藏、钱包与签到并入账号。
func (h *Handler) Bind(c *gin.Context) {
	var req bindRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "请求体需为合法 JSON")
		return
	}
	req.DeviceID = strings.TrimSpace(req.DeviceID)
	if !deviceIDPattern.MatchString(req.DeviceID) {
		httpx.Fail(c, http.StatusBadRequest, httpx.CodeInvalidArgument, "device_id 需为 8-64 位字母、数字或 ._-:")
		return
	}

	account, ok := AccountFrom(c)
	if !ok {
		httpx.Fail(c, http.StatusUnauthorized, httpx.CodeUnauthorized, "缺少有效的登录凭证")
		return
	}

	bound, err := h.accounts.BindDevice(c.Request.Context(), account.ID, req.DeviceID)
	if errors.Is(err, repository.ErrDeviceBound) {
		httpx.Fail(c, http.StatusConflict, httpx.CodeConflict, "该设备已绑定其他账号")
		return
	}
	if errors.Is(err, repository.ErrNotFound) {
		httpx.Fail(c, http.StatusUnauthorized, httpx.CodeUnauthorized, "token 对应的账号不存在")
		return
	}
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "bind device failed", slog.Any("error", err))
		httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		return
	}
	httpx.OK(c, toAccountResponse(bound))
}

func toAccountResponse(account repository.Account) accountResponse {
	return accountResponse{
		ID:            account.ID,
		Email:         account.Email,
		BoundDeviceID: account.BoundDeviceID,
		CreatedAt:     account.CreatedAt,
	}
}
