package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
)

// WednesdayRunInput specifies fields for persisting a Wednesday ("周三见") run.
type WednesdayRunInput struct {
	WeekMonday         string           `json:"week_monday"`
	PrevTradeDate      string           `json:"prev_trade_date"`
	MonDate            string           `json:"mon_date"`
	TueDate            string           `json:"tue_date"`
	WedDate            string           `json:"wed_date"`
	TopN               int              `json:"top_n"`
	DataSource         *string          `json:"data_source"`
	DurationSec        float64          `json:"duration_sec"`
	FrozenAt           string           `json:"frozen_at"`
	Stats              map[string]any   `json:"stats"`
	AvailableWeeks     []map[string]any `json:"available_weeks"`
	CandidatePool      []map[string]any `json:"candidate_pool"`
	OverlapPool        []map[string]any `json:"overlap_pool"`
	TuesdayPool        []map[string]any `json:"tuesday_pool"`
	WednesdayPool      []map[string]any `json:"wednesday_pool"`
	Window2Frozen      bool             `json:"window2_frozen"`
	Window3Frozen      bool             `json:"window3_frozen"`
	TueLastAsOfTime    string           `json:"tue_last_as_of_time"`
	TueLastRefreshedAt string           `json:"tue_last_refreshed_at"`
	WedLastAsOfTime    string           `json:"wed_last_as_of_time"`
	WedLastRefreshedAt string           `json:"wed_last_refreshed_at"`
	CreatedAt          string           `json:"created_at"`
}

// WednesdayRunDetail represents a persisted row from wednesday_runs.
type WednesdayRunDetail struct {
	ID                 int64            `json:"id"`
	WeekMonday         string           `json:"week_monday"`
	PrevTradeDate      string           `json:"prev_trade_date"`
	MonDate            string           `json:"mon_date"`
	TueDate            string           `json:"tue_date"`
	WedDate            string           `json:"wed_date"`
	TopN               int              `json:"top_n"`
	DataSource         *string          `json:"data_source"`
	DurationSec        float64          `json:"duration_sec"`
	FrozenAt           string           `json:"frozen_at"`
	Stats              map[string]any   `json:"stats"`
	AvailableWeeks     []map[string]any `json:"available_weeks"`
	CandidatePool      []map[string]any `json:"candidate_pool"`
	OverlapPool        []map[string]any `json:"overlap_pool"`
	TuesdayPool        []map[string]any `json:"tuesday_pool"`
	WednesdayPool      []map[string]any `json:"wednesday_pool"`
	Window2Frozen      bool             `json:"window2_frozen"`
	Window3Frozen      bool             `json:"window3_frozen"`
	TueLastAsOfTime    string           `json:"tue_last_as_of_time"`
	TueLastRefreshedAt string           `json:"tue_last_refreshed_at"`
	WedLastAsOfTime    string           `json:"wed_last_as_of_time"`
	WedLastRefreshedAt string           `json:"wed_last_refreshed_at"`
	CreatedAt          string           `json:"created_at"`
}

// WednesdayRunSummary represents a lightweight history row from wednesday_runs.
type WednesdayRunSummary struct {
	ID                 int64   `json:"id"`
	WeekMonday         string  `json:"week_monday"`
	PrevTradeDate      string  `json:"prev_trade_date"`
	MonDate            string  `json:"mon_date"`
	TueDate            string  `json:"tue_date"`
	WedDate            string  `json:"wed_date"`
	TopN               int     `json:"top_n"`
	DataSource         *string `json:"data_source"`
	DurationSec        float64 `json:"duration_sec"`
	FrozenAt           string  `json:"frozen_at"`
	MondayPoolCount    int     `json:"monday_pool_count"`
	TuesdayCount       int     `json:"tuesday_count"`
	WednesdayCount     int     `json:"wednesday_count"`
	OverlapCount       int     `json:"overlap_count"`
	Window2Frozen      bool    `json:"window2_frozen"`
	Window3Frozen      bool    `json:"window3_frozen"`
	TueLastAsOfTime    string  `json:"tue_last_as_of_time"`
	TueLastRefreshedAt string  `json:"tue_last_refreshed_at"`
	WedLastAsOfTime    string  `json:"wed_last_as_of_time"`
	WedLastRefreshedAt string  `json:"wed_last_refreshed_at"`
	CreatedAt          string  `json:"created_at"`
}

