package db

import (
	"context"
	"database/sql"
	"fmt"
)

// CurrentSchemaVersion is the latest SQLite schema version tracked via PRAGMA user_version.
const CurrentSchemaVersion = 5

type schemaMigration struct {
	version int
	name    string
	sql     string
}

var schemaMigrations = []schemaMigration{
	{
		version: 1,
		name:    "init_v1_7tables",
		sql: `
CREATE TABLE IF NOT EXISTS run_batches (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	market TEXT NOT NULL CHECK(market IN ('ashare','us')),
	strategies_json TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'completed',
	params_json TEXT NOT NULL DEFAULT '{}',
	data_source TEXT,
	total_unique_count INTEGER NOT NULL DEFAULT 0,
	resonance_count INTEGER NOT NULL DEFAULT 0,
	duration_sec REAL NOT NULL DEFAULT 0,
	error_message TEXT,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	market TEXT NOT NULL CHECK(market IN ('ashare','us')),
	strategy TEXT NOT NULL,
	batch_id INTEGER REFERENCES run_batches(id) ON DELETE CASCADE,
	status TEXT NOT NULL DEFAULT 'completed',
	params_json TEXT NOT NULL DEFAULT '{}',
	stats_json TEXT NOT NULL DEFAULT '{}',
	data_source TEXT,
	result_count INTEGER NOT NULL DEFAULT 0,
	duration_sec REAL NOT NULL DEFAULT 0,
	error_message TEXT,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS run_results (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	run_id INTEGER NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
	rank INTEGER NOT NULL,
	symbol TEXT NOT NULL,
	name TEXT,
	pattern_tag TEXT,
	close REAL,
	change_pct REAL,
	rs_score REAL,
	row_json TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS stocks (
	symbol TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	market TEXT NOT NULL CHECK(market IN ('ashare','us')),
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS themes (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	market TEXT NOT NULL CHECK(market IN ('ashare','us')),
	description TEXT NOT NULL DEFAULT '',
	is_archived INTEGER NOT NULL DEFAULT 0 CHECK(is_archived IN (0,1)),
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(name, market)
);

CREATE TABLE IF NOT EXISTS stock_themes (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	symbol TEXT NOT NULL REFERENCES stocks(symbol) ON DELETE CASCADE,
	theme_id INTEGER NOT NULL REFERENCES themes(id) ON DELETE CASCADE,
	sub_theme TEXT NOT NULL DEFAULT '',
	relevance TEXT CHECK(relevance IS NULL OR relevance IN ('核心正宗','产业链受益','纯情绪蹭概念')),
	character TEXT CHECK(character IS NULL OR character IN ('连板妖股','趋势中军','20cm弹性','跟风老庄')),
	recognition TEXT CHECK(recognition IS NULL OR recognition IN ('老龙头','核心前排','补涨小弟')),
	core_logic TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	UNIQUE(symbol, theme_id)
);

CREATE TABLE IF NOT EXISTS wednesday_runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	week_monday TEXT NOT NULL,
	mon_date TEXT NOT NULL,
	tue_date TEXT NOT NULL,
	wed_date TEXT NOT NULL,
	data_source TEXT,
	duration_sec REAL NOT NULL DEFAULT 0,
	stats_json TEXT NOT NULL DEFAULT '{}',
	available_weeks_json TEXT NOT NULL DEFAULT '[]',
	overlap_json TEXT NOT NULL DEFAULT '[]',
	tuesday_json TEXT NOT NULL DEFAULT '[]',
	wednesday_json TEXT NOT NULL DEFAULT '[]',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_runs_market_created ON runs(market, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_runs_batch_id ON runs(batch_id);
CREATE INDEX IF NOT EXISTS idx_run_results_run_rank ON run_results(run_id, rank);
CREATE INDEX IF NOT EXISTS idx_run_results_symbol ON run_results(symbol);
CREATE INDEX IF NOT EXISTS idx_themes_market_archived ON themes(market, is_archived);
CREATE INDEX IF NOT EXISTS idx_stock_themes_theme ON stock_themes(theme_id);
CREATE INDEX IF NOT EXISTS idx_stock_themes_symbol ON stock_themes(symbol);
CREATE INDEX IF NOT EXISTS idx_wednesday_runs_week ON wednesday_runs(week_monday, created_at DESC);
`,
	},
	{
		version: 2,
		name:    "add_tuesday_runs_table",
		sql: `
CREATE TABLE IF NOT EXISTS tuesday_runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	week_monday TEXT NOT NULL,
	prev_trade_date TEXT NOT NULL,
	mon_date TEXT NOT NULL,
	tue_date TEXT NOT NULL,
	top_n INTEGER NOT NULL DEFAULT 2500,
	data_source TEXT,
	duration_sec REAL NOT NULL DEFAULT 0,
	frozen_at TEXT NOT NULL,
	stats_json TEXT NOT NULL DEFAULT '{}',
	available_weeks_json TEXT NOT NULL DEFAULT '[]',
	candidates_json TEXT NOT NULL DEFAULT '[]',
	curves_json TEXT NOT NULL DEFAULT '{}',
	matched_json TEXT NOT NULL DEFAULT '[]',
	last_as_of_time TEXT NOT NULL DEFAULT '',
	last_refreshed_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_tuesday_runs_week ON tuesday_runs(week_monday, created_at DESC);
`,
	},
	{
		version: 3,
		name:    "add_window3_and_wednesday_freeze_columns",
		sql: `
ALTER TABLE tuesday_runs ADD COLUMN wed_date TEXT NOT NULL DEFAULT '';
ALTER TABLE tuesday_runs ADD COLUMN window2_frozen INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tuesday_runs ADD COLUMN window3_frozen INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tuesday_runs ADD COLUMN window3_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE tuesday_runs ADD COLUMN wed_last_as_of_time TEXT NOT NULL DEFAULT '';
ALTER TABLE tuesday_runs ADD COLUMN wed_last_refreshed_at TEXT NOT NULL DEFAULT '';

ALTER TABLE wednesday_runs ADD COLUMN prev_trade_date TEXT NOT NULL DEFAULT '';
ALTER TABLE wednesday_runs ADD COLUMN top_n INTEGER NOT NULL DEFAULT 1500;
ALTER TABLE wednesday_runs ADD COLUMN frozen_at TEXT NOT NULL DEFAULT '';
ALTER TABLE wednesday_runs ADD COLUMN candidates_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE wednesday_runs ADD COLUMN window2_frozen INTEGER NOT NULL DEFAULT 0;
ALTER TABLE wednesday_runs ADD COLUMN window3_frozen INTEGER NOT NULL DEFAULT 0;
ALTER TABLE wednesday_runs ADD COLUMN tue_last_as_of_time TEXT NOT NULL DEFAULT '';
ALTER TABLE wednesday_runs ADD COLUMN tue_last_refreshed_at TEXT NOT NULL DEFAULT '';
ALTER TABLE wednesday_runs ADD COLUMN wed_last_as_of_time TEXT NOT NULL DEFAULT '';
ALTER TABLE wednesday_runs ADD COLUMN wed_last_refreshed_at TEXT NOT NULL DEFAULT '';

UPDATE wednesday_runs
SET window2_frozen = 1,
    window3_frozen = 1,
    frozen_at = created_at
WHERE frozen_at = '';
`,
	},
	{
		version: 4,
		name:    "add_stock_concepts_cache_and_appearances_indexes",
		sql: `
CREATE TABLE IF NOT EXISTS stock_concepts_cache (
	code6 TEXT PRIMARY KEY,
	concepts_json TEXT NOT NULL DEFAULT '[]',
	fetched_at TEXT NOT NULL
);

ALTER TABLE run_results ADD COLUMN trade_date TEXT NOT NULL DEFAULT '';

UPDATE run_results
SET trade_date = substr(json_extract(row_json, '$.trade_date'), 1, 10)
WHERE trade_date = ''
  AND json_type(row_json, '$.trade_date') = 'text'
  AND length(json_extract(row_json, '$.trade_date')) >= 10;

CREATE INDEX IF NOT EXISTS idx_runs_market_status_created ON runs(market, status, created_at);
CREATE INDEX IF NOT EXISTS idx_run_results_run_trade_date ON run_results(run_id, trade_date);
CREATE INDEX IF NOT EXISTS idx_run_results_symbol_run ON run_results(symbol, run_id);
`,
	},
	{
		version: 5,
		name:    "add_ashare_daily_cache",
		sql: `
CREATE TABLE IF NOT EXISTS ashare_daily_cache (
	tx_symbol TEXT PRIMARY KEY,
	days INTEGER NOT NULL,
	source TEXT NOT NULL DEFAULT '',
	bars_json TEXT NOT NULL DEFAULT '[]',
	fetched_at TEXT NOT NULL
);
`,
	},
}

// SchemaVersion returns the current PRAGMA user_version stored in the database.
func (d *DB) SchemaVersion(ctx context.Context) (int, error) {
	var ver int
	if err := d.Read.QueryRowContext(ctx, "PRAGMA user_version").Scan(&ver); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return ver, nil
}

func (d *DB) migrate(ctx context.Context) error {
	var current int
	if err := d.Write.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}
	if current > CurrentSchemaVersion {
		return fmt.Errorf("unsupported schema version %d (max supported %d)", current, CurrentSchemaVersion)
	}

	for _, m := range schemaMigrations {
		if m.version <= current {
			continue
		}
		err := d.withTx(ctx, fmt.Sprintf("migration v%d (%s)", m.version, m.name), func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, m.sql); err != nil {
				return fmt.Errorf("exec migration v%d (%s): %w", m.version, m.name, err)
			}
			if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
				return fmt.Errorf("set user_version=%d: %w", m.version, err)
			}
			return nil
		})
		if err != nil {
			return err
		}
		current = m.version
	}
	return nil
}
