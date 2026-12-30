package market

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

const (
	liveQuoteBatchSize      = 60
	liveQuoteMaxConcurrency = 3
)

type liveCodeItem struct {
	code6    string
	txSymbol string
	emSecID  string
}

// FetchLiveQuotes fetches real-time A-share quotes using Tencent qt.gtimg.cn
// with Eastmoney push2 ulist.np/get fallback, over the direct tcp4 A-share client.
func (c *Client) FetchLiveQuotes(ctx context.Context, codes []string) ([]LiveQuote, error) {
	return c.FetchLiveQuotesWithOptions(ctx, codes, LiveQuoteOptions{})
}

// FetchLiveQuotesWithOptions fetches real-time A-share quotes with optional field/mode settings.
func (c *Client) FetchLiveQuotesWithOptions(ctx context.Context, codes []string, opts LiveQuoteOptions) ([]LiveQuote, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(codes) == 0 {
		return []LiveQuote{}, nil
	}

	items := make([]liveCodeItem, 0, len(codes))
	seen := make(map[string]struct{}, len(codes))
	for _, raw := range codes {
		code6, prefixed, _, err := NormalizeAShareCode(raw)
		if err != nil {
			continue
		}
		if _, dup := seen[code6]; dup {
			continue
		}
		seen[code6] = struct{}{}
		mktFlag := 0
		if prefixed == "sh" {
			mktFlag = 1
		}
		items = append(items, liveCodeItem{
			code6:    code6,
			txSymbol: prefixed + code6,
			emSecID:  fmt.Sprintf("%d.%s", mktFlag, code6),
		})
	}
	if len(items) == 0 {
		return []LiveQuote{}, fmt.Errorf("%w: 没有有效的 A 股代码", ErrInvalidInput)
	}

	quotes, txErr := c.fetchLiveQuotesTencent(ctx, items)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if txErr == nil {
		return orderLiveQuotes(items, quotes), nil
	}

	// If Tencent succeeded partially (some batches failed), only backfill missing items via Eastmoney.
	fallbackItems := items
	if len(quotes) > 0 {
		missing := make([]liveCodeItem, 0, len(items)-len(quotes))
		for _, it := range items {
			if _, ok := quotes[it.code6]; !ok {
				missing = append(missing, it)
			}
		}
		if len(missing) == 0 {
			return orderLiveQuotes(items, quotes), nil
		}
		fallbackItems = missing
	}

	emQuotes, emErr := c.fetchLiveQuotesEastmoney(ctx, fallbackItems, opts)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(quotes) > 0 {
		for k, v := range emQuotes {
			quotes[k] = v
		}
		return orderLiveQuotes(items, quotes), nil
	}
	if emErr == nil {
		return orderLiveQuotes(items, emQuotes), nil
	}

	return nil, fmt.Errorf("未能获取到实时行情（tx=%v; em=%v）", txErr, emErr)
}

func orderLiveQuotes(items []liveCodeItem, byCode map[string]LiveQuote) []LiveQuote {
	out := make([]LiveQuote, 0, len(byCode))
	for _, it := range items {
		if q, ok := byCode[it.code6]; ok {
			out = append(out, q)
		}
	}
	return out
}

func chunkLiveCodeItems(items []liveCodeItem, size int) [][]liveCodeItem {
	if size <= 0 {
		size = liveQuoteBatchSize
	}
	chunks := make([][]liveCodeItem, 0, (len(items)+size-1)/size)
	for start := 0; start < len(items); start += size {
		end := start + size
		if end > len(items) {
			end = len(items)
		}
		chunks = append(chunks, items[start:end])
	}
	return chunks
}

