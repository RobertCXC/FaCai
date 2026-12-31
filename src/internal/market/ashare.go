package market

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	eastmoneyFSAshare              = "m:0+t:6,m:0+t:80,m:1+t:2,m:1+t:23"
	eastmoneyFSAshareWithBSE       = "m:0+t:6,m:0+t:80,m:1+t:2,m:1+t:23,m:0+t:81+s:2048"
	eastmoneyClistFields           = "f2,f3,f5,f6,f7,f8,f10,f12,f13,f14,f20,f24,f26,f100"
	eastmoneyMinimalTurnoverFields = "f12,f13,f14,f100"
	tencentRankPageSize    = 200
	tencentRankMaxOffset   = 6000
	eastmoneyMaxPages      = 65
	sinaMaxPages           = 50
	sinaPageSize           = 80
	defaultEastmoneyUT     = "bd1d9ddb04089700cf9c27f6f7426281"
	tencentSnapshotReferer = "https://gu.qq.com/"
	eastmoneyReferer       = "https://quote.eastmoney.com/"
	sinaReferer            = "https://vip.stock.finance.sina.com.cn/"
)

var cnSymbolRe = regexp.MustCompile(`^(?:(SH|SZ)(\d{6})|(\d{6})(?:\.(SH|SZ))?)$`)

// IsAShareTradingNow reports whether now falls within A-share trading/pre-close hours
// (Mon-Fri 09:15 <= HH:MM < 15:05 in Asia/Shanghai), matching ashare_screener.py.
func IsAShareTradingNow(now time.Time) bool {
	sh := now.In(shanghaiLoc)
	if sh.Weekday() == time.Saturday || sh.Weekday() == time.Sunday {
		return false
	}
	hm := sh.Hour()*60 + sh.Minute()
	return hm >= (9*60+15) && hm < (15*60+5)
}

// ClassifyAShareBoard returns the board name for a 6-digit A-share code.
func ClassifyAShareBoard(code6 string) string {
	switch {
	case strings.HasPrefix(code6, "688"), strings.HasPrefix(code6, "689"):
		return "科创板"
	case strings.HasPrefix(code6, "300"), strings.HasPrefix(code6, "301"):
		return "创业板"
	case strings.HasPrefix(code6, "60"):
		return "沪主板"
	case strings.HasPrefix(code6, "00"):
		return "深主板"
	default:
		return "其他"
	}
}

func ashareMarketPrefix(code6 string, marketFlag *int) (string, int) {
	if marketFlag != nil && (*marketFlag == 0 || *marketFlag == 1) {
		if *marketFlag == 1 {
			return "sh", 1
		}
		return "sz", 0
	}
	if strings.HasPrefix(code6, "6") || strings.HasPrefix(code6, "9") {
		return "sh", 1
	}
	return "sz", 0
}

// IsSTAShareName reports whether the stock name indicates ST / *ST / PT / delisting risk.
func IsSTAShareName(name string) bool {
	upper := strings.ToUpper(strings.TrimSpace(name))
	if upper == "" {
		return false
	}
	return strings.Contains(upper, "ST") || strings.Contains(upper, "退") || strings.Contains(upper, "PT")
}

// IsExcludedAShareName matches ashare_screener.py's exclusion rules: empty, ST/退/PT, or IPO N/C prefixes.
func IsExcludedAShareName(name string) bool {
	upper := strings.ToUpper(strings.TrimSpace(name))
	if upper == "" {
		return true
	}
	if IsSTAShareName(upper) {
		return true
	}
	return strings.HasPrefix(upper, "N") || strings.HasPrefix(upper, "C")
}

// NormalizeAShareCode validates and normalizes user-entered A-share codes
// (e.g. "600519", "SH600519", "300750.SZ") into (code6, prefixed "sh"|"sz", board, error).
func NormalizeAShareCode(raw string) (code6, prefixed, board string, err error) {
	cleaned := strings.ToUpper(strings.TrimSpace(raw))
	if cleaned == "" {
		return "", "", "", fmt.Errorf("%w: 请输入股票代码", ErrInvalidInput)
	}
	m := cnSymbolRe.FindStringSubmatch(cleaned)
	if m == nil {
		return "", "", "", fmt.Errorf("%w: 无效的 A 股代码格式：%s（请输入 6 位沪深代码，如 600519 或 300750.SZ）", ErrInvalidInput, raw)
	}
	prefixPart, codeFromPrefix, codeFromSuffix, suffixPart := m[1], m[2], m[3], m[4]
	if codeFromPrefix != "" {
		code6 = codeFromPrefix
	} else {
		code6 = codeFromSuffix
	}
	explicitMkt := strings.ToLower(prefixPart)
	if explicitMkt == "" {
		explicitMkt = strings.ToLower(suffixPart)
	}

	if !(strings.HasPrefix(code6, "60") ||
		strings.HasPrefix(code6, "688") ||
		strings.HasPrefix(code6, "689") ||
		strings.HasPrefix(code6, "00") ||
		strings.HasPrefix(code6, "30")) {
		return "", "", "", fmt.Errorf("%w: 暂不支持的 A 股代码前缀：%s（仅支持沪深主板/创业板/科创板）", ErrInvalidInput, code6)
	}

	prefixed, _ = ashareMarketPrefix(code6, nil)
	if explicitMkt != "" && explicitMkt != prefixed {
		return "", "", "", fmt.Errorf("%w: A 股代码 %s 归属交易所应为 .%s，而非 .%s", ErrInvalidInput, code6, strings.ToUpper(prefixed), strings.ToUpper(explicitMkt))
	}
	return code6, prefixed, ClassifyAShareBoard(code6), nil
}

