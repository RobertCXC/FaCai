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

func TestP1BatchesAppearancesAndThemes(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "p1.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()

	// Yahoo mock fails so appearance calendar exercises observed_fallback explicitly.
	mkt := market.NewClient(market.ClientOptions{
		Endpoints: market.Endpoints{
			YahooChartBaseURL: "http://127.0.0.1:1/fail",
		},
	})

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
		Market:      mkt,
		TaskManager: tm,
	}))
	defer ts.Close()

	// 1. Batch run (stage2 + livermore, no yfinance -> instant).
	batchReq := `{"market":"us","strategies":["stage2","livermore"],"us_params":{"top":10,"use_yfinance":false}}`
	resp, err := http.Post(ts.URL+"/api/batches", "application/json", strings.NewReader(batchReq))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusAccepted {
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("POST /api/batches status=%d body=%s", resp.StatusCode, body)
	}
	var task TaskStatus
	_ = json.NewDecoder(resp.Body).Decode(&task)
	_ = resp.Body.Close()

	sseResp, err := http.Get(ts.URL + "/api/tasks/" + task.TaskID + "/events")
	if err != nil {
		t.Fatal(err)
	}
	var finalTask TaskStatus
	sc := bufio.NewScanner(sseResp.Body)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "data: ") {
			_ = json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &finalTask)
		}
	}
	_ = sseResp.Body.Close()
	tm.Wait()
	if finalTask.Status != "completed" || finalTask.BatchID == nil || !finalTask.IsBatch {
		t.Fatalf("unexpected batch final task: %+v", finalTask)
	}
	batchID := *finalTask.BatchID

	// 2. Get batch detail with appearance_meta & calendar_source=observed_fallback.
	resp, err = http.Get(fmt.Sprintf("%s/api/batches/%d", ts.URL, batchID))
	if err != nil {
		t.Fatal(err)
	}
	var bd map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&bd); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	meta, _ := bd["appearance_meta"].(map[string]any)
	if meta == nil || meta["calendar_source"] != "observed_fallback" {
		t.Fatalf("expected observed_fallback calendar_source, got %v", meta)
	}
	resRows, _ := bd["resonance_results"].([]any)
	if len(resRows) != 1 {
		t.Fatalf("expected 1 resonance row, got %v", resRows)
	}

	// 3. Export batch CSV (UTF-8 BOM + flattened appear_days_30d).
	resp, err = http.Get(fmt.Sprintf("%s/api/batches/%d/export?format=csv&min_hits=2", ts.URL, batchID))
	if err != nil {
		t.Fatal(err)
	}
	csvBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !bytes.HasPrefix(csvBytes, []byte{0xef, 0xbb, 0xbf}) || !strings.Contains(string(csvBytes), "appear_days_30d") {
		t.Fatalf("unexpected batch CSV export: %q", string(csvBytes))
	}

	// 4. Stock appearances endpoint.
	resp, err = http.Get(ts.URL + "/api/stocks/appearances?symbol=LEAD&market=us&days=30")
	if err != nil {
		t.Fatal(err)
	}
	var hist db.StockAppearanceHistory
	if err := json.NewDecoder(resp.Body).Decode(&hist); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || hist.Summary.Days30d != 1 || hist.Summary.CalendarSource != "observed_fallback" {
		t.Fatalf("unexpected appearance history: status=%d %+v", resp.StatusCode, hist)
	}

	// 5. Theme CRUD, reject legacy CN/US market, Optional[T] three-state PATCH, and import dry-run + commit.
	resp, err = http.Post(ts.URL+"/api/themes", "application/json", strings.NewReader(`{"name":"旧枚举","market":"CN"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("legacy CN market status=%d, want 400", resp.StatusCode)
	}

	resp, err = http.Post(ts.URL+"/api/themes", "application/json", strings.NewReader(`{"name":"算力主线","market":"ashare","description":"AI算力"}`))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("POST /api/themes status=%d body=%s", resp.StatusCode, body)
	}
	var createdTheme db.Theme
	_ = json.NewDecoder(resp.Body).Decode(&createdTheme)
	_ = resp.Body.Close()

	// Batch add stock.
	batchAddBody := `{"items":[{"symbol":"600519","name":"贵州茅台","sub_theme":"核心资产","relevance":"核心正宗","character":"趋势中军","recognition":"老龙头","core_logic":"测试逻辑"}]}`
	resp, err = http.Post(fmt.Sprintf("%s/api/themes/%d/stocks/batch", ts.URL, createdTheme.ID), "application/json", strings.NewReader(batchAddBody))
	if err != nil {
		t.Fatal(err)
	}
	var batchAddRes db.ThemeStockBatchResult
	_ = json.NewDecoder(resp.Body).Decode(&batchAddRes)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || batchAddRes.AddedCount != 1 {
		t.Fatalf("batch add failed: status=%d %+v", resp.StatusCode, batchAddRes)
	}
	linkID := batchAddRes.AddedItems[0].ID

	// PATCH three-state: omit character/recognition, set relevance=null, update core_logic.
	patchReq, _ := http.NewRequest(http.MethodPatch, fmt.Sprintf("%s/api/themes/%d/stocks/%d", ts.URL, createdTheme.ID, linkID), strings.NewReader(`{"relevance":null,"core_logic":"新逻辑"}`))
	patchReq.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(patchReq)
	if err != nil {
		t.Fatal(err)
	}
	var patched db.ThemeStockItem
	_ = json.NewDecoder(resp.Body).Decode(&patched)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || patched.Relevance != nil || patched.Character == nil || *patched.Character != "趋势中军" || patched.CoreLogic != "新逻辑" {
		t.Fatalf("PATCH three-state failed: status=%d %+v", resp.StatusCode, patched)
	}

	// Import fixed-text dry_run=true then dry_run=false.
	importText := "【光模块】CPO方向\n> 800G\n300308 | 中际旭创 | 核心正宗 | 趋势中军 | 核心前排 | 全球龙头"
	importDry, _ := json.Marshal(map[string]any{
		"content":      importText,
		"market":       "ashare",
		"format":       "auto",
		"on_duplicate": "skip",
		"dry_run":      true,
	})
	resp, err = http.Post(ts.URL+"/api/themes/import", "application/json", bytes.NewReader(importDry))
	if err != nil {
		t.Fatal(err)
	}
	var dryRep map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&dryRep)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || dryRep["detected_format"] != "text" || dryRep["created_themes"] != float64(1) {
		t.Fatalf("import dry-run failed: status=%d %v", resp.StatusCode, dryRep)
	}

	// Verify dry-run didn't create theme.
	resp, err = http.Get(ts.URL + "/api/themes?market=ashare")
	if err != nil {
		t.Fatal(err)
	}
	var themes []db.Theme
	_ = json.NewDecoder(resp.Body).Decode(&themes)
	_ = resp.Body.Close()
	if len(themes) != 1 {
		t.Fatalf("dry-run mutated DB: themes=%+v", themes)
	}

	// Commit import.
	importReal, _ := json.Marshal(map[string]any{
		"content":      importText,
		"market":       "ashare",
		"format":       "auto",
		"on_duplicate": "skip",
		"dry_run":      false,
	})
	resp, err = http.Post(ts.URL+"/api/themes/import", "application/json", bytes.NewReader(importReal))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("import commit status=%d", resp.StatusCode)
	}
	resp, err = http.Get(ts.URL + "/api/themes?market=ashare")
	if err != nil {
		t.Fatal(err)
	}
	_ = json.NewDecoder(resp.Body).Decode(&themes)
	_ = resp.Body.Close()
	if len(themes) != 2 {
		t.Fatalf("commit failed, expected 2 themes, got %+v", themes)
	}

	// Delete batch cascades runs.
	delReq, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/api/batches/%d", ts.URL, batchID), nil)
	resp, err = http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/batches status=%d", resp.StatusCode)
	}
}
