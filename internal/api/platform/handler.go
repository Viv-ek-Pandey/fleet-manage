package platform

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Viv-ek-Pandey/fleet-config-service/internal/domain"
)

const readinessPingTimeout = time.Second

type requestIDContextKey struct{}

type HTTPHandler struct {
	mux      *http.ServeMux
	db       *sql.DB
	logger   *slog.Logger
	draining atomic.Bool
	service  *Service
}

func NewHandler(db *sql.DB, logger *slog.Logger) *HTTPHandler {
	handler := &HTTPHandler{
		mux:     http.NewServeMux(),
		db:      db,
		logger:  logger,
		service: NewService(NewSQLiteRepository(db), realClock{}),
	}
	handler.mux.HandleFunc("GET /healthz", handler.healthz)
	handler.mux.HandleFunc("GET /readyz", handler.readyz)
	return handler
}

func NewHandlerWithClock(db *sql.DB, logger *slog.Logger, clock Clock) *HTTPHandler {
	handler := &HTTPHandler{
		mux:     http.NewServeMux(),
		db:      db,
		logger:  logger,
		service: NewService(NewSQLiteRepository(db), clock),
	}
	handler.mux.HandleFunc("GET /healthz", handler.healthz)
	handler.mux.HandleFunc("GET /readyz", handler.readyz)
	return handler
}

func NewHandlerWithService(db *sql.DB, logger *slog.Logger, service *Service) *HTTPHandler {
	handler := &HTTPHandler{
		mux:     http.NewServeMux(),
		db:      db,
		logger:  logger,
		service: service,
	}
	handler.mux.HandleFunc("GET /healthz", handler.healthz)
	handler.mux.HandleFunc("GET /readyz", handler.readyz)
	return handler
}

func (h *HTTPHandler) SetDraining() {
	h.draining.Store(true)
}

type siteCreateRequest struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
}

type siteUpdateRequest struct {
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
}

type deviceCreateRequest struct {
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Type   string          `json:"type"`
	Config json.RawMessage `json:"config"`
}

type deviceUpdateRequest struct {
	Name string `json:"name"`
}

type configUpdateRequest struct {
	Config  json.RawMessage `json:"config"`
	Message string          `json:"message"`
}

type rollbackRequest struct {
	ToVersion json.RawMessage `json:"to_version"`
	Message   string          `json:"message"`
}

func (h *HTTPHandler) route(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	requestID, _ := r.Context().Value(requestIDContextKey{}).(string)

	if path == "/api/v1/sites" {
		switch r.Method {
		case http.MethodGet:
			h.listSites(w, r, requestID)
		case http.MethodPost:
			h.createSite(w, r, requestID)
		default:
			h.methodNotAllowed(w, requestID, "GET, POST")
		}
		return
	}

	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 4 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "sites" {
		id := parts[3]
		switch r.Method {
		case http.MethodGet:
			h.getSite(w, r, requestID, id)
		case http.MethodPut:
			h.updateSite(w, r, requestID, id)
		case http.MethodDelete:
			h.deleteSite(w, r, requestID, id)
		default:
			h.methodNotAllowed(w, requestID, "GET, PUT, DELETE")
		}
		return
	}

	if len(parts) == 5 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "sites" && parts[4] == "devices" {
		siteID := parts[3]
		switch r.Method {
		case http.MethodGet:
			h.listDevices(w, r, requestID, siteID)
		case http.MethodPost:
			h.createDevice(w, r, requestID, siteID)
		default:
			h.methodNotAllowed(w, requestID, "GET, POST")
		}
		return
	}

	if len(parts) == 5 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "devices" {
		id := parts[3]
		suffix := parts[4]
		switch {
		case suffix == "config":
			if r.Method == http.MethodGet {
				h.getCurrentConfig(w, r, id)
			} else if r.Method == http.MethodPut {
				h.updateConfig(w, r, id)
			} else {
				h.methodNotAllowed(w, requestID, "GET, PUT")
			}
		case suffix == "versions":
			if r.Method == http.MethodGet {
				h.listVersions(w, r, id)
			} else {
				h.methodNotAllowed(w, requestID, "GET")
			}
		case suffix == "rollback":
			if r.Method == http.MethodPost {
				h.rollback(w, r, id)
			} else {
				h.methodNotAllowed(w, requestID, "POST")
			}
		default:
			h.notFound(w, requestID)
		}
		return
	}

	if len(parts) == 6 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "devices" && parts[4] == "versions" {
		id := parts[3]
		if r.Method != http.MethodGet {
			h.methodNotAllowed(w, requestID, "GET")
			return
		}
		h.getVersion(w, r, id, parts[5])
		return
	}

	if len(parts) == 4 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "devices" {
		id := parts[3]
		switch r.Method {
		case http.MethodGet:
			h.getDevice(w, r, requestID, id)
		case http.MethodPut:
			h.updateDevice(w, r, requestID, id)
		case http.MethodDelete:
			h.deleteDevice(w, r, requestID, id)
		default:
			h.methodNotAllowed(w, requestID, "GET, PUT, DELETE")
		}
		return
	}

	h.notFound(w, requestID)
}