// AShareEastmoneyURL builds the Eastmoney quote page URL for a 6-digit A-share code.
func AShareEastmoneyURL(code6 string) string {
	code := strings.TrimSpace(code6)
	if len(code) < 6 {
		code = strings.Repeat("0", 6-len(code)) + code
	}
	prefix, _ := ashareMarketPrefix(code, nil)
	return fmt.Sprintf("https://quote.eastmoney.com/%s%s.html", prefix, code)
}

func isStarBoard(code6 string) bool {
	return strings.HasPrefix(code6, "688") || strings.HasPrefix(code6, "689")
}

type tencentSnapshotSource struct {
	client *Client
	label  string
}

func (s tencentSnapshotSource) Name() string { return s.label }
func (s tencentSnapshotSource) fetchSnapshots(ctx context.Context, q ashareSnapshotQuery) ([]AShareSnapshot, error) {
	return s.client.fetchTencentSnapshotsWithOpts(ctx, q.MinDayAmountYuan, q.MaxRawCount, q.IncludeBSE, q.UseProxy)
}

type eastmoneySnapshotSource struct {
	client *Client
	label  string
}

func (s eastmoneySnapshotSource) Name() string { return s.label }
func (s eastmoneySnapshotSource) fetchSnapshots(ctx context.Context, q ashareSnapshotQuery) ([]AShareSnapshot, error) {
	return s.client.fetchEastmoneySnapshotsWithOpts(ctx, q.Strategy, q.EnableEarlyStop, q.ForceTurnover, q.MaxRawCount, q.IncludeBSE, q.UseProxy)
}

type sinaSnapshotSource struct {
	client *Client
	label  string
}

func (s sinaSnapshotSource) Name() string { return s.label }
func (s sinaSnapshotSource) fetchSnapshots(ctx context.Context, q ashareSnapshotQuery) ([]AShareSnapshot, error) {
	return s.client.fetchSinaSnapshotsWithOpts(ctx, q.MinDayAmountYuan, q.MaxRawCount, q.UseProxy)
}

type tencentDailySource struct{ client *Client }

func (s tencentDailySource) Name() string { return "tx" }
func (s tencentDailySource) fetchDaily(ctx context.Context, txSymbol, _ string, limit int, useProxy bool) ([]Bar, error) {
	return s.client.fetchAShareDailyTencent(ctx, txSymbol, limit, useProxy)
}

type eastmoneyDailySource struct{ client *Client }

func (s eastmoneyDailySource) Name() string { return "em" }
func (s eastmoneyDailySource) fetchDaily(ctx context.Context, _, emSecID string, limit int, useProxy bool) ([]Bar, error) {
	return s.client.fetchAShareDailyEastmoney(ctx, emSecID, limit, useProxy)
}

func (c *Client) runSnapshotFallback(ctx context.Context, q ashareSnapshotQuery, sources []AShareSnapshotSource) ([]AShareSnapshot, string, []error, error) {
	named := make([]namedSource[[]AShareSnapshot], len(sources))
	for i, src := range sources {
		s := src
		named[i] = namedSource[[]AShareSnapshot]{
			label: s.Name(),
			fn: func(ctx context.Context) ([]AShareSnapshot, error) {
				return s.fetchSnapshots(ctx, q)
			},
		}
	}
	return fetchWithFallback(ctx, named, func(r []AShareSnapshot) bool { return len(r) > 0 })
}

// FetchAShareSnapshots fetches A-share market snapshots using the fallback chain:
// Tencent rank (with optional turnover early-stop) -> Eastmoney clist -> Sina HQ list.
func (c *Client) FetchAShareSnapshots(ctx context.Context, opts AShareSnapshotOptions) ([]AShareSnapshot, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	minDayAmountYuan := 0.0
	if opts.EarlyStopMinAmountYi > 0 {
		minDayAmountYuan = opts.EarlyStopMinAmountYi * 1e8
	}
	q := ashareSnapshotQuery{
		Strategy:         opts.Strategy,
		MinDayAmountYuan: minDayAmountYuan,
		EnableEarlyStop:  opts.EarlyStopMinAmountYi > 0,
		UseProxy:         opts.UseProxy,
	}
	rows, src, errs, ctxErr := c.runSnapshotFallback(ctx, q, []AShareSnapshotSource{
		tencentSnapshotSource{client: c, label: "腾讯财经"},
		eastmoneySnapshotSource{client: c, label: "东方财富(备用)"},
		sinaSnapshotSource{client: c, label: "新浪财经(备用)"},
	})
	if ctxErr != nil {
		return nil, "", ctxErr
	}
	if src != "" {
		return rows, src, nil
	}
	return nil, "", fmt.Errorf("腾讯、东方财富与新浪财经快照接口均不可用（tx=%v; em=%v; sina=%v）", errs[0], errs[1], errs[2])
}

