package market

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

var (
	dailyMAWindows  = []int{5, 10, 20, 30, 50, 150, 200}
	weeklyMAWindows = []int{5, 10, 20, 30, 40, 50}
)

// GetKline fetches (or serves from the 600s TTLCache) daily or weekly OHLCV candles,
// moving averages, latest close, and 7% stop-loss reference for an A-share or US stock.
func (c *Client) GetKline(ctx context.Context, market, symbol, interval string) (*KlineData, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	mkt := strings.TrimSpace(market)
	iv := strings.TrimSpace(strings.ToLower(interval))
	if iv == "" {
		iv = "daily"
	}
	if iv != "daily" && iv != "weekly" {
		return nil, fmt.Errorf("%w: 不支持的 K 线周期：%s", ErrInvalidInput, interval)
	}

	var normSym, cacheKey string
	switch mkt {
	case MarketAShare:
		code6, _, _, err := NormalizeAShareCode(symbol)
		if err != nil {
			return nil, err
		}
		normSym = code6
	case MarketUS:
		tvTicker, _, err := NormalizeUSSymbol(symbol)
		if err != nil {
			return nil, err
		}
		normSym = tvTicker
	default:
		return nil, fmt.Errorf("%w: 不支持的市场类型：%s（仅支持 %s 或 %s）", ErrInvalidInput, market, MarketAShare, MarketUS)
	}

	cacheKey = mkt + ":" + normSym + ":" + iv
	if cached, ok := c.klineCache.Get(cacheKey); ok && cached != nil {
		return cloneKlineData(cached), nil
	}

	var bars []Bar
	var sourceLabel string
	var err error

	switch mkt {
	case MarketAShare:
		days := DefaultAShareKlineDays
		if iv == "weekly" {
			days = WeeklyAShareKlineDays
		}
		var src string
		bars, src, err = c.FetchAShareDaily(ctx, normSym, days, c.ashareUseProxy)
		if err != nil {
			return nil, err
		}
		suffix := "前复权"
		if iv == "weekly" {
			suffix = "前复权·周线"
		}
		if src == "em" {
			sourceLabel = fmt.Sprintf("东方财富(%s)", suffix)
		} else {
			sourceLabel = fmt.Sprintf("腾讯财经(%s)", suffix)
		}

	case MarketUS:
		rng := DefaultUSDailyRange
		if iv == "weekly" {
			rng = WeeklyUSDailyRange
		}
		var src string
		bars, _, src, err = c.FetchUSDaily(ctx, normSym, rng)
		if err != nil {
			return nil, err
		}
		if src == "fallback" {
			if iv == "weekly" {
				sourceLabel = "备用源 (复权·周线)"
			} else {
				sourceLabel = "备用源 (复权)"
			}
		} else {
			if iv == "weekly" {
				sourceLabel = "Yahoo v8 (复权·周线)"
			} else {
				sourceLabel = "Yahoo v8 (复权)"
			}
		}
	}

	payload := buildKlineData(mkt, normSym, iv, sourceLabel, bars)
	c.klineCache.Set(cacheKey, cloneKlineData(payload))
	return payload, nil
}

// ResampleToWeekly aggregates daily bars into W-FRI (Friday-ending) weekly bars,
// matching chart_patterns.py's resample_to_weekly semantics.
func ResampleToWeekly(bars []Bar) []Bar {
	cleaned := cleanAndSortBars(bars)
	if len(cleaned) == 0 {
		return []Bar{}
	}

	type bucket struct {
		fridayKey string
		bar       Bar
	}
	buckets := make([]bucket, 0, len(cleaned)/5+2)
	indexByKey := make(map[string]int, len(cleaned)/5+2)

	for _, b := range cleaned {
		t, err := time.Parse("2006-01-02", b.Date)
		if err != nil {
			continue
		}
		// pandas resample("W-FRI") uses right-closed, right-labeled bins ending on Friday:
		// Mon(1)->+4, Tue(2)->+3, Wed(3)->+2, Thu(4)->+1, Fri(5)->+0, Sat(6)->+6, Sun(0)->+5.
		daysToFriday := (int(time.Friday) - int(t.Weekday()) + 7) % 7
		fridayKey := t.AddDate(0, 0, daysToFriday).Format("2006-01-02")

		if idx, exists := indexByKey[fridayKey]; exists {
			cur := &buckets[idx].bar
			if b.High > cur.High {
				cur.High = b.High
			}
			if b.Low < cur.Low {
				cur.Low = b.Low
			}
			cur.Close = b.Close
			cur.Volume += b.Volume
			cur.Amount += b.Amount
			cur.Date = b.Date
		} else {
			indexByKey[fridayKey] = len(buckets)
			buckets = append(buckets, bucket{
				fridayKey: fridayKey,
				bar:       b,
			})
		}
	}

	sort.Slice(buckets, func(i, j int) bool {
		return buckets[i].fridayKey < buckets[j].fridayKey
	})

	out := make([]Bar, len(buckets))
	for i, bk := range buckets {
		out[i] = bk.bar
	}
	return out
}

