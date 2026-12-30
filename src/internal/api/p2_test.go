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
	"sync/atomic"
	"testing"
	"time"

	"github.com/RobertCXC/FaCai/src/internal/config"
	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/longbridge"
	"github.com/RobertCXC/FaCai/src/internal/market"
	"github.com/RobertCXC/FaCai/src/internal/screener"
)

type fakeWednesdayProvider struct{}

func (fakeWednesdayProvider) FetchIndexDaily(_ context.Context, _ string, _ int, _ bool) ([]screener.Bar, error) {
	// Complete Mon/Tue/Wed week: 2026-12-14 (Mon), 2026-12-15 (Tue), 2026-12-16 (Wed), plus prior Fri 2026-12-11.
	return []screener.Bar{
		{Date: "2026-12-11", Open: 3200, High: 3210, Low: 3190, Close: 3205, Volume: 1000, Amount: 1e11},
		{Date: "2026-12-14", Open: 3205, High: 3230, Low: 3200, Close: 3220, Volume: 1100, Amount: 1.2e11},
		{Date: "2026-12-15", Open: 3220, High: 3240, Low: 3215, Close: 3235, Volume: 1200, Amount: 1.3e11},
		{Date: "2026-12-16", Open: 3235, High: 3260, Low: 3230, Close: 3250, Volume: 1300, Amount: 1.4e11},
	}, nil
}

func (fakeWednesdayProvider) FetchFullSnapshots(_ context.Context, _ bool) ([]screener.AShareCandidate, string, error) {
	return []screener.AShareCandidate{
		{Code: "600519", TXSymbol: "sh600519", Name: "贵州茅台", Board: "沪主板", Close: ptrF(1520), ChangePct: ptrF(2.1), MCapYuan: ptrF(1.9e12)},
		{Code: "000001", TXSymbol: "sz000001", Name: "平安银行", Board: "深主板", Close: ptrF(12), ChangePct: ptrF(0.5), MCapYuan: ptrF(2.3e11)},
	}, "fake-wed", nil
}

func (fakeWednesdayProvider) FetchDaily(_ context.Context, code string, _ int, _ bool) ([]screener.Bar, string, error) {
	if code == "600519" {
		// Mon high (1510) > prev high (1500), Tue amount > Mon, Wed amount > Tue -> overlap_pool!
		return []screener.Bar{
			{Date: "2026-12-11", Open: 1490, High: 1500, Low: 1480, Close: 1495, Volume: 20000, Amount: 3e9},
			{Date: "2026-12-14", Open: 1496, High: 1510, Low: 1490, Close: 1505, Volume: 25000, Amount: 4e9},
			{Date: "2026-12-15", Open: 1505, High: 1525, Low: 1500, Close: 1518, Volume: 30000, Amount: 5e9},
			{Date: "2026-12-16", Open: 1518, High: 1535, Low: 1510, Close: 1520, Volume: 35000, Amount: 6e9},
		}, "fake-wed", nil
	}
	// 000001 fails Mon breakout (mon_high 11.9 <= prev_high 12.0).
	return []screener.Bar{
		{Date: "2026-12-11", Open: 11.8, High: 12.0, Low: 11.7, Close: 11.9, Volume: 10000, Amount: 1e8},
		{Date: "2026-12-14", Open: 11.8, High: 11.9, Low: 11.7, Close: 11.85, Volume: 11000, Amount: 1.2e8},
		{Date: "2026-12-15", Open: 11.85, High: 12.1, Low: 11.8, Close: 12.0, Volume: 15000, Amount: 2e8},
		{Date: "2026-12-16", Open: 12.0, High: 12.2, Low: 11.9, Close: 12.1, Volume: 16000, Amount: 2.2e8},
	}, "fake-wed", nil
}

func (fakeWednesdayProvider) FetchCoreConcepts(_ context.Context, _ string, _ bool) ([]string, error) {
	return []string{"融资融券", "白酒概念", "酿酒行业"}, nil
}

