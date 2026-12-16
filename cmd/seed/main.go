package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

const readinessRetryDelay = 250 * time.Millisecond

type problem struct {
	Code string `json:"code"`
}

func main() {
	os.Exit(run())
}

func run() int {
	apiURL := strings.TrimRight(os.Getenv("FLEET_API_URL"), "/")
	if apiURL == "" {
		fmt.Fprintln(os.Stderr, "seed: FLEET_API_URL is required")
		return 1
	}

	timeoutText := os.Getenv("FLEET_SEED_TIMEOUT")
	if timeoutText == "" {
		timeoutText = "90s"
	}
	timeout, err := time.ParseDuration(timeoutText)
	if err != nil || timeout <= 0 {
		fmt.Fprintf(os.Stderr, "seed: invalid FLEET_SEED_TIMEOUT %q: must be a positive duration\n", timeoutText)
		return 1
	}

	client := &http.Client{Timeout: 10 * time.Second}
	if err := seed(client, apiURL, timeout, readinessRetryDelay); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		return 1
	}
	return 0
}

func seed(client *http.Client, apiURL string, timeout, retryDelay time.Duration) error {
	log.Printf("seed waiting for API at %s", apiURL)
	deadline := time.Now().Add(timeout)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL+"/readyz", nil)
		if err != nil {
			cancel()
			return fmt.Errorf("create readiness request: %w", err)
		}
		resp, err := client.Do(req)
		cancel()
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				log.Printf("seed API is ready")
				break
			}
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("API never became ready within %s", timeout)
		}
		time.Sleep(retryDelay)
	}

	site := map[string]any{
		"id": "offshore-1", "name": "Offshore Platform 1", "timezone": "Europe/Oslo",
	}
	status, err := create(client, apiURL+"/api/v1/sites", site)
	if err != nil {
		return err
	}
	if status == http.StatusCreated {
		log.Printf("seed created site=offshore-1")
	} else {
		log.Printf("seed site=offshore-1 already exists")
	}

	devices := []struct {
		id   string
		name string
		typ  string
	}{
		{id: "cam-01", name: "Cam 01", typ: "camera"},
		{id: "cam-02", name: "Cam 02", typ: "camera"},
		{id: "sensor-01", name: "Sensor 01", typ: "sensor"},
	}
	for _, device := range devices {
		body := map[string]any{"id": device.id, "name": device.name, "type": device.typ}
		status, err = create(client, apiURL+"/api/v1/sites/offshore-1/devices", body)
		if err != nil {
			return err
		}
		if status == http.StatusCreated {
			log.Printf("seed created device=%s type=%s", device.id, device.typ)
		} else {
			log.Printf("seed device=%s already exists", device.id)
		}
	}
	return nil
}

func create(client *http.Client, url string, body any) (int, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return 0, fmt.Errorf("encode seed request: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return 0, fmt.Errorf("create seed request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User", "seed")

	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("seed POST %s failed: %w", url, err)
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("read seed response for %s: %w", url, err)
	}
	if resp.StatusCode == http.StatusCreated {
		return resp.StatusCode, nil
	}
	if resp.StatusCode == http.StatusConflict {
		var responseProblem problem
		if json.Unmarshal(responseBody, &responseProblem) == nil && responseProblem.Code == "already_exists" {
			return resp.StatusCode, nil
		}
	}
	return resp.StatusCode, fmt.Errorf("unexpected status %d from POST %s: %s", resp.StatusCode, url, strings.TrimSpace(string(responseBody)))
}