// FetchAShareTopTurnover fetches only the topN A-share stocks sorted by daily turnover descending
// (including BSE/ST in the raw rank cut so callers can filter them out without backfilling).
func (c *Client) FetchAShareTopTurnover(ctx context.Context, topN int, useProxy bool) ([]AShareSnapshot, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if topN <= 0 {
		topN = 2500
	}
	q := ashareSnapshotQuery{
		ForceTurnover: true,
		MaxRawCount:   topN,
		IncludeBSE:    true,
		UseProxy:      useProxy,
	}
	rows, src, errs, ctxErr := c.runSnapshotFallback(ctx, q, []AShareSnapshotSource{
		tencentSnapshotSource{client: c, label: "腾讯财经(成交额榜)"},
		eastmoneySnapshotSource{client: c, label: "东方财富(成交额榜)"},
		sinaSnapshotSource{client: c, label: "新浪财经(成交额榜)"},
	})
	if ctxErr != nil {
		return nil, "", ctxErr
	}
	if src != "" {
		return rows, src, nil
	}
	return nil, "", fmt.Errorf("腾讯、东方财富与新浪财经成交额排行接口均不可用（tx=%v; em=%v; sina=%v）", errs[0], errs[1], errs[2])
}

type tencentRankResp struct {
	Code FlexInt `json:"code"`
	Data struct {
		RankList []tencentRankItem `json:"rank_list"`
	} `json:"data"`
}

type tencentRankItem struct {
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	ZXJ      FlexFloat `json:"zxj"`
	ZDF      FlexFloat `json:"zdf"`
	ZF       FlexFloat `json:"zf"`
	Volume   FlexFloat `json:"volume"`
	Turnover FlexFloat `json:"turnover"` // 万元
	HSL      FlexFloat `json:"hsl"`
	LB       FlexFloat `json:"lb"`
	ZSZ      FlexFloat `json:"zsz"`  // 亿元
	LTSZ     FlexFloat `json:"ltsz"` // 亿元
	PE       FlexFloat `json:"pe"`
	ZDFD60   FlexFloat `json:"zdf_d60"`
	ZDFW52   FlexFloat `json:"zdf_w52"`
	State    string    `json:"state"`
}

const (
	tencentKlineTimeout    = 5 * time.Second
	tencentKlineMaxRetries = 2
	tencentKlineBackoff    = 150 * time.Millisecond
)

func (c *Client) fetchTencentRankPage(ctx context.Context, httpClient *http.Client, offset int) ([]tencentRankItem, error) {
	q := url.Values{}
	q.Set("_appver", "11.17.0")
	q.Set("board_code", "aStock")
	q.Set("sort_type", "turnover")
	q.Set("direct", "down")
	q.Set("offset", strconv.Itoa(offset))
	q.Set("count", strconv.Itoa(tencentRankPageSize))
	reqURL := c.endpoints.TencentRankURL + "?" + q.Encode()

	items, err := retryWithBackoff(
		ctx,
		3,
		func(attempt int) time.Duration {
			return time.Duration(200*(attempt+1)) * time.Millisecond
		},
		c.sleepFn,
		func(_ int) ([]tencentRankItem, bool, error) {
			payload, status, err := doJSON[tencentRankResp](ctx, c, httpClient, http.MethodGet, reqURL, nil, RequestOptions{
				Headers: map[string]string{"Referer": tencentSnapshotReferer},
			})
			if err != nil {
				if status != 0 && status != http.StatusOK {
					return nil, true, fmt.Errorf("tencent rank HTTP %d", status)
				}
				return nil, true, err
			}
			if !payload.Code.Valid || payload.Code.Val != 0 {
				return nil, true, fmt.Errorf("tencent rank code=%d", payload.Code.Val)
			}
			return payload.Data.RankList, false, nil
		},
	)
	if err != nil {
		return nil, fmt.Errorf("腾讯行情排行接口不可用（offset=%d）: %w", offset, err)
	}
	return items, nil
}

