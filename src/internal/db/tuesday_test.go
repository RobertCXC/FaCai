package db

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestTuesdaySaveGetUpdateMatchedListDeleteAndExport(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() { _ = d.Close() }()

	if latest, err := d.GetLatestTuesdayRun(ctx); err != nil || latest != nil {
		t.Fatalf("expected nil empty latest, got %v err=%v", latest, err)
	}

	curves := map[string][]float64{
		"600519": {1e7, 2e7, 5e9},
	}
	candidates := []map[string]any{
		{
			"code":            "600519",
			"name":            "贵州茅台",
			"board":           "沪主板",
			"mon_amount_rank": 1,
			"mon_high":        1500.0,
			"prev_high":       1505.0,
			"mon_amount":      5e9,
		},
	}

	id, err := d.SaveTuesdayRun(ctx, TuesdayRunInput{
		WeekMonday:    "2026-12-28",
		PrevTradeDate: "2026-12-25",
		MonDate:       "2026-12-28",
		TueDate:       "2026-12-29",
		TopN:          2500,
		DurationSec:   3.456, // half-to-even -> 3.46
		FrozenAt:      "2026-12-28T15:30:00+08:00",
		Stats: map[string]any{
			"monday_top_count": 2500,
			"candidate_count":  1,
		},
		CandidatePool: candidates,
		Curves:        curves,
	})
	if err != nil {
		t.Fatalf("SaveTuesdayRun failed: %v", err)
	}

	// Update matched pool (Window 2) and confirm frozen CandidatePool & Curves remain intact.
	matched := []map[string]any{
		{
			"code":                  "600519",
			"name":                  "贵州茅台",
			"board":                 "沪主板",
			"as_of_time":            "10:15",
			"tue_price":             1512.0,
			"tue_change_pct":        1.2,
			"tue_cum_amount":        5.5e9,
			"mon_amount":            5.0e9,
			"tue_vs_mon_full_ratio": 1.1,
			"diff_amount":           5e8,
		},
	}
	if err := d.UpdateTuesdayMatched(ctx, id, matched, "10:15", "10:15:02"); err != nil {
		t.Fatalf("UpdateTuesdayMatched failed: %v", err)
	}

	got, gotCurves, err := d.GetTuesdayRunWithCurves(ctx, id)
	if err != nil || got == nil {
		t.Fatalf("GetTuesdayRunWithCurves failed: got=%v err=%v", got, err)
	}
	if got.DurationSec != 3.46 || got.TopN != 2500 {
		t.Fatalf("unexpected duration/topN: %+v", got)
	}
	if len(got.CandidatePool) != 1 || got.CandidatePool[0]["code"] != "600519" {
		t.Fatalf("frozen CandidatePool mutated: %+v", got.CandidatePool)
	}
	if len(gotCurves["600519"]) != 3 || gotCurves["600519"][2] != 5e9 {
		t.Fatalf("frozen Curves mutated: %+v", gotCurves)
	}
	if len(got.MatchedPool) != 1 || got.LastAsOfTime != "10:15" || got.LastRefreshedAt != "10:15:02" {
		t.Fatalf("unexpected MatchedPool update: %+v", got)
	}

	summaries, err := d.ListTuesdayRuns(ctx, 10)
	if err != nil || len(summaries) != 1 {
		t.Fatalf("ListTuesdayRuns failed: %+v err=%v", summaries, err)
	}
	if summaries[0].CandidateCount != 1 || summaries[0].MatchedCount != 1 || summaries[0].MondayTopCount != 2500 {
		t.Fatalf("unexpected summary counts: %+v", summaries[0])
	}

	// CSV + Codes export
	csvBytes, err := FormatTuesdayCSV(got.MatchedPool, "matched")
	if err != nil || !bytes.HasPrefix(csvBytes, []byte(utf8BOM)) || !strings.Contains(string(csvBytes), "tue_vs_mon_full_ratio") {
		t.Fatalf("unexpected matched CSV: err=%v %q", err, string(csvBytes))
	}
	candCSV, err := FormatTuesdayCSV(got.CandidatePool, "candidate")
	if err != nil || !strings.Contains(string(candCSV), "prev_high") {
		t.Fatalf("unexpected candidate CSV: err=%v %q", err, string(candCSV))
	}
	codes := FormatTuesdayCodes(got.MatchedPool)
	if string(codes) != "600519\n" {
		t.Fatalf("unexpected codes: %q", string(codes))
	}

	deleted, err := d.DeleteTuesdayRun(ctx, id)
	if err != nil || !deleted {
		t.Fatalf("DeleteTuesdayRun failed: deleted=%v err=%v", deleted, err)
	}
}

