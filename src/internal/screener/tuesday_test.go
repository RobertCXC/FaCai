package screener

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fakeTuesdayProvider struct {
	indexBars         []Bar
	topSnapshots      []AShareCandidate
	snapshots         []AShareCandidate
	snapshotSrc       string
	dailyMap          map[string][]Bar
	conceptsMap       map[string][]string
	topTurnoverCalls  atomic.Int64
	fullSnapshotCalls atomic.Int64
	dailyCalls        atomic.Int64
}

func (f *fakeTuesdayProvider) FetchIndexDaily(_ context.Context, code string, _ int, _ bool) ([]Bar, error) {
	if code != TuesdayIndexCode {
		return nil, context.DeadlineExceeded
	}
	return f.indexBars, nil
}

func (f *fakeTuesdayProvider) FetchTopTurnoverSnapshots(_ context.Context, topN int, _ bool) ([]AShareCandidate, string, error) {
	f.topTurnoverCalls.Add(1)
	src := f.topSnapshots
	if len(src) == 0 {
		src = f.snapshots
	}
	if topN > 0 && len(src) > topN {
		return src[:topN], "tx-top", nil
	}
	return src, "tx-top", nil
}

func (f *fakeTuesdayProvider) FetchFullSnapshots(_ context.Context, _ bool) ([]AShareCandidate, string, error) {
	f.fullSnapshotCalls.Add(1)
	return f.snapshots, f.snapshotSrc, nil
}

func (f *fakeTuesdayProvider) FetchDaily(_ context.Context, code string, _ int, _ bool) ([]Bar, string, error) {
	f.dailyCalls.Add(1)
	return f.dailyMap[code], "tx", nil
}

func (f *fakeTuesdayProvider) FetchCoreConcepts(_ context.Context, code string, _ bool) ([]string, error) {
	return f.conceptsMap[code], nil
}

func tuePtrF(v float64) *float64 { return &v }

func TestTuesdayWeekResolutionAndHolidaySkipping(t *testing.T) {
	sh := shanghaiLocFixed()
	// Calendar:
	// - 2026-12-17 (Thu, prev trading day before Mon 12-21 because Fri 12-18 was holiday)
	// - 2026-12-21 (Mon), 2026-12-22 (Tue) -> complete past week
	// - 2026-12-25 (Fri)
	// - 2026-12-28 (Mon) -> Monday just closed at 15:30! Tuesday 12-29 hasn't happened yet.
	indexBars := []Bar{
		{Date: "2026-12-17", Close: 3000},
		{Date: "2026-12-21", Close: 3010},
		{Date: "2026-12-22", Close: 3020},
		{Date: "2026-12-25", Close: 3030},
		{Date: "2026-12-28", Close: 3040},
	}

	// Case 1: Monday 14:30 before close -> default picks previous closed Monday 2026-12-21,
	// and explicitly requesting 2026-12-28 fails with clear unclosed message.
	beforeClose := time.Date(2026, 12, 28, 14, 30, 0, 0, sh)
	prev, mon, tue, tueConfirmed, weeks, _, err := resolveTuesdayWeekContext(indexBars, beforeClose, "")
	if err != nil {
		t.Fatalf("unexpected error before close: %v", err)
	}
	if prev != "2026-12-17" || mon != "2026-12-21" || tue != "2026-12-22" || !tueConfirmed || len(weeks) != 1 {
		t.Fatalf("got prev=%s mon=%s tue=%s confirmed=%v weeks=%d", prev, mon, tue, tueConfirmed, len(weeks))
	}
	if _, _, _, _, _, _, err := resolveTuesdayWeekContext(indexBars, beforeClose, "2026-12-28"); err == nil || !strings.Contains(err.Error(), "尚未收盘") {
		t.Fatalf("expected unclosed Monday error, got %v", err)
	}

	// Case 2: Monday 15:10 after close -> picks 2026-12-28 with prev=2026-12-25 and expected tue=2026-12-29.
	afterClose := time.Date(2026, 12, 28, 15, 10, 0, 0, sh)
	prev, mon, tue, tueConfirmed, weeks, _, err = resolveTuesdayWeekContext(indexBars, afterClose, "")
	if err != nil {
		t.Fatalf("unexpected error after close: %v", err)
	}
	if prev != "2026-12-25" || mon != "2026-12-28" || tue != "2026-12-29" || tueConfirmed || len(weeks) != 2 {
		t.Fatalf("got prev=%s mon=%s tue=%s confirmed=%v weeks=%d", prev, mon, tue, tueConfirmed, len(weeks))
	}

	// Case 3: Holiday Tuesday (12-29 missing, calendar jumped to 12-30) -> week 12-28 skipped!
	holidayBars := append(append([]Bar(nil), indexBars...), Bar{Date: "2026-12-30", Close: 3050})
	wedTime := time.Date(2026, 12, 30, 15, 10, 0, 0, sh)
	_, mon, _, _, weeks, _, err = resolveTuesdayWeekContext(holidayBars, wedTime, "")
	if err != nil {
		t.Fatalf("unexpected error with holiday Tuesday: %v", err)
	}
	if mon != "2026-12-21" || len(weeks) != 1 {
		t.Fatalf("expected holiday Tuesday week 12-28 skipped, got mon=%s weeks=%d", mon, len(weeks))
	}
}