func (c *Client) fetchTencentSnapshotsWithOpts(ctx context.Context, minDayAmountYuan float64, maxRawCount int, includeBSE bool, useProxy bool) ([]AShareSnapshot, error) {
	httpClient := c.ashareHTTP(useProxy)
	rows := make([]AShareSnapshot, 0)
	seen := make(map[string]struct{})
	minTurnoverWan := minDayAmountYuan / 1e4

	appendPage := func(rankList []tencentRankItem) bool {
		for _, item := range rankList {
			rawCode := strings.ToLower(strings.TrimSpace(item.Code))
			isSH := strings.HasPrefix(rawCode, "sh")
			isSZ := strings.HasPrefix(rawCode, "sz")
			isBJ := includeBSE && strings.HasPrefix(rawCode, "bj")
			if len(rawCode) != 8 || (!isSH && !isSZ && !isBJ) {
				continue
			}
			mktPrefix := rawCode[:2]
			code6 := rawCode[2:]
			if _, dup := seen[code6]; dup {
				continue
			}
			seen[code6] = struct{}{}

			mktFlag := 0
			if mktPrefix == "sh" {
				mktFlag = 1
			}
			meta := BuildAShareSymbolMeta(code6, &mktFlag, isBJ)
			var amtYuan *float64
			if item.Turnover.Valid {
				v := item.Turnover.Val * 1e4
				amtYuan = &v
			}
			name := strings.TrimSpace(item.Name)
			rows = append(rows, AShareSnapshot{
				Code:         meta.Code6,
				Symbol:       meta.StdSym,
				TxSymbol:     rawCode,
				EMSecID:      meta.EMSecID,
				Name:         name,
				Board:        meta.Board,
				Close:        item.ZXJ.Ptr(),
				ChangePct:    item.ZDF.Ptr(),
				AmplitudePct: item.ZF.Ptr(),
				TurnoverRate: item.HSL.Ptr(),
				VolRatio:     item.LB.Ptr(),
				Volume:       item.Volume.Ptr(),
				Amount:       amtYuan,
				MarketCapYi:  item.ZSZ.Ptr(),
				FloatCapYi:   item.LTSZ.Ptr(),
				PE:           item.PE.Ptr(),
				Perf60D:      item.ZDFD60.Ptr(),
				Perf52W:      item.ZDFW52.Ptr(),
				State:        strings.TrimSpace(item.State),
				IsST:         IsSTAShareName(name),
			})
			if maxRawCount > 0 && len(rows) >= maxRawCount {
				return true
			}
		}
		if len(rankList) < tencentRankPageSize {
			return true
		}
		if minTurnoverWan > 0 {
			last := rankList[len(rankList)-1]
			if last.Turnover.Valid && last.Turnover.Val < minTurnoverWan {
				return true
			}
		}
		return false
	}

	// Fast-path when caller wants an exact top-N slice: fetch all needed pages concurrently in one pass.
	if maxRawCount > 0 {
		numPages := (maxRawCount + tencentRankPageSize - 1) / tencentRankPageSize
		if numPages < 1 {
			numPages = 1
		}
		offsets := make([]int, numPages)
		for p := 0; p < numPages; p++ {
			offsets[p] = p * tencentRankPageSize
		}
		pages, pageErrs, ctxErr := runBounded(ctx, offsets, min(numPages, 10), func(ctx context.Context, off int) ([]tencentRankItem, error) {
			return c.fetchTencentRankPage(ctx, httpClient, off)
		})
		if ctxErr != nil {
			return nil, ctxErr
		}
		for p, items := range pages {
			if pageErrs[p] != nil {
				if p == 0 {
					return nil, pageErrs[p]
				}
				break
			}
			if len(items) == 0 || appendPage(items) {
				break
			}
		}
		if len(rows) > maxRawCount {
			rows = rows[:maxRawCount]
		}
		return rows, nil
	}

	firstPage, err := c.fetchTencentRankPage(ctx, httpClient, 0)
	if err != nil {
		return nil, err
	}
	if len(firstPage) == 0 || appendPage(firstPage) {
		if maxRawCount > 0 && len(rows) > maxRawCount {
			rows = rows[:maxRawCount]
		}
		return rows, nil
	}

	maxOffset := tencentRankMaxOffset
	if maxRawCount > 0 {
		maxOffset = ((maxRawCount + tencentRankPageSize - 1) / tencentRankPageSize) * tencentRankPageSize
	}

	waveSize := 6
	if minTurnoverWan > 0 {
		waveSize = 4
	}
	for startOffset := tencentRankPageSize; startOffset < maxOffset; startOffset += waveSize * tencentRankPageSize {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		batchOffsets := make([]int, 0, waveSize)
		for off := startOffset; off < maxOffset && len(batchOffsets) < waveSize; off += tencentRankPageSize {
			batchOffsets = append(batchOffsets, off)
		}
		pages, pageErrs, ctxErr := runBounded(ctx, batchOffsets, len(batchOffsets), func(ctx context.Context, off int) ([]tencentRankItem, error) {
			return c.fetchTencentRankPage(ctx, httpClient, off)
		})
		if ctxErr != nil {
			return nil, ctxErr
		}
		shouldStop := false
		for i, items := range pages {
			if pageErrs[i] != nil || len(items) == 0 || appendPage(items) {
				shouldStop = true
				break
			}
		}
		if shouldStop {
			break
		}
	}
	if maxRawCount > 0 && len(rows) > maxRawCount {
		rows = rows[:maxRawCount]
	}
	return rows, nil
}

func eastmoneySortConfig(strategy string) (fid string, stopThreshold float64) {
	switch strategy {
	case "livermore":
		return "f10", 1.5
	case "pocket_pivot":
		return "f10", 0.8
	case "ep_htf", "weekly_breakout":
		return "f6", 2e7
	case "vcp", "n_pullback":
		return "f24", -5.0
	default:
		return "f24", 0.0
	}
}

