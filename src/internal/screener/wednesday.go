package screener

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Wednesday ("周三见") A-share turnover amount breakout screening constants.
const (
	WednesdayIndexCode           = "sh000001"
	WednesdayIndexDays           = 40
	WednesdayKlineDays           = 20
	WednesdayCurrentKlineDays    = 12
	WednesdayPrunePhase1Size     = 1500
	WednesdayPruneMinUniverse    = 2000
	WednesdayTopN                = 1500
	WednesdayMaxTopN             = 10000
	WednesdayDefaultWorkers      = 24
	WednesdayMaxWorkers          = 32
	WednesdayMaxCoreThemes       = 2
	WednesdayThemeMaxWorkers     = 16
)

// DefaultWednesdayNoiseKeywords mirrors wednesday_service.py _THEME_NOISE_SUBSTRINGS.
// Treat this slice as read-only; pass overrides via WednesdayParams.NoiseKeywords or
// append additions via WednesdayParams.ExtraNoiseKeywords.
var DefaultWednesdayNoiseKeywords = []string{
	"融资融券",
	"转融券",
	"深股通",
	"沪股通",
	"陆股通",
	"MSCI",
	"富时罗素",
	"标普",
	"标准普尔",
	"HS300",
	"沪深300",
	"上证",
	"深证",
	"中证",
	"创业板综",
	"创业蓝筹",
	"科创板",
	"科创50",
	"基金",
	"社保",
	"机构",
	"QFII",
	"证金",
	"汇金",
	"增持",
	"减持",
	"回购",
	"分红",
	"高股息",
	"破净",
	"百元股",
	"昨日",
	"连板",
	"涨停",
	"次新",
	"ST股",
	"可转债",
	"AB股",
	"AH股",
	"专精特新",
	"预盈",
	"预亏",
	"股权激励",
	"举牌",
	"送转",
	"高送转",
	"新股",
}

// WednesdayParams configures a "周三见" screening run.
type WednesdayParams struct {
	UseProxy   bool   `json:"use_proxy"`
	Workers    int    `json:"workers"`
	TopN       int    `json:"top_n"`
	WeekMonday string `json:"week_monday"`
	// NoiseKeywords replaces DefaultWednesdayNoiseKeywords when non-empty.
	// When nil or empty, DefaultWednesdayNoiseKeywords is used.
	NoiseKeywords []string `json:"noise_keywords,omitempty"`
	// ExtraNoiseKeywords appends additional substring filters to the active noise wordlist
	// (either DefaultWednesdayNoiseKeywords or NoiseKeywords).
	ExtraNoiseKeywords []string `json:"extra_noise_keywords,omitempty"`
}

// DefaultWednesdayParams returns the default parameters for a "周三见" run.
func DefaultWednesdayParams() WednesdayParams {
	return WednesdayParams{
		Workers: WednesdayDefaultWorkers,
		TopN:    WednesdayTopN,
	}
}

// WednesdayProvider abstracts external data sources for "周三见" so screening logic
// stays pure and fully testable offline.
type WednesdayProvider interface {
	FetchIndexDaily(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, error)
	FetchFullSnapshots(ctx context.Context, useProxy bool) ([]AShareCandidate, string, error)
	FetchDaily(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, string, error)
	FetchCoreConcepts(ctx context.Context, code string, useProxy bool) ([]string, error)
}

// WednesdayOutput holds the structured result of a "周三见" run, matching
// wednesday_service.py and the database/frontend contract.
type WednesdayOutput struct {
	WeekMonday     string           `json:"week_monday"`
	MonDate        string           `json:"mon_date"`
	TueDate        string           `json:"tue_date"`
	WedDate        string           `json:"wed_date"`
	DataSource     string           `json:"data_source"`
	DurationSec    float64          `json:"duration_sec"`
	Stats          map[string]any   `json:"stats"`
	AvailableWeeks []map[string]any `json:"available_weeks"`
	OverlapPool    []map[string]any `json:"overlap_pool"`
	TuesdayPool    []map[string]any `json:"tuesday_pool"`
	WednesdayPool  []map[string]any `json:"wednesday_pool"`
	// CandidatePool is the frozen Monday pool (Window 1): Top N by Monday turnover with mon_high > prev_high.
	CandidatePool []map[string]any `json:"candidate_pool"`
	PrevTradeDate string           `json:"prev_trade_date"`
	TopN          int              `json:"top_n"`
	FrozenAt      string           `json:"frozen_at"`
	Window2Frozen bool             `json:"window2_frozen"`
	Window3Frozen bool             `json:"window3_frozen"`
}

// IsWednesdayNoiseTheme reports whether a concept/industry tag should be filtered out.
// When keywords is nil or empty, DefaultWednesdayNoiseKeywords is used.
func IsWednesdayNoiseTheme(name string, keywords []string) bool {
	s := strings.TrimSpace(name)
	if s == "" {
		return true
	}
	if strings.HasSuffix(s, "板块") || strings.HasSuffix(s, "_") {
		return true
	}
	active := keywords
	if len(active) == 0 {
		active = DefaultWednesdayNoiseKeywords
	}
	for _, tok := range active {
		if tok != "" && strings.Contains(s, tok) {
			return true
		}
	}
	return false
}

