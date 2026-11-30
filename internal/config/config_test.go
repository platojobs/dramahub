package config_test

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/platojobs/dramahub/internal/config"
)

func TestLoadDefaults(t *testing.T) {
	clearEnv(t)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}

	if cfg.Env != config.DefaultEnv {
		t.Errorf("Env = %q, want %q", cfg.Env, config.DefaultEnv)
	}
	if cfg.HTTP.Addr != config.DefaultHTTPAddr {
		t.Errorf("HTTP.Addr = %q, want %q", cfg.HTTP.Addr, config.DefaultHTTPAddr)
	}
	if cfg.HTTP.ReadHeaderTimeout != config.DefaultHTTPReadHeaderTimeout {
		t.Errorf("HTTP.ReadHeaderTimeout = %v, want %v", cfg.HTTP.ReadHeaderTimeout, config.DefaultHTTPReadHeaderTimeout)
	}
	if cfg.HTTP.ShutdownTimeout != config.DefaultHTTPShutdownTimeout {
		t.Errorf("HTTP.ShutdownTimeout = %v, want %v", cfg.HTTP.ShutdownTimeout, config.DefaultHTTPShutdownTimeout)
	}
	if len(cfg.HTTP.CORSAllowedOrigins) != 0 {
		t.Errorf("HTTP.CORSAllowedOrigins = %v, want empty", cfg.HTTP.CORSAllowedOrigins)
	}
	if cfg.Log.Level != config.DefaultLogLevel {
		t.Errorf("Log.Level = %v, want %v", cfg.Log.Level, config.DefaultLogLevel)
	}
	if cfg.Log.Format != config.DefaultLogFormat {
		t.Errorf("Log.Format = %q, want %q", cfg.Log.Format, config.DefaultLogFormat)
	}
}

func TestLoadOverrides(t *testing.T) {
	clearEnv(t)
	t.Setenv("APP_ENV", "production")
	t.Setenv("HTTP_ADDR", "127.0.0.1:9000")
	t.Setenv("HTTP_READ_HEADER_TIMEOUT", "2s")
	t.Setenv("HTTP_SHUTDOWN_TIMEOUT", "30s")
	t.Setenv("HTTP_CORS_ALLOWED_ORIGINS", "https://web.example.com, https://admin.example.com,")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("LOG_FORMAT", "text")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}

	if cfg.Env != "production" {
		t.Errorf("Env = %q, want %q", cfg.Env, "production")
	}
	if cfg.HTTP.Addr != "127.0.0.1:9000" {
		t.Errorf("HTTP.Addr = %q, want %q", cfg.HTTP.Addr, "127.0.0.1:9000")
	}
	if cfg.HTTP.ReadHeaderTimeout != 2*time.Second {
		t.Errorf("HTTP.ReadHeaderTimeout = %v, want 2s", cfg.HTTP.ReadHeaderTimeout)
	}
	if cfg.HTTP.ShutdownTimeout != 30*time.Second {
		t.Errorf("HTTP.ShutdownTimeout = %v, want 30s", cfg.HTTP.ShutdownTimeout)
	}

	wantOrigins := []string{"https://web.example.com", "https://admin.example.com"}
	if len(cfg.HTTP.CORSAllowedOrigins) != len(wantOrigins) {
		t.Fatalf("HTTP.CORSAllowedOrigins = %v, want %v", cfg.HTTP.CORSAllowedOrigins, wantOrigins)
	}
	for i, want := range wantOrigins {
		if cfg.HTTP.CORSAllowedOrigins[i] != want {
			t.Errorf("HTTP.CORSAllowedOrigins[%d] = %q, want %q", i, cfg.HTTP.CORSAllowedOrigins[i], want)
		}
	}

	if cfg.Log.Level != slog.LevelDebug {
		t.Errorf("Log.Level = %v, want %v", cfg.Log.Level, slog.LevelDebug)
	}
	if cfg.Log.Format != "text" {
		t.Errorf("Log.Format = %q, want %q", cfg.Log.Format, "text")
	}
}

func TestLoadInvalidValues(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		value   string
		wantErr string
	}{
		{name: "invalid duration syntax", key: "HTTP_READ_HEADER_TIMEOUT", value: "soon", wantErr: "HTTP_READ_HEADER_TIMEOUT"},
		{name: "non-positive duration", key: "HTTP_SHUTDOWN_TIMEOUT", value: "-1s", wantErr: "HTTP_SHUTDOWN_TIMEOUT"},
		{name: "invalid log level", key: "LOG_LEVEL", value: "verbose", wantErr: "LOG_LEVEL"},
		{name: "invalid log format", key: "LOG_FORMAT", value: "xml", wantErr: "LOG_FORMAT"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv(tt.key, tt.value)

			_, err := config.Load()
			if err == nil {
				t.Fatalf("Load() returned nil error, want error containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Load() error = %q, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

// clearEnv 清空配置项，保证每个用例都从默认值出发。
func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"APP_ENV",
		"HTTP_ADDR",
		"HTTP_READ_HEADER_TIMEOUT",
		"HTTP_SHUTDOWN_TIMEOUT",
		"HTTP_CORS_ALLOWED_ORIGINS",
		"LOG_LEVEL",
		"LOG_FORMAT",
	} {
		t.Setenv(key, "")
	}
}