type eastmoneyClistResp struct {
	Data *struct {
		Diff []map[string]any `json:"diff"`
	} `json:"data"`
}

func (c *Client) fetchEastmoneySnapshotsWithOpts(ctx context.Context, strategy string, enableEarlyStop bool, forceTurnoverSort bool, maxRawCount int, includeBSE bool, useProxy bool) ([]AShareSnapshot, error) {
	httpClient := c.ashareHTTP(useProxy)
	fid, stopThreshold := eastmoneySortConfig(strategy)
	if forceTurnoverSort {
		fid = "f6"
	}
	fs := eastmoneyFSAshare
	if includeBSE {
		fs = eastmoneyFSAshareWithBSE
	}
	fields := eastmoneyClistFields
	if forceTurnoverSort {
		fields = eastmoneyMinimalTurnoverFields
	}
	rows := make([]AShareSnapshot, 0)
	seen := make(map[string]struct{})

	fetchEMPage := func(page int) ([]map[string]any, error) {
		q := url.Values{}
		q.Set("pn", strconv.Itoa(page))
		q.Set("pz", "100")
		q.Set("po", "1")
		q.Set("np", "1")
		q.Set("ut", defaultEastmoneyUT)
		q.Set("fltt", "2")
		q.Set("invt", "2")
		q.Set("fid", fid)
		q.Set("fs", fs)
		q.Set("fields", fields)
		reqURL := c.endpoints.EastmoneyClistURL + "?" + q.Encode()

		return retryWithBackoff(
			ctx,
			2,
			func(_ int) time.Duration { return 300 * time.Millisecond },
			c.sleepFn,
			func(_ int) ([]map[string]any, bool, error) {
				payload, status, err := doJSON[eastmoneyClistResp](ctx, c, httpClient, http.MethodGet, reqURL, nil, RequestOptions{
					Headers: map[string]string{"Referer": eastmoneyReferer},
				})
				if err != nil {
					if status != 0 && status != http.StatusOK {
						return nil, true, fmt.Errorf("eastmoney clist HTTP %d", status)
					}
					return nil, true, err
				}
				if payload.Data == nil || payload.Data.Diff == nil {
					return nil, true, errors.New("eastmoney clist empty data")
				}
				return payload.Data.Diff, false, nil
			},
		)
	}

	appendEMDiff := func(diff []map[string]any) bool {
		for _, item := range diff {
			code6 := strings.TrimSpace(asString(item["f12"]))
			if len(code6) != 6 {
				continue
			}
			if _, dup := seen[code6]; dup {
				continue
			}
			seen[code6] = struct{}{}

			var flagPtr *int
			if f13, ok := ParseFlexInt(item["f13"]); ok {
				fi := int(f13)
				flagPtr = &fi
			}
			meta := BuildAShareSymbolMeta(code6, flagPtr, includeBSE)

			var mcapYi *float64
			if v, ok := ParseFlexFloat(item["f20"]); ok {
				yi := v / 1e8
				mcapYi = &yi
			}
			var listDate *int
			if ld, ok := ParseFlexInt(item["f26"]); ok {
				ldi := int(ld)
				listDate = &ldi
			}
			name := strings.TrimSpace(asString(item["f14"]))
			rows = append(rows, AShareSnapshot{
				Code:         meta.Code6,
				Symbol:       meta.StdSym,
				TxSymbol:     meta.TxSym,
				EMSecID:      meta.EMSecID,
				Name:         name,
				Board:        meta.Board,
				Industry:     strings.TrimSpace(asString(item["f100"])),
				Close:        floatPtrOrNil(item["f2"]),
				ChangePct:    floatPtrOrNil(item["f3"]),
				AmplitudePct: floatPtrOrNil(item["f7"]),
				TurnoverRate: floatPtrOrNil(item["f8"]),
				VolRatio:     floatPtrOrNil(item["f10"]),
				Volume:       floatPtrOrNil(item["f5"]),
				Amount:       floatPtrOrNil(item["f6"]),
				MarketCapYi:  mcapYi,
				Perf60D:      floatPtrOrNil(item["f24"]),
				ListDate:     listDate,
				IsST:         IsSTAShareName(name),
			})
			if maxRawCount > 0 && len(rows) >= maxRawCount {
				return true
			}
		}
		return false
	}

	if maxRawCount > 0 {
		numPages := (maxRawCount + 99) / 100
		if numPages < 1 {
			numPages = 1
		}
		pages := make([]int, numPages)
		for p := 1; p <= numPages; p++ {
			pages[p-1] = p
		}
		diffs, pageErrs, ctxErr := runBounded(ctx, pages, min(numPages, 4), func(ctx context.Context, p int) ([]map[string]any, error) {
			return fetchEMPage(p)
		})
		if ctxErr != nil {
			return nil, ctxErr
		}
		for i, diff := range diffs {
			if pageErrs[i] != nil {
				if i == 0 {
					return nil, fmt.Errorf("东方财富快照接口不可用: %w", pageErrs[i])
				}
				break
			}
			if len(diff) == 0 || appendEMDiff(diff) {
				break
			}
		}
		if len(rows) > maxRawCount {
			rows = rows[:maxRawCount]
		}
		return rows, nil
	}

	for page := 1; page < eastmoneyMaxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		diff, lastErr := fetchEMPage(page)
		if lastErr != nil {
			if page == 1 {
				return nil, fmt.Errorf("东方财富快照接口不可用: %w", lastErr)
			}
			break
		}
		if len(diff) == 0 {
			break
		}
		if appendEMDiff(diff) {
			return rows[:maxRawCount], nil
		}

		if enableEarlyStop {
			if lastVal, ok := ParseFlexFloat(diff[len(diff)-1][fid]); ok && lastVal <= stopThreshold {
				break
			}
		}
	}
	return rows, nil
}

