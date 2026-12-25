package market

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// GetTradingDays returns the last windowDays (clamped to [1, 365]) sorted YYYY-MM-DD trading dates
// derived from the benchmark index (sh000001 for ashare, SPY for us).
// Results are cached for 10 minutes and automatically invalidated across market calendar date rollover.
func (c *Client) GetTradingDays(ctx context.Context, market string, windowDays int) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if windowDays <= 0 {
		windowDays = 30
	}
	if windowDays < 1 {
		windowDays = 1
	}
	if windowDays > 365 {
		windowDays = 365
	}

	mkt := strings.TrimSpace(market)
	var today string
	switch mkt {
	case MarketAShare:
		today = c.now().In(shanghaiLoc).Format("2006-01-02")
	case MarketUS:
		today = c.now().In(newYorkLoc).Format("2006-01-02")
	default:
		return nil, fmt.Errorf("%w: 不支持的市场类型：%s（仅支持 %s 或 %s）", ErrInvalidInput, market, MarketAShare, MarketUS)
	}

	cacheKey := fmt.Sprintf("%s:%d:%s", mkt, windowDays, today)
	if cached, ok := c.calendarCache.Get(cacheKey); ok && len(cached) > 0 {
		out := make([]string, len(cached))
		copy(out, cached)
		return out, nil
	}

	var bars []Bar
	var err error
	switch mkt {
	case MarketAShare:
		limit := windowDays + 30
		if limit < 60 {
			limit = 60
		}
		bars, _, err = c.fetchAShareDailyBySymbol(ctx, "sh000001", "1.000001", limit, c.ashareUseProxy)
	case MarketUS:
		bars, _, _, err = c.FetchUSDaily(ctx, "SPY", yahooRangeForTradingDays(windowDays))
	}
	if err != nil {
		return nil, fmt.Errorf("获取 %s 基准指数交易日历失败: %w", mkt, err)
	}

	seen := make(map[string]struct{}, len(bars))
	dates := make([]string, 0, len(bars))
	for _, b := range bars {
		d := strings.TrimSpace(b.Date)
		if len(d) > 10 {
			d = d[:10]
		}
		if len(d) != 10 {
			continue
		}
		if _, dup := seen[d]; dup {
			continue
		}
		seen[d] = struct{}{}
		dates = append(dates, d)
	}
	sort.Strings(dates)

	if len(dates) > windowDays {
		dates = dates[len(dates)-windowDays:]
	}
	if len(dates) == 0 {
		return []string{}, fmt.Errorf("%s 基准指数返回空交易日历", mkt)
	}

	cached := make([]string, len(dates))
	copy(cached, dates)
	c.calendarCache.Set(cacheKey, cached)
	return dates, nil
}

func yahooRangeForTradingDays(windowDays int) string {
	switch {
	case windowDays <= 15:
		return "1mo"
	case windowDays <= 50:
		return "3mo"
	case windowDays <= 110:
		return "6mo"
	case windowDays <= 220:
		return "1y"
	default:
		return "2y"
	}
}