func (h *HTTPHandler) methodNotAllowed(w http.ResponseWriter, requestID, allow string) {
	w.Header().Set("Allow", allow)
	_ = WriteProblem(w, requestID, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed", "The requested method is not allowed")
}

func (h *HTTPHandler) notFound(w http.ResponseWriter, requestID string) {
	_ = WriteProblem(w, requestID, http.StatusNotFound, "not_found", "Not found", "The requested resource was not found")
}

func (h *HTTPHandler) decodeEnvelope(w http.ResponseWriter, r *http.Request, destination any) bool {
	requestID, _ := r.Context().Value(requestIDContextKey{}).(string)
	if r.Body == nil {
		_ = WriteProblem(w, requestID, http.StatusBadRequest, "bad_request", "Bad request", "Malformed JSON")
		return false
	}
	limited := http.MaxBytesReader(w, r.Body, 64<<10)
	defer limited.Close()
	decoder := json.NewDecoder(limited)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		_ = WriteProblem(w, requestID, http.StatusBadRequest, "bad_request", "Bad request", "Malformed JSON or unknown request-envelope field")
		return false
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		_ = WriteProblem(w, requestID, http.StatusBadRequest, "bad_request", "Bad request", "Malformed JSON")
		return false
	}
	return true
}

func (h *HTTPHandler) requireAuthor(w http.ResponseWriter, r *http.Request) (string, bool) {
	author := r.Header.Get("X-User")
	if !ValidateAuthor(author) {
		requestID, _ := r.Context().Value(requestIDContextKey{}).(string)
		_ = WriteProblem(w, requestID, http.StatusBadRequest, "bad_request", "Bad request", "X-User must contain 1 to 64 printable characters")
		return "", false
	}
	return author, true
}

func (h *HTTPHandler) writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	requestID, _ := r.Context().Value(requestIDContextKey{}).(string)
	var validation *ValidationError
	var conflict *VersionConflictError
	switch {
	case errors.Is(err, ErrInvalidAuthor):
		_ = WriteProblem(w, requestID, http.StatusBadRequest, "bad_request", "Bad request", "X-User must contain 1 to 64 printable characters")
	case errors.As(err, &validation):
		detail := fmt.Sprintf("%d fields are invalid", len(validation.Errors))
		if len(validation.Errors) == 1 {
			detail = "1 field is invalid"
		}
		_ = WriteProblemWithErrors(w, requestID, http.StatusUnprocessableEntity, "validation_failed", "Validation failed",
			detail, validation.Errors)
	case errors.Is(err, ErrNotFound):
		h.notFound(w, requestID)
	case errors.Is(err, ErrAlreadyExists):
		_ = WriteProblem(w, requestID, http.StatusConflict, "already_exists", "Already exists", "The resource ID has already been used")
	case errors.Is(err, ErrSiteNotEmpty):
		_ = WriteProblem(w, requestID, http.StatusConflict, "site_not_empty", "Site not empty", "The site has active devices")
	case errors.As(err, &conflict):
		_ = WriteConflictProblem(w, requestID, conflict.Current)
	default:
		h.logger.Error("request failed", "request_id", requestID, "error", err)
		_ = WriteProblem(w, requestID, http.StatusInternalServerError, "internal", "Internal server error", "An unexpected error occurred")
	}
}

func (h *HTTPHandler) createSite(w http.ResponseWriter, r *http.Request, requestID string) {
	author, ok := h.requireAuthor(w, r)
	if !ok {
		return
	}
	var body siteCreateRequest
	if !h.decodeEnvelope(w, r, &body) {
		return
	}
	site, err := h.service.CreateSite(r.Context(), author, body.ID, body.Name, body.Timezone)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/sites/"+site.ID)
	h.writeJSON(w, r, http.StatusCreated, site)
}

