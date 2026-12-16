package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"
)

const cameraConfig = `{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":true,"start":"22:00","end":"05:00"}}`

func TestEvaluateDecisions(t *testing.T) {
	state := testState("cam-01", 7)
	tests := []struct {
		name      string
		state     *State
		response  Response
		wantKind  DecisionKind
		wantRetry bool
		wantRegr  bool
		wantID    string
		wantType  string
	}{
		{
			name:     "first valid response applies and persists response type",
			response: validResponse("cam-01", 1, cameraConfig),
			wantKind: DecisionApply,
		},
		{
			name: "sensor type bootstraps from response header",
			response: validResponseWithType("sensor-01", 1,
				`{"sampling_interval_s":10,"temperature_threshold_c":45.5,"humidity_threshold_pct":80}`, "sensor"),
			wantKind: DecisionApply,
			wantID:   "sensor-01",
			wantType: "sensor",
		},
		{
			name:     "valid changed version applies",
			state:    &state,
			response: validResponse("cam-01", 8, cameraConfig),
			wantKind: DecisionApply,
		},
		{
			name:     "valid same version is not modified",
			state:    &state,
			response: validResponse("cam-01", 7, cameraConfig),
			wantKind: DecisionNotModified,
		},
		{
			name:     "missing ETag is rejected",
			state:    &state,
			response: Response{StatusCode: 200, DeviceType: "camera", Body: versionBody("cam-01", 8, cameraConfig)},
			wantKind: DecisionRejected,
		},
		{
			name:     "mismatched ETag is rejected",
			state:    &state,
			response: Response{StatusCode: 200, ETag: `"9"`, DeviceType: "camera", Body: versionBody("cam-01", 8, cameraConfig)},
			wantKind: DecisionRejected,
		},
		{
			name:      "persisted type mismatch is type mismatch",
			state:     &state,
			response:  validResponseWithType("cam-01", 8, cameraConfig, "sensor"),
			wantKind:  DecisionTypeMismatch,
			wantRetry: true,
		},
		{
			name:      "missing type with persisted state is type mismatch",
			state:     &state,
			response:  validResponseWithType("cam-01", 8, cameraConfig, ""),
			wantKind:  DecisionTypeMismatch,
			wantRetry: true,
		},
		{
			name:     "unknown type without state is rejected",
			response: validResponseWithType("cam-01", 8, cameraConfig, "drone"),
			wantKind: DecisionRejected,
		},
		{
			name:     "missing type without state is rejected",
			response: validResponseWithType("cam-01", 8, cameraConfig, ""),
			wantKind: DecisionRejected,
		},
		{
			name:     "invalid config is rejected and remembered",
			state:    &state,
			response: validResponse("cam-01", 8, `{"capture_interval_s":1}`),
			wantKind: DecisionRejected,
		},
		{
			name:     "body for another device is rejected",
			state:    &state,
			response: validResponse("cam-02", 8, cameraConfig),
			wantKind: DecisionRejected,
		},
		{
			name:     "malformed body is rejected",
			state:    &state,
			response: Response{StatusCode: 200, ETag: `"8"`, DeviceType: "camera", Body: []byte("{")},
			wantKind: DecisionRejected,
		},
		{
			name:     "lower valid version is applied as regression",
			state:    &state,
			response: validResponse("cam-01", 2, cameraConfig),
			wantKind: DecisionApply,
			wantRegr: true,
		},
		{
			name:     "304 with matching type is not modified",
			state:    &state,
			response: Response{StatusCode: 304, DeviceType: "camera"},
			wantKind: DecisionNotModified,
		},
		{
			name:      "304 with wrong type is type mismatch",
			state:     &state,
			response:  Response{StatusCode: 304, DeviceType: "sensor"},
			wantKind:  DecisionTypeMismatch,
			wantRetry: true,
		},
		{
			name:      "304 without type is type mismatch",
			state:     &state,
			response:  Response{StatusCode: 304},
			wantKind:  DecisionTypeMismatch,
			wantRetry: true,
		},
		{name: "404 uses backoff", state: &state, response: Response{StatusCode: 404}, wantKind: DecisionRetryBackoff},
		{name: "5xx uses backoff", state: &state, response: Response{StatusCode: 503}, wantKind: DecisionRetryBackoff},
		{name: "other 4xx retries at max", state: &state, response: Response{StatusCode: 400}, wantKind: DecisionRetryMax, wantRetry: true},
		{name: "transport error uses backoff", state: &state, response: Response{TransportError: true}, wantKind: DecisionRetryBackoff},
		{name: "unexpected status uses backoff", state: &state, response: Response{StatusCode: 302}, wantKind: DecisionRetryBackoff},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			evalID := test.wantID
			if evalID == "" {
				evalID = "cam-01"
			}
			decision := Evaluate(evalID, test.state, nil, test.response)
			if decision.Kind != test.wantKind {
				t.Fatalf("Kind = %q, want %q (reason %q)", decision.Kind, test.wantKind, decision.Reason)
			}
			if decision.RetryAtMax != test.wantRetry {
				t.Fatalf("RetryAtMax = %v, want %v", decision.RetryAtMax, test.wantRetry)
			}
			if decision.Regressed != test.wantRegr {
				t.Fatalf("Regressed = %v, want %v", decision.Regressed, test.wantRegr)
			}
			if decision.Kind == DecisionApply {
				wantID, wantType := test.wantID, test.wantType
				if wantID == "" {
					wantID, wantType = "cam-01", "camera"
				}
				if decision.NewState == nil || decision.NewState.DeviceID != wantID ||
					decision.NewState.DeviceType != wantType || decision.NewState.ETag != test.response.ETag ||
					!decision.NewState.AppliedAt.Equal(test.response.Now) {
					t.Fatalf("unexpected applied state: %+v", decision.NewState)
				}
			}
			if decision.Kind == DecisionRejected && test.response.ETag != "" &&
				(decision.Rejected == nil || decision.Rejected.ETag != test.response.ETag) {
				t.Fatalf("rejection did not remember ETag: %+v", decision.Rejected)
			}
		})
	}
}

