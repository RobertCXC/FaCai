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
			"code":                       "600519",
			"name":                       "贵州茅台",
			"board":                      "沪主板",
			"as_of_time":                 "10:15",
			"tue_price":                  1512.0,
			"tue_change_pct":             1.2,
			"tue_cum_amount":             1.5e9,
			"mon_same_time_amount":       1.0e9,
			"tue_vs_mon_same_time_ratio": 1.5,
			"diff_amount":                5e8,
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
	if err != nil || !bytes.HasPrefix(csvBytes, []byte(utf8BOM)) || !strings.Contains(string(csvBytes), "tue_vs_mon_same_time_ratio") {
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
