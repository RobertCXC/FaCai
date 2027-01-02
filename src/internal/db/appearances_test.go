package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// generateWeekdays returns count weekdays (skipping Sat/Sun and any dates in holidays)
// ending on or before endDate (YYYY-MM-DD), sorted ascending.
func generateTradingDates(endDate string, count int, holidays map[string]bool) []string {
	end, err := time.Parse("2006-01-02", endDate)
	if err != nil {
		panic(err)
	}
	rev := make([]string, 0, count)
	for cur := end; len(rev) < count; cur = cur.AddDate(0, 0, -1) {
		wd := cur.Weekday()
		if wd == time.Saturday || wd == time.Sunday {
			continue
		}
		ds := cur.Format("2006-01-02")
		if holidays[ds] {
			continue
		}
		rev = append(rev, ds)
	}
	out := make([]string, len(rev))
	for i := range rev {
		out[i] = rev[len(rev)-1-i]
	}
	return out
}

func openMemoryDB(t *testing.T) *DB {
	t.Helper()
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open memory db: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestAppearances30TradingDayWindowSpansOver30NaturalDays(t *testing.T) {
	ctx := context.Background()
	d := openMemoryDB(t)

	// Build 30 trading days ending 2026-05-15 with a 5-day holiday block (May 1-5),
	// so the 30-trading-day window spans > 45 natural calendar days (well before 2026-04-15).
	holidays := map[string]bool{
		"2026-05-01": true,
		"2026-05-04": true,
		"2026-05-05": true,
	}
	tradingDays := generateTradingDates("2026-05-15", 30, holidays)
	if len(tradingDays) != 30 {
		t.Fatalf("expected 30 trading days, got %d", len(tradingDays))
	}
	firstTD := tradingDays[0]
	secondTD := tradingDays[1]
	prevTD := tradingDays[28]
	lastTD := tradingDays[29]

	// Verify window truly spans > 30 natural days.
	tStart, _ := time.Parse("2006-01-02", firstTD)
	tEnd, _ := time.Parse("2006-01-02", lastTD)
	spanDays := int(tEnd.Sub(tStart).Hours() / 24)
	if spanDays <= 35 {
		t.Fatalf("expected trading window span > 35 natural days, got %d (%s..%s)", spanDays, firstTD, lastTD)
	}

	// Just before the 30-trading-day window (must be excluded).
	outOfWindowTD := generateTradingDates(shiftISODate(firstTD, -1), 1, holidays)[0]

	provider := func(_ context.Context, market string, windowDays int) ([]string, error) {
		if market != "ashare" {
			t.Errorf("unexpected market %q", market)
		}
		if windowDays != 30 {
			t.Errorf("unexpected windowDays %d", windowDays)
		}
		return tradingDays, nil
	}

	// Run 0: out of window (before tradingDays[0]) -> must NOT count toward days_30d or is_first_appearance.
	if _, err := d.CreateRun(ctx, RunCreateInput{
		Market:    "ashare",
		Strategy:  "stage2",
		Status:    "completed",
		CreatedAt: outOfWindowTD + "T16:00:00+08:00",
		Results: []map[string]any{
			{"code": "002415.SZ", "name": "海康威视", "trade_date": outOfWindowTD, "close": 30.0},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Run 1: on firstTD (> 40 natural days before lastTD, so legacy 30-natural-day logic would MISS it!).
	if _, err := d.CreateRun(ctx, RunCreateInput{
		Market:    "ashare",
		Strategy:  "stage2",
		Status:    "completed",
		CreatedAt: firstTD + "T16:00:00+08:00",
		Results: []map[string]any{
			{"code": "002415.SZ", "name": "海康威视", "trade_date": firstTD, "close": 31.0, "pattern_tag": "Stage2"},
			{"code": "600519.SH", "name": "贵州茅台", "trade_date": firstTD, "close": 1600.0},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Run 2: on secondTD (other stock only, creates an observed session gap for 002415).
	if _, err := d.CreateRun(ctx, RunCreateInput{
		Market:    "ashare",
		Strategy:  "livermore",
		Status:    "completed",
		CreatedAt: secondTD + "T16:00:00+08:00",
		Results: []map[string]any{
			{"code": "300750.SZ", "name": "宁德时代", "trade_date": secondTD, "close": 210.0},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Run 3: weekend/holiday run with NO trade_date -> effective_date falls back to holiday 2026-05-01,
	// which is NOT in tradingDays and MUST be excluded in index mode.
	if _, err := d.CreateRun(ctx, RunCreateInput{
		Market:    "ashare",
		Strategy:  "vcp",
		Status:    "completed",
		CreatedAt: "2026-05-01T10:00:00+08:00",
		Results: []map[string]any{
			{"code": "002415.SZ", "name": "海康威视", "close": 31.5},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Run 4: failed run -> must be excluded from observed counts and hits.
	if _, err := d.CreateRun(ctx, RunCreateInput{
		Market:    "ashare",
		Strategy:  "vcp",
		Status:    "failed",
		CreatedAt: prevTD + "T15:30:00+08:00",
		Results: []map[string]any{
			{"code": "002415.SZ", "name": "海康威视", "trade_date": prevTD, "close": 32.0},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Run 5: batch on prevTD with two strategies hitting 002415 (counts as 1 session, 2 strategy hits).
	if _, _, err := d.CreateBatch(ctx, BatchCreateInput{
		Market:     "ashare",
		Strategies: []string{"stage2", "vcp"},
		Status:     "completed",
		CreatedAt:  prevTD + "T16:00:00+08:00",
		Runs: []RunCreateInput{
			{
				Market:   "ashare",
				Strategy: "stage2",
				Results: []map[string]any{
					{"code": "002415.SZ", "name": "海康威视", "trade_date": prevTD, "close": 32.5, "pattern_tag": "Stage2"},
				},
			},
			{
				Market:   "ashare",
				Strategy: "vcp",
				Results: []map[string]any{
					{"code": "002415.SZ", "name": "海康威视", "trade_date": prevTD, "close": 32.5, "pattern_tag": "VCP"},
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Run 6 & Run 7: two runs on lastTD for same (date, strategy) to test daily_history dedup.
	// Run 6 is earlier.
	if _, err := d.CreateRun(ctx, RunCreateInput{
		Market:    "ashare",
		Strategy:  "stage2",
		Status:    "completed",
		CreatedAt: lastTD + "T15:10:00+08:00",
		Results: []map[string]any{
			{"code": "002415.SZ", "name": "海康威视", "trade_date": lastTD, "close": 33.0, "pattern_tag": "OldTag"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	// Run 7 is later, created next calendar day (Saturday!) with trade_date=lastTD (cross-day trade_date!).
	nextDay := shiftISODate(lastTD, 1)
	if _, err := d.CreateRun(ctx, RunCreateInput{
		Market:    "ashare",
		Strategy:  "stage2",
		Status:    "completed",
		CreatedAt: nextDay + "T01:20:00+08:00",
		Results: []map[string]any{
			{"code": "002415.SZ", "name": "海康威视", "trade_date": lastTD, "close": 33.8, "change_pct": 4.0, "rs_score": 91.5, "pattern_tag": "NewTag"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	statsMap, meta, err := d.GetAppearanceStatsMap(ctx, "ashare", []string{"002415.SZ", "600519.SH", "300750.SZ", "999999.SH"}, lastTD, 30, provider)
	if err != nil {
		t.Fatalf("GetAppearanceStatsMap: %v", err)
	}

	if meta.CalendarSource != CalendarSourceIndex {
		t.Fatalf("expected calendar_source=index, got %q", meta.CalendarSource)
	}
	if meta.WindowStart != firstTD || meta.WindowEnd != lastTD {
		t.Fatalf("unexpected window %s..%s, want %s..%s", meta.WindowStart, meta.WindowEnd, firstTD, lastTD)
	}
	// Observed days inside tradingDays: firstTD, secondTD, prevTD, lastTD (holiday and outOfWindow excluded).
	if meta.ObservedDays30d != 4 {
		t.Fatalf("expected observed_days_30d=4, got %d", meta.ObservedDays30d)
	}
	// Observed sessions: Run1, Run2, Batch(Run5), Run6, Run7 = 5.
	if meta.ObservedSessions30d != 5 {
		t.Fatalf("expected observed_sessions_30d=5, got %d", meta.ObservedSessions30d)
	}

	hk := statsMap["002415"]
	if hk.Days30d != 3 { // firstTD, prevTD, lastTD
		t.Fatalf("002415 days_30d=%d, want 3", hk.Days30d)
	}
	if hk.Sessions30d != 4 { // Run1, Batch(prevTD), Run6, Run7
		t.Fatalf("002415 sessions_30d=%d, want 4", hk.Sessions30d)
	}
	if hk.StrategyHits30d != 4 { // (firstTD,stage2), (prevTD,stage2), (prevTD,vcp), (lastTD,stage2)
		t.Fatalf("002415 strategy_hits_30d=%d, want 4", hk.StrategyHits30d)
	}
	if hk.DistinctStrategies30d != 2 {
		t.Fatalf("002415 distinct_strategies_30d=%d, want 2 (%v)", hk.DistinctStrategies30d, hk.Strategies30d)
	}
	if hk.StreakDays != 2 { // prevTD, lastTD (secondTD was observed without 002415)
		t.Fatalf("002415 streak_days=%d, want 2", hk.StreakDays)
	}
	if hk.IsFirstAppearance {
		t.Fatalf("002415 should not be first appearance")
	}
	if hk.FirstSeen == nil || *hk.FirstSeen != firstTD {
		t.Fatalf("002415 first_seen=%v, want %s", hk.FirstSeen, firstTD)
	}
	if hk.LastSeen == nil || *hk.LastSeen != lastTD {
		t.Fatalf("002415 last_seen=%v, want %s", hk.LastSeen, lastTD)
	}
	if hk.CalendarSource != CalendarSourceIndex {
		t.Fatalf("002415 calendar_source=%q, want index", hk.CalendarSource)
	}

	// 600519 appeared once inside the 30-trading-day window -> is_first_appearance=true.
	mt := statsMap["600519"]
	if mt.Days30d != 1 || !mt.IsFirstAppearance || mt.StreakDays != 0 {
		t.Fatalf("unexpected 600519 stats: %+v", mt)
	}

	// Unseen symbol is still present with zeroed stats and non-nil empty slice.
	unseen, ok := statsMap["999999"]
	if !ok {
		t.Fatalf("expected unseen symbol 999999 in statsMap")
	}
	if unseen.Days30d != 0 || unseen.Strategies30d == nil || len(unseen.Strategies30d) != 0 || unseen.IsFirstAppearance {
		t.Fatalf("unexpected unseen stats: %+v", unseen)
	}

	// Verify daily_history deduplication: lastTD should keep Run 7 ("NewTag", close=33.8), not Run 6.
	hist, err := d.GetStockAppearanceHistory(ctx, "ashare", "002415.SZ", lastTD, 30, provider)
	if err != nil {
		t.Fatalf("GetStockAppearanceHistory: %v", err)
	}
	if len(hist.DailyHistory) != 3 {
		t.Fatalf("expected 3 daily_history entries, got %d", len(hist.DailyHistory))
	}
	latest := hist.DailyHistory[0]
	if latest.Date != lastTD || len(latest.Runs) != 1 {
		t.Fatalf("expected latest date %s with 1 deduplicated run, got %+v", lastTD, latest)
	}
	if latest.Runs[0].PatternTag != "NewTag" || latest.Runs[0].Close == nil || *latest.Runs[0].Close != 33.8 {
		t.Fatalf("expected Run 7 kept on dedup, got %+v", latest.Runs[0])
	}
}

func TestAppearancesBatchTradeDateFallbackAndFallbackCalendar(t *testing.T) {
	ctx := context.Background()
	d := openMemoryDB(t)

	// US batch created after midnight on 2026-04-11: child 1 has trade_date=2026-04-10,
	// child 2 has NO trade_date -> must inherit batch max trade_date (2026-04-10)!
	batchID, runIDs, err := d.CreateBatch(ctx, BatchCreateInput{
		Market:     "us",
		Strategies: []string{"stage2", "livermore"},
		Status:     "completed",
		CreatedAt:  "2026-04-11T02:15:00+08:00",
		Runs: []RunCreateInput{
			{
				Market:   "us",
				Strategy: "stage2",
				Results: []map[string]any{
					{"code": "NVDA", "name": "NVIDIA", "trade_date": "2026-04-10", "close": 115.0, "rs_score": math.NaN()},
				},
			},
			{
				Market:   "us",
				Strategy: "livermore",
				Results: []map[string]any{
					{"code": "BRK.B.US", "name": "Berkshire", "close": 420.0},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateBatch: %v", err)
	}

	// Provider returns error -> must fall back to observed_fallback.
	errProvider := func(_ context.Context, _ string, _ int) ([]string, error) {
		return nil, errors.New("network unavailable")
	}
	statsMap, meta, err := d.GetAppearanceStatsMap(ctx, "us", []string{"NVDA", "BRK.B"}, "", 30, errProvider)
	if err != nil {
		t.Fatalf("GetAppearanceStatsMap error fallback: %v", err)
	}
	if meta.CalendarSource != CalendarSourceObservedFallback {
		t.Fatalf("expected observed_fallback on provider error, got %q", meta.CalendarSource)
	}
	brk := statsMap["BRK.B"]
	if brk.Days30d != 1 || brk.FirstSeen == nil || *brk.FirstSeen != "2026-04-10" || !brk.IsFirstAppearance {
		t.Fatalf("expected BRK.B to inherit batch max trade_date 2026-04-10, got %+v", brk)
	}

	// Empty provider return -> also observed_fallback.
	emptyProvider := func(_ context.Context, _ string, _ int) ([]string, error) {
		return []string{}, nil
	}
	rd, err := d.GetRunDetail(ctx, runIDs[0])
	if err != nil || rd == nil {
		t.Fatalf("GetRunDetail: %v %v", rd, err)
	}
	runMeta, err := d.EnrichRunDetailAppearances(ctx, rd, emptyProvider)
	if err != nil {
		t.Fatalf("EnrichRunDetailAppearances: %v", err)
	}
	if runMeta.CalendarSource != CalendarSourceObservedFallback {
		t.Fatalf("expected observed_fallback on empty provider, got %q", runMeta.CalendarSource)
	}
	if _, ok := rd.Results[0]["appearance_30d"].(map[string]any); !ok {
		t.Fatalf("expected appearance_30d attached as map[string]any, got %T", rd.Results[0]["appearance_30d"])
	}

	// Verify CSV export flattens appear_*_30d cleanly.
	csvBytes, err := FormatRunCSV(rd)
	if err != nil {
		t.Fatalf("FormatRunCSV: %v", err)
	}
	if !strings.Contains(string(csvBytes), "appear_days_30d") {
		t.Fatalf("expected appear_days_30d in exported CSV, got:\n%s", string(csvBytes))
	}

	// Verify EnrichBatchDetailAppearances attaches to both run_details and resonance_results.
	bd, err := d.GetBatchDetail(ctx, batchID)
	if err != nil || bd == nil {
		t.Fatalf("GetBatchDetail: %v %v", bd, err)
	}
	batchMeta, err := d.EnrichBatchDetailAppearances(ctx, bd, nil)
	if err != nil {
		t.Fatalf("EnrichBatchDetailAppearances: %v", err)
	}
	if batchMeta.CalendarSource != CalendarSourceObservedFallback {
		t.Fatalf("expected observed_fallback with nil provider, got %q", batchMeta.CalendarSource)
	}
	for i := range bd.RunDetails {
		for _, row := range bd.RunDetails[i].Results {
			if _, ok := row["appearance_30d"].(map[string]any); !ok {
				t.Fatalf("missing appearance_30d on run_details[%d] row", i)
			}
		}
	}
	for _, row := range bd.ResonanceResults {
		if _, ok := row["appearance_30d"].(map[string]any); !ok {
			t.Fatalf("missing appearance_30d on resonance_results row")
		}
	}

	// Verify JSON encoding of empty DB fallback history emits [] (not null) and valid dates.
	emptyDB := openMemoryDB(t)
	hist, err := emptyDB.GetStockAppearanceHistory(ctx, "us", "AAPL", "", 30, nil)
	if err != nil {
		t.Fatalf("empty DB history: %v", err)
	}
	if hist.Summary.CalendarSource != CalendarSourceObservedFallback || hist.Summary.WindowStart == "" || hist.Summary.WindowEnd != hist.Summary.WindowStart {
		t.Fatalf("unexpected empty DB summary: %+v", hist.Summary)
	}
	rawJSON, err := json.Marshal(hist)
	if err != nil {
		t.Fatalf("marshal history: %v", err)
	}
	if strings.Contains(string(rawJSON), `"daily_history":null`) || strings.Contains(string(rawJSON), `"strategies_30d":null`) {
		t.Fatalf("expected non-null empty slices in JSON, got %s", string(rawJSON))
	}
}

func TestAppearancesRejectLegacyMarketAndClampWindow(t *testing.T) {
	ctx := context.Background()
	d := openMemoryDB(t)

	for _, bad := range []string{"CN", "US", "cn", "ASHARE", ""} {
		if _, _, err := d.GetAppearanceStatsMap(ctx, bad, []string{"AAPL"}, "", 30, nil); !errors.Is(err, ErrInvalidMarket) {
			t.Fatalf("market %q: expected ErrInvalidMarket, got %v", bad, err)
		}
		if _, err := d.GetStockAppearanceHistory(ctx, bad, "AAPL", "", 30, nil); !errors.Is(err, ErrInvalidMarket) {
			t.Fatalf("history market %q: expected ErrInvalidMarket, got %v", bad, err)
		}
	}

	// Window clamping: <= 0 defaults to 30, > 365 clamps to 365.
	_, metaDefault, err := d.GetAppearanceStatsMap(ctx, "us", nil, "2026-04-10", 0, nil)
	if err != nil || metaDefault.WindowDays != 30 {
		t.Fatalf("expected default window 30, got %+v err=%v", metaDefault, err)
	}
	_, metaClamp, err := d.GetAppearanceStatsMap(ctx, "us", nil, "2026-04-10", 999, nil)
	if err != nil || metaClamp.WindowDays != 365 {
		t.Fatalf("expected clamped window 365, got %+v err=%v", metaClamp, err)
	}
}

func TestAppearancesSymbolPushdownPreservesObservedDays(t *testing.T) {
	ctx := context.Background()
	d := openMemoryDB(t)

	tradingDays := generateTradingDates("2026-05-15", 5, nil)
	provider := func(_ context.Context, _ string, _ int) ([]string, error) {
		return tradingDays, nil
	}

	// Run 1 (on day 0) has target stock 600519.SH, created_at is on day 1 (e.g. next morning rerun),
	// so trade_date != created_at[:10].
	if _, err := d.CreateRun(ctx, RunCreateInput{
		Market:    "ashare",
		Strategy:  "stage2",
		Status:    "completed",
		CreatedAt: tradingDays[1] + "T09:00:00+08:00",
		Results: []map[string]any{
			{"code": "600519.SH", "name": "贵州茅台", "trade_date": tradingDays[0], "close": 1600.0},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Run 2 (on day 1) does NOT contain 600519.SH, only 000001.SZ, with trade_date=day 1.
	if _, err := d.CreateRun(ctx, RunCreateInput{
		Market:    "ashare",
		Strategy:  "vcp",
		Status:    "completed",
		CreatedAt: tradingDays[2] + "T09:00:00+08:00",
		Results: []map[string]any{
			{"code": "000001.SZ", "name": "平安银行", "trade_date": tradingDays[1], "close": 12.0},
		},
	}); err != nil {
		t.Fatal(err)
	}

	hist, err := d.GetStockAppearanceHistory(ctx, "ashare", "600519", "", 5, provider)
	if err != nil {
		t.Fatalf("GetStockAppearanceHistory failed: %v", err)
	}
	if hist.Summary.ObservedDays30d != 2 || hist.Summary.ObservedSessions30d != 2 {
		t.Fatalf("expected ObservedDays30d=2 ObservedSessions30d=2, got %+v", hist.Summary)
	}
	if hist.Summary.Days30d != 1 || hist.Summary.StreakDays != 0 {
		t.Fatalf("expected Days30d=1 StreakDays=0 (gap on day 1), got %+v", hist.Summary)
	}
}

func BenchmarkComputeAppearanceSnapshot(b *testing.B) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = d.Close() }()

	tradingDays := generateTradingDates("2026-05-15", 120, nil)
	for i, td := range tradingDays {
		results := make([]map[string]any, 0, 50)
		for j := 0; j < 50; j++ {
			code := fmt.Sprintf("%06d.SH", 600000+j)
			results = append(results, map[string]any{
				"code":       code,
				"name":       "Stock",
				"trade_date": td,
				"close":      10.0 + float64(j),
			})
		}
		if _, err := d.CreateRun(ctx, RunCreateInput{
			Market:    "ashare",
			Strategy:  []string{"stage2", "vcp", "livermore"}[i%3],
			Status:    "completed",
			CreatedAt: td + "T16:00:00+08:00",
			Results:   results,
		}); err != nil {
			b.Fatal(err)
		}
	}

	window := tradingDays[len(tradingDays)-30:]
	provider := func(_ context.Context, _ string, _ int) ([]string, error) {
		return window, nil
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := d.GetStockAppearanceHistory(ctx, "ashare", "600005.SH", "", 30, provider); err != nil {
			b.Fatal(err)
		}
	}
}
