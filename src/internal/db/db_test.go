package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestOpenPragmasAndJSON1(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() { _ = d.Close() }()

	ver, err := d.Version(ctx)
	if err != nil || ver == "" {
		t.Fatalf("Version failed: v=%q err=%v", ver, err)
	}

	var fk, bt int
	var jm string
	if err := d.Write.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("write foreign_keys=%d err=%v", fk, err)
	}
	if err := d.Read.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("read foreign_keys=%d err=%v", fk, err)
	}
	if err := d.Read.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&bt); err != nil || bt != 5000 {
		t.Fatalf("busy_timeout=%d err=%v", bt, err)
	}
	if err := d.Read.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&jm); err != nil || jm != "wal" {
		t.Fatalf("journal_mode=%q err=%v", jm, err)
	}

	var td string
	if err := d.Read.QueryRowContext(ctx, `SELECT json_extract('{"trade_date":"2026-12-24"}', '$.trade_date')`).Scan(&td); err != nil || td != "2026-12-24" {
		t.Fatalf("json_extract=%q err=%v", td, err)
	}
}

func TestSchemaTablesIndexesAndVersion(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "schema.db")
	d, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() { _ = d.Close() }()

	sv, err := d.SchemaVersion(ctx)
	if err != nil || sv != CurrentSchemaVersion {
		t.Fatalf("SchemaVersion=%d err=%v (want %d)", sv, err, CurrentSchemaVersion)
	}

	// Verify all 10 tables exist.
	wantTables := []string{
		"ashare_daily_cache",
		"run_batches",
		"run_results",
		"runs",
		"stock_concepts_cache",
		"stock_themes",
		"stocks",
		"themes",
		"tuesday_runs",
		"wednesday_runs",
	}
	rows, err := d.Read.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatalf("query tables: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var gotTables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table: %v", err)
		}
		gotTables = append(gotTables, name)
	}
	if !reflect.DeepEqual(gotTables, wantTables) {
		t.Fatalf("tables=%v want=%v", gotTables, wantTables)
	}

	// Verify all 12 explicit indexes exist.
	wantIndexes := []string{
		"idx_run_results_run_rank",
		"idx_run_results_run_trade_date",
		"idx_run_results_symbol",
		"idx_run_results_symbol_run",
		"idx_runs_batch_id",
		"idx_runs_market_created",
		"idx_runs_market_status_created",
		"idx_stock_themes_symbol",
		"idx_stock_themes_theme",
		"idx_themes_market_archived",
		"idx_tuesday_runs_week",
		"idx_wednesday_runs_week",
	}
	idxRows, err := d.Read.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='index' AND name LIKE 'idx_%' ORDER BY name`)
	if err != nil {
		t.Fatalf("query indexes: %v", err)
	}
	defer func() { _ = idxRows.Close() }()
	var gotIndexes []string
	for idxRows.Next() {
		var name string
		if err := idxRows.Scan(&name); err != nil {
			t.Fatalf("scan index: %v", err)
		}
		gotIndexes = append(gotIndexes, name)
	}
	sort.Strings(gotIndexes)
	if !reflect.DeepEqual(gotIndexes, wantIndexes) {
		t.Fatalf("indexes=%v want=%v", gotIndexes, wantIndexes)
	}

	// Reopening the same DB is idempotent.
	if err := d.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	d2, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	defer func() { _ = d2.Close() }()
	if sv2, err := d2.SchemaVersion(ctx); err != nil || sv2 != CurrentSchemaVersion {
		t.Fatalf("reopen SchemaVersion=%d err=%v", sv2, err)
	}
}

func TestMemoryOpenSharesConnection(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:) failed: %v", err)
	}
	defer func() { _ = d.Close() }()

	if d.Read != d.Write {
		t.Fatalf("expected :memory: to share Read and Write pool")
	}
	if sv, err := d.SchemaVersion(ctx); err != nil || sv != CurrentSchemaVersion {
		t.Fatalf("SchemaVersion=%d err=%v", sv, err)
	}
	var fk int
	if err := d.Read.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys=%d err=%v", fk, err)
	}
}

func TestSchemaCheckConstraints(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() { _ = d.Close() }()

	// Reject 'CN' and 'US' across all tables with market CHECK constraint.
	badMarketSQLs := []string{
		`INSERT INTO run_batches (market, strategies_json, created_at) VALUES ('CN', '["stage2"]', '2026-12-25T10:00:00+08:00')`,
		`INSERT INTO run_batches (market, strategies_json, created_at) VALUES ('US', '["stage2"]', '2026-12-25T10:00:00+08:00')`,
		`INSERT INTO runs (market, strategy, created_at) VALUES ('CN', 'stage2', '2026-12-25T10:00:00+08:00')`,
		`INSERT INTO runs (market, strategy, created_at) VALUES ('US', 'stage2', '2026-12-25T10:00:00+08:00')`,
		`INSERT INTO stocks (symbol, name, market, created_at) VALUES ('600519.SH', '贵州茅台', 'CN', '2026-12-25T10:00:00+08:00')`,
		`INSERT INTO stocks (symbol, name, market, created_at) VALUES ('AAPL.US', 'Apple', 'US', '2026-12-25T10:00:00+08:00')`,
		`INSERT INTO themes (name, market, created_at, updated_at) VALUES ('AI', 'CN', '2026-12-25T10:00:00+08:00', '2026-12-25T10:00:00+08:00')`,
		`INSERT INTO themes (name, market, created_at, updated_at) VALUES ('AI', 'US', '2026-12-25T10:00:00+08:00', '2026-12-25T10:00:00+08:00')`,
	}
	for _, q := range badMarketSQLs {
		if _, err := d.Write.ExecContext(ctx, q); err == nil {
			t.Fatalf("expected CHECK failure for query: %s", q)
		}
	}

	// Accept 'ashare' and 'us'.
	if _, err := d.Write.ExecContext(ctx, `INSERT INTO stocks (symbol, name, market, created_at) VALUES ('600519.SH', '贵州茅台', 'ashare', '2026-12-25T10:00:00+08:00')`); err != nil {
		t.Fatalf("expected ashare stock insert to succeed: %v", err)
	}
	if _, err := d.Write.ExecContext(ctx, `INSERT INTO stocks (symbol, name, market, created_at) VALUES ('AAPL.US', 'Apple', 'us', '2026-12-25T10:00:00+08:00')`); err != nil {
		t.Fatalf("expected us stock insert to succeed: %v", err)
	}
	res, err := d.Write.ExecContext(ctx, `INSERT INTO themes (name, market, created_at, updated_at) VALUES ('算力', 'ashare', '2026-12-25T10:00:00+08:00', '2026-12-25T10:00:00+08:00')`)
	if err != nil {
		t.Fatalf("expected ashare theme insert to succeed: %v", err)
	}
	themeID, _ := res.LastInsertId()

	// Invalid is_archived rejected.
	if _, err := d.Write.ExecContext(ctx, `INSERT INTO themes (name, market, is_archived, created_at, updated_at) VALUES ('无效', 'ashare', 2, '2026-12-25T10:00:00+08:00', '2026-12-25T10:00:00+08:00')`); err == nil {
		t.Fatalf("expected CHECK failure for is_archived=2")
	}

	// Invalid relevance/character/recognition rejected.
	badEnums := []struct {
		name string
		rel  any
		chr  any
		rec  any
	}{
		{"bad relevance", "未知", nil, nil},
		{"bad character", nil, "未知", nil},
		{"bad recognition", nil, nil, "未知"},
	}
	for _, tc := range badEnums {
		_, err := d.Write.ExecContext(ctx,
			`INSERT INTO stock_themes (symbol, theme_id, relevance, character, recognition, updated_at) VALUES ('600519.SH', ?, ?, ?, ?, '2026-12-25T10:00:00+08:00')`,
			themeID, tc.rel, tc.chr, tc.rec,
		)
		if err == nil {
			t.Fatalf("expected CHECK failure for %s", tc.name)
		}
	}

	// Valid NULL enums accepted.
	if _, err := d.Write.ExecContext(ctx,
		`INSERT INTO stock_themes (symbol, theme_id, relevance, character, recognition, updated_at) VALUES ('600519.SH', ?, NULL, NULL, NULL, '2026-12-25T10:00:00+08:00')`,
		themeID,
	); err != nil {
		t.Fatalf("expected NULL stock_themes enums to succeed: %v", err)
	}

	// Valid enum values accepted.
	if _, err := d.Write.ExecContext(ctx,
		`INSERT INTO stock_themes (symbol, theme_id, relevance, character, recognition, updated_at) VALUES ('AAPL.US', ?, '核心正宗', '趋势中军', '老龙头', '2026-12-25T10:00:00+08:00')`,
		themeID,
	); err != nil {
		t.Fatalf("expected valid stock_themes enums to succeed: %v", err)
	}
}

func TestOptionalJSONThreeState(t *testing.T) {
	type patchDTO struct {
		Relevance   Optional[string] `json:"relevance"`
		Character   Optional[string] `json:"character"`
		Recognition Optional[string] `json:"recognition"`
	}

	var dto patchDTO
	if err := json.Unmarshal([]byte(`{"relevance": null, "character": "趋势中军"}`), &dto); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if !dto.Relevance.Set || dto.Relevance.Valid {
		t.Fatalf("relevance expected Set=true Valid=false, got %+v", dto.Relevance)
	}
	if !dto.Character.Set || !dto.Character.Valid || dto.Character.Value != "趋势中军" {
		t.Fatalf("character expected Set=true Valid=true Value=趋势中军, got %+v", dto.Character)
	}
	if dto.Recognition.Set || dto.Recognition.Valid {
		t.Fatalf("recognition expected Set=false Valid=false, got %+v", dto.Recognition)
	}

	// Verify constructors and MarshalJSON.
	bVal, err := json.Marshal(OptionalValue("核心正宗"))
	if err != nil || string(bVal) != `"核心正宗"` {
		t.Fatalf("MarshalJSON value=%q err=%v", bVal, err)
	}
	bNull, err := json.Marshal(OptionalNull[string]())
	if err != nil || string(bNull) != "null" {
		t.Fatalf("MarshalJSON null=%q err=%v", bNull, err)
	}
	bUnset, err := json.Marshal(UnsetOptional[string]())
	if err != nil || string(bUnset) != "null" {
		t.Fatalf("MarshalJSON unset=%q err=%v", bUnset, err)
	}
}

func TestSchemaUpgradeV3ToV4(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "v3.db")

	// Manually build a v3 database by applying migrations 1..3.
	rawDB, err := sql.Open("sqlite", buildDSN(dbPath))
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	for _, m := range schemaMigrations {
		if m.version > 3 {
			continue
		}
		if _, err := rawDB.ExecContext(ctx, m.sql); err != nil {
			_ = rawDB.Close()
			t.Fatalf("apply v%d: %v", m.version, err)
		}
		if _, err := rawDB.ExecContext(ctx, "PRAGMA user_version = "+string(rune('0'+m.version))); err != nil {
			_ = rawDB.Close()
			t.Fatalf("set user_version v%d: %v", m.version, err)
		}
	}
	if _, err := rawDB.ExecContext(ctx, `INSERT INTO runs (market, strategy, status, created_at) VALUES ('ashare', 'stage2', 'completed', '2026-05-15T16:00:00+08:00')`); err != nil {
		_ = rawDB.Close()
		t.Fatalf("insert v3 run: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, `INSERT INTO run_results (run_id, rank, symbol, row_json) VALUES (1, 1, '600519.SH', '{"code":"600519.SH","trade_date":"2026-05-15"}')`); err != nil {
		_ = rawDB.Close()
		t.Fatalf("insert v3 run_result: %v", err)
	}
	_ = rawDB.Close()

	// Reopen via db.Open -> should migrate v3 -> v5 seamlessly and backfill trade_date.
	d, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open v3->v5 failed: %v", err)
	}
	defer func() { _ = d.Close() }()

	if sv, err := d.SchemaVersion(ctx); err != nil || sv != CurrentSchemaVersion {
		t.Fatalf("SchemaVersion=%d err=%v (want %d)", sv, err, CurrentSchemaVersion)
	}
	var td string
	if err := d.Read.QueryRowContext(ctx, `SELECT trade_date FROM run_results WHERE run_id = 1 AND rank = 1`).Scan(&td); err != nil || td != "2026-05-15" {
		t.Fatalf("backfilled trade_date=%q err=%v (want 2026-05-15)", td, err)
	}

	// Verify EXPLAIN QUERY PLAN uses the new indexes rather than full table scans.
	assertPlanUses := func(query string, args []any, wantIdx string) {
		t.Helper()
		rows, err := d.Read.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			t.Fatalf("explain failed: %v", err)
		}
		defer func() { _ = rows.Close() }()
		var details []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatalf("scan plan: %v", err)
			}
			details = append(details, detail)
		}
		joined := strings.Join(details, " | ")
		if !strings.Contains(joined, wantIdx) {
			t.Fatalf("expected query plan to use %s, got: %s", wantIdx, joined)
		}
	}

	assertPlanUses(
		`SELECT r.id, r.batch_id, r.strategy, r.created_at, COALESCE(MAX(rr.trade_date), '')
		 FROM runs r LEFT JOIN run_results rr ON rr.run_id = r.id
		 WHERE r.market = ? AND r.status = 'completed' AND r.created_at >= ?
		 GROUP BY r.id`,
		[]any{"ashare", "2026-04-01"},
		"idx_runs_market_status_created",
	)
	assertPlanUses(
		`SELECT rr.run_id, rr.symbol, rr.trade_date
		 FROM run_results rr JOIN runs r ON r.id = rr.run_id
		 WHERE r.market = ? AND r.status = 'completed' AND r.created_at >= ? AND rr.symbol IN (?, ?)`,
		[]any{"ashare", "2026-04-01", "600519", "600519.SH"},
		"idx_run_results_symbol_run",
	)
}

func TestStockConceptsCacheRoundTrip(t *testing.T) {
	ctx := context.Background()
	d := openMemoryDB(t)

	if _, _, ok, err := d.GetStockConcepts(ctx, "600519"); err != nil || ok {
		t.Fatalf("expected cache miss on empty table, ok=%v err=%v", ok, err)
	}

	ts := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	if err := d.SaveStockConcepts(ctx, "600519", []string{"白酒概念", "超级品牌"}, ts); err != nil {
		t.Fatalf("SaveStockConcepts failed: %v", err)
	}
	got, fetchedAt, ok, err := d.GetStockConcepts(ctx, "600519")
	if err != nil || !ok || len(got) != 2 || got[0] != "白酒概念" || !fetchedAt.Equal(ts) {
		t.Fatalf("GetStockConcepts unexpected: got=%v fetchedAt=%v ok=%v err=%v", got, fetchedAt, ok, err)
	}

	// Upsert overwrites cleanly.
	ts2 := ts.Add(24 * time.Hour)
	if err := d.SaveStockConcepts(ctx, "600519", []string{"高端消费"}, ts2); err != nil {
		t.Fatalf("SaveStockConcepts upsert failed: %v", err)
	}
	got2, fetchedAt2, ok2, err := d.GetStockConcepts(ctx, "600519")
	if err != nil || !ok2 || len(got2) != 1 || got2[0] != "高端消费" || !fetchedAt2.Equal(ts2) {
		t.Fatalf("GetStockConcepts after upsert unexpected: got=%v fetchedAt=%v ok=%v err=%v", got2, fetchedAt2, ok2, err)
	}
}

func TestAShareDailyCacheAndStockLookupRoundTrip(t *testing.T) {
	ctx := context.Background()
	d := openMemoryDB(t)

	if _, _, _, _, ok, err := d.GetAShareDailyCache(ctx, "sh600519"); err != nil || ok {
		t.Fatalf("expected empty ashare_daily_cache miss, ok=%v err=%v", ok, err)
	}
	ts := time.Date(2027, 1, 2, 16, 0, 0, 0, time.UTC)
	payload := []byte(`[{"date":"2026-12-31","open":10,"high":11,"low":9.5,"close":10.8,"volume":100,"amount":100000}]`)
	if err := d.SaveAShareDailyCache(ctx, "sh600519", 20, "tx", payload, ts); err != nil {
		t.Fatalf("SaveAShareDailyCache failed: %v", err)
	}
	raw, days, src, fetchedAt, ok, err := d.GetAShareDailyCache(ctx, "sh600519")
	if err != nil || !ok || days != 20 || src != "tx" || string(raw) != string(payload) || !fetchedAt.Equal(ts) {
		t.Fatalf("GetAShareDailyCache unexpected: raw=%s days=%d src=%q fetched=%v ok=%v err=%v", raw, days, src, fetchedAt, ok, err)
	}

	if _, ok, err := d.LookupStockName(ctx, "ashare", "600519.SH"); err != nil || ok {
		t.Fatalf("expected miss before seeding stocks, ok=%v err=%v", ok, err)
	}
	if _, err := d.Write.ExecContext(ctx, `INSERT INTO stocks (symbol, name, market, created_at) VALUES ('600519.SH', '贵州茅台', 'ashare', '2027-01-02T16:00:00Z')`); err != nil {
		t.Fatalf("seed stocks: %v", err)
	}
	name, ok, err := d.LookupStockName(ctx, "ashare", "600519.SH")
	if err != nil || !ok || name != "贵州茅台" {
		t.Fatalf("LookupStockName got=%q ok=%v err=%v", name, ok, err)
	}
}
