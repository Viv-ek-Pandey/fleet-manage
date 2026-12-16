package domain

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
)

const (
	DeviceTypeCamera = "camera"
	DeviceTypeSensor = "sensor"

	CameraDeviceType = DeviceTypeCamera
	SensorDeviceType = DeviceTypeSensor
	CameraType       = DeviceTypeCamera
	SensorType       = DeviceTypeSensor
)

type NightMode struct {
	Enabled bool   `json:"enabled"`
	Start   string `json:"start"`
	End     string `json:"end"`
}

type NightModeConfig = NightMode

type CameraConfig struct {
	CaptureIntervalS    int       `json:"capture_interval_s"`
	LightMode           string    `json:"light_mode"`
	UploadBandwidthKbps int       `json:"upload_bandwidth_kbps"`
	NightMode           NightMode `json:"night_mode"`
}

type SensorConfig struct {
	SamplingIntervalS     int     `json:"sampling_interval_s"`
	TemperatureThresholdC float64 `json:"temperature_threshold_c"`
	HumidityThresholdPct  float64 `json:"humidity_threshold_pct"`
}

type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func IsValidDeviceType(deviceType string) bool {
	return deviceType == DeviceTypeCamera || deviceType == DeviceTypeSensor
}

func ValidDeviceType(deviceType string) bool {
	return IsValidDeviceType(deviceType)
}

func DefaultConfig(deviceType string) json.RawMessage {
	switch deviceType {
	case DeviceTypeCamera:
		defaultConfig := CameraConfig{
			CaptureIntervalS:    30,
			LightMode:           "auto",
			UploadBandwidthKbps: 512,
			NightMode: NightMode{
				Enabled: true,
				Start:   "22:00",
				End:     "05:00",
			},
		}
		raw, _ := json.Marshal(defaultConfig)
		return raw
	case DeviceTypeSensor:
		defaultConfig := SensorConfig{
			SamplingIntervalS:     10,
			TemperatureThresholdC: 45.5,
			HumidityThresholdPct:  80,
		}
		raw, _ := json.Marshal(defaultConfig)
		return raw
	default:
		return nil
	}
}

func ParseAndValidate(deviceType string, raw json.RawMessage) (json.RawMessage, []FieldError) {
	if !IsValidDeviceType(deviceType) {
		return nil, []FieldError{{Field: "type", Message: "unknown device type"}}
	}

	var value interface{}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, []FieldError{{Field: "", Message: "must be valid JSON"}}
	}
	if _, ok := value.(map[string]interface{}); !ok {
		return nil, []FieldError{{Field: "", Message: "must be a JSON object"}}
	}

	switch deviceType {
	case DeviceTypeCamera:
		return parseCamera(raw)
	case DeviceTypeSensor:
		return parseSensor(raw)
	default:
		return nil, []FieldError{{Field: "type", Message: "unknown device type"}}
	}
}

