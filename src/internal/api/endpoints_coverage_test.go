package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/RobertCXC/FaCai/src/internal/config"
	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/market"
	"github.com/RobertCXC/FaCai/src/internal/screener"
)

func TestAPIHandlersCRUDNullAndErrorPaths(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "cov.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()

	spaFS := fstest.MapFS{
		"index.html": {Data: []byte("<html>spa</html>")},
		"app.js":     {Data: []byte("console.log('ok')")},
	}
	sh, _ := time.LoadLocation("Asia/Shanghai")
	tm := NewTaskManager(ctx, database, &fakeMarketProvider{}, sh)

	errSvc := &errMockMarketService{
		err: market.ErrStockNotFound,
	}
	h := NewHandler(Options{
		Mode:          config.ModeServer,
		RootCtx:       ctx,
		DB:            database,
		MarketService: errSvc,
		TaskManager:   tm,
		StaticFS:      spaFS,
	})
	ts := httptest.NewServer(h)
	defer ts.Close()

	// 1. Null & empty task / latest endpoints.
	for _, path := range []string{"/api/tasks/active", "/api/tuesday/latest", "/api/wednesday/latest"} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		var body []byte
		body, _ = readAllAndClose(resp.Body)
		if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "null" {
			t.Fatalf("GET %s = %d %q, want 200 null", path, resp.StatusCode, string(body))
		}
	}
	resp, err := http.Get(ts.URL + "/api/tasks/does-not-exist")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET missing task = %d, want 404", resp.StatusCode)
	}

	// 2. SPA fallback vs /api/* 404.
	resp, _ = http.Get(ts.URL + "/some/client/route")
	body, _ := readAllAndClose(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "<html>spa</html>") {
		t.Fatalf("SPA fallback unexpected: %d %q", resp.StatusCode, string(body))
	}
	resp, _ = http.Get(ts.URL + "/api/unknown-route")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown /api route = %d, want 404", resp.StatusCode)
	}

	// 3. writeMarketError branches (404, 400, 502).
	for _, tc := range []struct {
		err  error
		want int
	}{
		{market.ErrStockNotFound, http.StatusNotFound},
		{market.ErrInvalidInput, http.StatusBadRequest},
		{errors.New("upstream timeout"), http.StatusBadGateway},
	} {
		errSvc.err = tc.err
		r, _ := http.Get(ts.URL + "/api/quotes/live?codes=600519")
		_ = r.Body.Close()
		if r.StatusCode != tc.want {
			t.Fatalf("live quotes err=%v status=%d want %d", tc.err, r.StatusCode, tc.want)
		}
	}

	// 4. Batches CRUD & export error branches.
	batchID, _, err := database.CreateBatch(ctx, db.BatchCreateInput{
		Market:     "ashare",
		Strategies: []string{"stage2"},
		Status:     "completed",
		Runs: []db.RunCreateInput{{
			Market:   "ashare",
			Strategy: "stage2",
			Status:   "completed",
			Results:  []map[string]any{{"code": "600519", "name": "贵州茅台"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, _ = http.Get(ts.URL + "/api/batches?market=ashare&limit=10")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/batches = %d", resp.StatusCode)
	}
	resp, _ = http.Get(fmt.Sprintf("%s/api/batches/%d", ts.URL, batchID))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/batches/%d = %d", batchID, resp.StatusCode)
	}
	resp, _ = http.Get(fmt.Sprintf("%s/api/batches/%d/export?format=csv", ts.URL, batchID))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/batches/%d/export csv = %d", batchID, resp.StatusCode)
	}
	resp, _ = http.Get(fmt.Sprintf("%s/api/batches/%d/export?format=codes", ts.URL, batchID))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/batches/%d/export = %d", batchID, resp.StatusCode)
	}
	resp, _ = http.Get(ts.URL + "/api/stocks/appearances?symbol=600519&market=ashare&window_days=30")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/stocks/appearances = %d", resp.StatusCode)
	}
	// Error branches for batch/run exports & active task lookup.
	resp, _ = http.Get(fmt.Sprintf("%s/api/batches/%d/export?format=bad", ts.URL, batchID))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("GET /api/batches/%d/export?format=bad = %d, want 400", batchID, resp.StatusCode)
	}
	resp, _ = http.Get(ts.URL + "/api/batches/99999")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /api/batches/99999 = %d, want 404", resp.StatusCode)
	}
	delReq, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/api/batches/%d", ts.URL, batchID), nil)
	resp, _ = http.DefaultClient.Do(delReq)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/batches/%d = %d", batchID, resp.StatusCode)
	}

	// 5. Themes + ThemeStocks full CRUD lifecycle.
	th, err := database.CreateTheme(ctx, "机器人", "ashare", "desc")
	if err != nil {
		t.Fatal(err)
	}
	patchReq, _ := http.NewRequest(http.MethodPatch, fmt.Sprintf("%s/api/themes/%d", ts.URL, th.ID), strings.NewReader(`{"description":"updated"}`))
	patchReq.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(patchReq)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH /api/themes = %d", resp.StatusCode)
	}

	addReq, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/themes/%d/stocks", ts.URL, th.ID), strings.NewReader(`{"symbol":"600519","name":"贵州茅台"}`))
	addReq.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(addReq)
	var added db.ThemeStockItem
	_ = json.NewDecoder(resp.Body).Decode(&added)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || added.ID == 0 {
		t.Fatalf("POST /api/themes/%d/stocks = %d %+v", th.ID, resp.StatusCode, added)
	}

	resp, _ = http.Get(fmt.Sprintf("%s/api/themes/%d/stocks", ts.URL, th.ID))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/themes/%d/stocks = %d", th.ID, resp.StatusCode)
	}

	updStReq, _ := http.NewRequest(http.MethodPatch, fmt.Sprintf("%s/api/themes/%d/stocks/%d", ts.URL, th.ID, added.ID), strings.NewReader(`{"core_logic":"核心逻辑更新","relevance":"核心正宗"}`))
	updStReq.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(updStReq)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH /api/themes/%d/stocks/%d = %d", th.ID, added.ID, resp.StatusCode)
	}

	batchAddReq, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/themes/%d/stocks/batch", ts.URL, th.ID), strings.NewReader(`{"items":[{"symbol":"000001","name":"平安银行"}]}`))
	batchAddReq.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(batchAddReq)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/themes/%d/stocks/batch = %d", th.ID, resp.StatusCode)
	}

	delStReq, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/api/themes/%d/stocks/%d", ts.URL, th.ID, added.ID), nil)
	resp, _ = http.DefaultClient.Do(delStReq)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/themes/%d/stocks/%d = %d", th.ID, added.ID, resp.StatusCode)
	}

	delThReq, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/api/themes/%d", ts.URL, th.ID), nil)
	resp, _ = http.DefaultClient.Do(delThReq)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/themes = %d", resp.StatusCode)
	}

	// 6. Tuesday & Wednesday list / get / delete / missing refresh 404.
	tueID, err := database.SaveTuesdayRun(ctx, db.TuesdayRunInput{WeekMonday: "2026-12-28", MonDate: "2026-12-28", TueDate: "2026-12-29"})
	if err != nil {
		t.Fatal(err)
	}
	wedID, err := database.SaveWednesdayRun(ctx, db.WednesdayRunInput{WeekMonday: "2026-12-28", MonDate: "2026-12-28", TueDate: "2026-12-29", WedDate: "2026-12-30"})
	if err != nil {
		t.Fatal(err)
	}
	for _, getPath := range []string{
		"/api/tuesday/runs?limit=10",
		fmt.Sprintf("/api/tuesday/%d", tueID),
		fmt.Sprintf("/api/tuesday/%d/export?pool=matched&format=codes", tueID),
		"/api/wednesday/runs?limit=10",
		fmt.Sprintf("/api/wednesday/%d", wedID),
		fmt.Sprintf("/api/wednesday/%d/export?pool=tuesday&format=csv", wedID),
	} {
		r, _ := http.Get(ts.URL + getPath)
		_ = r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d", getPath, r.StatusCode)
		}
	}
	// Also test POST /api/batches validation & real run, GET /api/tasks/{id}, and GET/DELETE /api/runs.
	resp, _ = http.Post(ts.URL+"/api/batches", "application/json", strings.NewReader(`{"market":"invalid"}`))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST /api/batches invalid market = %d, want 400", resp.StatusCode)
	}
	resp, _ = http.Post(ts.URL+"/api/batches", "application/json", strings.NewReader(`{"market":"ashare","strategies":["stage2"],"ashare_params":{"min_mcap":10}}`))
	var bTask TaskStatus
	_ = json.NewDecoder(resp.Body).Decode(&bTask)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted || bTask.TaskID == "" {
		t.Fatalf("POST /api/batches = %d %+v", resp.StatusCode, bTask)
	}
	tm.Wait()

	resp, _ = http.Get(ts.URL + "/api/tasks/" + bTask.TaskID)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/tasks/%s = %d", bTask.TaskID, resp.StatusCode)
	}
	resp, _ = http.Get(ts.URL + "/api/runs?market=ashare&limit=10")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/runs = %d", resp.StatusCode)
	}
	if bTask.RunID != nil {
		resp, _ = http.Get(fmt.Sprintf("%s/api/runs/%d", ts.URL, *bTask.RunID))
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/runs/%d = %d", *bTask.RunID, resp.StatusCode)
		}
		delRunReq, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/api/runs/%d", ts.URL, *bTask.RunID), nil)
		resp, _ = http.DefaultClient.Do(delRunReq)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("DELETE /api/runs/%d = %d", *bTask.RunID, resp.StatusCode)
		}
	}
	for _, missingPath := range []string{"/api/tuesday/99999/refresh", "/api/wednesday/99999/refresh"} {
		r, _ := http.Post(ts.URL+missingPath, "application/json", nil)
		_ = r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("POST %s = %d, want 404", missingPath, r.StatusCode)
		}
	}
	for _, delPath := range []string{fmt.Sprintf("/api/tuesday/%d", tueID), fmt.Sprintf("/api/wednesday/%d", wedID)} {
		dr, _ := http.NewRequest(http.MethodDelete, ts.URL+delPath, nil)
		r, _ := http.DefaultClient.Do(dr)
		_ = r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("DELETE %s = %d", delPath, r.StatusCode)
		}
	}

	// Cover bad query / path / Longbridge nil / validation branches.
	badGets := []struct {
		url  string
		want int
	}{
		{ts.URL + "/api/strategies?market=invalid", http.StatusBadRequest},
		{ts.URL + "/api/runs?limit=999", http.StatusBadRequest},
		{ts.URL + "/api/runs/bad", http.StatusBadRequest},
		{ts.URL + "/api/runs/99999", http.StatusNotFound},
		{ts.URL + "/api/runs/99999/export?format=bad", http.StatusBadRequest},
		{ts.URL + "/api/runs/99999/export", http.StatusNotFound},
		{ts.URL + "/api/kline/hk/00700", http.StatusBadRequest},
		{ts.URL + "/api/kline/ashare/600519?interval=monthly", http.StatusBadRequest},
		{ts.URL + "/api/stocks/lookup", http.StatusBadRequest},
		{ts.URL + "/api/stocks/lookup?symbol=600519&market=invalid", http.StatusBadRequest},
		{ts.URL + "/api/quotes/concepts?codes=", http.StatusOK},
		{ts.URL + "/api/quotes/live?codes=", http.StatusOK},
		{ts.URL + "/api/batches?limit=999", http.StatusBadRequest},
		{ts.URL + "/api/batches/bad", http.StatusBadRequest},
		{ts.URL + "/api/themes?market=bad", http.StatusBadRequest},
		{ts.URL + "/api/themes/bad/stocks", http.StatusBadRequest},
		{ts.URL + "/api/tuesday/runs?limit=0", http.StatusBadRequest},
		{ts.URL + "/api/tuesday/bad", http.StatusBadRequest},
		{ts.URL + "/api/tuesday/99999", http.StatusNotFound},
		{ts.URL + "/api/tuesday/99999/export?pool=bad", http.StatusBadRequest},
		{ts.URL + "/api/tuesday/99999/export?format=bad", http.StatusBadRequest},
		{ts.URL + "/api/tuesday/99999/export", http.StatusNotFound},
		{ts.URL + "/api/wednesday/runs?limit=0", http.StatusBadRequest},
		{ts.URL + "/api/wednesday/bad", http.StatusBadRequest},
		{ts.URL + "/api/wednesday/99999", http.StatusNotFound},
		{ts.URL + "/api/wednesday/99999/export?pool=bad", http.StatusBadRequest},
		{ts.URL + "/api/wednesday/99999/export?format=bad", http.StatusBadRequest},
		{ts.URL + "/api/wednesday/99999/export", http.StatusNotFound},
		{ts.URL + "/api/longbridge/status", http.StatusOK},
		{ts.URL + "/api/tasks/missing/events", http.StatusNotFound},
	}
	for _, tc := range badGets {
		r, err := http.Get(tc.url)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		if r.StatusCode != tc.want {
			t.Fatalf("GET %s = %d, want %d", tc.url, r.StatusCode, tc.want)
		}
	}

	r, _ := http.Post(ts.URL+"/api/tasks/nonexistent/cancel", "application/json", nil)
	_ = r.Body.Close()
	if r.StatusCode != http.StatusNotFound {
		t.Fatalf("POST cancel nonexistent = %d, want 404", r.StatusCode)
	}
	usRunID, _ := database.CreateRun(ctx, db.RunCreateInput{
		Market: "us", Strategy: "stage2", Status: "completed", Results: []map[string]any{{"symbol": "NVDA"}},
	})
	r, _ = http.Post(ts.URL+"/api/longbridge/sync", "application/json", strings.NewReader(fmt.Sprintf(`{"run_id":%d,"dry_run":true}`, usRunID)))
	_ = r.Body.Close()
	if r.StatusCode != http.StatusBadGateway {
		t.Fatalf("POST /api/longbridge/sync nil lb = %d, want 502", r.StatusCode)
	}
}

