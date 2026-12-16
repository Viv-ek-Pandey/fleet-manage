package platform

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestRunDrainsBeforeClosingDatabase(t *testing.T) {
	reservation, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := reservation.Addr().String()
	if err := reservation.Close(); err != nil {
		t.Fatal(err)
	}

	app, err := NewApp(context.Background(), Config{
		HTTPAddr:        address,
		DBPath:          filepath.Join(t.TempDir(), "fleet.db"),
		ShutdownTimeout: time.Second,
	}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	runResult := make(chan error, 1)
	go func() { runResult <- app.Run(ctx) }()
	defer cancel()

	deadline := time.Now().Add(2 * time.Second)
	for {
		connection, dialErr := net.DialTimeout("tcp", address, 25*time.Millisecond)
		if dialErr == nil {
			_ = connection.Close()
			break
		}
		select {
		case runErr := <-runResult:
			t.Fatalf("server exited before listening: %v", runErr)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start listening: %v", dialErr)
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()
	select {
	case err := <-runResult:
		if err != nil {
			t.Fatalf("run server: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not stop within the shutdown timeout")
	}

	response := httptest.NewRecorder()
	app.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz after shutdown = %d, want 503", response.Code)
	}
	if err := app.Database().PingContext(context.Background()); err == nil {
		t.Fatal("database remained open after shutdown")
	}
}