type sinaListItem struct {
	Code          string    `json:"code"`
	Name          string    `json:"name"`
	Trade         FlexFloat `json:"trade"`
	ChangePercent FlexFloat `json:"changepercent"`
	High          FlexFloat `json:"high"`
	Low           FlexFloat `json:"low"`
	Volume        FlexFloat `json:"volume"`        // shares
	Amount        FlexFloat `json:"amount"`        // yuan
	TurnoverRatio FlexFloat `json:"turnoverratio"` // %
	MktCap        FlexFloat `json:"mktcap"`        // 万元
	NMC           FlexFloat `json:"nmc"`           // 万元
}

func (c *Client) fetchSinaSnapshotsWithOpts(ctx context.Context, minDayAmountYuan float64, maxRawCount int, useProxy bool) ([]AShareSnapshot, error) {
	httpClient := c.ashareHTTP(useProxy)
	rows := make([]AShareSnapshot, 0)
	seen := make(map[string]struct{})

	maxPages := sinaMaxPages
	if maxRawCount > 0 {
		needed := (maxRawCount+sinaPageSize-1)/sinaPageSize + 1
		if needed > maxPages {
			maxPages = needed
		}
	}

	for page := 1; page < maxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		q := url.Values{}
		q.Set("page", strconv.Itoa(page))
		q.Set("num", strconv.Itoa(sinaPageSize))
		q.Set("sort", "amount")
		q.Set("asc", "0")
		q.Set("node", "hs_a")
		q.Set("symbol", "")
		reqURL := c.endpoints.SinaListURL + "?" + q.Encode()

		items, status, err := doJSON[[]sinaListItem](ctx, c, httpClient, http.MethodGet, reqURL, nil, RequestOptions{
			Headers: map[string]string{"Referer": sinaReferer},
		})
		if err != nil {
			if status != 0 && status != http.StatusOK {
				err = fmt.Errorf("sina list HTTP %d", status)
			}
			if page == 1 {
				return nil, err
			}
			break
		}
		if len(items) == 0 {
			break
		}

		for _, item := range items {
			code6 := strings.TrimSpace(item.Code)
			if len(code6) != 6 {
				continue
			}
			if _, dup := seen[code6]; dup {
				continue
			}
			seen[code6] = struct{}{}

			meta := BuildAShareSymbolMeta(code6, nil, false)
			var volHand *float64
			if item.Volume.Valid {
				h := item.Volume.Val / 100.0
				volHand = &h
			}
			var mcapYi, floatCapYi *float64
			if item.MktCap.Valid {
				yi := item.MktCap.Val / 1e4
				mcapYi = &yi
			}
			if item.NMC.Valid {
				yi := item.NMC.Val / 1e4
				floatCapYi = &yi
			}
			name := strings.TrimSpace(item.Name)
			rows = append(rows, AShareSnapshot{
				Code:         meta.Code6,
				Symbol:       meta.StdSym,
				TxSymbol:     meta.TxSym,
				EMSecID:      meta.EMSecID,
				Name:         name,
				Board:        meta.Board,
				Close:        item.Trade.Ptr(),
				ChangePct:    item.ChangePercent.Ptr(),
				High:         item.High.Ptr(),
				Low:          item.Low.Ptr(),
				TurnoverRate: item.TurnoverRatio.Ptr(),
				Volume:       volHand,
				Amount:       item.Amount.Ptr(),
				MarketCapYi:  mcapYi,
				FloatCapYi:   floatCapYi,
				IsST:         IsSTAShareName(name),
			})
			if maxRawCount > 0 && len(rows) >= maxRawCount {
				return rows[:maxRawCount], nil
			}
		}

		last := items[len(items)-1]
		if minDayAmountYuan > 0 && last.Amount.Valid && last.Amount.Val < minDayAmountYuan {
			break
		}
		if len(items) < sinaPageSize {
			break
		}
		if err := c.sleepFn(ctx, 50*time.Millisecond); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// FetchAShareDaily fetches QFQ daily bars for an A-share stock using Tencent -> Eastmoney fallback.
// Outside Asia/Shanghai trading hours, results are cached per calendar day.
// Source is "cache", "tx", or "em".
func (c *Client) FetchAShareDaily(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, string, error) {
	meta, err := NormalizeAShareSymbolMeta(code)
	if err != nil {
		return nil, "", err
	}
	return c.fetchAShareDailyBySymbol(ctx, meta.TxSym, meta.EMSecID, limit, useProxy)
}

// FetchAShareIndexDaily fetches daily bars for an A-share index (e.g. "sh000001",
// "000001.SH", "sz399001", "399001.SZ") using Tencent -> Eastmoney fallback.
// An explicit exchange prefix or suffix is required so index codes such as sh000001
// (SSE Composite) do not collide with stock codes such as 000001.SZ (Ping An Bank).
func (c *Client) FetchAShareIndexDaily(ctx context.Context, indexCode string, limit int, useProxy bool) ([]Bar, string, error) {
	cleaned := strings.ToUpper(strings.TrimSpace(indexCode))
	m := cnSymbolRe.FindStringSubmatch(cleaned)
	if m == nil {
		return nil, "", fmt.Errorf("%w: 无效的 A 股指数代码格式：%s（请带交易所前缀或后缀，如 sh000001 或 399001.SZ）", ErrInvalidInput, indexCode)
	}
	prefixPart, codeFromPrefix, codeFromSuffix, suffixPart := m[1], m[2], m[3], m[4]
	code6 := codeFromPrefix
	if code6 == "" {
		code6 = codeFromSuffix
	}
	explicitMkt := strings.ToLower(prefixPart)
	if explicitMkt == "" {
		explicitMkt = strings.ToLower(suffixPart)
	}
	if explicitMkt == "" {
		return nil, "", fmt.Errorf("A 股指数代码 %s 缺少交易所前缀或后缀（如 sh%s 或 sz%s）", indexCode, code6, code6)
	}
	mktFlag := 0
	if explicitMkt == "sh" {
		mktFlag = 1
	}
	return c.fetchAShareDailyBySymbol(ctx, explicitMkt+code6, fmt.Sprintf("%d.%s", mktFlag, code6), limit, useProxy)
}

func (c *Client) fetchAShareDailyBySymbol(ctx context.Context, txSymbol, emSecID string, limit int, useProxy bool) ([]Bar, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = DefaultAShareKlineDays
	}
	now := c.now()
	if cached, ok := c.ashareDailyCache.Get(txSymbol, now); ok && len(cached.bars) > 0 && cached.days >= limit {
		bars := cached.bars
		if len(bars) > limit {
			bars = bars[len(bars)-limit:]
		}
		return cloneBars(bars), "cache", nil
	}

	setCache := func(bars []Bar, source string) {
		cloned := cloneBars(bars)
		if prev, ok := c.ashareDailyCache.Get(txSymbol, now); ok && prev.days > limit && len(prev.bars) >= len(cloned) {
			return
		}
		c.ashareDailyCache.Set(txSymbol, cachedBars{days: limit, bars: cloned, source: source}, now)
	}

	type dailyResult struct {
		bars   []Bar
		source string
	}
	dailySources := []DailyBarSource{
		tencentDailySource{client: c},
		eastmoneyDailySource{client: c},
	}
	named := make([]namedSource[dailyResult], len(dailySources))
	for i, ds := range dailySources {
		s := ds
		named[i] = namedSource[dailyResult]{
			label: s.Name(),
			fn: func(ctx context.Context) (dailyResult, error) {
				b, err := s.fetchDaily(ctx, txSymbol, emSecID, limit, useProxy)
				if err != nil {
					return dailyResult{}, err
				}
				return dailyResult{bars: b, source: s.Name()}, nil
			},
		}
	}
	res, _, errs, ctxErr := fetchWithFallback(ctx, named, func(r dailyResult) bool { return len(r.bars) > 0 })
	if ctxErr != nil {
		return nil, "", ctxErr
	}
	if res.source != "" {
		setCache(res.bars, res.source)
		return cloneBars(res.bars), res.source, nil
	}

	return nil, "", fmt.Errorf("未能拉取 A 股 %s 历史日线（tx=%v; em=%v）", txSymbol, errs[0], errs[1])
}

