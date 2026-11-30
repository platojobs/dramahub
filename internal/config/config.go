// Package config 负责从环境变量加载并校验服务配置。
package config

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"
)

const (
	DefaultEnv                   = "development"
	DefaultHTTPAddr              = ":8080"
	DefaultHTTPReadHeaderTimeout = 5 * time.Second
	DefaultHTTPShutdownTimeout   = 15 * time.Second
	DefaultLogLevel              = slog.LevelInfo
	DefaultLogFormat             = "json"
)

// Config 汇总服务运行所需的全部配置。
type Config struct {
	Env  string
	HTTP HTTPConfig
	Log  LogConfig
}

// HTTPConfig 描述 HTTP 服务层的配置。
type HTTPConfig struct {
	Addr               string
	ReadHeaderTimeout  time.Duration
	ShutdownTimeout    time.Duration
	CORSAllowedOrigins []string
}

// LogConfig 描述结构化日志的配置。
type LogConfig struct {
	Level  slog.Level
	Format string
}

// Load 读取环境变量并应用默认值。
// 任一项取值非法时返回错误，避免服务带着错误配置启动。
func Load() (Config, error) {
	cfg := Config{
		Env: envString("APP_ENV", DefaultEnv),
		HTTP: HTTPConfig{
			Addr:               envString("HTTP_ADDR", DefaultHTTPAddr),
			ReadHeaderTimeout:  DefaultHTTPReadHeaderTimeout,
			ShutdownTimeout:    DefaultHTTPShutdownTimeout,
			CORSAllowedOrigins: envStringList("HTTP_CORS_ALLOWED_ORIGINS"),
		},
		Log: LogConfig{
			Level:  DefaultLogLevel,
			Format: envString("LOG_FORMAT", DefaultLogFormat),
		},
	}

	var err error
	if cfg.HTTP.ReadHeaderTimeout, err = envDuration("HTTP_READ_HEADER_TIMEOUT", DefaultHTTPReadHeaderTimeout); err != nil {
		return Config{}, err
	}
	if cfg.HTTP.ShutdownTimeout, err = envDuration("HTTP_SHUTDOWN_TIMEOUT", DefaultHTTPShutdownTimeout); err != nil {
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
		return nil
	default:
		return fmt.Errorf("配置项 LOG_FORMAT 非法: %q（可选值 json/text）", c.Log.Format)
	}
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
