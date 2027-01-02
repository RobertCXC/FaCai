package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	CalendarSourceIndex            = "index"
	CalendarSourceObservedFallback = "observed_fallback"
	defaultAppearanceWindowDays    = 30
	maxAppearanceWindowDays        = 365
)

// ErrInvalidMarket is returned when a market value is not strictly "ashare" or "us".
var ErrInvalidMarket = errors.New("invalid market: must be ashare or us")

// TradingDaysProvider returns sorted YYYY-MM-DD trading dates (ascending) for the given market
// covering at least the requested rolling window size. Returning nil/empty or an error triggers
// fallback to completed run dates observed in SQLite.
type TradingDaysProvider func(ctx context.Context, market string, windowDays int) ([]string, error)

// AppearanceStats holds rolling N-trading-day screening appearance metrics for a stock.
// Field names preserve *_30d for API/frontend compatibility while window semantics are strictly
// trading days (default 30), never natural calendar days.
type AppearanceStats struct {
	Days30d               int      `json:"days_30d"`
	ObservedDays30d       int      `json:"observed_days_30d"`
	Sessions30d           int      `json:"sessions_30d"`
	ObservedSessions30d   int      `json:"observed_sessions_30d"`
	StrategyHits30d       int      `json:"strategy_hits_30d"`
	DistinctStrategies30d int      `json:"distinct_strategies_30d"`
	Strategies30d         []string `json:"strategies_30d"`
	StreakDays            int      `json:"streak_days"`
	FirstSeen             *string  `json:"first_seen"`
	LastSeen              *string  `json:"last_seen"`
	IsFirstAppearance     bool     `json:"is_first_appearance"`
	WindowStart           string   `json:"window_start"`
	WindowEnd             string   `json:"window_end"`
	WindowDays            int      `json:"window_days"`
	CalendarSource        string   `json:"calendar_source"`
}

// AppearanceMeta describes the resolved trading-day window used to compute appearance statistics.
type AppearanceMeta struct {
	Market              string `json:"market"`
	WindowDays          int    `json:"window_days"`
	WindowStart         string `json:"window_start"`
	WindowEnd           string `json:"window_end"`
	ObservedDays30d     int    `json:"observed_days_30d"`
	ObservedSessions30d int    `json:"observed_sessions_30d"`
	CalendarSource      string `json:"calendar_source"`
}

// AppearanceRunEntry represents one deduplicated (effective_date, strategy) screening hit.
type AppearanceRunEntry struct {
	Date       string   `json:"date"`
	RunID      int64    `json:"run_id"`
	BatchID    *int64   `json:"batch_id"`
	Strategy   string   `json:"strategy"`
	PatternTag string   `json:"pattern_tag"`
	Close      *float64 `json:"close"`
	ChangePct  *float64 `json:"change_pct"`
	RSScore    *float64 `json:"rs_score"`
	CreatedAt  string   `json:"created_at"`
}

// AppearanceDayEntry groups deduplicated strategy hits for a single trading date.
type AppearanceDayEntry struct {
	Date        string               `json:"date"`
	Strategies  []string             `json:"strategies"`
	PatternTags []string             `json:"pattern_tags"`
	Runs        []AppearanceRunEntry `json:"runs"`
}

// StockAppearanceHistory returns a stock's rolling trading-day summary and daily breakdown.
type StockAppearanceHistory struct {
	Market       string               `json:"market"`
	Symbol       string               `json:"symbol"`
	Summary      AppearanceStats      `json:"summary"`
	DailyHistory []AppearanceDayEntry `json:"daily_history"`
}

type appearanceSnapshot struct {
	meta         AppearanceMeta
	bySymbol     map[string]AppearanceStats
	dailyHistory []AppearanceDayEntry
}

func validateMarket(market string) (string, error) {
	m := strings.TrimSpace(market)
	if m != "ashare" && m != "us" {
		return "", fmt.Errorf("%w: %q", ErrInvalidMarket, market)
	}
	return m, nil
}

func clampWindowDays(windowDays int) int {
	if windowDays <= 0 {
		return defaultAppearanceWindowDays
	}
	if windowDays > maxAppearanceWindowDays {
		return maxAppearanceWindowDays
	}
	return windowDays
}

