package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"time"

	"github.com/Viv-ek-Pandey/fleet-config-service/internal/domain"
)

type Response struct {
	StatusCode     int
	ETag           string
	DeviceType     string
	Body           []byte
	TransportError bool
	// Now is the caller-supplied clock value used for an applied state's timestamp.
	Now time.Time
}

type Rejected struct {
	ETag       string
	DeviceType string
	Version    int
	Reason     string
}

type DecisionKind string

const (
	DecisionApply        DecisionKind = "apply"
	DecisionNotModified  DecisionKind = "not_modified"
	DecisionRejected     DecisionKind = "rejected"
	DecisionTypeMismatch DecisionKind = "type_mismatch"
	DecisionRetryBackoff DecisionKind = "retry_backoff"
	DecisionRetryMax     DecisionKind = "retry_max"
)

type Decision struct {
	Kind           DecisionKind
	Reason         string
	DeviceID       string
	NewState       *State
	Rejected       *Rejected
	RetryAtMax     bool
	Regressed      bool
	RegressionFrom int
	RegressionTo   int
}

type VersionPayload struct {
	DeviceID string          `json:"device_id"`
	Version  int             `json:"version"`
	Config   json.RawMessage `json:"config"`
}

func Evaluate(deviceID string, state *State, rejected *Rejected, response Response) Decision {
	if rejected != nil {
		rejected = cloneRejected(rejected)
	}
	if response.TransportError {
		return Decision{Kind: DecisionRetryBackoff, Reason: "transport error", Rejected: rejected}
	}

	switch {
	case response.StatusCode == 304:
		expectedType := ""
		if state != nil {
			expectedType = state.DeviceType
		} else if rejected != nil {
			expectedType = rejected.DeviceType
		}
		if response.DeviceType == "" || !domain.IsValidDeviceType(response.DeviceType) ||
			expectedType != "" && response.DeviceType != expectedType {
			return Decision{
				Kind:       DecisionTypeMismatch,
				Reason:     fmt.Sprintf("304 X-Device-Type %q does not match expected type %q", response.DeviceType, expectedType),
				DeviceID:   deviceID,
				Rejected:   rejected,
				RetryAtMax: true,
			}
		}
		return Decision{Kind: DecisionNotModified, Rejected: rejected}
	case response.StatusCode == 200:
		return evaluateVersion(deviceID, state, rejected, response)
	case response.StatusCode == 404 || response.StatusCode >= 500 && response.StatusCode <= 599:
		return Decision{Kind: DecisionRetryBackoff, Reason: fmt.Sprintf("HTTP %d", response.StatusCode), Rejected: rejected}
	case response.StatusCode >= 400 && response.StatusCode <= 499:
		return Decision{
			Kind:       DecisionRetryMax,
			Reason:     fmt.Sprintf("HTTP %d", response.StatusCode),
			Rejected:   rejected,
			RetryAtMax: true,
		}
	default:
		return Decision{Kind: DecisionRetryBackoff, Reason: fmt.Sprintf("unexpected HTTP status %d", response.StatusCode), Rejected: rejected}
	}
}

