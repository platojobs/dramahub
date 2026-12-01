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
	if cfg.HTTP.ReadTimeout != config.DefaultHTTPReadTimeout {
		t.Errorf("HTTP.ReadTimeout = %v, want %v", cfg.HTTP.ReadTimeout, config.DefaultHTTPReadTimeout)
	}
	if cfg.HTTP.WriteTimeout != config.DefaultHTTPWriteTimeout {
		t.Errorf("HTTP.WriteTimeout = %v, want %v", cfg.HTTP.WriteTimeout, config.DefaultHTTPWriteTimeout)
	}
	if cfg.HTTP.IdleTimeout != config.DefaultHTTPIdleTimeout {
		t.Errorf("HTTP.IdleTimeout = %v, want %v", cfg.HTTP.IdleTimeout, config.DefaultHTTPIdleTimeout)
	}
	if cfg.HTTP.MaxBodyBytes != config.DefaultHTTPMaxBodyBytes {
		t.Errorf("HTTP.MaxBodyBytes = %d, want %d", cfg.HTTP.MaxBodyBytes, config.DefaultHTTPMaxBodyBytes)
	}
	if cfg.HTTP.MediaDir != config.DefaultMediaDir {
		t.Errorf("HTTP.MediaDir = %q, want %q", cfg.HTTP.MediaDir, config.DefaultMediaDir)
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
	if cfg.DB.Host != config.DefaultDBHost {
		t.Errorf("DB.Host = %q, want %q", cfg.DB.Host, config.DefaultDBHost)
	}
	if cfg.DB.Port != config.DefaultDBPort {
		t.Errorf("DB.Port = %d, want %d", cfg.DB.Port, config.DefaultDBPort)
	}
	if cfg.DB.User != config.DefaultDBUser {
		t.Errorf("DB.User = %q, want %q", cfg.DB.User, config.DefaultDBUser)
	}
	if cfg.DB.Name != config.DefaultDBName {
		t.Errorf("DB.Name = %q, want %q", cfg.DB.Name, config.DefaultDBName)
	}
	if cfg.DB.MaxOpenConns != config.DefaultDBMaxOpenConns {
		t.Errorf("DB.MaxOpenConns = %d, want %d", cfg.DB.MaxOpenConns, config.DefaultDBMaxOpenConns)
	}
	if cfg.DB.MaxIdleConns != config.DefaultDBMaxIdleConns {
		t.Errorf("DB.MaxIdleConns = %d, want %d", cfg.DB.MaxIdleConns, config.DefaultDBMaxIdleConns)
	}
	if cfg.DB.ConnMaxLifetime != config.DefaultDBConnMaxLifetime {
		t.Errorf("DB.ConnMaxLifetime = %v, want %v", cfg.DB.ConnMaxLifetime, config.DefaultDBConnMaxLifetime)
	}
	if cfg.DB.ConnMaxIdleTime != config.DefaultDBConnMaxIdleTime {
		t.Errorf("DB.ConnMaxIdleTime = %v, want %v", cfg.DB.ConnMaxIdleTime, config.DefaultDBConnMaxIdleTime)
	}
	if cfg.Playback.SigningSecret != config.DefaultPlaybackSigningSecret {
		t.Errorf("Playback.SigningSecret = %q, want %q", cfg.Playback.SigningSecret, config.DefaultPlaybackSigningSecret)
	}
	if cfg.Playback.URLTTL != config.DefaultPlaybackURLTTL {
		t.Errorf("Playback.URLTTL = %v, want %v", cfg.Playback.URLTTL, config.DefaultPlaybackURLTTL)
	}
	if cfg.Playback.PublicBaseURL != config.DefaultPublicBaseURL {
		t.Errorf("Playback.PublicBaseURL = %q, want %q", cfg.Playback.PublicBaseURL, config.DefaultPublicBaseURL)
	}
	if cfg.Auth.JWTSecret != config.DefaultAuthJWTSecret {
		t.Errorf("Auth.JWTSecret = %q, want %q", cfg.Auth.JWTSecret, config.DefaultAuthJWTSecret)
	}
	if cfg.Auth.JWTTTL != config.DefaultAuthJWTTTL {
		t.Errorf("Auth.JWTTTL = %v, want %v", cfg.Auth.JWTTTL, config.DefaultAuthJWTTTL)
	}
}

