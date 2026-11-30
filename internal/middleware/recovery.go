package middleware

import (
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/httpx"
)

// Recovery 捕获处理链中的 panic，记录堆栈并返回 500。
func Recovery(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}

			logger.Error("panic recovered",
				slog.String("request_id", c.GetString(httpx.RequestIDKey)),
				slog.Any("panic", rec),
				slog.String("method", c.Request.Method),
				slog.String("path", c.Request.URL.Path),
				slog.String("stack", string(debug.Stack())),
			)

			// 响应已开始写出时无法再改写状态码，只终止后续处理。
			if c.Writer.Written() {
				c.Abort()
				return
			}
			c.Abort()
			httpx.Fail(c, http.StatusInternalServerError, httpx.CodeInternal, "internal server error")
		}()

		c.Next()
	}
}
