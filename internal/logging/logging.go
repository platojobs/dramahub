// Package logging 构造服务统一使用的结构化日志器。
package logging

import (
	"log/slog"
	"os"

	"github.com/platojobs/dramahub/internal/config"
)

// New 根据配置创建 slog.Logger，输出到 stdout。
func New(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.Log.Level}

	var handler slog.Handler
	if cfg.Log.Format == "text" {
		handler = slog.NewTextHandler(os.Stdout, opts)
	} else {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	}

	return slog.New(handler).With(
		slog.String("service", "dramahub"),
		slog.String("env", cfg.Env),
	)
}
