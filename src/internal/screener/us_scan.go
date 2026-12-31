package screener

import (
	"fmt"
	"strings"
)

// USScanFilter represents one declarative TradingView scanner filter clause.
type USScanFilter struct {
	Left      string
	Operation string
	Right     any
}

// USScanQuery represents a declarative TradingView America Scanner query constructed by a strategy.
type USScanQuery struct {
	Filters   []USScanFilter
	SortBy    string
	SortOrder string
	Limit     int
}

// IsBlacklistedUSSymbol reports whether ticker (TradingView style, e.g. "AAPL") is in the QQQM overlap blacklist.
func IsBlacklistedUSSymbol(ticker string) bool {
	return BlacklistedUSSymbols[strings.ToUpper(strings.TrimSpace(ticker))]
}

// CalcStopLoss7Pct computes the 7% protective stop-loss price using banker's rounding (half-to-even).
func CalcStopLoss7Pct(closePrice float64) float64 {
	return RoundHalfEven(closePrice*0.93, 2)
}

func usBaseScanFilters() []USScanFilter {
	return []USScanFilter{
		{Left: "exchange", Operation: "in_range", Right: []string{"NYSE", "NASDAQ"}},
		{Left: "close", Operation: "greater", Right: 10},
		{Left: "average_volume_30d_calc", Operation: "greater", Right: 300000},
	}
}

func buildSingleUSScanQuery(strategy string, limit int) (USScanQuery, error) {
	var filters []USScanFilter
	var sortBy string

	switch strategy {
	case "stage2":
		filters = append(usBaseScanFilters(),
			USScanFilter{Left: "market_cap_basic", Operation: "greater", Right: 2_000_000_000},
			USScanFilter{Left: "close", Operation: "greater", Right: "SMA50"},
			USScanFilter{Left: "SMA10", Operation: "greater", Right: "SMA50"},
			USScanFilter{Left: "SMA50", Operation: "greater", Right: "SMA150"},
			USScanFilter{Left: "SMA150", Operation: "greater", Right: "SMA200"},
			USScanFilter{Left: "Perf.6M", Operation: "greater", Right: 0},
			USScanFilter{Left: "Perf.Y", Operation: "greater", Right: 0},
		)
		sortBy = "Perf.6M"
	case "livermore":
		filters = []USScanFilter{
			{Left: "exchange", Operation: "in_range", Right: []string{"NYSE", "NASDAQ"}},
			{Left: "close", Operation: "greater", Right: 10},
			{Left: "average_volume_30d_calc", Operation: "greater", Right: 500000},
			{Left: "market_cap_basic", Operation: "greater", Right: 2_000_000_000},
			{Left: "close", Operation: "greater", Right: "SMA50"},
			{Left: "SMA50", Operation: "greater", Right: "SMA200"},
			{Left: "relative_volume_10d_calc", Operation: "greater", Right: 1.5},
		}
		sortBy = "relative_volume_10d_calc"
	case "vcp":
		filters = append(usBaseScanFilters(),
			USScanFilter{Left: "market_cap_basic", Operation: "greater", Right: 2_000_000_000},
			USScanFilter{Left: "close", Operation: "greater", Right: "SMA50"},
			USScanFilter{Left: "SMA50", Operation: "greater", Right: "SMA150"},
			USScanFilter{Left: "SMA150", Operation: "greater", Right: "SMA200"},
			USScanFilter{Left: "Perf.6M", Operation: "greater", Right: 0},
		)
		sortBy = "Perf.3M"
	case "pocket_pivot":
		filters = append(usBaseScanFilters(),
			USScanFilter{Left: "market_cap_basic", Operation: "greater", Right: 2_000_000_000},
			USScanFilter{Left: "close", Operation: "greater", Right: "SMA50"},
			USScanFilter{Left: "close", Operation: "greater", Right: "SMA200"},
			USScanFilter{Left: "change", Operation: "in_range", Right: []float64{1.0, 15.0}},
			USScanFilter{Left: "relative_volume_10d_calc", Operation: "greater", Right: 0.8},
		)
		sortBy = "relative_volume_10d_calc"
	case "n_pullback":
		filters = append(usBaseScanFilters(),
			USScanFilter{Left: "market_cap_basic", Operation: "greater", Right: 2_000_000_000},
			USScanFilter{Left: "close", Operation: "greater", Right: "SMA50"},
			USScanFilter{Left: "SMA50", Operation: "greater", Right: "SMA200"},
			USScanFilter{Left: "Perf.1M", Operation: "greater", Right: 2},
			USScanFilter{Left: "change", Operation: "in_range", Right: []float64{-3.0, 9.0}},
		)
		sortBy = "Perf.1M"
	case "ep_htf_fresh":
		filters = append(usBaseScanFilters(),
			USScanFilter{Left: "market_cap_basic", Operation: "greater", Right: 1_000_000_000},
			USScanFilter{Left: "close", Operation: "greater", Right: "SMA50"},
			USScanFilter{Left: "change", Operation: "greater", Right: 5.5},
			USScanFilter{Left: "relative_volume_10d_calc", Operation: "greater", Right: 1.8},
		)
		sortBy = "change"
	case "ep_htf":
		filters = append(usBaseScanFilters(),
			USScanFilter{Left: "market_cap_basic", Operation: "greater", Right: 1_000_000_000},
			USScanFilter{Left: "close", Operation: "greater", Right: "SMA50"},
			USScanFilter{Left: "Perf.1M", Operation: "greater", Right: 8},
			USScanFilter{Left: "change", Operation: "greater", Right: -3.5},
		)
		sortBy = "Perf.1M"
	case "weekly_breakout":
		filters = append(usBaseScanFilters(),
			USScanFilter{Left: "market_cap_basic", Operation: "greater", Right: 2_000_000_000},
			USScanFilter{Left: "close", Operation: "greater", Right: "SMA50"},
			USScanFilter{Left: "close", Operation: "greater", Right: "SMA200"},
			USScanFilter{Left: "Perf.1M", Operation: "greater", Right: 0},
			USScanFilter{Left: "Perf.6M", Operation: "greater", Right: -15},
			USScanFilter{Left: "Perf.6M", Operation: "less", Right: 85},
		)
		sortBy = "relative_volume_10d_calc"
	default:
		return USScanQuery{}, fmt.Errorf("不支持的美股选股策略：%s", strategy)
	}

	return USScanQuery{
		Filters:   filters,
		SortBy:    sortBy,
		SortOrder: "desc",
		Limit:     limit,
	}, nil
}

// BuildUSScanQueries builds the declarative TradingView scan queries for the given US strategy.
// The top parameter only expands the scan floor when larger than the strategy default.
func BuildUSScanQueries(strategy string, top int) ([]USScanQuery, error) {
	if strategy == "ep_htf" {
		freshLimit := 120
		if top > freshLimit {
			freshLimit = top
		}
		htfLimit := 200
		if top > htfLimit {
			htfLimit = top
		}
		freshQ, err := buildSingleUSScanQuery("ep_htf_fresh", freshLimit)
		if err != nil {
			return nil, err
		}
		htfQ, err := buildSingleUSScanQuery("ep_htf", htfLimit)
		if err != nil {
			return nil, err
		}
		return []USScanQuery{freshQ, htfQ}, nil
	}

	defaultLimit := 300
	if strategy == "livermore" {
		defaultLimit = 80
	}
	scanLimit := defaultLimit
	if top > scanLimit {
		scanLimit = top
	}
	q, err := buildSingleUSScanQuery(strategy, scanLimit)
	if err != nil {
		return nil, err
	}
	return []USScanQuery{q}, nil
}
