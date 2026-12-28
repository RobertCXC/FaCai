package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// IntradayMinuteSlots is the canonical 241-slot A-share intraday minute grid:
	// slot 0 = 09:30 (opening auction), slots 1..120 = 09:31..11:30, slots 121..240 = 13:01..15:00.
	IntradayMinuteSlots  = 241
	defaultEastmoneyUT2  = "7eea3edcaed734bea9cbfc24409ed989"
	intradayFetchTimeout = 6 * time.Second
)

// MinuteSlotFromHHMM maps an Asia/Shanghai wall-clock time (hour, minute) onto
// the 241-slot intraday cumulative turnover grid [0, 240].
// Returns (0, false) prior to 09:25 opening auction match.
func MinuteSlotFromHHMM(hour, minute int) (int, bool) {
	if hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, false
	}
	hm := hour*60 + minute
	if hm < 9*60+25 {
		return 0, false
	}
	if hm <= 9*60+30 {
		return 0, true
	}
	if hm <= 11*60+30 {
		return 1 + hm - (9*60 + 31), true
	}
	if hm <= 13*60 {
		return 120, true
	}
	if hm <= 15*60 {
		return 121 + hm - (13*60 + 1), true
	}
	return 240, true
}

// HHMMFromMinuteSlot formats a canonical slot [0, 240] back into "HH:MM".
func HHMMFromMinuteSlot(slot int) string {
	if slot <= 0 {
		return "09:30"
	}
	if slot >= 240 {
		return "15:00"
	}
	if slot <= 120 {
		total := 9*60 + 30 + slot
		return fmt.Sprintf("%02d:%02d", total/60, total%60)
	}
	total := 13*60 + (slot - 120)
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

// ParseQuoteHHMM parses a Tencent quote timestamp ("20261229101503") into
// (YYYYMMDD, hour, minute, ok).
func ParseQuoteHHMM(quoteTime string) (dateCompact string, hour, minute int, ok bool) {
	s := strings.TrimSpace(quoteTime)
	if len(s) < 12 {
		return "", 0, 0, false
	}
	dateCompact = s[:8]
	for i := 0; i < 12; i++ {
		if s[i] < '0' || s[i] > '9' {
			return "", 0, 0, false
		}
	}
	hh, err1 := strconv.Atoi(s[8:10])
	mm, err2 := strconv.Atoi(s[10:12])
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return "", 0, 0, false
	}
	return dateCompact, hh, mm, true
}

func parseMinuteClock(raw string) (hour, minute int, ok bool) {
	s := strings.TrimSpace(raw)
	if len(s) == 4 && s[0] >= '0' && s[0] <= '9' {
		hh, err1 := strconv.Atoi(s[:2])
		mm, err2 := strconv.Atoi(s[2:4])
		if err1 == nil && err2 == nil && hh >= 0 && hh <= 23 && mm >= 0 && mm <= 59 {
			return hh, mm, true
		}
		return 0, 0, false
	}
	if len(s) >= 5 && s[2] == ':' {
		hh, err1 := strconv.Atoi(s[:2])
		mm, err2 := strconv.Atoi(s[3:5])
		if err1 == nil && err2 == nil && hh >= 0 && hh <= 23 && mm >= 0 && mm > -1 && mm <= 59 {
			return hh, mm, true
		}
	}
	return 0, 0, false
}

// FetchAShareIntradayCumAmounts returns a 241-slot cumulative turnover curve (in yuan)
// for code on targetDate ("YYYY-MM-DD").
// Fallback chain:
//  1. Tencent day/query (1-min cumulative, last 5 trading days)
//  2. Eastmoney trends2/get (1-min per-minute turnover, last 5 trading days)
//  3. Eastmoney kline/get?klt=5 (5-min interpolated, ~30+ trading days)
func (c *Client) FetchAShareIntradayCumAmounts(ctx context.Context, code, targetDate string, useProxy bool) ([]float64, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	code6, prefixed, _, err := NormalizeAShareCode(code)
	if err != nil {
		return nil, "", err
	}
	dateNorm := strings.TrimSpace(targetDate)
	if len(dateNorm) >= 10 {
		dateNorm = dateNorm[:10]
	}
	if _, parseErr := time.Parse("2006-01-02", dateNorm); parseErr != nil {
		return nil, "", fmt.Errorf("%w: 无效的目标日期：%s", ErrInvalidInput, targetDate)
	}

	txSymbol := prefixed + code6
	mktFlag := 0
	if prefixed == "sh" {
		mktFlag = 1
	}
	emSecID := fmt.Sprintf("%d.%s", mktFlag, code6)

	now := c.now()
	todayStr := now.In(shanghaiLoc).Format("2006-01-02")
	cacheable := dateNorm < todayStr || !IsAShareTradingNow(now)
	cacheKey := txSymbol + ":" + dateNorm
	if cacheable {
		if cached, ok := c.ashareIntradayCache.Get(cacheKey); ok && len(cached.curve) == IntradayMinuteSlots {
			cp := make([]float64, len(cached.curve))
			copy(cp, cached.curve)
			return cp, cached.source, nil
		}
	}

	store := func(curve []float64, src string) ([]float64, string, error) {
		if cacheable {
			cp := make([]float64, len(curve))
			copy(cp, curve)
			c.ashareIntradayCache.Set(cacheKey, cachedIntradayCurve{curve: cp, source: src})
		}
		return curve, src, nil
	}

	curve, txErr := c.fetchIntradayTencentDayQuery(ctx, txSymbol, dateNorm, useProxy)
	if txErr == nil && len(curve) == IntradayMinuteSlots {
		return store(curve, "tx_day")
	}
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}

	curve, emErr := c.fetchIntradayEastmoneyTrends2(ctx, emSecID, dateNorm, useProxy)
	if emErr == nil && len(curve) == IntradayMinuteSlots {
		return store(curve, "em_trends")
	}
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}

	curve, k5Err := c.fetchIntradayEastmoney5Min(ctx, emSecID, dateNorm, useProxy)
	if k5Err == nil && len(curve) == IntradayMinuteSlots {
		return store(curve, "em_k5")
	}
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}

	return nil, "", fmt.Errorf("未能获取 %s 在 %s 的分时成交额（tx=%v; trends=%v; k5=%v）", txSymbol, dateNorm, txErr, emErr, k5Err)
}