func TestTuesdayFreezeAndLiveComparison(t *testing.T) {
	sh := shanghaiLocFixed()
	monCloseTime := time.Date(2026, 12, 28, 15, 30, 0, 0, sh)

	prov := &fakeTuesdayProvider{
		indexBars: []Bar{
			{Date: "2026-12-25", Close: 3200},
			{Date: "2026-12-28", Close: 3220},
		},
		// Ordered by Monday turnover descending (simulating FetchAShareTopTurnover):
		// Top 3 are: #1 600519, #2 bj830799 (BSE), #3 688981.
		// After dropping bj830799 without backfilling, #4 000001 / #5 300750 are NOT pulled in!
		topSnapshots: []AShareCandidate{
			{Code: "600519", TXSymbol: "sh600519", Name: "贵州茅台", Board: "沪主板", Industry: "白酒", AmountYuan: tuePtrF(5e9), MCapYuan: tuePtrF(1.9e12)},
			{Code: "830799", TXSymbol: "bj830799", Name: "北交测试", Board: "北交所", AmountYuan: tuePtrF(4.5e9)},
			{Code: "688981", TXSymbol: "sh688981", Name: "中芯国际", Board: "科创板", AmountYuan: tuePtrF(4e9), MCapYuan: tuePtrF(5e11)},
			{Code: "000001", TXSymbol: "sz000001", Name: "平安银行", Board: "深主板", AmountYuan: tuePtrF(3e9), MCapYuan: tuePtrF(2.3e11)},
			{Code: "300750", TXSymbol: "sz300750", Name: "宁德时代", Board: "创业板", AmountYuan: tuePtrF(2e9), MCapYuan: tuePtrF(9e11)},
		},
		snapshots: []AShareCandidate{
			{Code: "600519", TXSymbol: "sh600519", Name: "贵州茅台", Board: "沪主板", Industry: "白酒", AmountYuan: tuePtrF(5e9), MCapYuan: tuePtrF(1.9e12)},
			{Code: "688981", TXSymbol: "sh688981", Name: "中芯国际", Board: "科创板", AmountYuan: tuePtrF(4e9), MCapYuan: tuePtrF(5e11)},
			{Code: "000001", TXSymbol: "sz000001", Name: "平安银行", Board: "深主板", AmountYuan: tuePtrF(3e9), MCapYuan: tuePtrF(2.3e11)},
			{Code: "300750", TXSymbol: "sz300750", Name: "宁德时代", Board: "创业板", AmountYuan: tuePtrF(2e9), MCapYuan: tuePtrF(9e11)},
		},
		conceptsMap: map[string][]string{
			"600519": {"融资融券", "白酒", "高端消费", "核心资产"},
			"688981": {"半导体概念", "芯片概念", "中芯国际概念"},
		},
		dailyMap: map[string][]Bar{
			// 600519: mon_high (1500) <= prev_high (1500) -> EQUAL, KEPT!
			"600519": {
				{Date: "2026-12-25", Open: 1490, High: 1500, Low: 1480, Close: 1495, Volume: 20000, Amount: 4.5e9},
				{Date: "2026-12-28", Open: 1495, High: 1500, Low: 1485, Close: 1498, Volume: 25000, Amount: 5e9},
			},
			// 688981: mon_high (110) < prev_high (115) -> KEPT! (STAR board amount in yuan)
			"688981": {
				{Date: "2026-12-25", Open: 112, High: 115, Low: 110, Close: 113, Volume: 3e7, Amount: 3.5e9},
				{Date: "2026-12-28", Open: 109, High: 110, Low: 107, Close: 108, Volume: 3.5e7, Amount: 4e9},
			},
			// 000001: mon_high (12.5) > prev_high (12.0) -> EXCLUDED from Tuesday candidate pool!
			"000001": {
				{Date: "2026-12-25", Open: 11.8, High: 12.0, Low: 11.7, Close: 11.9, Volume: 1e6, Amount: 2.5e9},
				{Date: "2026-12-28", Open: 12.0, High: 12.5, Low: 11.9, Close: 12.3, Volume: 2e6, Amount: 3e9},
			},
			// 300750: mon_high (210) <= prev_high (212), rank #5 -> MUST NOT be backfilled when TopN=3!
			"300750": {
				{Date: "2026-12-25", Open: 208, High: 212, Low: 205, Close: 209, Volume: 1e5, Amount: 2.1e9},
				{Date: "2026-12-28", Open: 207, High: 210, Low: 204, Close: 206, Volume: 1e5, Amount: 2e9},
			},
		},
	}

	out, err := RunTuesdayFreezeWithClock(context.Background(), prov, TuesdayParams{
		Workers: 4,
		TopN:    3,
	}, monCloseTime, nil)
	if err != nil {
		t.Fatalf("RunTuesdayFreezeWithClock failed: %v", err)
	}
	if prov.topTurnoverCalls.Load() != 1 || prov.fullSnapshotCalls.Load() != 0 {
		t.Fatalf("expected direct Monday TopN path without full snapshot: topCalls=%d fullCalls=%d", prov.topTurnoverCalls.Load(), prov.fullSnapshotCalls.Load())
	}
	if prov.dailyCalls.Load() != 2 {
		t.Fatalf("expected daily klines fetched only for 2 surviving Top-3 stocks (600519, 688981), got %d", prov.dailyCalls.Load())
	}
	if out.Stats["excluded_in_top_count"] != 1 || out.Stats["monday_top_count"] != 2 {
		t.Fatalf("expected 1 excluded (bj830799) without backfill leaving 2, got stats=%+v", out.Stats)
	}
	if out.PrevTradeDate != "2026-12-25" || out.MonDate != "2026-12-28" || out.TueDate != "2026-12-29" {
		t.Fatalf("unexpected dates: prev=%s mon=%s tue=%s", out.PrevTradeDate, out.MonDate, out.TueDate)
	}
	if len(out.CandidatePool) != 2 {
		t.Fatalf("expected 2 candidates (600519 and 688981), got %d: %+v", len(out.CandidatePool), out.CandidatePool)
	}
	if out.CandidatePool[0]["code"] != "600519" || out.CandidatePool[1]["code"] != "688981" {
		t.Fatalf("unexpected candidate order: %v, %v", out.CandidatePool[0]["code"], out.CandidatePool[1]["code"])
	}
	if out.CandidatePool[0]["industry"] != "白酒" {
		t.Fatalf("expected 600519 industry 白酒, got %#v", out.CandidatePool[0]["industry"])
	}
	if gotThemes := extractStringSlice(out.CandidatePool[0]["core_themes"]); len(gotThemes) != 2 || gotThemes[0] != "高端消费" || gotThemes[1] != "核心资产" {
		t.Fatalf("expected 600519 filtered core_themes [高端消费 核心资产], got %#v", gotThemes)
	}
	if gotThemes := extractStringSlice(out.CandidatePool[1]["core_themes"]); len(gotThemes) != 2 || gotThemes[0] != "半导体概念" || gotThemes[1] != "芯片概念" {
		t.Fatalf("expected 688981 core_themes [半导体概念 芯片概念], got %#v", gotThemes)
	}
	if len(out.MatchedPool) != 0 {
		t.Fatalf("expected empty MatchedPool on Monday post-close before Tuesday opens, got %d", len(out.MatchedPool))
	}

	// Simulate JSON round-trip (as stored in SQLite) to ensure float64 rank handling works.
	rawBytes, _ := json.Marshal(out.CandidatePool)
	var roundTrippedPool []map[string]any
	if err := json.Unmarshal(rawBytes, &roundTrippedPool); err != nil {
		t.Fatal(err)
	}

	// Case A: Pre-market on Tuesday 09:20 -> pre_market, empty matched.
	tuePre := time.Date(2026, 12, 29, 9, 20, 0, 0, sh)
	resPre := EvaluateTuesdayLive(roundTrippedPool, out.TueDate, map[string]TuesdayLiveQuote{}, tuePre)
	if resPre.MarketState != "pre_market" || len(resPre.MatchedPool) != 0 {
		t.Fatalf("expected pre_market empty, got %+v", resPre)
	}

	// Case B: Tuesday 10:30 intraday: compare Tuesday cumulative turnover directly against Monday full-day total.
	// 600519 has 5.5B (> 5.0B Monday total) -> MATCH!
	// 688981 has 3.5B (even though > 10:30 same-time, <= 4.0B Monday total) -> NOT MATCHED!
	tueIntraday := time.Date(2026, 12, 29, 10, 30, 0, 0, sh)
	resMid := EvaluateTuesdayLive(roundTrippedPool, out.TueDate, map[string]TuesdayLiveQuote{
		"600519": {Code: "600519", Price: 1510, ChangePct: 0.8, Amount: 5.5e9, Time: "20261229103000"},
		"688981": {Code: "688981", Price: 109, ChangePct: 0.9, Amount: 3.5e9, Time: "20261229102945"},
	}, tueIntraday)
	if resMid.MarketState != "trading" || resMid.AsOfTime != "10:30" || resMid.MatchedCount != 1 {
		t.Fatalf("unexpected intraday live result: %+v", resMid)
	}
	if resMid.MatchedPool[0]["code"] != "600519" {
		t.Fatalf("expected 600519 matched, got %v", resMid.MatchedPool[0]["code"])
	}
	if ratio, _ := mapOptFloat(resMid.MatchedPool[0], "tue_vs_mon_full_ratio"); ratio != 1.1 {
		t.Fatalf("expected tue_vs_mon_full_ratio=1.1, got %#v", resMid.MatchedPool[0]["tue_vs_mon_full_ratio"])
	}
	if diff, _ := mapOptFloat(resMid.MatchedPool[0], "diff_amount"); diff != 5e8 {
		t.Fatalf("expected diff_amount=5e8, got %#v", resMid.MatchedPool[0]["diff_amount"])
	}
	if resMid.MatchedPool[0]["industry"] != "白酒" {
		t.Fatalf("expected matched 600519 industry 白酒, got %#v", resMid.MatchedPool[0]["industry"])
	}
	if gotThemes := extractStringSlice(resMid.MatchedPool[0]["core_themes"]); len(gotThemes) != 2 || gotThemes[0] != "高端消费" || gotThemes[1] != "核心资产" {
		t.Fatalf("expected matched 600519 core_themes [高端消费 核心资产], got %#v", gotThemes)
	}

	// Case B2: Exact equality (4.0B == 4.0B) must NOT match; strictly > only. Also verify ratio desc sort.
	resBoth := EvaluateTuesdayLive(roundTrippedPool, out.TueDate, map[string]TuesdayLiveQuote{
		"600519": {Code: "600519", Price: 1510, ChangePct: 0.8, Amount: 5.5e9, Time: "20261229103000"}, // 1.10x
		"688981": {Code: "688981", Price: 109, ChangePct: 0.9, Amount: 4.0e9, Time: "20261229103000"},  // 1.00x -> excluded!
	}, tueIntraday)
	if resBoth.MatchedCount != 1 || resBoth.MatchedPool[0]["code"] != "600519" {
		t.Fatalf("expected exact tie 4.0B excluded, got %+v", resBoth)
	}

	resSorted := EvaluateTuesdayLive(roundTrippedPool, out.TueDate, map[string]TuesdayLiveQuote{
		"600519": {Code: "600519", Price: 1510, ChangePct: 0.8, Amount: 5.5e9, Time: "20261229103000"}, // 1.10x
		"688981": {Code: "688981", Price: 112, ChangePct: 2.0, Amount: 6.0e9, Time: "20261229103000"}, // 1.50x -> ranks first!
	}, tueIntraday)
	if resSorted.MatchedCount != 2 || resSorted.MatchedPool[0]["code"] != "688981" || resSorted.MatchedPool[1]["code"] != "600519" {
		t.Fatalf("expected 688981 (1.5x) before 600519 (1.1x), got %+v", resSorted.MatchedPool)
	}

	// Case C: Stale quote date from Monday (suspended on Tuesday) must NOT match.
	resStale := EvaluateTuesdayLive(roundTrippedPool, out.TueDate, map[string]TuesdayLiveQuote{
		"600519": {Code: "600519", Price: 1498, ChangePct: 0, Amount: 6.0e9, Time: "20261228150000"},
	}, tueIntraday)
	if resStale.MatchedCount != 0 {
		t.Fatalf("expected stale Monday quote excluded, got %+v", resStale)
	}
}