func normalizeHistorySymbol(symbol, market string) string {
	cleaned := strings.ToUpper(strings.TrimSpace(symbol))
	if cleaned == "" {
		return ""
	}
	if market == "ashare" {
		if strings.HasSuffix(cleaned, ".SH") || strings.HasSuffix(cleaned, ".SZ") || strings.HasSuffix(cleaned, ".BJ") {
			return cleaned[:len(cleaned)-3]
		}
		if len(cleaned) == 8 && (strings.HasPrefix(cleaned, "SH") || strings.HasPrefix(cleaned, "SZ") || strings.HasPrefix(cleaned, "BJ")) && allASCII(cleaned[2:]) {
			return cleaned[2:]
		}
		return cleaned
	}
	return strings.TrimSuffix(cleaned, ".US")
}

func expandSymbolVariants(targetSet map[string]struct{}, market string) []string {
	if len(targetSet) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(targetSet)*4)
	out := make([]string, 0, len(targetSet)*4)
	add := func(v string) {
		if _, ok := seen[v]; !ok {
			seen[v] = struct{}{}
			out = append(out, v)
		}
	}
	for sym := range targetSet {
		if sym == "" {
			continue
		}
		if market == "ashare" {
			add(sym)
			add(sym + ".SH")
			add(sym + ".SZ")
			add(sym + ".BJ")
			add("SH" + sym)
			add("SZ" + sym)
			add("BJ" + sym)
			add("sh" + sym)
			add("sz" + sym)
			add("bj" + sym)
		} else {
			add(sym)
			add(sym + ".US")
			low := strings.ToLower(sym)
			add(low)
			add(low + ".us")
		}
	}
	return out
}

func allASCII(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func shiftISODate(dateStr string, deltaDays int) string {
	t, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return dateStr
	}
	return t.AddDate(0, 0, deltaDays).Format("2006-01-02")
}

func todayInMarketTZ(market string) string {
	tzName := "America/New_York"
	if market == "ashare" {
		tzName = "Asia/Shanghai"
	}
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		return time.Now().Format("2006-01-02")
	}
	return time.Now().In(loc).Format("2006-01-02")
}

func normalizeTradingDays(raw []string, asOfDate string, windowDays int) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		d, ok := parseISODate(s)
		if !ok {
			continue
		}
		if asOfDate != "" && d > asOfDate {
			continue
		}
		if _, exists := seen[d]; exists {
			continue
		}
		seen[d] = struct{}{}
		out = append(out, d)
	}
	if len(out) == 0 {
		return nil
	}
	sort.Strings(out)
	if len(out) > windowDays {
		out = out[len(out)-windowDays:]
	}
	return out
}

func emptyAppearanceStats(meta AppearanceMeta) AppearanceStats {
	return AppearanceStats{
		Strategies30d:       []string{},
		WindowStart:         meta.WindowStart,
		WindowEnd:           meta.WindowEnd,
		WindowDays:          meta.WindowDays,
		ObservedDays30d:     meta.ObservedDays30d,
		ObservedSessions30d: meta.ObservedSessions30d,
		CalendarSource:      meta.CalendarSource,
	}
}

func appearanceStatsToMap(s AppearanceStats) map[string]any {
	strats := s.Strategies30d
	if strats == nil {
		strats = []string{}
	}
	return map[string]any{
		"days_30d":                s.Days30d,
		"observed_days_30d":       s.ObservedDays30d,
		"sessions_30d":            s.Sessions30d,
		"observed_sessions_30d":   s.ObservedSessions30d,
		"strategy_hits_30d":       s.StrategyHits30d,
		"distinct_strategies_30d": s.DistinctStrategies30d,
		"strategies_30d":          strats,
		"streak_days":             s.StreakDays,
		"first_seen":              s.FirstSeen,
		"last_seen":               s.LastSeen,
		"is_first_appearance":     s.IsFirstAppearance,
		"window_start":            s.WindowStart,
		"window_end":              s.WindowEnd,
		"window_days":             s.WindowDays,
		"calendar_source":         s.CalendarSource,
	}
}