const wednesdaySelectCols = `id, week_monday, prev_trade_date, mon_date, tue_date, wed_date, top_n, data_source, duration_sec, frozen_at, stats_json, available_weeks_json, candidates_json, overlap_json, tuesday_json, wednesday_json, window2_frozen, window3_frozen, tue_last_as_of_time, tue_last_refreshed_at, wed_last_as_of_time, wed_last_refreshed_at, created_at`

func marshalCleanMapSlice(items []map[string]any) (string, error) {
	if len(items) == 0 {
		return "[]", nil
	}
	cleaned := CleanJSONValue(items)
	b, err := json.Marshal(cleaned)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func unmarshalMapSlice(raw string) ([]map[string]any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return []map[string]any{}, nil
	}
	var out []map[string]any
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return nil, err
	}
	if out == nil {
		return []map[string]any{}, nil
	}
	for i, item := range out {
		if item == nil {
			out[i] = map[string]any{}
		}
	}
	return out, nil
}

// SaveWednesdayRun persists a Wednesday ("周三见") screening / Monday freeze run into wednesday_runs.
func (d *DB) SaveWednesdayRun(ctx context.Context, input WednesdayRunInput) (int64, error) {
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
		topN = 1500
	}

	statsJSON, err := marshalCleanMap(input.Stats)
	if err != nil {
		return 0, fmt.Errorf("marshal wednesday stats: %w", err)
	}
	availableWeeksJSON, err := marshalCleanMapSlice(input.AvailableWeeks)
	if err != nil {
		return 0, fmt.Errorf("marshal wednesday available_weeks: %w", err)
	}
	candidatesJSON, err := marshalCleanMapSlice(input.CandidatePool)
	if err != nil {
		return 0, fmt.Errorf("marshal wednesday candidate_pool: %w", err)
	}
	overlapJSON, err := marshalCleanMapSlice(input.OverlapPool)
	if err != nil {
		return 0, fmt.Errorf("marshal wednesday overlap_pool: %w", err)
	}
	tuesdayJSON, err := marshalCleanMapSlice(input.TuesdayPool)
	if err != nil {
		return 0, fmt.Errorf("marshal wednesday tuesday_pool: %w", err)
	}
	wednesdayJSON, err := marshalCleanMapSlice(input.WednesdayPool)
	if err != nil {
		return 0, fmt.Errorf("marshal wednesday wednesday_pool: %w", err)
	}

	res, err := d.Write.ExecContext(
		ctx,
		`INSERT INTO wednesday_runs (
			week_monday, prev_trade_date, mon_date, tue_date, wed_date, top_n,
			data_source, duration_sec, frozen_at, stats_json, available_weeks_json,
			candidates_json, overlap_json, tuesday_json, wednesday_json,
			window2_frozen, window3_frozen,
			tue_last_as_of_time, tue_last_refreshed_at,
			wed_last_as_of_time, wed_last_refreshed_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		input.WeekMonday,
		strings.TrimSpace(input.PrevTradeDate),
		input.MonDate,
		input.TueDate,
		input.WedDate,
		topN,
		input.DataSource,
		roundHalfToEven(input.DurationSec, 2),
		frozenAt,
		statsJSON,
		availableWeeksJSON,
		candidatesJSON,
		overlapJSON,
		tuesdayJSON,
		wednesdayJSON,
		boolToSQLInt(input.Window2Frozen),
		boolToSQLInt(input.Window3Frozen),
		strings.TrimSpace(input.TueLastAsOfTime),
		strings.TrimSpace(input.TueLastRefreshedAt),
		strings.TrimSpace(input.WedLastAsOfTime),
		strings.TrimSpace(input.WedLastRefreshedAt),
		createdAt,
	)
	if err != nil {
		return 0, fmt.Errorf("insert wednesday_run: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("get wednesday_run id: %w", err)
	}
	return id, nil
}

func scanWednesdayRunDetail(scanner interface{ Scan(dest ...any) error }) (*WednesdayRunDetail, error) {
	var (
		detail             WednesdayRunDetail
		dataSource         sql.NullString
		statsJSON          string
		availableWeeksJSON string
		candidatesJSON     string
		overlapJSON        string
		tuesdayJSON        string
		wednesdayJSON      string
		w2FrozenInt        int
		w3FrozenInt        int
	)
	err := scanner.Scan(
		&detail.ID,
		&detail.WeekMonday,
		&detail.PrevTradeDate,
		&detail.MonDate,
		&detail.TueDate,
		&detail.WedDate,
		&detail.TopN,
		&dataSource,
		&detail.DurationSec,
		&detail.FrozenAt,
		&statsJSON,
		&availableWeeksJSON,
		&candidatesJSON,
		&overlapJSON,
		&tuesdayJSON,
		&wednesdayJSON,
		&w2FrozenInt,
		&w3FrozenInt,
		&detail.TueLastAsOfTime,
		&detail.TueLastRefreshedAt,
		&detail.WedLastAsOfTime,
		&detail.WedLastRefreshedAt,
		&detail.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	detail.DataSource = nullStringPtr(dataSource)
	detail.Window2Frozen = w2FrozenInt != 0
	detail.Window3Frozen = w3FrozenInt != 0

	stats, err := unmarshalMap(statsJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal wednesday_run %d stats: %w", detail.ID, err)
	}
	availableWeeks, err := unmarshalMapSlice(availableWeeksJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal wednesday_run %d available_weeks: %w", detail.ID, err)
	}
	candidatePool, err := unmarshalMapSlice(candidatesJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal wednesday_run %d candidate_pool: %w", detail.ID, err)
	}
	overlapPool, err := unmarshalMapSlice(overlapJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal wednesday_run %d overlap_pool: %w", detail.ID, err)
	}
	tuesdayPool, err := unmarshalMapSlice(tuesdayJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal wednesday_run %d tuesday_pool: %w", detail.ID, err)
	}
	wednesdayPool, err := unmarshalMapSlice(wednesdayJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal wednesday_run %d wednesday_pool: %w", detail.ID, err)
	}

	detail.Stats = stats
	detail.AvailableWeeks = availableWeeks
	detail.CandidatePool = candidatePool
	detail.OverlapPool = overlapPool
	detail.TuesdayPool = tuesdayPool
	detail.WednesdayPool = wednesdayPool
	return &detail, nil
}

// GetLatestWednesdayRun returns the most recently inserted wednesday_runs row, or (nil, nil) if empty.
func (d *DB) GetLatestWednesdayRun(ctx context.Context) (*WednesdayRunDetail, error) {
	row := d.Read.QueryRowContext(
		ctx,
		"SELECT "+wednesdaySelectCols+" FROM wednesday_runs ORDER BY id DESC LIMIT 1",
	)
	detail, err := scanWednesdayRunDetail(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get latest wednesday_run: %w", err)
	}
	return detail, nil
}

// GetWednesdayRun returns a single wednesday_runs row by id, or (nil, nil) if not found.
func (d *DB) GetWednesdayRun(ctx context.Context, runID int64) (*WednesdayRunDetail, error) {
	row := d.Read.QueryRowContext(
		ctx,
		"SELECT "+wednesdaySelectCols+" FROM wednesday_runs WHERE id = ?",
		runID,
	)
	detail, err := scanWednesdayRunDetail(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get wednesday_run %d: %w", runID, err)
	}
	return detail, nil
}

// UpdateWednesdayWindow2 updates Window 2 (tuesday_json) during Tuesday trading or freezes it at
// Tuesday close, while also syncing Tuesday turnover metrics onto candidates_json so Wednesday
// can compare Wednesday turnover against Tuesday full-day turnover.
// Once window2_frozen == 1, TuesdayPool membership is never overwritten again.
func (d *DB) UpdateWednesdayWindow2(
	ctx context.Context,
	runID int64,
	candidateTueMetrics map[string]map[string]any,
	tuesdayPool []map[string]any,
	freezeWindow2 bool,
	asOfTime string,
	refreshedAt string,
) (finalCandidates []map[string]any, finalTuesday []map[string]any, w2Frozen bool, err error) {
	err = d.withTx(ctx, fmt.Sprintf("update wednesday window2 %d", runID), func(tx *sql.Tx) error {
		var (
			curCandJSON string
			curTueJSON  string
			w2FrozenInt int
		)
		if scanErr := tx.QueryRowContext(
			ctx,
			`SELECT candidates_json, tuesday_json, window2_frozen FROM wednesday_runs WHERE id = ?`,
			runID,
		).Scan(&curCandJSON, &curTueJSON, &w2FrozenInt); scanErr != nil {
			return scanErr
		}
		curCands, uErr1 := unmarshalMapSlice(curCandJSON)
		if uErr1 != nil {
			return uErr1
		}
		curTue, uErr2 := unmarshalMapSlice(curTueJSON)
		if uErr2 != nil {
			return uErr2
		}

		if w2FrozenInt != 0 {
			finalCandidates = curCands
			finalTuesday = curTue
			w2Frozen = true
			return nil
		}

		for _, row := range curCands {
			code := rowCodeKey(row)
			if patch, ok := candidateTueMetrics[code]; ok {
				maps.Copy(row, patch)
			}
		}

		dedupTue, _ := dedupRowsByCode(tuesdayPool)
		candJSON, mErr1 := marshalCleanMapSlice(curCands)
		if mErr1 != nil {
			return mErr1
		}
		tueJSON, mErr2 := marshalCleanMapSlice(dedupTue)
		if mErr2 != nil {
			return mErr2
		}

		w2Frozen = freezeWindow2
		if _, execErr := tx.ExecContext(
			ctx,
			`UPDATE wednesday_runs
			 SET candidates_json = ?,
			     tuesday_json = ?,
			     window2_frozen = ?,
			     tue_last_as_of_time = ?,
			     tue_last_refreshed_at = ?,
			     stats_json = json_set(stats_json, '$.tuesday_pool_count', ?)
			 WHERE id = ?`,
			candJSON,
			tueJSON,
			boolToSQLInt(w2Frozen),
			strings.TrimSpace(asOfTime),
			strings.TrimSpace(refreshedAt),
			len(dedupTue),
			runID,
		); execErr != nil {
			return execErr
		}

		finalCandidates = curCands
		finalTuesday = dedupTue
		return nil
	})
	if err != nil {
		return nil, nil, false, fmt.Errorf("update wednesday_run %d window2: %w", runID, err)
	}
	return finalCandidates, finalTuesday, w2Frozen, nil
}

// UpdateWednesdayWindow3AndUnion updates Window 3 (wednesday_json) during Wednesday trading and,
// when freezeWindow3 == true (Wednesday close), atomically persists the deduplicated union of
// Window 2 and Window 3 into overlap_json and freezes Window 3 against further updates.
func (d *DB) UpdateWednesdayWindow3AndUnion(
	ctx context.Context,
	runID int64,
	wednesdayPool []map[string]any,
	unionBuilder func(frozenTuesdayPool, finalWednesdayPool []map[string]any) []map[string]any,
	freezeWindow3 bool,
	asOfTime string,
	refreshedAt string,
) (finalTuesday []map[string]any, finalWednesday []map[string]any, finalUnion []map[string]any, w3Frozen bool, err error) {
	err = d.withTx(ctx, fmt.Sprintf("update wednesday window3 %d", runID), func(tx *sql.Tx) error {
		var (
			curTueJSON     string
			curWedJSON     string
			curOverlapJSON string
			w3FrozenInt    int
		)
		if scanErr := tx.QueryRowContext(
			ctx,
			`SELECT tuesday_json, wednesday_json, overlap_json, window3_frozen FROM wednesday_runs WHERE id = ?`,
			runID,
		).Scan(&curTueJSON, &curWedJSON, &curOverlapJSON, &w3FrozenInt); scanErr != nil {
			return scanErr
		}
		curTue, uErr1 := unmarshalMapSlice(curTueJSON)
		if uErr1 != nil {
			return uErr1
		}
		curWed, uErr2 := unmarshalMapSlice(curWedJSON)
		if uErr2 != nil {
			return uErr2
		}
		curOverlap, uErr3 := unmarshalMapSlice(curOverlapJSON)
		if uErr3 != nil {
			return uErr3
		}

		if w3FrozenInt != 0 {
			finalTuesday = curTue
			finalWednesday = curWed
			finalUnion = curOverlap
			w3Frozen = true
			return nil
		}

		dedupWed, _ := dedupRowsByCode(wednesdayPool)
		nextOverlap := []map[string]any{}
		if freezeWindow3 && unionBuilder != nil {
			nextOverlap, _ = dedupRowsByCode(unionBuilder(curTue, dedupWed))
		}

		wedJSON, mErr1 := marshalCleanMapSlice(dedupWed)
		if mErr1 != nil {
			return mErr1
		}
		overlapJSON, mErr2 := marshalCleanMapSlice(nextOverlap)
		if mErr2 != nil {
			return mErr2
		}

		w3Frozen = freezeWindow3
		if _, execErr := tx.ExecContext(
			ctx,
			`UPDATE wednesday_runs
			 SET wednesday_json = ?,
			     overlap_json = ?,
			     window2_frozen = 1,
			     window3_frozen = ?,
			     wed_last_as_of_time = ?,
			     wed_last_refreshed_at = ?,
			     stats_json = json_set(stats_json, '$.wednesday_pool_count', ?, '$.overlap_count', ?)
			 WHERE id = ?`,
			wedJSON,
			overlapJSON,
			boolToSQLInt(w3Frozen),
			strings.TrimSpace(asOfTime),
			strings.TrimSpace(refreshedAt),
			len(dedupWed),
			len(nextOverlap),
			runID,
		); execErr != nil {
			return execErr
		}

		finalTuesday = curTue
		finalWednesday = dedupWed
		finalUnion = nextOverlap
		return nil
	})
	if err != nil {
		return nil, nil, nil, false, fmt.Errorf("update wednesday_run %d window3: %w", runID, err)
	}
	return finalTuesday, finalWednesday, finalUnion, w3Frozen, nil
}

// ListWednesdayRuns returns lightweight history summaries ordered by id DESC.
func (d *DB) ListWednesdayRuns(ctx context.Context, limit int) ([]WednesdayRunSummary, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := d.Read.QueryContext(
		ctx,
		`SELECT
			id, week_monday, prev_trade_date, mon_date, tue_date, wed_date, top_n,
			data_source, duration_sec, frozen_at,
			COALESCE(
				NULLIF(json_array_length(candidates_json), 0),
				CAST(json_extract(stats_json, '$.monday_pool_count') AS INTEGER),
				CAST(json_extract(stats_json, '$.monday_top_count') AS INTEGER),
				0
			) AS monday_pool_count,
			COALESCE(json_array_length(tuesday_json), 0) AS tuesday_count,
			COALESCE(json_array_length(wednesday_json), 0) AS wednesday_count,
			COALESCE(json_array_length(overlap_json), 0) AS overlap_count,
			window2_frozen, window3_frozen,
			tue_last_as_of_time, tue_last_refreshed_at,
			wed_last_as_of_time, wed_last_refreshed_at,
			created_at
		FROM wednesday_runs
		ORDER BY id DESC
		LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list wednesday_runs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := []WednesdayRunSummary{}
	for rows.Next() {
		var (
			item        WednesdayRunSummary
			dataSource  sql.NullString
			w2FrozenInt int
			w3FrozenInt int
		)
		if err := rows.Scan(
			&item.ID,
			&item.WeekMonday,
			&item.PrevTradeDate,
			&item.MonDate,
			&item.TueDate,
			&item.WedDate,
			&item.TopN,
			&dataSource,
			&item.DurationSec,
			&item.FrozenAt,
			&item.MondayPoolCount,
			&item.TuesdayCount,
			&item.WednesdayCount,
			&item.OverlapCount,
			&w2FrozenInt,
			&w3FrozenInt,
			&item.TueLastAsOfTime,
			&item.TueLastRefreshedAt,
			&item.WedLastAsOfTime,
			&item.WedLastRefreshedAt,
			&item.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan wednesday_run summary: %w", err)
		}
		item.DataSource = nullStringPtr(dataSource)
		item.Window2Frozen = w2FrozenInt != 0
		item.Window3Frozen = w3FrozenInt != 0
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate wednesday_runs: %w", err)
	}
	return out, nil
}

// DeleteWednesdayRun deletes a wednesday_runs row by id and reports whether a row was removed.
func (d *DB) DeleteWednesdayRun(ctx context.Context, runID int64) (bool, error) {
	res, err := d.Write.ExecContext(ctx, `DELETE FROM wednesday_runs WHERE id = ?`, runID)
	if err != nil {
		return false, fmt.Errorf("delete wednesday_run %d: %w", runID, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("wednesday_run delete rows affected: %w", err)
	}
	return affected > 0, nil
}
