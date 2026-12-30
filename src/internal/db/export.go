package db

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

const utf8BOM = "\xef\xbb\xbf"

type appearanceCSVField struct {
	jsonKey string
	csvCol  string
}

var appearanceCSVFields = []appearanceCSVField{
	{jsonKey: "days_30d", csvCol: "appear_days_30d"},
	{jsonKey: "observed_days_30d", csvCol: "appear_observed_days_30d"},
	{jsonKey: "strategy_hits_30d", csvCol: "appear_strategy_hits_30d"},
	{jsonKey: "distinct_strategies_30d", csvCol: "appear_distinct_strategies_30d"},
	{jsonKey: "streak_days", csvCol: "appear_streak_days"},
}

var preferredCSVLeadCols = []string{
	"code",
	"symbol",
	"name",
	"pattern_tag",
	"close",
	"change_pct",
	"rs_score",
}

var wednesdayCSVFields = []string{
	"code",
	"name",
	"board",
	"close",
	"change_pct",
	"mon_amount_rank",
	"prev_high",
	"mon_high",
	"mon_amount",
	"tue_amount",
	"wed_amount",
	"tue_vs_mon_ratio",
	"wed_vs_mon_ratio",
	"mon_change_pct",
	"tue_change_pct",
	"wed_change_pct",
	"mcap_yi",
}

var tuesdayCandidateCSVFields = []string{
	"code",
	"name",
	"board",
	"industry",
	"core_themes",
	"user_themes",
	"mon_amount_rank",
	"mon_close",
	"mon_change_pct",
	"mon_high",
	"prev_high",
	"high_diff_pct",
	"mon_amount",
	"mcap_yi",
	"prev_trade_date",
	"mon_date",
	"tue_date",
	"wed_date",
}

var tuesdayMatchedCSVFields = []string{
	"code",
	"name",
	"board",
	"industry",
	"core_themes",
	"user_themes",
	"as_of_time",
	"tue_price",
	"tue_change_pct",
	"tue_high",
	"tue_cum_amount",
	"mon_amount",
	"tue_vs_mon_full_ratio",
	"diff_amount",
	"mon_amount_rank",
	"mon_high",
	"prev_high",
	"mcap_yi",
}

var tuesdayWindow3CSVFields = []string{
	"code",
	"name",
	"board",
	"industry",
	"core_themes",
	"user_themes",
	"trigger_time",
	"as_of_time",
	"wed_price",
	"wed_change_pct",
	"wed_high",
	"tue_high",
	"high_breakout_pct",
	"wed_amount",
	"tue_cum_amount",
	"mon_amount",
	"mon_amount_rank",
	"mcap_yi",
}

var wednesdayCandidateCSVFields = []string{
	"code",
	"name",
	"board",
	"industry",
	"core_themes",
	"user_themes",
	"mon_amount_rank",
	"mon_close",
	"mon_change_pct",
	"mon_high",
	"prev_high",
	"high_diff_pct",
	"mon_amount",
	"tue_amount",
	"mcap_yi",
	"prev_trade_date",
	"mon_date",
	"tue_date",
	"wed_date",
}


func formatCSVCell(v any, joinSlices bool) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return val
	case bool:
		return strconv.FormatBool(val)
	case float64:
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return ""
		}
		return strconv.FormatFloat(val, 'f', -1, 64)
	case float32:
		f := float64(val)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return ""
		}
		return strconv.FormatFloat(f, 'f', -1, 64)
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case int32:
		return strconv.FormatInt(int64(val), 10)
	case json.Number:
		return val.String()
	case []string:
		if joinSlices {
			return strings.Join(val, " | ")
		}
		b, _ := json.Marshal(val)
		return string(b)
	case []any:
		if joinSlices {
			parts := make([]string, len(val))
			for i, item := range val {
				parts[i] = formatCSVCell(item, true)
			}
			return strings.Join(parts, " | ")
		}
		b, _ := json.Marshal(val)
		return string(b)
	case map[string]any, map[string]string:
		b, err := json.Marshal(val)
		if err != nil {
			return fmt.Sprint(val)
		}
		return string(b)
	default:
		return fmt.Sprint(val)
	}
}

func orderedRowKeys(row map[string]any, omit map[string]struct{}) []string {
	leadSet := make(map[string]struct{}, len(preferredCSVLeadCols))
	keys := make([]string, 0, len(row))
	for _, k := range preferredCSVLeadCols {
		leadSet[k] = struct{}{}
		if _, skip := omit[k]; skip {
			continue
		}
		if _, ok := row[k]; ok {
			keys = append(keys, k)
		}
	}
	rest := make([]string, 0, len(row))
	for k := range row {
		if _, skip := omit[k]; skip {
			continue
		}
		if _, isLead := leadSet[k]; isLead {
			continue
		}
		rest = append(rest, k)
	}
	sort.Strings(rest)
	return append(keys, rest...)
}

