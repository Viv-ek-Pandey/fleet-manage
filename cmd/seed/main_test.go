package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSeedCreatesFreshAndIsIdempotent(t *testing.T) {
	var mu sync.Mutex
	sites := map[string]bool{}
	devices := map[string]bool{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Header.Get("X-User") != "seed" {
			t.Errorf("X-User = %q, want seed", r.Header.Get("X-User"))
		}
		if r.URL.Path == "/api/v1/sites" {
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			exists := sites["offshore-1"]
			sites["offshore-1"] = true
			mu.Unlock()
			if exists {
				writeProblem(w, http.StatusConflict, "already_exists")
				return
			}
			w.WriteHeader(http.StatusCreated)
			return
		}
		if r.URL.Path == "/api/v1/sites/offshore-1/devices" {
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			id, _ := body["id"].(string)
			mu.Lock()
			exists := devices[id]
			devices[id] = true
			mu.Unlock()
			if exists {
				writeProblem(w, http.StatusConflict, "already_exists")
				return
			}
			w.WriteHeader(http.StatusCreated)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	if err := seed(server.Client(), server.URL, time.Second, time.Millisecond); err != nil {
		t.Fatalf("first seed failed: %v", err)
	}
	if err := seed(server.Client(), server.URL, time.Second, time.Millisecond); err != nil {
		t.Fatalf("second seed failed: %v", err)
	}
	if len(sites) != 1 || len(devices) != 3 {
		t.Fatalf("seed state: sites=%v devices=%v", sites, devices)
	}
}

func TestSeedWaitsThroughInitial503(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" {
			attempts++
			if attempts < 3 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	if err := seed(server.Client(), server.URL, time.Second, time.Millisecond); err != nil {
		t.Fatalf("seed failed after readiness recovered: %v", err)
	}
}

func TestSeedFailsClearlyOn500(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		writeProblem(w, http.StatusInternalServerError, "internal")
	}))
	defer server.Close()

	err := seed(server.Client(), server.URL, time.Second, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "internal") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSeedTimesOutWhenNeverReady(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	err := seed(server.Client(), server.URL, 5*time.Millisecond, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "never became ready") {
		t.Fatalf("unexpected timeout error: %v", err)
	}
}

func writeProblem(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"code": code, "status": status})
}
