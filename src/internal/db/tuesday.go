package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"
)

// TuesdayRunInput specifies fields for persisting a frozen Tuesday ("周二见") run.
type TuesdayRunInput struct {
	WeekMonday         string               `json:"week_monday"`
	PrevTradeDate      string               `json:"prev_trade_date"`
	MonDate            string               `json:"mon_date"`
	TueDate            string               `json:"tue_date"`
	WedDate            string               `json:"wed_date"`
	TopN               int                  `json:"top_n"`
	DataSource         *string              `json:"data_source"`
	DurationSec        float64              `json:"duration_sec"`
	FrozenAt           string               `json:"frozen_at"`
	Stats              map[string]any       `json:"stats"`
	AvailableWeeks     []map[string]any     `json:"available_weeks"`
	CandidatePool      []map[string]any     `json:"candidate_pool"`
	Curves             map[string][]float64 `json:"-"`
	MatchedPool        []map[string]any     `json:"matched_pool"`
	Window2Frozen      bool                 `json:"window2_frozen"`
	Window3Frozen      bool                 `json:"window3_frozen"`
	Window3Pool        []map[string]any     `json:"window3_pool"`
	LastAsOfTime       string               `json:"last_as_of_time"`
	LastRefreshedAt    string               `json:"last_refreshed_at"`
	WedLastAsOfTime    string               `json:"wed_last_as_of_time"`
	WedLastRefreshedAt string               `json:"wed_last_refreshed_at"`
	CreatedAt          string               `json:"created_at"`
}

// TuesdayRunDetail represents a persisted row from tuesday_runs (omitting bulky minute curves from JSON).
type TuesdayRunDetail struct {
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
	MatchedPool        []map[string]any `json:"matched_pool"`
	Window2Frozen      bool             `json:"window2_frozen"`
	Window3Frozen      bool             `json:"window3_frozen"`
	Window3Pool        []map[string]any `json:"window3_pool"`
	LastAsOfTime       string           `json:"last_as_of_time"`
	LastRefreshedAt    string           `json:"last_refreshed_at"`
	WedLastAsOfTime    string           `json:"wed_last_as_of_time"`
	WedLastRefreshedAt string           `json:"wed_last_refreshed_at"`
	CreatedAt          string           `json:"created_at"`
}

// TuesdayRunSummary represents a lightweight history row from tuesday_runs.
type TuesdayRunSummary struct {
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
	MondayTopCount     int     `json:"monday_top_count"`
	CandidateCount     int     `json:"candidate_count"`
	MatchedCount       int     `json:"matched_count"`
	Window3Count       int     `json:"window3_count"`
	Window2Frozen      bool    `json:"window2_frozen"`
	Window3Frozen      bool    `json:"window3_frozen"`
	LastAsOfTime       string  `json:"last_as_of_time"`
	LastRefreshedAt    string  `json:"last_refreshed_at"`
	WedLastAsOfTime    string  `json:"wed_last_as_of_time"`
	WedLastRefreshedAt string  `json:"wed_last_refreshed_at"`
	CreatedAt          string  `json:"created_at"`
}

const tuesdaySelectCols = `id, week_monday, prev_trade_date, mon_date, tue_date, wed_date, top_n, data_source, duration_sec, frozen_at, stats_json, available_weeks_json, candidates_json, matched_json, window2_frozen, window3_frozen, window3_json, last_as_of_time, last_refreshed_at, wed_last_as_of_time, wed_last_refreshed_at, created_at`

func inferWednesdayFromTuesday(tueDate, wedDate string) string {
	w := strings.TrimSpace(wedDate)
	if w != "" {
		return w
	}
	t := strings.TrimSpace(tueDate)
	if len(t) >= 10 {
		if parsed, err := time.Parse("2006-01-02", t[:10]); err == nil {
			next := parsed.AddDate(0, 0, 1)
			if next.Weekday() == time.Wednesday {
				return next.Format("2006-01-02")
			}
		}
	}
	return ""
}

func boolToSQLInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func rowCodeKey(row map[string]any) string {
	if row == nil {
		return ""
	}
	if code, ok := row["code"].(string); ok && strings.TrimSpace(code) != "" {
		return strings.TrimSpace(code)
	}
	if sym, ok := row["symbol"].(string); ok && strings.TrimSpace(sym) != "" {
		return strings.TrimSpace(sym)
	}
	return ""
}

func dedupRowsByCode(rows []map[string]any) ([]map[string]any, map[string]struct{}) {
	seen := make(map[string]struct{}, len(rows))
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		code := rowCodeKey(r)
		if code == "" {
			continue
		}
		if _, dup := seen[code]; dup {
			continue
		}
		seen[code] = struct{}{}
		cloned := make(map[string]any, len(r))
		maps.Copy(cloned, r)
		out = append(out, cloned)
	}
	return out, seen
}

func excludeCodesFromRows(rows []map[string]any, excluded map[string]struct{}) []map[string]any {
	if len(rows) == 0 {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, r := range rows {
		code := rowCodeKey(r)
		if code == "" {
			continue
		}
		if _, skip := excluded[code]; skip {
			continue
		}
		if _, dup := seen[code]; dup {
			continue
		}
		seen[code] = struct{}{}
		cloned := make(map[string]any, len(r))
		maps.Copy(cloned, r)
		out = append(out, cloned)
	}
	return out
}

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
	wedDate := inferWednesdayFromTuesday(input.TueDate, input.WedDate)

	dedupW3, w3Set := dedupRowsByCode(input.Window3Pool)
	cleanMatched := excludeCodesFromRows(input.MatchedPool, w3Set)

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
	matchedJSON, err := marshalCleanMapSlice(cleanMatched)
	if err != nil {
		return 0, fmt.Errorf("marshal tuesday matched_pool: %w", err)
	}
	window3JSON, err := marshalCleanMapSlice(dedupW3)
	if err != nil {
		return 0, fmt.Errorf("marshal tuesday window3_pool: %w", err)
	}

	res, err := d.Write.ExecContext(
		ctx,
		`INSERT INTO tuesday_runs (
			week_monday, prev_trade_date, mon_date, tue_date, wed_date, top_n,
			data_source, duration_sec, frozen_at, stats_json, available_weeks_json,
			candidates_json, curves_json, matched_json, window2_frozen, window3_frozen, window3_json,
			last_as_of_time, last_refreshed_at, wed_last_as_of_time, wed_last_refreshed_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		input.WeekMonday,
		input.PrevTradeDate,
		input.MonDate,
		input.TueDate,
		wedDate,
		topN,
		input.DataSource,
		roundHalfToEven(input.DurationSec, 2),
		frozenAt,
		statsJSON,
		availableWeeksJSON,
		candidatesJSON,
		curvesJSON,
		matchedJSON,
		boolToSQLInt(input.Window2Frozen),
		boolToSQLInt(input.Window3Frozen),
		window3JSON,
		strings.TrimSpace(input.LastAsOfTime),
		strings.TrimSpace(input.LastRefreshedAt),
		strings.TrimSpace(input.WedLastAsOfTime),
		strings.TrimSpace(input.WedLastRefreshedAt),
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
		w2FrozenInt        int
		w3FrozenInt        int
		window3JSON        string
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
		&matchedJSON,
		&w2FrozenInt,
		&w3FrozenInt,
		&window3JSON,
		&detail.LastAsOfTime,
		&detail.LastRefreshedAt,
		&detail.WedLastAsOfTime,
		&detail.WedLastRefreshedAt,
		&detail.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	detail.DataSource = nullStringPtr(dataSource)
	detail.WedDate = inferWednesdayFromTuesday(detail.TueDate, detail.WedDate)
	detail.Window2Frozen = w2FrozenInt != 0
	detail.Window3Frozen = w3FrozenInt != 0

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
	window3, err := unmarshalMapSlice(window3JSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal tuesday_run %d window3: %w", detail.ID, err)
	}

	detail.Stats = stats
	detail.AvailableWeeks = availableWeeks
	detail.CandidatePool = candidates
	detail.MatchedPool = matched
	detail.Window3Pool = window3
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

// UpdateTuesdayMatched updates only the Window 2 dynamic match snapshot during Tuesday trading
// while keeping the frozen Monday candidate pool immutable.
func (d *DB) UpdateTuesdayMatched(
	ctx context.Context,
	runID int64,
	matchedPool []map[string]any,
	asOfTime string,
	refreshedAt string,
) error {
	_, _, err := d.UpdateTuesdayWindow2(ctx, runID, matchedPool, false, asOfTime, refreshedAt)
	return err
}

// UpdateTuesdayWindow2 updates Window 2 (matched_json) during Tuesday trading or freezes it at
// Tuesday close. Once window2_frozen == 1 in SQLite, Window 2 membership is permanently frozen
// against Tuesday turnover recalculation, and any stock already moved to Window 3 is excluded.
func (d *DB) UpdateTuesdayWindow2(
	ctx context.Context,
	runID int64,
	matchedPool []map[string]any,
	freezeWindow2 bool,
	asOfTime string,
	refreshedAt string,
) ([]map[string]any, bool, error) {
	var (
		finalMatched []map[string]any
		finalFrozen  bool
	)
	err := d.withTx(ctx, fmt.Sprintf("update tuesday window2 %d", runID), func(tx *sql.Tx) error {
		var (
			curMatchedJSON string
			curWindow3JSON string
			w2FrozenInt    int
		)
		err := tx.QueryRowContext(
			ctx,
			`SELECT matched_json, window3_json, window2_frozen FROM tuesday_runs WHERE id = ?`,
			runID,
		).Scan(&curMatchedJSON, &curWindow3JSON, &w2FrozenInt)
		if err != nil {
			return err
		}
		window3Rows, err := unmarshalMapSlice(curWindow3JSON)
		if err != nil {
			return err
		}
		_, w3Codes := dedupRowsByCode(window3Rows)

		if w2FrozenInt != 0 {
			// Window 2 is already frozen after Tuesday close; do not overwrite membership.
			curMatched, err := unmarshalMapSlice(curMatchedJSON)
			if err != nil {
				return err
			}
			finalMatched = excludeCodesFromRows(curMatched, w3Codes)
			finalFrozen = true
			return nil
		}

		finalMatched = excludeCodesFromRows(matchedPool, w3Codes)
		finalFrozen = freezeWindow2
		matchedJSON, err := marshalCleanMapSlice(finalMatched)
		if err != nil {
			return fmt.Errorf("marshal tuesday matched_pool: %w", err)
		}

		_, err = tx.ExecContext(
			ctx,
			`UPDATE tuesday_runs
			 SET matched_json = ?,
			     window2_frozen = ?,
			     last_as_of_time = ?,
			     last_refreshed_at = ?,
			     stats_json = json_set(stats_json, '$.matched_count', ?, '$.window3_count', ?)
			 WHERE id = ?`,
			matchedJSON,
			boolToSQLInt(finalFrozen),
			strings.TrimSpace(asOfTime),
			strings.TrimSpace(refreshedAt),
			len(finalMatched),
			len(w3Codes),
			runID,
		)
		return err
	})
	if err != nil {
		return nil, false, fmt.Errorf("update tuesday_run %d window2: %w", runID, err)
	}
	return finalMatched, finalFrozen, nil
}

// SyncTuesdayWindow2QFQHigh updates ONLY the QFQ tue_high field on stocks currently remaining
// in Window 2 (e.g. to align forward-adjustment basis on Wednesday morning after ex-dividend)
// without ever adding, restoring, or removing stocks in Window 2.
func (d *DB) SyncTuesdayWindow2QFQHigh(
	ctx context.Context,
	runID int64,
	qfqTueHighByCode map[string]float64,
	qfqDate string,
) ([]map[string]any, error) {
	if len(qfqTueHighByCode) == 0 {
		detail, err := d.GetTuesdayRun(ctx, runID)
		if err != nil || detail == nil {
			return nil, err
		}
		return detail.MatchedPool, nil
	}

	var updated []map[string]any
	err := d.withTx(ctx, fmt.Sprintf("sync tuesday window2 qfq high %d", runID), func(tx *sql.Tx) error {
		var (
			curMatchedJSON string
			curWindow3JSON string
		)
		if err := tx.QueryRowContext(
			ctx,
			`SELECT matched_json, window3_json FROM tuesday_runs WHERE id = ?`,
			runID,
		).Scan(&curMatchedJSON, &curWindow3JSON); err != nil {
			return err
		}
		curMatched, err := unmarshalMapSlice(curMatchedJSON)
		if err != nil {
			return err
		}
		curW3, err := unmarshalMapSlice(curWindow3JSON)
		if err != nil {
			return err
		}
		_, w3Codes := dedupRowsByCode(curW3)
		remaining := excludeCodesFromRows(curMatched, w3Codes)

		for _, row := range remaining {
			code := rowCodeKey(row)
			if h, ok := qfqTueHighByCode[code]; ok && h > 0 {
				row["tue_high"] = roundHalfToEven(h, 2)
				if strings.TrimSpace(qfqDate) != "" {
					row["tue_high_qfq_date"] = strings.TrimSpace(qfqDate)
				}
			}
		}
		matchedJSON, err := marshalCleanMapSlice(remaining)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE tuesday_runs SET matched_json = ? WHERE id = ?`,
			matchedJSON,
			runID,
		); err != nil {
			return err
		}
		updated = remaining
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("sync tuesday_run %d window2 qfq high: %w", runID, err)
	}
	return updated, nil
}

