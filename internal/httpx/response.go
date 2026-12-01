// Package httpx 定义统一的 HTTP 响应结构与业务错误码。
package httpx

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// 业务错误码：0 表示成功，其余按 HTTP 状态码前缀 + 两位序号编排。
const (
	CodeOK               = 0
	CodeInvalidArgument  = 40001
	CodeUnauthorized     = 40101
	CodeEpisodeLocked    = 40301
	CodePlayURLExpired   = 40302
	CodeInvalidSignature = 40303
	CodeNotOwner         = 40304
	CodeNotFound         = 40401
	CodeConflict         = 40901
	CodePayloadTooLarge  = 41301
	CodeInternal         = 50001
)

// RequestIDKey 是请求 ID 在 gin.Context 中的键。
const RequestIDKey = "request_id"

// Envelope 是所有接口的统一响应结构。
type Envelope struct {
	Code      int    `json:"code"`
	Message   string `json:"message"`
	Data      any    `json:"data"`
	RequestID string `json:"request_id,omitempty"`
}

// OK 返回 HTTP 200 与成功业务码。
func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Envelope{Code: CodeOK, Message: "ok", Data: data})
}

// Fail 返回指定 HTTP 状态码与业务错误码，并带上请求 ID 便于排查。
func Fail(c *gin.Context, status, code int, message string) {
	c.JSON(status, Envelope{
		Code:      code,
		Message:   message,
		Data:      nil,
		RequestID: c.GetString(RequestIDKey),
	})
}
