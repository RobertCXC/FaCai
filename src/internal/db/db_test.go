package db

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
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

	// Verify all 8 tables exist.
	wantTables := []string{
		"run_batches",
		"run_results",
		"runs",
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

	// Verify all 9 explicit indexes exist.
	wantIndexes := []string{
		"idx_run_results_run_rank",
		"idx_run_results_symbol",
		"idx_runs_batch_id",
		"idx_runs_market_created",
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
