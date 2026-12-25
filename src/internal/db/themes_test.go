package db

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestThemesCRUDAndMarketValidation(t *testing.T) {
	ctx := context.Background()
	d := openMemoryDB(t)

	// Reject legacy CN/US market identifiers.
	for _, bad := range []string{"CN", "US", "cn", ""} {
		if _, err := d.CreateTheme(ctx, "AI算力", bad, ""); !errors.Is(err, ErrInvalidMarket) {
			t.Fatalf("CreateTheme(%q): expected ErrInvalidMarket, got %v", bad, err)
		}
		if bad != "" {
			if _, err := d.ListThemes(ctx, bad, false); !errors.Is(err, ErrInvalidMarket) {
				t.Fatalf("ListThemes(%q): expected ErrInvalidMarket, got %v", bad, err)
			}
		}
	}

	// Missing theme -> (nil, nil) for GetTheme, ErrThemeNotFound for UpdateTheme.
	missing, err := d.GetTheme(ctx, 9999)
	if err != nil || missing != nil {
		t.Fatalf("GetTheme missing: got (%v, %v)", missing, err)
	}
	if _, err := d.UpdateTheme(ctx, 9999, ThemeUpdateInput{Name: OptionalValue("x")}); !errors.Is(err, ErrThemeNotFound) {
		t.Fatalf("UpdateTheme missing: expected ErrThemeNotFound, got %v", err)
	}

	th1, err := d.CreateTheme(ctx, "AI算力", "ashare", "光模块与液冷")
	if err != nil {
		t.Fatalf("CreateTheme: %v", err)
	}
	if th1.Market != "ashare" || th1.StockCount != 0 || th1.IsArchived {
		t.Fatalf("unexpected created theme: %+v", th1)
	}

	// Duplicate name in same market -> ErrThemeExists; same name in another market is allowed.
	if _, err := d.CreateTheme(ctx, "AI算力", "ashare", "dup"); !errors.Is(err, ErrThemeExists) {
		t.Fatalf("expected ErrThemeExists, got %v", err)
	}
	usTheme, err := d.CreateTheme(ctx, "AI算力", "us", "NVDA chain")
	if err != nil {
		t.Fatalf("CreateTheme us: %v", err)
	}
	if usTheme.Market != "us" {
		t.Fatalf("unexpected us theme market: %q", usTheme.Market)
	}

	// Archive via Optional[bool].
	th1Updated, err := d.UpdateTheme(ctx, th1.ID, ThemeUpdateInput{
		Description: OptionalValue("更新后描述"),
		IsArchived:  OptionalValue(true),
	})
	if err != nil {
		t.Fatalf("UpdateTheme: %v", err)
	}
	if !th1Updated.IsArchived || th1Updated.Description != "更新后描述" || th1Updated.Name != "AI算力" {
		t.Fatalf("unexpected updated theme: %+v", th1Updated)
	}

	activeCN, err := d.ListThemes(ctx, "ashare", false)
	if err != nil || len(activeCN) != 0 {
		t.Fatalf("expected 0 active ashare themes, got %v err=%v", activeCN, err)
	}
	allCN, err := d.ListThemes(ctx, "ashare", true)
	if err != nil || len(allCN) != 1 {
		t.Fatalf("expected 1 total ashare theme, got %v err=%v", allCN, err)
	}

	deleted, err := d.DeleteTheme(ctx, th1.ID)
	if err != nil || !deleted {
		t.Fatalf("DeleteTheme: deleted=%v err=%v", deleted, err)
	}
	deletedAgain, err := d.DeleteTheme(ctx, th1.ID)
	if err != nil || deletedAgain {
		t.Fatalf("DeleteTheme twice: deleted=%v err=%v", deletedAgain, err)
	}
}

