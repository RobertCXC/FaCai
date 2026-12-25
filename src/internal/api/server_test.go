package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RobertCXC/FaCai/src/internal/config"
	"github.com/RobertCXC/FaCai/src/internal/db"
)

func TestDesktopAuthCORSAndSSE(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	token, err := GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	handler := NewHandler(Options{
		Mode:           config.ModeDesktop,
		DB:             database,
		Token:          token,
		AllowedOrigins: []string{"http://wails.localhost", "wails://wails"},
	})
	ts := httptest.NewServer(handler)
	defer ts.Close()

	// 1. Foreign origin rejected with 403.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
	req.Header.Set("Origin", "http://evil.example")
	req.Header.Set("X-App-Token", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin status=%d, want 403", resp.StatusCode)
	}

	// 2. Missing token rejected with 401.
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
	req.Header.Set("Origin", "http://wails.localhost")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token status=%d, want 401", resp.StatusCode)
	}

	// 3. Valid origin + token succeeds.
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
	req.Header.Set("Origin", "http://wails.localhost")
	req.Header.Set("X-App-Token", token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status=%d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "http://wails.localhost" {
		t.Fatalf("ACAO=%q, want http://wails.localhost", got)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" || body["sqlite_version"] == "" {
		t.Fatalf("unexpected health body: %v", body)
	}

	// 4. SSE streams 3 events using ?token=.
	sseReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/events/ping?token="+token, nil)
	sseReq.Header.Set("Origin", "http://wails.localhost")
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatal(err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("sse status=%d, want 200", sseResp.StatusCode)
	}
	if ct := sseResp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("sse Content-Type=%q", ct)
	}
	sc := bufio.NewScanner(sseResp.Body)
	events := 0
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "data: ") {
			events++
		}
	}
	if events != 3 {
		t.Fatalf("sse events=%d, want 3", events)
	}
}