// ApplyTuesdayWindow3Transfer atomically transfers triggered stocks (wed_high > tue_high)
// from Window 2 into Window 3 within a single SQLite transaction:
//  1. Deduplicates Window 3 by stock code; already-transferred codes are never duplicated.
//  2. Removes all Window 3 codes from Window 2 in the exact same transaction so a stock
//     can never exist in both windows or be written back into Window 2 on subsequent refreshes.
//  3. Once window3_frozen == 1 (after Wednesday close), halts any further transfers.
func (d *DB) ApplyTuesdayWindow3Transfer(
	ctx context.Context,
	runID int64,
	remainingLiveFields map[string]map[string]any,
	triggeredItems []map[string]any,
	existingW3LiveFields map[string]map[string]any,
	freezeWindow3 bool,
	wedAsOfTime string,
	wedRefreshedAt string,
) (remainingWindow2 []map[string]any, nextWindow3 []map[string]any, w3Frozen bool, err error) {
	err = d.withTx(ctx, fmt.Sprintf("transfer tuesday window3 %d", runID), func(tx *sql.Tx) error {
		var (
			curMatchedJSON string
			curWindow3JSON string
			w3FrozenInt    int
		)
		if scanErr := tx.QueryRowContext(
			ctx,
			`SELECT matched_json, window3_json, window3_frozen FROM tuesday_runs WHERE id = ?`,
			runID,
		).Scan(&curMatchedJSON, &curWindow3JSON, &w3FrozenInt); scanErr != nil {
			return scanErr
		}

		curMatched, uErr1 := unmarshalMapSlice(curMatchedJSON)
		if uErr1 != nil {
			return uErr1
		}
		curW3, uErr2 := unmarshalMapSlice(curWindow3JSON)
		if uErr2 != nil {
			return uErr2
		}

		dedupW3, w3Codes := dedupRowsByCode(curW3)
		if w3FrozenInt != 0 {
			remainingWindow2 = excludeCodesFromRows(curMatched, w3Codes)
			nextWindow3 = dedupW3
			w3Frozen = true
			return nil
		}

		// Optionally refresh live display quotes on already-transferred Window 3 items
		// without ever removing them or overwriting their initial trigger_time.
		for _, row := range dedupW3 {
			code := rowCodeKey(row)
			if patch, ok := existingW3LiveFields[code]; ok {
				origTrigger, hasOrigTrigger := row["trigger_time"]
				maps.Copy(row, patch)
				if hasOrigTrigger && origTrigger != nil && origTrigger != "" {
					row["trigger_time"] = origTrigger
				}
			}
		}

		// Build lookup of current Window 2 codes so ONLY stocks genuinely remaining in Window 2
		// can newly transfer into Window 3.
		curMatchedByCode := make(map[string]map[string]any, len(curMatched))
		for _, row := range curMatched {
			code := rowCodeKey(row)
			if code == "" {
				continue
			}
			if _, inW3 := w3Codes[code]; inW3 {
				continue
			}
			if _, dup := curMatchedByCode[code]; !dup {
				curMatchedByCode[code] = row
			}
		}

		for _, item := range triggeredItems {
			code := rowCodeKey(item)
			if code == "" {
				continue
			}
			if _, already := w3Codes[code]; already {
				continue
			}
			if _, stillInW2 := curMatchedByCode[code]; !stillInW2 {
				continue
			}
			cloned := make(map[string]any, len(item))
			maps.Copy(cloned, item)
			dedupW3 = append(dedupW3, cloned)
			w3Codes[code] = struct{}{}
		}

		remaining := excludeCodesFromRows(curMatched, w3Codes)
		for _, row := range remaining {
			code := rowCodeKey(row)
			if patch, ok := remainingLiveFields[code]; ok {
				maps.Copy(row, patch)
			}
		}

		matchedJSON, mErr1 := marshalCleanMapSlice(remaining)
		if mErr1 != nil {
			return fmt.Errorf("marshal remaining matched_pool: %w", mErr1)
		}
		window3JSON, mErr2 := marshalCleanMapSlice(dedupW3)
		if mErr2 != nil {
			return fmt.Errorf("marshal window3_pool: %w", mErr2)
		}

		w3Frozen = freezeWindow3
		if _, execErr := tx.ExecContext(
			ctx,
			`UPDATE tuesday_runs
			 SET matched_json = ?,
			     window3_json = ?,
			     window2_frozen = 1,
			     window3_frozen = ?,
			     wed_last_as_of_time = ?,
			     wed_last_refreshed_at = ?,
			     stats_json = json_set(stats_json, '$.matched_count', ?, '$.window3_count', ?)
			 WHERE id = ?`,
			matchedJSON,
			window3JSON,
			boolToSQLInt(w3Frozen),
			strings.TrimSpace(wedAsOfTime),
			strings.TrimSpace(wedRefreshedAt),
			len(remaining),
			len(dedupW3),
			runID,
		); execErr != nil {
			return execErr
		}

		remainingWindow2 = remaining
		nextWindow3 = dedupW3
		return nil
	})
	if err != nil {
		return nil, nil, false, fmt.Errorf("transfer tuesday_run %d window3: %w", runID, err)
	}
	return remainingWindow2, nextWindow3, w3Frozen, nil
}