func cleanAndSortBars(bars []Bar) []Bar {
	if len(bars) == 0 {
		return []Bar{}
	}
	byDate := make(map[string]Bar, len(bars))
	for _, b := range bars {
		if isInvalidFloat(b.Open) || isInvalidFloat(b.High) || isInvalidFloat(b.Low) ||
			isInvalidFloat(b.Close) || isInvalidFloat(b.Volume) || isInvalidFloat(b.Amount) {
			continue
		}
		if b.Close <= 0 || b.High < b.Low || b.Volume < 0 {
			continue
		}
		d := strings.TrimSpace(b.Date)
		if len(d) > 10 {
			d = d[:10]
		}
		if len(d) != 10 {
			continue
		}
		b.Date = d
		byDate[d] = b
	}
	if len(byDate) == 0 {
		return []Bar{}
	}
	dates := make([]string, 0, len(byDate))
	for d := range byDate {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	out := make([]Bar, len(dates))
	for i, d := range dates {
		out[i] = byDate[d]
	}
	return out
}

func buildKlineData(market, symbol, interval, source string, bars []Bar) *KlineData {
	daily := cleanAndSortBars(bars)
	work := daily
	if interval == "weekly" {
		work = ResampleToWeekly(daily)
	}

	candles := make([]CandlePoint, 0, len(work))
	closes := make([]float64, len(work))
	for i, b := range work {
		closes[i] = b.Close
		candles = append(candles, CandlePoint{
			Time:   b.Date,
			Open:   roundToEven(b.Open, 3),
			High:   roundToEven(b.High, 3),
			Low:    roundToEven(b.Low, 3),
			Close:  roundToEven(b.Close, 3),
			Volume: roundToEven(b.Volume, 2),
		})
	}

	windows := dailyMAWindows
	if interval == "weekly" {
		windows = weeklyMAWindows
	}
	maMap := make(map[string][]MaPoint, len(windows))
	for _, w := range windows {
		pts := make([]MaPoint, 0)
		if len(work) >= w {
			sum := 0.0
			for i, cl := range closes {
				sum += cl
				if i >= w {
					sum -= closes[i-w]
				}
				if i >= w-1 {
					pts = append(pts, MaPoint{
						Time:  work[i].Date,
						Value: roundToEven(sum/float64(w), 3),
					})
				}
			}
		}
		maMap[fmt.Sprintf("ma%d", w)] = pts
	}

	var latestClose, latestAmount, stopLoss *float64
	if len(closes) > 0 {
		lc := roundToEven(closes[len(closes)-1], 2)
		sl := roundToEven(lc*0.93, 2)
		latestClose = &lc
		stopLoss = &sl
	}
	if market == MarketAShare && len(daily) > 0 {
		if amt := daily[len(daily)-1].Amount; !isInvalidFloat(amt) && amt > 0 {
			la := roundToEven(amt, 2)
			if la > 0 {
				latestAmount = &la
			}
		}
	}

	return &KlineData{
		Market:       market,
		Symbol:       symbol,
		Interval:     interval,
		Source:       source,
		Candles:      candles,
		MA:           maMap,
		LatestClose:  latestClose,
		LatestAmount: latestAmount,
		StopLoss7Pct: stopLoss,
	}
}

func cloneKlineData(src *KlineData) *KlineData {
	if src == nil {
		return nil
	}
	candles := make([]CandlePoint, len(src.Candles))
	copy(candles, src.Candles)

	ma := make(map[string][]MaPoint, len(src.MA))
	for k, pts := range src.MA {
		cp := make([]MaPoint, len(pts))
		copy(cp, pts)
		ma[k] = cp
	}

	var lc, la, sl *float64
	if src.LatestClose != nil {
		v := *src.LatestClose
		lc = &v
	}
	if src.LatestAmount != nil {
		v := *src.LatestAmount
		la = &v
	}
	if src.StopLoss7Pct != nil {
		v := *src.StopLoss7Pct
		sl = &v
	}

	return &KlineData{
		Market:       src.Market,
		Symbol:       src.Symbol,
		Interval:     src.Interval,
		Source:       src.Source,
		Candles:      candles,
		MA:           ma,
		LatestClose:  lc,
		LatestAmount: la,
		StopLoss7Pct: sl,
	}
}
