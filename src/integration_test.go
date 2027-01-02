package src_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/RobertCXC/FaCai/src/internal/api"
	"github.com/RobertCXC/FaCai/src/internal/config"
	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/market"
	"github.com/RobertCXC/FaCai/src/internal/screener"
)

type blockingIntegrationProvider struct {
	gate    chan struct{}
	started chan struct{}
	once    sync.Once
}

func (p *blockingIntegrationProvider) FetchAShareSnapshots(ctx context.Context, _ float64, _ bool) ([]screener.AShareCandidate, string, error) {
	p.once.Do(func() {
		if p.started != nil {
			close(p.started)
		}
	})
	if p.gate != nil {
		select {
		case <-p.gate:
		case <-ctx.Done():
			return nil, "", ctx.Err()
		}
	}
	closeP := 25.0
	chg := 3.5
	amp := 4.2
	turn := 2.8
	volR := 1.9
	amt := 8e8
	mcap := 2e10
	fmcap := 1.6e10
	p60 := 18.0
	p52 := 45.0
	ld := 20180101
	volHand := 50000.0
	return []screener.AShareCandidate{
		{
			Code:          "600519",
			TXSymbol:      "sh600519",
			EMSecID:       "1.600519",
			Name:          "测试龙头",
			Board:         "沪主板",
			Industry:      "白酒",
			Close:         &closeP,
			ChangePct:     &chg,
			AmplitudePct:  &amp,
			VolumeHand:    &volHand,
			AmountYuan:    &amt,
			TurnoverPct:   &turn,
			VolRatio:      &volR,
			MCapYuan:      &mcap,
			FloatMCapYuan: &fmcap,
			Perf60D:       &p60,
			Perf52W:       &p52,
			ListDate:      &ld,
		},
	}, "integration-stub", nil
}

func (p *blockingIntegrationProvider) FetchAShareDaily(_ context.Context, _ string, limit int, _ bool) ([]screener.Bar, string, error) {
	if limit <= 0 {
		limit = 260
	}
	bars := make([]screener.Bar, limit)
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range limit {
		px := 10.0 + float64(i)*0.06
		vol := 10000.0
		if i == limit-1 {
			vol = 35000.0
		}
		bars[i] = screener.Bar{
			Date:   base.AddDate(0, 0, i).Format("2006-01-02"),
			Open:   px - 0.1,
			High:   px + 0.2,
			Low:    px - 0.2,
			Close:  px,
			Volume: vol,
			Amount: 8e8,
		}
	}
	return bars, "integration-stub", nil
}

func (p *blockingIntegrationProvider) FetchUSSnapshots(_ context.Context, _ string, _ int) ([]screener.USCandidate, string, error) {
	return nil, "integration-stub", nil
}

func (p *blockingIntegrationProvider) FetchUSDailyBatch(_ context.Context, _ []string, _ string, _ int) (map[string][]screener.Bar, string, error) {
	return map[string][]screener.Bar{}, "integration-stub", nil
}

