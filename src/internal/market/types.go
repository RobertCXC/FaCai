package market

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
	_ "time/tzdata"

	"github.com/RobertCXC/FaCai/src/internal/config"
	"github.com/RobertCXC/FaCai/src/internal/series"
)

const (
	// Market enums unified across DB, backend, and frontend.
	MarketAShare = "ashare"
	MarketUS     = "us"

	DefaultUserAgent       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	DefaultAShareKlineDays = 320
	WeeklyAShareKlineDays  = 420
	DefaultUSDailyRange    = "18mo"
	WeeklyUSDailyRange     = "2y"

	defaultUSDailyCacheTTL  = 30 * time.Minute
	defaultKlineCacheTTL    = 600 * time.Second
	defaultLookupCacheTTL   = 300 * time.Second
	defaultCalendarCacheTTL = 10 * time.Minute
	defaultConceptsCacheTTL = 24 * time.Hour
	defaultConceptsEmptyTTL = 10 * time.Minute
	defaultConceptsCacheMax = 8192
	maxUpstreamBodyBytes    = 16 << 20 // 16 MiB cap on upstream HTTP responses

	defaultTencentRankURL     = "https://proxy.finance.qq.com/cgi/cgi-bin/rank/hs/getBoardRankList"
	defaultTencentKlineURL    = "https://proxy.finance.qq.com/ifzqgtimg/appstock/app/newfqkline/get"
	defaultEastmoneyClistURL  = "https://push2.eastmoney.com/api/qt/clist/get"
	defaultEastmoneyKlineURL  = "https://push2his.eastmoney.com/api/qt/stock/kline/get"
	defaultTradingViewScanURL = "https://scanner.tradingview.com/america/scan"
	defaultYahooChartBaseURL  = "https://query1.finance.yahoo.com/v8/finance/chart"
	defaultTencentQuoteURL    = "https://qt.gtimg.cn/q="
	defaultEastmoneyUlistURL  = "https://push2.eastmoney.com/api/qt/ulist.np/get"
)

var (
	// ErrStockNotFound is returned when upstream APIs responded successfully but no matching security exists.
	ErrStockNotFound = errors.New("stock not found")
	// ErrInvalidInput is returned when caller-supplied market, symbol, interval, or strategy parameters are invalid.
	ErrInvalidInput = errors.New("invalid input")

	shanghaiLoc = mustLoadLocation("Asia/Shanghai", 8*3600)
	newYorkLoc  = mustLoadLocation("America/New_York", 0)
)

func mustLoadLocation(name string, fallbackOffset int) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.FixedZone(name, fallbackOffset)
	}
	return loc
}

// Bar represents a single OHLCV daily (or resampled weekly) bar.
// For A-share daily bars, Amount is always normalized to yuan (元) across all boards including STAR 688/689.
// Volume preserves the upstream API unit (Tencent row[5] is shares for 688/689 and hands for other boards;
// Eastmoney parts[5] is hands) for exact parity with legacy Python golden outputs.
type Bar = series.Bar

// AShareSnapshot holds a single A-share market snapshot row from Tencent or Eastmoney.
type AShareSnapshot struct {
	Code         string   `json:"code"`
	Symbol       string   `json:"symbol"`
	TxSymbol     string   `json:"tx_symbol"`
	EMSecID      string   `json:"em_secid"`
	Name         string   `json:"name"`
	Board        string   `json:"board"`
	Industry     string   `json:"industry"`
	Close        *float64 `json:"close"`
	ChangePct    *float64 `json:"change_pct"`
	AmplitudePct *float64 `json:"amplitude_pct"`
	High         *float64 `json:"high"`
	Low          *float64 `json:"low"`
	TurnoverRate *float64 `json:"turnover_rate"`
	VolRatio     *float64 `json:"vol_ratio"`
	Volume       *float64 `json:"volume"`
	Amount       *float64 `json:"amount"`
	MarketCapYi  *float64 `json:"market_cap_yi"`
	FloatCapYi   *float64 `json:"float_cap_yi"`
	PE           *float64 `json:"pe"`
	Perf60D      *float64 `json:"perf_60d"`
	Perf52W      *float64 `json:"perf_52w"`
	ListDate     *int     `json:"list_date"`
	State        string   `json:"state"`
	IsST         bool     `json:"is_st"`
}

