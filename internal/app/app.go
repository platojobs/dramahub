// Package app 负责依赖装配与服务生命周期管理。
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/platojobs/dramahub/internal/config"
	"github.com/platojobs/dramahub/internal/httpserver"
)

const (
	readTimeout  = 15 * time.Second
	writeTimeout = 30 * time.Second
	idleTimeout  = 60 * time.Second
)

// App 持有进程内需要被托管的资源。
type App struct {
	server          *http.Server
	logger          *slog.Logger
	shutdownTimeout time.Duration
}

// New 完成依赖装配。后续接入数据库、缓存、业务服务时在这里创建并注入。
func New(cfg config.Config, logger *slog.Logger) *App {
	// TODO(数据库): 待选型确定后在此建立连接池，并把 Ping 注册为就绪检查：
	//   checks = append(checks, httpserver.ReadinessCheck{Name: "database", Check: db.PingContext})
	var checks []httpserver.ReadinessCheck

	router := httpserver.NewRouter(httpserver.Dependencies{
		Logger:          logger,
		CORSOrigins:     cfg.HTTP.CORSAllowedOrigins,
		ReadinessChecks: checks,
	})

	return &App{
		server: &http.Server{
			Addr:              cfg.HTTP.Addr,
			Handler:           router,
			ReadHeaderTimeout: cfg.HTTP.ReadHeaderTimeout,
			ReadTimeout:       readTimeout,
			WriteTimeout:      writeTimeout,
			IdleTimeout:       idleTimeout,
		},
		logger:          logger,
		shutdownTimeout: cfg.HTTP.ShutdownTimeout,
	}
}

// Run 启动 HTTP 服务，并在 ctx 取消后优雅关停。
func (a *App) Run(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		a.logger.Info("http server listening", slog.String("addr", a.server.Addr))
		if err := a.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
	}

	a.logger.Info("shutdown signal received", slog.Duration("timeout", a.shutdownTimeout))
	shutdownCtx, cancel := context.WithTimeout(context.Background(), a.shutdownTimeout)
	defer cancel()

	if err := a.server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	a.logger.Info("http server stopped")
	return nil
}