type fakeWatchlistAPI struct {
	groups []longbridge.WatchlistGroup
	err    error
}

func (f *fakeWatchlistAPI) WatchedGroups(_ context.Context) ([]longbridge.WatchlistGroup, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.groups, nil
}

func (f *fakeWatchlistAPI) CreateWatchlistGroup(_ context.Context, name string, secs []string) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	id := int64(len(f.groups) + 1)
	f.groups = append(f.groups, longbridge.WatchlistGroup{ID: id, Name: name, Securities: append([]string(nil), secs...)})
	return id, nil
}

func (f *fakeWatchlistAPI) UpdateWatchlistGroup(_ context.Context, id int64, name string, secs []string) error {
	if f.err != nil {
		return f.err
	}
	for i := range f.groups {
		if f.groups[i].ID == id {
			f.groups[i].Name = name
			f.groups[i].Securities = append([]string(nil), secs...)
			return nil
		}
	}
	return fmt.Errorf("group %d not found", id)
}

func (f *fakeWatchlistAPI) HistoryCandlesticksByDate(_ context.Context, _, _ string) ([]market.Bar, error) {
	return []market.Bar{}, nil
}

func TestP2LiveQuotesWednesdayAndLongbridge(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "p2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()

	// Mock Tencent qt.gtimg.cn response for 600519.
	quoteUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=gbk")
		fields := make([]string, 45)
		fields[0] = "1"
		fields[1] = "MOUTAI"
		fields[2] = "600519"
		fields[3] = "1520.50"
		fields[4] = "1500.00"
		fields[5] = "1505.00"
		fields[6] = "30012"
		fields[30] = "20261225150000"
		fields[32] = "1.37"
		fields[33] = "1528.00"
		fields[34] = "1501.00"
		fields[35] = "1520.50/30012/4567890123"
		fields[37] = "456789.01"
		_, _ = fmt.Fprintf(w, `v_sh600519="%s";`, strings.Join(fields, "~"))
	}))
	defer quoteUpstream.Close()

	mkt := market.NewClient(market.ClientOptions{
		Endpoints: market.Endpoints{
			TencentQuoteURL: quoteUpstream.URL + "/q=",
		},
	})
	fakeLB := &fakeWatchlistAPI{}
	lbClient := longbridge.NewClient(t.TempDir(),
		longbridge.WithCredentials(longbridge.Credentials{
			AppKey:      "fake-key",
			AppSecret:   "fake-secret",
			AccessToken: "fake-token",
			AuthMode:    longbridge.AuthModeAPIKey,
		}),
		longbridge.WithWatchlistAPI(fakeLB),
	)

	sh, _ := time.LoadLocation("Asia/Shanghai")
	tm := NewTaskManager(ctx, database, &fakeMarketProvider{}, sh)
	tm.SetWednesdayProvider(fakeWednesdayProvider{})

	ts := httptest.NewServer(NewHandler(Options{
		Mode:        config.ModeServer,
		RootCtx:     ctx,
		DB:          database,
		Market:      mkt,
		Longbridge:  lbClient,
		TaskManager: tm,
	}))
	defer ts.Close()

	// 1. /api/health reflects configured longbridge.
	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	var health map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&health)
	_ = resp.Body.Close()
	if health["longbridge_installed"] != true || health["longbridge_configured"] != true {
		t.Fatalf("unexpected health longbridge flags: %v", health)
	}

	// 2. /api/quotes/live matches frontend contract: { source, quotes: { code: {...} } }.
	resp, err = http.Get(ts.URL + "/api/quotes/live?codes=600519")
	if err != nil {
		t.Fatal(err)
	}
	var liveResp struct {
		Source string                      `json:"source"`
		Quotes map[string]market.LiveQuote `json:"quotes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&liveResp); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	q, ok := liveResp.Quotes["600519"]
	if resp.StatusCode != http.StatusOK || !ok || q.Price != 1520.5 || q.ChangePct != 1.37 || q.Amount != 4567890123 {
		t.Fatalf("unexpected /api/quotes/live response: status=%d %+v", resp.StatusCode, liveResp)
	}

	// 2b. /api/quotes/live?lite=1 returns only price, change_pct, amount per item.
	resp, err = http.Get(ts.URL + "/api/quotes/live?codes=600519&lite=1")
	if err != nil {
		t.Fatal(err)
	}
	var liteResp struct {
		Source string                    `json:"source"`
		Quotes map[string]map[string]any `json:"quotes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&liteResp); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	lq, ok := liteResp.Quotes["600519"]
	if resp.StatusCode != http.StatusOK || !ok || len(lq) != 3 || lq["price"] != 1520.5 || lq["change_pct"] != 1.37 || lq["amount"] != float64(4567890123) {
		t.Fatalf("unexpected /api/quotes/live?lite=1 response: status=%d %+v", resp.StatusCode, liteResp)
	}

	// 2c. /api/quotes/live rejects >300 codes per request (frontend chunks in batches of 240).
	many := make([]string, 301)
	for i := range many {
		many[i] = fmt.Sprintf("600%03d", i)
	}
	resp, err = http.Get(ts.URL + "/api/quotes/live?codes=" + strings.Join(many, ","))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for >300 codes, got %d", resp.StatusCode)
	}

	// 3. Wednesday run -> invalid top_n validation -> valid custom top_n -> SSE -> latest -> get -> export csv/codes.
	for _, badBody := range []string{`{"top_n":0}`, `{"top_n":-5}`, `{"top_n":10001}`} {
		resp, err = http.Post(ts.URL+"/api/wednesday/run", "application/json", strings.NewReader(badBody))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("POST /api/wednesday/run %s status=%d want 400", badBody, resp.StatusCode)
		}
	}

	resp, err = http.Post(ts.URL+"/api/wednesday/run", "application/json", strings.NewReader(`{"workers":4,"top_n":500}`))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusAccepted {
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("POST /api/wednesday/run status=%d body=%s", resp.StatusCode, body)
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
		if line := sc.Text(); strings.HasPrefix(line, "data: ") {
			_ = json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &finalTask)
		}
	}
	_ = sseResp.Body.Close()
	tm.Wait()
	if finalTask.Status != "completed" || finalTask.RunID == nil {
		t.Fatalf("unexpected wednesday task: %+v", finalTask)
	}
	wedID := *finalTask.RunID

	resp, err = http.Get(ts.URL + "/api/wednesday/latest")
	if err != nil {
		t.Fatal(err)
	}
	var wed db.WednesdayRunDetail
	if err := json.NewDecoder(resp.Body).Decode(&wed); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if wed.ID != wedID || len(wed.OverlapPool) != 1 || wed.OverlapPool[0]["code"] != "600519" {
		t.Fatalf("unexpected wednesday latest: %+v", wed)
	}

	resp, err = http.Get(fmt.Sprintf("%s/api/wednesday/%d/export?pool=overlap&format=csv", ts.URL, wedID))
	if err != nil {
		t.Fatal(err)
	}
	csvBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !bytes.HasPrefix(csvBytes, []byte{0xef, 0xbb, 0xbf}) || !strings.Contains(string(csvBytes), "600519") {
		t.Fatalf("unexpected wednesday csv export: %q", string(csvBytes))
	}

	resp, err = http.Get(fmt.Sprintf("%s/api/wednesday/%d/export?pool=overlap&format=codes", ts.URL, wedID))
	if err != nil {
		t.Fatal(err)
	}
	codesBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(codesBytes), "600519") {
		t.Fatalf("unexpected wednesday codes export: %q", string(codesBytes))
	}

	// 4. Longbridge status, sync dry-run/real, reject non-US run, and theme push to 【动态复盘】.
	resp, err = http.Get(ts.URL + "/api/longbridge/status")
	if err != nil {
		t.Fatal(err)
	}
	var lbStat longbridge.StatusResponse
	_ = json.NewDecoder(resp.Body).Decode(&lbStat)
	_ = resp.Body.Close()
	if !lbStat.Configured || lbStat.AuthMode != "api_key" {
		t.Fatalf("unexpected longbridge status: %+v", lbStat)
	}

	usRunID, err := database.CreateRun(ctx, db.RunCreateInput{
		Market:   "us",
		Strategy: "stage2",
		Status:   "completed",
		Results: []map[string]any{
			{"symbol": "NVDA", "name": "NVIDIA"},
			{"symbol": "BRK-B", "name": "Berkshire"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cnRunID, err := database.CreateRun(ctx, db.RunCreateInput{
		Market:   "ashare",
		Strategy: "stage2",
		Status:   "completed",
		Results:  []map[string]any{{"code": "600519"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Reject A-share run sync.
	resp, err = http.Post(ts.URL+"/api/longbridge/sync", "application/json", strings.NewReader(fmt.Sprintf(`{"run_id":%d,"dry_run":true}`, cnRunID)))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("non-US sync status=%d, want 400", resp.StatusCode)
	}

	// Real US sync.
	resp, err = http.Post(ts.URL+"/api/longbridge/sync", "application/json", strings.NewReader(fmt.Sprintf(`{"run_id":%d,"group_name":"Livermore","top_n":10,"dry_run":false}`, usRunID)))
	if err != nil {
		t.Fatal(err)
	}
	var syncRes longbridge.SyncResponse
	_ = json.NewDecoder(resp.Body).Decode(&syncRes)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || syncRes.Count != 2 || syncRes.Symbols[0] != "NVDA.US" || syncRes.Symbols[1] != "BRK.B.US" {
		t.Fatalf("unexpected sync response: status=%d %+v", resp.StatusCode, syncRes)
	}

	// Push US theme to 【动态复盘】.
	usTheme, err := database.CreateTheme(ctx, "AI芯片", "us", "核心半导体")
	if err != nil {
		t.Fatal(err)
	}
	_, err = database.AddStockToTheme(ctx, usTheme.ID, db.ThemeStockCreateInput{
		Symbol: "AVGO.US",
		Name:   "Broadcom",
		Market: "us",
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err = http.Post(fmt.Sprintf("%s/api/themes/%d/push-longbridge", ts.URL, usTheme.ID), "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var pushRes longbridge.PushThemeResponse
	_ = json.NewDecoder(resp.Body).Decode(&pushRes)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || pushRes.GroupName != longbridge.DynamicReviewGroupName || pushRes.SuccessCount != 1 {
		t.Fatalf("unexpected theme push response: status=%d %+v", resp.StatusCode, pushRes)
	}
}

func TestWednesdayProviderFetchIndexDailySH000001(t *testing.T) {
	var gotParam string
	txSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotParam = r.URL.Query().Get("param")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"sh000001": map[string]any{
					"day": [][]any{
						{"2026-12-23", "3300", "3310", "3320", "3290", "1000"},
						{"2026-12-24", "3310", "3320", "3330", "3305", "1100"},
					},
				},
			},
		})
	}))
	defer txSrv.Close()

	mkt := market.NewClient(market.ClientOptions{
		Endpoints: market.Endpoints{TencentKlineURL: txSrv.URL},
	})
	prov := newWednesdayProvider(mkt)
	bars, err := prov.FetchIndexDaily(context.Background(), screener.WednesdayIndexCode, screener.WednesdayIndexDays, false)
	if err != nil {
		t.Fatalf("FetchIndexDaily(%s) failed: %v", screener.WednesdayIndexCode, err)
	}
	if len(bars) != 2 || !strings.HasPrefix(gotParam, "sh000001,") {
		t.Fatalf("unexpected bars=%d param=%s", len(bars), gotParam)
	}
}

func TestWednesdayRefreshThreeWindowsAndConceptsAPI(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "wed_refresh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()

	sh, _ := time.LoadLocation("Asia/Shanghai")
	curNow := time.Date(2026, 12, 22, 9, 10, 0, 0, sh) // Tue pre-market

	quoteAmounts := map[string]float64{
		"600001": 6e8,
		"600002": 3e8,
	}
	quoteUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=gbk")
		writeLine := func(code, px, chg, amtYuan string) {
			fields := make([]string, 45)
			fields[0] = "1"
			fields[1] = "TEST"
			fields[2] = code
			fields[3] = px
			fields[4] = "10.00"
			fields[5] = "10.10"
			fields[6] = "10000"
			fields[30] = curNow.Format("20060102150405")
			fields[32] = chg
			fields[33] = "11.00"
			fields[34] = "9.90"
			fields[35] = fmt.Sprintf("%s/10000/%s", px, amtYuan)
			_, _ = fmt.Fprintf(w, "v_sh%s=\"%s\";\n", code, strings.Join(fields, "~"))
		}
		writeLine("600001", "10.80", "5.88", fmt.Sprintf("%.0f", quoteAmounts["600001"]))
		writeLine("600002", "20.10", "-0.50", fmt.Sprintf("%.0f", quoteAmounts["600002"]))
	}))
	defer quoteUpstream.Close()

	var f10Calls atomic.Int64
	f10Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f10Calls.Add(1)
		code := r.URL.Query().Get("code")
		if code == "SH600519" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ssbk": []map[string]string{
					{"BOARD_NAME": "融资融券"},
					{"BOARD_NAME": "白酒概念"},
					{"BOARD_NAME": "贵州板块"},
					{"BOARD_NAME": "酿酒行业"},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ssbk": []any{}})
	}))
	defer f10Srv.Close()

	mkt := market.NewClient(market.ClientOptions{
		Endpoints: market.Endpoints{
			TencentQuoteURL: quoteUpstream.URL + "/q=",
			EastmoneyF10URL: f10Srv.URL,
		},
	})
	ts := httptest.NewServer(NewHandler(Options{
		Mode:    config.ModeServer,
		RootCtx: ctx,
		DB:      database,
		Market:  mkt,
		NowFn:   func() time.Time { return curNow },
	}))
	defer ts.Close()

	runID, err := database.SaveWednesdayRun(ctx, db.WednesdayRunInput{
		WeekMonday:    "2026-12-21",
		PrevTradeDate: "2026-12-18",
		MonDate:       "2026-12-21",
		TueDate:       "2026-12-22",
		WedDate:       "2026-12-23",
		TopN:          1500,
		FrozenAt:      "2026-12-21 15:05:00",
		Stats:         map[string]any{"monday_pool_count": 2},
		CandidatePool: []map[string]any{
			{"code": "600001", "symbol": "600001.SH", "tx_symbol": "sh600001", "name": "甲股", "board": "沪主板", "mon_amount_rank": 1, "mon_amount": 5e8, "mon_close": 10.2, "mon_high": 10.5, "prev_high": 10.0, "core_themes": []string{"算力"}},
			{"code": "600002", "symbol": "600002.SH", "tx_symbol": "sh600002", "name": "乙股", "board": "沪主板", "mon_amount_rank": 2, "mon_amount": 4e8, "mon_close": 20.2, "mon_high": 20.5, "prev_high": 20.0, "core_themes": []string{"存储芯片"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	postRefresh := func() map[string]any {
		resp, reqErr := http.Post(fmt.Sprintf("%s/api/wednesday/%d/refresh", ts.URL, runID), "application/json", nil)
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("refresh status=%d body=%s", resp.StatusCode, body)
		}
		var out map[string]any
		if dErr := json.NewDecoder(resp.Body).Decode(&out); dErr != nil {
			t.Fatal(dErr)
		}
		return out
	}

	// 1. Tue pre-market -> Window 2 & 3 empty, not frozen
	r1 := postRefresh()
	if r1["market_state"] != "pre_market" || r1["window2_frozen"] != false || int(r1["candidate_count"].(float64)) != 2 {
		t.Fatalf("unexpected pre_market response: %+v", r1)
	}

	// 2. Tue intraday (14:00): 600001 (6e8 > 5e8) enters Window 2; not frozen yet
	curNow = time.Date(2026, 12, 22, 14, 0, 0, 0, sh)
	r2 := postRefresh()
	if r2["market_state"] != "tue_trading" || r2["window2_frozen"] != false || int(r2["tuesday_count"].(float64)) != 1 {
		t.Fatalf("unexpected tue_trading response: %+v", r2)
	}

	// 3. Tue close (15:05): Window 2 freezes at final Tuesday turnover (600001=7e8, 600002=3e8)
	curNow = time.Date(2026, 12, 22, 15, 5, 0, 0, sh)
	quoteAmounts["600001"] = 7e8
	r3 := postRefresh()
	if r3["market_state"] != "tue_closed" || r3["window2_frozen"] != true || r3["window3_frozen"] != false || int(r3["tuesday_count"].(float64)) != 1 {
		t.Fatalf("unexpected tue_closed response: %+v", r3)
	}

	// 4. Wed intraday (11:00): 600001 (6e8 <= 7e8) misses Window 3; 600002 (5e8 > 3e8) enters Window 3; Window 2 stays untouched!
	curNow = time.Date(2026, 12, 23, 11, 0, 0, 0, sh)
	quoteAmounts["600001"] = 6e8
	quoteAmounts["600002"] = 5e8
	r4 := postRefresh()
	if r4["market_state"] != "wed_trading" || r4["window2_frozen"] != true || r4["window3_frozen"] != false ||
		int(r4["tuesday_count"].(float64)) != 1 || int(r4["wednesday_count"].(float64)) != 1 || int(r4["overlap_count"].(float64)) != 0 {
		t.Fatalf("unexpected wed_trading response: %+v", r4)
	}

	// 5. Wed close (15:05): Window 3 freezes & Overlap becomes deduplicated union (600001 ∪ 600002 = 2)
	curNow = time.Date(2026, 12, 23, 15, 5, 0, 0, sh)
	r5 := postRefresh()
	if r5["market_state"] != "wed_closed" || r5["window3_frozen"] != true || int(r5["overlap_count"].(float64)) != 2 {
		t.Fatalf("unexpected wed_closed response: %+v", r5)
	}

	// 6. Export candidate CSV works
	resp, err := http.Get(fmt.Sprintf("%s/api/wednesday/%d/export?pool=candidate&format=csv", ts.URL, runID))
	if err != nil {
		t.Fatal(err)
	}
	csvBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(csvBody), "600002") {
		t.Fatalf("unexpected candidate export: status=%d body=%s", resp.StatusCode, string(csvBody))
	}

	// 7. /api/quotes/concepts filters noise & caches by code6
	resp, err = http.Get(ts.URL + "/api/quotes/concepts?codes=600519.SH,000001.SZ")
	if err != nil {
		t.Fatal(err)
	}
	var cResp struct {
		Concepts map[string][]string `json:"concepts"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&cResp)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(cResp.Concepts["600519.SH"]) != 2 || cResp.Concepts["600519.SH"][0] != "白酒概念" {
		t.Fatalf("unexpected concepts response: status=%d %+v", resp.StatusCode, cResp)
	}
	callsBefore := f10Calls.Load()
	resp, err = http.Get(ts.URL + "/api/quotes/concepts?codes=600519")
	if err != nil {
		t.Fatal(err)
	}
	_ = json.NewDecoder(resp.Body).Decode(&cResp)
	_ = resp.Body.Close()
	if len(cResp.Concepts["600519"]) != 2 || f10Calls.Load() != callsBefore {
		t.Fatalf("expected concepts cache hit for 600519, calls before=%d after=%d", callsBefore, f10Calls.Load())
	}
}

