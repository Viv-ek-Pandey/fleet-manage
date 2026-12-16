package agent

import (
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type LookupEnv func(string) (string, bool)

type Config struct {
	APIURL       string
	DeviceID     string
	StateDir     string
	PollInterval time.Duration
	Wait         int
	BackoffBase  time.Duration
	BackoffMax   time.Duration
	HTTPTimeout  time.Duration
	LogLevel     slog.Level
}

func LoadConfig(lookup LookupEnv) (Config, error) {
	if lookup == nil {
		return Config{}, fmt.Errorf("environment lookup function is required")
	}

	apiURL, ok := lookup("FLEET_API_URL")
	if !ok || strings.TrimSpace(apiURL) == "" {
		return Config{}, fmt.Errorf("FLEET_API_URL is required")
	}
	if err := validateAPIURL(apiURL); err != nil {
		return Config{}, fmt.Errorf("FLEET_API_URL: %w", err)
	}

	deviceID, err := resolveDeviceID(lookup)
	if err != nil {
		return Config{}, err
	}

	config := Config{
		APIURL:       apiURL,
		DeviceID:     deviceID,
		StateDir:     envOrDefault(lookup, "FLEET_STATE_DIR", "/var/lib/agent"),
		PollInterval: 30 * time.Second,
		BackoffBase:  time.Second,
		BackoffMax:   60 * time.Second,
		HTTPTimeout:  10 * time.Second,
		LogLevel:     slog.LevelInfo,
	}
	if strings.TrimSpace(config.StateDir) == "" {
		return Config{}, fmt.Errorf("FLEET_STATE_DIR must not be empty")
	}
	if value, ok := lookup("FLEET_POLL_INTERVAL"); ok {
		config.PollInterval, err = parsePositiveDuration("FLEET_POLL_INTERVAL", value)
		if err != nil {
			return Config{}, err
		}
	}
	if value, ok := lookup("FLEET_WAIT"); ok {
		wait, parseErr := strconv.Atoi(strings.TrimSpace(value))
		if parseErr != nil || wait < 0 || wait > 30 {
			return Config{}, fmt.Errorf("FLEET_WAIT must be an integer from 0 to 30 seconds")
		}
		config.Wait = wait
	}
	if value, ok := lookup("FLEET_BACKOFF_BASE"); ok {
		config.BackoffBase, err = parsePositiveDuration("FLEET_BACKOFF_BASE", value)
		if err != nil {
			return Config{}, err
		}
	}
	if value, ok := lookup("FLEET_BACKOFF_MAX"); ok {
		config.BackoffMax, err = parsePositiveDuration("FLEET_BACKOFF_MAX", value)
		if err != nil {
			return Config{}, err
		}
	}
	if config.BackoffMax < config.BackoffBase {
		return Config{}, fmt.Errorf("FLEET_BACKOFF_MAX must be greater than or equal to FLEET_BACKOFF_BASE")
	}
	if value, ok := lookup("FLEET_HTTP_TIMEOUT"); ok {
		config.HTTPTimeout, err = parsePositiveDuration("FLEET_HTTP_TIMEOUT", value)
		if err != nil {
			return Config{}, err
		}
	}
	if value, ok := lookup("FLEET_LOG_LEVEL"); ok {
		config.LogLevel, err = ParseLogLevel(strings.ToLower(strings.TrimSpace(value)))
		if err != nil {
			return Config{}, fmt.Errorf("FLEET_LOG_LEVEL: %w", err)
		}
	}

	return config, nil
}

func ParseLogLevel(value string) (slog.Level, error) {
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

func envOrDefault(lookup LookupEnv, key, fallback string) string {
	if value, ok := lookup(key); ok {
		return value
	}
	return fallback
}

func parsePositiveDuration(name, value string) (time.Duration, error) {
	duration, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration: %q", name, value)
	}
	return duration, nil
}

func validateAPIURL(value string) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed == nil {
		return fmt.Errorf("must be a valid absolute http or https URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Hostname() == "" || parsed.Opaque != "" {
		return fmt.Errorf("must be a valid absolute http or https URL")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("must not contain credentials, a query, or a fragment")
	}
	path := strings.TrimRight(parsed.Path, "/")
	if path == "/api/v1" || strings.HasSuffix(path, "/api/v1") {
		return fmt.Errorf("must not end with /api/v1")
	}
	return nil
}

func resolveDeviceID(lookup LookupEnv) (string, error) {
	if deviceID, ok := lookup("FLEET_DEVICE_ID"); ok {
		if !validDeviceID(deviceID) {
			return "", fmt.Errorf("FLEET_DEVICE_ID must match ^[a-z0-9][a-z0-9-]{0,62}$")
		}
		return deviceID, nil
	}

	deviceIDs, ok := lookup("FLEET_DEVICE_IDS")
	if !ok {
		return "", fmt.Errorf("set FLEET_DEVICE_ID or FLEET_DEVICE_IDS")
	}
	podName, ok := lookup("FLEET_POD_NAME")
	if !ok || strings.TrimSpace(podName) == "" {
		return "", fmt.Errorf("FLEET_POD_NAME is required when using FLEET_DEVICE_IDS")
	}
	separator := strings.LastIndexByte(podName, '-')
	if separator < 0 || separator == len(podName)-1 {
		return "", fmt.Errorf("FLEET_POD_NAME %q must end with a numeric ordinal after the last hyphen", podName)
	}
	ordinalText := podName[separator+1:]
	for _, char := range ordinalText {
		if char < '0' || char > '9' {
			return "", fmt.Errorf("FLEET_POD_NAME %q must end with a numeric ordinal after the last hyphen", podName)
		}
	}
	ordinal, err := strconv.Atoi(ordinalText)
	if err != nil {
		return "", fmt.Errorf("FLEET_POD_NAME %q has an invalid numeric ordinal", podName)
	}

	ids := strings.Split(deviceIDs, ",")
	if ordinal >= len(ids) {
		return "", fmt.Errorf("pod ordinal %d from FLEET_POD_NAME %q is out of range for %d device IDs", ordinal, podName, len(ids))
	}
	deviceID := strings.TrimSpace(ids[ordinal])
	if !validDeviceID(deviceID) {
		return "", fmt.Errorf("device ID at ordinal %d must match ^[a-z0-9][a-z0-9-]{0,62}$", ordinal)
	}
	return deviceID, nil
}

func validDeviceID(deviceID string) bool {
	if len(deviceID) < 1 || len(deviceID) > 63 {
		return false
	}
	for index, char := range deviceID {
		if char >= 'a' && char <= 'z' || char >= '0' && char <= '9' {
			continue
		}
		if char == '-' && index > 0 {
			continue
		}
		return false
	}
	return true
}
