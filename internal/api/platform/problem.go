package platform

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/Viv-ek-Pandey/fleet-config-service/internal/domain"
)

type Problem struct {
	Type      string              `json:"type"`
	Title     string              `json:"title"`
	Status    int                 `json:"status"`
	Code      string              `json:"code"`
	Detail    string              `json:"detail"`
	RequestID string              `json:"request_id"`
	Errors    []domain.FieldError `json:"errors,omitempty"`
}

func WriteProblem(w http.ResponseWriter, requestID string, status int, code, title, detail string) error {
	return WriteProblemWithErrors(w, requestID, status, code, title, detail, nil)
}

func WriteProblemWithErrors(w http.ResponseWriter, requestID string, status int, code, title, detail string, errors []domain.FieldError) error {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(Problem{
		Type:      "about:blank",
		Title:     title,
		Status:    status,
		Code:      code,
		Detail:    detail,
		RequestID: requestID,
		Errors:    errors,
	}); err != nil {
		return fmt.Errorf("write problem response: %w", err)
	}
	return nil
}