func runLiveQuoteBatches(
	ctx context.Context,
	items []liveCodeItem,
	fetchBatch func(context.Context, []liveCodeItem) (map[string]LiveQuote, error),
) (map[string]LiveQuote, error) {
	chunks := chunkLiveCodeItems(items, liveQuoteBatchSize)
	results := make([]map[string]LiveQuote, len(chunks))
	errs := make([]error, len(chunks))

	workers := liveQuoteMaxConcurrency
	if len(chunks) < workers {
		workers = len(chunks)
	}
	if workers <= 1 {
		for i, chunk := range chunks {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			results[i], errs[i] = fetchBatch(ctx, chunk)
		}
	} else {
		jobs := make(chan int, len(chunks))
		for i := range chunks {
			jobs <- i
		}
		close(jobs)

		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					if ctx.Err() != nil {
						return
					}
					results[idx], errs[idx] = fetchBatch(ctx, chunks[idx])
				}
			}()
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}

	out := make(map[string]LiveQuote, len(items))
	var firstErr error
	for i := range chunks {
		if errs[i] != nil && firstErr == nil {
			firstErr = errs[i]
		}
		for k, v := range results[i] {
			out[k] = v
		}
	}

	if len(out) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return out, nil
	}
	return out, firstErr
}

func (c *Client) fetchLiveQuotesTencent(ctx context.Context, items []liveCodeItem) (map[string]LiveQuote, error) {
	httpClient := c.ashareHTTP(c.ashareUseProxy)
	return runLiveQuoteBatches(ctx, items, func(ctx context.Context, batch []liveCodeItem) (map[string]LiveQuote, error) {
		syms := make([]string, len(batch))
		for i, it := range batch {
			syms[i] = it.txSymbol
		}

		reqURL := c.endpoints.TencentQuoteURL + strings.Join(syms, ",") + "&_=" + strconv.FormatInt(c.now().UnixMilli(), 10)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", DefaultUserAgent)
		req.Header.Set("Referer", tencentSnapshotReferer)

		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("tencent live quote HTTP %d", resp.StatusCode)
		}

		part := make(map[string]LiveQuote, len(batch))
		if parseTencentQuoteBody(body, part) == 0 {
			return nil, errors.New("tencent live quotes returned empty")
		}
		return part, nil
	})
}

// parseTencentQuoteBody extracts ASCII numeric fields from Tencent qt.gtimg.cn responses
// without needing an external GBK decoder. It safely skips GBK 2-byte sequences so a rare
// trail byte equal to 0x7E ('~') inside parts[1] (stock name) cannot corrupt field alignment.
// It returns the number of valid quote records parsed (including suspended stocks with price <= 0).
func parseTencentQuoteBody(body []byte, out map[string]LiveQuote) int {
	parsedRecords := 0
	prefix := []byte("v_")
	offset := 0
	for offset < len(body) {
		idx := bytes.Index(body[offset:], prefix)
		if idx < 0 {
			break
		}
		pos := offset + idx + len(prefix)
		eqIdx := bytes.IndexByte(body[pos:], '=')
		if eqIdx < 0 {
			break
		}
		sym := string(bytes.TrimSpace(body[pos : pos+eqIdx]))
		valStart := pos + eqIdx + 1
		if valStart >= len(body) || body[valStart] != '"' {
			offset = valStart
			continue
		}
		valStart++
		valEndRel := bytes.IndexByte(body[valStart:], '"')
		if valEndRel < 0 {
			break
		}
		rawVal := body[valStart : valStart+valEndRel]
		offset = valStart + valEndRel + 1

		parts := splitTencentGBKFields(rawVal)
		if len(parts) < 38 {
			continue
		}
		parsedRecords++
		code := strings.TrimSpace(parts[2])
		if code == "" && len(sym) > 2 {
			code = sym[2:]
		}
		price, ok := parseFlexFloatString(parts[3])
		if !ok || price <= 0 {
			continue
		}
		prevClose, _ := parseFlexFloatString(parts[4])
		openPrice, _ := parseFlexFloatString(parts[5])
		volume, _ := parseFlexFloatString(parts[6])
		quoteTime := strings.TrimSpace(parts[30])
		changePct, _ := parseFlexFloatString(parts[32])
		high, _ := parseFlexFloatString(parts[33])
		low, _ := parseFlexFloatString(parts[34])

		var amountYuan float64
		hasExactAmt := false
		if slashParts := strings.Split(parts[35], "/"); len(slashParts) >= 3 {
			if exact, ok := parseFlexFloatString(slashParts[2]); ok && exact >= 0 {
				amountYuan = exact
				hasExactAmt = true
			}
		}
		if !hasExactAmt {
			if amtWan, ok := parseFlexFloatString(parts[37]); ok && amtWan >= 0 {
				amountYuan = amtWan * 10000.0
			}
		}

		out[code] = LiveQuote{
			Code:      code,
			Price:     price,
			PrevClose: prevClose,
			ChangePct: changePct,
			Amount:    amountYuan,
			High:      high,
			Low:       low,
			Open:      openPrice,
			Volume:    volume,
			Time:      quoteTime,
			Source:    "腾讯实时",
		}
	}
	return parsedRecords
}