// FilterWednesdayConcepts trims, filters noise tags using keywords (defaulting to
// DefaultWednesdayNoiseKeywords when empty), deduplicates, and caps output at maxCount
// (defaulting to WednesdayMaxCoreThemes when maxCount <= 0). Always returns a non-nil slice.
func FilterWednesdayConcepts(raw []string, keywords []string, maxCount int) []string {
	if maxCount <= 0 {
		maxCount = WednesdayMaxCoreThemes
	}
	picked := make([]string, 0, maxCount)
	seen := make(map[string]struct{}, maxCount)
	for _, entry := range raw {
		name := strings.TrimSpace(entry)
		if name == "" || IsWednesdayNoiseTheme(name, keywords) {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		picked = append(picked, name)
		if len(picked) >= maxCount {
			break
		}
	}
	return picked
}

func resolveWednesdayNoiseKeywords(params WednesdayParams) []string {
	base := DefaultWednesdayNoiseKeywords
	if len(params.NoiseKeywords) > 0 {
		base = params.NoiseKeywords
	}
	out := make([]string, 0, len(base)+len(params.ExtraNoiseKeywords))
	out = append(out, base...)
	out = append(out, params.ExtraNoiseKeywords...)
	return out
}

func normalizeWednesdayWorkers(w int) int {
	if w <= 0 {
		return WednesdayDefaultWorkers
	}
	if w > WednesdayMaxWorkers {
		return WednesdayMaxWorkers
	}
	return w
}

func normalizeWednesdayTopN(topN int) int {
	if topN <= 0 {
		return WednesdayTopN
	}
	if topN > WednesdayMaxTopN {
		return WednesdayMaxTopN
	}
	return topN
}

func safeEmit(emit ProgressFunc, stage string, progress float64, done, total, kept int, logLine string) {
	if emit != nil {
		emit(stage, progress, done, total, kept, logLine)
	}
}

func isSTARCode(code string) bool {
	c := strings.ToLower(strings.TrimSpace(code))
	c = strings.TrimPrefix(c, "sh")
	c = strings.TrimPrefix(c, "sz")
	c = strings.TrimPrefix(c, "bj")
	return strings.HasPrefix(c, "688") || strings.HasPrefix(c, "689")
}

// normalizeWednesdayAmount returns daily turnover amount in yuan (元).
// It prefers bar.Amount when finite and > 0; otherwise it falls back to
// close * volume for STAR board (688/689, reported in shares) and
// close * volume * 100 for all other boards (reported in hands).
func normalizeWednesdayAmount(code string, bar Bar) float64 {
	if isFinite(bar.Amount) && bar.Amount > 0 {
		return bar.Amount
	}
	if isFinite(bar.Close) && bar.Close > 0 && isFinite(bar.Volume) && bar.Volume > 0 {
		if isSTARCode(code) {
			return bar.Close * bar.Volume
		}
		return bar.Close * bar.Volume * 100.0
	}
	return 0
}

// wednesdayNow is overridable in tests.
var wednesdayNow = time.Now

// wednesdayDaySettled reports whether the A-share session of date (YYYY-MM-DD) has closed
// (strictly before today, or today at/after 15:00 Asia/Shanghai).
func wednesdayDaySettled(date string) bool {
	now := wednesdayNow().In(shanghaiLocFixed())
	today := now.Format("2006-01-02")
	if date < today {
		return true
	}
	return date == today && now.Hour()*60+now.Minute() >= 15*60
}

type wednesdayWeekKey struct {
	year int
	week int
}

type wednesdayWeekEntry struct {
	key     wednesdayWeekKey
	monDate string
	tueDate string
	wedDate string
}

// resolveWednesdayWeekContext anchors Mon/Tue/Wed trading dates on sh000001 index bars
// and also returns the latest trading date in the calendar.
func resolveWednesdayWeekContext(bars []Bar, requestedMonday string) (monDate, tueDate, wedDate string, availableWeeks []map[string]any, latestMarketDate string, err error) {
	if len(bars) == 0 {
		return "", "", "", nil, "", fmt.Errorf("无法获取上证指数交易日历，请检查网络连接。")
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
	if len(dates) > 0 {
		latestMarketDate = dates[len(dates)-1]
	}

	weeks := make(map[wednesdayWeekKey]*wednesdayWeekEntry)
	for _, dStr := range dates {
		dObj, parseErr := time.Parse("2006-01-02", dStr)
		if parseErr != nil {
			continue
		}
		y, w := dObj.ISOWeek()
		key := wednesdayWeekKey{year: y, week: w}
		entry, ok := weeks[key]
		if !ok {
			entry = &wednesdayWeekEntry{key: key}
			weeks[key] = entry
		}
		switch dObj.Weekday() {
		case time.Monday:
			entry.monDate = dStr
		case time.Tuesday:
			entry.tueDate = dStr
		case time.Wednesday:
			entry.wedDate = dStr
		}
	}

	complete := make([]wednesdayWeekEntry, 0, len(weeks))
	for _, entry := range weeks {
		if entry.monDate != "" && entry.tueDate != "" && entry.wedDate != "" {
			complete = append(complete, *entry)
		}
	}
	sort.Slice(complete, func(i, j int) bool {
		if complete[i].key.year != complete[j].key.year {
			return complete[i].key.year > complete[j].key.year
		}
		return complete[i].key.week > complete[j].key.week
	})

	// An in-progress week (Monday closed, Tuesday/Wednesday not fully traded yet) is eligible so the
	// Monday candidate pool can be frozen and then refreshed live on Tuesday / Wednesday.
	var partial *wednesdayWeekEntry
	for _, entry := range weeks {
		if entry.monDate == "" || (entry.tueDate != "" && entry.wedDate != "") {
			continue
		}
		if len(complete) > 0 && (entry.key.year < complete[0].key.year ||
			(entry.key.year == complete[0].key.year && entry.key.week <= complete[0].key.week)) {
			continue
		}
		if partial == nil || entry.monDate > partial.monDate {
			cp := *entry
			partial = &cp
		}
	}
	if partial != nil {
		monT, _ := time.Parse("2006-01-02", partial.monDate)
		missingTue, missingWed := partial.tueDate == "", partial.wedDate == ""
		if partial.tueDate == "" {
			partial.tueDate = monT.AddDate(0, 0, 1).Format("2006-01-02")
		}
		if partial.wedDate == "" {
			partial.wedDate = monT.AddDate(0, 0, 2).Format("2006-01-02")
		}
		// Missing days must still be in the future; otherwise it is a holiday-shortened week.
		if (missingTue && partial.tueDate <= latestMarketDate) || (missingWed && partial.wedDate <= latestMarketDate) {
			partial = nil
		}
	}

	if len(complete) == 0 && partial == nil {
		return "", "", "", nil, "", fmt.Errorf("近期交易日历中暂无包含完整周一至周三的交易周。")
	}

	availableWeeks = make([]map[string]any, 0, len(complete)+1)
	if partial != nil {
		availableWeeks = append(availableWeeks, CleanMap(map[string]any{
			"week_monday": partial.monDate,
			"mon_date":    partial.monDate,
			"tue_date":    partial.tueDate,
			"wed_date":    partial.wedDate,
			"label":       fmt.Sprintf("%s ~ %s（进行中）", partial.monDate, partial.wedDate),
		}))
	}
	for _, w := range complete {
		availableWeeks = append(availableWeeks, CleanMap(map[string]any{
			"week_monday": w.monDate,
			"mon_date":    w.monDate,
			"tue_date":    w.tueDate,
			"wed_date":    w.wedDate,
			"label":       fmt.Sprintf("%s ~ %s", w.monDate, w.wedDate),
		}))
	}

	var target wednesdayWeekEntry
	if partial != nil {
		target = *partial
	} else {
		target = complete[0]
	}
	req := strings.TrimSpace(requestedMonday)
	if req != "" && partial != nil && partial.monDate == req {
		req = ""
	} else if req != "" && partial != nil && len(complete) > 0 {
		target = complete[0]
	}
	if req != "" {
		found := false
		for _, w := range complete {
			if w.monDate == req {
				target = w
				found = true
				break
			}
		}
		if !found {
			return "", "", "", nil, "", fmt.Errorf("未找到基准日为 %s 的完整周（需包含周一至周三交易日）。", req)
		}
	}

	return target.monDate, target.tueDate, target.wedDate, availableWeeks, latestMarketDate, nil
}

// resolveWednesdayWeek anchors Mon/Tue/Wed trading dates on sh000001 index bars.
// Only ISO calendar weeks that actually contain Monday, Tuesday, and Wednesday
// trading sessions are retained so holiday weeks are skipped rather than mislabeling
// Tuesday/Thursday sessions.
func resolveWednesdayWeek(bars []Bar, requestedMonday string) (monDate, tueDate, wedDate string, availableWeeks []map[string]any, err error) {
	monDate, tueDate, wedDate, availableWeeks, _, err = resolveWednesdayWeekContext(bars, requestedMonday)
	return monDate, tueDate, wedDate, availableWeeks, err
}

func isAllowedWednesdayBoard(board string) bool {
	return board == "沪主板" || board == "深主板" || board == "创业板" || board == "科创板"
}

func normalizeWednesdayTXSymbol(item AShareCandidate) string {
	tx := strings.ToLower(strings.TrimSpace(item.TXSymbol))
	if tx != "" {
		return tx
	}
	code := strings.TrimSpace(item.Code)
	if strings.HasPrefix(code, "6") {
		return "sh" + code
	}
	return "sz" + code
}

func filterWednesdayUniverse(rawRows []AShareCandidate) []AShareCandidate {
	universe := make([]AShareCandidate, 0, len(rawRows))
	seen := make(map[string]struct{}, len(rawRows))
	for _, row := range rawRows {
		code := strings.TrimSpace(row.Code)
		if code == "" {
			continue
		}
		row.Code = code
		if _, dup := seen[code]; dup {
			continue
		}
		board := strings.TrimSpace(row.Board)
		if board == "" {
			board = ClassifyBoard(code)
		}
		row.Board = board
		if !isAllowedWednesdayBoard(board) {
			continue
		}
		if IsExcludedAShareName(row.Name) {
			continue
		}
		state := strings.ToUpper(strings.TrimSpace(row.State))
		if state == "S" || state == "D" {
			continue
		}
		seen[code] = struct{}{}
		universe = append(universe, row)
	}
	return universe
}

type wednesdayDayMetrics struct {
	volume      float64
	close       float64
	high        float64
	hasHigh     bool
	prevHigh    float64
	hasPrevHigh bool
	amount      float64
	changePct   *float64
}

func sortBarsByDate(bars []Bar) []Bar {
	out := make([]Bar, 0, len(bars))
	for _, b := range bars {
		d := strings.TrimSpace(b.Date)
		if len(d) < 10 {
			continue
		}
		b.Date = d[:10]
		out = append(out, b)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Date < out[j].Date
	})
	return out
}

func extractWednesdayDayMetrics(code string, sortedBars []Bar, targetDate string) *wednesdayDayMetrics {
	if len(sortedBars) == 0 {
		return nil
	}
	idx := -1
	for i := range sortedBars {
		if sortedBars[i].Date == targetDate {
			idx = i
		}
	}
	if idx < 0 {
		return nil
	}
	cur := sortedBars[idx]
	m := &wednesdayDayMetrics{
		volume: cur.Volume,
		close:  cur.Close,
		amount: normalizeWednesdayAmount(code, cur),
	}
	if isFinite(cur.High) && cur.High > 0 {
		m.high = cur.High
		m.hasHigh = true
	}
	if idx > 0 {
		prev := sortedBars[idx-1]
		if isFinite(prev.High) && prev.High > 0 {
			m.prevHigh = prev.High
			m.hasPrevHigh = true
		}
		if isFinite(prev.Close) && prev.Close > 0 && isFinite(cur.Close) {
			chg := RoundHalfEven((cur.Close/prev.Close-1.0)*100.0, 2)
			m.changePct = &chg
		}
	}
	return m
}

func buildWednesdayPoolRecord(
	item AShareCandidate,
	rank int,
	mon *wednesdayDayMetrics,
	tue *wednesdayDayMetrics,
	wed *wednesdayDayMetrics,
	prevDate, monDate, tueDate, wedDate string,
	inTue, inWed bool,
) map[string]any {
	code := item.Code
	txSym := normalizeWednesdayTXSymbol(item)
	suffix := "SZ"
	if strings.HasPrefix(txSym, "sh") {
		suffix = "SH"
	}

	monAmt := mon.amount
	var tueAmt any
	var wedAmt any
	var tuePrice any
	var wedPrice any
	var tueRatio any
	var wedVsTueRatio any
	var wedRatio any
	var tueChg any
	var wedChg any

	if tue != nil {
		tueAmt = RoundHalfEven(tue.amount, 0)
		if tue.close > 0 {
			tuePrice = RoundHalfEven(tue.close, 2)
		}
		if monAmt > 0 {
			tueRatio = RoundHalfEven(tue.amount/monAmt, 2)
		}
		if tue.changePct != nil {
			tueChg = *tue.changePct
		}
	}
	if wed != nil {
		wedAmt = RoundHalfEven(wed.amount, 0)
		if wed.close > 0 {
			wedPrice = RoundHalfEven(wed.close, 2)
		}
		if monAmt > 0 {
			wedRatio = RoundHalfEven(wed.amount/monAmt, 2)
		}
		if tue != nil && tue.amount > 0 {
			wedVsTueRatio = RoundHalfEven(wed.amount/tue.amount, 2)
		}
		if wed.changePct != nil {
			wedChg = *wed.changePct
		}
	}

	var monChg any
	if mon.changePct != nil {
		monChg = *mon.changePct
	}
	var prevHigh any
	if mon.hasPrevHigh {
		prevHigh = RoundHalfEven(mon.prevHigh, 2)
	}
	var monHigh any
	if mon.hasHigh {
		monHigh = RoundHalfEven(mon.high, 2)
	}
	var highDiffPct any
	if mon.hasHigh && mon.hasPrevHigh && mon.prevHigh > 0 {
		highDiffPct = RoundHalfEven((mon.high/mon.prevHigh-1.0)*100.0, 2)
	}

	latest := mon
	if wed != nil {
		latest = wed
	} else if tue != nil {
		latest = tue
	}
	var latestChg any
	if latest.changePct != nil {
		latestChg = *latest.changePct
	}

	var mcapYi any
	if item.MCapYuan != nil && isFinite(*item.MCapYuan) && *item.MCapYuan > 0 {
		mcapYi = RoundHalfEven(*item.MCapYuan/1e8, 2)
	}

	return map[string]any{
		"code":              code,
		"symbol":            fmt.Sprintf("%s.%s", code, suffix),
		"tx_symbol":         txSym,
		"name":              item.Name,
		"board":             item.Board,
		"industry":          strings.TrimSpace(item.Industry),
		"close":             RoundHalfEven(latest.close, 2),
		"change_pct":        latestChg,
		"prev_trade_date":   prevDate,
		"mon_date":          monDate,
		"tue_date":          tueDate,
		"wed_date":          wedDate,
		"mon_amount_rank":   rank,
		"prev_high":         prevHigh,
		"mon_high":          monHigh,
		"high_diff_pct":     highDiffPct,
		"mon_close":         RoundHalfEven(mon.close, 2),
		"mon_amount":        RoundHalfEven(monAmt, 0),
		"tue_price":         tuePrice,
		"tue_close":         tuePrice,
		"tue_amount":        tueAmt,
		"wed_price":         wedPrice,
		"wed_amount":        wedAmt,
		"tue_vs_mon_ratio":  tueRatio,
		"wed_vs_tue_ratio":  wedVsTueRatio,
		"wed_vs_mon_ratio":  wedRatio,
		"mon_change_pct":    monChg,
		"tue_change_pct":    tueChg,
		"wed_change_pct":    wedChg,
		"in_tuesday_pool":   inTue,
		"in_wednesday_pool": inWed,
		"mcap_yi":           mcapYi,
		"core_themes":       []string{},
	}
}

func clonePoolRow(src map[string]any, themes []string) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	copiedThemes := make([]string, len(themes))
	copy(copiedThemes, themes)
	dst["core_themes"] = copiedThemes
	return CleanMap(dst)
}

