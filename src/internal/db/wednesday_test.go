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

func TestWednesdayEmptyDB(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() { _ = d.Close() }()

	latest, err := d.GetLatestWednesdayRun(ctx)
	if err != nil {
		t.Fatalf("GetLatestWednesdayRun empty failed: %v", err)
	}
	if latest != nil {
		t.Fatalf("expected nil latest on empty DB, got %+v", latest)
	}

	got, err := d.GetWednesdayRun(ctx, 1)
	if err != nil {
		t.Fatalf("GetWednesdayRun empty failed: %v", err)
	}
	if got != nil {
		t.Fatalf("expected nil for missing id on empty DB, got %+v", got)
	}
}

func TestWednesdaySaveGetAndSanitization(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() { _ = d.Close() }()

	// Run 1: nil pools, nil stats, nil DataSource, empty CreatedAt, half-to-even rounding down.
	id1, err := d.SaveWednesdayRun(ctx, WednesdayRunInput{
		WeekMonday:  "2026-12-07",
		MonDate:     "2026-12-07",
		TueDate:     "2026-12-08",
		WedDate:     "2026-12-09",
		DurationSec: 12.345, // half-to-even -> 12.34
	})
	if err != nil {
		t.Fatalf("SaveWednesdayRun #1 failed: %v", err)
	}

	// Verify DB stored {} and [] rather than null.
	var rawStats, rawWeeks, rawOverlap, rawTue, rawWed string
	err = d.Read.QueryRowContext(
		ctx,
		`SELECT stats_json, available_weeks_json, overlap_json, tuesday_json, wednesday_json FROM wednesday_runs WHERE id = ?`,
		id1,
	).Scan(&rawStats, &rawWeeks, &rawOverlap, &rawTue, &rawWed)
	if err != nil {
		t.Fatalf("query raw wednesday_runs #1 failed: %v", err)
	}
	if rawStats != "{}" {
		t.Fatalf("stats_json=%q want {}", rawStats)
	}
	for name, val := range map[string]string{
		"available_weeks_json": rawWeeks,
		"overlap_json":         rawOverlap,
		"tuesday_json":         rawTue,
		"wednesday_json":       rawWed,
	} {
		if val != "[]" {
			t.Fatalf("%s=%q want []", name, val)
		}
	}

	// Verify serialized JSON shape for empty run matches WednesdayRunDetail contract.
	run1, err := d.GetWednesdayRun(ctx, id1)
	if err != nil || run1 == nil {
		t.Fatalf("GetWednesdayRun(%d) failed: run=%v err=%v", id1, run1, err)
	}
	if run1.DurationSec != 12.34 {
		t.Fatalf("run1.DurationSec=%v want 12.34", run1.DurationSec)
	}
	if run1.DataSource != nil {
		t.Fatalf("run1.DataSource=%v want nil", *run1.DataSource)
	}
	if strings.TrimSpace(run1.CreatedAt) == "" {
		t.Fatalf("expected defaulted non-empty CreatedAt")
	}

	jsonBytes, err := json.Marshal(run1)
	if err != nil {
		t.Fatalf("marshal run1 failed: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(jsonBytes, &obj); err != nil {
		t.Fatalf("unmarshal run1 JSON failed: %v", err)
	}
	wantKeys := []string{
		"id", "week_monday", "prev_trade_date", "mon_date", "tue_date", "wed_date",
		"top_n", "data_source", "duration_sec", "frozen_at", "stats", "available_weeks",
		"candidate_pool", "overlap_pool", "tuesday_pool", "wednesday_pool",
		"window2_frozen", "window3_frozen",
		"tue_last_as_of_time", "tue_last_refreshed_at",
		"wed_last_as_of_time", "wed_last_refreshed_at",
		"created_at",
	}
	if len(obj) != len(wantKeys) {
		t.Fatalf("JSON key count=%d want %d; got %v", len(obj), len(wantKeys), obj)
	}
	for _, k := range wantKeys {
		if _, ok := obj[k]; !ok {
			t.Fatalf("missing JSON key %q in %s", k, jsonBytes)
		}
	}
	for _, k := range []string{"available_weeks", "candidate_pool", "overlap_pool", "tuesday_pool", "wednesday_pool"} {
		if !strings.Contains(string(jsonBytes), `"`+k+`":[]`) {
			t.Fatalf("expected %q to serialize as [], got %s", k, jsonBytes)
		}
	}
	if !strings.Contains(string(jsonBytes), `"stats":{}`) {
		t.Fatalf("expected stats to serialize as {}, got %s", jsonBytes)
	}
	if !strings.Contains(string(jsonBytes), `"data_source":null`) {
		t.Fatalf("expected data_source to serialize as null, got %s", jsonBytes)
	}

	// Run 2: NaN/Inf sanitization, half-to-even rounding up, populated pools for CSV/codes integration.
	id2, err := d.SaveWednesdayRun(ctx, WednesdayRunInput{
		WeekMonday:  "2026-12-14",
		MonDate:     "2026-12-14",
		TueDate:     "2026-12-15",
		WedDate:     "2026-12-16",
		DataSource:  strPtr("tencent"),
		DurationSec: 12.355, // half-to-even -> 12.36
		CreatedAt:   "2026-12-16T15:30:00+08:00",
		Stats: map[string]any{
			"total_scanned": 5000,
			"nan_val":       math.NaN(),
			"pos_inf":       math.Inf(1),
			"neg_inf":       math.Inf(-1),
			"nested":        map[string]any{"bad": math.NaN(), "ok": 42},
		},
		AvailableWeeks: []map[string]any{
			{"week_monday": "2026-12-14", "label": "2026-12-14 ~ 2026-12-16", "ratio": math.Inf(1)},
		},
		OverlapPool: []map[string]any{
			{
				"code":             "600519.SH",
				"name":             "贵州茅台",
				"board":            "主板",
				"close":            1520.5,
				"change_pct":       math.NaN(),
				"mon_amount_rank":  1,
				"prev_high":        1500.0,
				"mon_high":         1515.0,
				"mon_amount":       80.5,
				"tue_amount":       70.2,
				"wed_amount":       65.1,
				"tue_vs_mon_ratio": 0.87,
				"wed_vs_mon_ratio": 0.81,
				"mon_change_pct":   2.1,
				"tue_change_pct":   math.Inf(-1),
				"wed_change_pct":   1.5,
				"mcap_yi":          19000.0,
			},
			{
				"code":  "000858.SZ",
				"name":  "五粮液",
				"board": "主板",
				"close": 135.2,
			},
		},
		TuesdayPool: []map[string]any{
			{"code": "300750.SZ", "tue_vs_mon_ratio": math.NaN()},
		},
		WednesdayPool: []map[string]any{
			{"code": "600519.SH", "name": "贵州茅台", "wed_vs_mon_ratio": 0.81},
			nil,
		},
	})
	if err != nil {
		t.Fatalf("SaveWednesdayRun #2 failed: %v", err)
	}

	// Run 3: earlier week_monday and created_at, but newest id (verifies ORDER BY id DESC).
	id3, err := d.SaveWednesdayRun(ctx, WednesdayRunInput{
		WeekMonday:  "2026-11-30",
		MonDate:     "2026-11-30",
		TueDate:     "2026-12-01",
		WedDate:     "2026-12-02",
		DataSource:  strPtr("eastmoney"),
		DurationSec: math.NaN(),
		CreatedAt:   "2026-12-02T15:05:00+08:00",
	})
	if err != nil {
		t.Fatalf("SaveWednesdayRun #3 failed: %v", err)
	}

	latest, err := d.GetLatestWednesdayRun(ctx)
	if err != nil || latest == nil {
		t.Fatalf("GetLatestWednesdayRun failed: latest=%v err=%v", latest, err)
	}
	if latest.ID != id3 || latest.WeekMonday != "2026-11-30" {
		t.Fatalf("latest=%+v want id=%d week_monday=2026-11-30", latest, id3)
	}
	if latest.DurationSec != 0 {
		t.Fatalf("expected NaN DurationSec sanitized to 0, got %v", latest.DurationSec)
	}
	if latest.DataSource == nil || *latest.DataSource != "eastmoney" {
		t.Fatalf("latest.DataSource=%v want eastmoney", latest.DataSource)
	}

	run2, err := d.GetWednesdayRun(ctx, id2)
	if err != nil || run2 == nil {
		t.Fatalf("GetWednesdayRun(%d) failed: run=%v err=%v", id2, run2, err)
	}
	if run2.DurationSec != 12.36 {
		t.Fatalf("run2.DurationSec=%v want 12.36", run2.DurationSec)
	}
	if run2.DataSource == nil || *run2.DataSource != "tencent" {
		t.Fatalf("run2.DataSource=%v want tencent", run2.DataSource)
	}
	if run2.CreatedAt != "2026-12-16T15:30:00+08:00" {
		t.Fatalf("run2.CreatedAt=%q", run2.CreatedAt)
	}
	if run2.Stats["nan_val"] != nil || run2.Stats["pos_inf"] != nil || run2.Stats["neg_inf"] != nil {
		t.Fatalf("expected NaN/Inf sanitized to nil in stats, got %+v", run2.Stats)
	}
	nested, _ := run2.Stats["nested"].(map[string]any)
	if nested["bad"] != nil || nested["ok"] != float64(42) {
		t.Fatalf("unexpected nested stats: %+v", nested)
	}
	if run2.AvailableWeeks[0]["ratio"] != nil {
		t.Fatalf("expected Inf sanitized to nil in available_weeks, got %+v", run2.AvailableWeeks[0])
	}
	if run2.OverlapPool[0]["change_pct"] != nil || run2.OverlapPool[0]["tue_change_pct"] != nil {
		t.Fatalf("expected NaN/Inf sanitized to nil in overlap_pool, got %+v", run2.OverlapPool[0])
	}
	if run2.TuesdayPool[0]["tue_vs_mon_ratio"] != nil {
		t.Fatalf("expected NaN sanitized to nil in tuesday_pool, got %+v", run2.TuesdayPool[0])
	}
	if len(run2.WednesdayPool) != 2 || run2.WednesdayPool[1] == nil {
		t.Fatalf("expected nil pool item normalized to empty map, got %+v", run2.WednesdayPool)
	}

	missing, err := d.GetWednesdayRun(ctx, 999)
	if err != nil || missing != nil {
		t.Fatalf("GetWednesdayRun(999)=%v err=%v want nil, nil", missing, err)
	}

	// Integration with FormatWednesdayCSV and FormatWednesdayCodes.
	csvBytes, err := FormatWednesdayCSV(run2.OverlapPool)
	if err != nil {
		t.Fatalf("FormatWednesdayCSV failed: %v", err)
	}
	if !bytes.HasPrefix(csvBytes, []byte(utf8BOM)) {
		t.Fatalf("FormatWednesdayCSV missing UTF-8 BOM")
	}
	records, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(csvBytes, []byte(utf8BOM)))).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV failed: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("expected header + 2 rows, got %d: %v", len(records), records)
	}
	if !reflect.DeepEqual(records[0], wednesdayCSVFields) {
		t.Fatalf("CSV header=%v want %v", records[0], wednesdayCSVFields)
	}
	if records[1][0] != "600519.SH" || records[1][1] != "贵州茅台" || records[1][4] != "" {
		t.Fatalf("unexpected row 1: %v", records[1])
	}
	if records[1][14] != "" || records[1][15] != "1.5" {
		t.Fatalf("unexpected row 1 pct columns: %v", records[1])
	}

	codes := FormatWednesdayCodes(run2.OverlapPool)
	if string(codes) != "600519.SH\n000858.SZ\n" {
		t.Fatalf("FormatWednesdayCodes=%q", string(codes))
	}
	if emptyCodes := FormatWednesdayCodes(run1.OverlapPool); len(emptyCodes) != 0 {
		t.Fatalf("expected empty codes for empty pool, got %q", string(emptyCodes))
	}

	// ListWednesdayRuns returns summaries ordered by id DESC with accurate JSON counts.
	list, err := d.ListWednesdayRuns(ctx, 10)
	if err != nil {
		t.Fatalf("ListWednesdayRuns failed: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("ListWednesdayRuns len=%d want 3", len(list))
	}
	if list[0].ID != id3 || list[1].ID != id2 || list[2].ID != id1 {
		t.Fatalf("unexpected order: %+v", list)
	}
	if list[1].OverlapCount != 2 || list[1].TuesdayCount != 1 || list[1].WednesdayCount != 2 {
		t.Fatalf("unexpected counts for run2: %+v", list[1])
	}

	// Limit parameter works.
	limited, err := d.ListWednesdayRuns(ctx, 2)
	if err != nil || len(limited) != 2 {
		t.Fatalf("ListWednesdayRuns(2) got len=%d err=%v", len(limited), err)
	}

	// DeleteWednesdayRun deletes existing row and returns false for missing id.
	deleted, err := d.DeleteWednesdayRun(ctx, id2)
	if err != nil || !deleted {
		t.Fatalf("DeleteWednesdayRun(%d) deleted=%v err=%v", id2, deleted, err)
	}
	deletedAgain, err := d.DeleteWednesdayRun(ctx, id2)
	if err != nil || deletedAgain {
		t.Fatalf("DeleteWednesdayRun(%d) second deleted=%v err=%v", id2, deletedAgain, err)
	}
	afterDelete, err := d.ListWednesdayRuns(ctx, 10)
	if err != nil || len(afterDelete) != 2 {
		t.Fatalf("expected 2 runs after delete, got len=%d err=%v", len(afterDelete), err)
	}
}