// AShareSnapshotOptions configures FetchAShareSnapshots.
type AShareSnapshotOptions struct {
	Strategy string
	// EarlyStopMinAmountYi stops Tencent/Eastmoney pagination once daily turnover drops below
	// this threshold in 亿元 (1e8 yuan). When <= 0, the full market is scanned without early stop.
	EarlyStopMinAmountYi float64
	UseProxy             bool
}

// USSnapshot holds a single US stock row from TradingView America Scanner.
type USSnapshot struct {
	Symbol            string         `json:"symbol"`
	Ticker            string         `json:"ticker"`
	TVSymbol          string         `json:"tv_symbol"`
	Name              string         `json:"name"`
	Exchange          string         `json:"exchange"`
	Sector            string         `json:"sector"`
	Industry          string         `json:"industry"`
	Close             *float64       `json:"close"`
	ChangePct         *float64       `json:"change_pct"`
	Volume            *float64       `json:"volume"`
	AvgVolume30D      *float64       `json:"avg_volume_30d"`
	RelativeVolume10D *float64       `json:"relative_volume_10d"`
	MarketCap         *float64       `json:"market_cap"`
	Perf1M            *float64       `json:"perf_1m"`
	Perf3M            *float64       `json:"perf_3m"`
	Perf6M            *float64       `json:"perf_6m"`
	PerfY             *float64       `json:"perf_y"`
	SMA10             *float64       `json:"sma10"`
	SMA50             *float64       `json:"sma50"`
	SMA150            *float64       `json:"sma150"`
	SMA200            *float64       `json:"sma200"`
	High52W           *float64       `json:"high_52w"`
	Low52W            *float64       `json:"low_52w"`
	Raw               map[string]any `json:"raw,omitempty"`
}

// StockLookup holds validated stock metadata returned by LookupStock.
type StockLookup struct {
	Symbol       string `json:"symbol"`
	Name         string `json:"name"`
	Market       string `json:"market"`
	Source       string `json:"source"`
	EastmoneyURL string `json:"eastmoney_url,omitempty"`
}

// CandlePoint represents a single OHLCV candle formatted for the chart UI.
type CandlePoint struct {
	Time   string  `json:"time"`
	Open   float64 `json:"open"`
	High   float64 `json:"high"`
	Low    float64 `json:"low"`
	Close  float64 `json:"close"`
	Volume float64 `json:"volume"`
}

// MaPoint represents a single moving-average point formatted for the chart UI.
type MaPoint struct {
	Time  string  `json:"time"`
	Value float64 `json:"value"`
}

// KlineData holds K-line candles, moving averages, and stop-loss reference for a stock.
type KlineData struct {
	Market       string               `json:"market"`
	Symbol       string               `json:"symbol"`
	Interval     string               `json:"interval"`
	Source       string               `json:"source"`
	Candles      []CandlePoint        `json:"candles"`
	MA           map[string][]MaPoint `json:"ma"`
	LatestClose  *float64             `json:"latest_close"`
	LatestAmount *float64             `json:"latest_amount,omitempty"`
	StopLoss7Pct *float64             `json:"stop_loss_7pct"`
}

// LiveQuote holds a real-time A-share quote.
type LiveQuote struct {
	Code      string  `json:"code"`
	Price     float64 `json:"price"`
	PrevClose float64 `json:"prev_close"`
	ChangePct float64 `json:"change_pct"`
	Amount    float64 `json:"amount"`
	High      float64 `json:"high"`
	Low       float64 `json:"low"`
	Open      float64 `json:"open"`
	Volume    float64 `json:"volume"`
	Time      string  `json:"time"`
	Source    string  `json:"source"`
}

// LiveQuoteOptions controls optional behavior for FetchLiveQuotesWithOptions.
type LiveQuoteOptions struct {
	// Lite requests only the minimal fields (code, price, change_pct, amount) from
	// upstream sources that support field selection (e.g. Eastmoney ulist).
	Lite bool
}