func nullCleanFloat64Ptr(n sql.NullFloat64) *float64 {
	if !n.Valid || math.IsNaN(n.Float64) || math.IsInf(n.Float64, 0) {
		return nil
	}
	v := n.Float64
	return &v
}

func sessionKey(batchID *int64, runID int64) string {
	if batchID != nil {
		return fmt.Sprintf("b:%d", *batchID)
	}
	return fmt.Sprintf("r:%d", runID)
}

func (d *DB) resolveTradingWindow(
	ctx context.Context,
	market string,
	asOfDate string,
	windowDays int,
	provider TradingDaysProvider,
) ([]string, string, error) {
	if provider != nil {
		raw, err := provider(ctx, market, windowDays)
		if err == nil {
			if days := normalizeTradingDays(raw, asOfDate, windowDays); len(days) > 0 {
				return days, CalendarSourceIndex, nil
			}
		}
	}

	observed, err := d.GetObservedTradingDates(ctx, market, 0)
	if err != nil {
		return nil, "", fmt.Errorf("fallback observed trading dates: %w", err)
	}
	if days := normalizeTradingDays(observed, asOfDate, windowDays); len(days) > 0 {
		return days, CalendarSourceObservedFallback, nil
	}

	anchor := asOfDate
	if anchor == "" {
		anchor = todayInMarketTZ(market)
	}
	return []string{anchor}, CalendarSourceObservedFallback, nil
}

