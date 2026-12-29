package screener

import (
	"context"
	"errors"
)

// Default parameter constants matching Python schemas and screener defaults.
const (
	DefaultStrategy       = "stage2"
	DefaultMinMCapYi      = 50.0
	DefaultMinAvgAmountYi = 1.0
	DefaultMinPrice       = 5.0
	DefaultAlignDays      = 7
	DefaultScanLimit      = 800
	DefaultWorkers        = 12
	MaxWorkers            = 24
	DefaultUSTop          = 30
	DefaultAShareKlineLen = 320
	MidAShareKlineLen     = 280
	ShortAShareKlineLen   = 260
	WeeklyAShareKlineLen  = 420
	DefaultUSRange        = "18mo"
	WeeklyUSRange         = "2y"
)

// Market identifiers unified across the Go codebase (see doc/architecture.md and doc/api-contract.md).
const (
	MarketAShare = "ashare"
	MarketUS     = "us"
)

// ErrCancelled is returned when a screening run is cancelled via context.
var ErrCancelled = errors.New("screening cancelled")

// Bar represents a single OHLCV trading bar (daily or weekly).
type Bar struct {
	Date   string  `json:"date"`
	Open   float64 `json:"open"`
	High   float64 `json:"high"`
	Low    float64 `json:"low"`
	Close  float64 `json:"close"`
	Volume float64 `json:"volume"`
	Amount float64 `json:"amount"`
}

// WeeklyBar extends Bar with the count of trading sessions aggregated into the week bucket.
type WeeklyBar struct {
	Bar
	BarDays int `json:"bar_days"`
}

// AShareParams mirrors Python AShareRunParams.
type AShareParams struct {
	Strategy         string  `json:"strategy"`
	MinMCap          float64 `json:"min_mcap"`
	MinAvgAmount     float64 `json:"min_avg_amount"`
	MinPrice         float64 `json:"min_price"`
	AlignDays        int     `json:"align_days"`
	IncludeGEM       bool    `json:"include_gem"`
	IncludeSTAR      bool    `json:"include_star"`
	ScanLimit        int     `json:"scan_limit"`
	Workers          int     `json:"workers"`
	Top              int     `json:"top"`
	UseProxy         bool    `json:"use_proxy"`
	CleanChartFilter bool    `json:"clean_chart_filter"`
}

// DefaultAShareParams returns the default A-share screening parameters.
func DefaultAShareParams() AShareParams {
	return AShareParams{
		Strategy:         DefaultStrategy,
		MinMCap:          DefaultMinMCapYi,
		MinAvgAmount:     DefaultMinAvgAmountYi,
		MinPrice:         DefaultMinPrice,
		AlignDays:        DefaultAlignDays,
		IncludeGEM:       true,
		IncludeSTAR:      true,
		ScanLimit:        DefaultScanLimit,
		Workers:          DefaultWorkers,
		Top:              0,
		UseProxy:         false,
		CleanChartFilter: true,
	}
}

// ToMap serializes AShareParams for RunOutput.Params.
func (p AShareParams) ToMap() map[string]any {
	return map[string]any{
		"strategy":           p.Strategy,
		"min_mcap":           p.MinMCap,
		"min_avg_amount":     p.MinAvgAmount,
		"min_price":          p.MinPrice,
		"align_days":         p.AlignDays,
		"include_gem":        p.IncludeGEM,
		"include_star":       p.IncludeSTAR,
		"scan_limit":         p.ScanLimit,
		"workers":            p.Workers,
		"top":                p.Top,
		"use_proxy":          p.UseProxy,
		"clean_chart_filter": p.CleanChartFilter,
	}
}

// USParams mirrors Python USRunParams.
type USParams struct {
	Strategy         string `json:"strategy"`
	Top              int    `json:"top"`
	AlignDays        int    `json:"align_days"`
	UseYFinance      bool   `json:"use_yfinance"`
	CleanChartFilter bool   `json:"clean_chart_filter"`
}

// DefaultUSParams returns the default US screening parameters.
func DefaultUSParams() USParams {
	return USParams{
		Strategy:         DefaultStrategy,
		Top:              DefaultUSTop,
		AlignDays:        DefaultAlignDays,
		UseYFinance:      true,
		CleanChartFilter: true,
	}
}

// ToMap serializes USParams for RunOutput.Params.
func (p USParams) ToMap() map[string]any {
	return map[string]any{
		"strategy":           p.Strategy,
		"top":                p.Top,
		"align_days":         p.AlignDays,
		"use_yfinance":       p.UseYFinance,
		"clean_chart_filter": p.CleanChartFilter,
	}
}

