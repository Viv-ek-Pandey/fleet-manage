package platform

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func putRequest(handler http.Handler, path, author, ifMatch, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
	request.Header.Set("X-User", author)
	if ifMatch != "" {
		request.Header.Set("If-Match", ifMatch)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func postRequest(handler http.Handler, path, author, ifMatch, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("X-User", author)
	if ifMatch != "" {
		request.Header.Set("If-Match", ifMatch)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestConfigVersionsHTTPIntegration(t *testing.T) {
	db := testDatabase(t)
	handler := NewHandlerWithClock(db, slog.New(slog.NewJSONHandler(io.Discard, nil)),
		fixedClock{now: time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)})

	create := putRequest(handler, "/unused", "", "", "")
	_ = create
	siteRequest := httptest.NewRequest(http.MethodPost, "/api/v1/sites", strings.NewReader(`{"id":"version-site","name":"Version Site","timezone":"UTC"}`))
	siteRequest.Header.Set("X-User", "alice")
	siteResponse := httptest.NewRecorder()
	handler.ServeHTTP(siteResponse, siteRequest)
	if siteResponse.Code != http.StatusCreated {
		t.Fatalf("create site: %d %s", siteResponse.Code, siteResponse.Body.String())
	}

	deviceRequest := httptest.NewRequest(http.MethodPost, "/api/v1/sites/version-site/devices", strings.NewReader(`{"id":"camera-1","name":"Camera","type":"camera"}`))
	deviceRequest.Header.Set("X-User", "alice")
	deviceResponse := httptest.NewRecorder()
	handler.ServeHTTP(deviceResponse, deviceRequest)
	if deviceResponse.Code != http.StatusCreated {
		t.Fatalf("create device: %d %s", deviceResponse.Code, deviceResponse.Body.String())
	}

	updatedConfig := `{"capture_interval_s":31,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":true,"start":"22:00","end":"05:00"}}`
	updated := putRequest(handler, "/api/v1/devices/camera-1/config", "alice", `"1"`, `{"config":`+updatedConfig+`,"message":"increase interval"}`)
	if updated.Code != http.StatusCreated {
		t.Fatalf("update status = %d: %s", updated.Code, updated.Body.String())
	}
	if updated.Header().Get("Location") != "/api/v1/devices/camera-1/versions/2" {
		t.Fatalf("update Location = %q", updated.Header().Get("Location"))
	}

	identical := putRequest(handler, "/api/v1/devices/camera-1/config", "alice", `"2"`, `{"config":`+updatedConfig+`,"message":"identical"}`)
	if identical.Code != http.StatusOK {
		t.Fatalf("identical status = %d: %s", identical.Code, identical.Body.String())
	}
	var count int
	if err := db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM device_versions WHERE device_id='camera-1'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("version count after identical update = %d, want 2", count)
	}

	stale := putRequest(handler, "/api/v1/devices/camera-1/config", "alice", `"1"`, `{"config":`+updatedConfig+`}`)
	if stale.Code != http.StatusConflict {
		t.Fatalf("stale status = %d: %s", stale.Code, stale.Body.String())
	}
	var staleProblem struct {
		Code    string  `json:"code"`
		Current Version `json:"current"`
	}
	if err := json.Unmarshal(stale.Body.Bytes(), &staleProblem); err != nil {
		t.Fatal(err)
	}
	if staleProblem.Code != "version_conflict" || staleProblem.Current.Version != 2 {
		t.Fatalf("stale problem = %+v", staleProblem)
	}

	missing := putRequest(handler, "/api/v1/devices/camera-1/config", "alice", "", `{"config":`+updatedConfig+`}`)
	if missing.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing If-Match status = %d: %s", missing.Code, missing.Body.String())
	}
	malformed := putRequest(handler, "/api/v1/devices/camera-1/config", "alice", `W/"2"`, `{"config":`+updatedConfig+`}`)
	if malformed.Code != http.StatusBadRequest {
		t.Fatalf("malformed If-Match status = %d: %s", malformed.Code, malformed.Body.String())
	}

	rollback := postRequest(handler, "/api/v1/devices/camera-1/rollback", "alice", `"2"`, `{"to_version":1}`)
	if rollback.Code != http.StatusCreated {
		t.Fatalf("rollback status = %d: %s", rollback.Code, rollback.Body.String())
	}
	var rollbackVersion Version
	if err := json.Unmarshal(rollback.Body.Bytes(), &rollbackVersion); err != nil {
		t.Fatal(err)
	}
	if rollbackVersion.RestoredFrom == nil || *rollbackVersion.RestoredFrom != 1 || rollbackVersion.Version != 3 {
		t.Fatalf("rollback version = %+v", rollbackVersion)
	}
	if rollbackVersion.Message != "Rollback to v1" {
		t.Fatalf("rollback message = %q", rollbackVersion.Message)
	}

	missingSource := postRequest(handler, "/api/v1/devices/camera-1/rollback", "alice", `"3"`, `{"to_version":99}`)
	if missingSource.Code != http.StatusNotFound {
		t.Fatalf("missing rollback source status = %d: %s", missingSource.Code, missingSource.Body.String())
	}

	for i := 4; i <= 7; i++ {
		config := `{"capture_interval_s":` + strconv.Itoa(i+27) + `,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":true,"start":"22:00","end":"05:00"}}`
		var response *httptest.ResponseRecorder
		if i == 4 {
			response = putRequest(handler, "/api/v1/devices/camera-1/config", "alice", `"3"`, `{"config":`+config+`}`)
		} else {
			response = putRequest(handler, "/api/v1/devices/camera-1/config", "alice", `"`+strconv.Itoa(i-1)+`"`, `{"config":`+config+`}`)
		}
		if response.Code != http.StatusCreated {
			t.Fatalf("create history v%d: %d %s", i, response.Code, response.Body.String())
		}
	}

	seen := map[int]bool{}
	before := 0
	for {
		path := "/api/v1/devices/camera-1/versions?limit=2"
		if before > 0 {
			path += "&before=" + strconv.Itoa(before)
		}
		request := httptest.NewRequest(http.MethodGet, path, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("history page: %d %s", response.Code, response.Body.String())
		}
		var page HistoryPage
		if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		for _, version := range page.Items {
			if seen[version.Version] {
				t.Fatalf("duplicate history version %d", version.Version)
			}
			seen[version.Version] = true
		}
		if page.NextBefore == nil {
			break
		}
		before = *page.NextBefore
	}
	for version := 1; version <= 7; version++ {
		if !seen[version] {
			t.Fatalf("missing history version %d; seen=%v", version, seen)
		}
	}

	getConfig := httptest.NewRequest(http.MethodGet, "/api/v1/devices/camera-1/config", nil)
	getConfig.Header.Set("If-None-Match", `"6", W/"7"`)
	getConfigResponse := httptest.NewRecorder()
	handler.ServeHTTP(getConfigResponse, getConfig)
	if getConfigResponse.Code != http.StatusNotModified {
		t.Fatalf("304 status = %d: %s", getConfigResponse.Code, getConfigResponse.Body.String())
	}
	if getConfigResponse.Header().Get("ETag") != `"7"` ||
		getConfigResponse.Header().Get("X-Device-Type") != "camera" ||
		getConfigResponse.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("304 headers: etag=%q type=%q cache=%q",
			getConfigResponse.Header().Get("ETag"), getConfigResponse.Header().Get("X-Device-Type"), getConfigResponse.Header().Get("Cache-Control"))
	}

	fieldUpdate := putRequest(handler, "/api/v1/devices/camera-1/config", "alice", `"7"`, `{"config":{"capture_interval_s":4}}`)
	if fieldUpdate.Code != http.StatusUnprocessableEntity {
		t.Fatalf("field validation status = %d: %s", fieldUpdate.Code, fieldUpdate.Body.String())
	}
	var fieldProblem Problem
	if err := json.Unmarshal(fieldUpdate.Body.Bytes(), &fieldProblem); err != nil {
		t.Fatal(err)
	}
	for _, fieldError := range fieldProblem.Errors {
		if !strings.HasPrefix(fieldError.Field, "config.") {
			t.Fatalf("validation field = %q", fieldError.Field)
		}
	}

	deleteRequest := httptest.NewRequest(http.MethodDelete, "/api/v1/devices/camera-1", nil)
	deleteRequest.Header.Set("X-User", "alice")
	deleteResponse := httptest.NewRecorder()
	handler.ServeHTTP(deleteResponse, deleteRequest)
	if deleteResponse.Code != http.StatusNoContent {
		t.Fatalf("soft delete: %d %s", deleteResponse.Code, deleteResponse.Body.String())
	}
	for _, path := range []string{"/config", "/versions", "/versions/1"} {
		get := httptest.NewRequest(http.MethodGet, "/api/v1/devices/camera-1"+path, nil)
		getResponse := httptest.NewRecorder()
		handler.ServeHTTP(getResponse, get)
		if getResponse.Code != http.StatusNotFound {
			t.Fatalf("soft-deleted GET %s status = %d", path, getResponse.Code)
		}
	}
}

