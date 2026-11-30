// Package httpserver 负责 HTTP 路由注册与健康检查。
package httpserver

import (
	"context"
	"log/slog"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/middleware"
)

// ReadinessCheck 描述一项就绪检查，例如数据库连通性。
// 后续接入数据库时，在装配层把 Ping 方法注册进来即可。
type ReadinessCheck struct {
	Name  string
	Check func(ctx context.Context) error
}

// Dependencies 是 HTTP 层需要的依赖，业务模块后续也通过这里注入。
type Dependencies struct {
	Logger          *slog.Logger
	CORSOrigins     []string
	ReadinessChecks []ReadinessCheck
}

// NewRouter 组装中间件、健康检查路由，并预留业务路由挂载点。
func NewRouter(deps Dependencies) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)

	router := gin.New()
	router.Use(
		middleware.RequestLogger(deps.Logger),
		middleware.Recovery(deps.Logger),
		middleware.CORS(deps.CORSOrigins),
	)

	router.GET("/healthz", healthHandler())
	router.GET("/readyz", readyHandler(deps.ReadinessChecks))

	// 业务接口挂载点：待数据库与接口契约确定后，在 /api/v1 下注册各业务模块。
	// 例：
	//   v1 := router.Group("/api/v1")
	//   drama.RegisterRoutes(v1, deps.DramaService)
	// 目前刻意不注册任何空壳业务路由。

	return router
}
