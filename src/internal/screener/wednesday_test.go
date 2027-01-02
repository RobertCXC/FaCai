package screener

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeWednesdayProvider struct {
	mu           sync.Mutex
	indexBars    []Bar
	indexErr     error
	snapshots    []AShareCandidate
	snapshotSrc  string
	snapshotErr  error
	dailyMap     map[string][]Bar
	dailyErrMap  map[string]error
	dailySrc     string
	dailyFn      func(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, string, error)
	conceptsMap  map[string][]string
	conceptsErr  error
	conceptsFn   func(ctx context.Context, code string, useProxy bool) ([]string, error)
	conceptCalls []string
}

func (f *fakeWednesdayProvider) FetchIndexDaily(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, error) {
	if code != WednesdayIndexCode {
		return nil, fmt.Errorf("unexpected index code %s", code)
	}
	if limit != WednesdayIndexDays {
		return nil, fmt.Errorf("unexpected index limit %d", limit)
	}
	if f.indexErr != nil {
		return nil, f.indexErr
	}
	return f.indexBars, nil
}

func (f *fakeWednesdayProvider) FetchFullSnapshots(ctx context.Context, useProxy bool) ([]AShareCandidate, string, error) {
	if f.snapshotErr != nil {
		return nil, "", f.snapshotErr
	}
	return f.snapshots, f.snapshotSrc, nil
}

func (f *fakeWednesdayProvider) FetchDaily(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, string, error) {
	if f.dailyFn != nil {
		return f.dailyFn(ctx, code, limit, useProxy)
	}
	if f.dailyErrMap != nil {
		if err, ok := f.dailyErrMap[code]; ok {
			return nil, "", err
		}
	}
	src := f.dailySrc
	if src == "" {
		src = "tx"
	}
	return f.dailyMap[code], src, nil
}

func (f *fakeWednesdayProvider) FetchCoreConcepts(ctx context.Context, code string, useProxy bool) ([]string, error) {
	f.mu.Lock()
	f.conceptCalls = append(f.conceptCalls, code)
	f.mu.Unlock()
	if f.conceptsFn != nil {
		return f.conceptsFn(ctx, code, useProxy)
	}
	if f.conceptsErr != nil {
		return nil, f.conceptsErr
	}
	return f.conceptsMap[code], nil
}

func makeWedBars(
	amtMon, amtTue, amtWed float64,
	volMon, volTue, volWed float64,
	highPrev, highMon, highTue, highWed float64,
) []Bar {
	return []Bar{
		{Date: "2026-12-18", Open: 10.0, High: highPrev, Low: 9.8, Close: 10.0, Volume: 1000, Amount: 1e8},
		{Date: "2026-12-21", Open: 10.0, High: highMon, Low: 9.9, Close: 10.5, Volume: volMon, Amount: amtMon},
		{Date: "2026-12-22", Open: 10.5, High: highTue, Low: 10.4, Close: 10.8, Volume: volTue, Amount: amtTue},
		{Date: "2026-12-23", Open: 10.8, High: highWed, Low: 10.7, Close: 11.2, Volume: volWed, Amount: amtWed},
	}
}