func TestConfigConcurrency(t *testing.T) {
	db := testDatabase(t)
	handler := NewHandler(db, slog.New(slog.NewJSONHandler(io.Discard, nil)))

	siteRequest := httptest.NewRequest(http.MethodPost, "/api/v1/sites", strings.NewReader(`{"id":"race-site","name":"Race","timezone":"UTC"}`))
	siteRequest.Header.Set("X-User", "alice")
	siteResponse := httptest.NewRecorder()
	handler.ServeHTTP(siteResponse, siteRequest)

	deviceRequest := httptest.NewRequest(http.MethodPost, "/api/v1/sites/race-site/devices", strings.NewReader(`{"id":"race-device","name":"Race Device","type":"camera"}`))
	deviceRequest.Header.Set("X-User", "alice")
	deviceResponse := httptest.NewRecorder()
	handler.ServeHTTP(deviceResponse, deviceRequest)
	if deviceResponse.Code != http.StatusCreated {
		t.Fatalf("create race device: %d %s", deviceResponse.Code, deviceResponse.Body.String())
	}

	config := `{"capture_interval_s":32,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":true,"start":"22:00","end":"05:00"}}`
	start := make(chan struct{})
	results := make(chan int, 12)
	var group sync.WaitGroup
	for i := 0; i < 12; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			response := putRequest(handler, "/api/v1/devices/race-device/config", "alice", `"1"`, `{"config":`+config+`}`)
			results <- response.Code
		}()
	}
	close(start)
	group.Wait()
	close(results)

	created, conflicts := 0, 0
	for status := range results {
		if status == http.StatusCreated {
			created++
		}
		if status == http.StatusConflict {
			conflicts++
		}
	}
	if created != 1 || conflicts != 11 {
		t.Fatalf("concurrency statuses: created=%d conflicts=%d", created, conflicts)
	}

	var versionCount int
	if err := db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM device_versions WHERE device_id='race-device'`).Scan(&versionCount); err != nil {
		t.Fatal(err)
	}
	if versionCount != 2 {
		t.Fatalf("history count = %d, want 2", versionCount)
	}
	rows, err := db.QueryContext(context.Background(), `SELECT version FROM device_versions WHERE device_id='race-device' ORDER BY version`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	last := 0
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			t.Fatal(err)
		}
		if version != last+1 {
			t.Fatalf("history gap: got %d after %d", version, last)
		}
		last = version
	}
}
