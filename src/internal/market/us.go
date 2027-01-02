package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/RobertCXC/FaCai/src/internal/series"
)

var (
	usExchangePrefixRe = regexp.MustCompile(`^(?:NASDAQ|NYSE|AMEX|ARCA|BATS|OTC):`)
	usTickerRe         = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,7}(?:\.[A-Z0-9]{1,3})?$`)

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

// USScanFilter represents one declarative TradingView scanner filter clause.
type USScanFilter struct {
	Left      string `json:"left"`
	Operation string `json:"operation"`
	Right     any    `json:"right"`
}

// USScanQuery represents a strategy-agnostic TradingView America Scanner query.
type USScanQuery struct {
	Filters   []USScanFilter
	SortBy    string
	SortOrder string
	Columns   []string
	Limit     int
}

// DefaultTradingViewColumns returns a copy of the default TradingView America Scanner columns.
func DefaultTradingViewColumns() []string {
	cols := make([]string, len(tvColumns))
	copy(cols, tvColumns)
	return cols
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

// BuildTradingViewScanPayload converts a declarative USScanQuery into a TradingView America Scanner request body.
func BuildTradingViewScanPayload(q USScanQuery) (map[string]any, error) {
	if q.Limit <= 0 {
		return nil, fmt.Errorf("%w: TradingView 扫描 limit 必须大于 0", ErrInvalidInput)
	}
	cols := q.Columns
	if len(cols) == 0 {
		cols = DefaultTradingViewColumns()
	} else {
		cp := make([]string, len(cols))
		copy(cp, cols)
		cols = cp
	}
	filters := make([]USScanFilter, len(q.Filters))
	copy(filters, q.Filters)

	sortOrder := strings.TrimSpace(q.SortOrder)
	if sortOrder == "" {
		sortOrder = "desc"
	}
	payload := map[string]any{
		"filter":  filters,
		"options": map[string]any{"lang": "en"},
		"markets": []string{"america"},
		"symbols": map[string]any{
			"query":   map[string]any{"types": []string{}},
			"tickers": []string{},
		},
		"columns": cols,
		"range":   []int{0, q.Limit},
	}
	if strings.TrimSpace(q.SortBy) != "" {
		payload["sort"] = map[string]any{"sortBy": strings.TrimSpace(q.SortBy), "sortOrder": sortOrder}
	}
	return payload, nil
}

type tvScanResponse struct {
	TotalCount int `json:"totalCount"`
	Data       []struct {
		S string `json:"s"`
		D []any  `json:"d"`
	} `json:"data"`
}

func (c *Client) postTradingViewScan(ctx context.Context, payload map[string]any, cols []string) ([]USSnapshot, error) {
	if len(cols) == 0 {
		cols = tvColumns
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	rawBody, err := retryWithBackoff(
		ctx,
		2,
		func(attempt int) time.Duration {
			return time.Duration(600*(1<<attempt)) * time.Millisecond
		},
		c.sleepFn,
		func(_ int) ([]byte, bool, error) {
			b, st, reqErr := c.doBytes(ctx, c.usClient, http.MethodPost, c.endpoints.TradingViewScanURL, bodyBytes, RequestOptions{
				Headers: map[string]string{"Content-Type": "application/json"},
			})
			if reqErr != nil {
				return nil, false, fmt.Errorf("请求 TradingView 扫描接口失败: %w", reqErr)
			}
			if st == http.StatusTooManyRequests {
				return b, true, errors.New("TradingView 扫描接口触发频率限制（HTTP 429），请稍后再试")
			}
			if st >= 400 {
				snippet := string(b)
				if len(snippet) > 200 {
					snippet = snippet[:200]
				}
				return b, false, fmt.Errorf("TradingView 扫描接口返回异常状态码 HTTP %d: %s", st, snippet)
			}
			return b, false, nil
		},
	)
	if err != nil {
		return nil, err
	}

	var parsed tvScanResponse
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return nil, fmt.Errorf("TradingView 扫描接口返回非 JSON 响应: %w", err)
	}

	out := make([]USSnapshot, 0, len(parsed.Data))
	for _, item := range parsed.Data {
		if len(item.D) < len(cols) {
			continue
		}
		raw := make(map[string]any, len(cols)+1)
		for i, col := range cols {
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
			SMA10:             floatPtrOrNil(raw["SMA10"]),
			SMA50:             floatPtrOrNil(raw["SMA50"]),
			SMA150:            floatPtrOrNil(raw["SMA150"]),
			SMA200:            floatPtrOrNil(raw["SMA200"]),
			High52W:           floatPtrOrNil(raw["price_52_week_high"]),
			Low52W:            floatPtrOrNil(raw["price_52_week_low"]),
			Raw:               raw,
		})
	}
	return out, nil
}

// ScanUSSnapshots executes one or more declarative TradingView scanner queries concurrently,
// deduplicates results by Ticker, and returns the raw market snapshots without strategy filtering.
func (c *Client) ScanUSSnapshots(ctx context.Context, queries []USScanQuery) ([]USSnapshot, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if len(queries) == 0 {
		return nil, "", fmt.Errorf("%w: 美股扫描查询不能为空", ErrInvalidInput)
	}

	type compiledQuery struct {
		payload map[string]any
		cols    []string
	}
	compiled := make([]compiledQuery, len(queries))
	for i, q := range queries {
		cols := q.Columns
		if len(cols) == 0 {
			cols = DefaultTradingViewColumns()
		}
		payload, err := BuildTradingViewScanPayload(q)
		if err != nil {
			return nil, "", err
		}
		compiled[i] = compiledQuery{payload: payload, cols: cols}
	}

	pages, errs, ctxErr := runBounded(ctx, compiled, min(len(compiled), 2), func(ctx context.Context, cq compiledQuery) ([]USSnapshot, error) {
		return c.postTradingViewScan(ctx, cq.payload, cq.cols)
	})
	if ctxErr != nil {
		return nil, "", ctxErr
	}
	for _, err := range errs {
		if err != nil {
			return nil, "", err
		}
	}

	if len(pages) == 1 {
		return pages[0], "TradingView", nil
	}
	seen := make(map[string]struct{})
	rows := make([]USSnapshot, 0)
	for _, page := range pages {
		for _, r := range page {
			if _, dup := seen[r.Ticker]; dup {
				continue
			}
			seen[r.Ticker] = struct{}{}
			rows = append(rows, r)
		}
	}
	return rows, "TradingView", nil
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

	type yahooFetchResult struct {
		bars      []Bar
		shortName string
		regPrice  float64
		status    int
	}
	var lastStatus int

	res, err := retryWithBackoff(
		ctx,
		3,
		func(attempt int) time.Duration {
			return time.Duration(400*(1<<attempt)) * time.Millisecond
		},
		c.sleepFn,
		func(_ int) (yahooFetchResult, bool, error) {
			if err := c.waitYahooCooldown(ctx); err != nil {
				return yahooFetchResult{}, false, err
			}
			rawBody, status, err := c.doBytes(ctx, c.usClient, http.MethodGet, reqURL, nil, RequestOptions{
				Headers: map[string]string{"Accept": "application/json"},
			})
			if err != nil {
				return yahooFetchResult{}, false, err
			}
			lastStatus = status
			if status == http.StatusTooManyRequests {
				c.triggerYahooCooldown(1500 * time.Millisecond)
				return yahooFetchResult{}, true, fmt.Errorf("yahoo HTTP 429 for %s", yfSymbol)
			}
			if status != http.StatusOK {
				return yahooFetchResult{}, false, fmt.Errorf("yahoo HTTP %d for %s", status, yfSymbol)
			}

			var cr yahooChartResp
			if decErr := json.Unmarshal(rawBody, &cr); decErr != nil {
				return yahooFetchResult{}, false, decErr
			}
			if len(cr.Chart.Result) == 0 {
				return yahooFetchResult{}, false, ErrStockNotFound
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
			return yahooFetchResult{
				bars:      bars,
				shortName: shortName,
				regPrice:  r.Meta.RegularMarketPrice,
				status:    status,
			}, false, nil
		},
	)
	if err != nil {
		return nil, "", 0, lastStatus, err
	}
	return res.bars, res.shortName, res.regPrice, res.status, nil
}

func isInvalidFloat(v float64) bool {
	return math.IsNaN(v) || math.IsInf(v, 0)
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
	reqRank := series.USRangeRank(rng)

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
	if workers > 8 {
		workers = 8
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

	batchBars, batchErrs, ctxErr := runBounded(ctx, unique, workers, func(ctx context.Context, sym string) ([]Bar, error) {
		bars, _, _, err := c.FetchUSDaily(ctx, sym, rng)
		return bars, err
	})
	if ctxErr != nil {
		return results, 0, ctxErr
	}

	failed := 0
	for i, sym := range unique {
		if batchErrs[i] != nil || len(batchBars[i]) == 0 {
			failed++
			continue
		}
		results[sym] = batchBars[i]
	}
	return results, failed, ctx.Err()
}

func (c *Client) waitYahooCooldown(ctx context.Context) error {
	untilNano := c.yahooCooldownUntil.Load()
	if untilNano <= 0 {
		return nil
	}
	rem := time.Unix(0, untilNano).Sub(c.now())
	if rem <= 0 {
		return nil
	}
	return c.sleepFn(ctx, rem)
}

func (c *Client) triggerYahooCooldown(d time.Duration) {
	if d <= 0 {
		return
	}
	target := c.now().Add(d).UnixNano()
	for {
		cur := c.yahooCooldownUntil.Load()
		if cur >= target {
			return
		}
		if c.yahooCooldownUntil.CompareAndSwap(cur, target) {
			return
		}
	}
}
