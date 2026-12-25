package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

var defaultStrategyShortNames = map[string]string{
	"stage2":          "Stage 2",
	"livermore":       "Livermore",
	"vcp":             "真·VCP",
	"pocket_pivot":    "口袋支点",
	"n_pullback":      "N字回踩",
	"ep_htf":          "EP / 旗形",
	"weekly_breakout": "周线大底",
}

// FunnelStep describes one stage of a screening funnel.
type FunnelStep struct {
	Name    string `json:"name"`
	Count   int    `json:"count"`
	Dropped int    `json:"dropped"`
	Note    string `json:"note"`
}

// PatternCount aggregates candidate count by pattern_tag.
type PatternCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// RunSummary represents a row from runs without full candidate rows.
type RunSummary struct {
	ID           int64          `json:"id"`
	Market       string         `json:"market"`
	Strategy     string         `json:"strategy"`
	BatchID      *int64         `json:"batch_id"`
	Status       string         `json:"status"`
	Params       map[string]any `json:"params"`
	DataSource   *string        `json:"data_source"`
	ResultCount  int            `json:"result_count"`
	DurationSec  float64        `json:"duration_sec"`
	ErrorMessage *string        `json:"error_message"`
	CreatedAt    string         `json:"created_at"`
}

// RunDetail contains a RunSummary plus parsed stats, funnel, pattern counts, and result rows.
type RunDetail struct {
	RunSummary
	Stats         map[string]any   `json:"stats"`
	FunnelSteps   []FunnelStep     `json:"funnel_steps"`
	PatternCounts []PatternCount   `json:"pattern_counts"`
	Results       []map[string]any `json:"results"`
}

// RunCreateInput specifies fields for inserting a screening run and its results.
type RunCreateInput struct {
	Market        string
	Strategy      string
	BatchID       *int64
	Status        string
	Params        map[string]any
	Stats         map[string]any
	FunnelSteps   []FunnelStep
	PatternCounts []PatternCount
	DataSource    *string
	DurationSec   float64
	Results       []map[string]any
	ErrorMessage  *string
	CreatedAt     string
}

// BatchChildRunBrief summarizes a child run attached to a batch.
type BatchChildRunBrief struct {
	ID           int64   `json:"id"`
	Strategy     string  `json:"strategy"`
	Status       string  `json:"status"`
	ResultCount  int     `json:"result_count"`
	DurationSec  float64 `json:"duration_sec"`
	ErrorMessage *string `json:"error_message"`
}

// BatchSummary represents a row from run_batches plus its child run briefs.
type BatchSummary struct {
	ID               int64                `json:"id"`
	Market           string               `json:"market"`
	Strategies       []string             `json:"strategies"`
	Status           string               `json:"status"`
	Params           map[string]any       `json:"params"`
	DataSource       *string              `json:"data_source"`
	TotalUniqueCount int                  `json:"total_unique_count"`
	ResonanceCount   int                  `json:"resonance_count"`
	DurationSec      float64              `json:"duration_sec"`
	ErrorMessage     *string              `json:"error_message"`
	CreatedAt        string               `json:"created_at"`
	Runs             []BatchChildRunBrief `json:"runs"`
}

// BatchDetail contains a BatchSummary plus child run details and merged resonance rows.
type BatchDetail struct {
	BatchSummary
	RunDetails       []RunDetail      `json:"run_details"`
	ResonanceResults []map[string]any `json:"resonance_results"`
}

// BatchCreateInput specifies fields for atomically inserting a batch and all child runs.
type BatchCreateInput struct {
	Market       string
	Strategies   []string
	Status       string
	Params       map[string]any
	DataSource   *string
	DurationSec  float64
	ErrorMessage *string
	CreatedAt    string
	Runs         []RunCreateInput
}

// CleanJSONValue recursively replaces NaN and Inf floats with nil so JSON encoding never fails.
func CleanJSONValue(v any) any {
	switch val := v.(type) {
	case nil:
		return nil
	case float64:
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return nil
		}
		return val
	case float32:
		f := float64(val)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil
		}
		return val
	case *float64:
		if val == nil || math.IsNaN(*val) || math.IsInf(*val, 0) {
			return nil
		}
		return *val
	case *float32:
		if val == nil {
			return nil
		}
		f := float64(*val)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil
		}
		return *val
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			out[k] = CleanJSONValue(item)
		}
		return out
	case map[string]float64:
		out := make(map[string]any, len(val))
		for k, item := range val {
			out[k] = CleanJSONValue(item)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = CleanJSONValue(item)
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, len(val))
		for i, item := range val {
			if item == nil {
				out[i] = map[string]any{}
				continue
			}
			out[i] = CleanJSONValue(item).(map[string]any)
		}
		return out
	case []float64:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = CleanJSONValue(item)
		}
		return out
	case []float32:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = CleanJSONValue(item)
		}
		return out
	default:
		return v
	}
}

