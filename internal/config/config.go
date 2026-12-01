// Package config 负责从环境变量加载并校验服务配置。
package config

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultEnv                   = "development"
	DefaultHTTPAddr              = ":8080"
	DefaultHTTPReadHeaderTimeout = 5 * time.Second
	DefaultHTTPReadTimeout       = 15 * time.Second
	DefaultHTTPWriteTimeout      = 30 * time.Second
	DefaultHTTPIdleTimeout       = 60 * time.Second
	DefaultHTTPShutdownTimeout   = 15 * time.Second
	DefaultHTTPMaxBodyBytes      = 1 << 20 // 1 MiB
	DefaultLogLevel              = slog.LevelInfo
	DefaultLogFormat             = "json"

	DefaultDBHost            = "127.0.0.1"
	DefaultDBPort            = 3307
	DefaultDBUser            = "dramahub"
	DefaultDBPassword        = "dramahub"
	DefaultDBName            = "dramahub"
	DefaultDBMaxOpenConns    = 25
	DefaultDBMaxIdleConns    = 10
	DefaultDBConnMaxLifetime = 30 * time.Minute
	DefaultDBConnMaxIdleTime = 5 * time.Minute

	DefaultPlaybackSigningSecret = "dramahub-dev-secret"
	DefaultPlaybackURLTTL        = 10 * time.Minute
	DefaultPublicBaseURL         = "http://127.0.0.1:8080"
	DefaultMediaDir              = "./media"

	// DefaultAuthJWTSecret 仅供本地开发；生产环境必须通过 AUTH_JWT_SECRET 覆盖。
	DefaultAuthJWTSecret = "dramahub-dev-jwt-secret-change-me-please"
	DefaultAuthJWTTTL    = 2 * time.Hour
)

// Config 汇总服务运行所需的全部配置。
type Config struct {
	Env      string
	HTTP     HTTPConfig
	Log      LogConfig
	DB       DBConfig
	Playback PlaybackConfig
	Auth     AuthConfig
}

// AuthConfig 描述账号登录用的 JWT 配置。
type AuthConfig struct {
	JWTSecret string
	JWTTTL    time.Duration
}

// PlaybackConfig 描述播放地址签名相关配置。
type PlaybackConfig struct {
	SigningSecret string
	URLTTL        time.Duration
	PublicBaseURL string
}

// HTTPConfig 描述 HTTP 服务层的配置。
type HTTPConfig struct {
	Addr               string
	ReadHeaderTimeout  time.Duration
	ReadTimeout        time.Duration
	WriteTimeout       time.Duration
	IdleTimeout        time.Duration
	ShutdownTimeout    time.Duration
	MaxBodyBytes       int64
	MediaDir           string
	CORSAllowedOrigins []string
}

// LogConfig 描述结构化日志的配置。
type LogConfig struct {
	Level  slog.Level
	Format string
}

