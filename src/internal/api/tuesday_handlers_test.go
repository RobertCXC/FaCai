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

type fakeTuesdayAPIProvider struct{}

func (fakeTuesdayAPIProvider) FetchIndexDaily(_ context.Context, _ string, _ int, _ bool) ([]screener.Bar, error) {
	return []screener.Bar{
		{Date: "2026-12-25", Open: 3200, High: 3220, Low: 3190, Close: 3210, Volume: 1000, Amount: 1e11},
		{Date: "2026-12-28", Open: 3210, High: 3230, Low: 3200, Close: 3225, Volume: 1100, Amount: 1.2e11},
	}, nil
}

func (f fakeTuesdayAPIProvider) FetchTopTurnoverSnapshots(ctx context.Context, _ int, useProxy bool) ([]screener.AShareCandidate, string, error) {
	return f.FetchFullSnapshots(ctx, useProxy)
}

func (fakeTuesdayAPIProvider) FetchFullSnapshots(_ context.Context, _ bool) ([]screener.AShareCandidate, string, error) {
	return []screener.AShareCandidate{
		{Code: "600519", TXSymbol: "sh600519", Name: "贵州茅台", Board: "沪主板", AmountYuan: ptrF(4e9), MCapYuan: ptrF(1.9e12)},
		{Code: "000001", TXSymbol: "sz000001", Name: "平安银行", Board: "深主板", AmountYuan: ptrF(2e9), MCapYuan: ptrF(2.3e11)},
	}, "fake-tue", nil
}

func (fakeTuesdayAPIProvider) FetchDaily(_ context.Context, code string, _ int, _ bool) ([]screener.Bar, string, error) {
	if code == "600519" {
		// Mon high (1500) <= prev high (1510) -> retained in frozen candidate pool!
		return []screener.Bar{
			{Date: "2026-12-25", Open: 1500, High: 1510, Low: 1490, Close: 1502, Volume: 20000, Amount: 3e9},
			{Date: "2026-12-28", Open: 1496, High: 1500, Low: 1485, Close: 1498, Volume: 25000, Amount: 4e9},
		}, "fake-tue", nil
	}
	// 000001: Mon high (12.5) > prev high (12.0) -> excluded from Tuesday candidate pool!
	return []screener.Bar{
		{Date: "2026-12-25", Open: 11.8, High: 12.0, Low: 11.7, Close: 11.9, Volume: 10000, Amount: 1.5e9},
		{Date: "2026-12-28", Open: 11.9, High: 12.5, Low: 11.8, Close: 12.3, Volume: 15000, Amount: 2e9},
	}, "fake-tue", nil
}

func (fakeTuesdayAPIProvider) FetchIntradayCumAmounts(_ context.Context, _ string, _ string, _ bool) ([]float64, string, error) {
	curve := make([]float64, screener.TuesdayMinuteSlots)
	for i := range curve {
		curve[i] = float64(i+1) * 1e7 // slot 60 (10:30) = 6.1e8, slot 240 (15:00) = 2.41e9
	}
	return curve, "tx_day", nil
}

func (fakeTuesdayAPIProvider) FetchCoreConcepts(_ context.Context, _ string, _ bool) ([]string, error) {
	return []string{"白酒概念"}, nil
}