// ListTuesdayRuns returns lightweight history summaries ordered by id DESC.
func (d *DB) ListTuesdayRuns(ctx context.Context, limit int) ([]TuesdayRunSummary, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := d.Read.QueryContext(
		ctx,
		`SELECT
			id, week_monday, prev_trade_date, mon_date, tue_date, wed_date, top_n,
			data_source, duration_sec, frozen_at,
			COALESCE(CAST(json_extract(stats_json, '$.monday_top_count') AS INTEGER), 0) AS monday_top_count,
			COALESCE(json_array_length(candidates_json), 0) AS candidate_count,
			COALESCE(json_array_length(matched_json), 0) AS matched_count,
			COALESCE(json_array_length(window3_json), 0) AS window3_count,
			window2_frozen, window3_frozen,
			last_as_of_time, last_refreshed_at,
			wed_last_as_of_time, wed_last_refreshed_at, created_at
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
			item        TuesdayRunSummary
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
			&item.MondayTopCount,
			&item.CandidateCount,
			&item.MatchedCount,
			&item.Window3Count,
			&w2FrozenInt,
			&w3FrozenInt,
			&item.LastAsOfTime,
			&item.LastRefreshedAt,
			&item.WedLastAsOfTime,
			&item.WedLastRefreshedAt,
			&item.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan tuesday_run summary: %w", err)
		}
		item.DataSource = nullStringPtr(dataSource)
		item.WedDate = inferWednesdayFromTuesday(item.TueDate, item.WedDate)
		item.Window2Frozen = w2FrozenInt != 0
		item.Window3Frozen = w3FrozenInt != 0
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