func TestPerRunRefreshLocksAllowDifferentRunsConcurrently(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "concurrent_refresh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()

	id1, err := database.SaveTuesdayRun(ctx, db.TuesdayRunInput{
		WeekMonday: "2026-12-28", MonDate: "2026-12-28", TueDate: "2026-12-29",
		CandidatePool: []map[string]any{{"code": "600519", "mon_amount": 1e9}},
	})
	if err != nil {
		t.Fatal(err)
	}
	id2, err := database.SaveTuesdayRun(ctx, db.TuesdayRunInput{
		WeekMonday: "2026-12-21", MonDate: "2026-12-21", TueDate: "2026-12-22",
		CandidatePool: []map[string]any{{"code": "000001", "mon_amount": 1e9}},
	})
	if err != nil {
		t.Fatal(err)
	}

	sh, _ := time.LoadLocation("Asia/Shanghai")
	tueNow := time.Date(2026, 12, 29, 10, 30, 0, 0, sh)
	run1Started := make(chan struct{})
	releaseRun1 := make(chan struct{})
	var once1 sync.Once

	svc := &errMockMarketService{
		onLiveQuotes: func(codes []string) ([]market.LiveQuote, error) {
			if len(codes) > 0 && codes[0] == "600519" {
				once1.Do(func() { close(run1Started) })
				<-releaseRun1
				return []market.LiveQuote{{Code: "600519", Price: 1500, Amount: 2e9, Time: "20261229103000"}}, nil
			}
			return []market.LiveQuote{{Code: "000001", Price: 12, Amount: 2e9, Time: "20261229103000"}}, nil
		},
	}

	ts := httptest.NewServer(NewHandler(Options{
		Mode:          config.ModeServer,
		RootCtx:       ctx,
		DB:            database,
		MarketService: svc,
		NowFn:         func() time.Time { return tueNow },
	}))
	defer ts.Close()

	done1 := make(chan int, 1)
	go func() {
		r, err := http.Post(fmt.Sprintf("%s/api/tuesday/%d/refresh", ts.URL, id1), "application/json", nil)
		if err != nil {
			done1 <- 0
			return
		}
		_ = r.Body.Close()
		done1 <- r.StatusCode
	}()

	<-run1Started
	// Refreshing run id2 must succeed immediately even while run id1 is waiting on external quote I/O!
	r2, err := http.Post(fmt.Sprintf("%s/api/tuesday/%d/refresh", ts.URL, id2), "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = r2.Body.Close()
	if r2.StatusCode != http.StatusOK {
		t.Fatalf("expected run2 to finish without blocking on run1, got %d", r2.StatusCode)
	}

	close(releaseRun1)
	if code := <-done1; code != http.StatusOK {
		t.Fatalf("expected run1 status 200, got %d", code)
	}
}

func TestProviderAdapterMethodsCoverage(t *testing.T) {
	stub := &errMockMarketService{
		bars:     []market.Bar{{Date: "2026-12-28", Open: 10, High: 11, Low: 9, Close: 10.5, Volume: 100, Amount: 1e6}},
		concepts: []string{"白酒概念"},
		snaps:    []market.AShareSnapshot{{Code: "600519", Name: "贵州茅台"}},
		usBatch:  map[string][]market.Bar{"CRWD": {{Date: "2026-12-28", Close: 100}}},
	}

	mp := NewMarketProvider(stub)
	if bars, src, err := mp.FetchAShareDaily(context.Background(), "600519", 10, false); err != nil || src != "mock" || len(bars) != 1 {
		t.Fatalf("FetchAShareDaily unexpected: len=%d src=%q err=%v", len(bars), src, err)
	}
	if cp, ok := mp.(screener.ConceptProvider); ok {
		c, err := cp.FetchCoreConcepts(context.Background(), "600519", false)
		if err != nil || len(c) != 1 {
			t.Fatalf("FetchCoreConcepts unexpected: %v err=%v", c, err)
		}
	}
	if usMap, src, err := mp.FetchUSDailyBatch(context.Background(), []string{"CRWD"}, "18mo", 2); err != nil || src == "" || len(usMap) != 1 {
		t.Fatalf("FetchUSDailyBatch unexpected: %+v src=%q err=%v", usMap, src, err)
	}

	tp := newTuesdayProvider(stub)
	if snaps, src, err := tp.FetchTopTurnoverSnapshots(context.Background(), 100, false); err != nil || src != "mock" || len(snaps) != 1 {
		t.Fatalf("FetchTopTurnoverSnapshots unexpected: len=%d src=%q err=%v", len(snaps), src, err)
	}
	if snaps, src, err := tp.FetchFullSnapshots(context.Background(), false); err != nil || src != "mock" || len(snaps) != 1 {
		t.Fatalf("FetchFullSnapshots unexpected: len=%d src=%q err=%v", len(snaps), src, err)
	}
	if bars, src, err := tp.FetchDaily(context.Background(), "600519", 10, false); err != nil || src != "mock" || len(bars) != 1 {
		t.Fatalf("FetchDaily unexpected: len=%d src=%q err=%v", len(bars), src, err)
	}
}

type errMockMarketService struct {
	market.MarketService
	err          error
	bars         []market.Bar
	concepts     []string
	snaps        []market.AShareSnapshot
	usBatch      map[string][]market.Bar
	onLiveQuotes func([]string) ([]market.LiveQuote, error)
}

func (m *errMockMarketService) FetchLiveQuotesWithOptions(_ context.Context, codes []string, _ market.LiveQuoteOptions) ([]market.LiveQuote, error) {
	if m.onLiveQuotes != nil {
		return m.onLiveQuotes(codes)
	}
	return nil, m.err
}

func (m *errMockMarketService) FetchAShareDaily(_ context.Context, _ string, _ int, _ bool) ([]market.Bar, string, error) {
	if m.err != nil {
		return nil, "", m.err
	}
	return m.bars, "mock", nil
}

func (m *errMockMarketService) FetchCoreConcepts(_ context.Context, _ string, _ bool) ([]string, error) {
	return m.concepts, m.err
}

func (m *errMockMarketService) FetchUSDailyBatch(_ context.Context, _ []string, _ string, _ int) (map[string][]market.Bar, int, error) {
	if m.err != nil {
		return nil, 1, m.err
	}
	return m.usBatch, 0, nil
}

func (m *errMockMarketService) FetchAShareSnapshots(_ context.Context, _ market.AShareSnapshotOptions) ([]market.AShareSnapshot, string, error) {
	return m.snaps, "mock", m.err
}

func (m *errMockMarketService) FetchAShareTopTurnover(_ context.Context, _ int, _ bool) ([]market.AShareSnapshot, string, error) {
	return m.snaps, "mock", m.err
}

func (m *errMockMarketService) GetTradingDays(_ context.Context, _ string, _ int) ([]string, error) {
	return []string{"2026-12-28"}, nil
}

func (m *errMockMarketService) LookupStock(_ context.Context, mkt, rawSymbol string) (*market.StockLookup, error) {
	return &market.StockLookup{
		Symbol: strings.ToUpper(strings.TrimSpace(rawSymbol)) + ".SH",
		Name:   "贵州茅台",
		Market: mkt,
		Source: "mock",
	}, nil
}

func (m *errMockMarketService) FetchAShareIndexDaily(_ context.Context, _ string, _ int, _ bool) ([]market.Bar, string, error) {
	return m.bars, "mock", m.err
}

func (m *errMockMarketService) ScanUSSnapshots(_ context.Context, _ []market.USScanQuery) ([]market.USSnapshot, string, error) {
	return nil, "mock", m.err
}

func (m *errMockMarketService) FetchUSDaily(_ context.Context, _, _ string) ([]market.Bar, string, string, error) {
	return m.bars, "", "mock", m.err
}

func (m *errMockMarketService) GetKline(_ context.Context, _, _, _ string) (*market.KlineData, error) {
	return nil, m.err
}

func readAllAndClose(rc interface{ Read([]byte) (int, error); Close() error }) ([]byte, error) {
	defer rc.Close()
	buf := make([]byte, 0, 512)
	tmp := make([]byte, 512)
	for {
		n, err := rc.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
		}
		if err != nil {
			return buf, nil
		}
	}
}