// HistoryFallback allows external brokers (e.g. Longbridge in P2) to supply US daily bars
// when Yahoo v8 chart API fails, without introducing circular or third-party dependencies here.
type HistoryFallback interface {
	FetchUSHistory(ctx context.Context, symbol, rng string) ([]Bar, error)
}

// Endpoints allows overriding upstream URLs for deterministic httptest unit tests.
type Endpoints struct {
	TencentRankURL     string
	TencentKlineURL    string
	EastmoneyClistURL  string
	EastmoneyKlineURL  string
	TradingViewScanURL string
	YahooChartBaseURL  string
	TencentQuoteURL    string
	EastmoneyUlistURL  string
	EastmoneyF10URL    string
}

func (e Endpoints) withDefaults() Endpoints {
	if e.TencentRankURL == "" {
		e.TencentRankURL = defaultTencentRankURL
	}
	if e.TencentKlineURL == "" {
		e.TencentKlineURL = defaultTencentKlineURL
	}
	if e.EastmoneyClistURL == "" {
		e.EastmoneyClistURL = defaultEastmoneyClistURL
	}
	if e.EastmoneyKlineURL == "" {
		e.EastmoneyKlineURL = defaultEastmoneyKlineURL
	}
	if e.TradingViewScanURL == "" {
		e.TradingViewScanURL = defaultTradingViewScanURL
	}
	if e.YahooChartBaseURL == "" {
		e.YahooChartBaseURL = defaultYahooChartBaseURL
	}
	e.YahooChartBaseURL = strings.TrimRight(e.YahooChartBaseURL, "/")
	if e.TencentQuoteURL == "" {
		e.TencentQuoteURL = defaultTencentQuoteURL
	}
	if e.EastmoneyUlistURL == "" {
		e.EastmoneyUlistURL = defaultEastmoneyUlistURL
	}
	if e.EastmoneyF10URL == "" {
		e.EastmoneyF10URL = defaultEastmoneyF10URL
	}
	return e
}

// AShareDailyStore provides optional persistent caching for post-close A-share QFQ daily bars.
// Implementations must be safe for concurrent use.
type AShareDailyStore interface {
	GetAShareDailyCache(ctx context.Context, txSymbol string) (barsJSON []byte, days int, source string, fetchedAt time.Time, ok bool, err error)
	SaveAShareDailyCache(ctx context.Context, txSymbol string, days int, source string, barsJSON []byte, fetchedAt time.Time) error
}

// StockLookupStore provides optional local dictionary lookup backed by SQLite `stocks`.
// Implementations must be safe for concurrent use.
type StockLookupStore interface {
	LookupStockName(ctx context.Context, market, stdSymbol string) (name string, ok bool, err error)
}

// ClientOptions configures a market Client.
type ClientOptions struct {
	// AShareUseProxy toggles environment proxy usage for A-share requests (default false = direct tcp4).
	AShareUseProxy  bool
	AShareTimeout   time.Duration
	USTimeout       time.Duration
	AShareTransport http.RoundTripper
	USTransport     http.RoundTripper
	USFallback         HistoryFallback
	ConceptsStore      ConceptsStore
	ConceptsPersistTTL time.Duration
	AShareDailyStore   AShareDailyStore
	StockLookupStore   StockLookupStore
	Endpoints          Endpoints
	NowFn           func() time.Time
	SleepFn         func(ctx context.Context, d time.Duration) error
}

type cachedBars struct {
	days   int
	bars   []Bar
	source string
}

type cachedUSHistory struct {
	rng       string
	rank      int
	bars      []Bar
	shortName string
	source    string
}

// Client aggregates A-share and US market data adapters with explicit proxy/IPv4 transports and TTL caches.
type Client struct {
	ashareUseProxy     bool
	ashareDirectClient *http.Client
	ashareProxyClient  *http.Client
	usClient           *http.Client
	usFallback         HistoryFallback
	conceptsStore      ConceptsStore
	conceptsPersistTTL time.Duration
	ashareDailyStore   AShareDailyStore
	stockLookupStore   StockLookupStore
	endpoints          Endpoints
	nowFn              func() time.Time
	sleepFn            func(ctx context.Context, d time.Duration) error

	ashareDailyCache   *ashareDailyCache[string, cachedBars]
	usDailyCache       *TTLCache[string, cachedUSHistory]
	klineCache         *TTLCache[string, *KlineData]
	lookupCache        *TTLCache[string, *StockLookup]
	calendarCache      *TTLCache[string, []string]
	conceptsCache      *TTLCache[string, []string]
	yahooCooldownUntil atomic.Int64
}

