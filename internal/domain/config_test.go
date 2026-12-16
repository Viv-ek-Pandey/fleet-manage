package domain

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestCameraValidation(t *testing.T) {
	tests := []struct {
		name       string
		raw        string
		wantErrors []FieldError
	}{
		{name: "valid example", raw: `{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":true,"start":"22:00","end":"05:00"}}`},
		{name: "capture minimum", raw: `{"capture_interval_s":5,"light_mode":"on","upload_bandwidth_kbps":1,"night_mode":{"enabled":false,"start":"00:00","end":"23:59"}}`},
		{name: "capture maximum", raw: `{"capture_interval_s":3600,"light_mode":"off","upload_bandwidth_kbps":100000,"night_mode":{"enabled":false,"start":"23:59","end":"00:00"}}`},
		{name: "capture below", raw: `{"capture_interval_s":4,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"22:00","end":"05:00"}}`, wantErrors: []FieldError{{Field: "capture_interval_s", Message: "must be between 5 and 3600"}}},
		{name: "capture above", raw: `{"capture_interval_s":3601,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"22:00","end":"05:00"}}`, wantErrors: []FieldError{{Field: "capture_interval_s", Message: "must be between 5 and 3600"}}},
		{name: "capture fractional", raw: `{"capture_interval_s":30.0,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"22:00","end":"05:00"}}`, wantErrors: []FieldError{{Field: "capture_interval_s", Message: "must be an integer"}}},
		{name: "capture exponent", raw: `{"capture_interval_s":3e1,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"22:00","end":"05:00"}}`, wantErrors: []FieldError{{Field: "capture_interval_s", Message: "must be an integer"}}},
		{name: "capture fractional value", raw: `{"capture_interval_s":30.5,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"22:00","end":"05:00"}}`, wantErrors: []FieldError{{Field: "capture_interval_s", Message: "must be an integer"}}},
		{name: "capture wrong type", raw: `{"capture_interval_s":"30","light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"22:00","end":"05:00"}}`, wantErrors: []FieldError{{Field: "capture_interval_s", Message: "must be an integer"}}},
		{name: "bandwidth below", raw: `{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":0,"night_mode":{"enabled":false,"start":"22:00","end":"05:00"}}`, wantErrors: []FieldError{{Field: "upload_bandwidth_kbps", Message: "must be between 1 and 100000"}}},
		{name: "bandwidth above", raw: `{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":100001,"night_mode":{"enabled":false,"start":"22:00","end":"05:00"}}`, wantErrors: []FieldError{{Field: "upload_bandwidth_kbps", Message: "must be between 1 and 100000"}}},
		{name: "bandwidth wrong type", raw: `{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512.5,"night_mode":{"enabled":false,"start":"22:00","end":"05:00"}}`, wantErrors: []FieldError{{Field: "upload_bandwidth_kbps", Message: "must be an integer"}}},
		{name: "invalid light mode", raw: `{"capture_interval_s":30,"light_mode":"dim","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"22:00","end":"05:00"}}`, wantErrors: []FieldError{{Field: "light_mode", Message: "must be one of on, off, auto"}}},
		{name: "light wrong type", raw: `{"capture_interval_s":30,"light_mode":true,"upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"22:00","end":"05:00"}}`, wantErrors: []FieldError{{Field: "light_mode", Message: "must be a string"}}},
		{name: "night enabled wrong type", raw: `{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":"yes","start":"22:00","end":"05:00"}}`, wantErrors: []FieldError{{Field: "night_mode.enabled", Message: "must be a boolean"}}},
		{name: "strict HHMM hour", raw: `{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"24:00","end":"05:00"}}`, wantErrors: []FieldError{{Field: "night_mode.start", Message: "must be HH:MM (24h)"}}},
		{name: "strict HHMM minute", raw: `{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"22:60","end":"05:00"}}`, wantErrors: []FieldError{{Field: "night_mode.start", Message: "must be HH:MM (24h)"}}},
		{name: "strict HHMM padding", raw: `{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"2:00","end":"05:00"}}`, wantErrors: []FieldError{{Field: "night_mode.start", Message: "must be HH:MM (24h)"}}},
		{name: "time wrong type", raw: `{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":2200,"end":"05:00"}}`, wantErrors: []FieldError{{Field: "night_mode.start", Message: "must be a string"}}},
		{name: "equal window", raw: `{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":true,"start":"05:00","end":"05:00"}}`, wantErrors: []FieldError{{Field: "night_mode", Message: "start must not equal end"}}},
		{name: "disabled equal window", raw: `{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"05:00","end":"05:00"}}`},
		{name: "missing and unknown fields", raw: `{"capture_interval_s":30,"extra":1,"night_mode":{"enabled":false,"start":"22:00","unknown":"x"}}`, wantErrors: []FieldError{
			{Field: "light_mode", Message: "is required"},
			{Field: "upload_bandwidth_kbps", Message: "is required"},
			{Field: "night_mode.end", Message: "is required"},
			{Field: "extra", Message: "unknown field for device type camera"},
			{Field: "night_mode.unknown", Message: "unknown field for device type camera"},
		}},
		{name: "night mode wrong type", raw: `{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":"yes"}`, wantErrors: []FieldError{{Field: "night_mode", Message: "must be an object"}}},
		{name: "all required", raw: `{}`, wantErrors: []FieldError{
			{Field: "capture_interval_s", Message: "is required"},
			{Field: "light_mode", Message: "is required"},
			{Field: "upload_bandwidth_kbps", Message: "is required"},
			{Field: "night_mode", Message: "is required"},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			canonical, errors := ParseAndValidate(DeviceTypeCamera, json.RawMessage(tt.raw))
			if !reflect.DeepEqual(errors, tt.wantErrors) {
				t.Fatalf("errors mismatch:\n got  %#v\n want %#v", errors, tt.wantErrors)
			}
			if len(tt.wantErrors) == 0 && len(canonical) == 0 {
				t.Fatal("expected canonical output")
			}
		})
	}
}