func (d *DB) computeAppearanceSnapshot(
	ctx context.Context,
	market string,
	symbols []string,
	asOf string,
	streakAnchorDate string,
	windowDays int,
	provider TradingDaysProvider,
	includeHistoryFor string,
) (appearanceSnapshot, error) {
	normMarket, err := validateMarket(market)
	if err != nil {
		return appearanceSnapshot{}, err
	}
	effWindow := clampWindowDays(windowDays)
	asOfDate, _ := parseISODate(asOf)

	tradingDays, calSource, err := d.resolveTradingWindow(ctx, normMarket, asOfDate, effWindow, provider)
	if err != nil {
		return appearanceSnapshot{}, err
	}

	windowStart := tradingDays[0]
	windowEnd := tradingDays[len(tradingDays)-1]
	tradingDaySet := make(map[string]struct{}, len(tradingDays))
	for _, dt := range tradingDays {
		tradingDaySet[dt] = struct{}{}
	}
	fetchSince := shiftISODate(windowStart, -1)
	queryUpperCond := ""
	args := []any{normMarket, fetchSince}
	if asOfDate != "" {
		maxEnd := windowEnd
		if asOfDate > maxEnd {
			maxEnd = asOfDate
		}
		queryUpperCond = " AND r.created_at < ?"
		args = append(args, shiftISODate(maxEnd, 2))
	}

	var targetSet map[string]struct{}
	if symbols != nil {
		targetSet = make(map[string]struct{}, len(symbols))
		for _, sym := range symbols {
			if ns := normalizeHistorySymbol(sym, normMarket); ns != "" {
				targetSet[ns] = struct{}{}
			}
		}
	}
	historySym := normalizeHistorySymbol(includeHistoryFor, normMarket)
	if historySym != "" && targetSet != nil {
		targetSet[historySym] = struct{}{}
	}

	runRows, err := d.Read.QueryContext(
		ctx,
		`SELECT r.id, r.batch_id, r.strategy, r.created_at,
		        COALESCE(MAX(rr.trade_date), '') AS max_trade_date
		 FROM runs r
		 LEFT JOIN run_results rr ON rr.run_id = r.id
		 WHERE r.market = ?
		   AND r.status = 'completed'
		   AND r.created_at >= ?`+queryUpperCond+`
		 GROUP BY r.id
		 ORDER BY r.id ASC`,
		args...,
	)
	if err != nil {
		return appearanceSnapshot{}, fmt.Errorf("query completed runs for appearances: %w", err)
	}
	defer func() { _ = runRows.Close() }()

	type runInfo struct {
		batchID     *int64
		strategy    string
		createdAt   string
		createdDate string
	}
	runMeta := make(map[int64]runInfo)
	runTradeDate := make(map[int64]string)
	batchTradeDate := make(map[int64]string)
	for runRows.Next() {
		var (
			rid          int64
			bid          sql.NullInt64
			strat        string
			createdAt    string
			maxTradeDate string
		)
		if err := runRows.Scan(&rid, &bid, &strat, &createdAt, &maxTradeDate); err != nil {
			return appearanceSnapshot{}, err
		}
		createdDate, _ := parseISODate(createdAt)
		bidPtr := nullInt64Ptr(bid)
		runMeta[rid] = runInfo{
			batchID:     bidPtr,
			strategy:    strat,
			createdAt:   createdAt,
			createdDate: createdDate,
		}
		if td, ok := parseISODate(maxTradeDate); ok {
			if td > runTradeDate[rid] {
				runTradeDate[rid] = td
			}
			if bidPtr != nil && td > batchTradeDate[*bidPtr] {
				batchTradeDate[*bidPtr] = td
			}
		}
	}
	if err := runRows.Err(); err != nil {
		return appearanceSnapshot{}, err
	}

	meta := AppearanceMeta{
		Market:         normMarket,
		WindowDays:     effWindow,
		WindowStart:    windowStart,
		WindowEnd:      windowEnd,
		CalendarSource: calSource,
	}

	if len(runMeta) == 0 {
		bySymbol := make(map[string]AppearanceStats)
		if targetSet != nil {
			empty := emptyAppearanceStats(meta)
			for sym := range targetSet {
				bySymbol[sym] = empty
			}
		}
		return appearanceSnapshot{
			meta:         meta,
			bySymbol:     bySymbol,
			dailyHistory: []AppearanceDayEntry{},
		}, nil
	}

	// Derive effective_date per run: run max trade_date -> batch max trade_date -> created_at[:10].
	runEffectiveDate := make(map[int64]string, len(runMeta))
	observedDateSet := make(map[string]struct{})
	observedSessionSet := make(map[string]struct{})
	for rid, info := range runMeta {
		eff := runTradeDate[rid]
		if eff == "" && info.batchID != nil {
			eff = batchTradeDate[*info.batchID]
		}
		if eff == "" {
			eff = info.createdDate
		}
		runEffectiveDate[rid] = eff
		if _, inWindow := tradingDaySet[eff]; inWindow {
			observedDateSet[eff] = struct{}{}
			observedSessionSet[sessionKey(info.batchID, rid)] = struct{}{}
		}
	}

	observedDates := make([]string, 0, len(observedDateSet))
	for dt := range observedDateSet {
		observedDates = append(observedDates, dt)
	}
	sort.Strings(observedDates)

	meta.ObservedDays30d = len(observedDates)
	meta.ObservedSessions30d = len(observedSessionSet)

	if targetSet != nil && len(targetSet) == 0 {
		return appearanceSnapshot{
			meta:         meta,
			bySymbol:     make(map[string]AppearanceStats),
			dailyHistory: []AppearanceDayEntry{},
		}, nil
	}

	resArgs := make([]any, 0, len(args)+16)
	resArgs = append(resArgs, args...)
	symbolFilterSQL := ""
	if targetSet != nil && len(targetSet) > 0 && len(targetSet) <= 80 {
		variants := expandSymbolVariants(targetSet, normMarket)
		if len(variants) > 0 {
			placeholders := strings.Repeat("?,", len(variants))
			placeholders = placeholders[:len(placeholders)-1]
			symbolFilterSQL = " AND rr.symbol IN (" + placeholders + ")"
			for _, v := range variants {
				resArgs = append(resArgs, v)
			}
		}
	}

	resRows, err := d.Read.QueryContext(
		ctx,
		`SELECT rr.run_id, rr.symbol, rr.pattern_tag, rr.close, rr.change_pct, rr.rs_score,
		        rr.trade_date
		 FROM run_results rr
		 JOIN runs r ON r.id = rr.run_id
		 WHERE r.market = ?
		   AND r.status = 'completed'
		   AND r.created_at >= ?`+queryUpperCond+symbolFilterSQL+`
		 ORDER BY rr.run_id ASC, rr.rank ASC`,
		resArgs...,
	)
	if err != nil {
		return appearanceSnapshot{}, fmt.Errorf("query run_results for appearances: %w", err)
	}
	defer func() { _ = resRows.Close() }()

	type rawResultRow struct {
		runID      int64
		symbol     string
		patternTag string
		close      *float64
		changePct  *float64
		rsScore    *float64
		tradeDate  string
	}
	results := make([]rawResultRow, 0)

	for resRows.Next() {
		var (
			rr         rawResultRow
			sym        sql.NullString
			patternTag sql.NullString
			closeVal   sql.NullFloat64
			chgVal     sql.NullFloat64
			rsVal      sql.NullFloat64
			tradeDate  sql.NullString
		)
		if err := resRows.Scan(&rr.runID, &sym, &patternTag, &closeVal, &chgVal, &rsVal, &tradeDate); err != nil {
			return appearanceSnapshot{}, err
		}
		if _, ok := runMeta[rr.runID]; !ok {
			continue
		}
		rr.symbol = sym.String
		rr.patternTag = patternTag.String
		rr.close = nullCleanFloat64Ptr(closeVal)
		rr.changePct = nullCleanFloat64Ptr(chgVal)
		rr.rsScore = nullCleanFloat64Ptr(rsVal)
		if td, ok := parseISODate(tradeDate.String); ok {
			rr.tradeDate = td
		}
		results = append(results, rr)
	}
	if err := resRows.Err(); err != nil {
		return appearanceSnapshot{}, err
	}

	streakEndIdx := len(observedDates) - 1
	if anchor, ok := parseISODate(streakAnchorDate); ok && len(observedDates) > 0 {
		streakEndIdx = -1
		for i, dt := range observedDates {
			if dt <= anchor {
				streakEndIdx = i
			} else {
				break
			}
		}
	}

	type strategyDayKey struct {
		date     string
		strategy string
	}
	type symbolBucket struct {
		days         map[string]struct{}
		sessions     map[string]struct{}
		strategyDays map[strategyDayKey]struct{}
		strategies   map[string]struct{}
	}
	agg := make(map[string]*symbolBucket)
	historyEntries := make(map[strategyDayKey]AppearanceRunEntry)

	for _, rr := range results {
		info := runMeta[rr.runID]
		normSym := normalizeHistorySymbol(rr.symbol, normMarket)
		if normSym == "" {
			continue
		}
		if targetSet != nil {
			if _, wanted := targetSet[normSym]; !wanted {
				continue
			}
		}
		eff := rr.tradeDate
		if eff == "" {
			eff = runEffectiveDate[rr.runID]
		}
		if _, inWindow := tradingDaySet[eff]; !inWindow {
			continue
		}

		bucket := agg[normSym]
		if bucket == nil {
			bucket = &symbolBucket{
				days:         make(map[string]struct{}),
				sessions:     make(map[string]struct{}),
				strategyDays: make(map[strategyDayKey]struct{}),
				strategies:   make(map[string]struct{}),
			}
			agg[normSym] = bucket
		}
		pairKey := strategyDayKey{date: eff, strategy: info.strategy}
		bucket.days[eff] = struct{}{}
		bucket.sessions[sessionKey(info.batchID, rr.runID)] = struct{}{}
		bucket.strategyDays[pairKey] = struct{}{}
		bucket.strategies[info.strategy] = struct{}{}

		if historySym != "" && normSym == historySym {
			prev, exists := historyEntries[pairKey]
			if !exists || info.createdAt > prev.CreatedAt || (info.createdAt == prev.CreatedAt && rr.runID >= prev.RunID) {
				historyEntries[pairKey] = AppearanceRunEntry{
					Date:       eff,
					RunID:      rr.runID,
					BatchID:    info.batchID,
					Strategy:   info.strategy,
					PatternTag: strings.TrimSpace(rr.patternTag),
					Close:      rr.close,
					ChangePct:  rr.changePct,
					RSScore:    rr.rsScore,
					CreatedAt:  info.createdAt,
				}
			}
		}
	}

	bySymbol := make(map[string]AppearanceStats, len(agg))
	for normSym, bucket := range agg {
		sortedDays := make([]string, 0, len(bucket.days))
		for dt := range bucket.days {
			sortedDays = append(sortedDays, dt)
		}
		sort.Strings(sortedDays)

		sortedStrats := make([]string, 0, len(bucket.strategies))
		for st := range bucket.strategies {
			sortedStrats = append(sortedStrats, st)
		}
		sort.Strings(sortedStrats)

		streak := 0
		for i := streakEndIdx; i >= 0; i-- {
			if _, hit := bucket.days[observedDates[i]]; hit {
				streak++
			} else {
				break
			}
		}

		daysCount := len(sortedDays)
		var firstSeen, lastSeen *string
		if daysCount > 0 {
			fs := sortedDays[0]
			ls := sortedDays[daysCount-1]
			firstSeen = &fs
			lastSeen = &ls
		}

		bySymbol[normSym] = AppearanceStats{
			Days30d:               daysCount,
			ObservedDays30d:       meta.ObservedDays30d,
			Sessions30d:           len(bucket.sessions),
			ObservedSessions30d:   meta.ObservedSessions30d,
			StrategyHits30d:       len(bucket.strategyDays),
			DistinctStrategies30d: len(sortedStrats),
			Strategies30d:         sortedStrats,
			StreakDays:            streak,
			FirstSeen:             firstSeen,
			LastSeen:              lastSeen,
			IsFirstAppearance:     daysCount == 1,
			WindowStart:           meta.WindowStart,
			WindowEnd:             meta.WindowEnd,
			WindowDays:            meta.WindowDays,
			CalendarSource:        meta.CalendarSource,
		}
	}

	empty := emptyAppearanceStats(meta)
	if targetSet != nil {
		for sym := range targetSet {
			if _, exists := bySymbol[sym]; !exists {
				bySymbol[sym] = empty
			}
		}
	} else if historySym != "" {
		if _, exists := bySymbol[historySym]; !exists {
			bySymbol[historySym] = empty
		}
	}

	dailyHistory := []AppearanceDayEntry{}
	if historySym != "" && len(historyEntries) > 0 {
		grouped := make(map[string][]AppearanceRunEntry)
		for _, entry := range historyEntries {
			grouped[entry.Date] = append(grouped[entry.Date], entry)
		}
		dates := make([]string, 0, len(grouped))
		for dt := range grouped {
			dates = append(dates, dt)
		}
		sort.Sort(sort.Reverse(sort.StringSlice(dates)))

		dailyHistory = make([]AppearanceDayEntry, 0, len(dates))
		for _, dt := range dates {
			items := grouped[dt]
			sort.Slice(items, func(i, j int) bool {
				if items[i].CreatedAt != items[j].CreatedAt {
					return items[i].CreatedAt > items[j].CreatedAt
				}
				return items[i].RunID > items[j].RunID
			})
			strats := make([]string, 0, len(items))
			tags := []string{}
			tagSeen := make(map[string]struct{})
			for _, it := range items {
				strats = append(strats, it.Strategy)
				if it.PatternTag != "" {
					if _, exists := tagSeen[it.PatternTag]; !exists {
						tagSeen[it.PatternTag] = struct{}{}
						tags = append(tags, it.PatternTag)
					}
				}
			}
			dailyHistory = append(dailyHistory, AppearanceDayEntry{
				Date:        dt,
				Strategies:  strats,
				PatternTags: tags,
				Runs:        items,
			})
		}
	}

	return appearanceSnapshot{
		meta:         meta,
		bySymbol:     bySymbol,
		dailyHistory: dailyHistory,
	}, nil
}