func evaluateVersion(deviceID string, state *State, rejected *Rejected, response Response) Decision {
	if state != nil && response.DeviceType != state.DeviceType {
		return Decision{
			Kind:       DecisionTypeMismatch,
			Reason:     fmt.Sprintf("200 X-Device-Type %q does not match persisted type %q", response.DeviceType, state.DeviceType),
			DeviceID:   deviceID,
			Rejected:   rejected,
			RetryAtMax: true,
		}
	}
	if response.DeviceType == "" || !domain.IsValidDeviceType(response.DeviceType) {
		return rejectedDecision(deviceID, rejected, response, 0, fmt.Sprintf("invalid or missing X-Device-Type %q", response.DeviceType))
	}

	var version VersionPayload
	decoder := json.NewDecoder(bytes.NewReader(response.Body))
	if err := decoder.Decode(&version); err != nil {
		return rejectedDecision(deviceID, rejected, response, 0, "invalid version JSON: "+err.Error())
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return rejectedDecision(deviceID, rejected, response, version.Version, "invalid version JSON: multiple values")
		}
		return rejectedDecision(deviceID, rejected, response, version.Version, "invalid version JSON: "+err.Error())
	}
	if version.Version < 1 {
		return rejectedDecision(deviceID, rejected, response, version.Version, "version must be positive")
	}
	if response.ETag == "" || response.ETag != strconv.Quote(strconv.Itoa(version.Version)) {
		return rejectedDecision(deviceID, rejected, response, version.Version,
			fmt.Sprintf("ETag %q does not match version %d", response.ETag, version.Version))
	}
	if version.DeviceID != deviceID {
		return rejectedDecision(deviceID, rejected, response, version.Version,
			fmt.Sprintf("response device_id %q does not match configured device_id %q", version.DeviceID, deviceID))
	}

	canonical, fields := domain.ParseAndValidate(response.DeviceType, version.Config)
	if len(fields) != 0 {
		return rejectedDecision(deviceID, rejected, response, version.Version,
			"invalid config: "+formatFieldErrors(fields))
	}
	if state != nil && state.Version == version.Version {
		return Decision{Kind: DecisionNotModified, Rejected: clearRejectedForVersion(rejected, version.Version)}
	}

	next := &State{
		DeviceID:   deviceID,
		DeviceType: response.DeviceType,
		Version:    version.Version,
		ETag:       response.ETag,
		AppliedAt:  response.Now.UTC(),
		Config:     canonical,
	}
	decision := Decision{
		Kind:     DecisionApply,
		NewState: next,
		Rejected: clearRejectedForVersion(rejected, version.Version),
	}
	if state != nil && version.Version < state.Version {
		decision.Regressed = true
		decision.RegressionFrom = state.Version
		decision.RegressionTo = version.Version
	}
	return decision
}

func rejectedDecision(deviceID string, previous *Rejected, response Response, version int, reason string) Decision {
	next := &Rejected{
		ETag:       response.ETag,
		DeviceType: response.DeviceType,
		Version:    version,
		Reason:     reason,
	}
	if next.ETag == "" {
		next = cloneRejected(previous)
	}
	return Decision{Kind: DecisionRejected, Reason: reason, DeviceID: deviceID, Rejected: next}
}

func clearRejectedForVersion(rejected *Rejected, version int) *Rejected {
	if rejected != nil && rejected.Version == version {
		return cloneRejected(rejected)
	}
	return nil
}

func cloneRejected(rejected *Rejected) *Rejected {
	if rejected == nil {
		return nil
	}
	clone := *rejected
	return &clone
}

func ETagForRequest(state *State, rejected *Rejected) string {
	if rejected != nil && rejected.ETag != "" {
		return rejected.ETag
	}
	if state != nil {
		return state.ETag
	}
	return ""
}

type StateWriter interface {
	Save(context.Context, State) error
}

func Apply(ctx context.Context, store StateWriter, logger *slog.Logger, decision Decision) error {
	if logger == nil {
		return fmt.Errorf("agent logger is required")
	}
	switch decision.Kind {
	case DecisionApply:
		if decision.NewState == nil {
			return fmt.Errorf("apply decision has no new state")
		}
		if store == nil {
			return fmt.Errorf("state store is required for apply decision")
		}
		if err := store.Save(ctx, *decision.NewState); err != nil {
			return fmt.Errorf("save applied agent state: %w", err)
		}
		if decision.Regressed {
			logger.Warn("warn version regressed",
				"device", decision.NewState.DeviceID,
				"from", decision.RegressionFrom,
				"to", decision.RegressionTo,
			)
		}
		logger.Info("applied",
			"device", decision.NewState.DeviceID,
			"version", decision.NewState.Version,
		)
	case DecisionRejected:
		version := 0
		if decision.Rejected != nil {
			version = decision.Rejected.Version
		}
		logger.Warn("rejected",
			"device", decision.DeviceID,
			"version", version,
			"reason", decision.Reason,
		)
	case DecisionTypeMismatch:
		logger.Warn("device type mismatch", "device", decision.DeviceID, "reason", decision.Reason)
	case DecisionNotModified, DecisionRetryBackoff, DecisionRetryMax:
		return nil
	default:
		return fmt.Errorf("unsupported agent decision %q", decision.Kind)
	}
	return nil
}