func TestIntegrationSQLiteWALTokenCORSSingleSlotSSEAndExport(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "wal_e2e.db")
	database, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	var journalMode string
	if err := database.Read.QueryRowContext(ctx, "PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		t.Fatalf("check journal_mode: %v", err)
	}
	if strings.ToLower(journalMode) != "wal" {
		t.Fatalf("expected WAL journal mode, got %q", journalMode)
	}

	token, err := api.GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}

	prov := &blockingIntegrationProvider{
		gate:    make(chan struct{}),
		started: make(chan struct{}),
	}
	sh, _ := time.LoadLocation("Asia/Shanghai")
	tm := api.NewTaskManager(ctx, database, prov, sh)

	handler := api.NewHandler(api.Options{
		Mode:           config.ModeDesktop,
		RootCtx:        ctx,
		DB:             database,
		Market:         market.NewClient(market.ClientOptions{ConceptsStore: database, AShareDailyStore: database, StockLookupStore: database}),
		TaskManager:    tm,
		Token:          token,
		AllowedOrigins: []string{"http://wails.localhost"},
	})
	ts := httptest.NewServer(handler)
	defer ts.Close()

	// 1. Token authentication: missing token -> 401; valid X-App-Token -> 200.
	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /api/health = %d, want 401", resp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
	req.Header.Set("X-App-Token", token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("authenticated /api/health = %d, want 200", resp.StatusCode)
	}

	// 2. CORS validation: disallowed origin -> 403; allowed origin preflight -> 204.
	badOriginReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
	badOriginReq.Header.Set("Origin", "https://evil.example")
	badOriginReq.Header.Set("X-App-Token", token)
	resp, err = http.DefaultClient.Do(badOriginReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("disallowed origin status = %d, want 403", resp.StatusCode)
	}

	preflightReq, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/runs", nil)
	preflightReq.Header.Set("Origin", "http://wails.localhost")
	resp, err = http.DefaultClient.Do(preflightReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Access-Control-Allow-Origin") != "http://wails.localhost" {
		t.Fatalf("unexpected CORS preflight: status=%d ACAO=%q", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
	}

	// 3. Seed theme from test/integration/import_fixture.json via HTTP import endpoint.
	fixtureRaw, err := os.ReadFile(filepath.Join("..", "test", "integration", "import_fixture.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	impBody, _ := json.Marshal(map[string]any{
		"content": string(fixtureRaw),
		"market":  "ashare",
		"format":  "json",
		"dry_run": false,
	})
	impReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/themes/import", bytes.NewReader(impBody))
	impReq.Header.Set("Content-Type", "application/json")
	impReq.Header.Set("X-App-Token", token)
	impResp, err := http.DefaultClient.Do(impReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = impResp.Body.Close()
	if impResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/themes/import status=%d", impResp.StatusCode)
	}

	// 4. Start first screening task -> 202, second concurrent task -> 409 Conflict.
	createReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/runs", strings.NewReader(`{"market":"ashare","ashare_params":{"strategy":"livermore","min_avg_amount":0.1,"min_mcap":10,"clean_chart_filter":false}}`))
	createReq.Header.Set("Content-Type", "application/json")
	createReq.Header.Set("X-App-Token", token)
	resp, err = http.DefaultClient.Do(createReq)
	if err != nil {
		t.Fatal(err)
	}
	var started api.TaskStatus
	if err := json.NewDecoder(resp.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted || started.TaskID == "" {
		t.Fatalf("POST /api/runs status=%d task=%+v", resp.StatusCode, started)
	}

	<-prov.started

	conflictReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/runs", strings.NewReader(`{"market":"ashare","ashare_params":{"strategy":"stage2"}}`))
	conflictReq.Header.Set("Content-Type", "application/json")
	conflictReq.Header.Set("X-App-Token", token)
	resp, err = http.DefaultClient.Do(conflictReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("concurrent POST /api/runs = %d, want 409", resp.StatusCode)
	}

	// 5. SSE auth & streaming completion via ?token=.
	unauthSSE, err := http.Get(fmt.Sprintf("%s/api/tasks/%s/events", ts.URL, started.TaskID))
	if err != nil {
		t.Fatal(err)
	}
	_ = unauthSSE.Body.Close()
	if unauthSSE.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated SSE = %d, want 401", unauthSSE.StatusCode)
	}

	sseResp, err := http.Get(fmt.Sprintf("%s/api/tasks/%s/events?token=%s", ts.URL, started.TaskID, token))
	if err != nil {
		t.Fatal(err)
	}
	close(prov.gate)

	var finalTask api.TaskStatus
	scanner := bufio.NewScanner(sseResp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &finalTask); err != nil {
				t.Fatalf("unmarshal SSE event: %v", err)
			}
		}
	}
	_ = sseResp.Body.Close()
	tm.Wait()

	if finalTask.Status != "completed" || finalTask.RunID == nil {
		t.Fatalf("expected completed SSE task with RunID, got %+v", finalTask)
	}

	// 6. CSV export carries UTF-8 BOM, persisted run row, and imported user theme enrichment.
	expReq, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/runs/%d/export?format=csv", ts.URL, *finalTask.RunID), nil)
	expReq.Header.Set("X-App-Token", token)
	expResp, err := http.DefaultClient.Do(expReq)
	if err != nil {
		t.Fatal(err)
	}
	csvBytes, _ := io.ReadAll(expResp.Body)
	_ = expResp.Body.Close()
	if expResp.StatusCode != http.StatusOK {
		t.Fatalf("CSV export status = %d", expResp.StatusCode)
	}
	if !bytes.HasPrefix(csvBytes, []byte{0xef, 0xbb, 0xbf}) {
		t.Fatalf("expected UTF-8 BOM prefix in exported CSV")
	}
	if !strings.Contains(string(csvBytes), "600519") || !strings.Contains(string(csvBytes), "商业航天") {
		t.Fatalf("expected 600519 and 商业航天 in exported CSV, got %q", string(csvBytes))
	}
}
