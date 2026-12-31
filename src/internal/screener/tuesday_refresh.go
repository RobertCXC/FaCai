package screener

import (
	"context"
	"fmt"
	"time"
)

// TuesdayRunState holds the persisted Tuesday run state needed by the refresh state machine.
type TuesdayRunState struct {
	ID                 int64
	TueDate            string
	WedDate            string
	CandidatePool      []map[string]any
	MatchedPool        []map[string]any
	Window3Pool        []map[string]any
	Window2Frozen      bool
	Window3Frozen      bool
	LastAsOfTime       string
	LastRefreshedAt    string
	WedLastAsOfTime    string
	WedLastRefreshedAt string
}

// TuesdayRefreshStore abstracts persistence for RefreshTuesdayRun.
type TuesdayRefreshStore interface {
	GetTuesdayRun(ctx context.Context, runID int64) (*TuesdayRunState, error)
	UpdateTuesdayWindow2(ctx context.Context, runID int64, matchedPool []map[string]any, freezeW2 bool, asOfTime, refreshedAt string) ([]map[string]any, bool, error)
	SyncTuesdayWindow2QFQHigh(ctx context.Context, runID int64, qfqHighMap map[string]float64, syncedDate string) ([]map[string]any, error)
	ApplyTuesdayWindow3Transfer(ctx context.Context, runID int64, remainingPatches map[string]map[string]any, triggeredItems []map[string]any, existingW3Patches map[string]map[string]any, freezeW3 bool, asOfTime, refreshedAt string) (remW2, nextW3 []map[string]any, w3Frozen bool, err error)
}

// TuesdayRefreshOutcome is the strongly typed response payload for POST /api/tuesday/{run_id}/refresh.
type TuesdayRefreshOutcome struct {
	RunID          int64            `json:"run_id"`
	TueDate        string           `json:"tue_date"`
	WedDate        string           `json:"wed_date"`
	MarketState    string           `json:"market_state"`
	QuoteSource    string           `json:"quote_source"`
	AsOfTime       string           `json:"as_of_time"`
	WedAsOfTime    string           `json:"wed_as_of_time"`
	MinuteSlot     int              `json:"minute_slot"`
	RefreshedAt    string           `json:"refreshed_at"`
	WedRefreshedAt string           `json:"wed_refreshed_at"`
	CandidateCount int              `json:"candidate_count"`
	QuotedCount    int              `json:"quoted_count"`
	MatchedCount   int              `json:"matched_count"`
	Window3Count   int              `json:"window3_count"`
	Window2Frozen  bool             `json:"window2_frozen"`
	Window3Frozen  bool             `json:"window3_frozen"`
	MatchedPool    []map[string]any `json:"matched_pool"`
	Window3Pool    []map[string]any `json:"window3_pool"`
	Message        string           `json:"message"`
}

func buildTuesdayOutcome(
	state *TuesdayRunState,
	marketState, quoteSource, asOfTime, wedAsOfTime string,
	minuteSlot int,
	refreshedAt, wedRefreshedAt string,
	quotedCount int,
	w2Frozen, w3Frozen bool,
	matchedPool, window3Pool []map[string]any,
	msg string,
) *TuesdayRefreshOutcome {
	if matchedPool == nil {
		matchedPool = []map[string]any{}
	}
	if window3Pool == nil {
		window3Pool = []map[string]any{}
	}
	SortTuesdayWindow3Pool(window3Pool)
	return &TuesdayRefreshOutcome{
		RunID:          state.ID,
		TueDate:        state.TueDate,
		WedDate:        state.WedDate,
		MarketState:    marketState,
		QuoteSource:    quoteSource,
		AsOfTime:       asOfTime,
		WedAsOfTime:    wedAsOfTime,
		MinuteSlot:     minuteSlot,
		RefreshedAt:    refreshedAt,
		WedRefreshedAt: wedRefreshedAt,
		CandidateCount: len(state.CandidatePool),
		QuotedCount:    quotedCount,
		MatchedCount:   len(matchedPool),
		Window3Count:   len(window3Pool),
		Window2Frozen:  w2Frozen,
		Window3Frozen:  w3Frozen,
		MatchedPool:    matchedPool,
		Window3Pool:    window3Pool,
		Message:        msg,
	}
}

