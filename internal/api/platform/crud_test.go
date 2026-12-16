package platform

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Viv-ek-Pandey/fleet-config-service/internal/domain"
)

type fixedClock struct {
	now time.Time
}

func (c fixedClock) Now() time.Time {
	return c.now
}

type fakeRepository struct {
	createSiteCalls    int
	createDeviceCalls  int
	createDeviceResult *DeviceWithConfig
	activeDevice       *Device
	activeCalls        int
	updateCalls        int
	updateResult       *VersionUpdate
}

func (f *fakeRepository) CreateSite(context.Context, *Site) (*Site, error) {
	f.createSiteCalls++
	return nil, nil
}

func (f *fakeRepository) GetSite(context.Context, string) (*Site, error) {
	return nil, ErrNotFound
}

func (f *fakeRepository) ListSites(context.Context) ([]Site, error) {
	return []Site{}, nil
}

func (f *fakeRepository) UpdateSite(context.Context, string, string, string, string, string) (*Site, error) {
	return nil, ErrNotFound
}

func (f *fakeRepository) DeleteSite(context.Context, string) error {
	return ErrNotFound
}

func (f *fakeRepository) CreateDevice(context.Context, *Device, *Version) (*DeviceWithConfig, error) {
	f.createDeviceCalls++
	return f.createDeviceResult, nil
}

func (f *fakeRepository) GetDevice(context.Context, string) (*DeviceWithConfig, error) {
	return nil, ErrNotFound
}

func (f *fakeRepository) ListDevices(context.Context, string) ([]Device, error) {
	return []Device{}, nil
}

func (f *fakeRepository) UpdateDevice(context.Context, string, string, string, string) (*Device, error) {
	return nil, ErrNotFound
}

func (f *fakeRepository) DeleteDevice(context.Context, string, string, string) error {
	return ErrNotFound
}

func (f *fakeRepository) GetActiveDevice(context.Context, string) (*Device, error) {
	f.activeCalls++
	if f.activeDevice != nil {
		return f.activeDevice, nil
	}
	return nil, ErrNotFound
}

func (f *fakeRepository) GetCurrentVersion(context.Context, string) (*Version, error) {
	return nil, ErrNotFound
}

func (f *fakeRepository) GetVersion(context.Context, string, int) (*Version, error) {
	return nil, ErrNotFound
}

func (f *fakeRepository) ListVersions(context.Context, string, int, int) (*HistoryPage, error) {
	return &HistoryPage{Items: []Version{}}, nil
}

func (f *fakeRepository) UpdateVersion(context.Context, string, int, json.RawMessage, string, string, string, *int) (*VersionUpdate, error) {
	f.updateCalls++
	return f.updateResult, nil
}

func TestServiceValidationBeforeRepository(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository, fixedClock{now: time.Date(2026, 12, 16, 9, 30, 0, 0, time.UTC)})

	_, err := service.CreateSite(context.Background(), "alice", "Bad ID", "", "Not/AZone")
	var validation *ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("CreateSite error = %v, want validation", err)
	}
	if repository.createSiteCalls != 0 {
		t.Fatal("repository was called for invalid site")
	}

	cameraToSensor := json.RawMessage(`{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"22:00","end":"05:00"}}`)
	_, err = service.CreateDevice(context.Background(), "alice", "site-1", "sensor-1", "Sensor", "sensor", cameraToSensor)
	if !errors.As(err, &validation) {
		t.Fatalf("CreateDevice error = %v, want validation", err)
	}
	if repository.createDeviceCalls != 0 {
		t.Fatal("repository was called for invalid config")
	}
	hasConfigPrefix := false
	for _, fieldError := range validation.Errors {
		if strings.HasPrefix(fieldError.Field, "config.") {
			hasConfigPrefix = true
		}
	}
	if !hasConfigPrefix {
		t.Fatalf("config errors = %#v, want config.* fields", validation.Errors)
	}
}

