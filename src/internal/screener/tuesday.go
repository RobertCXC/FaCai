package screener

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Tuesday ("周二见") A-share frozen Monday candidate pool, Tuesday turnover breakout,
// and Wednesday intraday high breakout (Window 3) constants.
const (
	TuesdayIndexCode      = "sh000001"
	TuesdayIndexDays      = 60
	TuesdayKlineDays      = 10
	TuesdayTopN           = 2500
	TuesdayMaxTopN        = 10000
	TuesdayDefaultWorkers = 32
	TuesdayMaxWorkers     = 48
	TuesdayMinuteSlots    = 241
)

// TuesdayParams configures a "周二见" Monday candidate freeze run.
type TuesdayParams struct {
	UseProxy   bool   `json:"use_proxy"`
	Workers    int    `json:"workers"`
	TopN       int    `json:"top_n"`
	WeekMonday string `json:"week_monday"`
}

// DefaultTuesdayParams returns the default parameters for a "周二见" run.
func DefaultTuesdayParams() TuesdayParams {
	return TuesdayParams{
		Workers: TuesdayDefaultWorkers,
		TopN:    TuesdayTopN,
	}
}

// TuesdayProvider abstracts external data sources for "周二见" so screening logic
// stays decoupled from internal/market and fully testable offline.
type TuesdayProvider interface {
	FetchIndexDaily(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, error)
	FetchTopTurnoverSnapshots(ctx context.Context, topN int, useProxy bool) ([]AShareCandidate, string, error)
	FetchFullSnapshots(ctx context.Context, useProxy bool) ([]AShareCandidate, string, error)
	FetchDaily(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, string, error)
}

// TuesdayLiveQuote represents a single live quote snapshot passed into EvaluateTuesdayLive
// or EvaluateTuesdayWindow3Live.
type TuesdayLiveQuote struct {
	Code      string
	Price     float64
	High      float64
	ChangePct float64
	Amount    float64
	Time      string
}

// TuesdayFreezeOutput holds the frozen Monday candidate pool
// and (if target Tuesday / Wednesday already closed) the materialized Window 2 & Window 3 pools.
type TuesdayFreezeOutput struct {
	WeekMonday      string               `json:"week_monday"`
	PrevTradeDate   string               `json:"prev_trade_date"`
	MonDate         string               `json:"mon_date"`
	TueDate         string               `json:"tue_date"`
	WedDate         string               `json:"wed_date"`
	TopN            int                  `json:"top_n"`
	DataSource      string               `json:"data_source"`
	DurationSec     float64              `json:"duration_sec"`
	FrozenAt        string               `json:"frozen_at"`
	Stats           map[string]any       `json:"stats"`
	AvailableWeeks  []map[string]any     `json:"available_weeks"`
	CandidatePool   []map[string]any     `json:"candidate_pool"`
	Curves          map[string][]float64 `json:"-"`
	MatchedPool     []map[string]any     `json:"matched_pool"`
	Window2Frozen   bool                 `json:"window2_frozen"`
	Window3Frozen   bool                 `json:"window3_frozen"`
	Window3Pool     []map[string]any     `json:"window3_pool"`
	LastAsOfTime    string               `json:"last_as_of_time"`
	WedLastAsOfTime string               `json:"wed_last_as_of_time"`
}

// TuesdayLiveResult holds the result of dynamically comparing Tuesday cumulative turnover
// against Monday full-day total turnover on the frozen candidate pool.
type TuesdayLiveResult struct {
	TueDate        string           `json:"tue_date"`
	MarketState    string           `json:"market_state"`
	AsOfTime       string           `json:"as_of_time"`
	MinuteSlot     int              `json:"minute_slot"`
	RefreshedAt    string           `json:"refreshed_at"`
	CandidateCount int              `json:"candidate_count"`
	QuotedCount    int              `json:"quoted_count"`
	MatchedCount   int              `json:"matched_count"`
	MatchedPool    []map[string]any `json:"matched_pool"`
}

// TuesdayWindow3LiveResult holds the Wednesday intraday evaluation of remaining Window 2 stocks:
// stocks with wed_high > tue_high (strict >, unified QFQ basis, no turnover check) are placed
// in TriggeredItems to be atomically moved into Window 3 and removed from Window 2.
type TuesdayWindow3LiveResult struct {
	WedDate              string                    `json:"wed_date"`
	MarketState          string                    `json:"market_state"`
	AsOfTime             string                    `json:"as_of_time"`
	MinuteSlot           int                       `json:"minute_slot"`
	RefreshedAt          string                    `json:"refreshed_at"`
	QuotedCount          int                       `json:"quoted_count"`
	TriggeredItems       []map[string]any          `json:"triggered_items"`
	RemainingLivePatches map[string]map[string]any `json:"remaining_live_patches"`
	ExistingW3Patches    map[string]map[string]any `json:"existing_w3_patches"`
}

func normalizeTuesdayWorkers(w int) int {
	if w <= 0 {
		return TuesdayDefaultWorkers
	}
	if w > TuesdayMaxWorkers {
		return TuesdayMaxWorkers
	}
	return w
}

func normalizeTuesdayTopN(topN int) int {
	if topN <= 0 {
		return TuesdayTopN
	}
	if topN > TuesdayMaxTopN {
		return TuesdayMaxTopN
	}
	return topN
}

func shanghaiLocFixed() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

