// Package httpx 定义统一的 HTTP 响应结构与业务错误码。
package httpx

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// 业务错误码：0 表示成功，其余按 HTTP 状态码前缀 + 两位序号编排。
const (
	CodeOK              = 0
	CodeInvalidArgument = 40001
	CodeNotFound        = 40401
	CodeInternal        = 50001
)

// Envelope 是所有接口的统一响应结构。
type Envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

// OK 返回 HTTP 200 与成功业务码。
func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Envelope{Code: CodeOK, Message: "ok", Data: data})
}

// Fail 返回指定 HTTP 状态码与业务错误码。
func Fail(c *gin.Context, status, code int, message string) {
	c.JSON(status, Envelope{Code: code, Message: message, Data: nil})
}