func TestSensorValidation(t *testing.T) {
	tests := []struct {
		name       string
		raw        string
		wantErrors []FieldError
	}{
		{name: "valid example", raw: `{"sampling_interval_s":10,"temperature_threshold_c":45.5,"humidity_threshold_pct":80}`},
		{name: "sampling minimum", raw: `{"sampling_interval_s":5,"temperature_threshold_c":-40,"humidity_threshold_pct":0}`},
		{name: "sampling maximum", raw: `{"sampling_interval_s":3600,"temperature_threshold_c":125,"humidity_threshold_pct":100}`},
		{name: "sampling below", raw: `{"sampling_interval_s":4,"temperature_threshold_c":45.5,"humidity_threshold_pct":80}`, wantErrors: []FieldError{{Field: "sampling_interval_s", Message: "must be between 5 and 3600"}}},
		{name: "sampling above", raw: `{"sampling_interval_s":3601,"temperature_threshold_c":45.5,"humidity_threshold_pct":80}`, wantErrors: []FieldError{{Field: "sampling_interval_s", Message: "must be between 5 and 3600"}}},
		{name: "sampling fractional", raw: `{"sampling_interval_s":10.0,"temperature_threshold_c":45.5,"humidity_threshold_pct":80}`, wantErrors: []FieldError{{Field: "sampling_interval_s", Message: "must be an integer"}}},
		{name: "sampling exponent", raw: `{"sampling_interval_s":1e1,"temperature_threshold_c":45.5,"humidity_threshold_pct":80}`, wantErrors: []FieldError{{Field: "sampling_interval_s", Message: "must be an integer"}}},
		{name: "sampling wrong type", raw: `{"sampling_interval_s":"10","temperature_threshold_c":45.5,"humidity_threshold_pct":80}`, wantErrors: []FieldError{{Field: "sampling_interval_s", Message: "must be an integer"}}},
		{name: "temperature below", raw: `{"sampling_interval_s":10,"temperature_threshold_c":-40.1,"humidity_threshold_pct":80}`, wantErrors: []FieldError{{Field: "temperature_threshold_c", Message: "must be between -40 and 125"}}},
		{name: "temperature above", raw: `{"sampling_interval_s":10,"temperature_threshold_c":125.1,"humidity_threshold_pct":80}`, wantErrors: []FieldError{{Field: "temperature_threshold_c", Message: "must be between -40 and 125"}}},
		{name: "temperature wrong type", raw: `{"sampling_interval_s":10,"temperature_threshold_c":"45.5","humidity_threshold_pct":80}`, wantErrors: []FieldError{{Field: "temperature_threshold_c", Message: "must be a number"}}},
		{name: "humidity below", raw: `{"sampling_interval_s":10,"temperature_threshold_c":45.5,"humidity_threshold_pct":-0.1}`, wantErrors: []FieldError{{Field: "humidity_threshold_pct", Message: "must be between 0 and 100"}}},
		{name: "humidity above", raw: `{"sampling_interval_s":10,"temperature_threshold_c":45.5,"humidity_threshold_pct":100.1}`, wantErrors: []FieldError{{Field: "humidity_threshold_pct", Message: "must be between 0 and 100"}}},
		{name: "humidity wrong type", raw: `{"sampling_interval_s":10,"temperature_threshold_c":45.5,"humidity_threshold_pct":true}`, wantErrors: []FieldError{{Field: "humidity_threshold_pct", Message: "must be a number"}}},
		{name: "missing unknown", raw: `{"sampling_interval_s":10,"extra":"x"}`, wantErrors: []FieldError{
			{Field: "temperature_threshold_c", Message: "is required"},
			{Field: "humidity_threshold_pct", Message: "is required"},
			{Field: "extra", Message: "unknown field for device type sensor"},
		}},
		{name: "all required", raw: `{}`, wantErrors: []FieldError{
			{Field: "sampling_interval_s", Message: "is required"},
			{Field: "temperature_threshold_c", Message: "is required"},
			{Field: "humidity_threshold_pct", Message: "is required"},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			canonical, errors := ParseAndValidate(DeviceTypeSensor, json.RawMessage(tt.raw))
			if !reflect.DeepEqual(errors, tt.wantErrors) {
				t.Fatalf("errors mismatch:\n got  %#v\n want %#v", errors, tt.wantErrors)
			}
			if len(tt.wantErrors) == 0 && len(canonical) == 0 {
				t.Fatal("expected canonical output")
			}
		})
	}
}