func tuesdayNeedQFQSyncCodes(matchedPool []map[string]any, todayStr string) []string {
	need := make([]string, 0, len(matchedPool))
	for _, row := range matchedPool {
		code, _ := row["code"].(string)
		if code == "" {
			continue
		}
		qfqSyncedDate, _ := row["tue_high_qfq_date"].(string)
		hasHigh := false
		switch hv := row["tue_high"].(type) {
		case float64:
			hasHigh = hv > 0
		case int:
			hasHigh = hv > 0
		}
		if !hasHigh || qfqSyncedDate != todayStr {
			need = append(need, code)
		}
	}
	return need
}

func tuesdayExtractQFQHighs(quotes map[string]TuesdayLiveQuote) map[string]float64 {
	out := make(map[string]float64, len(quotes))
	for c, q := range quotes {
		if q.High > 0 {
			out[c] = q.High
		}
	}
	return out
}

// RefreshTuesdayRun executes the multi-phase Tuesday/Wednesday state machine for a frozen run.
// lockFn serializes DB read/write steps per run without holding locks during external HTTP calls.
func RefreshTuesdayRun(
	ctx context.Context,
	runID int64,
	now time.Time,
	lockFn func(func() error) error,
	store TuesdayRefreshStore,
	quoteSrc WeeklyRefreshQuotes,
) (*TuesdayRefreshOutcome, error) {
	if lockFn == nil {
		lockFn = func(fn func() error) error { return fn() }
	}
	sh := shanghaiLocFixed()
	shNow := now.In(sh)
	todayStr := shNow.Format("2006-01-02")
	hm := shNow.Hour()*60 + shNow.Minute()

	loadState := func() (*TuesdayRunState, error) {
		s, err := store.GetTuesdayRun(ctx, runID)
		if err != nil {
			return nil, err
		}
		if s == nil {
			return nil, ErrWeeklyRunNotFound
		}
		return s, nil
	}

	var state *TuesdayRunState
	if err := lockFn(func() error {
		var err error
		state, err = loadState()
		return err
	}); err != nil {
		return nil, err
	}

	// Phase 1: Before Tuesday open
	if state.TueDate != "" && todayStr < state.TueDate {
		return buildTuesdayOutcome(
			state, "pre_market", "", "", "", 0,
			shNow.Format("15:04:05"), "", 0, false, false,
			[]map[string]any{}, []map[string]any{},
			fmt.Sprintf("周二（%s）尚未开盘，窗口一候选池已冻结待命", state.TueDate),
		), nil
	}
	if todayStr == state.TueDate && hm < 9*60+25 {
		return buildTuesdayOutcome(
			state, "pre_market", "", "", "", 0,
			shNow.Format("15:04:05"), "", 0, false, false,
			[]map[string]any{}, []map[string]any{},
			"今日周二 09:25 集合竞价完成后开始对比周二当日成交额与周一总成交额",
		), nil
	}

	// Phase 2: On Tuesday (09:25 .. post-close)
	if todayStr == state.TueDate {
		tueFrozenOutcome := func(st *TuesdayRunState) *TuesdayRefreshOutcome {
			asOf := st.LastAsOfTime
			if asOf == "" {
				asOf = "15:00"
			}
			return buildTuesdayOutcome(
				st, "closed", "周二收盘冻结", asOf, st.WedLastAsOfTime,
				TuesdayMinuteSlots-1, st.LastRefreshedAt, st.WedLastRefreshedAt,
				len(st.CandidatePool), true, st.Window3Frozen,
				st.MatchedPool, st.Window3Pool,
				fmt.Sprintf("周二（%s）收盘窗口 2 名单已冻结（共 %d 只），待周三盘中实时筛入窗口 3", st.TueDate, len(st.MatchedPool)),
			)
		}
		if state.Window2Frozen {
			return tueFrozenOutcome(state), nil
		}

		codes := ExtractRowCodes(state.CandidatePool)
		quoteMap := make(map[string]TuesdayLiveQuote, len(codes))
		quoteSource := "后端实时"
		if len(codes) > 0 && quoteSrc != nil {
			var qErr error
			quoteMap, quoteSource, qErr = quoteSrc.FetchLiveQuotes(ctx, codes, false)
			if qErr != nil {
				return nil, qErr
			}
			if quoteSource == "" {
				quoteSource = "后端实时"
			}
		}

		var out *TuesdayRefreshOutcome
		if err := lockFn(func() error {
			fresh, err := loadState()
			if err != nil {
				return err
			}
			if fresh.Window2Frozen {
				out = tueFrozenOutcome(fresh)
				return nil
			}
			liveRes := EvaluateTuesdayLive(fresh.CandidatePool, fresh.TueDate, quoteMap, shNow)
			freezeW2 := liveRes.MarketState == "closed"
			finalMatched, w2Frozen, uErr := store.UpdateTuesdayWindow2(
				ctx, fresh.ID, liveRes.MatchedPool, freezeW2, liveRes.AsOfTime, liveRes.RefreshedAt,
			)
			if uErr != nil {
				return uErr
			}
			msg := ""
			if w2Frozen {
				msg = fmt.Sprintf("周二（%s）已收盘，窗口 2 股票池已冻结（共 %d 只），周三将仅按「周三日内最高价 > 周二全天最高价」转移至窗口 3", fresh.TueDate, len(finalMatched))
			}
			out = buildTuesdayOutcome(
				fresh, liveRes.MarketState, quoteSource, liveRes.AsOfTime, fresh.WedLastAsOfTime,
				liveRes.MinuteSlot, liveRes.RefreshedAt, fresh.WedLastRefreshedAt,
				liveRes.QuotedCount, w2Frozen, fresh.Window3Frozen,
				finalMatched, fresh.Window3Pool, msg,
			)
			return nil
		}); err != nil {
			return nil, err
		}
		return out, nil
	}

	// Phase 3: After Tuesday (todayStr > state.TueDate) -> ensure Window 2 is frozen first.
	var histTueQuotes map[string]TuesdayLiveQuote
	if !state.Window2Frozen {
		if len(state.MatchedPool) == 0 && state.LastAsOfTime == "" && len(state.CandidatePool) > 0 && quoteSrc != nil {
			candCodes := ExtractRowCodes(state.CandidatePool)
			histTueQuotes = FetchHistoricalDateQuotes(ctx, candCodes, state.TueDate, quoteSrc.FetchDailyBars)
		}
		if err := lockFn(func() error {
			fresh, err := loadState()
			if err != nil {
				return err
			}
			if !fresh.Window2Frozen {
				if len(fresh.MatchedPool) == 0 && fresh.LastAsOfTime == "" && len(fresh.CandidatePool) > 0 && len(histTueQuotes) > 0 {
					tueEvalTime := shNow
					if parsed, pErr := time.ParseInLocation("2006-01-02 15:04:05", fresh.TueDate+" 15:00:00", sh); pErr == nil {
						tueEvalTime = parsed
					}
					tueRes := EvaluateTuesdayLive(fresh.CandidatePool, fresh.TueDate, histTueQuotes, tueEvalTime)
					frozenW2, _, fErr := store.UpdateTuesdayWindow2(
						ctx, fresh.ID, tueRes.MatchedPool, true, "15:00", shNow.Format("15:04:05"),
					)
					if fErr != nil {
						return fErr
					}
					fresh.MatchedPool = frozenW2
					fresh.LastAsOfTime = "15:00"
					fresh.Window2Frozen = true
				}
				if !fresh.Window2Frozen {
					asOf := fresh.LastAsOfTime
					if asOf == "" && len(fresh.MatchedPool) > 0 {
						asOf = "15:00"
					}
					refAt := fresh.LastRefreshedAt
					if refAt == "" {
						refAt = shNow.Format("15:04:05")
					}
					frozenW2, _, fErr := store.UpdateTuesdayWindow2(
						ctx, fresh.ID, fresh.MatchedPool, true, asOf, refAt,
					)
					if fErr != nil {
						return fErr
					}
					fresh.MatchedPool = frozenW2
					fresh.LastAsOfTime = asOf
					fresh.Window2Frozen = true
				}
			}
			state = fresh
			return nil
		}); err != nil {
			return nil, err
		}
	}

	archivedOutcome := func(st *TuesdayRunState) *TuesdayRefreshOutcome {
		tueAsOf := st.LastAsOfTime
		if tueAsOf == "" && (len(st.MatchedPool) > 0 || len(st.Window3Pool) > 0) {
			tueAsOf = "15:00"
		}
		resState := "historical_closed"
		msg := fmt.Sprintf("周三（%s）已收盘归档，停止向窗口 3 转移；窗口 2 保留未触发标的 %d 只，窗口 3 共 %d 只",
			st.WedDate, len(st.MatchedPool), len(st.Window3Pool))
		if st.WedDate == "" {
			msg = fmt.Sprintf("对应周三休市，展示周二（%s）收盘冻结结果", st.TueDate)
		} else if todayStr == st.WedDate {
			resState = "wed_closed"
		}
		wedAsOf := st.WedLastAsOfTime
		if wedAsOf == "" && st.WedDate != "" {
			wedAsOf = "15:00"
		}
		return buildTuesdayOutcome(
			st, resState, "历史收盘归档", tueAsOf, wedAsOf,
			TuesdayMinuteSlots-1, st.LastRefreshedAt, st.WedLastRefreshedAt,
			len(st.MatchedPool)+len(st.Window3Pool), true, true,
			st.MatchedPool, st.Window3Pool, msg,
		)
	}

	if state.WedDate == "" || state.Window3Frozen {
		return archivedOutcome(state), nil
	}

	// Wednesday pre-market (< 09:25): return before any QFQ kline sync or live quote fetch.
	if todayStr == state.WedDate && hm < 9*60+25 {
		tueAsOf := state.LastAsOfTime
		if tueAsOf == "" && (len(state.MatchedPool) > 0 || len(state.Window3Pool) > 0) {
			tueAsOf = "15:00"
		}
		return buildTuesdayOutcome(
			state, "wed_pre_market", "", tueAsOf, "", 0,
			state.LastRefreshedAt, shNow.Format("15:04:05"), 0, true, false,
			state.MatchedPool, state.Window3Pool,
			fmt.Sprintf("窗口 2 已在周二收盘冻结（共 %d 只）；今日周三（%s）09:25 后实时检测「周三日内最高价 > 周二全天最高价」并移入窗口 3",
				len(state.MatchedPool), state.WedDate),
		), nil
	}

	// Fetch QFQ Tuesday high (outside lock) and Wednesday quotes (historical or live, outside lock).
	var qfqHighMap map[string]float64
	if needSyncCodes := tuesdayNeedQFQSyncCodes(state.MatchedPool, todayStr); len(needSyncCodes) > 0 && quoteSrc != nil {
		var missing []string
		qfqHighMap = make(map[string]float64, len(needSyncCodes))
		for _, c := range needSyncCodes {
			if q, ok := histTueQuotes[c]; ok && q.High > 0 {
				qfqHighMap[c] = q.High
			} else {
				missing = append(missing, c)
			}
		}
		if len(missing) > 0 {
			fetched := FetchHistoricalDateQuotes(ctx, missing, state.TueDate, quoteSrc.FetchDailyBars)
			for c, h := range tuesdayExtractQFQHighs(fetched) {
				qfqHighMap[c] = h
			}
		}
	}

	isHistoricalWed := todayStr > state.WedDate
	queryCodes := ExtractRowCodes(state.MatchedPool, state.Window3Pool)
	var (
		wedQuotes   map[string]TuesdayLiveQuote
		quoteSource string
	)
	if isHistoricalWed {
		if len(queryCodes) > 0 && quoteSrc != nil {
			wedQuotes = FetchHistoricalDateQuotes(ctx, queryCodes, state.WedDate, quoteSrc.FetchDailyBars)
		}
	} else {
		quoteSource = "后端实时"
		if len(queryCodes) > 0 && quoteSrc != nil {
			var qErr error
			wedQuotes, quoteSource, qErr = quoteSrc.FetchLiveQuotes(ctx, queryCodes, false)
			if qErr != nil {
				return nil, qErr
			}
			if quoteSource == "" {
				quoteSource = "后端实时"
			}
		}
	}

	var out *TuesdayRefreshOutcome
	if err := lockFn(func() error {
		fresh, err := loadState()
		if err != nil {
			return err
		}
		if fresh.WedDate == "" || fresh.Window3Frozen {
			out = archivedOutcome(fresh)
			return nil
		}

		if len(qfqHighMap) > 0 {
			syncedW2, sErr := store.SyncTuesdayWindow2QFQHigh(ctx, fresh.ID, qfqHighMap, todayStr)
			if sErr == nil && syncedW2 != nil {
				fresh.MatchedPool = syncedW2
			}
		}

		tueAsOf := fresh.LastAsOfTime
		if tueAsOf == "" && (len(fresh.MatchedPool) > 0 || len(fresh.Window3Pool) > 0) {
			tueAsOf = "15:00"
		}

		if isHistoricalWed {
			var (
				triggered []map[string]any
				remPatch  map[string]map[string]any
				w3Patch   map[string]map[string]any
			)
			if len(wedQuotes) > 0 {
				wedEvalTime := shNow
				if parsed, pErr := time.ParseInLocation("2006-01-02 15:04:05", fresh.WedDate+" 15:00:00", sh); pErr == nil {
					wedEvalTime = parsed
				}
				w3Res := EvaluateTuesdayWindow3Live(fresh.MatchedPool, fresh.Window3Pool, fresh.WedDate, wedQuotes, wedEvalTime)
				triggered = w3Res.TriggeredItems
				remPatch = w3Res.RemainingLivePatches
				w3Patch = w3Res.ExistingW3Patches
			}
			remW2, nextW3, _, tErr := store.ApplyTuesdayWindow3Transfer(
				ctx, fresh.ID, remPatch, triggered, w3Patch, true, "15:00", shNow.Format("15:04:05"),
			)
			if tErr != nil {
				return tErr
			}
			out = buildTuesdayOutcome(
				fresh, "historical_closed", "历史收盘归档", tueAsOf, "15:00",
				TuesdayMinuteSlots-1, fresh.LastRefreshedAt, shNow.Format("15:04:05"),
				len(wedQuotes), true, true, remW2, nextW3,
				fmt.Sprintf("周三（%s）为历史交易日，已归档收盘转移结果（窗口 3 共 %d 只，窗口 2 剩余 %d 只）",
					fresh.WedDate, len(nextW3), len(remW2)),
			)
			return nil
		}

		w3Res := EvaluateTuesdayWindow3Live(fresh.MatchedPool, fresh.Window3Pool, fresh.WedDate, wedQuotes, shNow)
		freezeW3 := w3Res.MarketState == "wed_closed"
		remW2, nextW3, w3Frozen, tErr := store.ApplyTuesdayWindow3Transfer(
			ctx, fresh.ID, w3Res.RemainingLivePatches, w3Res.TriggeredItems, w3Res.ExistingW3Patches,
			freezeW3, w3Res.AsOfTime, w3Res.RefreshedAt,
		)
		if tErr != nil {
			return tErr
		}
		msg := ""
		if w3Frozen {
			msg = fmt.Sprintf("周三（%s）已收盘，停止向窗口 3 转移；窗口 3 共 %d 只，窗口 2 剩余未触发 %d 只",
				fresh.WedDate, len(nextW3), len(remW2))
		}
		out = buildTuesdayOutcome(
			fresh, w3Res.MarketState, quoteSource, tueAsOf, w3Res.AsOfTime,
			w3Res.MinuteSlot, fresh.LastRefreshedAt, w3Res.RefreshedAt,
			w3Res.QuotedCount, true, w3Frozen, remW2, nextW3, msg,
		)
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}