// DBConfig 描述 MySQL 连接与连接池配置。
type DBConfig struct {
	Host            string
	Port            int
	User            string
	Password        string
	Name            string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

// Load 读取环境变量并应用默认值。
// 任一项取值非法时返回错误，避免服务带着错误配置启动。
func Load() (Config, error) {
	cfg := Config{
		Env: envString("APP_ENV", DefaultEnv),
		HTTP: HTTPConfig{
			Addr:               envString("HTTP_ADDR", DefaultHTTPAddr),
			ReadHeaderTimeout:  DefaultHTTPReadHeaderTimeout,
			ReadTimeout:        DefaultHTTPReadTimeout,
			WriteTimeout:       DefaultHTTPWriteTimeout,
			IdleTimeout:        DefaultHTTPIdleTimeout,
			ShutdownTimeout:    DefaultHTTPShutdownTimeout,
			MaxBodyBytes:       DefaultHTTPMaxBodyBytes,
			MediaDir:           envString("MEDIA_DIR", DefaultMediaDir),
			CORSAllowedOrigins: envStringList("HTTP_CORS_ALLOWED_ORIGINS"),
		},
		Log: LogConfig{
			Level:  DefaultLogLevel,
			Format: envString("LOG_FORMAT", DefaultLogFormat),
		},
		DB: DBConfig{
			Host:            envString("DB_HOST", DefaultDBHost),
			Port:            DefaultDBPort,
			User:            envString("DB_USER", DefaultDBUser),
			Password:        envString("DB_PASSWORD", DefaultDBPassword),
			Name:            envString("DB_NAME", DefaultDBName),
			MaxOpenConns:    DefaultDBMaxOpenConns,
			MaxIdleConns:    DefaultDBMaxIdleConns,
			ConnMaxLifetime: DefaultDBConnMaxLifetime,
			ConnMaxIdleTime: DefaultDBConnMaxIdleTime,
		},
		Playback: PlaybackConfig{
			SigningSecret: envString("PLAYBACK_SIGNING_SECRET", DefaultPlaybackSigningSecret),
			URLTTL:        DefaultPlaybackURLTTL,
			PublicBaseURL: strings.TrimRight(envString("PUBLIC_BASE_URL", DefaultPublicBaseURL), "/"),
		},
		Auth: AuthConfig{
			JWTSecret: envString("AUTH_JWT_SECRET", DefaultAuthJWTSecret),
		},
	}

	var err error
	if cfg.HTTP.ReadHeaderTimeout, err = envDuration("HTTP_READ_HEADER_TIMEOUT", DefaultHTTPReadHeaderTimeout); err != nil {
		return Config{}, err
	}
	if cfg.HTTP.ReadTimeout, err = envDuration("HTTP_READ_TIMEOUT", DefaultHTTPReadTimeout); err != nil {
		return Config{}, err
	}
	if cfg.HTTP.WriteTimeout, err = envDuration("HTTP_WRITE_TIMEOUT", DefaultHTTPWriteTimeout); err != nil {
		return Config{}, err
	}
	if cfg.HTTP.IdleTimeout, err = envDuration("HTTP_IDLE_TIMEOUT", DefaultHTTPIdleTimeout); err != nil {
		return Config{}, err
	}
	if cfg.HTTP.ShutdownTimeout, err = envDuration("HTTP_SHUTDOWN_TIMEOUT", DefaultHTTPShutdownTimeout); err != nil {
		return Config{}, err
	}
	maxBodyBytes, err := envInt("HTTP_MAX_BODY_BYTES", DefaultHTTPMaxBodyBytes)
	if err != nil {
		return Config{}, err
	}
	cfg.HTTP.MaxBodyBytes = int64(maxBodyBytes)
	if cfg.DB.Port, err = envInt("DB_PORT", DefaultDBPort); err != nil {
		return Config{}, err
	}
	if cfg.DB.MaxOpenConns, err = envInt("DB_MAX_OPEN_CONNS", DefaultDBMaxOpenConns); err != nil {
		return Config{}, err
	}
	if cfg.DB.MaxIdleConns, err = envInt("DB_MAX_IDLE_CONNS", DefaultDBMaxIdleConns); err != nil {
		return Config{}, err
	}
	if cfg.DB.ConnMaxLifetime, err = envDuration("DB_CONN_MAX_LIFETIME", DefaultDBConnMaxLifetime); err != nil {
		return Config{}, err
	}
	if cfg.DB.ConnMaxIdleTime, err = envDuration("DB_CONN_MAX_IDLE_TIME", DefaultDBConnMaxIdleTime); err != nil {
		return Config{}, err
	}
	if cfg.Playback.URLTTL, err = envDuration("PLAYBACK_URL_TTL", DefaultPlaybackURLTTL); err != nil {
		return Config{}, err
	}
	if cfg.Auth.JWTTTL, err = envDuration("AUTH_JWT_TTL", DefaultAuthJWTTTL); err != nil {
		return Config{}, err
	}
	if raw := strings.TrimSpace(os.Getenv("LOG_LEVEL")); raw != "" {
		if err := cfg.Log.Level.UnmarshalText([]byte(strings.ToLower(raw))); err != nil {
			return Config{}, fmt.Errorf("配置项 LOG_LEVEL 非法: %q（可选值 debug/info/warn/error）", raw)
		}
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) validate() error {
	if strings.TrimSpace(c.HTTP.Addr) == "" {
		return fmt.Errorf("配置项 HTTP_ADDR 不能为空")
	}
	switch c.Log.Format {
	case "json", "text":
	default:
		return fmt.Errorf("配置项 LOG_FORMAT 非法: %q（可选值 json/text）", c.Log.Format)
	}
	if c.HTTP.MaxBodyBytes < 1 {
		return fmt.Errorf("配置项 HTTP_MAX_BODY_BYTES 非法: %d（需大于 0）", c.HTTP.MaxBodyBytes)
	}
	if len(c.Playback.SigningSecret) < 16 {
		return fmt.Errorf("配置项 PLAYBACK_SIGNING_SECRET 非法: 长度需不少于 16 个字符")
	}
	if len(c.Auth.JWTSecret) < 32 {
		return fmt.Errorf("配置项 AUTH_JWT_SECRET 非法: 长度需不少于 32 个字符")
	}
	if strings.TrimSpace(c.HTTP.MediaDir) == "" {
		return fmt.Errorf("配置项 MEDIA_DIR 不能为空")
	}
	base, err := url.Parse(c.Playback.PublicBaseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return fmt.Errorf("配置项 PUBLIC_BASE_URL 非法: %q（需为 http/https 绝对地址，如 http://127.0.0.1:8080）", c.Playback.PublicBaseURL)
	}

	if strings.TrimSpace(c.DB.Host) == "" {
		return fmt.Errorf("配置项 DB_HOST 不能为空")
	}
	if c.DB.Port < 1 || c.DB.Port > 65535 {
		return fmt.Errorf("配置项 DB_PORT 非法: %d（需在 1-65535 之间）", c.DB.Port)
	}
	if strings.TrimSpace(c.DB.User) == "" {
		return fmt.Errorf("配置项 DB_USER 不能为空")
	}
	if strings.TrimSpace(c.DB.Name) == "" {
		return fmt.Errorf("配置项 DB_NAME 不能为空")
	}
	if c.DB.MaxOpenConns < 1 {
		return fmt.Errorf("配置项 DB_MAX_OPEN_CONNS 非法: %d（需大于 0）", c.DB.MaxOpenConns)
	}
	if c.DB.MaxIdleConns < 0 || c.DB.MaxIdleConns > c.DB.MaxOpenConns {
		return fmt.Errorf("配置项 DB_MAX_IDLE_CONNS 非法: %d（需在 0-%d 之间）", c.DB.MaxIdleConns, c.DB.MaxOpenConns)
	}
	return nil
}

func envString(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envStringList(key string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("配置项 %s 非法: %q（需为正的时间长度，如 5s、1m）", key, raw)
	}
	return d, nil
}

func envInt(key string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("配置项 %s 非法: %q（需为整数）", key, raw)
	}
	return n, nil
}