// AShareCandidate carries snapshot fields for an A-share stock passed into screening.
// Pointer fields distinguish missing/null values from explicit zeroes.
type AShareCandidate struct {
	Code          string   `json:"code"`
	TXSymbol      string   `json:"tx_symbol"`
	EMSecID       string   `json:"em_secid"`
	Name          string   `json:"name"`
	Board         string   `json:"board"`
	Industry      string   `json:"industry"`
	Close         *float64 `json:"close"`
	ChangePct     *float64 `json:"change_pct"`
	AmplitudePct  *float64 `json:"amplitude_pct"`
	High          *float64 `json:"high"`
	Low           *float64 `json:"low"`
	VolumeHand    *float64 `json:"volume_hand"`
	AmountYuan    *float64 `json:"amount_yuan"`
	TurnoverPct   *float64 `json:"turnover_pct"`
	VolRatio      *float64 `json:"vol_ratio"`
	MCapYuan      *float64 `json:"mcap_yuan"`
	FloatMCapYuan *float64 `json:"float_mcap_yuan"`
	Perf60D       *float64 `json:"perf_60d"`
	Perf52W       *float64 `json:"perf_52w"`
	ListDate      *int     `json:"list_date"` // YYYYMMDD
	State         string   `json:"state"`
}

// USCandidate carries TradingView scanner snapshot fields for a US stock.
type USCandidate struct {
	Symbol            string   `json:"symbol"`
	TVSymbol          string   `json:"tv_symbol"`
	Name              string   `json:"name"`
	Exchange          string   `json:"exchange"`
	Sector            string   `json:"sector,omitempty"`
	Industry          string   `json:"industry,omitempty"`
	Close             *float64 `json:"close"`
	ChangePct         *float64 `json:"change_pct"`
	Volume            *float64 `json:"volume"`
	AvgVolume30D      *float64 `json:"avg_volume_30d"`
	RelativeVolume10D *float64 `json:"relative_volume_10d"`
	MarketCap         *float64 `json:"market_cap"`
	SMA10             *float64 `json:"SMA10"`
	SMA50             *float64 `json:"SMA50"`
	SMA150            *float64 `json:"SMA150"`
	SMA200            *float64 `json:"SMA200"`
	High52W           *float64 `json:"price_52_week_high"`
	Low52W            *float64 `json:"price_52_week_low"`
	Perf1M            *float64 `json:"Perf.1M"`
	Perf3M            *float64 `json:"Perf.3M"`
	Perf6M            *float64 `json:"Perf.6M"`
	Perf1Y            *float64 `json:"Perf.Y"`
}

// StrategyInfo matches the JSON contract of Python StrategyInfo (/api/strategies).
type StrategyInfo struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	ShortName      string   `json:"short_name"`
	Description    string   `json:"description"`
	Markets        []string `json:"markets"`
	Category       string   `json:"category"`
	DefaultSortKey string   `json:"default_sort_key"`
	HasRSMetrics   bool     `json:"has_rs_metrics"`
	UsesAlignDays  bool     `json:"uses_align_days"`
	UsesYFinance   bool     `json:"uses_yfinance"`
	Order          int      `json:"order"`
}

// FunnelStep describes one stage of the screening elimination funnel.
type FunnelStep struct {
	Name    string `json:"name"`
	Count   int    `json:"count"`
	Dropped int    `json:"dropped"`
	Note    string `json:"note"`
}

// PatternCount aggregates hits per pattern_tag.
type PatternCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// ProgressFunc reports incremental screening progress.
type ProgressFunc func(stage string, progress float64, done, total, kept int, logLine string)

// RunOutput holds the full result of a single-strategy screening run.
type RunOutput struct {
	Market        string           `json:"market"`
	Strategy      string           `json:"strategy"`
	Params        map[string]any   `json:"params"`
	Stats         map[string]any   `json:"stats"`
	FunnelSteps   []FunnelStep     `json:"funnel_steps"`
	PatternCounts []PatternCount   `json:"pattern_counts"`
	DataSource    string           `json:"data_source"`
	DurationSec   float64          `json:"duration_sec"`
	Results       []map[string]any `json:"results"`
}

// MarketProvider abstracts external market data fetching so the screener core remains pure.
type MarketProvider interface {
	FetchAShareSnapshots(ctx context.Context, minAvgAmountYi float64, useProxy bool) ([]AShareCandidate, string, error)
	FetchAShareDaily(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, string, error)
	FetchUSSnapshots(ctx context.Context, strategy string, top int) ([]USCandidate, string, error)
	FetchUSDailyBatch(ctx context.Context, symbols []string, rng string, workers int) (map[string][]Bar, string, error)
}

// ConceptProvider is optionally implemented by MarketProvider to enrich final
// A-share screening hits with Eastmoney F10 core concepts (matching 周三见).
type ConceptProvider interface {
	FetchCoreConcepts(ctx context.Context, code string, useProxy bool) ([]string, error)
}
