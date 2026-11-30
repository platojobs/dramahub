package httpserver

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// healthResponse 是 /healthz 与 /readyz 的统一响应结构。
type healthResponse struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks,omitempty"`
}

// healthHandler 只反映进程存活，不依赖任何外部资源。
func healthHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, healthResponse{Status: "ok"})
	}
}

// readyHandler 执行全部就绪检查；任一失败即返回 503。
func readyHandler(checks []ReadinessCheck) gin.HandlerFunc {
	return func(c *gin.Context) {
		results := make(map[string]string, len(checks))
		ready := true

		for _, check := range checks {
			name := check.Name
			if name == "" {
				name = "unnamed"
			}
			if err := check.Check(c.Request.Context()); err != nil {
				results[name] = err.Error()
				ready = false
				continue
			}
			results[name] = "ok"
		}

		if !ready {
			c.JSON(http.StatusServiceUnavailable, healthResponse{Status: "unavailable", Checks: results})
			return
		}
		c.JSON(http.StatusOK, healthResponse{Status: "ok", Checks: results})
	}
}