func sortPoolByRatio(rows []map[string]any, ratioKeys []string) {
	sort.SliceStable(rows, func(i, j int) bool {
		for _, key := range ratioKeys {
			vi, _ := mapOptFloat(rows[i], key)
			vj, _ := mapOptFloat(rows[j], key)
			if vi != vj {
				return vi > vj
			}
		}
		ri, oki := rows[i]["mon_amount_rank"].(int)
		rj, okj := rows[j]["mon_amount_rank"].(int)
		if oki && okj && ri != rj {
			return ri < rj
		}
		ci, _ := rows[i]["code"].(string)
		cj, _ := rows[j]["code"].(string)
		return ci < cj
	})
}

func fetchOverlapCoreConcepts(
	ctx context.Context,
	provider WednesdayProvider,
	overlapPool []map[string]any,
	workers int,
	useProxy bool,
	noiseKeywords []string,
) (map[string][]string, error) {
	seen := make(map[string]struct{}, len(overlapPool))
	uniqueCodes := make([]string, 0, len(overlapPool))
	for _, row := range overlapPool {
		code, _ := row["code"].(string)
		if code == "" {
			continue
		}
		if _, dup := seen[code]; dup {
			continue
		}
		seen[code] = struct{}{}
		uniqueCodes = append(uniqueCodes, code)
	}
	themeMap := make(map[string][]string, len(uniqueCodes))
	if len(uniqueCodes) == 0 {
		return themeMap, nil
	}

	type conceptResult struct {
		code   string
		themes []string
	}

	workerCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()

	jobs := make(chan string, len(uniqueCodes))
	for _, code := range uniqueCodes {
		jobs <- code
	}
	close(jobs)

	workerCount := min(min(WednesdayThemeMaxWorkers, workers), len(uniqueCodes))
	resultsCh := make(chan conceptResult, len(uniqueCodes))
	var wg sync.WaitGroup
	for range workerCount {
		wg.Go(func() {
			for code := range jobs {
				if workerCtx.Err() != nil {
					return
				}
				raw, err := provider.FetchCoreConcepts(workerCtx, code, useProxy)
				if workerCtx.Err() != nil {
					return
				}
				if err != nil || len(raw) == 0 {
					resultsCh <- conceptResult{code: code, themes: []string{}}
					continue
				}
				filtered := FilterWednesdayConcepts(raw, noiseKeywords, WednesdayMaxCoreThemes)
				resultsCh <- conceptResult{code: code, themes: filtered}
			}
		})
	}

	go func() {
		wg.Wait()
		close(resultsCh)
	}()

	cancelled := false
	for res := range resultsCh {
		if ctx.Err() != nil {
			cancelWorkers()
			cancelled = true
			continue
		}
		themeMap[res.code] = res.themes
	}
	wg.Wait()
	if cancelled || ctx.Err() != nil {
		return nil, ErrCancelled
	}
	return themeMap, nil
}