// GetAppearanceStatsMap returns rolling trading-day appearance statistics keyed by normalized
// symbol (e.g. "002415" for ashare, "NVDA" for us). If symbols is non-nil, every valid requested
// symbol is present in the returned map (with zeroed stats if unseen in the window).
func (d *DB) GetAppearanceStatsMap(
	ctx context.Context,
	market string,
	symbols []string,
	asOf string,
	windowDays int,
	provider TradingDaysProvider,
) (map[string]AppearanceStats, AppearanceMeta, error) {
	snap, err := d.computeAppearanceSnapshot(ctx, market, symbols, asOf, "", windowDays, provider, "")
	if err != nil {
		return nil, AppearanceMeta{}, err
	}
	return snap.bySymbol, snap.meta, nil
}

// GetStockAppearanceHistory returns rolling trading-day appearance metrics and the deduplicated
// daily breakdown for a single stock.
func (d *DB) GetStockAppearanceHistory(
	ctx context.Context,
	market string,
	symbol string,
	asOf string,
	windowDays int,
	provider TradingDaysProvider,
) (*StockAppearanceHistory, error) {
	normMarket, err := validateMarket(market)
	if err != nil {
		return nil, err
	}
	normSym := normalizeHistorySymbol(symbol, normMarket)
	if normSym == "" {
		return nil, errors.New("symbol cannot be empty")
	}
	snap, err := d.computeAppearanceSnapshot(ctx, normMarket, []string{normSym}, asOf, "", windowDays, provider, normSym)
	if err != nil {
		return nil, err
	}
	summary, ok := snap.bySymbol[normSym]
	if !ok {
		summary = emptyAppearanceStats(snap.meta)
	}
	return &StockAppearanceHistory{
		Market:       normMarket,
		Symbol:       normSym,
		Summary:      summary,
		DailyHistory: snap.dailyHistory,
	}, nil
}