func parseCamera(raw json.RawMessage) (json.RawMessage, []FieldError) {
	object, errors := decodeObject(raw)
	if object == nil {
		return nil, errors
	}

	var config CameraConfig
	known := map[string]bool{
		"capture_interval_s":    true,
		"light_mode":            true,
		"upload_bandwidth_kbps": true,
		"night_mode":            true,
	}
	appendUnknownErrors(&errors, object, known, DeviceTypeCamera, "")

	if value, exists := object["capture_interval_s"]; exists {
		parsed, err := parseInteger(value)
		if err != nil {
			errors = append(errors, FieldError{Field: "capture_interval_s", Message: err.Error()})
		} else if parsed < 5 || parsed > 3600 {
			errors = append(errors, FieldError{Field: "capture_interval_s", Message: "must be between 5 and 3600"})
		} else {
			config.CaptureIntervalS = parsed
		}
	} else {
		errors = append(errors, FieldError{Field: "capture_interval_s", Message: "is required"})
	}

	if value, exists := object["light_mode"]; exists {
		lightMode, ok := value.(string)
		if !ok {
			errors = append(errors, FieldError{Field: "light_mode", Message: "must be a string"})
		} else if lightMode != "on" && lightMode != "off" && lightMode != "auto" {
			errors = append(errors, FieldError{Field: "light_mode", Message: "must be one of on, off, auto"})
		} else {
			config.LightMode = lightMode
		}
	} else {
		errors = append(errors, FieldError{Field: "light_mode", Message: "is required"})
	}

	if value, exists := object["upload_bandwidth_kbps"]; exists {
		parsed, err := parseInteger(value)
		if err != nil {
			errors = append(errors, FieldError{Field: "upload_bandwidth_kbps", Message: err.Error()})
		} else if parsed < 1 || parsed > 100000 {
			errors = append(errors, FieldError{Field: "upload_bandwidth_kbps", Message: "must be between 1 and 100000"})
		} else {
			config.UploadBandwidthKbps = parsed
		}
	} else {
		errors = append(errors, FieldError{Field: "upload_bandwidth_kbps", Message: "is required"})
	}

	if value, exists := object["night_mode"]; exists {
		night, ok := value.(map[string]interface{})
		if !ok {
			errors = append(errors, FieldError{Field: "night_mode", Message: "must be an object"})
		} else {
			nightKnown := map[string]bool{"enabled": true, "start": true, "end": true}
			appendUnknownErrors(&errors, night, nightKnown, DeviceTypeCamera, "night_mode")

			if enabledValue, exists := night["enabled"]; exists {
				enabled, ok := enabledValue.(bool)
				if !ok {
					errors = append(errors, FieldError{Field: "night_mode.enabled", Message: "must be a boolean"})
				} else {
					config.NightMode.Enabled = enabled
				}
			} else {
				errors = append(errors, FieldError{Field: "night_mode.enabled", Message: "is required"})
			}

			start, startValid := validateTime(night, "start", &errors)
			end, endValid := validateTime(night, "end", &errors)
			config.NightMode.Start = start
			config.NightMode.End = end

			if enabled, ok := night["enabled"].(bool); ok && enabled && startValid && endValid && start == end {
				errors = append(errors, FieldError{Field: "night_mode", Message: "start must not equal end"})
			}
		}
	} else {
		errors = append(errors, FieldError{Field: "night_mode", Message: "is required"})
	}

	if len(errors) != 0 {
		return nil, sortErrors(errors)
	}

	canonical, err := json.Marshal(config)
	if err != nil {
		return nil, []FieldError{{Field: "", Message: "could not encode configuration"}}
	}
	return canonical, nil
}

func parseSensor(raw json.RawMessage) (json.RawMessage, []FieldError) {
	object, errors := decodeObject(raw)
	if object == nil {
		return nil, errors
	}

	var config SensorConfig
	known := map[string]bool{
		"sampling_interval_s":     true,
		"temperature_threshold_c": true,
		"humidity_threshold_pct":  true,
	}
	appendUnknownErrors(&errors, object, known, DeviceTypeSensor, "")

	if value, exists := object["sampling_interval_s"]; exists {
		parsed, err := parseInteger(value)
		if err != nil {
			errors = append(errors, FieldError{Field: "sampling_interval_s", Message: err.Error()})
		} else if parsed < 5 || parsed > 3600 {
			errors = append(errors, FieldError{Field: "sampling_interval_s", Message: "must be between 5 and 3600"})
		} else {
			config.SamplingIntervalS = parsed
		}
	} else {
		errors = append(errors, FieldError{Field: "sampling_interval_s", Message: "is required"})
	}

	if value, exists := object["temperature_threshold_c"]; exists {
		parsed, ok := parseNumber(value)
		if !ok {
			errors = append(errors, FieldError{Field: "temperature_threshold_c", Message: "must be a number"})
		} else if parsed < -40 || parsed > 125 {
			errors = append(errors, FieldError{Field: "temperature_threshold_c", Message: "must be between -40 and 125"})
		} else {
			config.TemperatureThresholdC = parsed
		}
	} else {
		errors = append(errors, FieldError{Field: "temperature_threshold_c", Message: "is required"})
	}

	if value, exists := object["humidity_threshold_pct"]; exists {
		parsed, ok := parseNumber(value)
		if !ok {
			errors = append(errors, FieldError{Field: "humidity_threshold_pct", Message: "must be a number"})
		} else if parsed < 0 || parsed > 100 {
			errors = append(errors, FieldError{Field: "humidity_threshold_pct", Message: "must be between 0 and 100"})
		} else {
			config.HumidityThresholdPct = parsed
		}
	} else {
		errors = append(errors, FieldError{Field: "humidity_threshold_pct", Message: "is required"})
	}

	if len(errors) != 0 {
		return nil, sortErrors(errors)
	}

	canonical, err := json.Marshal(config)
	if err != nil {
		return nil, []FieldError{{Field: "", Message: "could not encode configuration"}}
	}
	return canonical, nil
}

