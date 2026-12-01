// Package httpserver 负责 HTTP 路由注册与健康检查。
package httpserver

import (
	"context"
	"log/slog"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/auth"
	"github.com/platojobs/dramahub/internal/comments"
	"github.com/platojobs/dramahub/internal/favorites"
	"github.com/platojobs/dramahub/internal/likes"
	"github.com/platojobs/dramahub/internal/middleware"
	"github.com/platojobs/dramahub/internal/playback"
	"github.com/platojobs/dramahub/internal/progress"
	"github.com/platojobs/dramahub/internal/repository"
	"github.com/platojobs/dramahub/internal/series"
	"github.com/platojobs/dramahub/internal/wallet"
)

// ReadinessCheck 描述一项就绪检查，例如数据库连通性。
// 后续接入数据库时，在装配层把 Ping 方法注册进来即可。
type ReadinessCheck struct {
	Name  string
	Check func(ctx context.Context) error
}

// Dependencies 是 HTTP 层需要的依赖，业务模块后续也通过这里注入。
type Dependencies struct {
	Logger           *slog.Logger
	CORSOrigins      []string
	ReadinessChecks  []ReadinessCheck
	SeriesRepository *repository.SeriesRepository
	ProgressRepo     *repository.ProgressRepository
	FavoriteRepo     *repository.FavoriteRepository
	CommentRepo      *repository.CommentRepository
	LikeRepo         *repository.LikeRepository
	WalletRepo       *repository.WalletRepository
	AccountRepo      *repository.AccountsRepository
	AuthHandler      *auth.Handler
	AuthTokens       *auth.Tokenizer
	PlaybackSigner   *playback.Signer
	PublicBaseURL    string
	MediaDir         string
	MaxBodyBytes     int64
}

// NewRouter 组装中间件、健康检查路由，并预留业务路由挂载点。
func NewRouter(deps Dependencies) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)

	router := gin.New()
	router.Use(
		middleware.RequestID(),
		middleware.RequestLogger(deps.Logger),
		middleware.Recovery(deps.Logger),
		middleware.CORS(deps.CORSOrigins),
		middleware.BodyLimit(deps.MaxBodyBytes),
	)

	router.GET("/healthz", healthHandler())
	router.GET("/readyz", readyHandler(deps.ReadinessChecks))

	mediaDir := deps.MediaDir
	if mediaDir == "" {
		mediaDir = "media"
	}
	router.Static("/media", mediaDir)

	baseURL := deps.PublicBaseURL
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8080"
	}

	api := router.Group("/api/v1")
	seriesHandler := series.NewHandler(deps.SeriesRepository, deps.Logger)
	api.GET("/series", seriesHandler.List)
	api.GET("/series/:id", seriesHandler.Get)
	api.GET("/categories", seriesHandler.Categories)

	authRequired := auth.Required(deps.AuthTokens, deps.AccountRepo)
	authOptional := auth.Optional(deps.AuthTokens, deps.AccountRepo)
	api.POST("/auth/register", deps.AuthHandler.Register)
	api.POST("/auth/login", deps.AuthHandler.Login)
	api.POST("/auth/bind", authRequired, deps.AuthHandler.Bind)
	api.GET("/me", authRequired, deps.AuthHandler.Me)

	playbackHandler := playback.NewHandler(deps.SeriesRepository, deps.PlaybackSigner, baseURL, mediaDir, deps.Logger)
	api.GET("/episodes/:id/play", playbackHandler.Issue)
	api.GET("/episodes/:id/play/verify", playbackHandler.Verify)
	api.GET("/episodes/:id/media", playbackHandler.Media)
	api.HEAD("/episodes/:id/media", playbackHandler.Media)

	progressHandler := progress.NewHandler(deps.ProgressRepo, deps.SeriesRepository, deps.Logger)
	api.PUT("/progress", progressHandler.Put)
	api.GET("/progress", authOptional, progressHandler.Get)

	favoritesHandler := favorites.NewHandler(deps.FavoriteRepo, deps.SeriesRepository, deps.Logger)
	api.POST("/favorites", favoritesHandler.Add)
	api.DELETE("/favorites/:series_id", favoritesHandler.Delete)
	api.GET("/favorites", authOptional, favoritesHandler.List)

	commentsHandler := comments.NewHandler(deps.CommentRepo, deps.SeriesRepository, deps.SeriesRepository, deps.Logger)
	api.GET("/series/:id/comments", commentsHandler.List)
	api.POST("/series/:id/comments", commentsHandler.Create)
	api.DELETE("/comments/:id", commentsHandler.Delete)

	likesHandler := likes.NewHandler(deps.LikeRepo, deps.SeriesRepository, deps.SeriesRepository, deps.Logger)
	api.PUT("/likes", likesHandler.Add)
	api.DELETE("/likes", likesHandler.Delete)
	api.GET("/likes/counts", likesHandler.Counts)

	walletHandler := wallet.NewHandler(deps.WalletRepo, deps.Logger)
	api.POST("/checkin", walletHandler.CheckIn)
	api.GET("/wallet", authOptional, walletHandler.Wallet)

	return router
}
