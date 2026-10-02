package browser

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestSnakeTelemetry opens the carrier page in visitor mode (no ?ws=) in
// headless Chrome, waits up to 20 s, and checks that the game telemetry
// POST /api/score actually reached the relay (leaderboard non-empty).
// Run: go test -run TestSnakeTelemetry -v -timeout 120s ./browser/  (relay on :8100)
func TestSnakeTelemetry(t *testing.T) {
	const base = "http://127.0.0.1:8100"

	mgr, err := NewManager(context.Background(), Config{Headless: true})
	if err != nil {
		t.Skipf("no system chrome / playwright: %v", err)
	}
	defer mgr.Close()

	_, cleanup, err := openStealthedPage(mgr, base+"/play.html")
	if err != nil {
		t.Fatalf("open page: %v", err)
	}
	defer cleanup()

	// visitor mode: game autoplays, carrier absent (no ?ws=)
	deadline := time.Now().Add(20 * time.Second)
	for {
		body, st, err := fetch(base + "/api/score")
		if err == nil && st == 200 {
			var out struct {
				Top []int `json:"top"`
			}
			if json.Unmarshal([]byte(body), &out) == nil && len(out.Top) > 0 {
				t.Logf("telemetry received: %s", body)
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no /api/score telemetry within 20 s (leaderboard=%q)", body)
		}
		time.Sleep(1000 * time.Millisecond)
	}
}

func fetch(url string) (string, int, error) {
	resp, err := http.Get(url)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", resp.StatusCode, err
	}
	return strings.TrimSpace(string(b)), resp.StatusCode, nil
}