func TestTuesdayEndpointsFreezeRefreshAndIsolationFromWednesday(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "tuesday.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()

	// Seed an existing Wednesday run to prove Tuesday never overwrites Wednesday.
	wedID, err := database.SaveWednesdayRun(ctx, db.WednesdayRunInput{
		WeekMonday: "2026-12-21",
		MonDate:    "2026-12-21",
		TueDate:    "2026-12-22",
		WedDate:    "2026-12-23",
		OverlapPool: []map[string]any{
			{"code": "600519", "name": "贵州茅台"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Mock Tencent qt.gtimg.cn live quote for Tuesday 2026-12-29 10:30:00.
	quoteUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fields := make([]string, 45)
		fields[0] = "1"
		fields[1] = "MOUTAI"
		fields[2] = "600519"
		fields[3] = "1515.00"
		fields[4] = "1498.00"
		fields[5] = "1500.00"
		fields[6] = "12000"
		fields[30] = "20261229103000"
		fields[32] = "1.13"
		fields[33] = "1520.00"
		fields[34] = "1495.00"
		fields[35] = "1515.00/12000/1200000000" // 1.2B > 0.61B Monday 10:30!
		fields[37] = "120000.00"
		_, _ = fmt.Fprintf(w, `v_sh600519="%s";`, strings.Join(fields, "~"))
	}))
	defer quoteUpstream.Close()

	mkt := market.NewClient(market.ClientOptions{
		Endpoints: market.Endpoints{
			TencentQuoteURL: quoteUpstream.URL + "/q=",
		},
	})

	sh, _ := time.LoadLocation("Asia/Shanghai")
	tm := NewTaskManager(ctx, database, &fakeMarketProvider{}, sh)
	tm.SetTuesdayProvider(fakeTuesdayAPIProvider{})

	handler := NewHandler(Options{
		Mode:        config.ModeServer,
		RootCtx:     ctx,
		DB:          database,
		Market:      mkt,
		TaskManager: tm,
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()

	// Validate top_n bounds.
	for _, bad := range []string{`{"top_n":0}`, `{"top_n":10001}`} {
		resp, err := http.Post(srv.URL+"/api/tuesday/run", "application/json", strings.NewReader(bad))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("POST /api/tuesday/run %s status=%d want 400", bad, resp.StatusCode)
		}
	}

	// Start Tuesday freeze run.
	resp, err := http.Post(srv.URL+"/api/tuesday/run", "application/json", strings.NewReader(`{"top_n":2500,"workers":4}`))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusAccepted {
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("POST /api/tuesday/run status=%d body=%s", resp.StatusCode, body)
	}
	var task TaskStatus
	_ = json.NewDecoder(resp.Body).Decode(&task)
	_ = resp.Body.Close()

	sseResp, err := http.Get(srv.URL + "/api/tasks/" + task.TaskID + "/events")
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
		t.Fatalf("unexpected tuesday task: %+v", finalTask)
	}
	tueID := *finalTask.RunID

	// Seed a local active theme for 600519 to verify user_themes enrichment.
	th, err := database.CreateTheme(ctx, "消费主线", "ashare", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.AddStockToTheme(ctx, th.ID, db.ThemeStockCreateInput{
		Symbol: "600519.SH",
		Name:   "贵州茅台",
		Market: "ashare",
	}); err != nil {
		t.Fatal(err)
	}

	// Verify GET /api/tuesday/latest.
	resp, err = http.Get(srv.URL + "/api/tuesday/latest")
	if err != nil {
		t.Fatal(err)
	}
	var detail db.TuesdayRunDetail
	if err := json.NewDecoder(resp.Body).Decode(&detail); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if detail.ID != tueID || detail.TopN != 2500 || len(detail.CandidatePool) != 1 || detail.CandidatePool[0]["code"] != "600519" {
		t.Fatalf("unexpected /api/tuesday/latest: %+v", detail)
	}
	coreRaw, _ := detail.CandidatePool[0]["core_themes"].([]any)
	userRaw, _ := detail.CandidatePool[0]["user_themes"].([]any)
	if len(coreRaw) != 1 || coreRaw[0] != "白酒概念" {
		t.Fatalf("expected core_themes [白酒概念], got %#v", detail.CandidatePool[0]["core_themes"])
	}
	if len(userRaw) != 1 || userRaw[0] != "消费主线" {
		t.Fatalf("expected user_themes [消费主线], got %#v", detail.CandidatePool[0]["user_themes"])
	}

	// Verify export endpoints for candidate pool.
	resp, err = http.Get(fmt.Sprintf("%s/api/tuesday/%d/export?pool=candidate&format=csv", srv.URL, tueID))
	if err != nil {
		t.Fatal(err)
	}
	csvBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !bytes.HasPrefix(csvBytes, []byte{0xef, 0xbb, 0xbf}) ||
		!strings.Contains(string(csvBytes), "600519") ||
		!strings.Contains(string(csvBytes), "白酒概念") ||
		!strings.Contains(string(csvBytes), "消费主线") {
		t.Fatalf("unexpected candidate CSV: %q", string(csvBytes))
	}

	// Verify Wednesday run remained completely untouched!
	wedStill, err := database.GetWednesdayRun(ctx, wedID)
	if err != nil || wedStill == nil || len(wedStill.OverlapPool) != 1 || wedStill.OverlapPool[0]["code"] != "600519" {
		t.Fatalf("Wednesday run was unexpectedly affected: %+v err=%v", wedStill, err)
	}
}

func TestTuesdayRefreshWithChiRouterAndDeterministicClock(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "tuesday_refresh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()

	th, err := database.CreateTheme(ctx, "高端消费", "ashare", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.AddStockToTheme(ctx, th.ID, db.ThemeStockCreateInput{
		Symbol: "600519.SH",
		Name:   "贵州茅台",
		Market: "ashare",
	}); err != nil {
		t.Fatal(err)
	}

	curve := make([]float64, screener.TuesdayMinuteSlots)
	for i := range curve {
		curve[i] = float64(i+1) * 1e7 // slot 60 (10:30) = 6.1e8
	}
	runID, err := database.SaveTuesdayRun(ctx, db.TuesdayRunInput{
		WeekMonday:    "2026-12-28",
		PrevTradeDate: "2026-12-25",
		MonDate:       "2026-12-28",
		TueDate:       "2026-12-29",
		TopN:          2500,
		CandidatePool: []map[string]any{
			{"code": "600519", "name": "贵州茅台", "board": "沪主板", "industry": "白酒", "core_themes": []string{"白酒概念"}, "mon_amount_rank": 1, "mon_amount": 2.41e9, "mon_high": 1500.0, "prev_high": 1510.0},
			{"code": "688981", "name": "中芯国际", "board": "科创板", "mon_amount_rank": 2, "mon_amount": 2.41e9, "mon_high": 110.0, "prev_high": 112.0},
		},
		Curves: map[string][]float64{
			"600519": curve,
			"688981": curve,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	quoteUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f1 := make([]string, 45)
		f1[0], f1[1], f1[2], f1[3], f1[30], f1[32], f1[35], f1[37] = "1", "MOUTAI", "600519", "1515.00", "20261229103000", "1.13", "1515/100/1200000000", "120000"
		f2 := make([]string, 45)
		f2[0], f2[1], f2[2], f2[3], f2[30], f2[32], f2[35], f2[37] = "1", "SMIC", "688981", "109.00", "20261229103000", "-0.50", "109/100/300000000", "30000"
		_, _ = fmt.Fprintf(w, `v_sh600519="%s";v_sh688981="%s";`, strings.Join(f1, "~"), strings.Join(f2, "~"))
	}))
	defer quoteUpstream.Close()

	mkt := market.NewClient(market.ClientOptions{
		Endpoints: market.Endpoints{TencentQuoteURL: quoteUpstream.URL + "/q="},
	})
	sh, _ := time.LoadLocation("Asia/Shanghai")
	tueNow := time.Date(2026, 12, 29, 10, 30, 5, 0, sh)

	h := NewHandler(Options{
		Mode:    config.ModeServer,
		RootCtx: ctx,
		DB:      database,
		Market:  mkt,
		NowFn:   func() time.Time { return tueNow },
	})
	ts := httptest.NewServer(h)
	defer ts.Close()

	resp, err := http.Post(fmt.Sprintf("%s/api/tuesday/%d/refresh", ts.URL, runID), "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		MarketState    string           `json:"market_state"`
		AsOfTime       string           `json:"as_of_time"`
		CandidateCount int              `json:"candidate_count"`
		MatchedCount   int              `json:"matched_count"`
		MatchedPool    []map[string]any `json:"matched_pool"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || res.MarketState != "trading" || res.AsOfTime != "10:30" || res.CandidateCount != 2 || res.MatchedCount != 1 {
		t.Fatalf("unexpected refresh response: status=%d %+v", resp.StatusCode, res)
	}
	if res.MatchedPool[0]["code"] != "600519" {
		t.Fatalf("expected 600519 matched, got %+v", res.MatchedPool[0])
	}
	if res.MatchedPool[0]["industry"] != "白酒" {
		t.Fatalf("expected matched industry 白酒, got %#v", res.MatchedPool[0]["industry"])
	}
	if coreRaw, _ := res.MatchedPool[0]["core_themes"].([]any); len(coreRaw) != 1 || coreRaw[0] != "白酒概念" {
		t.Fatalf("expected matched core_themes [白酒概念], got %#v", res.MatchedPool[0]["core_themes"])
	}
	if userRaw, _ := res.MatchedPool[0]["user_themes"].([]any); len(userRaw) != 1 || userRaw[0] != "高端消费" {
		t.Fatalf("expected matched user_themes [高端消费], got %#v", res.MatchedPool[0]["user_themes"])
	}
}
