package agent

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestLoadConfig(t *testing.T) {
	tests := []struct {
		name    string
		values  map[string]string
		wantID  string
		wantErr string
	}{
		{
			name:   "defaults with explicit device",
			values: map[string]string{"FLEET_API_URL": "https://fleet.example", "FLEET_DEVICE_ID": "cam-01"},
			wantID: "cam-01",
		},
		{
			name: "derive ID from final numeric pod ordinal",
			values: map[string]string{
				"FLEET_API_URL":    "http://fleet.example/",
				"FLEET_DEVICE_IDS": "cam-01, sensor-01,cam-03",
				"FLEET_POD_NAME":   "agent-set-1-2",
			},
			wantID: "cam-03",
		},
		{
			name: "explicit ID takes precedence",
			values: map[string]string{
				"FLEET_API_URL":    "http://fleet.example",
				"FLEET_DEVICE_ID":  "sensor-01",
				"FLEET_DEVICE_IDS": "invalid",
			},
			wantID: "sensor-01",
		},
		{name: "missing API URL", values: map[string]string{"FLEET_DEVICE_ID": "cam-01"}, wantErr: "FLEET_API_URL"},
		{name: "no device selection", values: map[string]string{"FLEET_API_URL": "http://fleet.example"}, wantErr: "FLEET_DEVICE_ID or FLEET_DEVICE_IDS"},
		{
			name:    "missing pod name",
			values:  map[string]string{"FLEET_API_URL": "http://fleet.example", "FLEET_DEVICE_IDS": "cam-01"},
			wantErr: "FLEET_POD_NAME",
		},
		{
			name:    "pod without numeric ordinal",
			values:  map[string]string{"FLEET_API_URL": "http://fleet.example", "FLEET_DEVICE_IDS": "cam-01", "FLEET_POD_NAME": "agent"},
			wantErr: "numeric ordinal",
		},
		{
			name:    "non-numeric ordinal",
			values:  map[string]string{"FLEET_API_URL": "http://fleet.example", "FLEET_DEVICE_IDS": "cam-01", "FLEET_POD_NAME": "agent-x"},
			wantErr: "numeric ordinal",
		},
		{
			name:    "ordinal out of range",
			values:  map[string]string{"FLEET_API_URL": "http://fleet.example", "FLEET_DEVICE_IDS": "cam-01", "FLEET_POD_NAME": "agent-1"},
			wantErr: "out of range",
		},
		{
			name:    "bad explicit ID",
			values:  map[string]string{"FLEET_API_URL": "http://fleet.example", "FLEET_DEVICE_ID": "Cam_01"},
			wantErr: "FLEET_DEVICE_ID",
		},
		{
			name:    "bad selected ID",
			values:  map[string]string{"FLEET_API_URL": "http://fleet.example", "FLEET_DEVICE_IDS": "cam_01", "FLEET_POD_NAME": "agent-0"},
			wantErr: "device ID at ordinal",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config, err := LoadConfig(mapLookup(test.values))
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("expected error containing %q, got %v", test.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if config.DeviceID != test.wantID {
				t.Fatalf("DeviceID = %q, want %q", config.DeviceID, test.wantID)
			}
			if config.StateDir != "/var/lib/agent" || config.PollInterval != 30*time.Second ||
				config.Wait != 0 || config.BackoffBase != time.Second || config.BackoffMax != 60*time.Second ||
				config.HTTPTimeout != 10*time.Second || config.LogLevel != slog.LevelInfo {
				t.Fatalf("unexpected defaults: %+v", config)
			}
		})
	}
}

func TestLoadConfigOverridesAndRejects(t *testing.T) {
	values := map[string]string{
		"FLEET_API_URL":       "https://fleet.example/prefix",
		"FLEET_DEVICE_ID":     "cam-01",
		"FLEET_STATE_DIR":     "/tmp/state",
		"FLEET_POLL_INTERVAL": "45s",
		"FLEET_WAIT":          "30",
		"FLEET_BACKOFF_BASE":  "2s",
		"FLEET_BACKOFF_MAX":   "90s",
		"FLEET_HTTP_TIMEOUT":  "12s",
		"FLEET_LOG_LEVEL":     "WARN",
		"FLEET_DEVICE_TYPE":   "sensor",
	}
	config, err := LoadConfig(mapLookup(values))
	if err != nil {
		t.Fatal(err)
	}
	if config.StateDir != "/tmp/state" || config.PollInterval != 45*time.Second || config.Wait != 30 ||
		config.BackoffBase != 2*time.Second || config.BackoffMax != 90*time.Second ||
		config.HTTPTimeout != 12*time.Second || config.LogLevel != slog.LevelWarn {
		t.Fatalf("unexpected overrides: %+v", config)
	}

	invalid := []struct {
		name, key, value, message string
	}{
		{"empty API URL", "FLEET_API_URL", "", "FLEET_API_URL"},
		{"malformed URL", "FLEET_API_URL", "://bad", "FLEET_API_URL"},
		{"unsupported scheme", "FLEET_API_URL", "ftp://fleet.example", "http or https"},
		{"no host", "FLEET_API_URL", "http:/fleet", "http or https"},
		{"versioned URL", "FLEET_API_URL", "https://fleet.example/api/v1", "/api/v1"},
		{"versioned URL with slash", "FLEET_API_URL", "https://fleet.example/api/v1/", "/api/v1"},
		{"blank state dir", "FLEET_STATE_DIR", " ", "FLEET_STATE_DIR"},
		{"bad poll duration", "FLEET_POLL_INTERVAL", "soon", "FLEET_POLL_INTERVAL"},
		{"zero poll duration", "FLEET_POLL_INTERVAL", "0s", "FLEET_POLL_INTERVAL"},
		{"wait not integer", "FLEET_WAIT", "1.5", "FLEET_WAIT"},
		{"wait below range", "FLEET_WAIT", "-1", "FLEET_WAIT"},
		{"wait above range", "FLEET_WAIT", "31", "FLEET_WAIT"},
		{"bad backoff base", "FLEET_BACKOFF_BASE", "bad", "FLEET_BACKOFF_BASE"},
		{"zero backoff max", "FLEET_BACKOFF_MAX", "0s", "FLEET_BACKOFF_MAX"},
		{"backoff max below base", "FLEET_BACKOFF_MAX", "500ms", "FLEET_BACKOFF_MAX"},
		{"bad HTTP timeout", "FLEET_HTTP_TIMEOUT", "bad", "FLEET_HTTP_TIMEOUT"},
		{"bad log level", "FLEET_LOG_LEVEL", "trace", "FLEET_LOG_LEVEL"},
	}
	for _, test := range invalid {
		t.Run(test.name, func(t *testing.T) {
			input := map[string]string{"FLEET_API_URL": "http://fleet.example", "FLEET_DEVICE_ID": "cam-01"}
			input[test.key] = test.value
			_, err := LoadConfig(mapLookup(input))
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("expected error containing %q, got %v", test.message, err)
			}
		})
	}
}

func mapLookup(values map[string]string) LookupEnv {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}