// TuesdayMinuteSlot maps (hour, minute) in Asia/Shanghai onto the 241-slot intraday
// cumulative turnover grid [0..240]: 0=09:30, 1..120=09:31..11:30, 121..240=13:01..15:00.
func TuesdayMinuteSlot(hour, minute int) (int, bool) {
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

// TuesdaySlotHHMM formats a canonical minute slot [0..240] into "HH:MM".
func TuesdaySlotHHMM(slot int) string {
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

func parseTuesdayQuoteTime(quoteTime string) (dateCompact string, hour, minute int, ok bool) {
	s := strings.TrimSpace(quoteTime)
	if len(s) < 12 {
		return "", 0, 0, false
	}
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
	return s[:8], hh, mm, true
}

type tuesdayWeekEntry struct {
	prevDate     string
	monDate      string
	tueDate      string
	wedDate      string
	tueConfirmed bool
	wedConfirmed bool
}

// resolveTuesdayWeekContext anchors closed Monday trading dates and their immediately preceding
// trading day (上周最后一个交易日) on sh000001 index bars.
func resolveTuesdayWeekContext(
	bars []Bar,
	now time.Time,
	requestedMonday string,
) (prevDate, monDate, tueDate string, tueConfirmed bool, availableWeeks []map[string]any, latestMarketDate string, err error) {
	w, weeks, latest, rErr := resolveTuesdayWeekFull(bars, now, requestedMonday)
	if rErr != nil {
		return "", "", "", false, nil, "", rErr
	}
	return w.prevDate, w.monDate, w.tueDate, w.tueConfirmed, weeks, latest, nil
}

func resolveTuesdayWeekFull(
	bars []Bar,
	now time.Time,
	requestedMonday string,
) (target tuesdayWeekEntry, availableWeeks []map[string]any, latestMarketDate string, err error) {
	if len(bars) == 0 {
		return tuesdayWeekEntry{}, nil, "", fmt.Errorf("无法获取上证指数交易日历，请检查网络连接。")
	}

	seen := make(map[string]struct{}, len(bars))
	dates := make([]string, 0, len(bars))
	for _, b := range bars {
		dStr := strings.TrimSpace(b.Date)
		if len(dStr) < 10 {
			continue
		}
		dStr = dStr[:10]
		if _, parseErr := time.Parse("2006-01-02", dStr); parseErr != nil {
			continue
		}
		if _, dup := seen[dStr]; dup {
			continue
		}
		seen[dStr] = struct{}{}
		dates = append(dates, dStr)
	}
	sort.Strings(dates)
	if len(dates) == 0 {
		return tuesdayWeekEntry{}, nil, "", fmt.Errorf("上证指数交易日历为空，请稍后重试。")
	}
	latestMarketDate = dates[len(dates)-1]

	sh := now.In(shanghaiLocFixed())
	todayStr := sh.Format("2006-01-02")
	hm := sh.Hour()*60 + sh.Minute()
	req := strings.TrimSpace(requestedMonday)

	entries := make([]tuesdayWeekEntry, 0)
	for i := 1; i < len(dates); i++ {
		dStr := dates[i]
		dObj, parseErr := time.Parse("2006-01-02", dStr)
		if parseErr != nil || dObj.Weekday() != time.Monday {
			continue
		}
		// Monday turnover/high are only finalized after 15:00 close.
		if dStr == todayStr && hm < 15*60 {
			if req == dStr {
				return tuesdayWeekEntry{}, nil, "", fmt.Errorf("当前周一（%s）尚未收盘，请在 15:00 收盘后再生成并冻结周二候选池。", dStr)
			}
			continue
		}

		prev := dates[i-1]
		expectedTue := dObj.AddDate(0, 0, 1).Format("2006-01-02")
		tue := expectedTue
		confirmed := false
		if i+1 < len(dates) && dates[i+1] == expectedTue {
			tue = dates[i+1]
			confirmed = true
		} else if latestMarketDate > expectedTue {
			// Trading calendar already moved past Tuesday without a Tuesday session -> holiday Tuesday.
			continue
		}

		expectedWed := dObj.AddDate(0, 0, 2).Format("2006-01-02")
		wed := expectedWed
		wedConf := false
		if _, hasWed := seen[expectedWed]; hasWed {
			wedConf = true
		} else if latestMarketDate > expectedWed {
			// Holiday Wednesday: Tuesday session still exists, but Wednesday was closed.
			wed = ""
		}

		entries = append(entries, tuesdayWeekEntry{
			prevDate:     prev,
			monDate:      dStr,
			tueDate:      tue,
			wedDate:      wed,
			tueConfirmed: confirmed,
			wedConfirmed: wedConf,
		})
	}

	if len(entries) == 0 {
		return tuesdayWeekEntry{}, nil, "", fmt.Errorf("近期交易日历中暂无已收盘的可用周一基准日。")
	}

	// Sort newest Monday first.
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].monDate > entries[j].monDate
	})

	availableWeeks = make([]map[string]any, 0, len(entries))
	for _, w := range entries {
		label := fmt.Sprintf("周一 %s（前高 %s）→ 周二 %s", w.monDate, w.prevDate[5:], w.tueDate[5:])
		if w.wedDate != "" {
			label = fmt.Sprintf("周一 %s（前高 %s）→ 周二 %s / 周三 %s", w.monDate, w.prevDate[5:], w.tueDate[5:], w.wedDate[5:])
		}
		availableWeeks = append(availableWeeks, CleanMap(map[string]any{
			"week_monday":     w.monDate,
			"prev_trade_date": w.prevDate,
			"mon_date":        w.monDate,
			"tue_date":        w.tueDate,
			"wed_date":        w.wedDate,
			"tue_confirmed":   w.tueConfirmed,
			"wed_confirmed":   w.wedConfirmed,
			"label":           label,
		}))
	}

	target = entries[0]
	if req != "" {
		found := false
		for _, w := range entries {
			if w.monDate == req {
				target = w
				found = true
				break
			}
		}
		if !found {
			return tuesdayWeekEntry{}, nil, "", fmt.Errorf("未找到基准周一为 %s 的可用交易周（需包含上一交易日、周一已收盘且周二非休市日）。", req)
		}
	}

	return target, availableWeeks, latestMarketDate, nil
}

type tuesdayBarMetrics struct {
	close     float64
	high      float64
	hasHigh   bool
	amount    float64
	changePct *float64
}

