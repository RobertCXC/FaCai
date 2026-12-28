package db

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestEnrichThemesAndCSVExport(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "themes_lookup.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()

	// Create active and archived themes for ashare and us.
	th1, err := d.CreateTheme(ctx, "人形机器人", "ashare", "")
	if err != nil {
		t.Fatalf("CreateTheme th1: %v", err)
	}
	th2, err := d.CreateTheme(ctx, "低空经济", "ashare", "")
	if err != nil {
		t.Fatalf("CreateTheme th2: %v", err)
	}
	if _, err := d.AddStockToTheme(ctx, th1.ID, ThemeStockCreateInput{Symbol: "600519.SH", Name: "贵州茅台", Market: "ashare"}); err != nil {
		t.Fatalf("AddStockToTheme 600519: %v", err)
	}
	if _, err := d.AddStockToTheme(ctx, th2.ID, ThemeStockCreateInput{Symbol: "600519.SH", Name: "贵州茅台", Market: "ashare"}); err != nil {
		t.Fatalf("AddStockToTheme 600519 th2: %v", err)
	}
	archived := true
	if _, err := d.UpdateTheme(ctx, th2.ID, ThemeUpdateInput{IsArchived: Optional[bool]{Set: true, Valid: true, Value: archived}}); err != nil {
		t.Fatalf("archive th2: %v", err)
	}

	usTheme, err := d.CreateTheme(ctx, "AI算力主线", "us", "")
	if err != nil {
		t.Fatalf("CreateTheme usTheme: %v", err)
	}
	if _, err := d.AddStockToTheme(ctx, usTheme.ID, ThemeStockCreateInput{Symbol: "BRK-B.US", Name: "Berkshire", Market: "us"}); err != nil {
		t.Fatalf("AddStockToTheme BRK-B.US: %v", err)
	}

	// Test RunDetail enrichment & CSV pipe-joining.
	batchID, _, err := d.CreateBatch(ctx, BatchCreateInput{
		Market:     "ashare",
		Strategies: []string{"stage2"},
		Status:     "completed",
		Runs: []RunCreateInput{
			{
				Market:   "ashare",
				Strategy: "stage2",
				Status:   "completed",
				Results: []map[string]any{
					{
						"code":        "600519",
						"name":        "贵州茅台",
						"industry":    "白酒",
						"core_themes": []string{"高端消费", "核心资产"},
					},
					{
						"code": "000001",
						"name": "平安银行",
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateBatch ashare: %v", err)
	}
	bd, err := d.GetBatchDetail(ctx, batchID)
	if err != nil {
		t.Fatalf("GetBatchDetail: %v", err)
	}
	if err := d.EnrichBatchDetailThemes(ctx, bd); err != nil {
		t.Fatalf("EnrichBatchDetailThemes: %v", err)
	}

	if got := bd.ResonanceResults[0]["user_themes"]; !reflect.DeepEqual(got, []string{"人形机器人"}) {
		t.Fatalf("resonance 600519 user_themes=%#v, want [人形机器人] (archived excluded)", got)
	}
	if got := bd.ResonanceResults[1]["user_themes"]; !reflect.DeepEqual(got, []string{}) {
		t.Fatalf("resonance 000001 user_themes=%#v, want non-nil empty []string", got)
	}
	if got := bd.RunDetails[0].Results[0]["user_themes"]; !reflect.DeepEqual(got, []string{"人形机器人"}) {
		t.Fatalf("child run 600519 user_themes=%#v, want [人形机器人]", got)
	}

	csvBytes, err := FormatRunCSV(&bd.RunDetails[0])
	if err != nil {
		t.Fatalf("FormatRunCSV: %v", err)
	}
	csvText := string(csvBytes)
	if !strings.Contains(csvText, "高端消费 | 核心资产") {
		t.Fatalf("expected pipe-joined core_themes in CSV, got:\n%s", csvText)
	}
	if !strings.Contains(csvText, "人形机器人") {
		t.Fatalf("expected user_themes in CSV, got:\n%s", csvText)
	}

	// Test US ticker normalization (BRK.B matches BRK-B.US).
	usMap, err := d.LookupActiveThemesBySymbols(ctx, "us", []string{"BRK.B"})
	if err != nil {
		t.Fatalf("LookupActiveThemesBySymbols us: %v", err)
	}
	if !reflect.DeepEqual(usMap["BRK.B"], []string{"AI算力主线"}) {
		t.Fatalf("usMap[BRK.B]=%#v, want [AI算力主线]", usMap["BRK.B"])
	}

	// Test TuesdayRunDetail enrichment & FormatTuesdayCSV pipe-joining.
	tueDetail := &TuesdayRunDetail{
		CandidatePool: []map[string]any{
			{
				"code":        "600519",
				"name":        "贵州茅台",
				"board":       "沪主板",
				"industry":    "白酒",
				"core_themes": []string{"高端消费", "核心资产"},
			},
			{
				"code":  "000001",
				"name":  "平安银行",
				"board": "深主板",
			},
		},
		MatchedPool: []map[string]any{
			{
				"code":        "600519",
				"name":        "贵州茅台",
				"board":       "沪主板",
				"industry":    "白酒",
				"core_themes": []string{"高端消费", "核心资产"},
			},
		},
	}
	if err := d.EnrichTuesdayDetailThemes(ctx, tueDetail); err != nil {
		t.Fatalf("EnrichTuesdayDetailThemes: %v", err)
	}
	if got := tueDetail.CandidatePool[0]["user_themes"]; !reflect.DeepEqual(got, []string{"人形机器人"}) {
		t.Fatalf("tue candidate 600519 user_themes=%#v, want [人形机器人]", got)
	}
	if got := tueDetail.CandidatePool[1]["user_themes"]; !reflect.DeepEqual(got, []string{}) {
		t.Fatalf("tue candidate 000001 user_themes=%#v, want non-nil empty []string", got)
	}
	if got := tueDetail.MatchedPool[0]["user_themes"]; !reflect.DeepEqual(got, []string{"人形机器人"}) {
		t.Fatalf("tue matched 600519 user_themes=%#v, want [人形机器人]", got)
	}
	tueCSV, err := FormatTuesdayCSV(tueDetail.MatchedPool, "matched")
	if err != nil {
		t.Fatalf("FormatTuesdayCSV: %v", err)
	}
	tueCSVText := string(tueCSV)
	if !strings.Contains(tueCSVText, "industry,core_themes,user_themes") || !strings.Contains(tueCSVText, "白酒,高端消费 | 核心资产,人形机器人") {
		t.Fatalf("expected theme columns in Tuesday CSV, got:\n%s", tueCSVText)
	}
}
