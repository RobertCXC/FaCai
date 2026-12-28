package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// TuesdayRunInput specifies fields for persisting a frozen Tuesday ("周二见") run.
type TuesdayRunInput struct {
	WeekMonday      string               `json:"week_monday"`
	PrevTradeDate   string               `json:"prev_trade_date"`
	MonDate         string               `json:"mon_date"`
	TueDate         string               `json:"tue_date"`
	TopN            int                  `json:"top_n"`
	DataSource      *string              `json:"data_source"`
	DurationSec     float64              `json:"duration_sec"`
	FrozenAt        string               `json:"frozen_at"`
	Stats           map[string]any       `json:"stats"`
	AvailableWeeks  []map[string]any     `json:"available_weeks"`
	CandidatePool   []map[string]any     `json:"candidate_pool"`
	Curves          map[string][]float64 `json:"-"`
	MatchedPool     []map[string]any     `json:"matched_pool"`
	LastAsOfTime    string               `json:"last_as_of_time"`
	LastRefreshedAt string               `json:"last_refreshed_at"`
	CreatedAt       string               `json:"created_at"`
}

// TuesdayRunDetail represents a persisted row from tuesday_runs (omitting bulky minute curves from JSON).
type TuesdayRunDetail struct {
	ID              int64            `json:"id"`
	WeekMonday      string           `json:"week_monday"`
	PrevTradeDate   string           `json:"prev_trade_date"`
	MonDate         string           `json:"mon_date"`
	TueDate         string           `json:"tue_date"`
	TopN            int              `json:"top_n"`
	DataSource      *string          `json:"data_source"`
	DurationSec     float64          `json:"duration_sec"`
	FrozenAt        string           `json:"frozen_at"`
	Stats           map[string]any   `json:"stats"`
	AvailableWeeks  []map[string]any `json:"available_weeks"`
	CandidatePool   []map[string]any `json:"candidate_pool"`
	MatchedPool     []map[string]any `json:"matched_pool"`
	LastAsOfTime    string           `json:"last_as_of_time"`
	LastRefreshedAt string           `json:"last_refreshed_at"`
	CreatedAt       string           `json:"created_at"`
}

// TuesdayRunSummary represents a lightweight history row from tuesday_runs.
type TuesdayRunSummary struct {
	ID              int64   `json:"id"`
	WeekMonday      string  `json:"week_monday"`
	PrevTradeDate   string  `json:"prev_trade_date"`
	MonDate         string  `json:"mon_date"`
	TueDate         string  `json:"tue_date"`
	TopN            int     `json:"top_n"`
	DataSource      *string `json:"data_source"`
	DurationSec     float64 `json:"duration_sec"`
	FrozenAt        string  `json:"frozen_at"`
	MondayTopCount  int     `json:"monday_top_count"`
	CandidateCount  int     `json:"candidate_count"`
	MatchedCount    int     `json:"matched_count"`
	LastAsOfTime    string  `json:"last_as_of_time"`
	LastRefreshedAt string  `json:"last_refreshed_at"`
	CreatedAt       string  `json:"created_at"`
}

const tuesdaySelectCols = `id, week_monday, prev_trade_date, mon_date, tue_date, top_n, data_source, duration_sec, frozen_at, stats_json, available_weeks_json, candidates_json, matched_json, last_as_of_time, last_refreshed_at, created_at`

func marshalCurves(curves map[string][]float64) (string, error) {
	if len(curves) == 0 {
		return "{}", nil
	}
	b, err := json.Marshal(curves)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func unmarshalCurves(raw string) (map[string][]float64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return map[string][]float64{}, nil
	}
	var out map[string][]float64
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return nil, err
	}
	if out == nil {
		return map[string][]float64{}, nil
	}
	return out, nil
}