type tencentDayQueryResp struct {
	Code FlexInt `json:"code"`
	Data map[string]struct {
		Data []struct {
			Date string   `json:"date"`
			Data []string `json:"data"`
		} `json:"data"`
	} `json:"data"`
}

func (c *Client) fetchIntradayTencentDayQuery(ctx context.Context, txSymbol, targetDate string, useProxy bool) ([]float64, error) {
	httpClient := c.ashareHTTP(useProxy)
	reqURL := c.endpoints.TencentDayQueryURL + "?code=" + url.QueryEscape(txSymbol)

	reqCtx, cancel := context.WithTimeout(ctx, intradayFetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	req.Header.Set("Referer", tencentSnapshotReferer)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tencent day/query HTTP %d", resp.StatusCode)
	}
	var payload tencentDayQueryResp
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	if payload.Code.Valid && payload.Code.Val != 0 {
		return nil, fmt.Errorf("tencent day/query code=%d", payload.Code.Val)
	}
	node, ok := payload.Data[txSymbol]
	if !ok {
		return nil, errors.New("tencent day/query missing symbol")
	}

	compactDate := strings.ReplaceAll(targetDate, "-", "")
	var dayRows []string
	for _, d := range node.Data {
		if strings.TrimSpace(d.Date) == compactDate {
			dayRows = d.Data
			break
		}
	}
	if len(dayRows) == 0 {
		return nil, fmt.Errorf("tencent day/query missing date %s", targetDate)
	}

	curve := make([]float64, IntradayMinuteSlots)
	seen := make([]bool, IntradayMinuteSlots)
	anyValid := false

	for _, line := range dayRows {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		hh, mm, okTime := parseMinuteClock(fields[0])
		if !okTime {
			continue
		}
		// Ignore post-close fixed-price rows (e.g. 15:01..15:30).
		if hh*60+mm > 15*60 {
			continue
		}
		slot, okSlot := MinuteSlotFromHHMM(hh, mm)
		if !okSlot {
			continue
		}
		cumAmt, okAmt := parseFlexFloatString(fields[3])
		if !okAmt || cumAmt < 0 {
			continue
		}
		if !seen[slot] || cumAmt > curve[slot] {
			curve[slot] = cumAmt
			seen[slot] = true
			anyValid = true
		}
	}
	if !anyValid {
		return nil, errors.New("tencent day/query empty valid rows")
	}
	return normalizeMonotonicCurve(curve, seen), nil
}

type eastmoneyTrends2Resp struct {
	Data *struct {
		Code   string   `json:"code"`
		Name   string   `json:"name"`
		Trends []string `json:"trends"`
	} `json:"data"`
}

