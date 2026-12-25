package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// WednesdayRunInput specifies fields for persisting a Wednesday ("周三见") run.
type WednesdayRunInput struct {
	WeekMonday     string           `json:"week_monday"`
	MonDate        string           `json:"mon_date"`
	TueDate        string           `json:"tue_date"`
	WedDate        string           `json:"wed_date"`
	DataSource     *string          `json:"data_source"`
	DurationSec    float64          `json:"duration_sec"`
	Stats          map[string]any   `json:"stats"`
	AvailableWeeks []map[string]any `json:"available_weeks"`
	OverlapPool    []map[string]any `json:"overlap_pool"`
	TuesdayPool    []map[string]any `json:"tuesday_pool"`
	WednesdayPool  []map[string]any `json:"wednesday_pool"`
	CreatedAt      string           `json:"created_at"`
}

// WednesdayRunDetail represents a persisted row from wednesday_runs.
type WednesdayRunDetail struct {
	ID             int64            `json:"id"`
	WeekMonday     string           `json:"week_monday"`
	MonDate        string           `json:"mon_date"`
	TueDate        string           `json:"tue_date"`
	WedDate        string           `json:"wed_date"`
	DataSource     *string          `json:"data_source"`
	DurationSec    float64          `json:"duration_sec"`
	Stats          map[string]any   `json:"stats"`
	AvailableWeeks []map[string]any `json:"available_weeks"`
	OverlapPool    []map[string]any `json:"overlap_pool"`
	TuesdayPool    []map[string]any `json:"tuesday_pool"`
	WednesdayPool  []map[string]any `json:"wednesday_pool"`
	CreatedAt      string           `json:"created_at"`
}

const wednesdaySelectCols = `id, week_monday, mon_date, tue_date, wed_date, data_source, duration_sec, stats_json, available_weeks_json, overlap_json, tuesday_json, wednesday_json, created_at`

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

// SaveWednesdayRun persists a Wednesday ("周三见") screening run into wednesday_runs.
func (d *DB) SaveWednesdayRun(ctx context.Context, input WednesdayRunInput) (int64, error) {
	createdAt := strings.TrimSpace(input.CreatedAt)
	if createdAt == "" {
		createdAt = nowISO()
	}

	statsJSON, err := marshalCleanMap(input.Stats)
	if err != nil {
		return 0, fmt.Errorf("marshal wednesday stats: %w", err)
	}
	availableWeeksJSON, err := marshalCleanMapSlice(input.AvailableWeeks)
	if err != nil {
		return 0, fmt.Errorf("marshal wednesday available_weeks: %w", err)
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
			week_monday, mon_date, tue_date, wed_date,
			data_source, duration_sec, stats_json, available_weeks_json,
			overlap_json, tuesday_json, wednesday_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		input.WeekMonday,
		input.MonDate,
		input.TueDate,
		input.WedDate,
		input.DataSource,
		roundHalfToEven(input.DurationSec, 2),
		statsJSON,
		availableWeeksJSON,
		overlapJSON,
		tuesdayJSON,
		wednesdayJSON,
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
		overlapJSON        string
		tuesdayJSON        string
		wednesdayJSON      string
	)
	err := scanner.Scan(
		&detail.ID,
		&detail.WeekMonday,
		&detail.MonDate,
		&detail.TueDate,
		&detail.WedDate,
		&dataSource,
		&detail.DurationSec,
		&statsJSON,
		&availableWeeksJSON,
		&overlapJSON,
		&tuesdayJSON,
		&wednesdayJSON,
		&detail.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	detail.DataSource = nullStringPtr(dataSource)

	stats, err := unmarshalMap(statsJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal wednesday_run %d stats: %w", detail.ID, err)
	}
	availableWeeks, err := unmarshalMapSlice(availableWeeksJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal wednesday_run %d available_weeks: %w", detail.ID, err)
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