func splitTencentGBKFields(raw []byte) []string {
	fields := make([]string, 0, 48)
	start := 0
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		// GBK lead byte is 0x81..0xFE; skip the paired trail byte so 0x7E cannot act as '~'.
		if b >= 0x81 && b <= 0xFE && i+1 < len(raw) {
			i++
			continue
		}
		if b == '~' {
			fields = append(fields, string(raw[start:i]))
			start = i + 1
		}
	}
	fields = append(fields, string(raw[start:]))
	return fields
}

type eastmoneyUlistResp struct {
	Data *struct {
		Diff []map[string]any `json:"diff"`
	} `json:"data"`
}

func (c *Client) fetchLiveQuotesEastmoney(ctx context.Context, items []liveCodeItem, opts LiveQuoteOptions) (map[string]LiveQuote, error) {
	httpClient := c.ashareHTTP(c.ashareUseProxy)
	fields := "f12,f2,f18,f3,f6,f15,f16,f17,f5"
	if opts.Lite {
		fields = "f12,f2,f3,f6"
	}

	return runLiveQuoteBatches(ctx, items, func(ctx context.Context, batch []liveCodeItem) (map[string]LiveQuote, error) {
		secids := make([]string, len(batch))
		for i, it := range batch {
			secids[i] = it.emSecID
		}

		q := url.Values{}
		q.Set("fltt", "2")
		q.Set("fields", fields)
		q.Set("secids", strings.Join(secids, ","))
		reqURL := c.endpoints.EastmoneyUlistURL + "?" + q.Encode()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", DefaultUserAgent)
		req.Header.Set("Referer", eastmoneyReferer)

		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return nil, fmt.Errorf("eastmoney live quote HTTP %d", resp.StatusCode)
		}

		var payload eastmoneyUlistResp
		decErr := json.NewDecoder(io.LimitReader(resp.Body, maxUpstreamBodyBytes)).Decode(&payload)
		_ = resp.Body.Close()
		if decErr != nil {
			return nil, decErr
		}
		part := make(map[string]LiveQuote, len(batch))
		if payload.Data == nil {
			return nil, errors.New("eastmoney live quotes returned empty data")
		}
		for _, row := range payload.Data.Diff {
			code := strings.TrimSpace(asString(row["f12"]))
			price, ok := ParseFlexFloat(row["f2"])
			if code == "" || !ok || price <= 0 {
				continue
			}
			changePct, _ := ParseFlexFloat(row["f3"])
			amount, _ := ParseFlexFloat(row["f6"])
			item := LiveQuote{
				Code:      code,
				Price:     price,
				ChangePct: changePct,
				Amount:    amount,
				Source:    "东财实时",
			}
			if !opts.Lite {
				item.PrevClose, _ = ParseFlexFloat(row["f18"])
				item.High, _ = ParseFlexFloat(row["f15"])
				item.Low, _ = ParseFlexFloat(row["f16"])
				item.Open, _ = ParseFlexFloat(row["f17"])
				item.Volume, _ = ParseFlexFloat(row["f5"])
			}
			part[code] = item
		}
		return part, nil
	})
}