func TestRejectedETagLifecycle(t *testing.T) {
	state := testState("cam-01", 7)
	rejectedResponse := validResponse("cam-01", 8, `{"capture_interval_s":1}`)
	rejected := Evaluate("cam-01", &state, nil, rejectedResponse)
	if rejected.Kind != DecisionRejected || rejected.Rejected == nil {
		t.Fatalf("expected rejected version, got %+v", rejected)
	}
	if got := ETagForRequest(&state, rejected.Rejected); got != `"8"` {
		t.Fatalf("request ETag = %q, want rejected ETag", got)
	}

	notModified := Evaluate("cam-01", &state, rejected.Rejected, Response{StatusCode: 304, DeviceType: "camera"})
	if notModified.Kind != DecisionNotModified || notModified.Rejected == nil || ETagForRequest(&state, notModified.Rejected) != `"8"` {
		t.Fatalf("304 did not preserve rejection marker: %+v", notModified)
	}

	applied := Evaluate("cam-01", &state, notModified.Rejected, validResponse("cam-01", 9, cameraConfig))
	if applied.Kind != DecisionApply || applied.Rejected != nil || ETagForRequest(applied.NewState, applied.Rejected) != `"9"` {
		t.Fatalf("new valid version did not clear rejection marker: %+v", applied)
	}
}

func TestTypeMismatchRecovery(t *testing.T) {
	state := testState("cam-01", 7)
	mismatch := Evaluate("cam-01", &state, nil, validResponseWithType("cam-01", 8, cameraConfig, "sensor"))
	if mismatch.Kind != DecisionTypeMismatch || !mismatch.RetryAtMax {
		t.Fatalf("expected type mismatch at max retry, got %+v", mismatch)
	}
	recovered := Evaluate("cam-01", &state, mismatch.Rejected, validResponse("cam-01", 8, cameraConfig))
	if recovered.Kind != DecisionApply || recovered.NewState.DeviceType != "camera" {
		t.Fatalf("expected valid camera response to recover, got %+v", recovered)
	}
}

func TestRejectedETag304ChecksRememberedTypeWithoutState(t *testing.T) {
	rejected := &Rejected{ETag: `"8"`, DeviceType: "camera", Version: 8}
	mismatch := Evaluate("cam-01", nil, rejected, Response{StatusCode: 304, DeviceType: "sensor"})
	if mismatch.Kind != DecisionTypeMismatch || !mismatch.RetryAtMax {
		t.Fatalf("expected rejected type mismatch, got %+v", mismatch)
	}
	matched := Evaluate("cam-01", nil, rejected, Response{StatusCode: 304, DeviceType: "camera"})
	if matched.Kind != DecisionNotModified || matched.Rejected == nil {
		t.Fatalf("expected matching 304 to preserve rejection, got %+v", matched)
	}
}

func TestEvaluateOfflineKeepsLoadedStateUntouched(t *testing.T) {
	state := testState("cam-01", 7)
	before, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	decision := Evaluate("cam-01", &state, nil, Response{TransportError: true})
	after, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Kind != DecisionRetryBackoff || decision.NewState != nil || !bytes.Equal(before, after) {
		t.Fatalf("offline evaluation mutated or replaced state: %+v", decision)
	}
}