func TestThemeStocksOptionalPatchOtherThemesAndBatch(t *testing.T) {
	ctx := context.Background()
	d := openMemoryDB(t)

	// Seed a screening run so appearance_30d is non-zero in ListThemeStocks.
	if _, err := d.CreateRun(ctx, RunCreateInput{
		Market:    "ashare",
		Strategy:  "stage2",
		Status:    "completed",
		CreatedAt: "2026-04-20T16:00:00+08:00",
		Results: []map[string]any{
			{"code": "600519.SH", "name": "贵州茅台", "trade_date": "2026-04-20", "close": 1650.0},
		},
	}); err != nil {
		t.Fatal(err)
	}

	t1, err := d.CreateTheme(ctx, "消费龙头", "ashare", "")
	if err != nil {
		t.Fatal(err)
	}
	t2, err := d.CreateTheme(ctx, "高股息", "ashare", "")
	if err != nil {
		t.Fatal(err)
	}
	tArchived, err := d.CreateTheme(ctx, "归档题材", "ashare", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.UpdateTheme(ctx, tArchived.ID, ThemeUpdateInput{IsArchived: OptionalValue(true)}); err != nil {
		t.Fatal(err)
	}

	// Reject invalid tag enum.
	if _, err := d.AddStockToTheme(ctx, t1.ID, ThemeStockCreateInput{
		Symbol:    "600519.SH",
		Name:      "贵州茅台",
		Market:    "ashare",
		Relevance: strPtr("胡乱标签"),
	}); !errors.Is(err, ErrInvalidTag) {
		t.Fatalf("expected ErrInvalidTag, got %v", err)
	}

	item, err := d.AddStockToTheme(ctx, t1.ID, ThemeStockCreateInput{
		Symbol:      "600519.SH",
		Name:        "贵州茅台",
		Market:      "ashare",
		SubTheme:    "白酒",
		Relevance:   strPtr("核心正宗"),
		Character:   strPtr("趋势中军"),
		Recognition: strPtr("老龙头"),
		CoreLogic:   "护城河极深",
	})
	if err != nil {
		t.Fatalf("AddStockToTheme: %v", err)
	}
	if item.EastmoneyURL == nil || *item.EastmoneyURL != "https://quote.eastmoney.com/sh600519.html" {
		t.Fatalf("unexpected eastmoney_url: %v", item.EastmoneyURL)
	}

	// Duplicate add -> ErrThemeStockExists.
	if _, err := d.AddStockToTheme(ctx, t1.ID, ThemeStockCreateInput{
		Symbol: "600519.SH",
		Name:   "贵州茅台",
		Market: "ashare",
	}); !errors.Is(err, ErrThemeStockExists) {
		t.Fatalf("expected ErrThemeStockExists, got %v", err)
	}

	// Link same stock to t2 (active) and tArchived (archived -> excluded from other_themes).
	if _, err := d.AddStockToTheme(ctx, t2.ID, ThemeStockCreateInput{
		Symbol: "600519.SH",
		Name:   "贵州茅台",
		Market: "ashare",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.AddStockToTheme(ctx, tArchived.ID, ThemeStockCreateInput{
		Symbol: "600519.SH",
		Name:   "贵州茅台",
		Market: "ashare",
	}); err != nil {
		t.Fatal(err)
	}

	// Test JSON-decoded three-state PATCH:
	// - relevance omitted -> stays "核心正宗"
	// - character explicit null -> cleared to nil (SQL NULL)
	// - recognition set to "核心前排" -> updated
	// - core_logic omitted -> stays "护城河极深"
	var patch ThemeStockUpdateInput
	if err := json.Unmarshal([]byte(`{"character":null,"recognition":"核心前排"}`), &patch); err != nil {
		t.Fatalf("unmarshal patch: %v", err)
	}
	updated, err := d.UpdateStockTheme(ctx, t1.ID, item.ID, patch)
	if err != nil {
		t.Fatalf("UpdateStockTheme: %v", err)
	}
	if updated.Relevance == nil || *updated.Relevance != "核心正宗" {
		t.Fatalf("expected omitted relevance preserved, got %v", updated.Relevance)
	}
	if updated.Character != nil {
		t.Fatalf("expected explicit null character cleared, got %v", *updated.Character)
	}
	if updated.Recognition == nil || *updated.Recognition != "核心前排" {
		t.Fatalf("expected recognition updated, got %v", updated.Recognition)
	}
	if updated.CoreLogic != "护城河极深" || updated.SubTheme != "白酒" {
		t.Fatalf("expected omitted text fields preserved, got sub=%q logic=%q", updated.SubTheme, updated.CoreLogic)
	}

	// Verify ListThemeStocks populates other_themes (excluding archived) and appearance_30d.
	provider := func(_ context.Context, _ string, _ int) ([]string, error) {
		return []string{"2026-04-20"}, nil
	}
	list, err := d.ListThemeStocks(ctx, t1.ID, "茅台", "核心正宗", "", "核心前排", provider)
	if err != nil {
		t.Fatalf("ListThemeStocks: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 stock, got %d", len(list))
	}
	if len(list[0].OtherThemes) != 1 || list[0].OtherThemes[0].ID != t2.ID {
		t.Fatalf("expected only active other_theme %d, got %+v", t2.ID, list[0].OtherThemes)
	}
	if list[0].Appearance30d == nil || list[0].Appearance30d.Days30d != 1 || list[0].Appearance30d.CalendarSource != CalendarSourceIndex {
		t.Fatalf("unexpected appearance_30d on theme stock: %+v", list[0].Appearance30d)
	}

	// BatchAddStocksToTheme skips existing and intra-batch duplicates.
	batchRes, err := d.BatchAddStocksToTheme(ctx, t1.ID, []ThemeStockCreateInput{
		{Symbol: "600519.SH", Name: "贵州茅台", Market: "ashare"},
		{Symbol: "000858.SZ", Name: "五粮液", Market: "ashare", SubTheme: "白酒"},
		{Symbol: "000858.SZ", Name: "五粮液重复", Market: "ashare"},
		{Symbol: "300750.SZ", Name: "宁德时代", Market: "ashare"},
	})
	if err != nil {
		t.Fatalf("BatchAddStocksToTheme: %v", err)
	}
	if batchRes.AddedCount != 2 || batchRes.SkippedCount != 2 {
		t.Fatalf("expected added=2 skipped=2, got %+v", batchRes)
	}

	// DeleteStockTheme removes link; 600519 stays in stocks because t2 still references it,
	// whereas 300750 is pruned from stocks once its sole link is deleted.
	if ok, err := d.DeleteStockTheme(ctx, t1.ID, item.ID); err != nil || !ok {
		t.Fatalf("DeleteStockTheme 600519: ok=%v err=%v", ok, err)
	}
	var cnt int
	if err := d.Read.QueryRowContext(ctx, "SELECT COUNT(*) FROM stocks WHERE symbol = '600519.SH'").Scan(&cnt); err != nil || cnt != 1 {
		t.Fatalf("expected 600519.SH retained in stocks, cnt=%d err=%v", cnt, err)
	}

	var catlLinkID int64
	for _, it := range batchRes.AddedItems {
		if it.Symbol == "300750.SZ" {
			catlLinkID = it.ID
		}
	}
	if ok, err := d.DeleteStockTheme(ctx, t1.ID, catlLinkID); err != nil || !ok {
		t.Fatalf("DeleteStockTheme 300750: ok=%v err=%v", ok, err)
	}
	if err := d.Read.QueryRowContext(ctx, "SELECT COUNT(*) FROM stocks WHERE symbol = '300750.SZ'").Scan(&cnt); err != nil || cnt != 0 {
		t.Fatalf("expected orphan 300750.SZ pruned from stocks, cnt=%d err=%v", cnt, err)
	}
}

func TestImportThemesDryRunSkipUpdateAndAtomicity(t *testing.T) {
	ctx := context.Background()
	d := openMemoryDB(t)

	// Pre-create one theme with one stock to test merge + skip/update.
	existing, err := d.CreateTheme(ctx, "算力光模块", "ashare", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.AddStockToTheme(ctx, existing.ID, ThemeStockCreateInput{
		Symbol:    "300308.SZ",
		Name:      "中际旭创",
		Market:    "ashare",
		SubTheme:  "800G",
		Relevance: strPtr("核心正宗"),
		CoreLogic: "老逻辑",
	}); err != nil {
		t.Fatal(err)
	}

	payload := []ThemeImportInput{
		{
			Name:        "算力光模块",
			Description: "补充描述",
			Stocks: []ThemeImportStockInput{
				{Symbol: "300308.SZ", Name: "中际旭创", SubTheme: "1.6T", Recognition: strPtr("核心前排"), CoreLogic: "新逻辑"},
				{Symbol: "300502.SZ", Name: "新易盛", SubTheme: "800G", Relevance: strPtr("核心正宗")},
			},
			Errors: []ThemeImportStockError{{Symbol: "BAD", Reason: "invalid symbol"}},
		},
		{
			Name:        "人形机器人",
			Description: "执行器与传感器",
			Stocks: []ThemeImportStockInput{
				{Symbol: "002050.SZ", Name: "三花智控", Relevance: strPtr("产业链受益")},
			},
		},
	}

	// 1) Dry-run MUST perform zero writes.
	dry, err := d.ImportThemes(ctx, "ashare", "skip", true, payload)
	if err != nil {
		t.Fatalf("ImportThemes dry-run: %v", err)
	}
	if !dry.DryRun || dry.CreatedThemes != 1 || dry.MergedThemes != 1 || dry.AddedStocks != 2 || dry.SkippedStocks != 1 || dry.UpdatedStocks != 0 || dry.ErrorCount != 1 {
		t.Fatalf("unexpected dry-run report: %+v", dry)
	}
	themesAfterDry, _ := d.ListThemes(ctx, "ashare", true)
	if len(themesAfterDry) != 1 || themesAfterDry[0].StockCount != 1 || themesAfterDry[0].Description != "" {
		t.Fatalf("dry-run mutated database: %+v", themesAfterDry)
	}

	// 2) Real run with atomic rollback on invalid tag in second theme!
	badPayload := []ThemeImportInput{
		{
			Name:   "不应被提交",
			Stocks: []ThemeImportStockInput{{Symbol: "600519.SH", Name: "贵州茅台"}},
		},
		{
			Name:   "出错题材",
			Stocks: []ThemeImportStockInput{{Symbol: "000001.SZ", Name: "平安银行", Character: strPtr("非法股性")}},
		},
	}
	if _, err := d.ImportThemes(ctx, "ashare", "skip", false, badPayload); !errors.Is(err, ErrInvalidTag) {
		t.Fatalf("expected ErrInvalidTag on bad import, got %v", err)
	}
	themesAfterRollback, _ := d.ListThemes(ctx, "ashare", true)
	if len(themesAfterRollback) != 1 {
		t.Fatalf("failed import was not atomic, got %d themes", len(themesAfterRollback))
	}

	// 3) Real run with on_duplicate="skip".
	skipRep, err := d.ImportThemes(ctx, "ashare", "skip", false, payload)
	if err != nil {
		t.Fatalf("ImportThemes skip: %v", err)
	}
	if skipRep.CreatedThemes != 1 || skipRep.MergedThemes != 1 || skipRep.AddedStocks != 2 || skipRep.SkippedStocks != 1 || skipRep.LastThemeID == nil {
		t.Fatalf("unexpected skip report: %+v", skipRep)
	}
	stocksAfterSkip, _ := d.ListThemeStocks(ctx, existing.ID, "300308", "", "", "", nil)
	if len(stocksAfterSkip) != 1 || stocksAfterSkip[0].CoreLogic != "老逻辑" || stocksAfterSkip[0].SubTheme != "800G" {
		t.Fatalf("skip mode overwrote existing stock: %+v", stocksAfterSkip)
	}

	// 4) Real run with on_duplicate="update" updates non-empty fields while keeping untouched relevance.
	updRep, err := d.ImportThemes(ctx, "ashare", "update", false, payload[:1])
	if err != nil {
		t.Fatalf("ImportThemes update: %v", err)
	}
	if updRep.MergedThemes != 1 || updRep.UpdatedStocks != 2 || updRep.AddedStocks != 0 {
		t.Fatalf("unexpected update report: %+v", updRep)
	}
	stocksAfterUpd, _ := d.ListThemeStocks(ctx, existing.ID, "300308", "", "", "", nil)
	if len(stocksAfterUpd) != 1 {
		t.Fatalf("expected 1 stock, got %d", len(stocksAfterUpd))
	}
	got := stocksAfterUpd[0]
	if got.SubTheme != "1.6T" || got.CoreLogic != "新逻辑" || got.Recognition == nil || *got.Recognition != "核心前排" || got.Relevance == nil || *got.Relevance != "核心正宗" {
		t.Fatalf("unexpected updated stock fields: %+v", got)
	}
}

func TestEastmoneyURL(t *testing.T) {
	cases := map[string]string{
		"600519.SH": "https://quote.eastmoney.com/sh600519.html",
		"002415.SZ": "https://quote.eastmoney.com/sz002415.html",
		"SH688981":  "https://quote.eastmoney.com/sh688981.html",
		"300750":    "https://quote.eastmoney.com/sz300750.html",
		"600000":    "https://quote.eastmoney.com/sh600000.html",
		"NVDA":      "",
		"BRK.B":     "",
		"12345":     "",
	}
	for sym, want := range cases {
		if got := EastmoneyURL(sym); got != want {
			t.Errorf("EastmoneyURL(%q)=%q, want %q", sym, got, want)
		}
	}
}
