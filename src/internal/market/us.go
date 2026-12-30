package market

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	usExchangePrefixRe = regexp.MustCompile(`^(?:NASDAQ|NYSE|AMEX|ARCA|BATS|OTC):`)
	usTickerRe         = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,7}(?:\.[A-Z0-9]{1,3})?$`)

	usBlacklist = map[string]struct{}{
		"AAPL":  {},
		"MSFT":  {},
		"NVDA":  {},
		"AMZN":  {},
		"MU":    {},
		"META":  {},
		"TSLA":  {},
		"AMD":   {},
		"WMT":   {},
		"GOOGL": {},
		"GOOG":  {},
		"SPCX":  {},
		"AVGO":  {},
		"COST":  {},
		"CSCO":  {},
		"PLTR":  {},
	}

	tvColumns = []string{
		"name",
		"description",
		"exchange",
		"close",
		"change",
		"average_volume_30d_calc",
		"relative_volume_10d_calc",
		"market_cap_basic",
		"SMA10",
		"SMA50",
		"SMA150",
		"SMA200",
		"price_52_week_high",
		"price_52_week_low",
		"Perf.1M",
		"Perf.3M",
		"Perf.6M",
		"Perf.Y",
		"sector",
		"industry",
	}
)

// IsBlacklistedUSSymbol reports whether ticker (TradingView style, e.g. "AAPL") is in the QQQM overlap blacklist.
func IsBlacklistedUSSymbol(ticker string) bool {
	_, ok := usBlacklist[strings.ToUpper(strings.TrimSpace(ticker))]
	return ok
}

// NormalizeUSSymbol validates and converts a US symbol (e.g. "NASDAQ:BRK-B", "BRK.B.US", "nvda")
// into TradingView ticker format ("BRK.B") and Yahoo Finance format ("BRK-B").
func NormalizeUSSymbol(raw string) (tvTicker, yfSymbol string, err error) {
	cleaned := strings.ToUpper(strings.TrimSpace(raw))
	if cleaned == "" {
		return "", "", fmt.Errorf("%w: 请输入股票代码", ErrInvalidInput)
	}
	ticker := usExchangePrefixRe.ReplaceAllString(cleaned, "")
	ticker = strings.TrimSuffix(ticker, ".US")
	ticker = strings.ReplaceAll(ticker, "-", ".")
	if !usTickerRe.MatchString(ticker) {
		return "", "", fmt.Errorf("%w: 无效的美股代码格式：%s（示例：NVDA、NVDA.US、BRK.B）", ErrInvalidInput, raw)
	}
	return ticker, strings.ReplaceAll(ticker, ".", "-"), nil
}

// BuildTradingViewPayload constructs the exact TradingView America Scanner request body
// matching livermore_sync.py.
func BuildTradingViewPayload(strategy string, limit int) (map[string]any, error) {
	baseFilters := func() []map[string]any {
		return []map[string]any{
			{"left": "exchange", "operation": "in_range", "right": []string{"NYSE", "NASDAQ"}},
			{"left": "close", "operation": "greater", "right": 10},
			{"left": "average_volume_30d_calc", "operation": "greater", "right": 300000},
		}
	}

	var filters []map[string]any
	var sortBy string

	switch strategy {
	case "stage2":
		filters = append(baseFilters(),
			map[string]any{"left": "market_cap_basic", "operation": "greater", "right": 2_000_000_000},
			map[string]any{"left": "close", "operation": "greater", "right": "SMA50"},
			map[string]any{"left": "SMA10", "operation": "greater", "right": "SMA50"},
			map[string]any{"left": "SMA50", "operation": "greater", "right": "SMA150"},
			map[string]any{"left": "SMA150", "operation": "greater", "right": "SMA200"},
			map[string]any{"left": "Perf.6M", "operation": "greater", "right": 0},
			map[string]any{"left": "Perf.Y", "operation": "greater", "right": 0},
		)
		sortBy = "Perf.6M"
	case "livermore":
		filters = []map[string]any{
			{"left": "exchange", "operation": "in_range", "right": []string{"NYSE", "NASDAQ"}},
			{"left": "close", "operation": "greater", "right": 10},
			{"left": "average_volume_30d_calc", "operation": "greater", "right": 500000},
			{"left": "market_cap_basic", "operation": "greater", "right": 2_000_000_000},
			{"left": "close", "operation": "greater", "right": "SMA50"},
			{"left": "SMA50", "operation": "greater", "right": "SMA200"},
			{"left": "relative_volume_10d_calc", "operation": "greater", "right": 1.5},
		}
		sortBy = "relative_volume_10d_calc"
	case "vcp":
		filters = append(baseFilters(),
			map[string]any{"left": "market_cap_basic", "operation": "greater", "right": 2_000_000_000},
			map[string]any{"left": "close", "operation": "greater", "right": "SMA50"},
			map[string]any{"left": "SMA50", "operation": "greater", "right": "SMA150"},
			map[string]any{"left": "SMA150", "operation": "greater", "right": "SMA200"},
			map[string]any{"left": "Perf.6M", "operation": "greater", "right": 0},
		)
		sortBy = "Perf.3M"
	case "pocket_pivot":
		filters = append(baseFilters(),
			map[string]any{"left": "market_cap_basic", "operation": "greater", "right": 2_000_000_000},
			map[string]any{"left": "close", "operation": "greater", "right": "SMA50"},
			map[string]any{"left": "close", "operation": "greater", "right": "SMA200"},
			map[string]any{"left": "change", "operation": "in_range", "right": []float64{1.0, 15.0}},
			map[string]any{"left": "relative_volume_10d_calc", "operation": "greater", "right": 0.8},
		)
		sortBy = "relative_volume_10d_calc"
	case "n_pullback":
		filters = append(baseFilters(),
			map[string]any{"left": "market_cap_basic", "operation": "greater", "right": 2_000_000_000},
			map[string]any{"left": "close", "operation": "greater", "right": "SMA50"},
			map[string]any{"left": "SMA50", "operation": "greater", "right": "SMA200"},
			map[string]any{"left": "Perf.1M", "operation": "greater", "right": 2},
			map[string]any{"left": "change", "operation": "in_range", "right": []float64{-3.0, 9.0}},
		)
		sortBy = "Perf.1M"
	case "ep_htf_fresh":
		filters = append(baseFilters(),
			map[string]any{"left": "market_cap_basic", "operation": "greater", "right": 1_000_000_000},
			map[string]any{"left": "close", "operation": "greater", "right": "SMA50"},
			map[string]any{"left": "change", "operation": "greater", "right": 5.5},
			map[string]any{"left": "relative_volume_10d_calc", "operation": "greater", "right": 1.8},
		)
		sortBy = "change"
	case "ep_htf":
		filters = append(baseFilters(),
			map[string]any{"left": "market_cap_basic", "operation": "greater", "right": 1_000_000_000},
			map[string]any{"left": "close", "operation": "greater", "right": "SMA50"},
			map[string]any{"left": "Perf.1M", "operation": "greater", "right": 8},
			map[string]any{"left": "change", "operation": "greater", "right": -3.5},
		)
		sortBy = "Perf.1M"
	case "weekly_breakout":
		filters = append(baseFilters(),
			map[string]any{"left": "market_cap_basic", "operation": "greater", "right": 2_000_000_000},
			map[string]any{"left": "close", "operation": "greater", "right": "SMA50"},
			map[string]any{"left": "close", "operation": "greater", "right": "SMA200"},
			map[string]any{"left": "Perf.1M", "operation": "greater", "right": 0},
			map[string]any{"left": "Perf.6M", "operation": "greater", "right": -15},
			map[string]any{"left": "Perf.6M", "operation": "less", "right": 85},
		)
		sortBy = "relative_volume_10d_calc"
	default:
		return nil, fmt.Errorf("%w: 不支持的美股选股策略：%s", ErrInvalidInput, strategy)
	}

	cols := make([]string, len(tvColumns))
	copy(cols, tvColumns)

	return map[string]any{
		"filter":  filters,
		"options": map[string]any{"lang": "en"},
		"markets": []string{"america"},
		"symbols": map[string]any{
			"query":   map[string]any{"types": []string{}},
			"tickers": []string{},
		},
		"columns": cols,
		"sort":    map[string]any{"sortBy": sortBy, "sortOrder": "desc"},
		"range":   []int{0, limit},
	}, nil
}

type tvScanResponse struct {
	TotalCount int `json:"totalCount"`
	Data       []struct {
		S string `json:"s"`
		D []any  `json:"d"`
	} `json:"data"`
}

func (c *Client) postTradingViewScan(ctx context.Context, payload map[string]any) ([]USSnapshot, error) {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoints.TradingViewScanURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.usClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 TradingView 扫描接口失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, errors.New("TradingView 扫描接口触发频率限制（HTTP 429），请稍后再试")
	}
	if resp.StatusCode >= 400 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return nil, fmt.Errorf("TradingView 扫描接口返回异常状态码 HTTP %d: %s", resp.StatusCode, string(snippet))
	}

	var parsed tvScanResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxUpstreamBodyBytes)).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("TradingView 扫描接口返回非 JSON 响应: %w", err)
	}

	out := make([]USSnapshot, 0, len(parsed.Data))
	for _, item := range parsed.Data {
		if len(item.D) < len(tvColumns) {
			continue
		}
		raw := make(map[string]any, len(tvColumns)+1)
		for i, col := range tvColumns {
			raw[col] = item.D[i]
		}
		raw["tv_symbol"] = item.S

		ticker := strings.ToUpper(strings.TrimSpace(asString(raw["name"])))
		if ticker == "" {
			continue
		}
		out = append(out, USSnapshot{
			Symbol:            ticker + ".US",
			Ticker:            ticker,
			TVSymbol:          item.S,
			Name:              strings.TrimSpace(asString(raw["description"])),
			Exchange:          strings.TrimSpace(asString(raw["exchange"])),
			Sector:            strings.TrimSpace(asString(raw["sector"])),
			Industry:          strings.TrimSpace(asString(raw["industry"])),
			Close:             floatPtrOrNil(raw["close"]),
			ChangePct:         floatPtrOrNil(raw["change"]),
			Volume:            floatPtrOrNil(raw["volume"]),
			AvgVolume30D:      floatPtrOrNil(raw["average_volume_30d_calc"]),
			RelativeVolume10D: floatPtrOrNil(raw["relative_volume_10d_calc"]),
			MarketCap:         floatPtrOrNil(raw["market_cap_basic"]),
			Perf1M:            floatPtrOrNil(raw["Perf.1M"]),
			Perf3M:            floatPtrOrNil(raw["Perf.3M"]),
			Perf6M:            floatPtrOrNil(raw["Perf.6M"]),
			PerfY:             floatPtrOrNil(raw["Perf.Y"]),
			PerfYTD:           floatPtrOrNil(raw["Perf.YTD"]),
			SMA10:             floatPtrOrNil(raw["SMA10"]),
			SMA20:             floatPtrOrNil(raw["SMA20"]),
			SMA50:             floatPtrOrNil(raw["SMA50"]),
			SMA150:            floatPtrOrNil(raw["SMA150"]),
			SMA200:            floatPtrOrNil(raw["SMA200"]),
			High52W:           floatPtrOrNil(raw["price_52_week_high"]),
			Low52W:            floatPtrOrNil(raw["price_52_week_low"]),
			VolatilityM:       floatPtrOrNil(raw["Volatility.M"]),
			VolatilityW:       floatPtrOrNil(raw["Volatility.W"]),
			Raw:               raw,
		})
	}
	return out, nil
}

// FetchUSSnapshots queries TradingView America Scanner for the given strategy
// and filters out BLACKLIST_SYMBOLS. The top parameter is only used as a floor
// to expand the scan pool when larger than the strategy default; it does NOT
// truncate the raw candidate pool before downstream pattern/K-line verification.
func (c *Client) FetchUSSnapshots(ctx context.Context, strategy string, top int) ([]USSnapshot, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}

	var rows []USSnapshot
	if strategy == "ep_htf" {
		freshLimit := 120
		if top > freshLimit {
			freshLimit = top
		}
		htfLimit := 200
		if top > htfLimit {
			htfLimit = top
		}
		freshPayload, err := BuildTradingViewPayload("ep_htf_fresh", freshLimit)
		if err != nil {
			return nil, "", err
		}
		htfPayload, err := BuildTradingViewPayload("ep_htf", htfLimit)
		if err != nil {
			return nil, "", err
		}
		var (
			freshRows []USSnapshot
			htfRows   []USSnapshot
			freshErr  error
			htfErr    error
			wg        sync.WaitGroup
		)
		wg.Go(func() {
			freshRows, freshErr = c.postTradingViewScan(ctx, freshPayload)
		})
		wg.Go(func() {
			htfRows, htfErr = c.postTradingViewScan(ctx, htfPayload)
		})
		wg.Wait()
		if freshErr != nil {
			return nil, "", freshErr
		}
		if htfErr != nil {
			return nil, "", htfErr
		}
		seen := make(map[string]struct{}, len(freshRows)+len(htfRows))
		rows = make([]USSnapshot, 0, len(freshRows)+len(htfRows))
		for _, r := range append(freshRows, htfRows...) {
			if _, dup := seen[r.Ticker]; dup {
				continue
			}
			seen[r.Ticker] = struct{}{}
			rows = append(rows, r)
		}
	} else {
		defaultLimit := 300
		if strategy == "livermore" {
			defaultLimit = 80
		}
		scanLimit := defaultLimit
		if top > scanLimit {
			scanLimit = top
		}
		payload, err := BuildTradingViewPayload(strategy, scanLimit)
		if err != nil {
			return nil, "", err
		}
		rows, err = c.postTradingViewScan(ctx, payload)
		if err != nil {
			return nil, "", err
		}
	}

	filtered := make([]USSnapshot, 0, len(rows))
	for _, r := range rows {
		if IsBlacklistedUSSymbol(r.Ticker) {
			continue
		}
		filtered = append(filtered, r)
	}
	return filtered, "TradingView", nil
}

type yahooChartResp struct {
	Chart struct {
		Result []struct {
			Meta struct {
				Symbol             string  `json:"symbol"`
				ShortName          string  `json:"shortName"`
				LongName           string  `json:"longName"`
				ExchangeName       string  `json:"exchangeName"`
				Timezone           string  `json:"exchangeTimezoneName"`
				RegularMarketPrice float64 `json:"regularMarketPrice"`
			} `json:"meta"`
			Timestamp  []int64 `json:"timestamp"`
			Indicators struct {
				Quote []struct {
					Open   []*float64 `json:"open"`
					High   []*float64 `json:"high"`
					Low    []*float64 `json:"low"`
					Close  []*float64 `json:"close"`
					Volume []*float64 `json:"volume"`
				} `json:"quote"`
				AdjClose []struct {
					AdjClose []*float64 `json:"adjclose"`
				} `json:"adjclose"`
			} `json:"indicators"`
		} `json:"result"`
		Error any `json:"error"`
	} `json:"chart"`
}

func (c *Client) fetchYahooChart(ctx context.Context, yfSymbol, rng string) ([]Bar, string, float64, int, error) {
	reqURL := fmt.Sprintf("%s/%s?range=%s&interval=1d",
		c.endpoints.YahooChartBaseURL,
		url.PathEscape(yfSymbol),
		url.QueryEscape(rng),
	)

	var lastStatus int
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, "", 0, 0, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			return nil, "", 0, 0, err
		}
		req.Header.Set("User-Agent", DefaultUserAgent)
		req.Header.Set("Accept", "application/json")

		resp, err := c.usClient.Do(req)
		if err != nil {
			lastErr = err
			break
		}
		lastStatus = resp.StatusCode
		if resp.StatusCode == http.StatusTooManyRequests {
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("yahoo HTTP 429 for %s", yfSymbol)
			if attempt < 2 {
				backoff := time.Duration(400*(1<<attempt)) * time.Millisecond
				if err := c.sleepFn(ctx, backoff); err != nil {
					return nil, "", 0, http.StatusTooManyRequests, err
				}
				continue
			}
			break
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return nil, "", 0, resp.StatusCode, fmt.Errorf("yahoo HTTP %d for %s", resp.StatusCode, yfSymbol)
		}

		var cr yahooChartResp
		decErr := json.NewDecoder(io.LimitReader(resp.Body, maxUpstreamBodyBytes)).Decode(&cr)
		_ = resp.Body.Close()
		if decErr != nil {
			return nil, "", 0, resp.StatusCode, decErr
		}
		if len(cr.Chart.Result) == 0 {
			return nil, "", 0, resp.StatusCode, ErrStockNotFound
		}

		r := cr.Chart.Result[0]
		loc := time.UTC
		if r.Meta.Timezone != "" {
			if l, err := time.LoadLocation(r.Meta.Timezone); err == nil {
				loc = l
			}
		}

		shortName := strings.TrimSpace(r.Meta.ShortName)
		if shortName == "" {
			shortName = strings.TrimSpace(r.Meta.LongName)
		}

		bars := make([]Bar, 0, len(r.Timestamp))
		if len(r.Indicators.Quote) > 0 {
			q := r.Indicators.Quote[0]
			var adj []*float64
			if len(r.Indicators.AdjClose) > 0 {
				adj = r.Indicators.AdjClose[0].AdjClose
			}
			for i, ts := range r.Timestamp {
				if i >= len(q.Open) || i >= len(q.High) || i >= len(q.Low) || i >= len(q.Close) || i >= len(q.Volume) {
					continue
				}
				if q.Open[i] == nil || q.High[i] == nil || q.Low[i] == nil || q.Close[i] == nil || q.Volume[i] == nil {
					continue
				}
				o, h, l, cl, v := *q.Open[i], *q.High[i], *q.Low[i], *q.Close[i], *q.Volume[i]
				if isInvalidFloat(o) || isInvalidFloat(h) || isInvalidFloat(l) || isInvalidFloat(cl) || isInvalidFloat(v) {
					continue
				}
				// Apply auto_adjust ratio (adjclose / close), matching yfinance auto_adjust=True.
				if i < len(adj) && adj[i] != nil && cl != 0 && !isInvalidFloat(*adj[i]) {
					ratio := (*adj[i]) / cl
					o *= ratio
					h *= ratio
					l *= ratio
					cl = *adj[i]
				}
				bars = append(bars, Bar{
					Date:   time.Unix(ts, 0).In(loc).Format("2006-01-02"),
					Open:   o,
					High:   h,
					Low:    l,
					Close:  cl,
					Volume: v,
				})
			}
		}
		return bars, shortName, r.Meta.RegularMarketPrice, resp.StatusCode, nil
	}
	return nil, "", 0, lastStatus, lastErr
}

func isInvalidFloat(v float64) bool {
	return math.IsNaN(v) || math.IsInf(v, 0)
}

var usRangeBars = map[string]int{
	"6mo":  135,
	"1y":   260,
	"15mo": 330,
	"18mo": 395,
	"2y":   520,
	"5y":   1300,
}

func usRangeRank(rng string) int {
	if n, ok := usRangeBars[strings.TrimSpace(rng)]; ok {
		return n
	}
	return 395
}

// FetchUSDaily fetches auto-adjusted daily US bars via Yahoo v8 chart API (with 30m TTL cache).
// Longer cached ranges are sliced downward to satisfy shorter range requests without refetching.
// If Yahoo fails or returns empty bars and HistoryFallback is configured, it invokes the fallback.
// Returns (bars, shortName, source, err).
func (c *Client) FetchUSDaily(ctx context.Context, symbol, rng string) ([]Bar, string, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", "", err
	}
	tvTicker, yfSymbol, err := NormalizeUSSymbol(symbol)
	if err != nil {
		return nil, "", "", err
	}
	rng = strings.TrimSpace(rng)
	if rng == "" {
		rng = DefaultUSDailyRange
	}
	reqRank := usRangeRank(rng)

	if cached, ok := c.usDailyCache.Get(yfSymbol); ok && len(cached.bars) > 0 && cached.rank >= reqRank {
		bars := cached.bars
		if cached.rng != rng && len(bars) > reqRank {
			bars = bars[len(bars)-reqRank:]
		}
		return cloneBars(bars), cached.shortName, cached.source, nil
	}

	setCache := func(bars []Bar, shortName, source string) {
		cloned := cloneBars(bars)
		if prev, ok := c.usDailyCache.Get(yfSymbol); ok && prev.rank > reqRank && len(prev.bars) >= len(cloned) {
			return
		}
		c.usDailyCache.Set(yfSymbol, cachedUSHistory{
			rng:       rng,
			rank:      reqRank,
			bars:      cloned,
			shortName: shortName,
			source:    source,
		})
	}

	bars, shortName, _, _, yErr := c.fetchYahooChart(ctx, yfSymbol, rng)
	if yErr == nil && len(bars) > 0 {
		if shortName == "" {
			shortName = tvTicker
		}
		setCache(bars, shortName, "yahoo_v8")
		return cloneBars(bars), shortName, "yahoo_v8", nil
	}
	if ctx.Err() != nil {
		return nil, "", "", ctx.Err()
	}

	if c.usFallback != nil {
		fbBars, fbErr := c.usFallback.FetchUSHistory(ctx, yfSymbol, rng)
		if fbErr == nil && len(fbBars) > 0 {
			setCache(fbBars, tvTicker, "fallback")
			return cloneBars(fbBars), tvTicker, "fallback", nil
		}
		if ctx.Err() != nil {
			return nil, "", "", ctx.Err()
		}
		return nil, "", "", fmt.Errorf("未能拉取美股 %s 日线（yahoo=%v; fallback=%v）", yfSymbol, yErr, fbErr)
	}

	if yErr != nil {
		return nil, "", "", fmt.Errorf("未能拉取美股 %s 日线: %w", yfSymbol, yErr)
	}
	return nil, "", "", fmt.Errorf("美股 %s 返回空日线", yfSymbol)
}

// FetchUSDailyBatch downloads daily US bars concurrently with bounded worker count.
// Returns (barsBySymbol, failedCount, err). err is non-nil only if ctx is cancelled.
func (c *Client) FetchUSDailyBatch(ctx context.Context, symbols []string, rng string, workers int) (map[string][]Bar, int, error) {
	if strings.TrimSpace(rng) == "" {
		rng = DefaultUSDailyRange
	}
	if workers <= 0 {
		workers = 6
	}
	if workers > 16 {
		workers = 16
	}

	unique := make([]string, 0, len(symbols))
	seen := make(map[string]struct{}, len(symbols))
	for _, raw := range symbols {
		sym := strings.ToUpper(strings.TrimSpace(raw))
		if sym == "" {
			continue
		}
		if _, dup := seen[sym]; dup {
			continue
		}
		seen[sym] = struct{}{}
		unique = append(unique, sym)
	}

	results := make(map[string][]Bar, len(unique))
	if len(unique) == 0 {
		return results, 0, ctx.Err()
	}

	var mu sync.Mutex
	failed := 0

	jobs := make(chan string, len(unique))
	for _, s := range unique {
		jobs <- s
	}
	close(jobs)

	workerCount := workers
	if workerCount > len(unique) {
		workerCount = len(unique)
	}

	var wg sync.WaitGroup
	for range workerCount {
		wg.Go(func() {
			for sym := range jobs {
				if ctx.Err() != nil {
					return
				}
				bars, _, _, err := c.FetchUSDaily(ctx, sym, rng)
				mu.Lock()
				if err != nil || len(bars) == 0 {
					failed++
				} else {
					results[sym] = bars
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return results, failed, ctx.Err()
}