func (c *Client) fetchIntradayEastmoneyTrends2(ctx context.Context, emSecID, targetDate string, useProxy bool) ([]float64, error) {
	httpClient := c.ashareHTTP(useProxy)
	q := url.Values{}
	q.Set("secid", emSecID)
	q.Set("ndays", "5")
	q.Set("iscr", "0")
	q.Set("ut", defaultEastmoneyUT2)
	q.Set("fields1", "f1,f2,f3,f4,f5,f6,f7,f8,f9,f10,f11,f12,f13")
	q.Set("fields2", "f51,f52,f53,f54,f55,f56,f57,f58")
	reqURL := c.endpoints.EastmoneyTrends2URL + "?" + q.Encode()

	reqCtx, cancel := context.WithTimeout(ctx, intradayFetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	req.Header.Set("Referer", eastmoneyReferer)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("eastmoney trends2 HTTP %d", resp.StatusCode)
	}
	var payload eastmoneyTrends2Resp
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	if payload.Data == nil || len(payload.Data.Trends) == 0 {
		return nil, errors.New("eastmoney trends2 empty")
	}

	perSlot := make([]float64, IntradayMinuteSlots)
	foundDay := false
	for _, line := range payload.Data.Trends {
		parts := strings.Split(line, ",")
		if len(parts) < 7 {
			continue
		}
		ts := strings.TrimSpace(parts[0])
		if !strings.HasPrefix(ts, targetDate+" ") {
			continue
		}
		foundDay = true
		timePart := strings.TrimSpace(ts[len(targetDate)+1:])
		hh, mm, okTime := parseMinuteClock(timePart)
		if !okTime || hh*60+mm > 15*60 {
			continue
		}
		slot, okSlot := MinuteSlotFromHHMM(hh, mm)
		if !okSlot {
			continue
		}
		amt, okAmt := ParseFlexFloat(parts[6])
		if !okAmt || amt < 0 {
			continue
		}
		perSlot[slot] += amt
	}
	if !foundDay {
		return nil, fmt.Errorf("eastmoney trends2 missing date %s", targetDate)
	}

	curve := make([]float64, IntradayMinuteSlots)
	running := 0.0
	for i := 0; i < IntradayMinuteSlots; i++ {
		running += perSlot[i]
		curve[i] = roundToEven(running, 2)
	}
	return curve, nil
}

func (c *Client) fetchIntradayEastmoney5Min(ctx context.Context, emSecID, targetDate string, useProxy bool) ([]float64, error) {
	httpClient := c.ashareHTTP(useProxy)
	q := url.Values{}
	q.Set("secid", emSecID)
	q.Set("fields1", "f1,f2,f3,f4,f5,f6")
	q.Set("fields2", "f51,f52,f53,f54,f55,f56,f57")
	q.Set("klt", "5")
	q.Set("fqt", "1")
	q.Set("end", "20500101")
	q.Set("lmt", "2500")
	reqURL := c.endpoints.EastmoneyKlineURL + "?" + q.Encode()

	reqCtx, cancel := context.WithTimeout(ctx, intradayFetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	req.Header.Set("Referer", eastmoneyReferer)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("eastmoney 5m kline HTTP %d", resp.StatusCode)
	}
	var payload eastmoneyKlineResp
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	if payload.Data == nil || len(payload.Data.Klines) == 0 {
		return nil, errors.New("eastmoney 5m kline empty")
	}

	type bucket struct {
		slot int
		amt  float64
	}
	buckets := make([]bucket, 0, 48)
	for _, line := range payload.Data.Klines {
		parts := strings.Split(line, ",")
		if len(parts) < 7 {
			continue
		}
		ts := strings.TrimSpace(parts[0])
		if !strings.HasPrefix(ts, targetDate+" ") {
			continue
		}
		timePart := strings.TrimSpace(ts[len(targetDate)+1:])
		hh, mm, okTime := parseMinuteClock(timePart)
		if !okTime || hh*60+mm > 15*60 {
			continue
		}
		slot, okSlot := MinuteSlotFromHHMM(hh, mm)
		if !okSlot {
			continue
		}
		amt, okAmt := ParseFlexFloat(parts[6])
		if !okAmt || amt < 0 {
			continue
		}
		buckets = append(buckets, bucket{slot: slot, amt: amt})
	}
	if len(buckets) == 0 {
		return nil, fmt.Errorf("eastmoney 5m kline missing date %s", targetDate)
	}

	curve := make([]float64, IntradayMinuteSlots)
	seen := make([]bool, IntradayMinuteSlots)
	prevSlot := -1
	prevCum := 0.0
	for _, b := range buckets {
		nextCum := prevCum + b.amt
		if b.slot <= prevSlot {
			curve[b.slot] = roundToEven(nextCum, 2)
			seen[b.slot] = true
			prevCum = nextCum
			continue
		}
		span := b.slot - prevSlot
		for s := prevSlot + 1; s <= b.slot; s++ {
			frac := float64(s-prevSlot) / float64(span)
			curve[s] = roundToEven(prevCum+b.amt*frac, 2)
			seen[s] = true
		}
		prevSlot = b.slot
		prevCum = nextCum
	}
	return normalizeMonotonicCurve(curve, seen), nil
}

func normalizeMonotonicCurve(curve []float64, seen []bool) []float64 {
	running := 0.0
	for i := 0; i < len(curve); i++ {
		if seen[i] && curve[i] > running {
			running = curve[i]
		}
		curve[i] = roundToEven(running, 2)
	}
	return curve
}
