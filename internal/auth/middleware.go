package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/httpx"
	"github.com/platojobs/dramahub/internal/repository"
)

const (
	accountContextKey = "auth.account"
	bearerPrefix      = "bearer "
)

// TokenVerifier 校验 token 并返回账号 ID。
type TokenVerifier interface {
	Parse(token string) (uint64, error)
}

// AccountLoader 按账号 ID 加载账号。
type AccountLoader interface {
	GetByID(ctx context.Context, id uint64) (repository.Account, error)
}

// Required 要求请求必须携带有效 token，否则返回 401。
func Required(tokens TokenVerifier, accounts AccountLoader) gin.HandlerFunc {
	return authenticate(tokens, accounts, true)
}

// Optional 允许匿名请求；一旦携带 Authorization 头，token 必须有效，
// 无效时返回 401 而不回落到 device_id 规则。
func Optional(tokens TokenVerifier, accounts AccountLoader) gin.HandlerFunc {
	return authenticate(tokens, accounts, false)
}

// AccountFrom 取出中间件写入的账号。
func AccountFrom(c *gin.Context) (repository.Account, bool) {
	value, ok := c.Get(accountContextKey)
	if !ok {
		return repository.Account{}, false
	}
	account, ok := value.(repository.Account)
	return account, ok
}

func authenticate(tokens TokenVerifier, accounts AccountLoader, required bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := strings.TrimSpace(c.GetHeader("Authorization"))
		if raw == "" {
			if required {
				unauthorized(c, "缺少 Authorization: Bearer <token>")
				return
			}
			c.Next()
			return
		}
		if len(raw) <= len(bearerPrefix) || !strings.EqualFold(raw[:len(bearerPrefix)], bearerPrefix) {
			unauthorized(c, "Authorization 需为 Bearer <token>")
			return
		}

		accountID, err := tokens.Parse(strings.TrimSpace(raw[len(bearerPrefix):]))
		if err != nil {
			unauthorized(c, "token 无效或已过期")
			return
		}
		account, err := accounts.GetByID(c.Request.Context(), accountID)
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				unauthorized(c, "token 对应的账号不存在")
				return
			}
			slog.ErrorContext(c.Request.Context(), "load account for token failed", slog.Any("error", err))
			httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
			c.Abort()
			return
		}

		c.Set(accountContextKey, account)
		c.Next()
	}
}

func unauthorized(c *gin.Context, message string) {
	httpx.Fail(c, http.StatusUnauthorized, httpx.CodeUnauthorized, message)
	c.Abort()
}