func TestEvaluateStoresInjectedTimeInUTC(t *testing.T) {
	response := validResponse("cam-01", 1, cameraConfig)
	response.Now = time.Date(2026, 12, 16, 13, 30, 0, 0, time.FixedZone("local", 5*60*60+30*60))
	decision := Evaluate("cam-01", nil, nil, response)
	if decision.Kind != DecisionApply || decision.NewState.AppliedAt.Location() != time.UTC {
		t.Fatalf("applied_at is not UTC: %+v", decision.NewState)
	}
}

func TestETagForRequestPreference(t *testing.T) {
	state := testState("cam-01", 7)
	if got := ETagForRequest(&state, nil); got != `"7"` {
		t.Fatalf("applied ETag = %q", got)
	}
	rejected := &Rejected{ETag: `"8"`}
	if got := ETagForRequest(&state, rejected); got != `"8"` {
		t.Fatalf("rejected ETag = %q", got)
	}
	if got := ETagForRequest(nil, nil); got != "" {
		t.Fatalf("empty ETag = %q", got)
	}
}

func TestApplyPersistsAndLogsOneAppliedLine(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	state := testState("cam-01", 7)
	writer := &memoryWriter{}
	decision := Decision{Kind: DecisionApply, NewState: &state}
	if err := Apply(context.Background(), writer, logger, decision); err != nil {
		t.Fatal(err)
	}
	if writer.saved == nil || writer.saved.Version != 7 {
		t.Fatalf("state was not saved: %+v", writer.saved)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], `"msg":"applied"`) ||
		!strings.Contains(lines[0], `"device":"cam-01"`) || !strings.Contains(lines[0], `"version":7`) {
		t.Fatalf("unexpected apply log: %q", output.String())
	}
}

func TestApplyLogsRejectionAndRegression(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	rejection := Decision{Kind: DecisionRejected, DeviceID: "cam-01", Reason: "invalid config", Rejected: &Rejected{Version: 8}}
	if err := Apply(context.Background(), nil, logger, rejection); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `"msg":"rejected"`) ||
		!strings.Contains(output.String(), `"device":"cam-01"`) ||
		!strings.Contains(output.String(), `"version":8`) ||
		!strings.Contains(output.String(), `"reason":"invalid config"`) {
		t.Fatalf("unexpected rejection log: %s", output.String())
	}

	output.Reset()
	state := testState("cam-01", 2)
	regression := Decision{
		Kind: DecisionApply, NewState: &state, Regressed: true, RegressionFrom: 7, RegressionTo: 2,
	}
	if err := Apply(context.Background(), &memoryWriter{}, logger, regression); err != nil {
		t.Fatal(err)
	}
	log := output.String()
	if !strings.Contains(log, `"msg":"warn version regressed"`) ||
		!strings.Contains(log, `"from":7`) || !strings.Contains(log, `"to":2`) ||
		!strings.Contains(log, `"msg":"applied"`) {
		t.Fatalf("unexpected regression logs: %s", log)
	}
}

func TestApplyDoesNotLogSuccessWhenSaveFails(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	state := testState("cam-01", 7)
	if err := Apply(context.Background(), failingWriter{}, logger, Decision{Kind: DecisionApply, NewState: &state}); err == nil {
		t.Fatal("expected persistence error")
	}
	if output.Len() != 0 {
		t.Fatalf("logged success after failed save: %s", output.String())
	}
}

func validResponse(deviceID string, version int, config string) Response {
	return validResponseWithType(deviceID, version, config, "camera")
}

func validResponseWithType(deviceID string, version int, config, deviceType string) Response {
	return Response{
		StatusCode: 200,
		ETag:       strconv.Quote(strconv.Itoa(version)),
		DeviceType: deviceType,
		Body:       versionBody(deviceID, version, config),
		Now:        time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC),
	}
}

func versionBody(deviceID string, version int, config string) []byte {
	return []byte(fmt.Sprintf(`{"device_id":%q,"version":%d,"config":%s,"author":"test","message":"","created_at":"2026-12-16T08:00:00Z","restored_from":null}`,
		deviceID, version, config))
}

type memoryWriter struct {
	saved *State
}

func (w *memoryWriter) Save(_ context.Context, state State) error {
	copy := state
	w.saved = &copy
	return nil
}

type failingWriter struct{}

func (failingWriter) Save(context.Context, State) error {
	return fmt.Errorf("disk failure")
}