func TestTuesdayNonMondayFallsBackToHistoricalDaily(t *testing.T) {
	sh := shanghaiLocFixed()
	tueAfterClose := time.Date(2026, 12, 29, 15, 30, 0, 0, sh)
	prov := &fakeTuesdayProvider{
		indexBars: []Bar{
			{Date: "2026-12-25", Close: 3200},
			{Date: "2026-12-28", Close: 3220},
			{Date: "2026-12-29", Close: 3230}, // Tuesday exists -> latestMarketDate != monDate!
		},
		snapshots: []AShareCandidate{
			{Code: "600519", TXSymbol: "sh600519", Name: "贵州茅台", Board: "沪主板", AmountYuan: tuePtrF(1e9)}, // Tue snapshot lower than Mon
			{Code: "600000", TXSymbol: "sh600000", Name: "*ST测试", Board: "沪主板", AmountYuan: tuePtrF(9e9)},
			{Code: "300750", TXSymbol: "sz300750", Name: "宁德时代", Board: "创业板", AmountYuan: tuePtrF(8e9)},
		},
		dailyMap: map[string][]Bar{
			"600519": {
				{Date: "2026-12-25", Open: 1490, High: 1500, Low: 1480, Close: 1495, Volume: 20000, Amount: 4.5e9},
				{Date: "2026-12-28", Open: 1495, High: 1499, Low: 1485, Close: 1498, Volume: 25000, Amount: 6e9}, // Mon #1
				{Date: "2026-12-29", Open: 1498, High: 1510, Low: 1490, Close: 1505, Volume: 30000, Amount: 7e9}, // Tue > Mon!
			},
			"600000": {
				{Date: "2026-12-25", Open: 10, High: 10.5, Low: 9.8, Close: 10.1, Volume: 1e5, Amount: 4e9},
				{Date: "2026-12-28", Open: 10.1, High: 10.2, Low: 9.9, Close: 10.0, Volume: 1e5, Amount: 5e9}, // Mon #2 (ST -> dropped without backfill!)
				{Date: "2026-12-29", Open: 10.0, High: 10.3, Low: 9.9, Close: 10.2, Volume: 1e5, Amount: 5e9},
			},
			"300750": {
				{Date: "2026-12-25", Open: 200, High: 210, Low: 198, Close: 205, Volume: 1e5, Amount: 3e9},
				{Date: "2026-12-28", Open: 204, High: 208, Low: 200, Close: 206, Volume: 1e5, Amount: 2e9}, // Mon #3 -> outside TopN=2!
				{Date: "2026-12-29", Open: 206, High: 215, Low: 205, Close: 214, Volume: 2e5, Amount: 8e9},
			},
		},
	}

	out, err := RunTuesdayFreezeWithClock(context.Background(), prov, TuesdayParams{Workers: 4, TopN: 2}, tueAfterClose, nil)
	if err != nil {
		t.Fatalf("historical non-Monday freeze failed: %v", err)
	}
	if prov.topTurnoverCalls.Load() != 0 || prov.fullSnapshotCalls.Load() != 1 {
		t.Fatalf("expected historical fallback path: topCalls=%d fullCalls=%d", prov.topTurnoverCalls.Load(), prov.fullSnapshotCalls.Load())
	}
	// TopN=2 had 600519 (#1) and *ST测试 (#2). Dropping *ST测试 must NOT backfill 300750 (#3).
	if len(out.CandidatePool) != 1 || out.CandidatePool[0]["code"] != "600519" {
		t.Fatalf("expected only 600519 without ST backfill, got %+v", out.CandidatePool)
	}
	if len(out.MatchedPool) != 1 || out.MatchedPool[0]["code"] != "600519" {
		t.Fatalf("expected closed Tuesday matched 600519, got %+v", out.MatchedPool)
	}
	if !out.Window2Frozen || out.Window3Frozen {
		t.Fatalf("expected Window2Frozen=true Window3Frozen=false on Tuesday night, got w2=%v w3=%v", out.Window2Frozen, out.Window3Frozen)
	}
}