func collectSymbolsAndAnchor(rows []map[string]any, symbols []string, anchor string) ([]string, string) {
	for _, row := range rows {
		if sym := extractSymbol(row); sym != "" {
			symbols = append(symbols, sym)
		}
		if td, ok := parseISODate(toString(row["trade_date"])); ok && td > anchor {
			anchor = td
		}
	}
	return symbols, anchor
}

func attachAppearanceMaps(rows []map[string]any, market string, snap appearanceSnapshot) {
	empty := emptyAppearanceStats(snap.meta)
	for _, row := range rows {
		normSym := normalizeHistorySymbol(extractSymbol(row), market)
		stats, ok := snap.bySymbol[normSym]
		if !ok {
			stats = empty
		}
		row["appearance_30d"] = appearanceStatsToMap(stats)
	}
}

// EnrichRunDetailAppearances computes 30-trading-day appearance stats and attaches
// row["appearance_30d"] (as map[string]any so CSV export flattens appear_*_30d) to every result row.
func (d *DB) EnrichRunDetailAppearances(
	ctx context.Context,
	detail *RunDetail,
	provider TradingDaysProvider,
) (*AppearanceMeta, error) {
	if detail == nil {
		return nil, nil
	}
	symbols, anchor := collectSymbolsAndAnchor(detail.Results, nil, "")
	snap, err := d.computeAppearanceSnapshot(
		ctx,
		detail.Market,
		symbols,
		detail.CreatedAt,
		anchor,
		defaultAppearanceWindowDays,
		provider,
		"",
	)
	if err != nil {
		return nil, err
	}
	attachAppearanceMaps(detail.Results, snap.meta.Market, snap)
	meta := snap.meta
	return &meta, nil
}