func TestCRUDHTTPAndSQLiteIntegration(t *testing.T) {
	db := testDatabase(t)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	handler := NewHandlerWithClock(db, logger, fixedClock{now: time.Date(2026, 12, 16, 9, 30, 0, 0, time.UTC)})

	post := func(path, author, body string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		if author != "" {
			request.Header.Set("X-User", author)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}

	site := post("/api/v1/sites", "alice", `{"id":"offshore-1","name":"Offshore Platform","timezone":"Europe/Oslo"}`)
	if site.Code != http.StatusCreated {
		t.Fatalf("create site status = %d: %s", site.Code, site.Body.String())
	}
	if got := site.Header().Get("Location"); got != "/api/v1/sites/offshore-1" {
		t.Fatalf("site Location = %q", got)
	}

	camera := post("/api/v1/sites/offshore-1/devices", "alice", `{"id":"cam-01","name":"Bow camera","type":"camera"}`)
	if camera.Code != http.StatusCreated {
		t.Fatalf("create camera status = %d: %s", camera.Code, camera.Body.String())
	}
	sensor := post("/api/v1/sites/offshore-1/devices", "alice", `{"id":"sensor-01","name":"Hull sensor","type":"sensor"}`)
	if sensor.Code != http.StatusCreated {
		t.Fatalf("create sensor status = %d: %s", sensor.Code, sensor.Body.String())
	}

	cameraToSensor := post("/api/v1/sites/offshore-1/devices", "alice", `{"id":"bad-sensor","name":"Bad sensor","type":"sensor","config":{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"22:00","end":"05:00"}}}`)
	if cameraToSensor.Code != http.StatusUnprocessableEntity {
		t.Fatalf("camera config to sensor status = %d: %s", cameraToSensor.Code, cameraToSensor.Body.String())
	}
	var validationProblem Problem
	if err := json.Unmarshal(cameraToSensor.Body.Bytes(), &validationProblem); err != nil {
		t.Fatal(err)
	}
	if validationProblem.Code != "validation_failed" {
		t.Fatalf("validation code = %q", validationProblem.Code)
	}
	for _, fieldError := range validationProblem.Errors {
		if !strings.HasPrefix(fieldError.Field, "config.") {
			t.Fatalf("validation field = %q, want config.*", fieldError.Field)
		}
	}

	duplicate := post("/api/v1/sites/offshore-1/devices", "alice", `{"id":"cam-01","name":"Duplicate","type":"camera"}`)
	if duplicate.Code != http.StatusConflict {
		t.Fatalf("duplicate status = %d: %s", duplicate.Code, duplicate.Body.String())
	}

	deleteRequest := func(method, path, author string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, path, nil)
		request.Header.Set("X-User", author)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	deleted := deleteRequest(http.MethodDelete, "/api/v1/devices/cam-01", "alice")
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("soft delete status = %d: %s", deleted.Code, deleted.Body.String())
	}
	recreate := post("/api/v1/sites/offshore-1/devices", "alice", `{"id":"cam-01","name":"Recreated","type":"camera"}`)
	if recreate.Code != http.StatusConflict {
		t.Fatalf("recreate deleted id status = %d: %s", recreate.Code, recreate.Body.String())
	}

	siteDelete := deleteRequest(http.MethodDelete, "/api/v1/sites/offshore-1", "alice")
	if siteDelete.Code != http.StatusConflict {
		t.Fatalf("site delete with devices status = %d: %s", siteDelete.Code, siteDelete.Body.String())
	}
	if sensorDelete := deleteRequest(http.MethodDelete, "/api/v1/devices/sensor-01", "alice"); sensorDelete.Code != http.StatusNoContent {
		t.Fatalf("delete sensor status = %d: %s", sensorDelete.Code, sensorDelete.Body.String())
	}
	siteDelete = deleteRequest(http.MethodDelete, "/api/v1/sites/offshore-1", "alice")
	if siteDelete.Code != http.StatusNoContent {
		t.Fatalf("site delete after devices status = %d: %s", siteDelete.Code, siteDelete.Body.String())
	}

	missingAuthor := post("/api/v1/sites", "", `{"id":"missing-user","name":"Missing","timezone":"UTC"}`)
	if missingAuthor.Code != http.StatusBadRequest {
		t.Fatalf("missing X-User status = %d: %s", missingAuthor.Code, missingAuthor.Body.String())
	}
	unknownField := post("/api/v1/sites", "alice", `{"id":"unknown","name":"Unknown","timezone":"UTC","extra":true}`)
	if unknownField.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d: %s", unknownField.Code, unknownField.Body.String())
	}

	notFound := httptest.NewRecorder()
	handler.ServeHTTP(notFound, httptest.NewRequest(http.MethodGet, "/api/v1/not-real", nil))
	if notFound.Code != http.StatusNotFound || notFound.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("404 response = %d %q %s", notFound.Code, notFound.Header().Get("Content-Type"), notFound.Body.String())
	}
	methodNotAllowed := httptest.NewRecorder()
	handler.ServeHTTP(methodNotAllowed, httptest.NewRequest(http.MethodPatch, "/api/v1/sites", nil))
	if methodNotAllowed.Code != http.StatusMethodNotAllowed || methodNotAllowed.Header().Get("Allow") == "" ||
		methodNotAllowed.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("405 response = %d %q %s", methodNotAllowed.Code, methodNotAllowed.Header().Get("Content-Type"), methodNotAllowed.Body.String())
	}

	var versionCount int
	if err := db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM device_versions WHERE device_id='cam-01' AND version=1`).Scan(&versionCount); err != nil {
		t.Fatal(err)
	}
	if versionCount != 1 {
		t.Fatalf("camera version 1 count = %d, want 1", versionCount)
	}

	if _, err := db.ExecContext(context.Background(), `CREATE TRIGGER fail_atomic_device BEFORE INSERT ON device_versions
		WHEN NEW.device_id='atomic-fail'
		BEGIN SELECT RAISE(ABORT, 'forced version failure'); END`); err != nil {
		t.Fatal(err)
	}
	atomicSite := post("/api/v1/sites", "alice", `{"id":"atomic-site","name":"Atomic site","timezone":"UTC"}`)
	if atomicSite.Code != http.StatusCreated {
		t.Fatalf("create atomic site status = %d: %s", atomicSite.Code, atomicSite.Body.String())
	}
	atomic := post("/api/v1/sites/atomic-site/devices", "alice", `{"id":"atomic-fail","name":"Atomic fail","type":"sensor"}`)
	if atomic.Code < 500 {
		t.Fatalf("forced version failure status = %d: %s", atomic.Code, atomic.Body.String())
	}
	var deviceCount int
	if err := db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM devices WHERE id='atomic-fail'`).Scan(&deviceCount); err != nil {
		t.Fatal(err)
	}
	if deviceCount != 0 {
		t.Fatalf("atomic failure left device rows behind: %d", deviceCount)
	}
}

