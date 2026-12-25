package screener

import (
	"context"
	"sort"
	"strings"
)

func newKlineStats(total int) map[string]int {
	return map[string]int{
		"total":                total,
		"kline_tx":             0,
		"kline_em":             0,
		"kline_cache":          0,
		"kline_fail":           0,
		"drop_kline_short":     0,
		"drop_avg_amount":      0,
		"drop_ma_align":        0,
		"drop_52w_pos":         0,
		"drop_perf_neg":        0,
		"drop_sma_slope":       0,
		"drop_ma_chop":         0,
		"drop_rel_vol":         0,
		"drop_trend_base":      0,
		"drop_vcp_contraction": 0,
		"drop_pocket_vol":      0,
		"drop_n_pillar":        0,
		"drop_n_pullback":      0,
		"drop_ep_signal":       0,
		"drop_weekly_base":     0,
		"drop_weekly_breakout": 0,
		"drop_chart_quality":   0,
		"kept":                 0,
	}
}

func computePatternCounts(results []map[string]any) []PatternCount {
	if len(results) == 0 {
		return []PatternCount{}
	}
	counts := make(map[string]int)
	for _, row := range results {
		tag, _ := row["pattern_tag"].(string)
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

func sortAndTrimResults(rows []map[string]any, sortKey string, top int) []map[string]any {
	if sortKey == "" {
		return sortAndTrimResultsMulti(rows, nil, top)
	}
	return sortAndTrimResultsMulti(rows, []string{sortKey}, top)
}

func classifyKlineSource(source string) string {
	s := strings.ToLower(strings.TrimSpace(source))
	switch {
	case s == "cache", strings.Contains(s, "cache"), strings.Contains(s, "缓存"):
		return "kline_cache"
	case s == "em", strings.Contains(s, "eastmoney"), strings.Contains(s, "东财"), strings.Contains(s, "东方财富"):
		return "kline_em"
	default:
		return "kline_tx"
	}
}

func normalizeWorkers(w int) int {
	if w <= 0 {
		return DefaultWorkers
	}
	if w > MaxWorkers {
		return MaxWorkers
	}
	return w
}

// RunAShareSingle executes a single registered A-share strategy end-to-end using provider.
func RunAShareSingle(
	ctx context.Context,
	provider MarketProvider,
	params AShareParams,
	emit ProgressFunc,
) (*RunOutput, error) {
	if params.Strategy == "" {
		params.Strategy = DefaultStrategy
	}
	var batchEmit BatchProgressFunc
	if emit != nil {
		batchEmit = func(stage string, progress float64, done, total, kept int, logLine string, _ map[string]int) {
			emit(stage, progress, done, total, kept, logLine)
		}
	}
	out, err := RunAShareBatch(ctx, provider, []string{params.Strategy}, params, batchEmit)
	if err != nil {
		return nil, err
	}
	return &out.Runs[0], nil
}

// RunUSSingle executes a single registered US strategy end-to-end using provider.
func RunUSSingle(
	ctx context.Context,
	provider MarketProvider,
	params USParams,
	emit ProgressFunc,
) (*RunOutput, error) {
	if params.Strategy == "" {
		params.Strategy = DefaultStrategy
	}
	var batchEmit BatchProgressFunc
	if emit != nil {
		batchEmit = func(stage string, progress float64, done, total, kept int, logLine string, _ map[string]int) {
			emit(stage, progress, done, total, kept, logLine)
		}
	}
	out, err := RunUSBatch(ctx, provider, []string{params.Strategy}, params, batchEmit)
	if err != nil {
		return nil, err
	}
	return &out.Runs[0], nil
}
