package screener

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type spyBatchProvider struct {
	mu sync.Mutex

	ashareSnapCalls   int
	ashareDailyCalls  map[string]int
	ashareDailyLimit  []int
	ashareLimitByCode map[string]int
	ashareSnaps       []AShareCandidate
	ashareDaily      map[string][]Bar
	ashareDelay      time.Duration

	usSnapCalls  []string
	usBatchCalls int
	usBatchRange []string
	usBatchSyms  [][]string
	usSnaps      map[string][]USCandidate
	usDaily      map[string][]Bar
	usDelay      time.Duration
}

func (s *spyBatchProvider) FetchAShareSnapshots(ctx context.Context, minAvgAmountYi float64, useProxy bool) ([]AShareCandidate, string, error) {
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	s.mu.Lock()
	s.ashareSnapCalls++
	s.mu.Unlock()
	return s.ashareSnaps, "Spy腾讯", nil
}

func (s *spyBatchProvider) FetchAShareDaily(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, string, error) {
	if s.ashareDelay > 0 {
		select {
		case <-time.After(s.ashareDelay):
		case <-ctx.Done():
			return nil, "", ctx.Err()
		}
	}
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	s.mu.Lock()
	if s.ashareDailyCalls == nil {
		s.ashareDailyCalls = map[string]int{}
	}
	if s.ashareLimitByCode == nil {
		s.ashareLimitByCode = map[string]int{}
	}
	s.ashareDailyCalls[code]++
	s.ashareDailyLimit = append(s.ashareDailyLimit, limit)
	s.ashareLimitByCode[code] = limit
	s.mu.Unlock()

	bars, ok := s.ashareDaily[code]
	if !ok {
		return nil, "", fmt.Errorf("missing %s", code)
	}
	return bars, "tx", nil
}

func (s *spyBatchProvider) FetchUSSnapshots(ctx context.Context, strategy string, top int) ([]USCandidate, string, error) {
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	s.mu.Lock()
	s.usSnapCalls = append(s.usSnapCalls, strategy)
	s.mu.Unlock()
	if rows, ok := s.usSnaps[strategy]; ok {
		return rows, "TradingView", nil
	}
	return s.usSnaps["*"], "TradingView", nil
}

func (s *spyBatchProvider) FetchUSDailyBatch(ctx context.Context, symbols []string, rng string, workers int) (map[string][]Bar, string, error) {
	if s.usDelay > 0 {
		select {
		case <-time.After(s.usDelay):
		case <-ctx.Done():
			return nil, "", ctx.Err()
		}
	}
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	s.mu.Lock()
	s.usBatchCalls++
	s.usBatchRange = append(s.usBatchRange, rng)
	copied := make([]string, len(symbols))
	copy(copied, symbols)
	s.usBatchSyms = append(s.usBatchSyms, copied)
	s.mu.Unlock()
	return s.usDaily, "YahooV8", nil
}

func loadSeriesFromGolden(t *testing.T, name string) map[string][]Bar {
	t.Helper()
	var fx struct {
		Series map[string][]Bar `json:"series"`
	}
	loadGoldenJSON(t, name, &fx)
	return fx.Series
}

func makeAShareSnapFromBars(code, name string, bars []Bar, chg, volRatio, p60, p52 float64) AShareCandidate {
	last := bars[len(bars)-1]
	return AShareCandidate{
		Code:         code,
		Name:         name,
		Board:        ClassifyBoard(code),
		Close:        ptrFloat(last.Close),
		ChangePct:    ptrFloat(chg),
		AmplitudePct: ptrFloat(3.2),
		High:         ptrFloat(last.High),
		Low:          ptrFloat(last.Low),
		VolumeHand:   ptrFloat(last.Volume),
		AmountYuan:   ptrFloat(last.Amount),
		TurnoverPct:  ptrFloat(2.5),
		VolRatio:     ptrFloat(volRatio),
		MCapYuan:     ptrFloat(180e8),
		Perf60D:      ptrFloat(p60),
		Perf52W:      ptrFloat(p52),
		ListDate:     ptrInt(20160101),
	}
}

