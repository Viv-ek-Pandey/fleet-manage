package platform

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

const readinessPingTimeout = time.Second

type requestIDContextKey struct{}

type HTTPHandler struct {
	mux      *http.ServeMux
	db       *sql.DB
	logger   *slog.Logger
	draining atomic.Bool
}

func NewHandler(db *sql.DB, logger *slog.Logger) *HTTPHandler {
	handler := &HTTPHandler{
		mux:    http.NewServeMux(),
		db:     db,
		logger: logger,
	}
	handler.mux.HandleFunc("GET /healthz", handler.healthz)
	handler.mux.HandleFunc("GET /readyz", handler.readyz)
	return handler
}

func (h *HTTPHandler) SetDraining() {
	h.draining.Store(true)
}

func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.requestIDs(h.requestLogging(h.recoverPanics(h.mux))).ServeHTTP(w, r)
}

func (h *HTTPHandler) healthz(w http.ResponseWriter, r *http.Request) {
	h.writeJSON(w, r, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *HTTPHandler) readyz(w http.ResponseWriter, r *http.Request) {
	requestID, _ := r.Context().Value(requestIDContextKey{}).(string)
	if h.draining.Load() {
		h.unavailable(w, requestID)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), readinessPingTimeout)
	defer cancel()
	if h.db == nil {
		h.logger.Error("readiness database is not configured", "request_id", requestID)
		h.unavailable(w, requestID)
		return
	}
	if err := h.db.PingContext(ctx); err != nil {
		h.logger.Warn("readiness database ping failed", "request_id", requestID, "error", err)
		h.unavailable(w, requestID)
		return
	}

	h.writeJSON(w, r, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *HTTPHandler) writeJSON(w http.ResponseWriter, r *http.Request, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		requestID, _ := r.Context().Value(requestIDContextKey{}).(string)
		h.logger.Error("write HTTP response", "request_id", requestID, "error", err)
	}
}

func (h *HTTPHandler) unavailable(w http.ResponseWriter, requestID string) {
	if err := WriteProblem(w, requestID, http.StatusServiceUnavailable, "unavailable", "Service unavailable", "The service is not ready"); err != nil {
		h.logger.Error("write readiness problem", "request_id", requestID, "error", err)
	}
}

func (h *HTTPHandler) requestIDs(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := r.Header.Get("X-Request-ID")
		if strings.TrimSpace(requestID) == "" {
			var err error
			requestID, err = newRequestID()
			if err != nil {
				h.logger.Error("generate request ID", "error", err)
				if writeErr := WriteProblem(w, "", http.StatusInternalServerError, "internal", "Internal server error", "An unexpected error occurred"); writeErr != nil {
					h.logger.Error("write internal problem", "error", writeErr)
				}
				return
			}
		}
		w.Header().Set("X-Request-ID", requestID)
		ctx := context.WithValue(r.Context(), requestIDContextKey{}, requestID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func newRequestID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return hex.EncodeToString(value[:]), nil
}

func (h *HTTPHandler) requestLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w}
		defer func() {
			requestID, _ := r.Context().Value(requestIDContextKey{}).(string)
			attrs := []any{
				"request_id", requestID,
				"method", r.Method,
				"path", r.URL.Path,
				"status", recorder.statusCode(),
				"duration", time.Since(start),
			}
			if author := r.Header.Get("X-User"); author != "" {
				attrs = append(attrs, "author", author)
			}
			h.logger.Info("HTTP request", attrs...)
		}()
		next.ServeHTTP(recorder, r)
	})
}

func (h *HTTPHandler) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				requestID, _ := r.Context().Value(requestIDContextKey{}).(string)
				h.logger.Error("HTTP handler panic", "request_id", requestID, "panic", recovered)
				if err := WriteProblem(w, requestID, http.StatusInternalServerError, "internal", "Internal server error", "An unexpected error occurred"); err != nil {
					h.logger.Error("write panic problem", "request_id", requestID, "error", err)
				}
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *statusRecorder) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusRecorder) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

func (w *statusRecorder) statusCode() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}