type tencentKlineResp struct {
	Code FlexInt                       `json:"code"`
	Data map[string]tencentKlineRecord `json:"data"`
}

type tencentKlineRecord struct {
	QFQDay [][]any          `json:"qfqday"`
	Day    [][]any          `json:"day"`
	QT     map[string][]any `json:"qt"`
}

func (c *Client) fetchAShareDailyTencent(ctx context.Context, txSymbol string, days int, useProxy bool) ([]Bar, error) {
	httpClient := c.ashareHTTP(useProxy)
	q := url.Values{}
	q.Set("param", fmt.Sprintf("%s,day,,,%d,qfq", txSymbol, days))
	q.Set("type", "rtjson")
	reqURL := c.endpoints.TencentKlineURL + "?" + q.Encode()

	return retryWithBackoff(
		ctx,
		tencentKlineMaxRetries,
		func(attempt int) time.Duration {
			return time.Duration(attempt+1) * tencentKlineBackoff
		},
		c.sleepFn,
		func(_ int) ([]Bar, bool, error) {
			body, status, err := doJSON[tencentKlineResp](ctx, c, httpClient, http.MethodGet, reqURL, nil, RequestOptions{
				Timeout: tencentKlineTimeout,
				Headers: map[string]string{"Referer": tencentSnapshotReferer},
			})
			if err != nil {
				if status != 0 && status != http.StatusOK {
					return nil, true, fmt.Errorf("tencent kline HTTP %d", status)
				}
				return nil, true, err
			}
			if !body.Code.Valid || body.Code.Val != 0 {
				return nil, false, fmt.Errorf("tencent kline code=%d", body.Code.Val)
			}
			node, ok := body.Data[txSymbol]
			if !ok {
				return nil, false, errors.New("tencent kline missing symbol node")
			}
			raw := node.QFQDay
			if len(raw) == 0 {
				raw = node.Day
			}
			if len(raw) == 0 {
				return nil, false, errors.New("tencent kline empty")
			}
			bars := parseTencentKlineRows(txSymbol, raw)
			if len(bars) == 0 {
				return nil, false, errors.New("tencent kline no valid bars")
			}
			return bars, false, nil
		},
	)
}