func nowISO() string {
	return time.Now().Format(time.RFC3339)
}

func roundHalfToEven(v float64, places int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	pow := math.Pow(10, float64(places))
	return math.RoundToEven(v*pow) / pow
}

func marshalCleanMap(m map[string]any) (string, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	cleaned := CleanJSONValue(m)
	b, err := json.Marshal(cleaned)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func marshalCleanStrings(items []string) (string, error) {
	if items == nil {
		items = []string{}
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func unmarshalMap(raw string) (map[string]any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return map[string]any{}, nil
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return nil, err
	}
	if out == nil {
		return map[string]any{}, nil
	}
	return out, nil
}

func unmarshalStrings(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return []string{}, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return nil, err
	}
	if out == nil {
		return []string{}, nil
	}
	return out, nil
}

func extractSymbol(row map[string]any) string {
	if s := strings.TrimSpace(toString(row["code"])); s != "" {
		return s
	}
	return strings.TrimSpace(toString(row["symbol"]))
}

func toString(v any) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case *string:
		if val == nil {
			return ""
		}
		return *val
	default:
		return fmt.Sprint(val)
	}
}

func toNullableFloat(v any) any {
	f, ok := toFloat64(v)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return f
}

func toFloat64(v any) (float64, bool) {
	switch val := v.(type) {
	case nil:
		return 0, false
	case float64:
		return val, true
	case float32:
		return float64(val), true
	case *float64:
		if val == nil {
			return 0, false
		}
		return *val, true
	case *float32:
		if val == nil {
			return 0, false
		}
		return float64(*val), true
	case int:
		return float64(val), true
	case int8:
		return float64(val), true
	case int16:
		return float64(val), true
	case int32:
		return float64(val), true
	case int64:
		return float64(val), true
	case uint:
		return float64(val), true
	case uint8:
		return float64(val), true
	case uint16:
		return float64(val), true
	case uint32:
		return float64(val), true
	case uint64:
		return float64(val), true
	case json.Number:
		f, err := val.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func toInt(v any) (int, bool) {
	switch val := v.(type) {
	case int:
		return val, true
	case int64:
		return int(val), true
	case int32:
		return int(val), true
	case float64:
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return 0, false
		}
		return int(val), true
	case float32:
		f := float64(val)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return int(f), true
	case json.Number:
		i, err := val.Int64()
		if err == nil {
			return int(i), true
		}
		f, err := val.Float64()
		if err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return int(f), true
		}
		return 0, false
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(val))
		return i, err == nil
	default:
		return 0, false
	}
}

func strategyShortName(id string) string {
	if s, ok := defaultStrategyShortNames[id]; ok {
		return s
	}
	return id
}

func nullInt64Ptr(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

func nullStringPtr(n sql.NullString) *string {
	if !n.Valid {
		return nil
	}
	v := n.String
	return &v
}

func buildStatsBlob(input RunCreateInput) map[string]any {
	stats := make(map[string]any, len(input.Stats)+2)
	maps.Copy(stats, input.Stats)
	if len(input.FunnelSteps) > 0 {
		stats["funnel_steps"] = input.FunnelSteps
	}
	if len(input.PatternCounts) > 0 {
		stats["pattern_counts"] = input.PatternCounts
	}
	return stats
}

func splitStatsBlob(statsBlob map[string]any, results []map[string]any) (map[string]any, []FunnelStep, []PatternCount) {
	rawStats := make(map[string]any, len(statsBlob))
	for k, v := range statsBlob {
		if k == "funnel_steps" || k == "pattern_counts" {
			continue
		}
		rawStats[k] = v
	}

	funnel := parseFunnelSteps(statsBlob["funnel_steps"])
	patterns := parsePatternCounts(statsBlob["pattern_counts"])
	if len(patterns) == 0 && len(results) > 0 {
		patterns = computePatternCounts(results)
	}
	return rawStats, funnel, patterns
}

func parseFunnelSteps(raw any) []FunnelStep {
	if raw == nil {
		return []FunnelStep{}
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return []FunnelStep{}
	}
	var out []FunnelStep
	if err := json.Unmarshal(b, &out); err != nil || out == nil {
		return []FunnelStep{}
	}
	return out
}

func parsePatternCounts(raw any) []PatternCount {
	if raw == nil {
		return []PatternCount{}
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return []PatternCount{}
	}
	var out []PatternCount
	if err := json.Unmarshal(b, &out); err != nil || out == nil {
		return []PatternCount{}
	}
	return out
}

func computePatternCounts(results []map[string]any) []PatternCount {
	counts := make(map[string]int)
	for _, row := range results {
		tag := strings.TrimSpace(toString(row["pattern_tag"]))
		if tag == "" {
			tag = "未分类"
		}
		counts[tag]++
	}
	out := make([]PatternCount, 0, len(counts))
	for tag, cnt := range counts {
		out = append(out, PatternCount{Tag: tag, Count: cnt})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Tag < out[j].Tag
	})
	return out
}