func TestRunAShareBatchDedupAllChartStrategiesAndWeeklyLen(t *testing.T) {
	series := loadSeriesFromGolden(t, "chart_patterns_ashare.json")
	klineMap := map[string][]Bar{
		"000001": series["vcp_breakout"],
		"000002": series["pp_squeezed_ok"],
		"000003": series["np_cn_limit_up"],
		"000004": series["ep_htf_flag"],
		"000005": series["wk_breakout_mid2"],
	}
	snaps := []AShareCandidate{
		makeAShareSnapFromBars("000001", "VCP股", klineMap["000001"], 2.8, 1.8, 18.0, 35.0),
		makeAShareSnapFromBars("000002", "口袋股", klineMap["000002"], 3.1, 1.9, 15.0, 30.0),
		makeAShareSnapFromBars("000003", "二波股", klineMap["000003"], 2.2, 1.2, 16.0, 28.0),
		makeAShareSnapFromBars("000004", "EP股", klineMap["000004"], 4.5, 1.4, 22.0, 40.0),
		makeAShareSnapFromBars("000005", "周线股", klineMap["000005"], 2.9, 1.9, 12.0, 25.0),
	}

	spy := &spyBatchProvider{ashareSnaps: snaps, ashareDaily: klineMap}
	params := DefaultAShareParams()
	params.ScanLimit = 100
	params.Workers = 4
	params.CleanChartFilter = true

	var lastCounts map[string]int
	var progressEvents atomic.Int32
	out, err := RunAShareBatch(
		context.Background(),
		spy,
		ChartStrategyIDs,
		params,
		func(stage string, progress float64, done, total, kept int, logLine string, counts map[string]int) {
			progressEvents.Add(1)
			if counts != nil {
				lastCounts = counts
			}
		},
	)
	if err != nil {
		t.Fatalf("RunAShareBatch failed: %v", err)
	}
	if spy.ashareSnapCalls != 1 {
		t.Fatalf("FetchAShareSnapshots calls=%d, want 1", spy.ashareSnapCalls)
	}
	if len(spy.ashareDailyCalls) != 5 {
		t.Fatalf("unique daily calls=%d, want 5", len(spy.ashareDailyCalls))
	}
	for code, cnt := range spy.ashareDailyCalls {
		if cnt != 1 {
			t.Errorf("daily fetched %d times for %s, want 1", cnt, code)
		}
	}
	for _, lim := range spy.ashareDailyLimit {
		if lim != WeeklyAShareKlineLen {
			t.Errorf("expected kline limit %d when weekly_breakout present, got %d", WeeklyAShareKlineLen, lim)
		}
	}
	if out.DedupSavedRequests <= 0 {
		t.Errorf("expected DedupSavedRequests > 0, got %d", out.DedupSavedRequests)
	}
	if len(out.Runs) != 5 {
		t.Fatalf("len(out.Runs)=%d, want 5", len(out.Runs))
	}
	if progressEvents.Load() == 0 || len(lastCounts) != 5 {
		t.Errorf("expected progress callbacks with 5 strategy counts, got events=%d counts=%v", progressEvents.Load(), lastCounts)
	}

	byStrat := map[string][]string{}
	for _, r := range out.Runs {
		if r.Results == nil || r.FunnelSteps == nil || r.PatternCounts == nil {
			t.Errorf("run %s has nil slice field", r.Strategy)
		}
		if len(r.FunnelSteps) != 8 {
			t.Errorf("run %s funnel steps=%d, want 8 (clean_chart_filter=true)", r.Strategy, len(r.FunnelSteps))
		}
		codes := make([]string, len(r.Results))
		for i, row := range r.Results {
			codes[i], _ = row["code"].(string)
		}
		byStrat[r.Strategy] = codes
	}

	wantHits := map[string]string{
		"vcp":             "000001",
		"pocket_pivot":    "000002",
		"n_pullback":      "000003",
		"ep_htf":          "000004",
		"weekly_breakout": "000005",
	}
	for strat, code := range wantHits {
		found := false
		for _, c := range byStrat[strat] {
			if c == code {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("strategy %s missing expected hit %s (got %v)", strat, code, byStrat[strat])
		}
	}

	// Verify MidAShareKlineLen (280) bars when weekly_breakout is NOT included
	spy280 := &spyBatchProvider{ashareSnaps: snaps, ashareDaily: klineMap}
	if _, err := RunAShareBatch(context.Background(), spy280, []string{"vcp", "pocket_pivot"}, params, nil); err != nil {
		t.Fatalf("RunAShareBatch(vcp,pocket_pivot) failed: %v", err)
	}
	for _, lim := range spy280.ashareDailyLimit {
		if lim != MidAShareKlineLen {
			t.Errorf("expected kline limit %d without weekly_breakout, got %d", MidAShareKlineLen, lim)
		}
	}

	// Verify JSON marshaling produces arrays (no null slices)
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal BatchOutput failed: %v", err)
	}
	if len(raw) == 0 {
		t.Fatal("empty JSON")
	}
}