func (h *HTTPHandler) listSites(w http.ResponseWriter, r *http.Request, _ string) {
	items, err := h.service.ListSites(r.Context())
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	h.writeJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func (h *HTTPHandler) getSite(w http.ResponseWriter, r *http.Request, _ string, id string) {
	site, err := h.service.GetSite(r.Context(), id)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	h.writeJSON(w, r, http.StatusOK, site)
}

func (h *HTTPHandler) updateSite(w http.ResponseWriter, r *http.Request, _ string, id string) {
	author, ok := h.requireAuthor(w, r)
	if !ok {
		return
	}
	var body siteUpdateRequest
	if !h.decodeEnvelope(w, r, &body) {
		return
	}
	site, err := h.service.UpdateSite(r.Context(), author, id, body.Name, body.Timezone)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	h.writeJSON(w, r, http.StatusOK, site)
}

func (h *HTTPHandler) deleteSite(w http.ResponseWriter, r *http.Request, _ string, id string) {
	author, ok := h.requireAuthor(w, r)
	if !ok {
		return
	}
	if err := h.service.DeleteSite(r.Context(), author, id); err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) createDevice(w http.ResponseWriter, r *http.Request, _ string, siteID string) {
	author, ok := h.requireAuthor(w, r)
	if !ok {
		return
	}
	var body deviceCreateRequest
	if !h.decodeEnvelope(w, r, &body) {
		return
	}
	device, err := h.service.CreateDevice(r.Context(), author, siteID, body.ID, body.Name, body.Type, body.Config)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/devices/"+device.ID)
	h.writeJSON(w, r, http.StatusCreated, device)
}

func (h *HTTPHandler) listDevices(w http.ResponseWriter, r *http.Request, _ string, siteID string) {
	items, err := h.service.ListDevices(r.Context(), siteID)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	h.writeJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func (h *HTTPHandler) getDevice(w http.ResponseWriter, r *http.Request, _ string, id string) {
	device, err := h.service.GetDevice(r.Context(), id)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	h.writeJSON(w, r, http.StatusOK, device)
}

func (h *HTTPHandler) updateDevice(w http.ResponseWriter, r *http.Request, _ string, id string) {
	author, ok := h.requireAuthor(w, r)
	if !ok {
		return
	}
	var body deviceUpdateRequest
	if !h.decodeEnvelope(w, r, &body) {
		return
	}
	device, err := h.service.UpdateDevice(r.Context(), author, id, body.Name)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	h.writeJSON(w, r, http.StatusOK, device)
}

func (h *HTTPHandler) deleteDevice(w http.ResponseWriter, r *http.Request, _ string, id string) {
	author, ok := h.requireAuthor(w, r)
	if !ok {
		return
	}
	if err := h.service.DeleteDevice(r.Context(), author, id); err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func parseStrongIfMatch(value string) (int, bool) {
	value = strings.TrimSpace(value)
	if len(value) < 3 || value[0] != '"' || value[len(value)-1] != '"' {
		return 0, false
	}
	number := value[1 : len(value)-1]
	if number == "" {
		return 0, false
	}
	for _, char := range number {
		if char < '0' || char > '9' {
			return 0, false
		}
	}
	parsed, err := strconv.Atoi(number)
	return parsed, err == nil && parsed > 0
}

func ifNoneMatchMatches(header string, version int) bool {
	if strings.TrimSpace(header) == "*" {
		return true
	}
	target := strconv.Itoa(version)
	for _, token := range strings.Split(header, ",") {
		token = strings.TrimSpace(token)
		token = strings.TrimPrefix(token, "W/")
		token = strings.TrimSpace(token)
		if token == `"`+target+`"` {
			return true
		}
	}
	return false
}

func (h *HTTPHandler) getCurrentConfig(w http.ResponseWriter, r *http.Request, id string) {
	version, deviceType, err := h.service.GetCurrentVersion(r.Context(), id)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	etag := fmt.Sprintf(`"%d"`, version.Version)
	w.Header().Set("ETag", etag)
	w.Header().Set("X-Device-Type", deviceType)
	w.Header().Set("Cache-Control", "no-cache")
	if ifNoneMatchMatches(r.Header.Get("If-None-Match"), version.Version) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.writeJSON(w, r, http.StatusOK, version)
}

func (h *HTTPHandler) updateConfig(w http.ResponseWriter, r *http.Request, id string) {
	requestID, _ := r.Context().Value(requestIDContextKey{}).(string)
	author, ok := h.requireAuthor(w, r)
	if !ok {
		return
	}
	var body configUpdateRequest
	if !h.decodeEnvelope(w, r, &body) {
		return
	}
	ifMatch := strings.TrimSpace(r.Header.Get("If-Match"))
	if ifMatch == "" {
		_ = WriteProblem(w, requestID, http.StatusPreconditionRequired, "precondition_required", "Precondition required", "If-Match is required")
		return
	}
	baseVersion, valid := parseStrongIfMatch(ifMatch)
	if !valid {
		_ = WriteProblem(w, requestID, http.StatusBadRequest, "bad_request", "Bad request", "Malformed If-Match")
		return
	}
	result, err := h.service.UpdateConfig(r.Context(), author, id, baseVersion, body.Config, body.Message)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	etag := fmt.Sprintf(`"%d"`, result.Version.Version)
	w.Header().Set("ETag", etag)
	if result.Created {
		w.Header().Set("Location", fmt.Sprintf("/api/v1/devices/%s/versions/%d", id, result.Version.Version))
		h.writeJSON(w, r, http.StatusCreated, result.Version)
		return
	}
	h.writeJSON(w, r, http.StatusOK, result.Version)
}

func (h *HTTPHandler) rollback(w http.ResponseWriter, r *http.Request, id string) {
	requestID, _ := r.Context().Value(requestIDContextKey{}).(string)
	author, ok := h.requireAuthor(w, r)
	if !ok {
		return
	}
	var body rollbackRequest
	if !h.decodeEnvelope(w, r, &body) {
		return
	}
	ifMatch := strings.TrimSpace(r.Header.Get("If-Match"))
	if ifMatch == "" {
		_ = WriteProblem(w, requestID, http.StatusPreconditionRequired, "precondition_required", "Precondition required", "If-Match is required")
		return
	}
	baseVersion, valid := parseStrongIfMatch(ifMatch)
	if !valid {
		_ = WriteProblem(w, requestID, http.StatusBadRequest, "bad_request", "Bad request", "Malformed If-Match")
		return
	}
	toVersion, err := parsePositiveRawInteger(body.ToVersion)
	if err != nil {
		h.writeServiceError(w, r, &ValidationError{Errors: []domain.FieldError{{Field: "to_version", Message: "must be a positive integer"}}})
		return
	}
	result, err := h.service.Rollback(r.Context(), author, id, baseVersion, toVersion, body.Message)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	etag := fmt.Sprintf(`"%d"`, result.Version.Version)
	w.Header().Set("ETag", etag)
	if result.Created {
		w.Header().Set("Location", fmt.Sprintf("/api/v1/devices/%s/versions/%d", id, result.Version.Version))
		h.writeJSON(w, r, http.StatusCreated, result.Version)
		return
	}
	h.writeJSON(w, r, http.StatusOK, result.Version)
}

func parsePositiveRawInteger(raw json.RawMessage) (int, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return 0, fmt.Errorf("missing integer")
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err != nil {
		return 0, err
	}
	parsed, err := strconv.Atoi(number.String())
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("invalid positive integer")
	}
	return parsed, nil
}

func (h *HTTPHandler) listVersions(w http.ResponseWriter, r *http.Request, id string) {
	requestID, _ := r.Context().Value(requestIDContextKey{}).(string)
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			_ = WriteProblem(w, requestID, http.StatusBadRequest, "bad_request", "Bad request", "Invalid limit")
			return
		}
		if parsed > 100 {
			_ = WriteProblem(w, requestID, http.StatusBadRequest, "bad_request", "Bad request", "limit must not exceed 100")
			return
		}
		limit = parsed
	}
	before := 0
	if raw := r.URL.Query().Get("before"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			_ = WriteProblem(w, requestID, http.StatusBadRequest, "bad_request", "Bad request", "Invalid before")
			return
		}
		before = parsed
	}
	page, err := h.service.ListVersions(r.Context(), id, limit, before)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	h.writeJSON(w, r, http.StatusOK, page)
}

func (h *HTTPHandler) getVersion(w http.ResponseWriter, r *http.Request, id, raw string) {
	requestID, _ := r.Context().Value(requestIDContextKey{}).(string)
	versionNumber, err := strconv.Atoi(raw)
	if err != nil || versionNumber <= 0 {
		_ = WriteProblem(w, requestID, http.StatusBadRequest, "bad_request", "Bad request", "Invalid version")
		return
	}
	version, err := h.service.GetVersion(r.Context(), id, versionNumber)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	h.writeJSON(w, r, http.StatusOK, version)
}

func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.requestIDs(h.requestLogging(h.recoverPanics(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			if r.Method != http.MethodGet {
				requestID, _ := r.Context().Value(requestIDContextKey{}).(string)
				w.Header().Set("Allow", "GET")
				_ = WriteProblem(w, requestID, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed", "The requested method is not allowed")
				return
			}
			h.mux.ServeHTTP(w, r)
			return
		}
		h.route(w, r)
	})))).ServeHTTP(w, r)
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