var reservedResonanceKeys = map[string]struct{}{
	"matched_strategies":     {},
	"matched_strategy_names": {},
	"match_count":            {},
	"total_strategies":       {},
	"strategy_patterns":      {},
	"pattern_tags":           {},
	"best_rank":              {},
}

type resonanceInput struct {
	strategy string
	results  []map[string]any
}

func computeResonanceResults(inputs []resonanceInput) ([]map[string]any, int) {
	totalStrategies := len(inputs)
	mergedByKey := make(map[string]map[string]any)
	order := make([]string, 0)

	for _, run := range inputs {
		sid := run.strategy
		sname := strategyShortName(sid)
		for idx, row := range run.results {
			rank := idx + 1
			rawSym := extractSymbol(row)
			if rawSym == "" {
				continue
			}
			key := strings.ToUpper(rawSym)
			tag := strings.TrimSpace(toString(row["pattern_tag"]))

			existing, ok := mergedByKey[key]
			if !ok {
				entry := make(map[string]any, len(row)+8)
				for k, v := range row {
					entry[k] = CleanJSONValue(v)
				}
				patterns := make(map[string]string)
				tags := []string{}
				if tag != "" {
					patterns[sid] = tag
					tags = append(tags, tag)
				}
				entry["matched_strategies"] = []string{sid}
				entry["matched_strategy_names"] = []string{sname}
				entry["match_count"] = 1
				entry["total_strategies"] = totalStrategies
				entry["strategy_patterns"] = patterns
				entry["pattern_tags"] = tags
				entry["pattern_tag"] = tag
				entry["best_rank"] = rank
				mergedByKey[key] = entry
				order = append(order, key)
				continue
			}

			for k, v := range row {
				if _, reserved := reservedResonanceKeys[k]; reserved {
					continue
				}
				cleaned := CleanJSONValue(v)
				if existing[k] == nil && cleaned != nil {
					existing[k] = cleaned
				}
			}

			matched := existing["matched_strategies"].([]string)
			matchedNames := existing["matched_strategy_names"].([]string)
			if !slices.Contains(matched, sid) {
				matched = append(matched, sid)
				matchedNames = append(matchedNames, sname)
				existing["matched_strategies"] = matched
				existing["matched_strategy_names"] = matchedNames
				existing["match_count"] = len(matched)
			}

			if tag != "" {
				patterns := existing["strategy_patterns"].(map[string]string)
				patterns[sid] = tag
				tags := existing["pattern_tags"].([]string)
				if !slices.Contains(tags, tag) {
					existing["pattern_tags"] = append(tags, tag)
				}
				if strings.TrimSpace(toString(existing["pattern_tag"])) == "" {
					existing["pattern_tag"] = tag
				}
			}

			bestRank, _ := toInt(existing["best_rank"])
			if rank < bestRank {
				existing["best_rank"] = rank
			}
		}
	}

	merged := make([]map[string]any, 0, len(order))
	for _, key := range order {
		merged = append(merged, mergedByKey[key])
	}

	sort.SliceStable(merged, func(i, j int) bool {
		a, b := merged[i], merged[j]
		ma, _ := toInt(a["match_count"])
		mb, _ := toInt(b["match_count"])
		if ma != mb {
			return ma > mb
		}
		rsa, okA := toFloat64(a["rs_score"])
		if !okA {
			rsa = -1e9
		}
		rsb, okB := toFloat64(b["rs_score"])
		if !okB {
			rsb = -1e9
		}
		if rsa != rsb {
			return rsa > rsb
		}
		rva, okA := toFloat64(a["relative_volume_10d"])
		if !okA {
			rva = -1e9
		}
		rvb, okB := toFloat64(b["relative_volume_10d"])
		if !okB {
			rvb = -1e9
		}
		if rva != rvb {
			return rva > rvb
		}
		bra, okA := toInt(a["best_rank"])
		if !okA {
			bra = 999999
		}
		brb, okB := toInt(b["best_rank"])
		if !okB {
			brb = 999999
		}
		return bra < brb
	})

	resonanceCount := 0
	for _, item := range merged {
		if mc, _ := toInt(item["match_count"]); mc >= 2 {
			resonanceCount++
		}
	}
	return merged, resonanceCount
}