func TestWednesdayTradingWeekResolution(t *testing.T) {
	// Weeks:
	// - 2026-12-07..09 (Mon/Tue/Wed) - complete older week
	// - 2026-12-14..15 (Mon/Tue only) - holiday week skipped
	// - 2026-12-21..23 (Mon/Tue/Wed) - complete latest week
	// - 2026-12-29..31 (Tue/Wed/Thu, Mon missing) - holiday week skipped
	// - 2027-01-04,05,07 (Mon/Tue/Thu, Wed missing) - holiday week skipped
	indexBars := []Bar{
		{Date: "2026-12-07", Close: 3000},
		{Date: "2026-12-08", Close: 3010},
		{Date: "2026-12-09", Close: 3020},
		{Date: "2026-12-14", Close: 3030},
		{Date: "2026-12-15", Close: 3040},
		{Date: "2026-12-21", Close: 3050},
		{Date: "2026-12-22", Close: 3060},
		{Date: "2026-12-23", Close: 3070},
		{Date: "2026-12-29", Close: 3080},
		{Date: "2026-12-30", Close: 3090},
		{Date: "2026-12-31", Close: 3100},
		{Date: "2027-01-04", Close: 3110},
		{Date: "2027-01-05", Close: 3120},
		{Date: "2027-01-07", Close: 3130},
	}

	mon, tue, wed, avail, err := resolveWednesdayWeek(indexBars, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mon != "2026-12-21" || tue != "2026-12-22" || wed != "2026-12-23" {
		t.Fatalf("got latest week %s/%s/%s, want 2026-12-21/2026-12-22/2026-12-23", mon, tue, wed)
	}
	if len(avail) != 2 {
		t.Fatalf("got %d available weeks (%v), want 2", len(avail), avail)
	}
	if avail[0]["week_monday"] != "2026-12-21" || avail[1]["week_monday"] != "2026-12-07" {
		t.Fatalf("available weeks not sorted desc: %v", avail)
	}

	// Explicit older week selection.
	mon, tue, wed, _, err = resolveWednesdayWeek(indexBars, "2026-12-07")
	if err != nil {
		t.Fatalf("explicit week failed: %v", err)
	}
	if mon != "2026-12-07" || tue != "2026-12-08" || wed != "2026-12-09" {
		t.Fatalf("got explicit week %s/%s/%s, want 2026-12-07/08/09", mon, tue, wed)
	}

	// Invalid / holiday week selection errors.
	if _, _, _, _, err := resolveWednesdayWeek(indexBars, "2026-12-14"); err == nil {
		t.Fatal("expected error for holiday week 2026-12-14")
	}
	if _, _, _, _, err := resolveWednesdayWeek(indexBars, "2099-01-05"); err == nil {
		t.Fatal("expected error for missing week 2099-01-05")
	}

	// No complete weeks returns error.
	if _, _, _, _, err := resolveWednesdayWeek([]Bar{{Date: "2026-12-14", Close: 3000}, {Date: "2026-12-17", Close: 3010}}, ""); err == nil {
		t.Fatal("expected error when no complete Mon-Tue-Wed week exists")
	}
}

func TestWednesdayAmountNormalizationAndTop1000(t *testing.T) {
	// Explicit bar.Amount > 0 wins over close * volume.
	explicit := Bar{Close: 100, Volume: 10, Amount: 5e8}
	if got := normalizeWednesdayAmount("688001", explicit); got != 5e8 {
		t.Fatalf("STAR explicit amount=%v, want 5e8", got)
	}
	if got := normalizeWednesdayAmount("600001", explicit); got != 5e8 {
		t.Fatalf("mainboard explicit amount=%v, want 5e8", got)
	}

	// Fallback when bar.Amount <= 0:
	// STAR (688/689) uses close * volume (shares).
	fallback := Bar{Close: 100, Volume: 50000, Amount: 0}
	if got := normalizeWednesdayAmount("688981", fallback); got != 5e6 {
		t.Fatalf("STAR 688 fallback amount=%v, want 5e6", got)
	}
	if got := normalizeWednesdayAmount("689009", fallback); got != 5e6 {
		t.Fatalf("STAR 689 fallback amount=%v, want 5e6", got)
	}
	// Non-STAR uses close * volume * 100 (hands).
	if got := normalizeWednesdayAmount("600519", fallback); got != 5e8 {
		t.Fatalf("mainboard fallback amount=%v, want 5e8", got)
	}
	if got := normalizeWednesdayAmount("300750", fallback); got != 5e8 {
		t.Fatalf("GEM fallback amount=%v, want 5e8", got)
	}
	// NaN Amount triggers fallback.
	nanAmt := Bar{Close: 50, Volume: 1000, Amount: math.NaN()}
	if got := normalizeWednesdayAmount("688001", nanAmt); got != 5e4 {
		t.Fatalf("STAR NaN amount fallback=%v, want 5e4", got)
	}

	// Build 1505 stocks (including one STAR 688 fallback stock whose share volume looks huge
	// if erroneously multiplied by 100, so it must NOT crack Top 1500!).
	snapshots := make([]AShareCandidate, 0, 1505)
	dailyMap := make(map[string][]Bar, 1505)
	for i := 1; i <= 1504; i++ {
		code := fmt.Sprintf("60%04d", i)
		amtMon := float64(2000-i) * 1e6 // ranks 1..1504: 1.999e9 down to 0.496e9
		snapshots = append(snapshots, AShareCandidate{
			Code:     code,
			TXSymbol: "sh" + code,
			Name:     "测试" + code,
			Board:    "沪主板",
		})
		dailyMap[code] = makeWedBars(amtMon, amtMon*1.2, amtMon*1.5, 1000, 1200, 1500, 10.0, 10.5, 10.8, 11.0)
	}
	// STAR stock with bar.Amount=0, close=100, volume=100_000 shares => real amount 1e7 (NOT 1e9!).
	// Ranks strictly outside Top 1500 even though Tue/Wed amounts explode.
	snapshots = append(snapshots, AShareCandidate{
		Code:     "688001",
		TXSymbol: "sh688001",
		Name:     "科创校验",
		Board:    "科创板",
	})
	dailyMap["688001"] = []Bar{
		{Date: "2026-12-18", Open: 100, High: 101, Low: 99, Close: 100, Volume: 100000, Amount: 0},
		{Date: "2026-12-21", Open: 100, High: 105, Low: 99, Close: 100, Volume: 100000, Amount: 0},
		{Date: "2026-12-22", Open: 100, High: 106, Low: 99, Close: 100, Volume: 900000, Amount: 0},
		{Date: "2026-12-23", Open: 100, High: 107, Low: 99, Close: 100, Volume: 1200000, Amount: 0},
	}

	provider := &fakeWednesdayProvider{
		indexBars:   makeWedBars(1e11, 1e11, 1e11, 1e6, 1e6, 1e6, 3000, 3010, 3020, 3030),
		snapshots:   snapshots,
		snapshotSrc: "腾讯财经",
		dailyMap:    dailyMap,
	}

	out, err := RunWednesdayScreening(context.Background(), provider, WednesdayParams{Workers: 8}, nil)
	if err != nil {
		t.Fatalf("screening failed: %v", err)
	}
	if out.Stats["universe_count"] != 1505 {
		t.Fatalf("universe_count=%v, want 1505", out.Stats["universe_count"])
	}
	if out.Stats["monday_top_count"] != 1500 {
		t.Fatalf("monday_top_count=%v, want 1500", out.Stats["monday_top_count"])
	}
	if out.Stats["overlap_count"] != 1500 {
		t.Fatalf("overlap_count=%v, want 1500", out.Stats["overlap_count"])
	}
	for _, r := range out.OverlapPool {
		if r["code"] == "688001" {
			t.Fatal("STAR 688001 fallback amount must be close*volume (1e7), excluded from Top 1500")
		}
		if r["code"] == "601501" {
			t.Fatal("601501 ranked #1501 must be excluded from Top 1500")
		}
	}
}

func TestWednesdayPoolsAndFilters(t *testing.T) {
	mcap := 1e10
	snapshots := []AShareCandidate{
		{Code: "600001", TXSymbol: "sh600001", Name: "主板重合", Board: "沪主板", MCapYuan: &mcap},
		{Code: "600002", TXSymbol: "sh600002", Name: "周一未新高", Board: "沪主板", MCapYuan: &mcap},
		{Code: "300001", TXSymbol: "sz300001", Name: "创业仅周二", Board: "创业板", MCapYuan: &mcap},
		{Code: "688001", TXSymbol: "sh688001", Name: "科创仅周三", Board: "科创板", MCapYuan: &mcap},
		{Code: "600003", TXSymbol: "sh600003", Name: "主板重合二", Board: "沪主板", MCapYuan: &mcap},
		{Code: "000001", TXSymbol: "sz000001", Name: "*ST风险", Board: "深主板", MCapYuan: &mcap},
		{Code: "000002", TXSymbol: "sz000002", Name: "退市整理退", Board: "深主板", MCapYuan: &mcap},
		{Code: "000003", TXSymbol: "sz000003", Name: "N新股", Board: "深主板", MCapYuan: &mcap},
		{Code: "000004", TXSymbol: "sz000004", Name: "C次新", Board: "深主板", MCapYuan: &mcap},
		{Code: "000005", TXSymbol: "sz000005", Name: "PT水仙", Board: "深主板", MCapYuan: &mcap},
		{Code: "000006", TXSymbol: "sz000006", Name: "停牌股", Board: "深主板", State: "S", MCapYuan: &mcap},
		{Code: "830001", TXSymbol: "bj830001", Name: "北交测试", Board: "北交所", MCapYuan: &mcap},
	}

	// Unsorted bars for 600001 to verify sorting still locates prev_high=10.2.
	bars600001 := []Bar{
		{Date: "2026-12-23", Open: 10.8, High: 10.3, Low: 10.1, Close: 11.2, Volume: 3000, Amount: 8e8},
		{Date: "2026-12-18", Open: 10.0, High: 10.2, Low: 9.8, Close: 10.0, Volume: 1000, Amount: 1e8},
		{Date: "2026-12-22", Open: 10.5, High: 10.4, Low: 10.0, Close: 10.8, Volume: 4000, Amount: 7e8},
		{Date: "2026-12-21", Open: 10.0, High: 10.6, Low: 9.9, Close: 10.5, Volume: 5000, Amount: 5e8},
	}

	provider := &fakeWednesdayProvider{
		indexBars:   makeWedBars(1e11, 1e11, 1e11, 1e6, 1e6, 1e6, 3000, 3010, 3020, 3030),
		snapshots:   snapshots,
		snapshotSrc: "腾讯财经",
		dailyMap: map[string][]Bar{
			"600001": bars600001, // rank 4 (5e8), tue=1.4x, wed=1.6x, shrinking volume OK
			"600002": makeWedBars(5.5e8, 8e8, 9e8, 1000, 1000, 1000, 10.8, 10.8, 11.0, 11.2), // excluded: mon_high <= prev_high
			"300001": makeWedBars(6e8, 9e8, 4e8, 9000, 5000, 12000, 10.2, 10.6, 10.9, 11.3),   // tue only (wed=0.67x)
			"688001": makeWedBars(4e8, 3e8, 6e8, 1000, 1000, 1000, 10.2, 10.6, 10.9, 11.3),    // wed only (wed=1.5x)
			"600003": makeWedBars(7e8, 8.4e8, 14e8, 1000, 1000, 1000, 10.2, 10.6, 10.9, 11.3), // rank 1, tue=1.2x, wed=2.0x
		},
		conceptsMap: map[string][]string{
			"600001": {"安徽板块", "融资融券", "有色金属", "磁性材料", "光刻机"},
			"600003": {"专精特新", "AI算力"},
			"300001": {"锂电池"},
			"688001": {"芯片"},
		},
	}

	out, err := RunWednesdayScreening(context.Background(), provider, WednesdayParams{Workers: 2}, nil)
	if err != nil {
		t.Fatalf("screening failed: %v", err)
	}

	if out.WeekMonday != "2026-12-21" || out.MonDate != "2026-12-21" || out.TueDate != "2026-12-22" || out.WedDate != "2026-12-23" {
		t.Fatalf("unexpected dates: %+v", out)
	}
	if out.Stats["universe_count"] != 5 {
		t.Fatalf("universe_count=%v, want 5", out.Stats["universe_count"])
	}
	if out.Stats["monday_top_count"] != 5 {
		t.Fatalf("monday_top_count=%v, want 5", out.Stats["monday_top_count"])
	}
	if out.Stats["monday_pool_count"] != 4 {
		t.Fatalf("monday_pool_count=%v, want 4 (600002 excluded)", out.Stats["monday_pool_count"])
	}
	if out.Stats["tuesday_pool_count"] != 3 || out.Stats["wednesday_pool_count"] != 3 || out.Stats["overlap_count"] != 4 {
		t.Fatalf("unexpected pool counts: %+v", out.Stats)
	}

	// Final union pool sorted by wed_vs_mon_ratio desc: 600003 (2.0), 600001 (1.6), 688001 (1.5), 300001 (0.67).
	if len(out.OverlapPool) != 4 ||
		out.OverlapPool[0]["code"] != "600003" ||
		out.OverlapPool[1]["code"] != "600001" ||
		out.OverlapPool[2]["code"] != "688001" ||
		out.OverlapPool[3]["code"] != "300001" {
		t.Fatalf("unexpected final union order: %+v", out.OverlapPool)
	}
	r600001 := out.OverlapPool[1]
	if r600001["mon_amount_rank"] != 4 {
		t.Fatalf("600001 mon_amount_rank=%v, want 4 (behind 600003/300001/600002)", r600001["mon_amount_rank"])
	}
	if r600001["prev_high"] != 10.2 || r600001["mon_high"] != 10.6 {
		t.Fatalf("600001 highs=%v/%v, want 10.2/10.6", r600001["prev_high"], r600001["mon_high"])
	}
	if r600001["tue_vs_mon_ratio"] != 1.4 || r600001["wed_vs_mon_ratio"] != 1.6 {
		t.Fatalf("600001 ratios=%v/%v, want 1.4/1.6", r600001["tue_vs_mon_ratio"], r600001["wed_vs_mon_ratio"])
	}
	if !reflect.DeepEqual(r600001["core_themes"], []string{"有色金属", "磁性材料"}) {
		t.Fatalf("600001 core_themes=%v, want [有色金属 磁性材料]", r600001["core_themes"])
	}
	if r600001["mcap_yi"] != 100.0 {
		t.Fatalf("600001 mcap_yi=%v, want 100", r600001["mcap_yi"])
	}

	// Verify concepts fetched once per unique stock in the final union pool (no duplicates).
	if len(provider.conceptCalls) != 4 {
		t.Fatalf("expected 4 F10 concept calls (deduplicated union), got %v", provider.conceptCalls)
	}

	// Verify all pool rows have non-nil core_themes slice.
	for _, r := range out.TuesdayPool {
		themes, ok := r["core_themes"].([]string)
		if !ok || themes == nil {
			t.Fatalf("tuesday pool core_themes must be non-nil []string, got %#v", r["core_themes"])
		}
	}

	// Verify JSON marshaling produces [] instead of null and valid JSON.
	if _, err := json.Marshal(out); err != nil {
		t.Fatalf("json.Marshal(out) failed: %v", err)
	}
}

func TestWednesdayNoiseKeywordFiltering(t *testing.T) {
	if !IsWednesdayNoiseTheme("安徽板块", nil) {
		t.Fatal("expected 安徽板块 to be filtered")
	}
	if !IsWednesdayNoiseTheme("融资融券", nil) {
		t.Fatal("expected 融资融券 to be filtered")
	}
	if !IsWednesdayNoiseTheme("专精特新", nil) {
		t.Fatal("expected 专精特新 to be filtered")
	}
	if !IsWednesdayNoiseTheme("概念_", nil) {
		t.Fatal("expected trailing underscore to be filtered")
	}
	if IsWednesdayNoiseTheme("有色金属", nil) {
		t.Fatal("expected 有色金属 to be kept")
	}
	if IsWednesdayNoiseTheme("磁性材料", nil) {
		t.Fatal("expected 磁性材料 to be kept")
	}

	raw := []string{"融资融券", "有色金属", "有色金属", "定制噪声", "磁性材料", "半导体"}
	// Default list keeps first 2 non-noise unique tags.
	gotDefault := FilterWednesdayConcepts(raw, nil, 2)
	if !reflect.DeepEqual(gotDefault, []string{"有色金属", "定制噪声"}) {
		t.Fatalf("default filter=%v, want [有色金属 定制噪声]", gotDefault)
	}
	// Custom list replaces default (so 融资融券 passes, 定制噪声 is filtered).
	gotCustom := FilterWednesdayConcepts(raw, []string{"定制噪声"}, 2)
	if !reflect.DeepEqual(gotCustom, []string{"融资融券", "有色金属"}) {
		t.Fatalf("custom filter=%v, want [融资融券 有色金属]", gotCustom)
	}
	// ExtraNoiseKeywords extends default list inside RunWednesdayScreening.
	active := resolveWednesdayNoiseKeywords(WednesdayParams{ExtraNoiseKeywords: []string{"定制噪声"}})
	gotExtra := FilterWednesdayConcepts(raw, active, 2)
	if !reflect.DeepEqual(gotExtra, []string{"有色金属", "磁性材料"}) {
		t.Fatalf("extra noise filter=%v, want [有色金属 磁性材料]", gotExtra)
	}
}

func TestWednesdayF10FailureGracefulDegradation(t *testing.T) {
	provider := &fakeWednesdayProvider{
		indexBars:   makeWedBars(1e11, 1e11, 1e11, 1e6, 1e6, 1e6, 3000, 3010, 3020, 3030),
		snapshots:   []AShareCandidate{{Code: "600001", TXSymbol: "sh600001", Name: "主板重合", Board: "沪主板"}},
		snapshotSrc: "腾讯财经",
		dailyMap: map[string][]Bar{
			"600001": makeWedBars(5e8, 7e8, 8e8, 1000, 1200, 1500, 10.0, 10.5, 10.8, 11.0),
		},
		conceptsErr: errors.New("eastmoney F10 timeout"),
	}

	out, err := RunWednesdayScreening(context.Background(), provider, WednesdayParams{Workers: 2}, nil)
	if err != nil {
		t.Fatalf("expected graceful F10 degradation, got error: %v", err)
	}
	if len(out.OverlapPool) != 1 {
		t.Fatalf("overlap length=%d, want 1", len(out.OverlapPool))
	}
	themes, ok := out.OverlapPool[0]["core_themes"].([]string)
	if !ok || themes == nil || len(themes) != 0 {
		t.Fatalf("core_themes=%#v, want empty non-nil []string", out.OverlapPool[0]["core_themes"])
	}
}

func TestWednesdayCancelReturnsErrCancelled(t *testing.T) {
	baseProvider := &fakeWednesdayProvider{
		indexBars:   makeWedBars(1e11, 1e11, 1e11, 1e6, 1e6, 1e6, 3000, 3010, 3020, 3030),
		snapshots:   []AShareCandidate{{Code: "600001", TXSymbol: "sh600001", Name: "主板重合", Board: "沪主板"}},
		snapshotSrc: "腾讯财经",
		dailyMap: map[string][]Bar{
			"600001": makeWedBars(5e8, 7e8, 8e8, 1000, 1200, 1500, 10.0, 10.5, 10.8, 11.0),
		},
	}

	// Pre-cancelled context.
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RunWednesdayScreening(cancelledCtx, baseProvider, WednesdayParams{}, nil); !errors.Is(err, ErrCancelled) {
		t.Fatalf("pre-cancelled err=%v, want ErrCancelled", err)
	}

	// Mid-run cancellation during daily fetch.
	midCtx, midCancel := context.WithCancel(context.Background())
	midProvider := &fakeWednesdayProvider{
		indexBars:   baseProvider.indexBars,
		snapshots:   baseProvider.snapshots,
		snapshotSrc: "腾讯财经",
		dailyFn: func(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, string, error) {
			midCancel()
			return nil, "", ctx.Err()
		},
	}
	if _, err := RunWednesdayScreening(midCtx, midProvider, WednesdayParams{Workers: 1}, nil); !errors.Is(err, ErrCancelled) {
		t.Fatalf("mid-run daily cancel err=%v, want ErrCancelled", err)
	}

	// Mid-run cancellation during F10 concepts fetch.
	f10Ctx, f10Cancel := context.WithCancel(context.Background())
	f10Provider := &fakeWednesdayProvider{
		indexBars:   baseProvider.indexBars,
		snapshots:   baseProvider.snapshots,
		snapshotSrc: "腾讯财经",
		dailyMap:    baseProvider.dailyMap,
		conceptsFn: func(ctx context.Context, code string, useProxy bool) ([]string, error) {
			f10Cancel()
			return nil, ctx.Err()
		},
	}
	if _, err := RunWednesdayScreening(f10Ctx, f10Provider, WednesdayParams{Workers: 1}, nil); !errors.Is(err, ErrCancelled) {
		t.Fatalf("mid-run F10 cancel err=%v, want ErrCancelled", err)
	}
}

func TestWednesdayEdgeCasesAndWorkerClamping(t *testing.T) {
	if got := normalizeWednesdayWorkers(0); got != WednesdayDefaultWorkers {
		t.Fatalf("workers 0 -> %d, want %d", got, WednesdayDefaultWorkers)
	}
	if got := normalizeWednesdayWorkers(-5); got != WednesdayDefaultWorkers {
		t.Fatalf("workers -5 -> %d, want %d", got, WednesdayDefaultWorkers)
	}
	if got := normalizeWednesdayWorkers(99); got != WednesdayMaxWorkers {
		t.Fatalf("workers 99 -> %d, want %d", got, WednesdayMaxWorkers)
	}
	if _, err := RunWednesdayScreening(context.Background(), nil, WednesdayParams{}, nil); err == nil {
		t.Fatal("expected error for nil provider")
	}

	emptyProvider := &fakeWednesdayProvider{
		indexBars: makeWedBars(1e11, 1e11, 1e11, 1e6, 1e6, 1e6, 3000, 3010, 3020, 3030),
		snapshots: nil,
	}
	if _, err := RunWednesdayScreening(context.Background(), emptyProvider, WednesdayParams{}, nil); err == nil {
		t.Fatal("expected error for empty snapshots")
	}

	// Empty noise keyword slice falls back cleanly to DefaultWednesdayNoiseKeywords.
	if !strings.Contains(strings.Join(resolveWednesdayNoiseKeywords(WednesdayParams{}), ","), "融资融券") {
		t.Fatal("expected default noise keywords when NoiseKeywords is empty")
	}
}

func TestRunWednesdayTwoPhasePruningAndHistoryDays(t *testing.T) {
	// Index ends on Wednesday 2026-12-16 (current Wednesday mode).
	idxCurrent := makeWedBars(1e11, 1e11, 1e11, 1e6, 1e6, 1e6, 3000, 3010, 3020, 3030)

	const total = 2000
	snaps := make([]AShareCandidate, 0, total)
	dailyMap := make(map[string][]Bar, total)
	for i := range total {
		code := fmt.Sprintf("60%04d", i)
		// Top 1500 have Wed turnover=10B and Mon turnover=5B.
		// Bottom 499 have tiny Wed turnover (0.1B -> pruned).
		// Excluded stock (i=1999) has Wed=6B (< 10B -> outside snapshot Top 1500).
		var monAmt, tueAmt, wedAmt float64
		if i < 1500 {
			monAmt = 5e9
			tueAmt = 5.5e9
			wedAmt = 10e9
		} else if i == 1999 {
			monAmt = 5.5e9
			tueAmt = 6e9
			wedAmt = 6e9
		} else {
			monAmt = 2e9
			tueAmt = 2e9
			wedAmt = 1e8
		}
		snaps = append(snaps, AShareCandidate{
			Code:       code,
			TXSymbol:   "sh" + code,
			Name:       "剪枝测试",
			Board:      "沪主板",
			AmountYuan: ptrFloat(wedAmt),
		})
		dailyMap[code] = makeWedBars(monAmt, tueAmt, wedAmt, 1e6, 1e6, 1e6, 10, 11, 11.5, 12)
	}

	var mu sync.Mutex
	seenLimits := map[int]int{}
	provider := &fakeWednesdayProvider{
		indexBars:   idxCurrent,
		snapshots:   snaps,
		snapshotSrc: "腾讯财经",
		dailyFn: func(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, string, error) {
			mu.Lock()
			seenLimits[limit]++
			mu.Unlock()
			return dailyMap[code], "tx", nil
		},
	}

	out, err := RunWednesdayScreening(context.Background(), provider, WednesdayParams{Workers: 8}, nil)
	if err != nil {
		t.Fatalf("RunWednesdayScreening failed: %v", err)
	}
	if seenLimits[WednesdayCurrentKlineDays] == 0 || seenLimits[WednesdayKlineDays] != 0 {
		t.Fatalf("expected current Wednesday to request %d days, got %v", WednesdayCurrentKlineDays, seenLimits)
	}
	pruned, _ := out.Stats["pruned_count"].(int)
	fetched, _ := out.Stats["kline_fetched"].(int)
	if pruned != 0 || fetched != total {
		t.Fatalf("expected non-Monday run to avoid snapshot pruning (pruned=0 fetched=%d), got pruned=%d fetched=%d", total, pruned, fetched)
	}
	// Verify 601999 (largest Monday turnover 5.5B, even though Wednesday turnover 6B is outside snapshot Top 1500) is kept.
	found601999 := false
	for _, r := range out.OverlapPool {
		if r["code"] == "601999" {
			found601999 = true
			break
		}
	}
	if !found601999 {
		t.Fatal("expected code 601999 (top Monday turnover) in overlap_pool")
	}

	// Historical week / non-Wednesday (index extends past Wednesday to Friday 2026-12-25)
	// also fetches all stocks with 20 days so Monday Top N is ranked accurately.
	idxHist := append(append([]Bar{}, idxCurrent...), Bar{Date: "2026-12-25", Open: 3030, High: 3050, Low: 3020, Close: 3040, Volume: 1e6, Amount: 1e11})
	histLimits := map[int]int{}
	histProvider := &fakeWednesdayProvider{
		indexBars:   idxHist,
		snapshots:   snaps,
		snapshotSrc: "腾讯财经",
		dailyFn: func(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, string, error) {
			mu.Lock()
			histLimits[limit]++
			mu.Unlock()
			return dailyMap[code], "tx", nil
		},
	}
	histOut, err := RunWednesdayScreening(context.Background(), histProvider, WednesdayParams{Workers: 8, WeekMonday: "2026-12-21"}, nil)
	if err != nil {
		t.Fatalf("historical RunWednesdayScreening failed: %v", err)
	}
	if histLimits[WednesdayKlineDays] != total {
		t.Fatalf("expected non-Wednesday week to fetch all %d stocks with %d days, got %v", total, WednesdayKlineDays, histLimits)
	}
	if histOut.Stats["pruned_count"] != 0 {
		t.Fatalf("expected non-Wednesday pruned_count=0, got %v", histOut.Stats["pruned_count"])
	}

	// When latestMarketDate == monDate (Monday close), snapshot Top 1500 pruning is exact and enabled.
	idxMonday := idxCurrent[:2] // 2026-12-18 (Fri) and 2026-12-21 (Mon)
	monLimits := map[int]int{}
	monProvider := &fakeWednesdayProvider{
		indexBars:   idxMonday,
		snapshots:   snaps,
		snapshotSrc: "腾讯财经",
		dailyFn: func(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, string, error) {
			mu.Lock()
			monLimits[limit]++
			mu.Unlock()
			return dailyMap[code][:2], "tx", nil
		},
	}
	monOut, err := RunWednesdayScreening(context.Background(), monProvider, WednesdayParams{Workers: 8}, nil)
	if err != nil {
		t.Fatalf("Monday RunWednesdayScreening failed: %v", err)
	}
	if monLimits[WednesdayKlineDays] != WednesdayTopN {
		t.Fatalf("expected Monday run to fetch Top %d stocks with %d days, got %v", WednesdayTopN, WednesdayKlineDays, monLimits)
	}
	if monOut.Stats["pruned_count"] != total-WednesdayTopN {
		t.Fatalf("expected Monday pruned_count=%d, got %v", total-WednesdayTopN, monOut.Stats["pruned_count"])
	}
}

func TestWednesdayUnionAndSuspensions(t *testing.T) {
	snapshots := []AShareCandidate{
		{Code: "600001", TXSymbol: "sh600001", Name: "连续放量下跌", Board: "沪主板"},
		{Code: "600002", TXSymbol: "sh600002", Name: "周二放周三缩", Board: "沪主板"},
		{Code: "600003", TXSymbol: "sh600003", Name: "周二停牌缺失", Board: "沪主板"},
		{Code: "600004", TXSymbol: "sh600004", Name: "周二停牌零额", Board: "沪主板"},
		{Code: "600005", TXSymbol: "sh600005", Name: "周三停牌零额", Board: "沪主板"},
		{Code: "600006", TXSymbol: "sh600006", Name: "周二缩周三超周二", Board: "沪主板"},
		{Code: "600007", TXSymbol: "sh600007", Name: "高倍连续放量", Board: "沪主板"},
		{Code: "600008", TXSymbol: "sh600008", Name: "连续缩量淘汰", Board: "沪主板"},
	}

	provider := &fakeWednesdayProvider{
		indexBars:   makeWedBars(1e11, 1e11, 1e11, 1e6, 1e6, 1e6, 3000, 3010, 3020, 3030),
		snapshots:   snapshots,
		snapshotSrc: "腾讯财经",
		dailyMap: map[string][]Bar{
			// 600001: mon=5e8 -> tue=7e8 -> wed=9e8 (1.8x), Tue/Wed close drops -> included (amount-only).
			"600001": {
				{Date: "2026-12-18", Open: 10.0, High: 10.2, Low: 9.8, Close: 10.0, Volume: 1000, Amount: 1e8},
				{Date: "2026-12-21", Open: 10.0, High: 10.5, Low: 9.9, Close: 10.4, Volume: 1000, Amount: 5e8},
				{Date: "2026-12-22", Open: 10.4, High: 10.4, Low: 9.5, Close: 9.6, Volume: 1400, Amount: 7e8},
				{Date: "2026-12-23", Open: 9.6, High: 9.7, Low: 8.8, Close: 8.9, Volume: 1800, Amount: 9e8},
			},
			// 600002: mon=5e8 -> tue=10e8 (> mon) -> wed=7e8 (< tue, 1.4x) => tue_pool AND union!
			"600002": makeWedBars(5e8, 10e8, 7e8, 1000, 2000, 1400, 10.0, 10.5, 10.8, 11.0),
			// 600003: Tue missing (suspended) => excluded from all pools.
			"600003": {
				{Date: "2026-12-18", Open: 10.0, High: 10.2, Low: 9.8, Close: 10.0, Volume: 1000, Amount: 1e8},
				{Date: "2026-12-21", Open: 10.0, High: 10.5, Low: 9.9, Close: 10.4, Volume: 1000, Amount: 5e8},
				{Date: "2026-12-23", Open: 10.4, High: 10.8, Low: 10.2, Close: 10.7, Volume: 2000, Amount: 9e8},
			},
			// 600004: Tue zero volume/amount (suspended) => excluded from all pools.
			"600004": makeWedBars(5e8, 0, 9e8, 1000, 0, 2000, 10.0, 10.5, 10.5, 10.8),
			// 600005: Wed zero volume/amount (suspended) => excluded from all pools.
			"600005": makeWedBars(5e8, 8e8, 0, 1000, 1600, 0, 10.0, 10.5, 10.8, 10.8),
			// 600006: mon=5e8 -> tue=4e8 (< mon) -> wed=6e8 (> tue, 1.2x) => wed_pool AND union!
			"600006": makeWedBars(5e8, 4e8, 6e8, 1000, 800, 1200, 10.0, 10.5, 10.4, 10.6),
			// 600007: mon=5e8 -> tue=6e8 (1.2x) -> wed=12e8 (2.4x) => both pools, deduplicated in union, ranks #1!
			"600007": makeWedBars(5e8, 6e8, 12e8, 1000, 1200, 2400, 10.0, 10.5, 10.7, 11.2),
			// 600008: mon=5e8 -> tue=4e8 (<= mon) -> wed=3e8 (<= tue) => excluded from tue, wed, and union!
			"600008": makeWedBars(5e8, 4e8, 3e8, 1000, 800, 600, 10.0, 10.5, 10.4, 10.2),
		},
	}

	out, err := RunWednesdayScreening(context.Background(), provider, WednesdayParams{Workers: 2}, nil)
	if err != nil {
		t.Fatalf("screening failed: %v", err)
	}

	// 5 non-suspended stocks (600001, 600002, 600006, 600007, 600008) enter monday_pool.
	if out.Stats["monday_pool_count"] != 5 {
		t.Fatalf("monday_pool_count=%v, want 5", out.Stats["monday_pool_count"])
	}
	if out.Stats["tuesday_pool_count"] != 3 {
		t.Fatalf("tuesday_pool_count=%v, want 3 (600001, 600002, 600007)", out.Stats["tuesday_pool_count"])
	}
	if out.Stats["wednesday_pool_count"] != 3 {
		t.Fatalf("wednesday_pool_count=%v, want 3 (600001, 600006, 600007)", out.Stats["wednesday_pool_count"])
	}
	// Union of {600001, 600002, 600007} and {600001, 600006, 600007} = 4 deduplicated stocks.
	if out.Stats["overlap_count"] != 4 {
		t.Fatalf("overlap_count=%v, want 4 (600007, 600001, 600002, 600006)", out.Stats["overlap_count"])
	}

	// Sorted by wed_vs_mon_ratio descending: 600007 (2.4x) -> 600001 (1.8x) -> 600002 (1.4x) -> 600006 (1.2x).
	if len(out.OverlapPool) != 4 ||
		out.OverlapPool[0]["code"] != "600007" ||
		out.OverlapPool[1]["code"] != "600001" ||
		out.OverlapPool[2]["code"] != "600002" ||
		out.OverlapPool[3]["code"] != "600006" {
		t.Fatalf("unexpected union order: %+v", out.OverlapPool)
	}

	// Ensure suspended (600003, 600004, 600005) and shrinking (600008) stocks never appear in any pool.
	for _, pool := range [][]map[string]any{out.TuesdayPool, out.WednesdayPool, out.OverlapPool} {
		for _, r := range pool {
			code, _ := r["code"].(string)
			if code == "600003" || code == "600004" || code == "600005" || code == "600008" {
				t.Fatalf("excluded stock %s must not participate in pools", code)
			}
		}
	}
}

func TestRunWednesdayCustomTopN(t *testing.T) {
	if def := DefaultWednesdayParams(); def.TopN != WednesdayTopN {
		t.Fatalf("DefaultWednesdayParams().TopN=%d, want %d", def.TopN, WednesdayTopN)
	}

	idxBars := makeWedBars(1e11, 1e11, 1e11, 1e6, 1e6, 1e6, 3000, 3010, 3020, 3030)
	snaps := make([]AShareCandidate, 0, 6)
	dailyMap := make(map[string][]Bar, 6)
	for i := range 6 {
		code := fmt.Sprintf("6001%02d", i)
		monAmt := float64(6-i) * 1e9
		tueAmt := monAmt * 1.2
		wedAmt := monAmt * 1.5
		snaps = append(snaps, AShareCandidate{
			Code:       code,
			TXSymbol:   "sh" + code,
			Name:       fmt.Sprintf("定制Top%d", i),
			Board:      "沪主板",
			AmountYuan: ptrFloat(wedAmt),
		})
		dailyMap[code] = makeWedBars(monAmt, tueAmt, wedAmt, 1e6, 1.2e6, 1.5e6, 10, 10.5, 10.8, 11.0)
	}

	provider := &fakeWednesdayProvider{
		indexBars:   idxBars,
		snapshots:   snaps,
		snapshotSrc: "腾讯财经",
		dailyMap:    dailyMap,
	}

	out, err := RunWednesdayScreening(context.Background(), provider, WednesdayParams{Workers: 2, TopN: 3}, nil)
	if err != nil {
		t.Fatalf("RunWednesdayScreening with TopN=3 failed: %v", err)
	}
	if out.Stats["monday_top_count"] != 3 {
		t.Fatalf("monday_top_count=%v, want 3", out.Stats["monday_top_count"])
	}
	if out.Stats["pruned_count"] != 0 {
		t.Fatalf("pruned_count=%v, want 0", out.Stats["pruned_count"])
	}
	if len(out.OverlapPool) != 3 {
		t.Fatalf("overlap_pool len=%d, want 3", len(out.OverlapPool))
	}

	// On Monday close (latestMarketDate == monDate), snapshot pruning applies to TopN=3.
	monOnlyProvider := &fakeWednesdayProvider{
		indexBars:   idxBars[:2],
		snapshots:   snaps,
		snapshotSrc: "腾讯财经",
		dailyMap:    dailyMap,
	}
	monOnlyOut, err := RunWednesdayScreening(context.Background(), monOnlyProvider, WednesdayParams{Workers: 2, TopN: 3}, nil)
	if err != nil {
		t.Fatalf("Monday RunWednesdayScreening with TopN=3 failed: %v", err)
	}
	if monOnlyOut.Stats["pruned_count"] != 3 {
		t.Fatalf("Monday pruned_count=%v, want 3", monOnlyOut.Stats["pruned_count"])
	}

	// Non-snapshot-pruned path (AmountYuan nil) still caps Monday ranking to TopN.
	noSnapProvider := &fakeWednesdayProvider{
		indexBars: idxBars,
		snapshots: []AShareCandidate{
			{Code: "600201", TXSymbol: "sh600201", Name: "甲", Board: "沪主板"},
			{Code: "600202", TXSymbol: "sh600202", Name: "乙", Board: "沪主板"},
			{Code: "600203", TXSymbol: "sh600203", Name: "丙", Board: "沪主板"},
			{Code: "600204", TXSymbol: "sh600204", Name: "丁", Board: "沪主板"},
		},
		snapshotSrc: "腾讯财经",
		dailyMap: map[string][]Bar{
			"600201": makeWedBars(4e9, 5e9, 6e9, 1e6, 1.2e6, 1.5e6, 10, 10.5, 10.8, 11.0),
			"600202": makeWedBars(3e9, 4e9, 5e9, 1e6, 1.2e6, 1.5e6, 10, 10.5, 10.8, 11.0),
			"600203": makeWedBars(2e9, 3e9, 4e9, 1e6, 1.2e6, 1.5e6, 10, 10.5, 10.8, 11.0),
			"600204": makeWedBars(1e9, 2e9, 3e9, 1e6, 1.2e6, 1.5e6, 10, 10.5, 10.8, 11.0),
		},
	}
	out2, err := RunWednesdayScreening(context.Background(), noSnapProvider, WednesdayParams{Workers: 2, TopN: 2}, nil)
	if err != nil {
		t.Fatalf("RunWednesdayScreening without snapshot amounts TopN=2 failed: %v", err)
	}
	if out2.Stats["monday_top_count"] != 2 || len(out2.OverlapPool) != 2 {
		t.Fatalf("expected monday_top_count=2 and overlap=2, got stats=%v len=%d", out2.Stats, len(out2.OverlapPool))
	}
	for _, r := range out2.OverlapPool {
		if r["code"] != "600201" && r["code"] != "600202" {
			t.Fatalf("unexpected stock outside Top 2: %v", r["code"])
		}
	}
}

func TestWednesdayLiveThreeWindowsAndUnion(t *testing.T) {
	sh := shanghaiLocFixed()
	origNow := wednesdayNow
	wednesdayNow = func() time.Time {
		return time.Date(2026, 12, 21, 16, 0, 0, 0, sh)
	}
	defer func() { wednesdayNow = origNow }()

	idxBars := []Bar{
		{Date: "2026-12-18", Close: 3000},
		{Date: "2026-12-21", Close: 3010},
	}
	provider := &fakeWednesdayProvider{
		indexBars: idxBars,
		snapshots: []AShareCandidate{
			{Code: "600001", TXSymbol: "sh600001", Name: "周一甲", Board: "沪主板", Industry: "白酒"},
			{Code: "600002", TXSymbol: "sh600002", Name: "周一乙", Board: "沪主板", Industry: "银行"},
			{Code: "600003", TXSymbol: "sh600003", Name: "周一丙", Board: "沪主板", Industry: "芯片"},
		},
		snapshotSrc: "腾讯财经",
		dailyMap: map[string][]Bar{
			"600001": {
				{Date: "2026-12-18", High: 10.0, Close: 9.8, Volume: 1000, Amount: 1e8},
				{Date: "2026-12-21", High: 10.5, Close: 10.2, Volume: 2000, Amount: 5e8},
			},
			"600002": {
				{Date: "2026-12-18", High: 20.0, Close: 19.5, Volume: 1000, Amount: 1e8},
				{Date: "2026-12-21", High: 20.5, Close: 20.2, Volume: 2000, Amount: 4e8},
			},
			"600003": {
				{Date: "2026-12-18", High: 30.0, Close: 29.5, Volume: 1000, Amount: 1e8},
				{Date: "2026-12-21", High: 29.8, Close: 29.6, Volume: 2000, Amount: 6e8}, // mon_high <= prev_high
			},
		},
		conceptsMap: map[string][]string{
			"600001": {"融资融券", "白酒概念"},
			"600002": {"股份制银行"},
		},
	}

	out, err := RunWednesdayScreening(context.Background(), provider, WednesdayParams{Workers: 2}, nil)
	if err != nil {
		t.Fatalf("Monday freeze failed: %v", err)
	}
	if out.MonDate != "2026-12-21" || out.TueDate != "2026-12-22" || out.WedDate != "2026-12-23" {
		t.Fatalf("unexpected week dates: %+v", out)
	}
	if out.Window2Frozen || out.Window3Frozen {
		t.Fatalf("expected Window2Frozen=false and Window3Frozen=false on Monday, got %v/%v", out.Window2Frozen, out.Window3Frozen)
	}
	if len(out.CandidatePool) != 2 {
		t.Fatalf("candidate_pool len=%d, want 2 (600003 failed mon_high > prev_high)", len(out.CandidatePool))
	}
	if len(out.TuesdayPool) != 0 || len(out.WednesdayPool) != 0 || len(out.OverlapPool) != 0 {
		t.Fatalf("expected empty Tuesday/Wednesday/Overlap on Monday")
	}
	if len(provider.conceptCalls) != 2 {
		t.Fatalf("expected concepts fetched for 2 frozen candidates on Monday, got %v", provider.conceptCalls)
	}

	// Tuesday intraday: 600001 tue_amount (7e8) > mon (5e8) -> hits Window 2; 600002 (3e8 <= 4e8) misses Window 2.
	tueQuotes := map[string]TuesdayLiveQuote{
		"600001": {Code: "600001", Price: 10.8, ChangePct: 5.88, Amount: 7e8, Time: "20261222143000"},
		"600002": {Code: "600002", Price: 20.1, ChangePct: -0.5, Amount: 3e8, Time: "20261222143000"},
	}
	tueRes := EvaluateWednesdayLive(out.CandidatePool, "tue", out.TueDate, tueQuotes, time.Date(2026, 12, 22, 14, 30, 0, 0, sh))
	if tueRes.MarketState != "trading" || len(tueRes.Pool) != 1 || tueRes.Pool[0]["code"] != "600001" {
		t.Fatalf("unexpected Tuesday Window 2 result: %+v", tueRes)
	}
	// Apply patches onto candidates as DB UpdateWednesdayWindow2 would.
	for _, cand := range out.CandidatePool {
		code, _ := cand["code"].(string)
		for k, v := range tueRes.Patches[code] {
			cand[k] = v
		}
	}

	// Wednesday close: 600001 wed (6e8 <= 7e8) misses Window 3; 600002 wed (5e8 > 3e8) hits Window 3.
	wedQuotes := map[string]TuesdayLiveQuote{
		"600001": {Code: "600001", Price: 10.9, ChangePct: 0.93, Amount: 6e8, Time: "20261223150000"},
		"600002": {Code: "600002", Price: 21.0, ChangePct: 4.48, Amount: 5e8, Time: "20261223150000"},
	}
	wedRes := EvaluateWednesdayLive(out.CandidatePool, "wed", out.WedDate, wedQuotes, time.Date(2026, 12, 23, 15, 5, 0, 0, sh))
	if wedRes.MarketState != "closed" || len(wedRes.Pool) != 1 || wedRes.Pool[0]["code"] != "600002" {
		t.Fatalf("unexpected Wednesday Window 3 result: %+v", wedRes)
	}

	union := BuildWednesdayUnion(tueRes.Pool, wedRes.Pool)
	if len(union) != 2 {
		t.Fatalf("union len=%d, want 2 (600001 from W2 + 600002 from W3)", len(union))
	}
}