// SaveTuesdayRun persists a frozen Tuesday ("周二见") candidate pool into tuesday_runs.
func (d *DB) SaveTuesdayRun(ctx context.Context, input TuesdayRunInput) (int64, error) {
	createdAt := strings.TrimSpace(input.CreatedAt)
	if createdAt == "" {
		createdAt = nowISO()
	}
	frozenAt := strings.TrimSpace(input.FrozenAt)
	if frozenAt == "" {
		frozenAt = createdAt
	}
	topN := input.TopN
	if topN <= 0 {
		topN = 2500
	}

	statsJSON, err := marshalCleanMap(input.Stats)
	if err != nil {
		return 0, fmt.Errorf("marshal tuesday stats: %w", err)
	}
	availableWeeksJSON, err := marshalCleanMapSlice(input.AvailableWeeks)
	if err != nil {
		return 0, fmt.Errorf("marshal tuesday available_weeks: %w", err)
	}
	candidatesJSON, err := marshalCleanMapSlice(input.CandidatePool)
	if err != nil {
		return 0, fmt.Errorf("marshal tuesday candidate_pool: %w", err)
	}
	curvesJSON, err := marshalCurves(input.Curves)
	if err != nil {
		return 0, fmt.Errorf("marshal tuesday curves: %w", err)
	}
	matchedJSON, err := marshalCleanMapSlice(input.MatchedPool)
	if err != nil {
		return 0, fmt.Errorf("marshal tuesday matched_pool: %w", err)
	}

	res, err := d.Write.ExecContext(
		ctx,
		`INSERT INTO tuesday_runs (
			week_monday, prev_trade_date, mon_date, tue_date, top_n,
			data_source, duration_sec, frozen_at, stats_json, available_weeks_json,
			candidates_json, curves_json, matched_json, last_as_of_time, last_refreshed_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		input.WeekMonday,
		input.PrevTradeDate,
		input.MonDate,
		input.TueDate,
		topN,
		input.DataSource,
		roundHalfToEven(input.DurationSec, 2),
		frozenAt,
		statsJSON,
		availableWeeksJSON,
		candidatesJSON,
		curvesJSON,
		matchedJSON,
		strings.TrimSpace(input.LastAsOfTime),
		strings.TrimSpace(input.LastRefreshedAt),
		createdAt,
	)
	if err != nil {
		return 0, fmt.Errorf("insert tuesday_run: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("get tuesday_run id: %w", err)
	}
	return id, nil
}

func scanTuesdayRunDetail(scanner interface{ Scan(dest ...any) error }) (*TuesdayRunDetail, error) {
	var (
		detail             TuesdayRunDetail
		dataSource         sql.NullString
		statsJSON          string
		availableWeeksJSON string
		candidatesJSON     string
		matchedJSON        string
	)
	err := scanner.Scan(
		&detail.ID,
		&detail.WeekMonday,
		&detail.PrevTradeDate,
		&detail.MonDate,
		&detail.TueDate,
		&detail.TopN,
		&dataSource,
		&detail.DurationSec,
		&detail.FrozenAt,
		&statsJSON,
		&availableWeeksJSON,
		&candidatesJSON,
		&matchedJSON,
		&detail.LastAsOfTime,
		&detail.LastRefreshedAt,
		&detail.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	detail.DataSource = nullStringPtr(dataSource)

	stats, err := unmarshalMap(statsJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal tuesday_run %d stats: %w", detail.ID, err)
	}
	availableWeeks, err := unmarshalMapSlice(availableWeeksJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal tuesday_run %d available_weeks: %w", detail.ID, err)
	}
	candidates, err := unmarshalMapSlice(candidatesJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal tuesday_run %d candidates: %w", detail.ID, err)
	}
	matched, err := unmarshalMapSlice(matchedJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal tuesday_run %d matched: %w", detail.ID, err)
	}

	detail.Stats = stats
	detail.AvailableWeeks = availableWeeks
	detail.CandidatePool = candidates
	detail.MatchedPool = matched
	return &detail, nil
}

// GetLatestTuesdayRun returns the most recently inserted tuesday_runs row, or (nil, nil) if empty.
func (d *DB) GetLatestTuesdayRun(ctx context.Context) (*TuesdayRunDetail, error) {
	row := d.Read.QueryRowContext(
		ctx,
		"SELECT "+tuesdaySelectCols+" FROM tuesday_runs ORDER BY id DESC LIMIT 1",
	)
	detail, err := scanTuesdayRunDetail(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get latest tuesday_run: %w", err)
	}
	return detail, nil
}

// GetTuesdayRun returns a single tuesday_runs row by id, or (nil, nil) if not found.
func (d *DB) GetTuesdayRun(ctx context.Context, runID int64) (*TuesdayRunDetail, error) {
	row := d.Read.QueryRowContext(
		ctx,
		"SELECT "+tuesdaySelectCols+" FROM tuesday_runs WHERE id = ?",
		runID,
	)
	detail, err := scanTuesdayRunDetail(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get tuesday_run %d: %w", runID, err)
	}
	return detail, nil
}

// GetTuesdayRunWithCurves returns a tuesday_runs row alongside its frozen Monday minute curves.
func (d *DB) GetTuesdayRunWithCurves(ctx context.Context, runID int64) (*TuesdayRunDetail, map[string][]float64, error) {
	detail, err := d.GetTuesdayRun(ctx, runID)
	if err != nil || detail == nil {
		return detail, nil, err
	}
	var curvesRaw string
	err = d.Read.QueryRowContext(ctx, `SELECT curves_json FROM tuesday_runs WHERE id = ?`, runID).Scan(&curvesRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("get tuesday_run %d curves: %w", runID, err)
	}
	curves, err := unmarshalCurves(curvesRaw)
	if err != nil {
		return nil, nil, fmt.Errorf("unmarshal tuesday_run %d curves: %w", runID, err)
	}
	return detail, curves, nil
}

// UpdateTuesdayMatched updates only the Window 2 dynamic match snapshot (matched_json,
// last_as_of_time, last_refreshed_at, and matched_count in stats_json) while keeping
// the frozen Monday candidate pool (candidates_json, curves_json) completely immutable.
func (d *DB) UpdateTuesdayMatched(
	ctx context.Context,
	runID int64,
	matchedPool []map[string]any,
	asOfTime string,
	refreshedAt string,
) error {
	matchedJSON, err := marshalCleanMapSlice(matchedPool)
	if err != nil {
		return fmt.Errorf("marshal tuesday matched_pool: %w", err)
	}
	res, err := d.Write.ExecContext(
		ctx,
		`UPDATE tuesday_runs
		 SET matched_json = ?,
		     last_as_of_time = ?,
		     last_refreshed_at = ?,
		     stats_json = json_set(stats_json, '$.matched_count', ?)
		 WHERE id = ?`,
		matchedJSON,
		strings.TrimSpace(asOfTime),
		strings.TrimSpace(refreshedAt),
		len(matchedPool),
		runID,
	)
	if err != nil {
		return fmt.Errorf("update tuesday_run %d matched: %w", runID, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("tuesday_run update rows affected: %w", err)
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ListTuesdayRuns returns lightweight history summaries ordered by id DESC.
func (d *DB) ListTuesdayRuns(ctx context.Context, limit int) ([]TuesdayRunSummary, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := d.Read.QueryContext(
		ctx,
		`SELECT
			id, week_monday, prev_trade_date, mon_date, tue_date, top_n,
			data_source, duration_sec, frozen_at,
			COALESCE(CAST(json_extract(stats_json, '$.monday_top_count') AS INTEGER), 0) AS monday_top_count,
			COALESCE(json_array_length(candidates_json), 0) AS candidate_count,
			COALESCE(json_array_length(matched_json), 0) AS matched_count,
			last_as_of_time, last_refreshed_at, created_at
		FROM tuesday_runs
		ORDER BY id DESC
		LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list tuesday_runs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := []TuesdayRunSummary{}
	for rows.Next() {
		var (
			item       TuesdayRunSummary
			dataSource sql.NullString
		)
		if err := rows.Scan(
			&item.ID,
			&item.WeekMonday,
			&item.PrevTradeDate,
			&item.MonDate,
			&item.TueDate,
			&item.TopN,
			&dataSource,
			&item.DurationSec,
			&item.FrozenAt,
			&item.MondayTopCount,
			&item.CandidateCount,
			&item.MatchedCount,
			&item.LastAsOfTime,
			&item.LastRefreshedAt,
			&item.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan tuesday_run summary: %w", err)
		}
		item.DataSource = nullStringPtr(dataSource)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tuesday_runs: %w", err)
	}
	return out, nil
}

// DeleteTuesdayRun deletes a tuesday_runs row by id and reports whether a row was removed.
func (d *DB) DeleteTuesdayRun(ctx context.Context, runID int64) (bool, error) {
	res, err := d.Write.ExecContext(ctx, `DELETE FROM tuesday_runs WHERE id = ?`, runID)
	if err != nil {
		return false, fmt.Errorf("delete tuesday_run %d: %w", runID, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("tuesday_run delete rows affected: %w", err)
	}
	return affected > 0, nil
}