func formatResultsCSV(rows []map[string]any, omit map[string]struct{}, joinSlices bool) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(utf8BOM)
	if len(rows) == 0 {
		return buf.Bytes(), nil
	}

	fieldOrder := make([]string, 0)
	seen := make(map[string]struct{})
	flatRows := make([]map[string]string, 0, len(rows))

	for _, row := range rows {
		flat := make(map[string]string, len(row)+len(appearanceCSVFields))
		for _, k := range orderedRowKeys(row, omit) {
			joinCol := joinSlices || k == "core_themes" || k == "user_themes"
			flat[k] = formatCSVCell(row[k], joinCol)
			if _, ok := seen[k]; !ok {
				seen[k] = struct{}{}
				fieldOrder = append(fieldOrder, k)
			}
		}
		if appRaw, ok := row["appearance_30d"].(map[string]any); ok {
			for _, af := range appearanceCSVFields {
				flat[af.csvCol] = formatCSVCell(appRaw[af.jsonKey], joinSlices)
				if _, exists := seen[af.csvCol]; !exists {
					seen[af.csvCol] = struct{}{}
					fieldOrder = append(fieldOrder, af.csvCol)
				}
			}
		}
		flatRows = append(flatRows, flat)
	}

	w := csv.NewWriter(&buf)
	if err := w.Write(fieldOrder); err != nil {
		return nil, fmt.Errorf("write csv header: %w", err)
	}
	record := make([]string, len(fieldOrder))
	for _, fr := range flatRows {
		for i, col := range fieldOrder {
			record[i] = fr[col]
		}
		if err := w.Write(record); err != nil {
			return nil, fmt.Errorf("write csv row: %w", err)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, fmt.Errorf("flush csv: %w", err)
	}
	return buf.Bytes(), nil
}

// FormatRunCSV exports a single run's candidates as UTF-8 BOM CSV, flattening appearance_30d.
func FormatRunCSV(detail *RunDetail) ([]byte, error) {
	if detail == nil {
		return []byte(utf8BOM), nil
	}
	omit := map[string]struct{}{
		"appearance_30d": {},
	}
	return formatResultsCSV(detail.Results, omit, false)
}

// FormatBatchCSV exports a batch's resonance results filtered by minHits as UTF-8 BOM CSV,
// joining slice values with " | ", omitting strategy_patterns/appearance_30d, and appending appear_*_30d.
func FormatBatchCSV(detail *BatchDetail, minHits int) ([]byte, error) {
	if detail == nil {
		return []byte(utf8BOM), nil
	}
	if minHits < 1 {
		minHits = 1
	}
	filtered := make([]map[string]any, 0, len(detail.ResonanceResults))
	for _, row := range detail.ResonanceResults {
		mc, _ := toInt(row["match_count"])
		if mc >= minHits {
			filtered = append(filtered, row)
		}
	}
	omit := map[string]struct{}{
		"strategy_patterns": {},
		"appearance_30d":    {},
	}
	return formatResultsCSV(filtered, omit, true)
}

// FormatCodesText formats rows as newline-separated ticker codes (preferring code over symbol),
// with a trailing newline when non-empty.
func FormatCodesText(rows []map[string]any) []byte {
	codes := make([]string, 0, len(rows))
	for _, row := range rows {
		if sym := extractSymbol(row); sym != "" {
			codes = append(codes, sym)
		}
	}
	if len(codes) == 0 {
		return []byte{}
	}
	return []byte(strings.Join(codes, "\n") + "\n")
}

// FormatWednesdayCSV exports Wednesday ("周三见") pool rows as UTF-8 BOM CSV using fixed columns.
func FormatWednesdayCSV(rows []map[string]any) ([]byte, error) {
	return FormatWednesdayPoolCSV(rows, "overlap")
}

// FormatWednesdayPoolCSV exports Wednesday ("周三见") candidate, tuesday, wednesday, or overlap pool rows as UTF-8 BOM CSV.
func FormatWednesdayPoolCSV(rows []map[string]any, pool string) ([]byte, error) {
	fields := wednesdayCSVFields
	if pool == "candidate" {
		fields = wednesdayCandidateCSVFields
	}
	var buf bytes.Buffer
	buf.WriteString(utf8BOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(fields); err != nil {
		return nil, fmt.Errorf("write wednesday csv header: %w", err)
	}
	record := make([]string, len(fields))
	for _, row := range rows {
		for i, col := range fields {
			joinCol := col == "core_themes" || col == "user_themes"
			record[i] = formatCSVCell(row[col], joinCol)
		}
		if err := w.Write(record); err != nil {
			return nil, fmt.Errorf("write wednesday csv row: %w", err)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, fmt.Errorf("flush wednesday csv: %w", err)
	}
	return buf.Bytes(), nil
}

// FormatWednesdayCodes formats Wednesday ("周三见") pool rows as newline-separated codes.
func FormatWednesdayCodes(rows []map[string]any) []byte {
	return FormatCodesText(rows)
}

// FormatTuesdayCSV exports Tuesday ("周二见") candidate, matched, or window3 rows as UTF-8 BOM CSV.
func FormatTuesdayCSV(rows []map[string]any, pool string) ([]byte, error) {
	fields := tuesdayMatchedCSVFields
	switch pool {
	case "candidate":
		fields = tuesdayCandidateCSVFields
	case "window3":
		fields = tuesdayWindow3CSVFields
	}
	var buf bytes.Buffer
	buf.WriteString(utf8BOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(fields); err != nil {
		return nil, fmt.Errorf("write tuesday csv header: %w", err)
	}
	record := make([]string, len(fields))
	for _, row := range rows {
		for i, col := range fields {
			joinCol := col == "core_themes" || col == "user_themes"
			record[i] = formatCSVCell(row[col], joinCol)
		}
		if err := w.Write(record); err != nil {
			return nil, fmt.Errorf("write tuesday csv row: %w", err)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, fmt.Errorf("flush tuesday csv: %w", err)
	}
	return buf.Bytes(), nil
}

// FormatTuesdayCodes formats Tuesday ("周二见") pool rows as newline-separated codes.
func FormatTuesdayCodes(rows []map[string]any) []byte {
	return FormatCodesText(rows)
}

