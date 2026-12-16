package platform

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestLoadConfigDefaults(t *testing.T) {
	config, err := loadConfig(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	if config.HTTPAddr != ":8080" || config.DBPath != "/data/fleet.db" || config.LogLevel != "info" {
		t.Fatalf("unexpected defaults: %+v", config)
	}
	if config.ShutdownTimeout != 20*time.Second || config.MaxWait != 30*time.Second {
		t.Fatalf("unexpected duration defaults: %+v", config)
	}
}

func TestLoadConfigOverrides(t *testing.T) {
	values := map[string]string{
		"FLEET_HTTP_ADDR":        "127.0.0.1:9000",
		"FLEET_DB_PATH":          "var/fleet.sqlite",
		"FLEET_LOG_LEVEL":        "DEBUG",
		"FLEET_SHUTDOWN_TIMEOUT": "7s",
		"FLEET_MAX_WAIT":         "45s",
	}
	config, err := loadConfig(func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	})
	if err != nil {
		t.Fatal(err)
	}
	if config.HTTPAddr != "127.0.0.1:9000" || config.DBPath != "var/fleet.sqlite" || config.LogLevel != "debug" {
		t.Fatalf("unexpected overrides: %+v", config)
	}
	if config.ShutdownTimeout != 7*time.Second || config.MaxWait != 45*time.Second {
		t.Fatalf("unexpected duration overrides: %+v", config)
	}
}

func TestLoadConfigRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{name: "empty database path", key: "FLEET_DB_PATH", value: "  "},
		{name: "empty listen address", key: "FLEET_HTTP_ADDR", value: ""},
		{name: "unknown log level", key: "FLEET_LOG_LEVEL", value: "trace"},
		{name: "bad shutdown duration", key: "FLEET_SHUTDOWN_TIMEOUT", value: "soon"},
		{name: "non-positive shutdown duration", key: "FLEET_SHUTDOWN_TIMEOUT", value: "0s"},
		{name: "bad max wait", key: "FLEET_MAX_WAIT", value: "30"},
		{name: "non-positive max wait", key: "FLEET_MAX_WAIT", value: "-1s"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := loadConfig(func(key string) (string, bool) {
				if key == test.key {
					return test.value, true
				}
				return "", false
			})
			if err == nil || !strings.Contains(err.Error(), test.key) {
				t.Fatalf("expected clear error mentioning %s, got %v", test.key, err)
			}
		})
	}
}

func TestJSONLoggerHonorsLevel(t *testing.T) {
	var output bytes.Buffer
	logger, err := NewJSONLogger("warn", &output)
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("hidden")
	logger.Warn("visible")

	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatalf("logger output is not JSON: %v", err)
	}
	if record["msg"] != "visible" || record["level"] != "WARN" {
		t.Fatalf("unexpected log record: %v", record)
	}
	if strings.Contains(output.String(), "hidden") {
		t.Fatalf("info record was not filtered: %s", output.String())
	}
}