func extractExactDateMetrics(code string, sortedBars []Bar, targetDate string) *tuesdayBarMetrics {
	if len(sortedBars) == 0 || targetDate == "" {
		return nil
	}
	idx := -1
	for i := range sortedBars {
		if sortedBars[i].Date == targetDate {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil
	}
	cur := sortedBars[idx]
	m := &tuesdayBarMetrics{
		close:  cur.Close,
		amount: normalizeWednesdayAmount(code, cur),
	}
	if isFinite(cur.High) && cur.High > 0 {
		m.high = cur.High
		m.hasHigh = true
	}
	if idx > 0 {
		prev := sortedBars[idx-1]
		if isFinite(prev.Close) && prev.Close > 0 && isFinite(cur.Close) {
			chg := RoundHalfEven((cur.Close/prev.Close-1.0)*100.0, 2)
			m.changePct = &chg
		}
	}
	return m
}

// ExtractDateBarMetrics extracts QFQ daily close, high, amount, and change_pct for an exact YYYY-MM-DD trading date.
func ExtractDateBarMetrics(code string, rawBars []Bar, targetDate string) (closePrice, highPrice, amountYuan float64, changePct *float64, ok bool) {
	sorted := sortBarsByDate(rawBars)
	m := extractExactDateMetrics(code, sorted, strings.TrimSpace(targetDate))
	if m == nil {
		return 0, 0, 0, nil, false
	}
	return m.close, m.high, m.amount, m.changePct, true
}

func buildTuesdayCandidateRecord(
	item AShareCandidate,
	rank int,
	prev *tuesdayBarMetrics,
	mon *tuesdayBarMetrics,
	prevDate, monDate, tueDate, wedDate string,
) map[string]any {
	txSym := normalizeWednesdayTXSymbol(item)
	suffix := "SZ"
	if strings.HasPrefix(txSym, "sh") {
		suffix = "SH"
	}

	var monChg any
	if mon.changePct != nil {
		monChg = *mon.changePct
	}
	var highDiffPct any
	if prev.high > 0 {
		highDiffPct = RoundHalfEven((mon.high/prev.high-1.0)*100.0, 2)
	}
	var mcapYi any
	if item.MCapYuan != nil && isFinite(*item.MCapYuan) && *item.MCapYuan > 0 {
		mcapYi = RoundHalfEven(*item.MCapYuan/1e8, 2)
	}

	return CleanMap(map[string]any{
		"code":            item.Code,
		"symbol":          fmt.Sprintf("%s.%s", item.Code, suffix),
		"tx_symbol":       txSym,
		"name":            item.Name,
		"board":           item.Board,
		"industry":        strings.TrimSpace(item.Industry),
		"prev_trade_date": prevDate,
		"mon_date":        monDate,
		"tue_date":        tueDate,
		"wed_date":        wedDate,
		"mon_amount_rank": rank,
		"prev_high":       RoundHalfEven(prev.high, 2),
		"mon_high":        RoundHalfEven(mon.high, 2),
		"high_diff_pct":   highDiffPct,
		"mon_close":       RoundHalfEven(mon.close, 2),
		"mon_change_pct":  monChg,
		"mon_amount":      RoundHalfEven(mon.amount, 0),
		"mcap_yi":         mcapYi,
		"core_themes":     []string{},
	})
}

// RunTuesdayFreezeWithClock executes Step 1 & Step 2 (and historical Step 3 when applicable) of "周二见":
//  1. Anchor closed Monday & immediately preceding trading day (上周最后一个交易日) on sh000001.
//  2. Fetch full-market A-share universe (Main/ChiNext/STAR, excluding ST/delisted/suspended/IPO N,C).
//  3. Rank by Monday full-day turnover amount descending and take Top N (default 2500).
//  4. Retain stocks satisfying mon_high <= prev_high (QFQ) to form the frozen Tuesday candidate pool.
//  5. Enrich candidates with core concepts (when provider implements ConceptProvider).
//  6. If target Tuesday already closed, materialize & freeze Window 2 (tue_amount > mon_amount);
//     if target Wednesday also already closed, materialize & freeze Window 3 (wed_high > tue_high)
//     and remove transferred stocks from Window 2.
func RunTuesdayFreezeWithClock(
	ctx context.Context,
	provider TuesdayProvider,
	params TuesdayParams,
	now time.Time,
	emit ProgressFunc,
) (*TuesdayFreezeOutput, error) {
	if provider == nil {
		return nil, fmt.Errorf("tuesday provider must not be nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return nil, ErrCancelled
	}

	workers := normalizeTuesdayWorkers(params.Workers)
	topNLimit := normalizeTuesdayTopN(params.TopN)
	t0 := time.Now()
	shNow := now.In(shanghaiLocFixed())

	safeEmit(emit, "解析周二见交易日历", 3.0, 0, 0, 0, "正在获取上证指数交易日历，定位已收盘周一与上周最后一个交易日...")
	idxBars, err := provider.FetchIndexDaily(ctx, TuesdayIndexCode, TuesdayIndexDays, params.UseProxy)
	if ctx.Err() != nil {
		return nil, ErrCancelled
	}
	if err != nil {
		return nil, fmt.Errorf("获取上证指数交易日历失败: %w", err)
	}

	targetWeek, availableWeeks, latestMarketDate, err := resolveTuesdayWeekFull(idxBars, shNow, params.WeekMonday)
	if err != nil {
		return nil, err
	}
	prevDate := targetWeek.prevDate
	monDate := targetWeek.monDate
	tueDate := targetWeek.tueDate
	wedDate := targetWeek.wedDate
	tueConfirmed := targetWeek.tueConfirmed
	wedConfirmed := targetWeek.wedConfirmed

	isMondayDirect := monDate == latestMarketDate

	type rankedItem struct {
		rank int
		item AShareCandidate
	}
	type extractedEntry struct {
		rank int
		item AShareCandidate
		prev *tuesdayBarMetrics
		mon  *tuesdayBarMetrics
		tue  *tuesdayBarMetrics
		wed  *tuesdayBarMetrics
	}

	var (
		snapshotSource     string
		rawTopCount        int
		excludedInTopCount int
		target             []rankedItem
	)

	isValidTuesdayCandidate := func(row AShareCandidate) bool {
		board := strings.TrimSpace(row.Board)
		if board == "" {
			board = ClassifyBoard(row.Code)
		}
		if !isAllowedWednesdayBoard(board) {
			return false
		}
		if IsExcludedAShareName(row.Name) {
			return false
		}
		state := strings.ToUpper(strings.TrimSpace(row.State))
		if state == "S" || state == "D" {
			return false
		}
		return true
	}

	fetchDailyBatch := func(items []rankedItem, stageTitle string, basePct, spanPct float64) ([]extractedEntry, int, int, error) {
		extracted := make([]extractedEntry, 0, len(items))
		klineOK := 0
		klineFail := 0
		if len(items) == 0 {
			return extracted, 0, 0, nil
		}

		type fetchResult struct {
			entry rankedItem
			bars  []Bar
			err   error
		}

		workerCtx, cancelWorkers := context.WithCancel(ctx)
		defer cancelWorkers()

		jobs := make(chan rankedItem, len(items))
		for _, it := range items {
			jobs <- it
		}
		close(jobs)

		workerCount := min(workers, len(items))
		resultsCh := make(chan fetchResult, len(items))
		var wg sync.WaitGroup
		for range workerCount {
			wg.Go(func() {
				for it := range jobs {
					if workerCtx.Err() != nil {
						return
					}
					bars, _, fetchErr := provider.FetchDaily(workerCtx, it.item.Code, TuesdayKlineDays, params.UseProxy)
					if workerCtx.Err() != nil {
						return
					}
					resultsCh <- fetchResult{entry: it, bars: bars, err: fetchErr}
				}
			})
		}

		go func() {
			wg.Wait()
			close(resultsCh)
		}()

		done := 0
		cancelled := false
		for res := range resultsCh {
			if ctx.Err() != nil {
				cancelWorkers()
				cancelled = true
				continue
			}
			done++
			if res.err != nil || len(res.bars) == 0 {
				klineFail++
			} else {
				sortedBars := sortBarsByDate(res.bars)
				if len(sortedBars) == 0 {
					klineFail++
				} else {
					klineOK++
					monM := extractExactDateMetrics(res.entry.item.Code, sortedBars, monDate)
					if monM != nil && monM.amount > 0 {
						prevM := extractExactDateMetrics(res.entry.item.Code, sortedBars, prevDate)
						tueM := extractExactDateMetrics(res.entry.item.Code, sortedBars, tueDate)
						wedM := extractExactDateMetrics(res.entry.item.Code, sortedBars, wedDate)
						extracted = append(extracted, extractedEntry{
							rank: res.entry.rank,
							item: res.entry.item,
							prev: prevM,
							mon:  monM,
							tue:  tueM,
							wed:  wedM,
						})
					}
				}
			}

			if done%50 == 0 || done == len(items) {
				pct := RoundHalfEven(basePct+spanPct*float64(done)/float64(len(items)), 1)
				line := ""
				if done%250 == 0 || done == len(items) {
					line = fmt.Sprintf("前复权日线进度 %d/%d（成功 %d，有效 %d）", done, len(items), klineOK, len(extracted))
				}
				safeEmit(emit, stageTitle, pct, done, len(items), len(extracted), line)
			}
		}

		wg.Wait()
		if cancelled || ctx.Err() != nil {
			return nil, 0, 0, ErrCancelled
		}
		return extracted, klineOK, klineFail, nil
	}

	var (
		topEntries []extractedEntry
		klineOK    int
		klineFail  int
	)

	if isMondayDirect {
		safeEmit(emit, "拉取周一成交额 Top 榜", 8.0, 0, 0, 0,
			fmt.Sprintf("基准周一（%s）为最新交易日，直接拉取全 A 股成交额 Top %d 排行（上周最后交易日 %s → 周二 %s）...", monDate, topNLimit, prevDate, tueDate))

		rawRows, src, snapErr := provider.FetchTopTurnoverSnapshots(ctx, topNLimit, params.UseProxy)
		if ctx.Err() != nil {
			return nil, ErrCancelled
		}
		if snapErr != nil {
			return nil, fmt.Errorf("拉取全 A 股成交额 Top %d 失败: %w", topNLimit, snapErr)
		}
		if len(rawRows) == 0 {
			return nil, fmt.Errorf("未能获取到全 A 股成交额 Top %d 数据，请检查网络连接。", topNLimit)
		}
		snapshotSource = src

		capN := min(len(rawRows), topNLimit)
		rawTop := rawRows[:capN]
		rawTopCount = len(rawTop)

		target = make([]rankedItem, 0, rawTopCount)
		seenCode := make(map[string]struct{}, rawTopCount)
		for i, row := range rawTop {
			code := strings.TrimSpace(row.Code)
			if code == "" {
				continue
			}
			row.Code = code
			if _, dup := seenCode[code]; dup {
				continue
			}
			seenCode[code] = struct{}{}
			if strings.TrimSpace(row.Board) == "" {
				row.Board = ClassifyBoard(code)
			}
			if !isValidTuesdayCandidate(row) {
				excludedInTopCount++
				continue
			}
			target = append(target, rankedItem{rank: i + 1, item: row})
		}

		safeEmit(emit, "拉取前复权高点对比", 14.0, 0, len(target), 0,
			fmt.Sprintf("已直取成交额 Top %d（剔除 ST/北交所/停牌等 %d 只且不补足，保留 %d 只），并发拉取前复权日线比对前高...",
				rawTopCount, excludedInTopCount, len(target)))

		topEntries, klineOK, klineFail, err = fetchDailyBatch(target, "拉取前复权高点对比", 14.0, 62.0)
		if err != nil {
			return nil, err
		}
		sort.SliceStable(topEntries, func(i, j int) bool {
			return topEntries[i].rank < topEntries[j].rank
		})
	} else {
		safeEmit(emit, "拉取全 A 股历史底座", 8.0, 0, 0, 0,
			fmt.Sprintf("当前非基准周一（%s）当日，需拉取全市场历史日线还原周一成交额 Top %d（上周最后交易日 %s → 周二 %s）...", monDate, topNLimit, prevDate, tueDate))

		rawRows, src, snapErr := provider.FetchFullSnapshots(ctx, params.UseProxy)
		if ctx.Err() != nil {
			return nil, ErrCancelled
		}
		if snapErr != nil {
			return nil, fmt.Errorf("拉取全 A 股快照失败: %w", snapErr)
		}
		if len(rawRows) == 0 {
			return nil, fmt.Errorf("未能获取到任何 A 股市场快照数据，请检查网络连接。")
		}
		snapshotSource = src

		seenCode := make(map[string]struct{}, len(rawRows))
		allFetch := make([]rankedItem, 0, len(rawRows))
		for i, row := range rawRows {
			code := strings.TrimSpace(row.Code)
			if code == "" {
				continue
			}
			row.Code = code
			if _, dup := seenCode[code]; dup {
				continue
			}
			seenCode[code] = struct{}{}
			if strings.TrimSpace(row.Board) == "" {
				row.Board = ClassifyBoard(code)
			}
			if !isAllowedWednesdayBoard(row.Board) {
				continue
			}
			allFetch = append(allFetch, rankedItem{rank: i + 1, item: row})
		}
		target = allFetch

		safeEmit(emit, "并发拉取历史周一前复权日线", 12.0, 0, len(target), 0,
			fmt.Sprintf("全市场待还原 %d 只（数据源：%s），并发拉取近 %d 日前复权 K 线...", len(target), snapshotSource, TuesdayKlineDays))

		allExtracted, okCnt, failCnt, fetchErr := fetchDailyBatch(target, "并发拉取历史周一前复权日线", 12.0, 64.0)
		if fetchErr != nil {
			return nil, fetchErr
		}
		klineOK, klineFail = okCnt, failCnt

		sort.SliceStable(allExtracted, func(i, j int) bool {
			if allExtracted[i].mon.amount != allExtracted[j].mon.amount {
				return allExtracted[i].mon.amount > allExtracted[j].mon.amount
			}
			return allExtracted[i].item.Code < allExtracted[j].item.Code
		})

		rawTopCount = min(len(allExtracted), topNLimit)
		rawSlice := allExtracted[:rawTopCount]
		topEntries = make([]extractedEntry, 0, rawTopCount)
		for i, entry := range rawSlice {
			entry.rank = i + 1
			if !isValidTuesdayCandidate(entry.item) {
				excludedInTopCount++
				continue
			}
			topEntries = append(topEntries, entry)
		}
	}

	if ctx.Err() != nil {
		return nil, ErrCancelled
	}

	safeEmit(emit, "筛选冻结周二候选池", 78.0, len(target), len(target), 0,
		fmt.Sprintf("正在从 Top %d 有效池（%d 只）中保留「周一最高价 ≤ 上周最后交易日(%s)最高价」的标的...", rawTopCount, len(topEntries), prevDate))

	candidatePool := make([]map[string]any, 0, len(topEntries)/2+1)
	candidateEntries := make([]extractedEntry, 0, len(topEntries)/2+1)
	for _, entry := range topEntries {
		if !entry.mon.hasHigh || entry.prev == nil || !entry.prev.hasHigh {
			continue
		}
		if entry.mon.high > entry.prev.high {
			continue
		}
		candidatePool = append(candidatePool, buildTuesdayCandidateRecord(
			entry.item,
			entry.rank,
			entry.prev,
			entry.mon,
			prevDate,
			monDate,
			tueDate,
			wedDate,
		))
		candidateEntries = append(candidateEntries, entry)
	}

	if len(candidatePool) > 0 {
		if cp, ok := provider.(ConceptProvider); ok {
			uniqueCodes := make([]string, 0, len(candidatePool))
			seenCodes := make(map[string]struct{}, len(candidatePool))
			for _, row := range candidatePool {
				code, _ := row["code"].(string)
				code = strings.TrimSpace(code)
				if code == "" {
					continue
				}
				if _, dup := seenCodes[code]; !dup {
					seenCodes[code] = struct{}{}
					uniqueCodes = append(uniqueCodes, code)
				}
			}
			if len(uniqueCodes) > 0 {
				safeEmit(emit, "提取核心主题", 80.0, 0, len(uniqueCodes), len(candidatePool),
					fmt.Sprintf("正在为 %d 只候选标的补全核心概念/主题（东财 F10）...", len(uniqueCodes)))
				conceptsByCode, cErr := fetchCoreConceptsForCodes(ctx, cp, uniqueCodes, workers, params.UseProxy, func(done, total int) {
					if done%50 == 0 || done == total {
						pct := RoundHalfEven(80.0+18.0*float64(done)/float64(total), 1)
						line := ""
						if done%200 == 0 || done == total {
							line = fmt.Sprintf("核心概念进度 %d/%d", done, total)
						}
						safeEmit(emit, "提取核心主题", pct, done, total, len(candidatePool), line)
					}
				})
				if cErr != nil {
					return nil, cErr
				}
				for _, row := range candidatePool {
					code, _ := row["code"].(string)
					code = strings.TrimSpace(code)
					applyIndustryAndCoreThemes(row, "", conceptsByCode[code])
				}
			}
		}
	}

	// If target Tuesday already closed, materialize & freeze Window 2 (tue_amount > mon_amount).
	// If target Wednesday also already closed, materialize & freeze Window 3 (wed_high > tue_high)
	// and atomically remove transferred stocks from Window 2.
	matchedPool := []map[string]any{}
	window3Pool := []map[string]any{}
	window2Frozen := false
	window3Frozen := false
	lastAsOfTime := ""
	wedLastAsOfTime := ""
	todayStr := shNow.Format("2006-01-02")
	hm := shNow.Hour()*60 + shNow.Minute()
	tuesdayAlreadyClosed := tueConfirmed && (tueDate < todayStr || (tueDate == todayStr && hm >= 15*60))
	if tuesdayAlreadyClosed {
		window2Frozen = true
		if len(candidatePool) > 0 {
			tueCompact := strings.ReplaceAll(tueDate, "-", "")
			quotes := make(map[string]TuesdayLiveQuote, len(candidateEntries))
			for _, entry := range candidateEntries {
				if entry.tue == nil || entry.tue.amount <= 0 {
					continue
				}
				chg := 0.0
				if entry.tue.changePct != nil {
					chg = *entry.tue.changePct
				}
				quotes[entry.item.Code] = TuesdayLiveQuote{
					Code:      entry.item.Code,
					Price:     entry.tue.close,
					High:      entry.tue.high,
					ChangePct: chg,
					Amount:    entry.tue.amount,
					Time:      tueCompact + "150000",
				}
			}
			evalTime := shNow
			if tueDate < todayStr {
				if parsed, pErr := time.ParseInLocation("2006-01-02 15:04:05", tueDate+" 15:00:00", shanghaiLocFixed()); pErr == nil {
					evalTime = parsed
				}
			}
			liveRes := EvaluateTuesdayLive(candidatePool, tueDate, quotes, evalTime)
			matchedPool = liveRes.MatchedPool
			lastAsOfTime = liveRes.AsOfTime
		}

		wednesdayAlreadyClosed := wedConfirmed && wedDate != "" && (wedDate < todayStr || (wedDate == todayStr && hm >= 15*60))
		if wednesdayAlreadyClosed {
			window3Frozen = true
			if len(matchedPool) > 0 {
				wedCompact := strings.ReplaceAll(wedDate, "-", "")
				wedQuotes := make(map[string]TuesdayLiveQuote, len(candidateEntries))
				for _, entry := range candidateEntries {
					if entry.wed == nil || !entry.wed.hasHigh || entry.wed.close <= 0 {
						continue
					}
					chg := 0.0
					if entry.wed.changePct != nil {
						chg = *entry.wed.changePct
					}
					wedQuotes[entry.item.Code] = TuesdayLiveQuote{
						Code:      entry.item.Code,
						Price:     entry.wed.close,
						High:      entry.wed.high,
						ChangePct: chg,
						Amount:    entry.wed.amount,
						Time:      wedCompact + "150000",
					}
				}
				wedEvalTime := shNow
				if wedDate < todayStr {
					if parsed, pErr := time.ParseInLocation("2006-01-02 15:04:05", wedDate+" 15:00:00", shanghaiLocFixed()); pErr == nil {
						wedEvalTime = parsed
					}
				}
				w3Res := EvaluateTuesdayWindow3Live(matchedPool, nil, wedDate, wedQuotes, wedEvalTime)
				window3Pool = w3Res.TriggeredItems
				wedLastAsOfTime = w3Res.AsOfTime

				w3Set := make(map[string]struct{}, len(window3Pool))
				for _, r := range window3Pool {
					if c, _ := r["code"].(string); c != "" {
						w3Set[c] = struct{}{}
					}
				}
				remainingW2 := make([]map[string]any, 0, len(matchedPool))
				for _, r := range matchedPool {
					c, _ := r["code"].(string)
					if _, moved := w3Set[c]; moved {
						continue
					}
					if patch, ok := w3Res.RemainingLivePatches[c]; ok {
						for pk, pv := range patch {
							r[pk] = pv
						}
					}
					remainingW2 = append(remainingW2, CleanMap(r))
				}
				matchedPool = remainingW2
			}
		}
	}

	frozenAt := shNow.Format("2006-01-02T15:04:05-07:00")
	if strings.Contains(frozenAt, "Z") {
		frozenAt = shNow.Format(time.RFC3339)
	}
	duration := RoundHalfEven(time.Since(t0).Seconds(), 2)

	safeEmit(emit, "完成", 100.0, len(candidatePool), len(candidatePool), len(candidatePool),
		fmt.Sprintf("周二见候选池冻结完成：Top %d（剔除 %d 只后留 %d 只，不补足）→ 候选池 %d 只（耗时 %.2fs）。",
			rawTopCount, excludedInTopCount, len(topEntries), len(candidatePool), duration))

	stats := CleanMap(map[string]any{
		"is_monday_direct":      isMondayDirect,
		"raw_top_count":         rawTopCount,
		"excluded_in_top_count": excludedInTopCount,
		"kline_fetched":         len(target),
		"kline_ok":              klineOK,
		"kline_fail":            klineFail,
		"monday_top_count":      len(topEntries),
		"candidate_count":       len(candidatePool),
		"matched_count":         len(matchedPool),
		"window3_count":         len(window3Pool),
		"top_n":                 topNLimit,
	})

	return &TuesdayFreezeOutput{
		WeekMonday:      monDate,
		PrevTradeDate:   prevDate,
		MonDate:         monDate,
		TueDate:         tueDate,
		WedDate:         wedDate,
		TopN:            topNLimit,
		DataSource:      snapshotSource,
		DurationSec:     duration,
		FrozenAt:        frozenAt,
		Stats:           stats,
		AvailableWeeks:  availableWeeks,
		CandidatePool:   candidatePool,
		Curves:          map[string][]float64{},
		MatchedPool:     matchedPool,
		Window2Frozen:   window2Frozen,
		Window3Frozen:   window3Frozen,
		Window3Pool:     window3Pool,
		LastAsOfTime:    lastAsOfTime,
		WedLastAsOfTime: wedLastAsOfTime,
	}, nil
}

// RunTuesdayFreeze runs RunTuesdayFreezeWithClock using time.Now().
func RunTuesdayFreeze(
	ctx context.Context,
	provider TuesdayProvider,
	params TuesdayParams,
	emit ProgressFunc,
) (*TuesdayFreezeOutput, error) {
	return RunTuesdayFreezeWithClock(ctx, provider, params, time.Now(), emit)
}

// EvaluateTuesdayLive evaluates Window 2 on the frozen Tuesday candidate pool:
// selects stocks whose Tuesday cumulative turnover up to current time strictly exceeds
// their Monday full-day total turnover (mon_amount).
func EvaluateTuesdayLive(
	candidatePool []map[string]any,
	tueDate string,
	quotes map[string]TuesdayLiveQuote,
	now time.Time,
) TuesdayLiveResult {
	sh := now.In(shanghaiLocFixed())
	todayStr := sh.Format("2006-01-02")
	hm := sh.Hour()*60 + sh.Minute()
	refreshedAt := sh.Format("15:04:05")
	tueCompact := strings.ReplaceAll(strings.TrimSpace(tueDate), "-", "")

	emptyRes := func(state string) TuesdayLiveResult {
		return TuesdayLiveResult{
			TueDate:        tueDate,
			MarketState:    state,
			AsOfTime:       "",
			MinuteSlot:     0,
			RefreshedAt:    refreshedAt,
			CandidateCount: len(candidatePool),
			QuotedCount:    0,
			MatchedCount:   0,
			MatchedPool:    []map[string]any{},
		}
	}

	if tueDate != "" && todayStr < tueDate {
		return emptyRes("pre_market")
	}

	maxQuoteMin := -1
	quotedCount := 0
	for _, row := range candidatePool {
		code, _ := row["code"].(string)
		q, ok := quotes[code]
		if !ok || q.Price <= 0 {
			continue
		}
		if q.Time != "" {
			qDate, qH, qM, okTime := parseTuesdayQuoteTime(q.Time)
			if okTime && qDate == tueCompact {
				quotedCount++
				curMin := qH*60 + qM
				if curMin > maxQuoteMin {
					maxQuoteMin = curMin
				}
			}
		} else {
			quotedCount++
		}
	}

	var slot int
	var okSlot bool
	var effMin int
	if maxQuoteMin >= 0 {
		slot, okSlot = TuesdayMinuteSlot(maxQuoteMin/60, maxQuoteMin%60)
		effMin = maxQuoteMin
	} else {
		slot, okSlot = TuesdayMinuteSlot(sh.Hour(), sh.Minute())
		effMin = hm
	}
	if !okSlot {
		return emptyRes("pre_market")
	}

	asOfTime := TuesdaySlotHHMM(slot)
	marketState := "trading"
	if todayStr > tueDate {
		marketState = "historical_closed"
	} else if slot >= TuesdayMinuteSlots-1 && effMin >= 15*60 {
		marketState = "closed"
	}

	matched := make([]map[string]any, 0)
	for _, row := range candidatePool {
		code, _ := row["code"].(string)
		if code == "" {
			continue
		}
		q, ok := quotes[code]
		if !ok || q.Price <= 0 || q.Amount <= 0 {
			continue
		}
		if q.Time != "" {
			if qDate, _, _, okTime := parseTuesdayQuoteTime(q.Time); okTime && tueCompact != "" && qDate != tueCompact {
				continue
			}
		}

		monFullAmt, okMon := mapOptFloat(row, "mon_amount")
		if !okMon || monFullAmt <= 0 {
			continue
		}
		if !(q.Amount > monFullAmt) {
			continue
		}

		vsMonFullRatio := RoundHalfEven(q.Amount/monFullAmt, 2)

		item := clonePoolRow(row, extractStringSlice(row["core_themes"]))
		if userThemes := extractStringSlice(row["user_themes"]); len(userThemes) > 0 {
			item["user_themes"] = userThemes
		}
		item["tue_price"] = RoundHalfEven(q.Price, 2)
		item["tue_change_pct"] = RoundHalfEven(q.ChangePct, 2)
		if isFinite(q.High) && q.High > 0 {
			item["tue_high"] = RoundHalfEven(q.High, 2)
		}
		item["tue_cum_amount"] = RoundHalfEven(q.Amount, 0)
		item["diff_amount"] = RoundHalfEven(q.Amount-monFullAmt, 0)
		item["tue_vs_mon_full_ratio"] = vsMonFullRatio
		item["as_of_time"] = asOfTime
		matched = append(matched, CleanMap(item))
	}

	sort.SliceStable(matched, func(i, j int) bool {
		ri, oki := mapOptFloat(matched[i], "tue_vs_mon_full_ratio")
		rj, okj := mapOptFloat(matched[j], "tue_vs_mon_full_ratio")
		if oki != okj {
			return oki
		}
		if oki && okj && ri != rj {
			return ri > rj
		}
		di, _ := mapOptFloat(matched[i], "diff_amount")
		dj, _ := mapOptFloat(matched[j], "diff_amount")
		if di != dj {
			return di > dj
		}
		rankI, okRI := mapOptFloat(matched[i], "mon_amount_rank")
		rankJ, okRJ := mapOptFloat(matched[j], "mon_amount_rank")
		if okRI && okRJ && rankI != rankJ {
			return rankI < rankJ
		}
		ci, _ := matched[i]["code"].(string)
		cj, _ := matched[j]["code"].(string)
		return ci < cj
	})

	return TuesdayLiveResult{
		TueDate:        tueDate,
		MarketState:    marketState,
		AsOfTime:       asOfTime,
		MinuteSlot:     slot,
		RefreshedAt:    refreshedAt,
		CandidateCount: len(candidatePool),
		QuotedCount:    quotedCount,
		MatchedCount:   len(matched),
		MatchedPool:    matched,
	}
}

// EvaluateTuesdayWindow3Live evaluates remaining Window 2 stocks during Wednesday trading:
//   - Condition: wed_high > tue_high (strict >, unified QFQ basis, NO turnover check).
//   - Stocks already in existingWindow3 are never re-added or written back to Window 2.
func EvaluateTuesdayWindow3Live(
	remainingWindow2 []map[string]any,
	existingWindow3 []map[string]any,
	wedDate string,
	quotes map[string]TuesdayLiveQuote,
	now time.Time,
) TuesdayWindow3LiveResult {
	sh := now.In(shanghaiLocFixed())
	todayStr := sh.Format("2006-01-02")
	hm := sh.Hour()*60 + sh.Minute()
	refreshedAt := sh.Format("15:04:05")
	wedTrim := strings.TrimSpace(wedDate)
	wedCompact := strings.ReplaceAll(wedTrim, "-", "")

	emptyRes := func(state string) TuesdayWindow3LiveResult {
		return TuesdayWindow3LiveResult{
			WedDate:              wedTrim,
			MarketState:          state,
			AsOfTime:             "",
			MinuteSlot:           0,
			RefreshedAt:          refreshedAt,
			QuotedCount:          0,
			TriggeredItems:       []map[string]any{},
			RemainingLivePatches: map[string]map[string]any{},
			ExistingW3Patches:    map[string]map[string]any{},
		}
	}

	if wedTrim == "" {
		return emptyRes("closed")
	}
	if todayStr < wedTrim {
		return emptyRes("wed_pre_market")
	}

	maxQuoteMin := -1
	quotedCount := 0
	inspectQuote := func(code string) {
		q, ok := quotes[code]
		if !ok || q.Price <= 0 {
			return
		}
		if q.Time != "" {
			qDate, qH, qM, okTime := parseTuesdayQuoteTime(q.Time)
			if okTime && qDate == wedCompact {
				quotedCount++
				curMin := qH*60 + qM
				if curMin > maxQuoteMin {
					maxQuoteMin = curMin
				}
			}
		} else {
			quotedCount++
		}
	}
	for _, row := range remainingWindow2 {
		if code, _ := row["code"].(string); code != "" {
			inspectQuote(code)
		}
	}
	for _, row := range existingWindow3 {
		if code, _ := row["code"].(string); code != "" {
			inspectQuote(code)
		}
	}

	var slot int
	var okSlot bool
	var effMin int
	if maxQuoteMin >= 0 {
		slot, okSlot = TuesdayMinuteSlot(maxQuoteMin/60, maxQuoteMin%60)
		effMin = maxQuoteMin
	} else {
		slot, okSlot = TuesdayMinuteSlot(sh.Hour(), sh.Minute())
		effMin = hm
	}
	if !okSlot {
		return emptyRes("wed_pre_market")
	}

	asOfTime := TuesdaySlotHHMM(slot)
	marketState := "wed_trading"
	if todayStr > wedTrim {
		marketState = "historical_closed"
	} else if slot >= TuesdayMinuteSlots-1 && effMin >= 15*60 {
		marketState = "wed_closed"
	}

	existingW3Codes := make(map[string]struct{}, len(existingWindow3))
	existingW3Patches := make(map[string]map[string]any, len(existingWindow3))
	for _, row := range existingWindow3 {
		code, _ := row["code"].(string)
		code = strings.TrimSpace(code)
		if code == "" {
			continue
		}
		existingW3Codes[code] = struct{}{}
		q, ok := quotes[code]
		if !ok || q.Price <= 0 || q.High <= 0 {
			continue
		}
		if q.Time != "" {
			if qDate, _, _, okTime := parseTuesdayQuoteTime(q.Time); okTime && wedCompact != "" && qDate != wedCompact {
				continue
			}
		}
		effHigh := q.High
		if prevHigh, okPrev := mapOptFloat(row, "wed_high"); okPrev && prevHigh > effHigh {
			effHigh = prevHigh
		}
		patch := map[string]any{
			"wed_price":      RoundHalfEven(q.Price, 2),
			"wed_change_pct": RoundHalfEven(q.ChangePct, 2),
			"wed_high":       RoundHalfEven(effHigh, 2),
			"wed_amount":     RoundHalfEven(q.Amount, 0),
			"as_of_time":     asOfTime,
		}
		if tueHigh, okTue := mapOptFloat(row, "tue_high"); okTue && tueHigh > 0 {
			patch["high_breakout_pct"] = RoundHalfEven((effHigh/tueHigh-1.0)*100.0, 2)
		}
		existingW3Patches[code] = CleanMap(patch)
	}

	triggered := make([]map[string]any, 0)
	remainingPatches := make(map[string]map[string]any)
	seenW2 := make(map[string]struct{}, len(remainingWindow2))

	for _, row := range remainingWindow2 {
		code, _ := row["code"].(string)
		code = strings.TrimSpace(code)
		if code == "" {
			continue
		}
		if _, alreadyInW3 := existingW3Codes[code]; alreadyInW3 {
			continue
		}
		if _, dup := seenW2[code]; dup {
			continue
		}
		seenW2[code] = struct{}{}

		tueHigh, okTue := mapOptFloat(row, "tue_high")
		if !okTue || tueHigh <= 0 {
			continue
		}
		q, ok := quotes[code]
		if !ok || q.Price <= 0 || !isFinite(q.High) || q.High <= 0 {
			continue
		}
		if q.Time != "" {
			if qDate, _, _, okTime := parseTuesdayQuoteTime(q.Time); okTime && wedCompact != "" && qDate != wedCompact {
				continue
			}
		}

		// Strictly wed_high > tue_high (unified QFQ basis, no turnover check).
		if q.High > tueHigh+1e-9 {
			item := clonePoolRow(row, extractStringSlice(row["core_themes"]))
			if userThemes := extractStringSlice(row["user_themes"]); len(userThemes) > 0 {
				item["user_themes"] = userThemes
			}
			item["wed_date"] = wedTrim
			item["tue_high"] = RoundHalfEven(tueHigh, 2)
			item["wed_price"] = RoundHalfEven(q.Price, 2)
			item["wed_change_pct"] = RoundHalfEven(q.ChangePct, 2)
			item["wed_high"] = RoundHalfEven(q.High, 2)
			item["wed_amount"] = RoundHalfEven(math.Max(0, q.Amount), 0)
			item["high_breakout_pct"] = RoundHalfEven((q.High/tueHigh-1.0)*100.0, 2)
			item["trigger_time"] = asOfTime
			item["as_of_time"] = asOfTime
			triggered = append(triggered, CleanMap(item))
			existingW3Codes[code] = struct{}{}
		} else {
			remainingPatches[code] = CleanMap(map[string]any{
				"wed_price":      RoundHalfEven(q.Price, 2),
				"wed_change_pct": RoundHalfEven(q.ChangePct, 2),
				"wed_high":       RoundHalfEven(q.High, 2),
				"wed_amount":     RoundHalfEven(math.Max(0, q.Amount), 0),
				"wed_gap_pct":    RoundHalfEven((q.High/tueHigh-1.0)*100.0, 2),
			})
		}
	}

	SortTuesdayWindow3Pool(triggered)

	return TuesdayWindow3LiveResult{
		WedDate:              wedTrim,
		MarketState:          marketState,
		AsOfTime:             asOfTime,
		MinuteSlot:           slot,
		RefreshedAt:          refreshedAt,
		QuotedCount:          quotedCount,
		TriggeredItems:       triggered,
		RemainingLivePatches: remainingPatches,
		ExistingW3Patches:    existingW3Patches,
	}
}

// SortTuesdayWindow3Pool orders Window 3 stocks by high_breakout_pct descending,
// then mon_amount_rank ascending, then code ascending.
func SortTuesdayWindow3Pool(rows []map[string]any) {
	sort.SliceStable(rows, func(i, j int) bool {
		bi, oki := mapOptFloat(rows[i], "high_breakout_pct")
		bj, okj := mapOptFloat(rows[j], "high_breakout_pct")
		if oki != okj {
			return oki
		}
		if oki && okj && bi != bj {
			return bi > bj
		}
		ri, okRI := mapOptFloat(rows[i], "mon_amount_rank")
		rj, okRJ := mapOptFloat(rows[j], "mon_amount_rank")
		if okRI && okRJ && ri != rj {
			return ri < rj
		}
		ci, _ := rows[i]["code"].(string)
		cj, _ := rows[j]["code"].(string)
		return ci < cj
	})
}

func extractStringSlice(raw any) []string {
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return []string{}
	}
}