func TestRunUSBatchSharedFetchRangeAndTradeDate(t *testing.T) {
	series := loadSeriesFromGolden(t, "chart_patterns_us.json")
	usVCP := series["vcp_breakout"]
	usWK := series["wk_breakout_mid2"]

	snaps := []USCandidate{
		{
			Symbol: "VCPX", Name: "VCP Corp", Exchange: "NASDAQ",
			Close: ptrFloat(usVCP[len(usVCP)-1].Close), ChangePct: ptrFloat(3.0),
			AvgVolume30D: ptrFloat(200000), MarketCap: ptrFloat(12e9),
			High52W: ptrFloat(31.0), Low52W: ptrFloat(10.0),
		},
		{
			Symbol: "BRK.B", Name: "Weekly Corp", Exchange: "NYSE",
			Close: ptrFloat(usWK[len(usWK)-1].Close), ChangePct: ptrFloat(2.5),
			AvgVolume30D: ptrFloat(100000), MarketCap: ptrFloat(18e9),
			High52W: ptrFloat(30.0), Low52W: ptrFloat(18.0),
		},
	}

	spy := &spyBatchProvider{
		usSnaps: map[string][]USCandidate{"*": snaps},
		usDaily: map[string][]Bar{
			"VCPX":  usVCP,
			"BRK-B": usWK,
		},
	}

	params := DefaultUSParams()
	params.Top = 30
	params.UseYFinance = true
	params.CleanChartFilter = true

	out, err := RunUSBatch(context.Background(), spy, []string{"vcp", "weekly_breakout"}, params, nil)
	if err != nil {
		t.Fatalf("RunUSBatch failed: %v", err)
	}
	if spy.usBatchCalls != 1 {
		t.Fatalf("FetchUSDailyBatch calls=%d, want 1", spy.usBatchCalls)
	}
	if spy.usBatchRange[0] != WeeklyUSRange {
		t.Errorf("US range=%q, want %q", spy.usBatchRange[0], WeeklyUSRange)
	}
	if out.DedupSavedRequests != 2 {
		t.Errorf("DedupSavedRequests=%d, want 2", out.DedupSavedRequests)
	}
	if len(out.Runs) != 2 {
		t.Fatalf("len(out.Runs)=%d, want 2", len(out.Runs))
	}

	byStrat := map[string][]map[string]any{}
	for _, r := range out.Runs {
		byStrat[r.Strategy] = r.Results
	}
	if len(byStrat["vcp"]) != 1 || byStrat["vcp"][0]["symbol"] != "VCPX" {
		t.Errorf("vcp results unexpected: %+v", byStrat["vcp"])
	}
	if td, _ := byStrat["vcp"][0]["trade_date"].(string); td == "" {
		t.Errorf("expected non-empty trade_date on US vcp row")
	}
	if len(byStrat["weekly_breakout"]) != 1 || byStrat["weekly_breakout"][0]["symbol"] != "BRK.B" {
		t.Errorf("weekly_breakout results unexpected: %+v", byStrat["weekly_breakout"])
	}
	if td, _ := byStrat["weekly_breakout"][0]["trade_date"].(string); td == "" {
		t.Errorf("expected non-empty trade_date on US weekly_breakout row")
	}

	// Verify 18mo range without weekly_breakout
	spy18 := &spyBatchProvider{
		usSnaps: map[string][]USCandidate{"*": snaps},
		usDaily: map[string][]Bar{"VCPX": usVCP, "BRK-B": usWK},
	}
	if _, err := RunUSBatch(context.Background(), spy18, []string{"vcp", "ep_htf"}, params, nil); err != nil {
		t.Fatalf("RunUSBatch(vcp,ep_htf) failed: %v", err)
	}
	if spy18.usBatchCalls != 1 || spy18.usBatchRange[0] != DefaultUSRange {
		t.Errorf("expected 1 call with range %q, got calls=%d ranges=%v", DefaultUSRange, spy18.usBatchCalls, spy18.usBatchRange)
	}
}

