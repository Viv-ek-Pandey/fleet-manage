package agent

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunHappyPathAndUnchanged304(t *testing.T) {
	dir := t.TempDir()
	var requests atomic.Int32
	var savedBefore304 []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/api/v1/devices/cam-01/config" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.RawQuery != "" {
			t.Errorf("unexpected query without long polling: %q", r.URL.RawQuery)
		}
		switch requests.Load() {
		case 1:
			if got := r.Header.Get("If-None-Match"); got != "" {
				t.Errorf("first If-None-Match = %q", got)
			}
			writeVersionResponse(w, "cam-01", 1, "camera", cameraConfig)
		case 2:
			if got := r.Header.Get("If-None-Match"); got != `"1"` {
				t.Errorf("second If-None-Match = %q", got)
			}
			var err error
			savedBefore304, err = os.ReadFile(filepath.Join(dir, StateFileName))
			if err != nil {
				t.Errorf("read applied state before 304: %v", err)
			}
			w.Header().Set("ETag", `"1"`)
			w.Header().Set("X-Device-Type", "camera")
			w.WriteHeader(http.StatusNotModified)
		default:
			t.Errorf("unexpected request %d", requests.Load())
		}
	}))
	defer server.Close()

	before, err := os.ReadFile(filepath.Join(dir, StateFileName))
	if !os.IsNotExist(err) || len(before) != 0 {
		t.Fatalf("state unexpectedly exists: %v", err)
	}
	logOutput := runWithServer(t, server.URL, dir, 2)
	after, err := os.ReadFile(filepath.Join(dir, StateFileName))
	if err != nil {
		t.Fatal(err)
	}
	state, found, err := (FileStore{Dir: dir}).Load(context.Background(), "cam-01")
	if err != nil || !found || state.Version != 1 {
		t.Fatalf("state after 304 = %+v, found=%v err=%v", state, found, err)
	}
	if requests.Load() != 2 || strings.Count(logOutput, `"msg":"applied"`) != 1 ||
		string(after) != string(savedBefore304) {
		t.Fatalf("requests=%d logs=%s", requests.Load(), logOutput)
	}
}

func TestRunAppliesChangedVersionOnce(t *testing.T) {
	dir := t.TempDir()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			writeVersionResponse(w, "cam-01", 1, "camera", cameraConfig)
			return
		}
		if got := r.Header.Get("If-None-Match"); got != `"1"` {
			t.Errorf("If-None-Match = %q, want v1", got)
		}
		writeVersionResponse(w, "cam-01", 2, "camera", cameraConfig)
	}))
	defer server.Close()

	logOutput := runWithServer(t, server.URL, dir, 2)
	state, found, err := (FileStore{Dir: dir}).Load(context.Background(), "cam-01")
	if err != nil || !found || state.Version != 2 {
		t.Fatalf("state after version change = %+v, found=%v err=%v", state, found, err)
	}
	if strings.Count(logOutput, `"msg":"applied"`) != 2 {
		t.Fatalf("applied logs should be one per version: %s", logOutput)
	}
}

func TestRunOutageBackoffAndRecovery(t *testing.T) {
	dir := t.TempDir()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch requests.Add(1) {
		case 1:
			w.Header().Set("Connection", "close")
			w.WriteHeader(http.StatusServiceUnavailable)
		case 2:
			hijacker, ok := w.(http.Hijacker)
			if !ok {
				t.Error("response writer does not support hijacking")
				return
			}
			conn, _, err := hijacker.Hijack()
			if err != nil {
				t.Errorf("hijack request: %v", err)
				return
			}
			_ = conn.Close()
		case 3:
			writeVersionResponse(w, "cam-01", 2, "camera", cameraConfig)
		default:
			t.Errorf("unexpected request %d", requests.Load())
		}
	}))
	defer server.Close()

	delays := runWithServerAndDelays(t, server.URL, dir, 3)
	if len(delays) != 3 {
		t.Fatalf("recorded delays = %v", delays)
	}
	if delays[0] < MinimumDelay || delays[1] < delays[0] || delays[2] <= 0 ||
		delays[0] > 4*time.Second || delays[1] > 4*time.Second {
		t.Fatalf("backoff did not grow within floor/cap: %v", delays)
	}
	state, found, err := (FileStore{Dir: dir}).Load(context.Background(), "cam-01")
	if err != nil || !found || state.Version != 2 {
		t.Fatalf("recovered state = %+v, found=%v err=%v", state, found, err)
	}
}

