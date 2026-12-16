package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/Viv-ek-Pandey/fleet-config-service/internal/domain"
)

const StateFileName = "applied.json"

type State struct {
	DeviceID   string          `json:"device_id"`
	DeviceType string          `json:"device_type"`
	Version    int             `json:"version"`
	ETag       string          `json:"etag"`
	AppliedAt  time.Time       `json:"applied_at"`
	Config     json.RawMessage `json:"config"`
}

type Store interface {
	Load(context.Context, string) (State, bool, error)
	Save(context.Context, State) error
}

type FileStore struct {
	Dir string
}

func (s FileStore) Load(ctx context.Context, deviceID string) (State, bool, error) {
	if err := ctx.Err(); err != nil {
		return State{}, false, err
	}
	if s.Dir == "" {
		return State{}, false, fmt.Errorf("state directory must not be empty")
	}
	path := filepath.Join(s.Dir, StateFileName)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return State{}, false, nil
	}
	if err != nil {
		return State{}, false, fmt.Errorf("read agent state %q: %w", path, err)
	}

	var state State
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&state); err != nil {
		return State{}, false, fmt.Errorf("decode agent state %q: %w", path, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			err = fmt.Errorf("unexpected trailing JSON value")
		}
		return State{}, false, fmt.Errorf("decode agent state %q: %w", path, err)
	}
	if state.DeviceID != deviceID {
		return State{}, false, fmt.Errorf("agent state identity mismatch: stored device_id %q does not match configured device_id %q", state.DeviceID, deviceID)
	}
	if err := validateState(state); err != nil {
		return State{}, false, fmt.Errorf("invalid agent state %q: %w", path, err)
	}
	canonical, fields := domain.ParseAndValidate(state.DeviceType, state.Config)
	if len(fields) != 0 {
		return State{}, false, fmt.Errorf("invalid persisted config: %s", formatFieldErrors(fields))
	}
	state.Config = canonical
	return state, true, nil
}

func (s FileStore) Save(ctx context.Context, state State) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.Dir == "" {
		return fmt.Errorf("state directory must not be empty")
	}
	if err := validateState(state); err != nil {
		return fmt.Errorf("cannot save invalid agent state: %w", err)
	}
	state.AppliedAt = state.AppliedAt.UTC()
	canonical, fields := domain.ParseAndValidate(state.DeviceType, state.Config)
	if len(fields) != 0 {
		return fmt.Errorf("cannot save invalid persisted config: %s", formatFieldErrors(fields))
	}
	state.Config = canonical
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode agent state: %w", err)
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("create agent state directory %q: %w", s.Dir, err)
	}

	temp, err := os.CreateTemp(s.Dir, ".applied-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary agent state: %w", err)
	}
	tempPath := temp.Name()
	renamed := false
	defer func() {
		if !renamed {
			_ = os.Remove(tempPath)
		}
	}()

	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("set temporary agent state permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write temporary agent state: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync temporary agent state: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temporary agent state: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	target := filepath.Join(s.Dir, StateFileName)
	if err := os.Rename(tempPath, target); err != nil {
		return fmt.Errorf("replace agent state %q: %w", target, err)
	}
	renamed = true

	directory, err := os.Open(s.Dir)
	if err != nil {
		return fmt.Errorf("open agent state directory for sync: %w", err)
	}
	if err := directory.Sync(); err != nil {
		_ = directory.Close()
		return fmt.Errorf("sync agent state directory: %w", err)
	}
	if err := directory.Close(); err != nil {
		return fmt.Errorf("close agent state directory: %w", err)
	}
	return nil
}

func validateState(state State) error {
	if !validDeviceID(state.DeviceID) {
		return fmt.Errorf("invalid device_id %q", state.DeviceID)
	}
	if !domain.IsValidDeviceType(state.DeviceType) {
		return fmt.Errorf("unknown device_type %q", state.DeviceType)
	}
	if state.Version < 1 {
		return fmt.Errorf("version must be positive")
	}
	if state.ETag != strconv.Quote(strconv.Itoa(state.Version)) {
		return fmt.Errorf("etag %q does not match version %d", state.ETag, state.Version)
	}
	if state.AppliedAt.IsZero() {
		return fmt.Errorf("applied_at is required")
	}
	if len(state.Config) == 0 {
		return fmt.Errorf("config is required")
	}
	return nil
}

func formatFieldErrors(fields []domain.FieldError) string {
	result := ""
	for index, field := range fields {
		if index > 0 {
			result += "; "
		}
		if field.Field == "" {
			result += field.Message
		} else {
			result += field.Field + ": " + field.Message
		}
	}
	return result
}
