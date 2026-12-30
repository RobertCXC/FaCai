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
		fields[35] = "1515.00/12000/4500000000" // 4.5B > 4.0B Monday full-day!
		fields[37] = "450000.00"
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
	})
	if err != nil {
		t.Fatal(err)
	}

	quoteUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f1 := make([]string, 45)
		// 600519: 2.60B > 2.41B Monday full-day -> MATCHED!
		f1[0], f1[1], f1[2], f1[3], f1[30], f1[32], f1[35], f1[37] = "1", "MOUTAI", "600519", "1515.00", "20261229103000", "1.13", "1515/100/2600000000", "260000"
		f2 := make([]string, 45)
		// 688981: 1.20B <= 2.41B Monday full-day -> NOT MATCHED!
		f2[0], f2[1], f2[2], f2[3], f2[30], f2[32], f2[35], f2[37] = "1", "SMIC", "688981", "109.00", "20261229103000", "-0.50", "109/100/1200000000", "120000"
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

func TestTuesdayWindow3HTTPAtomicTransferAndPostCloseFreeze(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "tuesday_w3.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()

	th, err := database.CreateTheme(ctx, "突破主线", "ashare", "")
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

	// Seed run with 3 candidates; 600519 and 300750 will enter Window 2 on Tuesday close, 000001 will not.
	runID, err := database.SaveTuesdayRun(ctx, db.TuesdayRunInput{
		WeekMonday:    "2026-12-28",
		PrevTradeDate: "2026-12-25",
		MonDate:       "2026-12-28",
		TueDate:       "2026-12-29",
		WedDate:       "2026-12-30",
		TopN:          2500,
		CandidatePool: []map[string]any{
			{"code": "600519", "name": "贵州茅台", "board": "沪主板", "industry": "白酒", "core_themes": []string{"白酒概念"}, "mon_amount_rank": 1, "mon_amount": 2.0e9, "mon_high": 1500.0, "prev_high": 1510.0},
			{"code": "300750", "name": "宁德时代", "board": "创业板", "industry": "电池", "core_themes": []string{"锂电池"}, "mon_amount_rank": 2, "mon_amount": 2.0e9, "mon_high": 200.0, "prev_high": 205.0},
			{"code": "000001", "name": "平安银行", "board": "深主板", "mon_amount_rank": 3, "mon_amount": 3.0e9, "mon_high": 12.0, "prev_high": 12.5},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	sh, _ := time.LoadLocation("Asia/Shanghai")
	curNow := time.Date(2026, 12, 29, 15, 1, 0, 0, sh)
	phase := "tue_close"

	quoteUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mk := func(code, name, price, high, ts, chg, amtYuan, amtWan string) string {
			f := make([]string, 45)
			f[0], f[1], f[2], f[3], f[30], f[32], f[33], f[34], f[35], f[37] = "1", name, code, price, ts, chg, high, price, price+"/100/"+amtYuan, amtWan
			return fmt.Sprintf(`v_%s="%s";`, map[string]string{"600519": "sh600519", "300750": "sz300750", "000001": "sz000001"}[code], strings.Join(f, "~"))
		}
		switch phase {
		case "tue_close":
			// 600519 (high 1520, amt 3B > 2B) & 300750 (high 210, amt 2.5B > 2B) match Window 2; 000001 (amt 1B <= 3B) does not.
			_, _ = io.WriteString(w,
				mk("600519", "MOUTAI", "1515.00", "1520.00", "20261229150000", "1.10", "3000000000", "300000")+
					mk("300750", "CATL", "208.00", "210.00", "20261229150000", "1.50", "2500000000", "250000")+
					mk("000001", "PAB", "11.90", "12.10", "20261229150000", "-0.50", "1000000000", "100000"))
		case "wed_1000":
			// Wednesday 10:00: 600519 breaks tue_high (1521 > 1520) with low amount; 300750 ties tue_high (210 == 210 -> stays in W2);
			// 000001 has huge amount & high on Wednesday, but was NOT in frozen Window 2 so must never enter W2 or W3!
			_, _ = io.WriteString(w,
				mk("600519", "MOUTAI", "1519.00", "1521.00", "20261230100000", "0.26", "50000000", "5000")+
					mk("300750", "CATL", "209.00", "210.00", "20261230100000", "0.48", "9000000000", "900000")+
					mk("000001", "PAB", "13.00", "13.10", "20261230100000", "9.24", "9000000000", "900000"))
		case "wed_close":
			// Wednesday 15:00 close: 600519 price pulls back (high 1525), must NEVER write back to Window 2; 300750 still 209.5 <= 210 -> stays in W2.
			_, _ = io.WriteString(w,
				mk("600519", "MOUTAI", "1505.00", "1525.00", "20261230150000", "-0.66", "800000000", "80000")+
					mk("300750", "CATL", "207.00", "209.50", "20261230150000", "-0.48", "9500000000", "950000"))
		case "after_wed_close":
			// Even if quote later showed 300750 high 220, Window 3 is already frozen post-close so 300750 must NOT transfer!
			_, _ = io.WriteString(w,
				mk("600519", "MOUTAI", "1505.00", "1525.00", "20261230150500", "-0.66", "800000000", "80000")+
					mk("300750", "CATL", "218.00", "220.00", "20261230150500", "4.80", "9900000000", "990000"))
		}
	}))
	defer quoteUpstream.Close()

	// Offline stub for kline endpoint so QFQ sync degrades quickly without network wait.
	klineStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer klineStub.Close()

	mkt := market.NewClient(market.ClientOptions{
		Endpoints: market.Endpoints{
			TencentQuoteURL:   quoteUpstream.URL + "/q=",
			TencentKlineURL:   klineStub.URL,
			EastmoneyKlineURL: klineStub.URL,
		},
	})

	h := NewHandler(Options{
		Mode:    config.ModeServer,
		RootCtx: ctx,
		DB:      database,
		Market:  mkt,
		NowFn:   func() time.Time { return curNow },
	})
	ts := httptest.NewServer(h)
	defer ts.Close()

	type refreshDTO struct {
		MarketState   string           `json:"market_state"`
		Window2Frozen bool             `json:"window2_frozen"`
		Window3Frozen bool             `json:"window3_frozen"`
		MatchedPool   []map[string]any `json:"matched_pool"`
		Window3Pool   []map[string]any `json:"window3_pool"`
	}
	doRefresh := func() refreshDTO {
		t.Helper()
		resp, err := http.Post(fmt.Sprintf("%s/api/tuesday/%d/refresh", ts.URL, runID), "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(resp.Body)
			t.Fatalf("refresh status=%d body=%s", resp.StatusCode, b)
		}
		var out refreshDTO
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// Step 1: Tuesday 15:01 close freezes Window 2 with [600519, 300750].
	r1 := doRefresh()
	if !r1.Window2Frozen || len(r1.MatchedPool) != 2 || len(r1.Window3Pool) != 0 {
		t.Fatalf("step1 Tuesday close expected frozen W2=2 W3=0, got %+v", r1)
	}

	// Step 2: Wednesday 10:00 intraday -> 600519 atomically moves to W3 and leaves W2; 300750 (tie) remains in W2; 000001 never enters W2.
	phase = "wed_1000"
	curNow = time.Date(2026, 12, 30, 10, 0, 5, 0, sh)
	r2 := doRefresh()
	if r2.MarketState != "wed_trading" || r2.Window3Frozen {
		t.Fatalf("step2 expected wed_trading unfrozen W3, got %+v", r2)
	}
	if len(r2.Window3Pool) != 1 || r2.Window3Pool[0]["code"] != "600519" {
		t.Fatalf("step2 expected 600519 in W3, got %+v", r2.Window3Pool)
	}
	if len(r2.MatchedPool) != 1 || r2.MatchedPool[0]["code"] != "300750" {
		t.Fatalf("step2 expected only 300750 remaining in W2, got %+v", r2.MatchedPool)
	}
	if userThemes, _ := r2.Window3Pool[0]["user_themes"].([]any); len(userThemes) != 1 || userThemes[0] != "突破主线" {
		t.Fatalf("step2 expected W3 user_themes=[突破主线], got %#v", r2.Window3Pool[0]["user_themes"])
	}

	// Step 3: Wednesday 15:01 close -> 600519 stays in W3 (never written back to W2), W3 becomes frozen.
	phase = "wed_close"
	curNow = time.Date(2026, 12, 30, 15, 1, 0, 0, sh)
	r3 := doRefresh()
	if r3.MarketState != "wed_closed" || !r3.Window3Frozen || len(r3.Window3Pool) != 1 || len(r3.MatchedPool) != 1 {
		t.Fatalf("step3 expected wed_closed W3=1 W2=1, got %+v", r3)
	}

	// Step 4: Post-close refresh -> stops transferring even if 300750 quote has high 220.
	phase = "after_wed_close"
	curNow = time.Date(2026, 12, 30, 15, 6, 0, 0, sh)
	r4 := doRefresh()
	if !r4.Window3Frozen || len(r4.Window3Pool) != 1 || len(r4.MatchedPool) != 1 || r4.MatchedPool[0]["code"] != "300750" {
		t.Fatalf("step4 expected post-close transfer halted, got %+v", r4)
	}

	// Step 5: Export Window 3 CSV.
	expResp, err := http.Get(fmt.Sprintf("%s/api/tuesday/%d/export?pool=window3&format=csv", ts.URL, runID))
	if err != nil {
		t.Fatal(err)
	}
	expBytes, _ := io.ReadAll(expResp.Body)
	_ = expResp.Body.Close()
	if expResp.StatusCode != http.StatusOK || !strings.Contains(string(expBytes), "突破主线") || !strings.Contains(string(expBytes), "600519") {
		t.Fatalf("unexpected window3 export: status=%d body=%q", expResp.StatusCode, string(expBytes))
	}
}

func TestTuesdayWednesdayPreMarketDoesNotLockQFQHigh(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "tuesday_qfq_premarket.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()

	runID, err := database.SaveTuesdayRun(ctx, db.TuesdayRunInput{
		WeekMonday:    "2026-12-28",
		PrevTradeDate: "2026-12-25",
		MonDate:       "2026-12-28",
		TueDate:       "2026-12-29",
		WedDate:       "2026-12-30",
		TopN:          2500,
		FrozenAt:      "2026-12-28 15:05:00",
		CandidatePool: []map[string]any{
			{"code": "600519", "symbol": "600519.SH", "tx_symbol": "sh600519", "name": "贵州茅台", "mon_amount": 2e9},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Freeze Window 2 on Tuesday close with unadjusted tue_high=100.00.
	if _, _, err := database.UpdateTuesdayWindow2(ctx, runID, []map[string]any{
		{"code": "600519", "symbol": "600519.SH", "tx_symbol": "sh600519", "name": "贵州茅台", "mon_amount": 2e9, "tue_high": 100.0, "tue_amount": 3e9},
	}, true, "15:00", "15:01:00"); err != nil {
		t.Fatal(err)
	}

	sh, _ := time.LoadLocation("Asia/Shanghai")
	curNow := time.Date(2026, 12, 30, 8, 50, 0, 0, sh) // Wed pre-market (< 09:25)

	klineCalls := 0
	klineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		klineCalls++
		// Ex-dividend adjusted Tuesday bar: tue_high drops from 100.0 to 50.0!
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"sh600519": map[string]any{
					"qfqday": [][]any{
						{"2026-12-29", "49.0", "49.5", "50.0", "48.5", "100000", "{}", "0", "300000"},
					},
				},
			},
		})
	}))
	defer klineSrv.Close()

	quoteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f := make([]string, 45)
		f[0], f[1], f[2], f[3], f[30], f[32], f[33], f[34], f[35], f[37] = "1", "MOUTAI", "600519", "51.00", "20261230093500", "3.03", "52.00", "49.80", "51.00/100/500000000", "50000"
		_, _ = fmt.Fprintf(w, `v_sh600519="%s";`, strings.Join(f, "~"))
	}))
	defer quoteSrv.Close()

	mkt := market.NewClient(market.ClientOptions{
		Endpoints: market.Endpoints{
			TencentKlineURL: klineSrv.URL + "?param=",
			TencentQuoteURL: quoteSrv.URL + "/q=",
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

	postRefresh := func() map[string]any {
		t.Helper()
		resp, err := http.Post(fmt.Sprintf("%s/api/tuesday/%d/refresh", ts.URL, runID), "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// 1. Pre-market (08:50 < 09:25): must NOT sync QFQ or set tue_high_qfq_date.
	rPre := postRefresh()
	if rPre["market_state"] != "wed_pre_market" || klineCalls != 0 {
		t.Fatalf("expected wed_pre_market with 0 QFQ kline calls, got state=%v klineCalls=%d", rPre["market_state"], klineCalls)
	}
	w2Pre := rPre["matched_pool"].([]any)[0].(map[string]any)
	if w2Pre["tue_high"] != 100.0 || w2Pre["tue_high_qfq_date"] != nil {
		t.Fatalf("expected pre-market tue_high=100 untouched and no qfq date lock, got %+v", w2Pre)
	}

	// 2. After 09:25 (09:35): QFQ sync runs, updates tue_high to 50.0, and Wed high 52.0 > 50.0 transfers to W3!
	curNow = time.Date(2026, 12, 30, 9, 35, 0, 0, sh)
	rOpen := postRefresh()
	if rOpen["market_state"] != "wed_trading" || klineCalls == 0 {
		t.Fatalf("expected wed_trading with QFQ kline sync, got state=%v klineCalls=%d", rOpen["market_state"], klineCalls)
	}
	w3 := rOpen["window3_pool"].([]any)
	if len(w3) != 1 || w3[0].(map[string]any)["tue_high"] != 50.0 {
		t.Fatalf("expected 600519 transferred to W3 with synced tue_high=50.0, got %+v", w3)
	}
}