func TestRunRestartsFromPersistedStateWhileOffline(t *testing.T) {
	dir := t.TempDir()
	store := FileStore{Dir: dir}
	if err := store.Save(context.Background(), testState("cam-01", 7)); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.NotFoundHandler())
	url := server.URL
	server.Close()

	var logs strings.Builder
	delays := &recordingSleeper{cancelAfter: 2}
	ctx, cancel := context.WithCancel(context.Background())
	delays.cancel = cancel
	err := Run(ctx, testDependencies(url, dir, delays, &logs))
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), `"msg":"current config"`) ||
		!strings.Contains(logs.String(), `"version":7`) {
		t.Fatalf("persisted config was not reported on startup: %s", logs.String())
	}
	if len(delays.delays) != 2 || delays.delays[1] < delays.delays[0] {
		t.Fatalf("offline retries did not back off: %v", delays.delays)
	}
}

func TestRunRemembersRejectedETagAndRecovers(t *testing.T) {
	dir := t.TempDir()
	store := FileStore{Dir: dir}
	initial := testState("cam-01", 1)
	if err := store.Save(context.Background(), initial); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	var fileUnchangedOn304 atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch requests.Add(1) {
		case 1:
			writeVersionResponse(w, "cam-01", 2, "camera", `{"capture_interval_s":2}`)
		case 2:
			if got := r.Header.Get("If-None-Match"); got != `"2"` {
				t.Errorf("rejected If-None-Match = %q, want v2", got)
			}
			persisted, found, err := store.Load(r.Context(), "cam-01")
			fileUnchangedOn304.Store(err == nil && found && persisted.Version == 1)
			w.Header().Set("ETag", `"2"`)
			w.Header().Set("X-Device-Type", "camera")
			w.WriteHeader(http.StatusNotModified)
		case 3:
			if got := r.Header.Get("If-None-Match"); got != `"2"` {
				t.Errorf("rejected ETag was not retained: %q", got)
			}
			writeVersionResponse(w, "cam-01", 3, "camera", cameraConfig)
		default:
			t.Errorf("unexpected request %d", requests.Load())
		}
	}))
	defer server.Close()

	logOutput := runWithServer(t, server.URL, dir, 3)
	state, found, err := store.Load(context.Background(), "cam-01")
	if err != nil || !found || state.Version != 3 || !fileUnchangedOn304.Load() {
		t.Fatalf("state/rejected ETag lifecycle: state=%+v found=%v unchanged=%v err=%v",
			state, found, fileUnchangedOn304.Load(), err)
	}
	if !strings.Contains(logOutput, `"msg":"rejected"`) ||
		strings.Count(logOutput, `"msg":"applied"`) != 1 {
		t.Fatalf("missing rejection or unexpected applies: %s", logOutput)
	}
}

func TestRunTypeMismatchesRetryAtMaximumAndPreserveState(t *testing.T) {
	tests := []struct {
		name   string
		status int
		typ    string
		body   []byte
		max    bool
	}{
		{"wrong type on 200", http.StatusOK, "sensor", versionBody("cam-01", 8, cameraConfig), true},
		{"wrong type on 304", http.StatusNotModified, "sensor", nil, true},
		{"missing type on 304", http.StatusNotModified, "", nil, true},
		{"missing type on 200", http.StatusOK, "", versionBody("cam-01", 8, cameraConfig), true},
		{"wrong device ID", http.StatusOK, "camera", versionBody("cam-02", 8, cameraConfig), false},
		{"etag disagrees with version", http.StatusOK, "camera", versionBody("cam-01", 8, cameraConfig), false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			store := FileStore{Dir: dir}
			if err := store.Save(context.Background(), testState("cam-01", 7)); err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("ETag", `"8"`)
				if test.typ != "" {
					w.Header().Set("X-Device-Type", test.typ)
				}
				if test.status == http.StatusOK {
					if test.name == "etag disagrees with version" {
						w.Header().Set("ETag", `"9"`)
					}
					_, _ = w.Write(test.body)
					return
				}
				w.WriteHeader(test.status)
			}))
			defer server.Close()

			delays := runWithServerAndDelays(t, server.URL, dir, 2)
			wantDelay := time.Second + 100*time.Millisecond
			if test.max {
				wantDelay = 4 * time.Second
			}
			if len(delays) != 2 || delays[0] != wantDelay || delays[1] != wantDelay {
				t.Fatalf("mismatch retry delays = %v, want maximum backoff", delays)
			}
			state, found, err := store.Load(context.Background(), "cam-01")
			if err != nil || !found || state.Version != 7 || calls.Load() != 2 {
				t.Fatalf("bad response changed state: state=%+v found=%v calls=%d err=%v",
					state, found, calls.Load(), err)
			}
		})
	}
}

