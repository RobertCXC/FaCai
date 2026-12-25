package db

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
)

func strPtr(s string) *string { return &s }

func TestRunsCRUDAndSanitization(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() { _ = d.Close() }()

	// Empty list serializes as [] rather than null.
	emptyRuns, err := d.ListRuns(ctx, 10, "")
	if err != nil {
		t.Fatalf("ListRuns empty failed: %v", err)
	}
	if emptyRuns == nil || len(emptyRuns) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", emptyRuns)
	}
	if raw, _ := json.Marshal(emptyRuns); string(raw) != "[]" {
		t.Fatalf("expected [], got %s", raw)
	}

	runID, err := d.CreateRun(ctx, RunCreateInput{
		Market:     "ashare",
		Strategy:   "stage2",
		Params:     map[string]any{"min_mcap": 50},
		Stats:      map[string]any{"ratio_nan": math.NaN(), "ratio_inf": math.Inf(1)},
		DataSource: strPtr("tencent"),
		FunnelSteps: []FunnelStep{
			{Name: "全市场快照", Count: 5000, Dropped: 0, Note: "ok"},
			{Name: "最终命中", Count: 2, Dropped: 4998, Note: "stage2"},
		},
		DurationSec: 12.345, // half-to-even -> 12.34
		CreatedAt:   "2026-12-25T15:30:00+08:00",
		Results: []map[string]any{
			{
				"code":        "600519.SH",
				"name":        "贵州茅台",
				"pattern_tag": "标准Stage2",
				"close":       1520.5,
				"change_pct":  math.NaN(),
				"rs_score":    92.3,
				"trade_date":  "2026-12-25",
				"nested":      map[string]any{"neg_inf": math.Inf(-1), "ok": 1},
			},
			{
				"code":       "000858.SZ",
				"name":       "五粮液",
				"close":      135.2,
				"change_pct": 1.8,
				"rs_score":   85.1,
				"trade_date": "2026-12-25",
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateRun failed: %v", err)
	}

	runs, err := d.ListRuns(ctx, 10, "ashare")
	if err != nil || len(runs) != 1 || runs[0].ID != runID {
		t.Fatalf("ListRuns(ashare) got %+v err=%v", runs, err)
	}
	if runs[0].DurationSec != 12.34 {
		t.Fatalf("DurationSec=%v want 12.34", runs[0].DurationSec)
	}

	usRuns, err := d.ListRuns(ctx, 10, "us")
	if err != nil || len(usRuns) != 0 {
		t.Fatalf("ListRuns(us) got %+v err=%v", usRuns, err)
	}

	detail, err := d.GetRunDetail(ctx, runID)
	if err != nil || detail == nil {
		t.Fatalf("GetRunDetail failed: detail=%v err=%v", detail, err)
	}
	if detail.Stats["ratio_nan"] != nil || detail.Stats["ratio_inf"] != nil {
		t.Fatalf("expected NaN/Inf sanitized to nil in stats, got %+v", detail.Stats)
	}
	if len(detail.FunnelSteps) != 2 {
		t.Fatalf("expected 2 funnel steps, got %+v", detail.FunnelSteps)
	}
	if len(detail.PatternCounts) != 2 || detail.PatternCounts[0].Tag != "标准Stage2" && detail.PatternCounts[1].Tag != "标准Stage2" {
		t.Fatalf("expected computed pattern counts including 未分类, got %+v", detail.PatternCounts)
	}
	if detail.Results[0]["change_pct"] != nil {
		t.Fatalf("expected NaN change_pct sanitized to nil, got %+v", detail.Results[0]["change_pct"])
	}
	nested, _ := detail.Results[0]["nested"].(map[string]any)
	if nested["neg_inf"] != nil {
		t.Fatalf("expected -Inf nested value sanitized to nil, got %+v", nested)
	}

	// Verify run_results row stored NULL for NaN change_pct.
	var dbChangePct *float64
	if err := d.Read.QueryRowContext(ctx, `SELECT change_pct FROM run_results WHERE run_id = ? AND rank = 1`, runID).Scan(&dbChangePct); err != nil {
		t.Fatalf("query run_results change_pct: %v", err)
	}
	if dbChangePct != nil {
		t.Fatalf("expected SQL NULL for NaN change_pct, got %v", *dbChangePct)
	}

	// Empty run serializes funnel_steps, pattern_counts, results as [].
	emptyID, err := d.CreateRun(ctx, RunCreateInput{
		Market:   "us",
		Strategy: "livermore",
	})
	if err != nil {
		t.Fatalf("CreateRun empty failed: %v", err)
	}
	emptyDetail, err := d.GetRunDetail(ctx, emptyID)
	if err != nil || emptyDetail == nil {
		t.Fatalf("GetRunDetail empty failed: %v", err)
	}
	rawJSON, err := json.Marshal(emptyDetail)
	if err != nil {
		t.Fatalf("marshal empty detail: %v", err)
	}
	var parsed map[string]any
	_ = json.Unmarshal(rawJSON, &parsed)
	for _, k := range []string{"funnel_steps", "pattern_counts", "results"} {
		arr, ok := parsed[k].([]any)
		if !ok || len(arr) != 0 {
			t.Fatalf("expected field %q to serialize as [], got %T (%v)", k, parsed[k], parsed[k])
		}
	}

	// Not found returns (nil, nil).
	missing, err := d.GetRunDetail(ctx, 99999)
	if err != nil || missing != nil {
		t.Fatalf("expected (nil, nil) for missing run, got (%v, %v)", missing, err)
	}

	// DeleteRun cascades run_results.
	deleted, err := d.DeleteRun(ctx, runID)
	if err != nil || !deleted {
		t.Fatalf("DeleteRun deleted=%v err=%v", deleted, err)
	}
	var cnt int
	if err := d.Read.QueryRowContext(ctx, `SELECT COUNT(*) FROM run_results WHERE run_id = ?`, runID).Scan(&cnt); err != nil || cnt != 0 {
		t.Fatalf("expected 0 run_results after DeleteRun, got %d err=%v", cnt, err)
	}
	deletedAgain, err := d.DeleteRun(ctx, runID)
	if err != nil || deletedAgain {
		t.Fatalf("expected (false, nil) on second delete, got (%v, %v)", deletedAgain, err)
	}
}

func TestBatchesResonanceAndCascadeDelete(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() { _ = d.Close() }()

	emptyBatches, err := d.ListBatches(ctx, 10, "")
	if err != nil || emptyBatches == nil || len(emptyBatches) != 0 {
		t.Fatalf("expected empty non-nil batches, got %#v err=%v", emptyBatches, err)
	}

	batchID, runIDs, err := d.CreateBatch(ctx, BatchCreateInput{
		Market:      "ashare",
		Strategies:  []string{"stage2", "livermore"},
		Params:      map[string]any{"min_mcap": 50},
		DataSource:  strPtr("tencent"),
		DurationSec: 20.5,
		CreatedAt:   "2026-12-25T16:00:00+08:00",
		Runs: []RunCreateInput{
			{
				Strategy: "stage2",
				Results: []map[string]any{
					{"code": "600519.SH", "name": "贵州茅台", "pattern_tag": "Stage2突破", "close": 1520.0, "rs_score": 95.0, "trade_date": "2026-12-25"},
					{"code": "000858.SZ", "name": "五粮液", "pattern_tag": "Stage2蓄势", "close": 135.0, "rs_score": 82.0, "trade_date": "2026-12-25"},
				},
			},
			{
				Strategy: "livermore",
				Results: []map[string]any{
					// Lowercase code verifies uppercase merge key.
					{"code": "600519.sh", "name": "贵州茅台", "pattern_tag": "放量波段", "close": 1520.0, "relative_volume_10d": 2.4, "trade_date": "2026-12-25"},
					{"code": "300750.SZ", "name": "宁德时代", "pattern_tag": "放量启动", "close": 260.0, "relative_volume_10d": 1.9, "trade_date": "2026-12-25"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateBatch failed: %v", err)
	}
	if len(runIDs) != 2 {
		t.Fatalf("expected 2 child run IDs, got %v", runIDs)
	}

	batches, err := d.ListBatches(ctx, 10, "ashare")
	if err != nil || len(batches) != 1 {
		t.Fatalf("ListBatches got %+v err=%v", batches, err)
	}
	if batches[0].TotalUniqueCount != 3 || batches[0].ResonanceCount != 1 {
		t.Fatalf("counts total=%d resonance=%d (want 3, 1)", batches[0].TotalUniqueCount, batches[0].ResonanceCount)
	}
	if len(batches[0].Runs) != 2 {
		t.Fatalf("expected 2 child briefs, got %+v", batches[0].Runs)
	}

	detail, err := d.GetBatchDetail(ctx, batchID)
	if err != nil || detail == nil {
		t.Fatalf("GetBatchDetail failed: detail=%v err=%v", detail, err)
	}
	if len(detail.RunDetails) != 2 || len(detail.ResonanceResults) != 3 {
		t.Fatalf("run_details=%d resonance=%d", len(detail.RunDetails), len(detail.ResonanceResults))
	}

	top := detail.ResonanceResults[0]
	if top["code"] != "600519.SH" {
		t.Fatalf("expected resonant stock first, got %+v", top)
	}
	if mc, _ := toInt(top["match_count"]); mc != 2 {
		t.Fatalf("match_count=%d want 2", mc)
	}
	if !reflect.DeepEqual(top["matched_strategies"], []string{"stage2", "livermore"}) {
		t.Fatalf("matched_strategies=%#v", top["matched_strategies"])
	}
	if !reflect.DeepEqual(top["strategy_patterns"], map[string]string{
		"stage2":    "Stage2突破",
		"livermore": "放量波段",
	}) {
		t.Fatalf("strategy_patterns=%#v", top["strategy_patterns"])
	}
	if top["relative_volume_10d"] != 2.4 {
		t.Fatalf("expected merged relative_volume_10d=2.4, got %#v", top["relative_volume_10d"])
	}

	// Verify observed trading dates helper.
	_, err = d.CreateRun(ctx, RunCreateInput{
		Market:    "ashare",
		Strategy:  "stage2",
		Status:    "completed",
		CreatedAt: "2026-12-24T15:00:00+08:00",
		Results:   []map[string]any{{"code": "600519.SH", "trade_date": "2026-12-24"}},
	})
	if err != nil {
		t.Fatalf("CreateRun 2026-12-24 failed: %v", err)
	}
	_, err = d.CreateRun(ctx, RunCreateInput{
		Market:    "ashare",
		Strategy:  "stage2",
		Status:    "failed",
		CreatedAt: "2026-12-23T15:00:00+08:00",
		Results:   []map[string]any{{"code": "600519.SH", "trade_date": "2026-12-23"}},
	})
	if err != nil {
		t.Fatalf("CreateRun failed status failed: %v", err)
	}
	dates, err := d.GetObservedTradingDates(ctx, "ashare", 30)
	if err != nil {
		t.Fatalf("GetObservedTradingDates failed: %v", err)
	}
	if !reflect.DeepEqual(dates, []string{"2026-12-24", "2026-12-25"}) {
		t.Fatalf("observed dates=%v want [2026-12-24 2026-12-25]", dates)
	}

	// DeleteBatch cascades deletion to child runs and run_results.
	deleted, err := d.DeleteBatch(ctx, batchID)
	if err != nil || !deleted {
		t.Fatalf("DeleteBatch deleted=%v err=%v", deleted, err)
	}
	var childRuns, childResults int
	_ = d.Read.QueryRowContext(ctx, `SELECT COUNT(*) FROM runs WHERE batch_id = ?`, batchID).Scan(&childRuns)
	_ = d.Read.QueryRowContext(ctx, `SELECT COUNT(*) FROM run_results WHERE run_id IN (?, ?)`, runIDs[0], runIDs[1]).Scan(&childResults)
	if childRuns != 0 || childResults != 0 {
		t.Fatalf("expected cascade delete to clear child runs=%d results=%d", childRuns, childResults)
	}

	// DeleteRun on a batch child updates parent batch stats, and deleting the last removes the batch.
	b2ID, b2RunIDs, err := d.CreateBatch(ctx, BatchCreateInput{
		Market:     "us",
		Strategies: []string{"stage2", "livermore"},
		Runs: []RunCreateInput{
			{Strategy: "stage2", Results: []map[string]any{{"symbol": "NVDA", "rs_score": 98.0}}},
			{Strategy: "livermore", Results: []map[string]any{{"symbol": "NVDA", "relative_volume_10d": 2.1}, {"symbol": "AAPL"}}},
		},
	})
	if err != nil {
		t.Fatalf("CreateBatch b2 failed: %v", err)
	}
	if ok, err := d.DeleteRun(ctx, b2RunIDs[0]); err != nil || !ok {
		t.Fatalf("DeleteRun child 0 failed: ok=%v err=%v", ok, err)
	}
	b2Detail, err := d.GetBatchDetail(ctx, b2ID)
	if err != nil || b2Detail == nil {
		t.Fatalf("GetBatchDetail b2 failed: detail=%v err=%v", b2Detail, err)
	}
	if !reflect.DeepEqual(b2Detail.Strategies, []string{"livermore"}) || b2Detail.TotalUniqueCount != 2 || b2Detail.ResonanceCount != 0 {
		t.Fatalf("unexpected b2 after partial delete: %+v", b2Detail.BatchSummary)
	}
	if ok, err := d.DeleteRun(ctx, b2RunIDs[1]); err != nil || !ok {
		t.Fatalf("DeleteRun child 1 failed: ok=%v err=%v", ok, err)
	}
	b2Gone, err := d.GetBatchDetail(ctx, b2ID)
	if err != nil || b2Gone != nil {
		t.Fatalf("expected empty batch removed, got (%v, %v)", b2Gone, err)
	}
}

func TestExports(t *testing.T) {
	runDetail := &RunDetail{
		RunSummary: RunSummary{ID: 1, Market: "ashare", Strategy: "stage2"},
		Results: []map[string]any{
			{
				"code":        "600519.SH",
				"name":        "贵州茅台",
				"pattern_tag": "标准Stage2",
				"close":       1520.5,
				"rs_score":    95.2,
				"appearance_30d": map[string]any{
					"days_30d":                4,
					"observed_days_30d":       10,
					"strategy_hits_30d":       6,
					"distinct_strategies_30d": 2,
					"streak_days":             3,
				},
			},
		},
	}

	csvBytes, err := FormatRunCSV(runDetail)
	if err != nil {
		t.Fatalf("FormatRunCSV failed: %v", err)
	}
	if !bytes.HasPrefix(csvBytes, []byte(utf8BOM)) {
		t.Fatalf("FormatRunCSV missing UTF-8 BOM")
	}
	records, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(csvBytes, []byte(utf8BOM)))).ReadAll()
	if err != nil || len(records) != 2 {
		t.Fatalf("parse run csv failed: len=%d err=%v", len(records), err)
	}
	header := strings.Join(records[0], ",")
	if strings.Contains(header, "appearance_30d") {
		t.Fatalf("appearance_30d should be flattened, header=%s", header)
	}
	for _, col := range []string{
		"appear_days_30d",
		"appear_observed_days_30d",
		"appear_strategy_hits_30d",
		"appear_distinct_strategies_30d",
		"appear_streak_days",
	} {
		if !strings.Contains(header, col) {
			t.Fatalf("missing flattened column %q in header %s", col, header)
		}
	}

	batchDetail := &BatchDetail{
		BatchSummary: BatchSummary{ID: 1, Market: "ashare"},
		ResonanceResults: []map[string]any{
			{
				"code":                   "600519.SH",
				"name":                   "贵州茅台",
				"match_count":            2,
				"matched_strategies":     []string{"stage2", "livermore"},
				"matched_strategy_names": []string{"Stage 2", "Livermore"},
				"strategy_patterns":      map[string]string{"stage2": "突破"},
				"appearance_30d": map[string]any{
					"days_30d":                4,
					"observed_days_30d":       10,
					"strategy_hits_30d":       6,
					"distinct_strategies_30d": 2,
					"streak_days":             3,
				},
			},
			{
				"code":        "000858.SZ",
				"name":        "五粮液",
				"match_count": 1,
			},
		},
	}

	batchCSV, err := FormatBatchCSV(batchDetail, 2)
	if err != nil {
		t.Fatalf("FormatBatchCSV failed: %v", err)
	}
	if !bytes.HasPrefix(batchCSV, []byte(utf8BOM)) {
		t.Fatalf("FormatBatchCSV missing UTF-8 BOM")
	}
	bText := string(bytes.TrimPrefix(batchCSV, []byte(utf8BOM)))
	if strings.Contains(bText, "strategy_patterns") || strings.Contains(bText, "appearance_30d") {
		t.Fatalf("batch csv should omit strategy_patterns and appearance_30d: %s", bText)
	}
	if !strings.Contains(bText, "stage2 | livermore") {
		t.Fatalf("batch csv should join slices with ' | ': %s", bText)
	}
	if strings.Contains(bText, "000858.SZ") {
		t.Fatalf("batch csv minHits=2 should exclude 000858.SZ: %s", bText)
	}

	codes := FormatCodesText([]map[string]any{
		{"code": "600519.SH", "symbol": "600519"},
		{"symbol": "000858.SZ"},
		{"name": "skip-empty"},
	})
	if string(codes) != "600519.SH\n000858.SZ\n" {
		t.Fatalf("FormatCodesText=%q", codes)
	}
	if empty := FormatCodesText(nil); len(empty) != 0 {
		t.Fatalf("FormatCodesText(nil)=%q", empty)
	}

	wedCSV, err := FormatWednesdayCSV([]map[string]any{
		{"code": "600519.SH", "name": "贵州茅台", "board": "主板", "close": 1520.5},
	})
	if err != nil {
		t.Fatalf("FormatWednesdayCSV failed: %v", err)
	}
	if !bytes.HasPrefix(wedCSV, []byte(utf8BOM)) {
		t.Fatalf("FormatWednesdayCSV missing UTF-8 BOM")
	}
	wedRecords, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(wedCSV, []byte(utf8BOM)))).ReadAll()
	if err != nil || len(wedRecords) != 2 {
		t.Fatalf("parse wednesday csv failed: len=%d err=%v", len(wedRecords), err)
	}
	if !reflect.DeepEqual(wedRecords[0], wednesdayCSVFields) {
		t.Fatalf("wednesday csv header=%v want=%v", wedRecords[0], wednesdayCSVFields)
	}

	wedCodes := FormatWednesdayCodes([]map[string]any{{"code": "600519.SH"}})
	if string(wedCodes) != "600519.SH\n" {
		t.Fatalf("FormatWednesdayCodes=%q", wedCodes)
	}
}
