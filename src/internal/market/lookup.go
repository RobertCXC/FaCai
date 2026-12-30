package market

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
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
		code6, prefixed, _, err := NormalizeAShareCode(rawSymbol)
		if err != nil {
			return nil, err
		}
		stdSym := code6 + "." + strings.ToUpper(prefixed)
		cacheKey := mkt + ":" + stdSym
		if cached, ok := c.lookupCache.Get(cacheKey); ok && cached != nil {
			cp := *cached
			return &cp, nil
		}

		mktFlag := 0
		if prefixed == "sh" {
			mktFlag = 1
		}
		txSymbol := prefixed + code6
		emSecID := fmt.Sprintf("%d.%s", mktFlag, code6)

		name, source, err := c.lookupAShare(ctx, txSymbol, emSecID, stdSym)
		if err != nil {
			return nil, err
		}
		res := &StockLookup{
			Symbol:       stdSym,
			Name:         name,
			Market:       MarketAShare,
			Source:       source,
			EastmoneyURL: AShareEastmoneyURL(code6),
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

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	req.Header.Set("Referer", tencentSnapshotReferer)

	resp, err := c.ashareHTTP(c.ashareUseProxy).Do(req)
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("tencent lookup HTTP %d", resp.StatusCode)
	}

	var body tencentKlineResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxUpstreamBodyBytes)).Decode(&body); err != nil {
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

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	req.Header.Set("Referer", eastmoneyReferer)

	resp, err := c.ashareHTTP(c.ashareUseProxy).Do(req)
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("eastmoney lookup HTTP %d", resp.StatusCode)
	}

	var payload eastmoneyKlineResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxUpstreamBodyBytes)).Decode(&payload); err != nil {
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoints.TradingViewScanURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", false, err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.usClient.Do(req)
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("tradingview lookup HTTP %d", resp.StatusCode)
	}

	var parsed tvScanResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxUpstreamBodyBytes)).Decode(&parsed); err != nil {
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