func TestRunCancelsSlowRequestPromptly(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	deps := testDependencies(server.URL, t.TempDir(), &recordingSleeper{}, io.Discard)
	done := make(chan error, 1)
	go func() { done <- Run(ctx, deps) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("request did not start")
	}
	start := time.Now()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
		if time.Since(start) >= time.Second {
			t.Fatalf("Run took too long to cancel: %s", time.Since(start))
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not return promptly after cancellation")
	}
}

func TestHTTPClientWaitQueryTimeoutAndBodyLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("wait"); got != "2" {
			t.Errorf("wait query = %q", got)
		}
		w.Header().Set("ETag", `"1"`)
		w.Header().Set("X-Device-Type", "camera")
		_, _ = io.WriteString(w, `{"device_id":"cam-01","version":1,"config":{}}`+strings.Repeat(" ", maxResponseBody+20))
	}))
	defer server.Close()

	config := testConfig(server.URL, t.TempDir())
	config.Wait = 2
	response := NewHTTPClient(config).Fetch(context.Background(), nil, nil)
	if response.TransportError || response.StatusCode != http.StatusOK || len(response.Body) > 2 {
		t.Fatalf("oversized response was not bounded/rejected: %+v bodylen=%d", response, len(response.Body))
	}

	slowServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer slowServer.Close()
	config = testConfig(slowServer.URL, t.TempDir())
	config.Wait = 1
	config.HTTPTimeout = 20 * time.Millisecond
	started := time.Now()
	response = NewHTTPClient(config).Fetch(context.Background(), nil, nil)
	elapsed := time.Since(started)
	if !response.TransportError || elapsed < 900*time.Millisecond || elapsed > 2*time.Second {
		t.Fatalf("request timeout did not include wait duration: elapsed=%s response=%+v", elapsed, response)
	}
}

func runWithServer(t *testing.T, apiURL, stateDir string, iterations int) string {
	t.Helper()
	var logs strings.Builder
	sleeper := &recordingSleeper{cancelAfter: iterations}
	ctx, cancel := context.WithCancel(context.Background())
	sleeper.cancel = cancel
	if err := Run(ctx, testDependencies(apiURL, stateDir, sleeper, &logs)); err != nil {
		t.Fatal(err)
	}
	cancel()
	return logs.String()
}

func runWithServerAndDelays(t *testing.T, apiURL, stateDir string, iterations int) []time.Duration {
	t.Helper()
	var logs strings.Builder
	sleeper := &recordingSleeper{cancelAfter: iterations}
	ctx, cancel := context.WithCancel(context.Background())
	sleeper.cancel = cancel
	if err := Run(ctx, testDependencies(apiURL, stateDir, sleeper, &logs)); err != nil {
		t.Fatal(err)
	}
	cancel()
	return append([]time.Duration(nil), sleeper.delays...)
}

func testDependencies(apiURL, stateDir string, sleeper *recordingSleeper, output io.Writer) Dependencies {
	if output == nil {
		output = io.Discard
	}
	return Dependencies{
		Config:  testConfig(apiURL, stateDir),
		Fetcher: NewHTTPClient(testConfig(apiURL, stateDir)),
		Store:   FileStore{Dir: stateDir},
		Logger:  slog.New(slog.NewJSONHandler(output, nil)),
		Random:  maxRandom{},
		Sleeper: sleeper,
		Now:     func() time.Time { return time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC) },
	}
}

func testConfig(apiURL, stateDir string) Config {
	return Config{
		APIURL:       apiURL,
		DeviceID:     "cam-01",
		StateDir:     stateDir,
		PollInterval: time.Second,
		BackoffBase:  time.Second,
		BackoffMax:   4 * time.Second,
		HTTPTimeout:  time.Second,
	}
}

func writeVersionResponse(w http.ResponseWriter, deviceID string, version int, deviceType, config string) {
	w.Header().Set("ETag", strconv.Quote(strconv.Itoa(version)))
	w.Header().Set("X-Device-Type", deviceType)
	_, _ = w.Write(versionBody(deviceID, version, config))
}

type maxRandom struct{}

func (maxRandom) Int63n(n int64) int64 {
	if n <= 0 {
		return 0
	}
	return n - 1
}

type recordingSleeper struct {
	delays      []time.Duration
	cancelAfter int
	cancel      context.CancelFunc
}

func (s *recordingSleeper) Wait(ctx context.Context, delay time.Duration) error {
	s.delays = append(s.delays, delay)
	if s.cancelAfter > 0 && len(s.delays) >= s.cancelAfter && s.cancel != nil {
		s.cancel()
	}
	return ctx.Err()
}