// NewClient constructs a market Client with explicit transport policies and default TTL caches.
func NewClient(opts ClientOptions) *Client {
	ashareTimeout := opts.AShareTimeout
	if ashareTimeout <= 0 {
		ashareTimeout = 10 * time.Second
	}
	usTimeout := opts.USTimeout
	if usTimeout <= 0 {
		usTimeout = 15 * time.Second
	}

	var ashareDirectTr, ashareProxyTr http.RoundTripper
	if opts.AShareTransport != nil {
		ashareDirectTr = opts.AShareTransport
		ashareProxyTr = opts.AShareTransport
	} else {
		ashareDirectTr = config.NewHTTPTransport(false, true)
		ashareProxyTr = config.NewHTTPTransport(true, false)
	}

	usTr := opts.USTransport
	if usTr == nil {
		usTr = config.NewHTTPTransport(true, false)
	}

	nowFn := opts.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	sleepFn := opts.SleepFn
	if sleepFn == nil {
		sleepFn = sleepWithContext
	}

	usDailyCache := NewTTLCache[string, cachedUSHistory](defaultUSDailyCacheTTL)
	usDailyCache.nowFn = nowFn
	klineCache := NewTTLCache[string, *KlineData](defaultKlineCacheTTL)
	klineCache.nowFn = nowFn
	lookupCache := NewTTLCache[string, *StockLookup](defaultLookupCacheTTL)
	lookupCache.nowFn = nowFn
	calendarCache := NewTTLCache[string, []string](defaultCalendarCacheTTL)
	calendarCache.nowFn = nowFn
	conceptsCache := NewBoundedTTLCache[string, []string](defaultConceptsCacheTTL, defaultConceptsCacheMax)
	conceptsCache.nowFn = nowFn

	conceptsPersistTTL := opts.ConceptsPersistTTL
	if conceptsPersistTTL <= 0 {
		conceptsPersistTTL = defaultConceptsPersistTTL
	}

	return &Client{
		ashareUseProxy: opts.AShareUseProxy,
		ashareDirectClient: &http.Client{
			Timeout:   ashareTimeout,
			Transport: ashareDirectTr,
		},
		ashareProxyClient: &http.Client{
			Timeout:   ashareTimeout,
			Transport: ashareProxyTr,
		},
		usClient: &http.Client{
			Timeout:   usTimeout,
			Transport: usTr,
		},
		usFallback:         opts.USFallback,
		conceptsStore:      opts.ConceptsStore,
		conceptsPersistTTL: conceptsPersistTTL,
		ashareDailyStore:   opts.AShareDailyStore,
		stockLookupStore:   opts.StockLookupStore,
		endpoints:          opts.Endpoints.withDefaults(),
		nowFn:               nowFn,
		sleepFn:             sleepFn,
		ashareDailyCache: newAShareDailyCache[string, cachedBars](),
		usDailyCache:     usDailyCache,
		klineCache:          klineCache,
		lookupCache:         lookupCache,
		calendarCache:       calendarCache,
		conceptsCache:       conceptsCache,
	}
}

func (c *Client) ashareHTTP(useProxy bool) *http.Client {
	if useProxy {
		return c.ashareProxyClient
	}
	return c.ashareDirectClient
}

func (c *Client) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func cloneBars(in []Bar) []Bar {
	if in == nil {
		return []Bar{}
	}
	out := make([]Bar, len(in))
	copy(out, in)
	return out
}

func roundToEven(val float64, decimals int) float64 {
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return 0
	}
	pow := math.Pow(10, float64(decimals))
	r := math.RoundToEven(val*pow) / pow
	if r == 0 {
		return 0
	}
	return r
}
