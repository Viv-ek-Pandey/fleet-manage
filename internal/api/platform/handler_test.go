package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestHealthAndReadinessEndpoints(t *testing.T) {
	db := testDatabase(t)
	handler := NewHandler(db, slog.New(slog.NewJSONHandler(io.Discard, nil)))

	health := httptest.NewRecorder()
	handler.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if health.Code != http.StatusOK || !strings.Contains(health.Body.String(), `"status":"ok"`) {
		t.Fatalf("healthz response = %d %s", health.Code, health.Body.String())
	}

	ready := httptest.NewRecorder()
	handler.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if ready.Code != http.StatusOK {
		t.Fatalf("readyz status = %d, want 200: %s", ready.Code, ready.Body.String())
	}

	handler.SetDraining()
	draining := httptest.NewRecorder()
	handler.ServeHTTP(draining, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if draining.Code != http.StatusServiceUnavailable {
		t.Fatalf("draining readyz status = %d, want 503", draining.Code)
	}
	assertProblem(t, draining, draining.Header().Get("X-Request-ID"), "unavailable")

	closedDB := testDatabase(t)
	if err := closedDB.Close(); err != nil {
		t.Fatal(err)
	}
	closedHandler := NewHandler(closedDB, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	unavailable := httptest.NewRecorder()
	closedHandler.ServeHTTP(unavailable, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if unavailable.Code != http.StatusServiceUnavailable {
		t.Fatalf("closed database readyz status = %d, want 503", unavailable.Code)
	}
}

func TestRequestIDAndPanicRecovery(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	handler := NewHandler(nil, logger)
	panicHandler := handler.requestIDs(handler.requestLogging(handler.recoverPanics(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("private internal detail")
	}))))

	request := httptest.NewRequest(http.MethodGet, "/explode", nil)
	request.Header.Set("X-Request-ID", "test-request-42")
	response := httptest.NewRecorder()
	panicHandler.ServeHTTP(response, request)

	if response.Code != http.StatusInternalServerError {
		t.Fatalf("panic status = %d, want 500", response.Code)
	}
	if got := response.Header().Get("X-Request-ID"); got != "test-request-42" {
		t.Fatalf("echoed request ID = %q", got)
	}
	assertProblem(t, response, "test-request-42", "internal")
	if strings.Contains(response.Body.String(), "private internal detail") {
		t.Fatalf("internal panic detail leaked in response: %s", response.Body.String())
	}
}

func TestRequestIDGeneratedWhenAbsent(t *testing.T) {
	handler := NewHandler(nil, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if response.Header().Get("X-Request-ID") == "" {
		t.Fatal("server did not generate X-Request-ID")
	}
}

func testDatabase(t *testing.T) *sql.DB {
	t.Helper()
	db, err := OpenDatabase(context.Background(), filepath.Join(t.TempDir(), "fleet.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ApplyMigrations(context.Background(), db); err != nil {
		db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	return db
}

func assertProblem(t *testing.T, response *httptest.ResponseRecorder, requestID, code string) {
	t.Helper()
	if got := response.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Fatalf("problem content type = %q", got)
	}
	var problem Problem
	if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
		t.Fatalf("decode problem response: %v", err)
	}
	if problem.Type != "about:blank" || problem.Status != response.Code || problem.Code != code || problem.RequestID != requestID {
		t.Fatalf("unexpected problem: %+v", problem)
	}
}
