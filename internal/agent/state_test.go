package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestFileStoreRoundTripAndAtomicSave(t *testing.T) {
	dir := t.TempDir()
	store := FileStore{Dir: dir}
	state := testState("cam-01", 7)
	state.AppliedAt = state.AppliedAt.In(time.FixedZone("local", 3600))
	if err := store.Save(context.Background(), state); err != nil {
		t.Fatal(err)
	}

	loaded, ok, err := store.Load(context.Background(), "cam-01")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || loaded.DeviceID != state.DeviceID || loaded.DeviceType != state.DeviceType ||
		loaded.Version != state.Version || loaded.ETag != state.ETag || loaded.AppliedAt.Location() != time.UTC ||
		!loaded.AppliedAt.Equal(state.AppliedAt) ||
		string(loaded.Config) != string(state.Config) {
		t.Fatalf("round-trip mismatch: ok=%v state=%+v", ok, loaded)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != StateFileName {
		t.Fatalf("unexpected files after atomic save: %v", entries)
	}
}

func TestFileStoreLoadErrorsAndMissing(t *testing.T) {
	tests := []struct {
		name, content, wantError string
		deviceID                 string
	}{
		{name: "truncated JSON", content: `{"device_id":`, wantError: "decode agent state", deviceID: "cam-01"},
		{name: "corrupt JSON", content: "not json", wantError: "decode agent state", deviceID: "cam-01"},
		{name: "wrong identity", content: mustMarshal(testState("cam-02", 7)), wantError: "identity mismatch", deviceID: "cam-01"},
		{name: "unknown type", content: `{"device_id":"cam-01","device_type":"drone","version":1,"etag":"\"1\"","applied_at":"2026-01-01T00:00:00Z","config":{}}`, wantError: "unknown device_type", deviceID: "cam-01"},
		{name: "invalid persisted config", content: mustMarshal(func() State {
			state := testState("cam-01", 7)
			state.Config = json.RawMessage(`{"capture_interval_s":1}`)
			return state
		}()), wantError: "invalid persisted config", deviceID: "cam-01"},
		{name: "unknown state field", content: `{"device_id":"cam-01","unexpected":true}`, wantError: "decode agent state", deviceID: "cam-01"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, StateFileName), []byte(test.content), 0o600); err != nil {
				t.Fatal(err)
			}
			state, ok, err := (FileStore{Dir: dir}).Load(context.Background(), test.deviceID)
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("expected error containing %q, got %v", test.wantError, err)
			}
			if ok || !isZeroState(state) {
				t.Fatalf("error result must be missing state: ok=%v state=%+v", ok, state)
			}
		})
	}

	state, ok, err := (FileStore{Dir: t.TempDir()}).Load(context.Background(), "cam-01")
	if err != nil || ok || !isZeroState(state) {
		t.Fatalf("missing file must return false without error, got state=%+v ok=%v err=%v", state, ok, err)
	}
}

func TestFileStoreSaveUnwritablePathAndNeverPanics(t *testing.T) {
	parent := t.TempDir()
	notDirectory := filepath.Join(parent, "not-a-directory")
	if err := os.WriteFile(notDirectory, []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := FileStore{Dir: filepath.Join(notDirectory, "state")}
	if err := store.Save(context.Background(), testState("cam-01", 7)); err == nil {
		t.Fatal("expected save to fail for a path beneath a regular file")
	}
	if _, err := os.Stat(store.Dir); err == nil {
		t.Fatal("invalid state directory unexpectedly exists")
	}

	unwritable := filepath.Join(parent, "unwritable")
	if err := os.Mkdir(unwritable, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(unwritable, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(unwritable, 0o700)
	err := (FileStore{Dir: unwritable}).Save(context.Background(), testState("cam-01", 7))
	if err == nil {
		t.Skip("process can write to a directory without write permission")
	}
}

func TestFileStoreRejectsCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	store := FileStore{Dir: t.TempDir()}
	if _, _, err := store.Load(ctx, "cam-01"); err == nil {
		t.Fatal("Load accepted a cancelled context")
	}
	if err := store.Save(ctx, testState("cam-01", 7)); err == nil {
		t.Fatal("Save accepted a cancelled context")
	}
}

func testState(deviceID string, version int) State {
	return State{
		DeviceID:   deviceID,
		DeviceType: "camera",
		Version:    version,
		ETag:       `"` + strconv.Itoa(version) + `"`,
		AppliedAt:  time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC),
		Config:     json.RawMessage(`{"capture_interval_s":30,"light_mode":"auto","upload_bandwidth_kbps":512,"night_mode":{"enabled":true,"start":"22:00","end":"05:00"}}`),
	}
}

func isZeroState(state State) bool {
	return state.DeviceID == "" && state.DeviceType == "" && state.Version == 0 &&
		state.ETag == "" && state.AppliedAt.IsZero() && len(state.Config) == 0
}

func mustMarshal(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(data)
}