func TestLoadOverrides(t *testing.T) {
	clearEnv(t)
	t.Setenv("APP_ENV", "production")
	t.Setenv("HTTP_ADDR", "127.0.0.1:9000")
	t.Setenv("HTTP_READ_HEADER_TIMEOUT", "2s")
	t.Setenv("HTTP_READ_TIMEOUT", "10s")
	t.Setenv("HTTP_WRITE_TIMEOUT", "20s")
	t.Setenv("HTTP_IDLE_TIMEOUT", "40s")
	t.Setenv("HTTP_SHUTDOWN_TIMEOUT", "30s")
	t.Setenv("HTTP_MAX_BODY_BYTES", "2048")
	t.Setenv("HTTP_CORS_ALLOWED_ORIGINS", "https://web.example.com, https://admin.example.com,")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("LOG_FORMAT", "text")
	t.Setenv("DB_HOST", "db.internal")
	t.Setenv("DB_PORT", "3308")
	t.Setenv("DB_USER", "app")
	t.Setenv("DB_PASSWORD", "secret")
	t.Setenv("DB_NAME", "drama")
	t.Setenv("DB_MAX_OPEN_CONNS", "40")
	t.Setenv("DB_MAX_IDLE_CONNS", "20")
	t.Setenv("DB_CONN_MAX_LIFETIME", "10m")
	t.Setenv("DB_CONN_MAX_IDLE_TIME", "2m")
	t.Setenv("PLAYBACK_SIGNING_SECRET", "another-secret-123456")
	t.Setenv("PLAYBACK_URL_TTL", "2m")
	t.Setenv("PUBLIC_BASE_URL", "https://cdn.dramahub.example/")
	t.Setenv("MEDIA_DIR", "./tmp-media")
	t.Setenv("AUTH_JWT_SECRET", "0123456789abcdef0123456789abcdef")
	t.Setenv("AUTH_JWT_TTL", "30m")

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
	if cfg.HTTP.ReadTimeout != 10*time.Second {
		t.Errorf("HTTP.ReadTimeout = %v, want 10s", cfg.HTTP.ReadTimeout)
	}
	if cfg.HTTP.WriteTimeout != 20*time.Second {
		t.Errorf("HTTP.WriteTimeout = %v, want 20s", cfg.HTTP.WriteTimeout)
	}
	if cfg.HTTP.IdleTimeout != 40*time.Second {
		t.Errorf("HTTP.IdleTimeout = %v, want 40s", cfg.HTTP.IdleTimeout)
	}
	if cfg.HTTP.MaxBodyBytes != 2048 {
		t.Errorf("HTTP.MaxBodyBytes = %d, want 2048", cfg.HTTP.MaxBodyBytes)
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
	if cfg.DB.Host != "db.internal" || cfg.DB.Port != 3308 {
		t.Errorf("DB addr = %s:%d, want db.internal:3308", cfg.DB.Host, cfg.DB.Port)
	}
	if cfg.DB.User != "app" || cfg.DB.Password != "secret" || cfg.DB.Name != "drama" {
		t.Errorf("DB credentials = %q/%q/%q, want app/secret/drama", cfg.DB.User, cfg.DB.Password, cfg.DB.Name)
	}
	if cfg.DB.MaxOpenConns != 40 || cfg.DB.MaxIdleConns != 20 {
		t.Errorf("DB pool = %d/%d, want 40/20", cfg.DB.MaxOpenConns, cfg.DB.MaxIdleConns)
	}
	if cfg.DB.ConnMaxLifetime != 10*time.Minute {
		t.Errorf("DB.ConnMaxLifetime = %v, want 10m", cfg.DB.ConnMaxLifetime)
	}
	if cfg.DB.ConnMaxIdleTime != 2*time.Minute {
		t.Errorf("DB.ConnMaxIdleTime = %v, want 2m", cfg.DB.ConnMaxIdleTime)
	}
	if cfg.Playback.SigningSecret != "another-secret-123456" {
		t.Errorf("Playback.SigningSecret = %q, want another-secret-123456", cfg.Playback.SigningSecret)
	}
	if cfg.Playback.URLTTL != 2*time.Minute {
		t.Errorf("Playback.URLTTL = %v, want 2m", cfg.Playback.URLTTL)
	}
	if cfg.Playback.PublicBaseURL != "https://cdn.dramahub.example" {
		t.Errorf("Playback.PublicBaseURL = %q, want https://cdn.dramahub.example", cfg.Playback.PublicBaseURL)
	}
	if cfg.HTTP.MediaDir != "./tmp-media" {
		t.Errorf("HTTP.MediaDir = %q, want ./tmp-media", cfg.HTTP.MediaDir)
	}
	if cfg.Auth.JWTSecret != "0123456789abcdef0123456789abcdef" {
		t.Errorf("Auth.JWTSecret = %q, want 0123456789abcdef0123456789abcdef", cfg.Auth.JWTSecret)
	}
	if cfg.Auth.JWTTTL != 30*time.Minute {
		t.Errorf("Auth.JWTTTL = %v, want 30m", cfg.Auth.JWTTTL)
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
		{name: "invalid read timeout", key: "HTTP_READ_TIMEOUT", value: "0s", wantErr: "HTTP_READ_TIMEOUT"},
		{name: "invalid write timeout", key: "HTTP_WRITE_TIMEOUT", value: "later", wantErr: "HTTP_WRITE_TIMEOUT"},
		{name: "invalid idle timeout", key: "HTTP_IDLE_TIMEOUT", value: "-5s", wantErr: "HTTP_IDLE_TIMEOUT"},
		{name: "non-positive max body bytes", key: "HTTP_MAX_BODY_BYTES", value: "0", wantErr: "HTTP_MAX_BODY_BYTES"},
		{name: "invalid max body bytes", key: "HTTP_MAX_BODY_BYTES", value: "1mb", wantErr: "HTTP_MAX_BODY_BYTES"},
		{name: "invalid log level", key: "LOG_LEVEL", value: "verbose", wantErr: "LOG_LEVEL"},
		{name: "invalid log format", key: "LOG_FORMAT", value: "xml", wantErr: "LOG_FORMAT"},
		{name: "invalid db port", key: "DB_PORT", value: "70000", wantErr: "DB_PORT"},
		{name: "invalid db port syntax", key: "DB_PORT", value: "mysql", wantErr: "DB_PORT"},
		{name: "invalid db max open conns", key: "DB_MAX_OPEN_CONNS", value: "0", wantErr: "DB_MAX_OPEN_CONNS"},
		{name: "invalid db max idle conns", key: "DB_MAX_IDLE_CONNS", value: "30", wantErr: "DB_MAX_IDLE_CONNS"},
		{name: "invalid db conn max lifetime", key: "DB_CONN_MAX_LIFETIME", value: "forever", wantErr: "DB_CONN_MAX_LIFETIME"},
		{name: "too short playback secret", key: "PLAYBACK_SIGNING_SECRET", value: "short", wantErr: "PLAYBACK_SIGNING_SECRET"},
		{name: "non-positive playback ttl", key: "PLAYBACK_URL_TTL", value: "0s", wantErr: "PLAYBACK_URL_TTL"},
		{name: "invalid public base url", key: "PUBLIC_BASE_URL", value: "not-a-url", wantErr: "PUBLIC_BASE_URL"},
		{name: "unsupported public base scheme", key: "PUBLIC_BASE_URL", value: "ftp://example.com", wantErr: "PUBLIC_BASE_URL"},
		{name: "too short auth secret", key: "AUTH_JWT_SECRET", value: "short-secret", wantErr: "AUTH_JWT_SECRET"},
		{name: "non-positive auth ttl", key: "AUTH_JWT_TTL", value: "0s", wantErr: "AUTH_JWT_TTL"},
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
		"HTTP_READ_TIMEOUT",
		"HTTP_WRITE_TIMEOUT",
		"HTTP_IDLE_TIMEOUT",
		"HTTP_SHUTDOWN_TIMEOUT",
		"HTTP_MAX_BODY_BYTES",
		"HTTP_CORS_ALLOWED_ORIGINS",
		"LOG_LEVEL",
		"LOG_FORMAT",
		"DB_HOST",
		"DB_PORT",
		"DB_USER",
		"DB_PASSWORD",
		"DB_NAME",
		"DB_MAX_OPEN_CONNS",
		"DB_MAX_IDLE_CONNS",
		"DB_CONN_MAX_LIFETIME",
		"DB_CONN_MAX_IDLE_TIME",
		"PLAYBACK_SIGNING_SECRET",
		"PLAYBACK_URL_TTL",
		"PUBLIC_BASE_URL",
		"MEDIA_DIR",
		"AUTH_JWT_SECRET",
		"AUTH_JWT_TTL",
	} {
		t.Setenv(key, "")
	}
}
