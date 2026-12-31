package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RobertCXC/FaCai/src/internal/config"
	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/market"
	"github.com/RobertCXC/FaCai/src/internal/screener"
)

type fakeMarketProvider struct {
	delay    time.Duration
	blockCh  chan struct{}
	usRows   []screener.USCandidate
	usBars   map[string][]screener.Bar
	cnRows   []screener.AShareCandidate
	cnBars   []screener.Bar
	snapErr  error
}

func (f *fakeMarketProvider) FetchAShareSnapshots(ctx context.Context, _ float64, _ bool) ([]screener.AShareCandidate, string, error) {
	if err := f.wait(ctx); err != nil {
		return nil, "", err
	}
	if f.snapErr != nil {
		return nil, "", f.snapErr
	}
	return f.cnRows, "fake-cn", nil
}

func (f *fakeMarketProvider) FetchAShareDaily(ctx context.Context, _ string, _ int, _ bool) ([]screener.Bar, string, error) {
	if err := f.wait(ctx); err != nil {
		return nil, "", err
	}
	return f.cnBars, "fake-cn", nil
}

func (f *fakeMarketProvider) FetchUSSnapshots(ctx context.Context, _ string, _ int) ([]screener.USCandidate, string, error) {
	if err := f.wait(ctx); err != nil {
		return nil, "", err
	}
	if f.snapErr != nil {
		return nil, "", f.snapErr
	}
	return f.usRows, "fake-us", nil
}

func (f *fakeMarketProvider) FetchUSDailyBatch(ctx context.Context, _ []string, _ string, _ int) (map[string][]screener.Bar, string, error) {
	if err := f.wait(ctx); err != nil {
		return nil, "", err
	}
	return f.usBars, "fake-us", nil
}

func (f *fakeMarketProvider) wait(ctx context.Context) error {
	if f.blockCh != nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-f.blockCh:
		}
	}
	if f.delay > 0 {
		t := time.NewTimer(f.delay)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	return ctx.Err()
}