func TestTuesdayWindow2FreezeAndAtomicWindow3Transfer(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() { _ = d.Close() }()

	id, err := d.SaveTuesdayRun(ctx, TuesdayRunInput{
		WeekMonday:    "2026-04-06",
		PrevTradeDate: "2026-04-03",
		MonDate:       "2026-04-06",
		TueDate:       "2026-04-07",
		TopN:          2500,
		CandidatePool: []map[string]any{
			{"code": "600519", "name": "贵州茅台", "board": "沪主板", "mon_amount_rank": 1, "mon_amount": 5e9},
			{"code": "300750", "name": "宁德时代", "board": "创业板", "mon_amount_rank": 2, "mon_amount": 4e9},
		},
	})
	if err != nil {
		t.Fatalf("SaveTuesdayRun failed: %v", err)
	}

	// Verify wed_date is automatically inferred when omitted.
	initDetail, err := d.GetTuesdayRun(ctx, id)
	if err != nil || initDetail == nil || initDetail.WedDate != "2026-04-08" {
		t.Fatalf("expected inferred wed_date=2026-04-08, got %+v err=%v", initDetail, err)
	}

	// Freeze Window 2 after Tuesday close.
	w2Initial := []map[string]any{
		{"code": "600519", "name": "贵州茅台", "board": "沪主板", "tue_high": 1520.0, "tue_cum_amount": 6e9},
		{"code": "300750", "name": "宁德时代", "board": "创业板", "tue_high": 210.0, "tue_cum_amount": 5e9},
	}
	gotW2, frozen, err := d.UpdateTuesdayWindow2(ctx, id, w2Initial, true, "15:00", "15:00:05")
	if err != nil || !frozen || len(gotW2) != 2 {
		t.Fatalf("UpdateTuesdayWindow2 freeze failed: len=%d frozen=%v err=%v", len(gotW2), frozen, err)
	}

	// Subsequent Window 2 update must NOT overwrite frozen Window 2.
	gotW2After, frozenAfter, err := d.UpdateTuesdayWindow2(ctx, id, []map[string]any{
		{"code": "000001", "name": "平安银行"},
	}, false, "15:05", "15:05:00")
	if err != nil || !frozenAfter || len(gotW2After) != 2 {
		t.Fatalf("expected frozen Window 2 to reject overwrite, got len=%d frozen=%v err=%v", len(gotW2After), frozenAfter, err)
	}

	// Sync QFQ tue_high on Wednesday morning without changing membership.
	synced, err := d.SyncTuesdayWindow2QFQHigh(ctx, id, map[string]float64{"600519": 1515.0}, "2026-04-08")
	if err != nil || len(synced) != 2 || synced[0]["tue_high"] != 1515.0 {
		t.Fatalf("SyncTuesdayWindow2QFQHigh failed: %+v err=%v", synced, err)
	}

	// Atomic transfer of 600519 to Window 3 on Wednesday intraday (300750 stays in Window 2).
	remW2, nextW3, w3Frozen, err := d.ApplyTuesdayWindow3Transfer(
		ctx,
		id,
		map[string]map[string]any{
			"300750": {"wed_price": 208.0, "wed_high": 209.5},
		},
		[]map[string]any{
			{
				"code":              "600519",
				"name":              "贵州茅台",
				"board":             "沪主板",
				"tue_high":          1515.0,
				"wed_high":          1518.0,
				"wed_price":         1517.0,
				"high_breakout_pct": 0.2,
				"trigger_time":      "09:42",
			},
			// Duplicate code in same batch must be deduplicated.
			{
				"code":     "600519",
				"name":     "贵州茅台",
				"wed_high": 1519.0,
			},
		},
		nil,
		false,
		"09:42",
		"09:42:03",
	)
	if err != nil || w3Frozen {
		t.Fatalf("ApplyTuesdayWindow3Transfer failed: frozen=%v err=%v", w3Frozen, err)
	}
	if len(remW2) != 1 || remW2[0]["code"] != "300750" {
		t.Fatalf("expected only 300750 remaining in Window 2, got %+v", remW2)
	}
	if len(nextW3) != 1 || nextW3[0]["code"] != "600519" {
		t.Fatalf("expected deduplicated 600519 in Window 3, got %+v", nextW3)
	}

	// Attempting to write 600519 back into Window 2 or re-triggering 600519 must never restore it to Window 2 or duplicate Window 3.
	remW2Again, nextW3Again, _, err := d.ApplyTuesdayWindow3Transfer(
		ctx,
		id,
		nil,
		[]map[string]any{{"code": "600519", "name": "贵州茅台"}},
		map[string]map[string]any{"600519": {"wed_high": 1525.0, "trigger_time": "10:30"}},
		true, // Wednesday 15:00 close -> freeze Window 3
		"15:00",
		"15:00:02",
	)
	if err != nil || len(remW2Again) != 1 || len(nextW3Again) != 1 {
		t.Fatalf("unexpected second transfer state: remW2=%+v nextW3=%+v err=%v", remW2Again, nextW3Again, err)
	}
	if nextW3Again[0]["trigger_time"] != "09:42" || nextW3Again[0]["wed_high"] != 1525.0 {
		t.Fatalf("expected original trigger_time preserved and live wed_high updated, got %+v", nextW3Again[0])
	}

	// After Wednesday close (window3_frozen=1), even if 300750 were passed as triggered, no further transfer occurs!
	remPostClose, w3PostClose, isW3Frozen, err := d.ApplyTuesdayWindow3Transfer(
		ctx,
		id,
		nil,
		[]map[string]any{{"code": "300750", "name": "宁德时代", "wed_high": 220.0}},
		nil,
		true,
		"15:10",
		"15:10:00",
	)
	if err != nil || !isW3Frozen || len(remPostClose) != 1 || len(w3PostClose) != 1 {
		t.Fatalf("expected post-close freeze to block transfer, got rem=%+v w3=%+v frozen=%v err=%v", remPostClose, w3PostClose, isW3Frozen, err)
	}

	w3CSV, err := FormatTuesdayCSV(w3PostClose, "window3")
	if err != nil || !bytes.HasPrefix(w3CSV, []byte(utf8BOM)) || !strings.Contains(string(w3CSV), "high_breakout_pct") {
		t.Fatalf("unexpected window3 CSV: err=%v %q", err, string(w3CSV))
	}
}