// EnrichBatchDetailAppearances computes 30-trading-day appearance stats and attaches
// row["appearance_30d"] (as map[string]any so CSV export flattens appear_*_30d) to every row in
// run_details[i].Results and resonance_results.
func (d *DB) EnrichBatchDetailAppearances(
	ctx context.Context,
	detail *BatchDetail,
	provider TradingDaysProvider,
) (*AppearanceMeta, error) {
	if detail == nil {
		return nil, nil
	}
	var symbols []string
	var anchor string
	for i := range detail.RunDetails {
		symbols, anchor = collectSymbolsAndAnchor(detail.RunDetails[i].Results, symbols, anchor)
	}
	symbols, anchor = collectSymbolsAndAnchor(detail.ResonanceResults, symbols, anchor)

	snap, err := d.computeAppearanceSnapshot(
		ctx,
		detail.Market,
		symbols,
		detail.CreatedAt,
		anchor,
		defaultAppearanceWindowDays,
		provider,
		"",
	)
	if err != nil {
		return nil, err
	}
	for i := range detail.RunDetails {
		attachAppearanceMaps(detail.RunDetails[i].Results, snap.meta.Market, snap)
	}
	attachAppearanceMaps(detail.ResonanceResults, snap.meta.Market, snap)
	meta := snap.meta
	return &meta, nil
}