func decodeObject(raw json.RawMessage) (map[string]interface{}, []FieldError) {
	var value interface{}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, []FieldError{{Field: "", Message: "must be valid JSON"}}
	}
	object, ok := value.(map[string]interface{})
	if !ok {
		return nil, []FieldError{{Field: "", Message: "must be a JSON object"}}
	}
	return object, nil
}

func parseInteger(value interface{}) (int, error) {
	number, ok := value.(json.Number)
	if !ok {
		return 0, &integerTypeError{}
	}
	text := number.String()
	if !isIntegerLiteral(text) {
		return 0, &integerTypeError{}
	}
	parsed, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, &integerTypeError{}
	}
	return int(parsed), nil
}

type integerTypeError struct{}

func (*integerTypeError) Error() string {
	return "must be an integer"
}

func isIntegerLiteral(text string) bool {
	if text == "" {
		return false
	}
	if text[0] == '-' {
		text = text[1:]
	}
	if text == "" {
		return false
	}
	if len(text) > 1 && text[0] == '0' {
		return false
	}
	for _, char := range text {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func parseNumber(value interface{}) (float64, bool) {
	switch number := value.(type) {
	case json.Number:
		parsed, err := strconv.ParseFloat(number.String(), 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func validateTime(object map[string]interface{}, field string, errors *[]FieldError) (string, bool) {
	path := "night_mode." + field
	value, exists := object[field]
	if !exists {
		*errors = append(*errors, FieldError{Field: path, Message: "is required"})
		return "", false
	}
	text, ok := value.(string)
	if !ok {
		*errors = append(*errors, FieldError{Field: path, Message: "must be a string"})
		return "", false
	}
	if !strictHHMM(text) {
		*errors = append(*errors, FieldError{Field: path, Message: "must be HH:MM (24h)"})
		return "", false
	}
	return text, true
}

func strictHHMM(value string) bool {
	if len(value) != 5 || value[2] != ':' {
		return false
	}
	hourText := value[:2]
	minuteText := value[3:]
	hour, errHour := strconv.Atoi(hourText)
	minute, errMinute := strconv.Atoi(minuteText)
	if errHour != nil || errMinute != nil {
		return false
	}
	if hourText[0] < '0' || hourText[0] > '9' || hourText[1] < '0' || hourText[1] > '9' {
		return false
	}
	if minuteText[0] < '0' || minuteText[0] > '9' || minuteText[1] < '0' || minuteText[1] > '9' {
		return false
	}
	return hour >= 0 && hour <= 23 && minute >= 0 && minute <= 59
}

func appendUnknownErrors(errors *[]FieldError, object map[string]interface{}, known map[string]bool, deviceType, prefix string) {
	names := make([]string, 0)
	for name := range object {
		if !known[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		field := name
		if prefix != "" {
			field = prefix + "." + name
		}
		*errors = append(*errors, FieldError{
			Field:   field,
			Message: "unknown field for device type " + deviceType,
		})
	}
}

func sortErrors(errors []FieldError) []FieldError {
	rank := map[string]int{
		"capture_interval_s":      1,
		"light_mode":              2,
		"upload_bandwidth_kbps":   3,
		"night_mode":              4,
		"night_mode.enabled":      5,
		"night_mode.start":        6,
		"night_mode.end":          7,
		"sampling_interval_s":     1,
		"temperature_threshold_c": 2,
		"humidity_threshold_pct":  3,
	}

	sort.SliceStable(errors, func(i, j int) bool {
		left, leftKnown := rank[errors[i].Field]
		right, rightKnown := rank[errors[j].Field]
		if leftKnown && rightKnown {
			return left < right
		}
		if leftKnown {
			return true
		}
		if rightKnown {
			return false
		}
		return strings.Compare(errors[i].Field, errors[j].Field) < 0
	})
	return errors
}