func insertRunTx(ctx context.Context, tx *sql.Tx, input RunCreateInput) (int64, error) {
	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = "completed"
	}
	createdAt := strings.TrimSpace(input.CreatedAt)
	if createdAt == "" {
		createdAt = nowISO()
	}

	paramsJSON, err := marshalCleanMap(input.Params)
	if err != nil {
		return 0, fmt.Errorf("marshal params: %w", err)
	}
	statsJSON, err := marshalCleanMap(buildStatsBlob(input))
	if err != nil {
		return 0, fmt.Errorf("marshal stats: %w", err)
	}

	res, err := tx.ExecContext(
		ctx,
		`INSERT INTO runs (
			market, strategy, batch_id, status, params_json, stats_json,
			data_source, result_count, duration_sec, error_message, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		input.Market,
		input.Strategy,
		input.BatchID,
		status,
		paramsJSON,
		statsJSON,
		input.DataSource,
		len(input.Results),
		roundHalfToEven(input.DurationSec, 2),
		input.ErrorMessage,
		createdAt,
	)
	if err != nil {
		return 0, fmt.Errorf("insert run: %w", err)
	}
	runID, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("get run id: %w", err)
	}

	if len(input.Results) > 0 {
		stmt, err := tx.PrepareContext(
			ctx,
			`INSERT INTO run_results (
				run_id, rank, symbol, name, pattern_tag,
				close, change_pct, rs_score, row_json
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		)
		if err != nil {
			return 0, fmt.Errorf("prepare run_results insert: %w", err)
		}
		defer func() { _ = stmt.Close() }()

		for idx, item := range input.Results {
			rowJSON, err := marshalCleanMap(item)
			if err != nil {
				return 0, fmt.Errorf("marshal result row %d: %w", idx+1, err)
			}
			_, err = stmt.ExecContext(
				ctx,
				runID,
				idx+1,
				extractSymbol(item),
				strings.TrimSpace(toString(item["name"])),
				strings.TrimSpace(toString(item["pattern_tag"])),
				toNullableFloat(item["close"]),
				toNullableFloat(item["change_pct"]),
				toNullableFloat(item["rs_score"]),
				rowJSON,
			)
			if err != nil {
				return 0, fmt.Errorf("insert run_result row %d: %w", idx+1, err)
			}
		}
	}
	return runID, nil
}

// CreateRun inserts a screening run and all of its result rows in a single transaction.
func (d *DB) CreateRun(ctx context.Context, input RunCreateInput) (int64, error) {
	tx, err := d.Write.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin create run: %w", err)
	}
	runID, err := insertRunTx(ctx, tx, input)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit create run: %w", err)
	}
	return runID, nil
}

func scanRunSummary(scanner interface{ Scan(dest ...any) error }) (RunSummary, string, error) {
	var (
		s          RunSummary
		batchID    sql.NullInt64
		paramsJSON string
		statsJSON  string
		dataSource sql.NullString
		errMsg     sql.NullString
	)
	err := scanner.Scan(
		&s.ID,
		&s.Market,
		&s.Strategy,
		&batchID,
		&s.Status,
		&paramsJSON,
		&statsJSON,
		&dataSource,
		&s.ResultCount,
		&s.DurationSec,
		&errMsg,
		&s.CreatedAt,
	)
	if err != nil {
		return s, "", err
	}
	s.BatchID = nullInt64Ptr(batchID)
	s.DataSource = nullStringPtr(dataSource)
	s.ErrorMessage = nullStringPtr(errMsg)
	params, err := unmarshalMap(paramsJSON)
	if err != nil {
		return s, "", fmt.Errorf("unmarshal run %d params: %w", s.ID, err)
	}
	s.Params = params
	return s, statsJSON, nil
}

const runSelectCols = `id, market, strategy, batch_id, status, params_json, stats_json, data_source, result_count, duration_sec, error_message, created_at`