func TestCanonicalOutputStable(t *testing.T) {
	first := json.RawMessage(`{"night_mode":{"end":"05:00","enabled":true,"start":"22:00"},"upload_bandwidth_kbps":512,"light_mode":"auto","capture_interval_s":30}`)
	second := json.RawMessage(`{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":true,"start":"22:00","end":"05:00"}}`)

	firstCanonical, firstErrors := ParseAndValidate(DeviceTypeCamera, first)
	secondCanonical, secondErrors := ParseAndValidate(DeviceTypeCamera, second)
	if len(firstErrors) != 0 || len(secondErrors) != 0 {
		t.Fatalf("unexpected errors: %#v %#v", firstErrors, secondErrors)
	}
	if !reflect.DeepEqual(firstCanonical, secondCanonical) {
		t.Fatalf("canonical mismatch:\n got  %s\n want %s", firstCanonical, secondCanonical)
	}
}

func TestDefaultsPassValidation(t *testing.T) {
	for _, deviceType := range []string{DeviceTypeCamera, DeviceTypeSensor} {
		t.Run(deviceType, func(t *testing.T) {
			defaultConfig := DefaultConfig(deviceType)
			canonical, errors := ParseAndValidate(deviceType, defaultConfig)
			if len(errors) != 0 {
				t.Fatalf("default failed validation: %#v", errors)
			}
			if len(canonical) == 0 {
				t.Fatal("default produced no canonical config")
			}
		})
	}
}

func TestUnknownDeviceType(t *testing.T) {
	canonical, errors := ParseAndValidate("drone", json.RawMessage(`{}`))
	if canonical != nil {
		t.Fatalf("expected nil canonical output, got %s", canonical)
	}
	want := []FieldError{{Field: "type", Message: "unknown device type"}}
	if !reflect.DeepEqual(errors, want) {
		t.Fatalf("errors mismatch: got %#v want %#v", errors, want)
	}
	if DefaultConfig("drone") != nil {
		t.Fatal("unknown type should have no default")
	}
	if IsValidDeviceType("drone") || ValidDeviceType("drone") {
		t.Fatal("unknown type reported valid")
	}
	if !IsValidDeviceType(DeviceTypeCamera) || !IsValidDeviceType(DeviceTypeSensor) {
		t.Fatal("known types reported invalid")
	}
}

func TestWrongDocumentType(t *testing.T) {
	camera := json.RawMessage(`{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"22:00","end":"05:00"}}`)
	if _, errors := ParseAndValidate(DeviceTypeSensor, camera); len(errors) == 0 {
		t.Fatal("camera document accepted as sensor")
	}

	sensor := json.RawMessage(`{"sampling_interval_s":10,"temperature_threshold_c":45.5,"humidity_threshold_pct":80}`)
	if _, errors := ParseAndValidate(DeviceTypeCamera, sensor); len(errors) == 0 {
		t.Fatal("sensor document accepted as camera")
	}
}

func TestMalformedAndNonObjectDocuments(t *testing.T) {
	for _, raw := range []string{`{`, `[]`, `null`, `"camera"`} {
		if _, errors := ParseAndValidate(DeviceTypeCamera, json.RawMessage(raw)); len(errors) == 0 {
			t.Fatalf("expected errors for %s", raw)
		}
	}
}
