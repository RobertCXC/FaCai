package market

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// LookupStock validates a stock symbol strictly within "ashare" or "us" and returns
// standardized metadata cached for 300s.
func (c *Client) LookupStock(ctx context.Context, market, rawSymbol string) (*StockLookup, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	mkt := strings.TrimSpace(market)
	switch mkt {
	case MarketAShare:
		meta, err := NormalizeAShareSymbolMeta(rawSymbol)
		if err != nil {
			return nil, err
		}
		cacheKey := mkt + ":" + meta.StdSym
		if cached, ok := c.lookupCache.Get(cacheKey); ok && cached != nil {
			cp := *cached
			return &cp, nil
		}
		if c.stockLookupStore != nil {
			localName, ok, storeErr := c.stockLookupStore.LookupStockName(ctx, MarketAShare, meta.StdSym)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if storeErr == nil && strings.TrimSpace(localName) != "" && ok {
				res := &StockLookup{
					Symbol:       meta.StdSym,
					Name:         strings.TrimSpace(localName),
					Market:       MarketAShare,
					Source:       "本地字典",
					EastmoneyURL: AShareEastmoneyURL(meta.Code6),
				}
				cp := *res
				c.lookupCache.Set(cacheKey, &cp)
				return res, nil
			}
		}

		name, source, err := c.lookupAShare(ctx, meta.TxSym, meta.EMSecID, meta.StdSym)
		if err != nil {
			return nil, err
		}
		res := &StockLookup{
			Symbol:       meta.StdSym,
			Name:         name,
			Market:       MarketAShare,
			Source:       source,
			EastmoneyURL: AShareEastmoneyURL(meta.Code6),
		}
		cp := *res
		c.lookupCache.Set(cacheKey, &cp)
		return res, nil

	case MarketUS:
		tvTicker, yfSymbol, err := NormalizeUSSymbol(rawSymbol)
		if err != nil {
			return nil, err
		}
		stdSym := tvTicker + ".US"
		cacheKey := mkt + ":" + stdSym
		if cached, ok := c.lookupCache.Get(cacheKey); ok && cached != nil {
			cp := *cached
			return &cp, nil
		}
		if c.stockLookupStore != nil {
			localName, ok, storeErr := c.stockLookupStore.LookupStockName(ctx, MarketUS, stdSym)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if storeErr == nil && strings.TrimSpace(localName) != "" && ok {
				res := &StockLookup{
					Symbol: stdSym,
					Name:   strings.TrimSpace(localName),
					Market: MarketUS,
					Source: "本地字典",
				}
				cp := *res
				c.lookupCache.Set(cacheKey, &cp)
				return res, nil
			}
		}

		name, source, err := c.lookupUS(ctx, tvTicker, yfSymbol, stdSym)
		if err != nil {
			return nil, err
		}
		res := &StockLookup{
			Symbol: stdSym,
			Name:   name,
			Market: MarketUS,
			Source: source,
		}
		cp := *res
		c.lookupCache.Set(cacheKey, &cp)
		return res, nil

	default:
		return nil, fmt.Errorf("%w: 不支持的市场类型：%s（仅支持 %s 或 %s）", ErrInvalidInput, market, MarketAShare, MarketUS)
	}
}

func (c *Client) lookupAShare(ctx context.Context, txSymbol, emSecID, stdSym string) (string, string, error) {
	networkOK := false
	var lastErr error

	name, ok, err := c.lookupAShareTencent(ctx, txSymbol)
	networkOK = networkOK || ok
	if name != "" {
		return name, "腾讯财经", nil
	}
	if err != nil {
		lastErr = err
	}
	if ctx.Err() != nil {
		return "", "", ctx.Err()
	}

	name, ok, err = c.lookupAShareEastmoney(ctx, emSecID)
	networkOK = networkOK || ok
	if name != "" {
		return name, "东方财富", nil
	}
	if err != nil {
		lastErr = err
	}
	if ctx.Err() != nil {
		return "", "", ctx.Err()
	}

	if !networkOK {
		return "", "", fmt.Errorf("A 股行情接口请求失败，无法校验代码 %s（%v）", stdSym, lastErr)
	}
	return "", "", fmt.Errorf("%w: 未查询到有效的 A 股标的 %s", ErrStockNotFound, stdSym)
}

func (c *Client) lookupAShareTencent(ctx context.Context, txSymbol string) (name string, networkOK bool, err error) {
	q := url.Values{}
	q.Set("param", fmt.Sprintf("%s,day,,,5,qfq", txSymbol))
	q.Set("type", "rtjson")
	reqURL := c.endpoints.TencentKlineURL + "?" + q.Encode()

	body, status, err := doJSON[tencentKlineResp](ctx, c, c.ashareHTTP(c.ashareUseProxy), http.MethodGet, reqURL, nil, RequestOptions{
		Headers: map[string]string{"Referer": tencentSnapshotReferer},
	})
	if err != nil {
		if status != 0 && status != http.StatusOK {
			return "", false, fmt.Errorf("tencent lookup HTTP %d", status)
		}
		return "", false, err
	}
	if !body.Code.Valid || body.Code.Val != 0 {
		return "", false, fmt.Errorf("tencent lookup code=%d", body.Code.Val)
	}

	node, ok := body.Data[txSymbol]
	if !ok {
		return "", true, nil
	}
	qt := node.QT[txSymbol]
	hasKline := len(node.QFQDay) > 0 || len(node.Day) > 0
	if len(qt) >= 2 {
		nm := strings.TrimSpace(asString(qt[1]))
		hasPrice := len(qt) > 3 && strings.TrimSpace(asString(qt[3])) != ""
		if nm != "" && (hasKline || hasPrice) {
			return nm, true, nil
		}
	}
	return "", true, nil
}

