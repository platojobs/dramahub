// Package app 负责依赖装配与服务生命周期管理。
package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/platojobs/dramahub/internal/auth"
	"github.com/platojobs/dramahub/internal/config"
	"github.com/platojobs/dramahub/internal/database"
	"github.com/platojobs/dramahub/internal/httpserver"
	"github.com/platojobs/dramahub/internal/playback"
	"github.com/platojobs/dramahub/internal/repository"
)

const (
	dbPingTimeout = 2 * time.Second
)

// App 持有进程内需要被托管的资源。
type App struct {
	server          *http.Server
	db              *sql.DB
	logger          *slog.Logger
	shutdownTimeout time.Duration
}

// New 完成依赖装配：数据库连接池、仓储、HTTP 路由与就绪检查。
func New(cfg config.Config, logger *slog.Logger) (*App, error) {
	db, err := database.Open(cfg.DB, false)
	if err != nil {
		return nil, err
	}

	checks := []httpserver.ReadinessCheck{{
		Name: "database",
		Check: func(ctx context.Context) error {
			pingCtx, cancel := context.WithTimeout(ctx, dbPingTimeout)
			defer cancel()
			return db.PingContext(pingCtx)
		},
	}}

	mediaDir, err := filepath.Abs(cfg.HTTP.MediaDir)
	if err != nil {
		return nil, fmt.Errorf("resolve media dir: %w", err)
	}
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		return nil, fmt.Errorf("create media dir %s: %w", mediaDir, err)
	}
	logger.Info("static media directory", slog.String("dir", mediaDir), slog.String("url_prefix", "/media"))

	tokens := auth.NewTokenizer(cfg.Auth.JWTSecret, cfg.Auth.JWTTTL)
	accountsRepo := repository.NewAccountsRepository(db)

	router := httpserver.NewRouter(httpserver.Dependencies{
		Logger:           logger,
		CORSOrigins:      cfg.HTTP.CORSAllowedOrigins,
		ReadinessChecks:  checks,
		SeriesRepository: repository.NewSeriesRepository(db),
		ProgressRepo:     repository.NewProgressRepository(db),
		FavoriteRepo:     repository.NewFavoriteRepository(db),
		CommentRepo:      repository.NewCommentRepository(db),
		LikeRepo:         repository.NewLikeRepository(db),
		WalletRepo:       repository.NewWalletRepository(db),
		AccountRepo:      accountsRepo,
		AuthHandler:      auth.NewHandler(accountsRepo, tokens, logger),
		AuthTokens:       tokens,
		PlaybackSigner:   playback.NewSigner(cfg.Playback.SigningSecret, cfg.Playback.URLTTL),
		PublicBaseURL:    cfg.Playback.PublicBaseURL,
		MediaDir:         mediaDir,
		MaxBodyBytes:     cfg.HTTP.MaxBodyBytes,
	})

	return &App{
		server: &http.Server{
			Addr:              cfg.HTTP.Addr,
			Handler:           router,
			ReadHeaderTimeout: cfg.HTTP.ReadHeaderTimeout,
			ReadTimeout:       cfg.HTTP.ReadTimeout,
			WriteTimeout:      cfg.HTTP.WriteTimeout,
			IdleTimeout:       cfg.HTTP.IdleTimeout,
		},
		db:              db,
		logger:          logger,
		shutdownTimeout: cfg.HTTP.ShutdownTimeout,
	}, nil
}

// Run 启动 HTTP 服务，并在 ctx 取消后优雅关停。
func (a *App) Run(ctx context.Context) error {
	defer func() {
		if err := a.db.Close(); err != nil {
			a.logger.Warn("close database failed", slog.Any("error", err))
		}
	}()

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