func TestBatchCancellation(t *testing.T) {
	series := loadSeriesFromGolden(t, "chart_patterns_ashare.json")
	bars := series["vcp_breakout"]

	snaps := make([]AShareCandidate, 0, 10)
	daily := make(map[string][]Bar, 10)
	for i := 0; i < 10; i++ {
		code := fmt.Sprintf("6001%02d", i)
		snaps = append(snaps, makeAShareSnapFromBars(code, "取消股", bars, 2.0, 1.5, 20.0, 35.0))
		daily[code] = bars
	}
	spy := &spyBatchProvider{
		ashareSnaps: snaps,
		ashareDaily: daily,
		ashareDelay: 80 * time.Millisecond,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	params := DefaultAShareParams()
	params.Workers = 2
	if _, err := RunAShareBatch(ctx, spy, []string{"vcp", "pocket_pivot"}, params, nil); !errors.Is(err, ErrCancelled) {
		t.Fatalf("expected ErrCancelled for A-share batch cancel, got %v", err)
	}

	usSpy := &spyBatchProvider{
		usSnaps: map[string][]USCandidate{
			"*": {
				{
					Symbol: "SLOW", Name: "Slow", Exchange: "NASDAQ",
					Close: ptrFloat(30.0), ChangePct: ptrFloat(2.0),
					High52W: ptrFloat(32.0), Low52W: ptrFloat(15.0),
				},
			},
		},
		usDelay: 80 * time.Millisecond,
	}
	usCtx, usCancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer usCancel()
	if _, err := RunUSBatch(usCtx, usSpy, []string{"vcp"}, DefaultUSParams(), nil); !errors.Is(err, ErrCancelled) {
		t.Fatalf("expected ErrCancelled for US batch cancel, got %v", err)
	}
}

func TestRunAShareBatchPerStockKlineDays(t *testing.T) {
	series := loadSeriesFromGolden(t, "chart_patterns_ashare.json")
	barsNP := series["np_cn_limit_up"]
	barsWK := series["wk_breakout_mid2"]

	// 000010: passes n_pullback (-1.5%) and weekly_breakout -> max(260, 420) = 420
	// 000011: passes n_pullback only (perf52w=105 > 95 rejected by weekly_breakout) -> 260
	// 000012: passes weekly_breakout only (chg=-3.2% rejected by n_pullback -3.0%) -> 420
	snapBoth := makeAShareSnapFromBars("000010", "共有股", barsWK, -1.5, 1.8, 12.0, 20.0)
	snapNPOnly := makeAShareSnapFromBars("000011", "二波独享", barsNP, 1.0, 1.2, 12.0, 120.0)
	snapWKOnly := makeAShareSnapFromBars("000012", "周线独享", barsWK, -3.2, 1.8, 12.0, 20.0)

	spy := &spyBatchProvider{
		ashareSnaps: []AShareCandidate{snapBoth, snapNPOnly, snapWKOnly},
		ashareDaily: map[string][]Bar{"000010": barsWK, "000011": barsNP, "000012": barsWK},
	}
	params := DefaultAShareParams()
	params.Workers = 2
	if _, err := RunAShareBatch(context.Background(), spy, []string{"n_pullback", "weekly_breakout"}, params, nil); err != nil {
		t.Fatalf("RunAShareBatch failed: %v", err)
	}
	if got := spy.ashareLimitByCode["000010"]; got != WeeklyAShareKlineLen {
		t.Errorf("shared stock limit=%d, want %d", got, WeeklyAShareKlineLen)
	}
	if got := spy.ashareLimitByCode["000011"]; got != ShortAShareKlineLen {
		t.Errorf("n_pullback-only stock limit=%d, want %d", got, ShortAShareKlineLen)
	}
	if got := spy.ashareLimitByCode["000012"]; got != WeeklyAShareKlineLen {
		t.Errorf("weekly_breakout-only stock limit=%d, want %d", got, WeeklyAShareKlineLen)
	}
}

func TestRunUSBatchGroupedRangesAndVCPPrefilter(t *testing.T) {
	spy := &spyBatchProvider{
		usSnaps: map[string][]USCandidate{
			"vcp": {
				{
					Symbol: "GOODVCP", Name: "Good VCP", Exchange: "NASDAQ",
					Close: ptrFloat(100), ChangePct: ptrFloat(1.5),
					High52W: ptrFloat(105), Low52W: ptrFloat(60),
					SMA50: ptrFloat(95), SMA150: ptrFloat(85), SMA200: ptrFloat(75),
				},
				{
					// Should be dropped by SMA alignment check (SMA50 < SMA150).
					Symbol: "BADVCP", Name: "Bad VCP", Exchange: "NASDAQ",
					Close: ptrFloat(100), ChangePct: ptrFloat(1.5),
					High52W: ptrFloat(105), Low52W: ptrFloat(60),
					SMA50: ptrFloat(80), SMA150: ptrFloat(85), SMA200: ptrFloat(75),
				},
			},
			"weekly_breakout": {
				{
					Symbol: "WKONLY", Name: "Weekly Only", Exchange: "NYSE",
					Close: ptrFloat(50), ChangePct: ptrFloat(2.0),
					High52W: ptrFloat(52), Low52W: ptrFloat(30),
				},
			},
		},
		usDaily: map[string][]Bar{},
	}
	params := DefaultUSParams()
	params.Top = 30
	if _, err := RunUSBatch(context.Background(), spy, []string{"vcp", "weekly_breakout"}, params, nil); err != nil {
		t.Fatalf("RunUSBatch failed: %v", err)
	}
	if spy.usBatchCalls != 2 {
		t.Fatalf("expected 2 grouped FetchUSDailyBatch calls (2y then 18mo), got %d (%v)", spy.usBatchCalls, spy.usBatchRange)
	}
	if spy.usBatchRange[0] != WeeklyUSRange || spy.usBatchRange[1] != DefaultUSRange {
		t.Fatalf("expected ranges [2y 18mo], got %v", spy.usBatchRange)
	}
	pool, stats := PreFilterUSChartPattern("vcp", spy.usSnaps["vcp"], 30)
	if len(pool) != 1 || pool[0]["symbol"] != "GOODVCP" || stats["drop_pre_filter"] != 1 {
		t.Fatalf("expected BADVCP dropped by SMA prefilter: pool=%v stats=%v", pool, stats)
	}
}

func TestPrefilterAShareTightenedThresholds(t *testing.T) {
	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	mk := func(code string, chg, vr, p60, p52 float64) AShareCandidate {
		return AShareCandidate{
			Code: code, Name: "测试股", Board: "沪主板",
			Close: ptrFloat(20), ChangePct: ptrFloat(chg),
			AmountYuan: ptrFloat(5e8), MCapYuan: ptrFloat(200e8),
			VolumeHand: ptrFloat(1e5), VolRatio: ptrFloat(vr),
			Perf60D: ptrFloat(p60), Perf52W: ptrFloat(p52),
			ListDate: ptrInt(20160101),
		}
	}

	rows := []AShareCandidate{
		mk("600001", -3.2, 1.0, 10, 20),  // n_pullback drop (<-3.0)
		mk("600002", -2.5, 1.0, 10, 20),  // n_pullback keep
		mk("600003", 0.5, 2.0, 10, 20),   // pocket_pivot drop (<1.0)
		mk("600004", 2.0, 1.0, -25, 20),  // pocket_pivot drop (perf60<-20)
		mk("600005", 2.0, 1.0, 10, 20),   // pocket_pivot keep
		mk("600006", 5.0, 2.0, 2.0, 20),  // ep_htf drop (chg<6.5 && perf60<5)
		mk("600007", 7.0, 1.0, 20, 20),   // ep_htf drop (chg>=6.5 && vr<1.2)
		mk("600008", 7.0, 1.5, 20, 20),   // ep_htf keep
		mk("600009", 1.0, 2.0, -20, 10),  // livermore drop (perf60<-15)
		mk("600010", 1.0, 2.0, 5.0, 10),  // livermore keep
	}

	check := func(strat string, wantCodes ...string) {
		p := DefaultAShareParams()
		p.Strategy = strat
		cands, _ := PrefilterAShare(rows, p, today)
		got := make(map[string]bool, len(cands))
		for _, c := range cands {
			got[c.Code] = true
		}
		for _, code := range wantCodes {
			if strings.HasPrefix(code, "!") {
				if got[code[1:]] {
					t.Errorf("%s: expected %s filtered out", strat, code[1:])
				}
			} else if !got[code] {
				t.Errorf("%s: expected %s kept", strat, code)
			}
		}
	}

	check("n_pullback", "!600001", "600002")
	check("pocket_pivot", "!600003", "!600004", "600005")
	check("ep_htf", "!600006", "!600007", "600008")
	check("livermore", "!600009", "600010")
}