func (c *Client) lookupAShareEastmoney(ctx context.Context, emSecID string) (name string, networkOK bool, err error) {
	q := url.Values{}
	q.Set("secid", emSecID)
	q.Set("fields1", "f1")
	q.Set("fields2", "f51")
	q.Set("klt", "101")
	q.Set("fqt", "1")
	q.Set("end", "20500101")
	q.Set("lmt", "1")
	reqURL := c.endpoints.EastmoneyKlineURL + "?" + q.Encode()

	payload, status, err := doJSON[eastmoneyKlineResp](ctx, c, c.ashareHTTP(c.ashareUseProxy), http.MethodGet, reqURL, nil, RequestOptions{
		Headers: map[string]string{"Referer": eastmoneyReferer},
	})
	if err != nil {
		if status != 0 && status != http.StatusOK {
			return "", false, fmt.Errorf("eastmoney lookup HTTP %d", status)
		}
		return "", false, err
	}
	if payload.Data == nil {
		return "", true, nil
	}
	nm := strings.TrimSpace(payload.Data.Name)
	if nm != "" && len(payload.Data.Klines) > 0 {
		return nm, true, nil
	}
	return "", true, nil
}

func (c *Client) lookupUS(ctx context.Context, tvTicker, yfSymbol, stdSym string) (string, string, error) {
	networkOK := false
	var lastErr error

	// Primary: Yahoo v8 meta.shortName.
	name, ok, err := c.lookupUSYahoo(ctx, tvTicker, yfSymbol)
	networkOK = networkOK || ok
	if name != "" {
		return name, "Yahoo Finance", nil
	}
	if err != nil {
		lastErr = err
	}
	if ctx.Err() != nil {
		return "", "", ctx.Err()
	}

	// Fallback: TradingView America Scanner exact ticker lookup.
	name, ok, err = c.lookupUSTradingView(ctx, tvTicker)
	networkOK = networkOK || ok
	if name != "" {
		return name, "TradingView", nil
	}
	if err != nil {
		lastErr = err
	}
	if ctx.Err() != nil {
		return "", "", ctx.Err()
	}

	if !networkOK {
		return "", "", fmt.Errorf("美股行情接口请求失败，无法校验代码 %s（%v）", stdSym, lastErr)
	}
	return "", "", fmt.Errorf("%w: 未查询到有效的美股标的 %s", ErrStockNotFound, stdSym)
}

func (c *Client) lookupUSYahoo(ctx context.Context, tvTicker, yfSymbol string) (name string, networkOK bool, err error) {
	bars, shortName, regPrice, status, err := c.fetchYahooChart(ctx, yfSymbol, "2d")
	if err != nil {
		if err == ErrStockNotFound && status == http.StatusOK {
			return "", true, nil
		}
		return "", false, err
	}
	if len(bars) == 0 && regPrice <= 0 {
		return "", true, nil
	}
	if shortName == "" {
		shortName = tvTicker
	}
	return shortName, true, nil
}

func (c *Client) lookupUSTradingView(ctx context.Context, tvTicker string) (name string, networkOK bool, err error) {
	payload := map[string]any{
		"filter":  []map[string]any{{"left": "name", "operation": "equal", "right": tvTicker}},
		"options": map[string]any{"lang": "en"},
		"markets": []string{"america"},
		"symbols": map[string]any{
			"query":   map[string]any{"types": []string{}},
			"tickers": []string{},
		},
		"columns": []string{"name", "description", "exchange", "close"},
		"range":   []int{0, 5},
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", false, err
	}

	parsed, status, err := doJSON[tvScanResponse](ctx, c, c.usClient, http.MethodPost, c.endpoints.TradingViewScanURL, bodyBytes, RequestOptions{
		Headers: map[string]string{"Content-Type": "application/json"},
	})
	if err != nil {
		if status != 0 && status != http.StatusOK {
			return "", false, fmt.Errorf("tradingview lookup HTTP %d", status)
		}
		return "", false, err
	}
	for _, item := range parsed.Data {
		if len(item.D) < 2 {
			continue
		}
		got := strings.ToUpper(strings.TrimSpace(asString(item.D[0])))
		if got == tvTicker {
			desc := strings.TrimSpace(asString(item.D[1]))
			if desc == "" {
				desc = tvTicker
			}
			return desc, true, nil
		}
	}
	return "", true, nil
}