// RunWednesdayScreening executes the full "周三见" pipeline:
//  1. Anchor Mon/Tue/Wed trading dates on sh000001 (recent 40 trading days).
//  2. Fetch full-market A-share snapshots (Main/ChiNext/STAR, excluding ST/delisted/suspended/IPO N,C).
//  3. Concurrently fetch recent 20 trading days per stock and normalize turnover amount in yuan (元).
//  4. Rank by Monday turnover amount descending, keep Top 1500, require mon_high > prev_high,
//     and exclude stocks suspended (missing bar or amount <= 0) on Mon/Tue/Wed.
//  5. Split into Tuesday pool (tue_amount > mon_amount), Wednesday pool (wed_amount > tue_amount),
//     and final deduplicated union pool (tuesday_pool ∪ wednesday_pool, stored in OverlapPool,
//     sorted by wed_vs_mon_ratio descending).
//  6. Fetch and noise-filter core concepts (max 2) only for the final pool; F10 failures degrade to [].
func RunWednesdayScreening(
	ctx context.Context,
	provider WednesdayProvider,
	params WednesdayParams,
	emit ProgressFunc,
) (*WednesdayOutput, error) {
	if provider == nil {
		return nil, fmt.Errorf("wednesday provider must not be nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return nil, ErrCancelled
	}

	workers := normalizeWednesdayWorkers(params.Workers)
	topNLimit := normalizeWednesdayTopN(params.TopN)
	noiseKeywords := resolveWednesdayNoiseKeywords(params)
	t0 := time.Now()

	safeEmit(emit, "解析交易周日历", 3.0, 0, 0, 0, "正在获取上证指数交易日历，定位周一/周二/周三基准日...")
	idxBars, err := provider.FetchIndexDaily(ctx, WednesdayIndexCode, WednesdayIndexDays, params.UseProxy)
	if ctx.Err() != nil {
		return nil, ErrCancelled
	}
	if err != nil {
		return nil, fmt.Errorf("获取上证指数交易日历失败: %w", err)
	}

	monDate, tueDate, wedDate, availableWeeks, latestMarketDate, err := resolveWednesdayWeekContext(idxBars, params.WeekMonday)
	if err != nil {
		return nil, err
	}

	safeEmit(emit, "拉取全 A 股快照", 8.0, 0, 0, 0,
		fmt.Sprintf("锁定基准周：%s（周一）~ %s（周三）。正在拉取全 A 股快照（剔除 ST 与北交所）...", monDate, wedDate))

	rawRows, snapshotSource, err := provider.FetchFullSnapshots(ctx, params.UseProxy)
	if ctx.Err() != nil {
		return nil, ErrCancelled
	}
	if err != nil {
		return nil, fmt.Errorf("拉取全 A 股快照失败: %w", err)
	}
	if len(rawRows) == 0 {
		return nil, fmt.Errorf("未能获取到任何 A 股市场快照数据，请检查网络连接。")
	}

	prevTradeDate := ""
	for _, b := range sortBarsByDate(idxBars) {
		if b.Date < monDate {
			prevTradeDate = b.Date
		}
	}

	universe := filterWednesdayUniverse(rawRows)
	totalUniverse := len(universe)
	tueSettled := wednesdayDaySettled(tueDate)
	wedSettled := tueSettled && wednesdayDaySettled(wedDate)
	isCurrentWednesday := latestMarketDate != "" && wedDate == latestMarketDate
	klineDays := WednesdayKlineDays
	if isCurrentWednesday {
		klineDays = WednesdayCurrentKlineDays
	}

	snapAmtCount := 0
	for _, r := range universe {
		if validPtrFloat(r.AmountYuan) && *r.AmountYuan > 0 {
			snapAmtCount++
		}
	}
	// Snapshot turnover reflects the latest trading day, so capping by snapshot
	// Top N is only exact when the latest market date is Monday itself.
	shouldCapBySnapshot := latestMarketDate == monDate &&
		snapAmtCount >= max(1, int(float64(totalUniverse)*0.5)) &&
		totalUniverse > topNLimit

	type extractedEntry struct {
		item AShareCandidate
		mon  *wednesdayDayMetrics
		tue  *wednesdayDayMetrics
		wed  *wednesdayDayMetrics
	}

	extracted := make([]extractedEntry, 0, min(totalUniverse, topNLimit))
	klineOK := 0
	klineFail := 0
	doneCount := 0
	prunedCount := 0

	fetchBatch := func(batchItems []AShareCandidate, totalTarget, baseDone int) error {
		if len(batchItems) == 0 {
			return nil
		}
		type fetchResult struct {
			item AShareCandidate
			bars []Bar
			err  error
		}

		workerCtx, cancelWorkers := context.WithCancel(ctx)
		defer cancelWorkers()

		jobs := make(chan AShareCandidate, len(batchItems))
		for _, item := range batchItems {
			jobs <- item
		}
		close(jobs)

		workerCount := min(workers, len(batchItems))
		resultsCh := make(chan fetchResult, len(batchItems))
		var wg sync.WaitGroup
		for range workerCount {
			wg.Go(func() {
				for item := range jobs {
					if workerCtx.Err() != nil {
						return
					}
					bars, _, fetchErr := provider.FetchDaily(workerCtx, item.Code, klineDays, params.UseProxy)
					if workerCtx.Err() != nil {
						return
					}
					resultsCh <- fetchResult{item: item, bars: bars, err: fetchErr}
				}
			})
		}

		go func() {
			wg.Wait()
			close(resultsCh)
		}()

		localDone := 0
		cancelled := false
		for res := range resultsCh {
			if ctx.Err() != nil {
				cancelWorkers()
				cancelled = true
				continue
			}
			localDone++
			curDone := baseDone + localDone
			if res.err != nil || len(res.bars) == 0 {
				klineFail++
			} else {
				sortedBars := sortBarsByDate(res.bars)
				if len(sortedBars) == 0 {
					klineFail++
				} else {
					klineOK++
					monM := extractWednesdayDayMetrics(res.item.Code, sortedBars, monDate)
					if monM != nil && monM.amount > 0 {
						var tueM, wedM *wednesdayDayMetrics
						if tueSettled {
							tueM = extractWednesdayDayMetrics(res.item.Code, sortedBars, tueDate)
						}
						if wedSettled {
							wedM = extractWednesdayDayMetrics(res.item.Code, sortedBars, wedDate)
						}
						extracted = append(extracted, extractedEntry{
							item: res.item,
							mon:  monM,
							tue:  tueM,
							wed:  wedM,
						})
					}
				}
			}

			if curDone%50 == 0 || localDone == len(batchItems) {
				pct := RoundHalfEven(15.0+78.0*float64(curDone)/float64(max(1, totalTarget)), 1)
				line := ""
				if curDone%250 == 0 || localDone == len(batchItems) {
					line = fmt.Sprintf("日线进度 %d/%d（成功 %d，含周一有效成交额 %d）", curDone, totalTarget, klineOK, len(extracted))
				}
				safeEmit(emit, "并发拉取周内日线", pct, curDone, totalTarget, len(extracted), line)
			}
		}

		wg.Wait()
		if cancelled || ctx.Err() != nil {
			return ErrCancelled
		}
		doneCount += localDone
		return nil
	}

	if shouldCapBySnapshot {
		sortedUniverse := make([]AShareCandidate, len(universe))
		copy(sortedUniverse, universe)
		sort.SliceStable(sortedUniverse, func(i, j int) bool {
			ai := derefFloat(sortedUniverse[i].AmountYuan, 0)
			aj := derefFloat(sortedUniverse[j].AmountYuan, 0)
			if ai != aj {
				return ai > aj
			}
			return sortedUniverse[i].Code < sortedUniverse[j].Code
		})
		target := sortedUniverse[:topNLimit]
		prunedCount = totalUniverse - len(target)

		safeEmit(emit, "并发拉取周内日线", 15.0, 0, len(target), 0,
			fmt.Sprintf("全 A 股有效池共 %d 只（数据源：%s），直接取最新成交额 Top %d 开始筛选（跳过 %d 只，近 %d 日，并发=%d）...",
				totalUniverse, snapshotSource, len(target), prunedCount, klineDays, workers))
		if err := fetchBatch(target, len(target), doneCount); err != nil {
			return nil, err
		}
	} else if totalUniverse > 0 {
		safeEmit(emit, "并发拉取周内日线", 15.0, 0, totalUniverse, 0,
			fmt.Sprintf("全 A 股有效池共 %d 只（数据源：%s），开始并发拉取近 %d 日 K 线（并发=%d）...",
				totalUniverse, snapshotSource, klineDays, workers))
		if err := fetchBatch(universe, totalUniverse, doneCount); err != nil {
			return nil, err
		}
	}

	if ctx.Err() != nil {
		return nil, ErrCancelled
	}

	safeEmit(emit, "筛选周一池与最终结果", 95.0, doneCount, max(1, doneCount), 0,
		fmt.Sprintf("正在按周一成交金额排序取 Top %d，筛选周一最高价 > 上一交易日最高价，剔除停牌后匹配周二 > 周一与周三 > 周二的并集结果...", topNLimit))

	sort.SliceStable(extracted, func(i, j int) bool {
		if extracted[i].mon.amount != extracted[j].mon.amount {
			return extracted[i].mon.amount > extracted[j].mon.amount
		}
		return extracted[i].item.Code < extracted[j].item.Code
	})

	topN := min(len(extracted), topNLimit)
	topCandidates := extracted[:topN]

	mondayPoolCount := 0
	candidateRaw := make([]map[string]any, 0)
	tuesdayRaw := make([]map[string]any, 0)
	wednesdayRaw := make([]map[string]any, 0)
	overlapRaw := make([]map[string]any, 0)

	for i, entry := range topCandidates {
		rank := i + 1
		if !entry.mon.hasHigh || !entry.mon.hasPrevHigh || entry.mon.high <= entry.mon.prevHigh {
			continue
		}
		// A stock suspended on an already-closed Tuesday / Wednesday (missing bar or non-positive
		// turnover amount) does not participate. Days that are not closed yet stay pending.
		if tueSettled && (entry.tue == nil || entry.tue.amount <= 0) {
			continue
		}
		if wedSettled && (entry.wed == nil || entry.wed.amount <= 0) {
			continue
		}
		mondayPoolCount++

		inTue := entry.tue != nil && entry.tue.amount > entry.mon.amount
		inWed := entry.tue != nil && entry.wed != nil && entry.wed.amount > entry.tue.amount

		rec := buildWednesdayPoolRecord(
			entry.item,
			rank,
			entry.mon,
			entry.tue,
			entry.wed,
			prevTradeDate,
			monDate,
			tueDate,
			wedDate,
			inTue,
			inWed,
		)
		candidateRaw = append(candidateRaw, rec)
		if !inTue && !inWed {
			continue
		}
		if inTue {
			tuesdayRaw = append(tuesdayRaw, rec)
		}
		if inWed {
			wednesdayRaw = append(wednesdayRaw, rec)
		}
		// Final pool is the deduplicated union of Tuesday pool and Wednesday pool (inTue || inWed).
		overlapRaw = append(overlapRaw, rec)
	}

	sortPoolByRatio(tuesdayRaw, []string{"tue_vs_mon_ratio"})
	sortPoolByRatio(wednesdayRaw, []string{"wed_vs_mon_ratio"})
	sortPoolByRatio(overlapRaw, []string{"wed_vs_mon_ratio", "tue_vs_mon_ratio"})

	themeMap := map[string][]string{}
	conceptTargets := overlapRaw
	if !wedSettled && len(candidateRaw) > 0 {
		conceptTargets = candidateRaw
	}
	if len(conceptTargets) > 0 {
		safeEmit(emit, "提取核心主题", 97.0, totalUniverse, totalUniverse, len(conceptTargets),
			fmt.Sprintf("正在为 %d 只标的提取核心主题/概念（每只最多 %d 个）...", len(conceptTargets), WednesdayMaxCoreThemes))
		themeMap, err = fetchOverlapCoreConcepts(ctx, provider, conceptTargets, workers, params.UseProxy, noiseKeywords)
		if err != nil {
			return nil, err
		}
	}

	materializePool := func(raw []map[string]any) []map[string]any {
		out := make([]map[string]any, len(raw))
		for i, row := range raw {
			code, _ := row["code"].(string)
			themes := themeMap[code]
			if themes == nil {
				themes = []string{}
			}
			out[i] = clonePoolRow(row, themes)
		}
		return out
	}

	candidatePool := materializePool(candidateRaw)
	tuesdayPool := materializePool(tuesdayRaw)
	wednesdayPool := materializePool(wednesdayRaw)
	overlapPool := materializePool(overlapRaw)

	duration := RoundHalfEven(time.Since(t0).Seconds(), 2)
	safeEmit(emit, "完成", 100.0, totalUniverse, totalUniverse, len(overlapPool),
		fmt.Sprintf("周三见筛选完成：周一 Top %d → 周一池 %d 只 → 最终入选 %d 只（剪枝跳过 %d 只，耗时 %.2fs）。",
			len(topCandidates), mondayPoolCount, len(overlapPool), prunedCount, duration))

	stats := CleanMap(map[string]any{
		"universe_count":       totalUniverse,
		"kline_fetched":        doneCount,
		"pruned_count":         prunedCount,
		"kline_ok":             klineOK,
		"kline_fail":           klineFail,
		"monday_top_count":     len(topCandidates),
		"monday_pool_count":    mondayPoolCount,
		"tuesday_pool_count":   len(tuesdayPool),
		"wednesday_pool_count": len(wednesdayPool),
		"overlap_count":        len(overlapPool),
		"top_n":                topNLimit,
	})

	return &WednesdayOutput{
		WeekMonday:     monDate,
		MonDate:        monDate,
		TueDate:        tueDate,
		WedDate:        wedDate,
		DataSource:     snapshotSource,
		DurationSec:    duration,
		Stats:          stats,
		AvailableWeeks: availableWeeks,
		OverlapPool:    overlapPool,
		TuesdayPool:    tuesdayPool,
		WednesdayPool:  wednesdayPool,
		CandidatePool:  candidatePool,
		PrevTradeDate:  prevTradeDate,
		TopN:           topNLimit,
		FrozenAt:       time.Now().In(shanghaiLocFixed()).Format("2006-01-02 15:04:05"),
		Window2Frozen:  tueSettled,
		Window3Frozen:  wedSettled,
	}, nil
}