func TestTuesdayWindow3StrictBreakoutAndHistoricalBackfill(t *testing.T) {
	sh := shanghaiLocFixed()
	wedIntraday := time.Date(2026, 12, 30, 10, 15, 0, 0, sh)

	remainingW2 := []map[string]any{
		{"code": "600519", "name": "贵州茅台", "board": "沪主板", "industry": "白酒", "core_themes": []string{"高端消费"}, "mon_amount_rank": 1, "mon_amount": 5e9, "tue_high": 1520.0},
		{"code": "300750", "name": "宁德时代", "board": "创业板", "mon_amount_rank": 2, "mon_amount": 4e9, "tue_high": 210.0},
		{"code": "000001", "name": "平安银行", "board": "深主板", "mon_amount_rank": 3, "mon_amount": 3e9, "tue_high": 12.50},
	}

	// 1) 600519: wed_high 1520.01 > 1520.00, even with tiny turnover (1e5) -> TRANSFERRED!
	// 2) 300750: wed_high 210.00 == 210.00 (equal, NOT strictly >) -> REMAINS in Window 2!
	// 3) 000001: stale Tuesday timestamp (suspended Wednesday) with High 13.00 -> IGNORED!
	res := EvaluateTuesdayWindow3Live(remainingW2, nil, "2026-12-30", map[string]TuesdayLiveQuote{
		"600519": {Code: "600519", Price: 1518.0, High: 1520.01, ChangePct: 0.5, Amount: 1e5, Time: "20261230101500"},
		"300750": {Code: "300750", Price: 209.5, High: 210.00, ChangePct: 0.2, Amount: 9e9, Time: "20261230101500"},
		"000001": {Code: "000001", Price: 12.8, High: 13.00, ChangePct: 1.0, Amount: 5e9, Time: "20261229150000"},
	}, wedIntraday)

	if res.MarketState != "wed_trading" || res.AsOfTime != "10:15" {
		t.Fatalf("unexpected window3 market state: %+v", res)
	}
	if len(res.TriggeredItems) != 1 || res.TriggeredItems[0]["code"] != "600519" {
		t.Fatalf("expected only 600519 triggered, got %+v", res.TriggeredItems)
	}
	if _, ok := res.RemainingLivePatches["300750"]; !ok {
		t.Fatalf("expected 300750 in RemainingLivePatches, got %+v", res.RemainingLivePatches)
	}

	// Historical backfill after Wednesday close: moves triggered stock to Window3Pool and removes from MatchedPool.
	wedAfterClose := time.Date(2026, 12, 30, 15, 30, 0, 0, sh)
	prov := &fakeTuesdayProvider{
		indexBars: []Bar{
			{Date: "2026-12-25", Close: 3200},
			{Date: "2026-12-28", Close: 3220},
			{Date: "2026-12-29", Close: 3230},
			{Date: "2026-12-30", Close: 3240},
		},
		snapshots: []AShareCandidate{
			{Code: "600519", TXSymbol: "sh600519", Name: "贵州茅台", Board: "沪主板"},
			{Code: "300750", TXSymbol: "sz300750", Name: "宁德时代", Board: "创业板"},
		},
		dailyMap: map[string][]Bar{
			"600519": {
				{Date: "2026-12-25", Open: 1490, High: 1500, Low: 1480, Close: 1495, Amount: 4e9},
				{Date: "2026-12-28", Open: 1495, High: 1499, Low: 1485, Close: 1498, Amount: 5e9}, // Mon <= Prev
				{Date: "2026-12-29", Open: 1498, High: 1510, Low: 1490, Close: 1505, Amount: 6e9}, // Tue > Mon -> W2
				{Date: "2026-12-30", Open: 1505, High: 1525, Low: 1500, Close: 1520, Amount: 1e9}, // Wed high 1525 > 1510 -> W3!
			},
			"300750": {
				{Date: "2026-12-25", Open: 200, High: 210, Low: 198, Close: 205, Amount: 3e9},
				{Date: "2026-12-28", Open: 204, High: 208, Low: 200, Close: 206, Amount: 4e9}, // Mon <= Prev
				{Date: "2026-12-29", Open: 206, High: 215, Low: 205, Close: 214, Amount: 5e9}, // Tue > Mon -> W2
				{Date: "2026-12-30", Open: 212, High: 215, Low: 208, Close: 210, Amount: 6e9}, // Wed high 215 == 215 -> stays in W2!
			},
		},
	}
	out, err := RunTuesdayFreezeWithClock(context.Background(), prov, TuesdayParams{Workers: 4, TopN: 10}, wedAfterClose, nil)
	if err != nil {
		t.Fatalf("historical Wednesday freeze failed: %v", err)
	}
	if !out.Window2Frozen || !out.Window3Frozen {
		t.Fatalf("expected both windows frozen after Wednesday close, got w2=%v w3=%v", out.Window2Frozen, out.Window3Frozen)
	}
	if len(out.Window3Pool) != 1 || out.Window3Pool[0]["code"] != "600519" {
		t.Fatalf("expected 600519 moved to Window3Pool, got %+v", out.Window3Pool)
	}
	if len(out.MatchedPool) != 1 || out.MatchedPool[0]["code"] != "300750" {
		t.Fatalf("expected 300750 remaining in Window 2 and 600519 removed, got %+v", out.MatchedPool)
	}
}