func ptrF(v float64) *float64 { return &v }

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

	// 0. Unified CORS middleware answers OPTIONS preflight without per-route registration or token.
	optReq, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/runs", nil)
	optReq.Header.Set("Origin", "http://wails.localhost")
	optResp, err := http.DefaultClient.Do(optReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = optResp.Body.Close()
	if optResp.StatusCode != http.StatusNoContent {
		t.Fatalf("OPTIONS status=%d, want 204", optResp.StatusCode)
	}
	if got := optResp.Header.Get("Access-Control-Allow-Origin"); got != "http://wails.localhost" {
		t.Fatalf("OPTIONS ACAO=%q, want http://wails.localhost", got)
	}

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
	if body["status"] != "ok" || body["sqlite_version"] == "" || body["schema_version"] != float64(db.CurrentSchemaVersion) {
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

func TestP0StrategiesRunsSSEExportAndCancel(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "p0.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()

	fake := &fakeMarketProvider{
		usRows: []screener.USCandidate{
			{
				Symbol:            "LEAD",
				TVSymbol:          "NASDAQ:LEAD",
				Name:              "Leader Corp",
				Exchange:          "NASDAQ",
				Close:             ptrF(100),
				ChangePct:         ptrF(4.2),
				Volume:            ptrF(3_000_000),
				AvgVolume30D:      ptrF(1_200_000),
				RelativeVolume10D: ptrF(2.4),
				MarketCap:         ptrF(15_000_000_000),
				SMA10:             ptrF(96),
				SMA50:             ptrF(90),
				SMA150:            ptrF(80),
				SMA200:            ptrF(70),
				High52W:           ptrF(102),
				Low52W:            ptrF(55),
				Perf1M:            ptrF(12),
				Perf3M:            ptrF(25),
				Perf6M:            ptrF(40),
				Perf1Y:            ptrF(80),
			},
		},
	}
	sh, _ := time.LoadLocation("Asia/Shanghai")
	tm := NewTaskManager(ctx, database, fake, sh)
	ts := httptest.NewServer(NewHandler(Options{
		Mode:        config.ModeServer,
		RootCtx:     ctx,
		DB:          database,
		TaskManager: tm,
	}))
	defer ts.Close()

	// 1. /api/strategies lists P0 runnable strategies.
	resp, err := http.Get(ts.URL + "/api/strategies?market=us")
	if err != nil {
		t.Fatal(err)
	}
	var strats []screener.StrategyInfo
	if err := json.NewDecoder(resp.Body).Decode(&strats); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if len(strats) != 7 || strats[0].ID != "stage2" || strats[1].ID != "livermore" || strats[6].ID != "weekly_breakout" {
		t.Fatalf("unexpected strategies: %+v", strats)
	}

	// 2. Start US livermore run -> 202.
	payload := `{"market":"us","us_params":{"strategy":"livermore","top":10,"use_yfinance":false}}`
	resp, err = http.Post(ts.URL+"/api/runs", "application/json", strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusAccepted {
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("POST /api/runs status=%d body=%s", resp.StatusCode, body)
	}
	var task TaskStatus
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	// 3. Stream SSE until completed.
	sseResp, err := http.Get(ts.URL + "/api/tasks/" + task.TaskID + "/events")
	if err != nil {
		t.Fatal(err)
	}
	var finalTask TaskStatus
	sc := bufio.NewScanner(sseResp.Body)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "data: ") {
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &finalTask); err != nil {
				t.Fatal(err)
			}
		}
	}
	_ = sseResp.Body.Close()
	tm.Wait()
	if finalTask.Status != "completed" || finalTask.RunID == nil {
		t.Fatalf("expected completed task with run_id, got %+v", finalTask)
	}
	runID := *finalTask.RunID

	// 4. List runs, fetch detail, export CSV (UTF-8 BOM) & codes, delete run.
	resp, err = http.Get(ts.URL + "/api/runs?market=us")
	if err != nil {
		t.Fatal(err)
	}
	var runs []db.RunSummary
	if err := json.NewDecoder(resp.Body).Decode(&runs); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if len(runs) != 1 || runs[0].ID != runID || runs[0].ResultCount != 1 {
		t.Fatalf("unexpected runs list: %+v", runs)
	}

	resp, err = http.Get(fmt.Sprintf("%s/api/runs/%d", ts.URL, runID))
	if err != nil {
		t.Fatal(err)
	}
	var detail db.RunDetail
	if err := json.NewDecoder(resp.Body).Decode(&detail); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if detail.Market != "us" || len(detail.Results) != 1 {
		t.Fatalf("unexpected run detail: %+v", detail)
	}

	resp, err = http.Get(fmt.Sprintf("%s/api/runs/%d/export?format=csv", ts.URL, runID))
	if err != nil {
		t.Fatal(err)
	}
	csvBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !bytes.HasPrefix(csvBytes, []byte{0xef, 0xbb, 0xbf}) || !strings.Contains(string(csvBytes), "LEAD") {
		t.Fatalf("unexpected csv export: %q", string(csvBytes))
	}

	resp, err = http.Get(fmt.Sprintf("%s/api/runs/%d/export?format=codes", ts.URL, runID))
	if err != nil {
		t.Fatal(err)
	}
	codesBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(codesBytes), "LEAD") {
		t.Fatalf("unexpected codes export: %q", string(codesBytes))
	}

	delReq, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/api/runs/%d", ts.URL, runID), nil)
	resp, err = http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/runs status=%d, want 200", resp.StatusCode)
	}

	// 5. Conflict (409) and Cancel flow.
	fake.blockCh = make(chan struct{})
	resp1, err := http.Post(ts.URL+"/api/runs", "application/json", strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	var running TaskStatus
	_ = json.NewDecoder(resp1.Body).Decode(&running)
	_ = resp1.Body.Close()
	if resp1.StatusCode != http.StatusAccepted {
		t.Fatalf("first run status=%d, want 202", resp1.StatusCode)
	}

	resp2, err := http.Post(ts.URL+"/api/runs", "application/json", strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusConflict {
		t.Fatalf("concurrent run status=%d, want 409", resp2.StatusCode)
	}

	respCancel, err := http.Post(ts.URL+"/api/tasks/"+running.TaskID+"/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = respCancel.Body.Close()
	tm.Wait()
	cancelled := tm.GetTask(running.TaskID)
	if cancelled == nil || cancelled.Status != "cancelled" {
		t.Fatalf("expected cancelled task, got %+v", cancelled)
	}
}

func TestP0KlineAndLookupEndpoints(t *testing.T) {
	// Mock Yahoo v8 chart response for AAPL.
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v8/chart/AAPL") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"chart": {
					"result": [{
						"meta": {
							"symbol": "AAPL",
							"shortName": "Apple Inc.",
							"exchangeTimezoneName": "America/New_York"
						},
						"timestamp": [1734964200, 1735050600, 1735223400, 1735309800, 1735569000],
						"indicators": {
							"quote": [{
								"open": [100, 101, 102, 103, 104],
								"high": [102, 103, 104, 105, 106],
								"low": [99, 100, 101, 102, 103],
								"close": [101, 102, 103, 104, 105],
								"volume": [1000, 1100, 1200, 1300, 1400]
							}],
							"adjclose": [{
								"adjclose": [101, 102, 103, 104, 105]
							}]
						}
					}]
				}
			}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer upstream.Close()

	mkt := market.NewClient(market.ClientOptions{
		Endpoints: market.Endpoints{
			YahooChartBaseURL: upstream.URL + "/v8/chart",
		},
	})
	ts := httptest.NewServer(NewHandler(Options{
		Mode:   config.ModeServer,
		Market: mkt,
	}))
	defer ts.Close()

	// Lookup valid US symbol.
	resp, err := http.Get(ts.URL + "/api/stocks/lookup?symbol=AAPL&market=us")
	if err != nil {
		t.Fatal(err)
	}
	var lookup market.StockLookup
	if err := json.NewDecoder(resp.Body).Decode(&lookup); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || lookup.Market != "us" || lookup.Name != "Apple Inc." {
		t.Fatalf("unexpected lookup: status=%d %+v", resp.StatusCode, lookup)
	}

	// Reject legacy market enum "US".
	resp, err = http.Get(ts.URL + "/api/stocks/lookup?symbol=AAPL&market=US")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("legacy market status=%d, want 400", resp.StatusCode)
	}

	// Daily kline.
	resp, err = http.Get(ts.URL + "/api/kline/us/AAPL?interval=daily")
	if err != nil {
		t.Fatal(err)
	}
	var kline market.KlineData
	if err := json.NewDecoder(resp.Body).Decode(&kline); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(kline.Candles) != 5 || kline.LatestClose == nil || *kline.LatestClose != 105 {
		t.Fatalf("unexpected kline: status=%d %+v", resp.StatusCode, kline)
	}
	expectedSL := screener.CalcStopLoss7Pct(105)
	if kline.StopLoss7Pct == nil || *kline.StopLoss7Pct != expectedSL {
		t.Fatalf("expected stop_loss_7pct=%v, got %v", expectedSL, kline.StopLoss7Pct)
	}
}