// parseTencentKlineRows matches ashare_screener.py's exact STAR board (688/689) normalization:
// - row[8] is exact daily turnover amount in 万元 across all boards -> multiply by 10,000 for yuan.
// - When row[8] is missing/invalid, STAR row[5] is shares (close * volume), while other boards
//   report volume in hands/lots of 100 shares (close * volume * 100).
func parseTencentKlineRows(txSymbol string, raw [][]any) []Bar {
	code6 := txSymbol
	if len(txSymbol) > 2 {
		code6 = txSymbol[2:]
	}
	star := isStarBoard(code6)
	bars := make([]Bar, 0, len(raw))
	for _, row := range raw {
		if len(row) < 6 {
			continue
		}
		d := strings.TrimSpace(asString(row[0]))
		if d == "" {
			continue
		}
		o, okO := ParseFlexFloat(row[1])
		cl, okC := ParseFlexFloat(row[2])
		h, okH := ParseFlexFloat(row[3])
		l, okL := ParseFlexFloat(row[4])
		v, okV := ParseFlexFloat(row[5])
		if !(okO && okC && okH && okL && okV) {
			continue
		}
		var amtYuan float64
		if len(row) > 8 {
			if amtWan, ok := ParseFlexFloat(row[8]); ok {
				amtYuan = amtWan * 10000.0
			} else if star {
				amtYuan = cl * v
			} else {
				amtYuan = cl * v * 100.0
			}
		} else if star {
			amtYuan = cl * v
		} else {
			amtYuan = cl * v * 100.0
		}
		bars = append(bars, Bar{
			Date:   d,
			Open:   o,
			High:   h,
			Low:    l,
			Close:  cl,
			Volume: v,
			Amount: amtYuan,
		})
	}
	return bars
}

type eastmoneyKlineResp struct {
	Data *struct {
		Name   string   `json:"name"`
		Klines []string `json:"klines"`
	} `json:"data"`
}

func (c *Client) fetchAShareDailyEastmoney(ctx context.Context, emSecID string, days int, useProxy bool) ([]Bar, error) {
	httpClient := c.ashareHTTP(useProxy)
	q := url.Values{}
	q.Set("secid", emSecID)
	q.Set("fields1", "f1")
	q.Set("fields2", "f51,f52,f53,f54,f55,f56,f57")
	q.Set("klt", "101")
	q.Set("fqt", "1")
	q.Set("end", "20500101")
	q.Set("lmt", strconv.Itoa(days))
	reqURL := c.endpoints.EastmoneyKlineURL + "?" + q.Encode()

	payload, status, err := doJSON[eastmoneyKlineResp](ctx, c, httpClient, http.MethodGet, reqURL, nil, RequestOptions{
		Headers: map[string]string{"Referer": eastmoneyReferer},
	})
	if err != nil {
		if status != 0 && status != http.StatusOK {
			return nil, fmt.Errorf("eastmoney kline HTTP %d", status)
		}
		return nil, err
	}
	if payload.Data == nil || len(payload.Data.Klines) == 0 {
		return nil, errors.New("eastmoney kline empty")
	}

	bars := make([]Bar, 0, len(payload.Data.Klines))
	for _, line := range payload.Data.Klines {
		parts := strings.Split(line, ",")
		if len(parts) < 7 {
			continue
		}
		o, okO := ParseFlexFloat(parts[1])
		cl, okC := ParseFlexFloat(parts[2])
		h, okH := ParseFlexFloat(parts[3])
		l, okL := ParseFlexFloat(parts[4])
		v, okV := ParseFlexFloat(parts[5])
		amt, okA := ParseFlexFloat(parts[6])
		if !(okO && okC && okH && okL && okV && okA) {
			continue
		}
		bars = append(bars, Bar{
			Date:   strings.TrimSpace(parts[0]),
			Open:   o,
			High:   h,
			Low:    l,
			Close:  cl,
			Volume: v,
			Amount: amt,
		})
	}
	if len(bars) == 0 {
		return nil, errors.New("eastmoney kline no valid bars")
	}
	return bars, nil
}