// ListRuns returns screening run summaries (both standalone and batch child runs), newest first.
func (d *DB) ListRuns(ctx context.Context, limit int, market string) ([]RunSummary, error) {
	if limit <= 0 {
		limit = 50
	}
	query := "SELECT " + runSelectCols + " FROM runs"
	args := make([]any, 0, 2)
	if strings.TrimSpace(market) != "" {
		query += " WHERE market = ?"
		args = append(args, strings.TrimSpace(market))
	}
	query += " ORDER BY id DESC LIMIT ?"
	args = append(args, limit)

	rows, err := d.Read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := []RunSummary{}
	for rows.Next() {
		s, _, err := scanRunSummary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// GetRunDetail returns full details for a run, or (nil, nil) when not found.
func (d *DB) GetRunDetail(ctx context.Context, runID int64) (*RunDetail, error) {
	row := d.Read.QueryRowContext(
		ctx,
		"SELECT "+runSelectCols+" FROM runs WHERE id = ?",
		runID,
	)
	summary, statsJSON, err := scanRunSummary(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get run %d: %w", runID, err)
	}

	statsBlob, err := unmarshalMap(statsJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal run %d stats: %w", runID, err)
	}

	resRows, err := d.Read.QueryContext(
		ctx,
		"SELECT row_json FROM run_results WHERE run_id = ? ORDER BY rank ASC",
		runID,
	)
	if err != nil {
		return nil, fmt.Errorf("query run_results for run %d: %w", runID, err)
	}
	defer func() { _ = resRows.Close() }()

	results := []map[string]any{}
	for resRows.Next() {
		var raw string
		if err := resRows.Scan(&raw); err != nil {
			return nil, err
		}
		item, err := unmarshalMap(raw)
		if err != nil {
			return nil, fmt.Errorf("unmarshal run_result for run %d: %w", runID, err)
		}
		results = append(results, item)
	}
	if err := resRows.Err(); err != nil {
		return nil, err
	}

	rawStats, funnelSteps, patternCounts := splitStatsBlob(statsBlob, results)
	return &RunDetail{
		RunSummary:    summary,
		Stats:         rawStats,
		FunnelSteps:   funnelSteps,
		PatternCounts: patternCounts,
		Results:       results,
	}, nil
}

// DeleteRun deletes a run (cascading run_results) and updates or removes its parent batch if any.
func (d *DB) DeleteRun(ctx context.Context, runID int64) (bool, error) {
	tx, err := d.Write.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin delete run: %w", err)
	}

	var batchID sql.NullInt64
	err = tx.QueryRowContext(ctx, "SELECT batch_id FROM runs WHERE id = ?", runID).Scan(&batchID)
	if errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		return false, nil
	}
	if err != nil {
		_ = tx.Rollback()
		return false, fmt.Errorf("lookup run %d: %w", runID, err)
	}

	if _, err := tx.ExecContext(ctx, "DELETE FROM runs WHERE id = ?", runID); err != nil {
		_ = tx.Rollback()
		return false, fmt.Errorf("delete run %d: %w", runID, err)
	}

	if batchID.Valid {
		bid := batchID.Int64
		rows, err := tx.QueryContext(ctx, "SELECT id, strategy FROM runs WHERE batch_id = ? ORDER BY id ASC", bid)
		if err != nil {
			_ = tx.Rollback()
			return false, fmt.Errorf("query sibling runs for batch %d: %w", bid, err)
		}
		type sib struct {
			id       int64
			strategy string
		}
		var siblings []sib
		for rows.Next() {
			var s sib
			if err := rows.Scan(&s.id, &s.strategy); err != nil {
				_ = rows.Close()
				_ = tx.Rollback()
				return false, err
			}
			siblings = append(siblings, s)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			_ = tx.Rollback()
			return false, err
		}
		_ = rows.Close()

		if len(siblings) == 0 {
			if _, err := tx.ExecContext(ctx, "DELETE FROM run_batches WHERE id = ?", bid); err != nil {
				_ = tx.Rollback()
				return false, fmt.Errorf("delete empty batch %d: %w", bid, err)
			}
		} else {
			placeholders := make([]string, len(siblings))
			args := make([]any, len(siblings))
			byRun := make(map[int64][]map[string]any, len(siblings))
			strategies := make([]string, len(siblings))
			for i, s := range siblings {
				placeholders[i] = "?"
				args[i] = s.id
				byRun[s.id] = []map[string]any{}
				strategies[i] = s.strategy
			}
			resRows, err := tx.QueryContext(
				ctx,
				fmt.Sprintf("SELECT run_id, row_json FROM run_results WHERE run_id IN (%s) ORDER BY run_id ASC, rank ASC", strings.Join(placeholders, ",")),
				args...,
			)
			if err != nil {
				_ = tx.Rollback()
				return false, err
			}
			for resRows.Next() {
				var rid int64
				var raw string
				if err := resRows.Scan(&rid, &raw); err != nil {
					_ = resRows.Close()
					_ = tx.Rollback()
					return false, err
				}
				item, err := unmarshalMap(raw)
				if err != nil {
					_ = resRows.Close()
					_ = tx.Rollback()
					return false, err
				}
				byRun[rid] = append(byRun[rid], item)
			}
			if err := resRows.Err(); err != nil {
				_ = resRows.Close()
				_ = tx.Rollback()
				return false, err
			}
			_ = resRows.Close()

			resInputs := make([]resonanceInput, len(siblings))
			for i, s := range siblings {
				resInputs[i] = resonanceInput{strategy: s.strategy, results: byRun[s.id]}
			}
			merged, resonanceCount := computeResonanceResults(resInputs)
			stratJSON, err := marshalCleanStrings(strategies)
			if err != nil {
				_ = tx.Rollback()
				return false, err
			}
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE run_batches SET strategies_json = ?, total_unique_count = ?, resonance_count = ? WHERE id = ?`,
				stratJSON,
				len(merged),
				resonanceCount,
				bid,
			); err != nil {
				_ = tx.Rollback()
				return false, fmt.Errorf("update batch %d after run delete: %w", bid, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit delete run %d: %w", runID, err)
	}
	return true, nil
}

// CreateBatch atomically inserts a multi-strategy batch and all child runs with resonance counts.
func (d *DB) CreateBatch(ctx context.Context, input BatchCreateInput) (int64, []int64, error) {
	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = "completed"
	}
	createdAt := strings.TrimSpace(input.CreatedAt)
	if createdAt == "" {
		createdAt = nowISO()
	}

	resInputs := make([]resonanceInput, len(input.Runs))
	for i, r := range input.Runs {
		resInputs[i] = resonanceInput{strategy: r.Strategy, results: r.Results}
	}
	merged, resonanceCount := computeResonanceResults(resInputs)

	strategies := input.Strategies
	if strategies == nil {
		strategies = []string{}
	}
	stratJSON, err := marshalCleanStrings(strategies)
	if err != nil {
		return 0, nil, fmt.Errorf("marshal strategies: %w", err)
	}
	paramsJSON, err := marshalCleanMap(input.Params)
	if err != nil {
		return 0, nil, fmt.Errorf("marshal batch params: %w", err)
	}

	tx, err := d.Write.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, fmt.Errorf("begin create batch: %w", err)
	}

	res, err := tx.ExecContext(
		ctx,
		`INSERT INTO run_batches (
			market, strategies_json, status, params_json, data_source,
			total_unique_count, resonance_count, duration_sec, error_message, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		input.Market,
		stratJSON,
		status,
		paramsJSON,
		input.DataSource,
		len(merged),
		resonanceCount,
		roundHalfToEven(input.DurationSec, 2),
		input.ErrorMessage,
		createdAt,
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, nil, fmt.Errorf("insert run_batch: %w", err)
	}
	batchID, err := res.LastInsertId()
	if err != nil {
		_ = tx.Rollback()
		return 0, nil, fmt.Errorf("get batch id: %w", err)
	}

	runIDs := make([]int64, 0, len(input.Runs))
	for i, child := range input.Runs {
		childCopy := child
		childCopy.BatchID = &batchID
		if strings.TrimSpace(childCopy.Market) == "" {
			childCopy.Market = input.Market
		}
		if strings.TrimSpace(childCopy.Status) == "" {
			childCopy.Status = "completed"
		}
		if childCopy.DataSource == nil {
			childCopy.DataSource = input.DataSource
		}
		if childCopy.DurationSec == 0 {
			childCopy.DurationSec = input.DurationSec
		}
		if strings.TrimSpace(childCopy.CreatedAt) == "" {
			childCopy.CreatedAt = createdAt
		}
		rid, err := insertRunTx(ctx, tx, childCopy)
		if err != nil {
			_ = tx.Rollback()
			return 0, nil, fmt.Errorf("insert batch child run %d (%s): %w", i, childCopy.Strategy, err)
		}
		runIDs = append(runIDs, rid)
	}

	if err := tx.Commit(); err != nil {
		return 0, nil, fmt.Errorf("commit create batch: %w", err)
	}
	return batchID, runIDs, nil
}

const batchSelectCols = `id, market, strategies_json, status, params_json, data_source, total_unique_count, resonance_count, duration_sec, error_message, created_at`

func scanBatchSummary(scanner interface{ Scan(dest ...any) error }) (BatchSummary, error) {
	var (
		b          BatchSummary
		stratJSON  string
		paramsJSON string
		dataSource sql.NullString
		errMsg     sql.NullString
	)
	err := scanner.Scan(
		&b.ID,
		&b.Market,
		&stratJSON,
		&b.Status,
		&paramsJSON,
		&dataSource,
		&b.TotalUniqueCount,
		&b.ResonanceCount,
		&b.DurationSec,
		&errMsg,
		&b.CreatedAt,
	)
	if err != nil {
		return b, err
	}
	b.DataSource = nullStringPtr(dataSource)
	b.ErrorMessage = nullStringPtr(errMsg)
	strats, err := unmarshalStrings(stratJSON)
	if err != nil {
		return b, fmt.Errorf("unmarshal batch %d strategies: %w", b.ID, err)
	}
	params, err := unmarshalMap(paramsJSON)
	if err != nil {
		return b, fmt.Errorf("unmarshal batch %d params: %w", b.ID, err)
	}
	b.Strategies = strats
	b.Params = params
	b.Runs = []BatchChildRunBrief{}
	return b, nil
}

// ListBatches returns batch summaries including child run briefs, newest first.
func (d *DB) ListBatches(ctx context.Context, limit int, market string) ([]BatchSummary, error) {
	if limit <= 0 {
		limit = 50
	}
	query := "SELECT " + batchSelectCols + " FROM run_batches"
	args := make([]any, 0, 2)
	if strings.TrimSpace(market) != "" {
		query += " WHERE market = ?"
		args = append(args, strings.TrimSpace(market))
	}
	query += " ORDER BY id DESC LIMIT ?"
	args = append(args, limit)

	rows, err := d.Read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list batches: %w", err)
	}
	defer func() { _ = rows.Close() }()

	batches := []BatchSummary{}
	for rows.Next() {
		b, err := scanBatchSummary(rows)
		if err != nil {
			return nil, err
		}
		batches = append(batches, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(batches) == 0 {
		return batches, nil
	}

	placeholders := make([]string, len(batches))
	inArgs := make([]any, len(batches))
	idxByBatch := make(map[int64]int, len(batches))
	for i, b := range batches {
		placeholders[i] = "?"
		inArgs[i] = b.ID
		idxByBatch[b.ID] = i
	}

	childRows, err := d.Read.QueryContext(
		ctx,
		fmt.Sprintf(
			`SELECT id, batch_id, strategy, status, result_count, duration_sec, error_message
			 FROM runs WHERE batch_id IN (%s) ORDER BY id ASC`,
			strings.Join(placeholders, ","),
		),
		inArgs...,
	)
	if err != nil {
		return nil, fmt.Errorf("list batch child runs: %w", err)
	}
	defer func() { _ = childRows.Close() }()

	for childRows.Next() {
		var (
			bid    int64
			brief  BatchChildRunBrief
			errMsg sql.NullString
		)
		if err := childRows.Scan(
			&brief.ID,
			&bid,
			&brief.Strategy,
			&brief.Status,
			&brief.ResultCount,
			&brief.DurationSec,
			&errMsg,
		); err != nil {
			return nil, err
		}
		brief.ErrorMessage = nullStringPtr(errMsg)
		if idx, ok := idxByBatch[bid]; ok {
			batches[idx].Runs = append(batches[idx].Runs, brief)
		}
	}
	if err := childRows.Err(); err != nil {
		return nil, err
	}
	return batches, nil
}

// GetBatchDetail returns full details for a batch including child run details and merged
// resonance results, or (nil, nil) when not found.
func (d *DB) GetBatchDetail(ctx context.Context, batchID int64) (*BatchDetail, error) {
	summary, err := scanBatchSummary(d.Read.QueryRowContext(
		ctx,
		"SELECT "+batchSelectCols+" FROM run_batches WHERE id = ?",
		batchID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get batch %d: %w", batchID, err)
	}

	runRows, err := d.Read.QueryContext(
		ctx,
		"SELECT "+runSelectCols+" FROM runs WHERE batch_id = ? ORDER BY id ASC",
		batchID,
	)
	if err != nil {
		return nil, fmt.Errorf("query batch %d runs: %w", batchID, err)
	}
	defer func() { _ = runRows.Close() }()

	type runItem struct {
		summary   RunSummary
		statsJSON string
	}
	rawRuns := []runItem{}
	for runRows.Next() {
		s, statsJSON, err := scanRunSummary(runRows)
		if err != nil {
			return nil, err
		}
		rawRuns = append(rawRuns, runItem{summary: s, statsJSON: statsJSON})
	}
	if err := runRows.Err(); err != nil {
		return nil, err
	}

	resultsByRun := make(map[int64][]map[string]any, len(rawRuns))
	if len(rawRuns) > 0 {
		placeholders := make([]string, len(rawRuns))
		args := make([]any, len(rawRuns))
		for i, r := range rawRuns {
			placeholders[i] = "?"
			args[i] = r.summary.ID
			resultsByRun[r.summary.ID] = []map[string]any{}
		}
		resRows, err := d.Read.QueryContext(
			ctx,
			fmt.Sprintf(
				"SELECT run_id, row_json FROM run_results WHERE run_id IN (%s) ORDER BY run_id ASC, rank ASC",
				strings.Join(placeholders, ","),
			),
			args...,
		)
		if err != nil {
			return nil, fmt.Errorf("query batch %d run_results: %w", batchID, err)
		}
		defer func() { _ = resRows.Close() }()

		for resRows.Next() {
			var rid int64
			var raw string
			if err := resRows.Scan(&rid, &raw); err != nil {
				return nil, err
			}
			item, err := unmarshalMap(raw)
			if err != nil {
				return nil, fmt.Errorf("unmarshal batch %d run %d result: %w", batchID, rid, err)
			}
			resultsByRun[rid] = append(resultsByRun[rid], item)
		}
		if err := resRows.Err(); err != nil {
			return nil, err
		}
	}

	runDetails := make([]RunDetail, 0, len(rawRuns))
	childBriefs := make([]BatchChildRunBrief, 0, len(rawRuns))
	resInputs := make([]resonanceInput, 0, len(rawRuns))
	for _, r := range rawRuns {
		statsBlob, err := unmarshalMap(r.statsJSON)
		if err != nil {
			return nil, fmt.Errorf("unmarshal run %d stats: %w", r.summary.ID, err)
		}
		results := resultsByRun[r.summary.ID]
		if results == nil {
			results = []map[string]any{}
		}
		rawStats, funnel, patterns := splitStatsBlob(statsBlob, results)
		runDetails = append(runDetails, RunDetail{
			RunSummary:    r.summary,
			Stats:         rawStats,
			FunnelSteps:   funnel,
			PatternCounts: patterns,
			Results:       results,
		})
		childBriefs = append(childBriefs, BatchChildRunBrief{
			ID:           r.summary.ID,
			Strategy:     r.summary.Strategy,
			Status:       r.summary.Status,
			ResultCount:  r.summary.ResultCount,
			DurationSec:  r.summary.DurationSec,
			ErrorMessage: r.summary.ErrorMessage,
		})
		resInputs = append(resInputs, resonanceInput{
			strategy: r.summary.Strategy,
			results:  results,
		})
	}

	resonanceResults, resonanceCount := computeResonanceResults(resInputs)
	summary.Runs = childBriefs
	summary.TotalUniqueCount = len(resonanceResults)
	summary.ResonanceCount = resonanceCount

	return &BatchDetail{
		BatchSummary:     summary,
		RunDetails:       runDetails,
		ResonanceResults: resonanceResults,
	}, nil
}

// DeleteBatch removes a batch and cascades deletion to child runs and run_results via foreign keys.
func (d *DB) DeleteBatch(ctx context.Context, batchID int64) (bool, error) {
	res, err := d.Write.ExecContext(ctx, "DELETE FROM run_batches WHERE id = ?", batchID)
	if err != nil {
		return false, fmt.Errorf("delete batch %d: %w", batchID, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func parseISODate(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if len(s) < 10 {
		return "", false
	}
	candidate := s[:10]
	if _, err := time.Parse("2006-01-02", candidate); err != nil {
		return "", false
	}
	return candidate, true
}

// GetObservedTradingDates returns sorted distinct effective dates (ascending) from completed
// runs for the given market, bounded to the latest windowDays dates when windowDays > 0.
// This serves as the observed_fallback calendar when benchmark index history is unavailable.
func (d *DB) GetObservedTradingDates(ctx context.Context, market string, windowDays int) ([]string, error) {
	rows, err := d.Read.QueryContext(
		ctx,
		`SELECT r.id, r.batch_id, substr(r.created_at, 1, 10) AS created_date,
		        MAX(json_extract(rr.row_json, '$.trade_date')) AS max_trade_date
		 FROM runs r
		 LEFT JOIN run_results rr ON rr.run_id = r.id
		 WHERE r.market = ? AND r.status = 'completed'
		 GROUP BY r.id`,
		market,
	)
	if err != nil {
		return nil, fmt.Errorf("query observed trading dates: %w", err)
	}
	defer func() { _ = rows.Close() }()

	type runDateInfo struct {
		batchID     sql.NullInt64
		createdDate string
		tradeDate   string
	}
	runs := []runDateInfo{}
	batchMaxDate := make(map[int64]string)
	for rows.Next() {
		var (
			rid          int64
			bid          sql.NullInt64
			createdDate  sql.NullString
			maxTradeDate sql.NullString
		)
		if err := rows.Scan(&rid, &bid, &createdDate, &maxTradeDate); err != nil {
			return nil, err
		}
		info := runDateInfo{batchID: bid}
		if dStr, ok := parseISODate(createdDate.String); ok {
			info.createdDate = dStr
		}
		if dStr, ok := parseISODate(maxTradeDate.String); ok {
			info.tradeDate = dStr
			if bid.Valid {
				if prev := batchMaxDate[bid.Int64]; dStr > prev {
					batchMaxDate[bid.Int64] = dStr
				}
			}
		}
		runs = append(runs, info)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	dateSet := make(map[string]struct{}, len(runs))
	for _, r := range runs {
		eff := r.tradeDate
		if eff == "" && r.batchID.Valid {
			eff = batchMaxDate[r.batchID.Int64]
		}
		if eff == "" {
			eff = r.createdDate
		}
		if eff != "" {
			dateSet[eff] = struct{}{}
		}
	}

	dates := make([]string, 0, len(dateSet))
	for dt := range dateSet {
		dates = append(dates, dt)
	}
	sort.Strings(dates)

	if windowDays > 0 && len(dates) > windowDays {
		dates = dates[len(dates)-windowDays:]
	}
	return dates, nil
}
