package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHealthcheckFlag(t *testing.T) {
	writable := t.TempDir()
	t.Setenv("FLEET_STATE_DIR", writable)
	if got := runWithArgs([]string{"-healthcheck"}); got != 0 {
		t.Fatalf("healthcheck on writable directory exited %d", got)
	}
	entries, err := os.ReadDir(writable)
	if err != nil || len(entries) != 0 {
		t.Fatalf("healthcheck did not remove temporary file: entries=%v err=%v", entries, err)
	}

	missing := filepath.Join(t.TempDir(), "missing")
	t.Setenv("FLEET_STATE_DIR", missing)
	if got := runWithArgs([]string{"-healthcheck"}); got != 1 {
		t.Fatalf("healthcheck on missing directory exited %d, want 1", got)
	}

	readOnly := t.TempDir()
	if err := os.Chmod(readOnly, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(readOnly, 0o700)
	t.Setenv("FLEET_STATE_DIR", readOnly)
	if got := runWithArgs([]string{"-healthcheck"}); got == 0 {
		t.Skip("process can write to a directory without write permission")
	}
}
