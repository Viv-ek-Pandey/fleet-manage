package platform

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr        string
	DBPath          string
	LogLevel        string
	ShutdownTimeout time.Duration
	MaxWait         time.Duration
}

func LoadConfig() (Config, error) {
	return loadConfig(os.LookupEnv)
}

func loadConfig(lookup func(string) (string, bool)) (Config, error) {
	cfg := Config{
		HTTPAddr:        envOrDefault(lookup, "FLEET_HTTP_ADDR", ":8080"),
		DBPath:          envOrDefault(lookup, "FLEET_DB_PATH", "/data/fleet.db"),
		LogLevel:        strings.ToLower(strings.TrimSpace(envOrDefault(lookup, "FLEET_LOG_LEVEL", "info"))),
		ShutdownTimeout: 20 * time.Second,
		MaxWait:         30 * time.Second,
	}

	if strings.TrimSpace(cfg.HTTPAddr) == "" {
		return Config{}, fmt.Errorf("FLEET_HTTP_ADDR must not be empty")
	}
	if strings.TrimSpace(cfg.DBPath) == "" {
		return Config{}, fmt.Errorf("FLEET_DB_PATH must not be empty")
	}
	if _, err := parseLogLevel(cfg.LogLevel); err != nil {
		return Config{}, fmt.Errorf("FLEET_LOG_LEVEL: %w", err)
	}
	if value, ok := lookup("FLEET_SHUTDOWN_TIMEOUT"); ok {
		duration, err := time.ParseDuration(strings.TrimSpace(value))
		if err != nil || duration <= 0 {
			return Config{}, fmt.Errorf("FLEET_SHUTDOWN_TIMEOUT must be a positive duration: %q", value)
		}
		cfg.ShutdownTimeout = duration
	}
	if value, ok := lookup("FLEET_MAX_WAIT"); ok {
		duration, err := time.ParseDuration(strings.TrimSpace(value))
		if err != nil || duration <= 0 {
			return Config{}, fmt.Errorf("FLEET_MAX_WAIT must be a positive duration: %q", value)
		}
		cfg.MaxWait = duration
	}

	return cfg, nil
}

func envOrDefault(lookup func(string) (string, bool), key, fallback string) string {
	if value, ok := lookup(key); ok {
		return value
	}
	return fallback
}

func parseLogLevel(value string) (slog.Level, error) {
	switch value {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("must be one of debug, info, warn, error (got %q)", value)
	}
}