func TestDeviceCrossTypeValidationErrorsUseConfigPrefix(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository, fixedClock{now: time.Now()})
	_, err := service.CreateDevice(context.Background(), "alice", "site-1", "camera-1", "Camera", domain.DeviceTypeCamera,
		json.RawMessage(`{"sampling_interval_s":10,"temperature_threshold_c":45.5,"humidity_threshold_pct":80}`))
	var validation *ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("error = %v, want validation", err)
	}
	for _, fieldError := range validation.Errors {
		if !strings.HasPrefix(fieldError.Field, "config.") {
			t.Fatalf("field = %q, want config prefix", fieldError.Field)
		}
	}
}

func TestConfigServiceCheckOrderAndNoOp(t *testing.T) {
	currentConfig := json.RawMessage(`{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":true,"start":"22:00","end":"05:00"}}`)
	currentVersion := &Version{DeviceID: "camera-1", Version: 7, Config: currentConfig, Author: "alice", Message: "Initial", CreatedAt: "2026-12-16T10:00:00Z"}
	repository := &fakeRepository{
		activeDevice: &Device{ID: "camera-1", Type: domain.DeviceTypeCamera, CurrentVersion: 7},
		updateResult: &VersionUpdate{Version: currentVersion, Created: false},
	}
	service := NewService(repository, fixedClock{now: time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)})

	result, err := service.UpdateConfig(context.Background(), "alice", "camera-1", 7, currentConfig, "")
	if err != nil {
		t.Fatalf("identical update: %v", err)
	}
	if result.Created {
		t.Fatal("identical update created a version")
	}
	if repository.activeCalls != 1 || repository.updateCalls != 1 {
		t.Fatalf("calls: active=%d update=%d", repository.activeCalls, repository.updateCalls)
	}

	repository.activeDevice = nil
	repository.activeCalls = 0
	repository.updateCalls = 0
	_, err = service.UpdateConfig(context.Background(), "alice", "missing", 7,
		json.RawMessage(`{"capture_interval_s":4,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":false,"start":"22:00","end":"05:00"}}`), "")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing device error = %v, want not found", err)
	}
	if repository.activeCalls != 1 || repository.updateCalls != 0 {
		t.Fatalf("check order calls: active=%d update=%d", repository.activeCalls, repository.updateCalls)
	}
}
