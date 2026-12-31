package screener

import (
	"context"
	"fmt"
	"time"
)

// WednesdayRunState holds the persisted Wednesday run state needed by the refresh state machine.
type WednesdayRunState struct {
	ID                 int64
	TueDate            string
	WedDate            string
	CandidatePool      []map[string]any
	TuesdayPool        []map[string]any
	WednesdayPool      []map[string]any
	OverlapPool        []map[string]any
	Window2Frozen      bool
	Window3Frozen      bool
	TueLastAsOfTime    string
	TueLastRefreshedAt string
	WedLastAsOfTime    string
	WedLastRefreshedAt string
}

// WednesdayRefreshStore abstracts persistence for RefreshWednesdayRun.
type WednesdayRefreshStore interface {
	GetWednesdayRun(ctx context.Context, runID int64) (*WednesdayRunState, error)
	UpdateWednesdayWindow2(ctx context.Context, runID int64, candPatches map[string]map[string]any, tuesdayPool []map[string]any, freezeW2 bool, asOfTime, refreshedAt string) (finalCands, finalTue []map[string]any, w2Frozen bool, err error)
	UpdateWednesdayWindow3AndUnion(ctx context.Context, runID int64, wednesdayPool []map[string]any, buildUnion func([]map[string]any, []map[string]any) []map[string]any, freezeW3 bool, asOfTime, refreshedAt string) (finalTue, finalWed, finalUnion []map[string]any, w3Frozen bool, err error)
}

// WednesdayRefreshOutcome is the strongly typed response payload for POST /api/wednesday/{run_id}/refresh.
type WednesdayRefreshOutcome struct {
	RunID          int64            `json:"run_id"`
	TueDate        string           `json:"tue_date"`
	WedDate        string           `json:"wed_date"`
	MarketState    string           `json:"market_state"`
	QuoteSource    string           `json:"quote_source"`
	TueAsOfTime    string           `json:"tue_as_of_time"`
	WedAsOfTime    string           `json:"wed_as_of_time"`
	MinuteSlot     int              `json:"minute_slot"`
	TueRefreshedAt string           `json:"tue_refreshed_at"`
	WedRefreshedAt string           `json:"wed_refreshed_at"`
	CandidateCount int              `json:"candidate_count"`
	QuotedCount    int              `json:"quoted_count"`
	TuesdayCount   int              `json:"tuesday_count"`
	WednesdayCount int              `json:"wednesday_count"`
	OverlapCount   int              `json:"overlap_count"`
	Window2Frozen  bool             `json:"window2_frozen"`
	Window3Frozen  bool             `json:"window3_frozen"`
	CandidatePool  []map[string]any `json:"candidate_pool"`
	TuesdayPool    []map[string]any `json:"tuesday_pool"`
	WednesdayPool  []map[string]any `json:"wednesday_pool"`
	OverlapPool    []map[string]any `json:"overlap_pool"`
	Message        string           `json:"message"`
}

func buildWednesdayOutcome(
	state *WednesdayRunState,
	marketState, quoteSource, tueAsOf, wedAsOf string,
	minuteSlot int,
	tueRefreshedAt, wedRefreshedAt string,
	quotedCount int,
	w2Frozen, w3Frozen bool,
	candidates, tuesdayPool, wednesdayPool, overlapPool []map[string]any,
	msg string,
) *WednesdayRefreshOutcome {
	if candidates == nil {
		candidates = []map[string]any{}
	}
	if tuesdayPool == nil {
		tuesdayPool = []map[string]any{}
	}
	if wednesdayPool == nil {
		wednesdayPool = []map[string]any{}
	}
	if overlapPool == nil {
		overlapPool = []map[string]any{}
	}
	return &WednesdayRefreshOutcome{
		RunID:          state.ID,
		TueDate:        state.TueDate,
		WedDate:        state.WedDate,
		MarketState:    marketState,
		QuoteSource:    quoteSource,
		TueAsOfTime:    tueAsOf,
		WedAsOfTime:    wedAsOf,
		MinuteSlot:     minuteSlot,
		TueRefreshedAt: tueRefreshedAt,
		WedRefreshedAt: wedRefreshedAt,
		CandidateCount: len(candidates),
		QuotedCount:    quotedCount,
		TuesdayCount:   len(tuesdayPool),
		WednesdayCount: len(wednesdayPool),
		OverlapCount:   len(overlapPool),
		Window2Frozen:  w2Frozen,
		Window3Frozen:  w3Frozen,
		CandidatePool:  candidates,
		TuesdayPool:    tuesdayPool,
		WednesdayPool:  wednesdayPool,
		OverlapPool:    overlapPool,
		Message:        msg,
	}
}

// RefreshWednesdayRun executes the multi-phase Wednesday ("周三见") state machine.
// lockFn serializes DB read/write steps per run without holding locks during external HTTP calls.
func RefreshWednesdayRun(
	ctx context.Context,
	runID int64,
	now time.Time,
	lockFn func(func() error) error,
	store WednesdayRefreshStore,
	quoteSrc WeeklyRefreshQuotes,
) (*WednesdayRefreshOutcome, error) {
	if lockFn == nil {
		lockFn = func(fn func() error) error { return fn() }
	}
	sh := shanghaiLocFixed()
	shNow := now.In(sh)
	todayStr := shNow.Format("2006-01-02")
	hm := shNow.Hour()*60 + shNow.Minute()

	loadState := func() (*WednesdayRunState, error) {
		s, err := store.GetWednesdayRun(ctx, runID)
		if err != nil {
			return nil, err
		}
		if s == nil {
			return nil, ErrWeeklyRunNotFound
		}
		return s, nil
	}

	var state *WednesdayRunState
	if err := lockFn(func() error {
		var err error
		state, err = loadState()
		return err
	}); err != nil {
		return nil, err
	}

	archivedOutcome := func(st *WednesdayRunState) *WednesdayRefreshOutcome {
		resState := "historical_closed"
		if todayStr == st.WedDate {
			resState = "wed_closed"
		}
		tueAsOf := st.TueLastAsOfTime
		if tueAsOf == "" && len(st.TuesdayPool) > 0 {
			tueAsOf = "15:00"
		}
		wedAsOf := st.WedLastAsOfTime
		if wedAsOf == "" && st.WedDate != "" {
			wedAsOf = "15:00"
		}
		return buildWednesdayOutcome(
			st, resState, "历史收盘归档", tueAsOf, wedAsOf,
			TuesdayMinuteSlots-1, st.TueLastRefreshedAt, st.WedLastRefreshedAt,
			len(st.CandidatePool), true, true,
			st.CandidatePool, st.TuesdayPool, st.WednesdayPool, st.OverlapPool,
			fmt.Sprintf("周三（%s）已收盘归档：窗口二 %d 只，窗口三 %d 只，并集最终池 %d 只",
				st.WedDate, len(st.TuesdayPool), len(st.WednesdayPool), len(st.OverlapPool)),
		)
	}

	if state.Window3Frozen {
		return archivedOutcome(state), nil
	}

	// Phase 1: Before Tuesday open
	if state.TueDate != "" && (todayStr < state.TueDate || (todayStr == state.TueDate && hm < 9*60+25)) {
		msg := fmt.Sprintf("周一候选池已冻结（共 %d 只），待周二（%s）09:25 后实时筛入窗口 2", len(state.CandidatePool), state.TueDate)
		if todayStr == state.TueDate {
			msg = fmt.Sprintf("今日周二 09:25 集合竞价完成后开始实时对比周二成交额 > 周一（窗口 2），候选池 %d 只待命", len(state.CandidatePool))
		}
		return buildWednesdayOutcome(
			state, "pre_market", "", "", "", 0,
			shNow.Format("15:04:05"), "", 0, false, false,
			state.CandidatePool, []map[string]any{}, []map[string]any{}, []map[string]any{},
			msg,
		), nil
	}

	// Phase 2: Tuesday trading & close
	if todayStr == state.TueDate {
		tueFrozenOutcome := func(st *WednesdayRunState) *WednesdayRefreshOutcome {
			asOf := st.TueLastAsOfTime
			if asOf == "" {
				asOf = "15:00"
			}
			return buildWednesdayOutcome(
				st, "tue_closed", "周二收盘冻结", asOf, "",
				TuesdayMinuteSlots-1, st.TueLastRefreshedAt, "",
				len(st.CandidatePool), true, false,
				st.CandidatePool, st.TuesdayPool, []map[string]any{}, []map[string]any{},
				fmt.Sprintf("周二（%s）已收盘，窗口 2 名单已冻结（共 %d 只），待周三盘中实时筛入窗口 3", st.TueDate, len(st.TuesdayPool)),
			)
		}
		if state.Window2Frozen {
			return tueFrozenOutcome(state), nil
		}

		codes := WednesdayCandidateCodes(state.CandidatePool, false)
		quoteMap := make(map[string]TuesdayLiveQuote, len(codes))
		quoteSource := "后端实时"
		if len(codes) > 0 && quoteSrc != nil {
			var qErr error
			quoteMap, quoteSource, qErr = quoteSrc.FetchLiveQuotes(ctx, codes, true)
			if qErr != nil {
				return nil, qErr
			}
			if quoteSource == "" {
				quoteSource = "后端实时"
			}
		}

		var out *WednesdayRefreshOutcome
		if err := lockFn(func() error {
			fresh, err := loadState()
			if err != nil {
				return err
			}
			if fresh.Window3Frozen {
				out = archivedOutcome(fresh)
				return nil
			}
			if fresh.Window2Frozen {
				out = tueFrozenOutcome(fresh)
				return nil
			}
			liveRes := EvaluateWednesdayLive(fresh.CandidatePool, "tue", fresh.TueDate, quoteMap, shNow)
			freezeW2 := liveRes.MarketState == "closed"
			finalCands, finalTue, w2Frozen, uErr := store.UpdateWednesdayWindow2(
				ctx, fresh.ID, liveRes.Patches, liveRes.Pool, freezeW2, liveRes.AsOfTime, liveRes.RefreshedAt,
			)
			if uErr != nil {
				return uErr
			}

			resState := "tue_trading"
			msg := WednesdayLiveMessage(liveRes)
			slot := 0
			if sIdx, ok := TuesdayMinuteSlot(shNow.Hour(), shNow.Minute()); ok {
				slot = sIdx
			}
			if w2Frozen {
				resState = "tue_closed"
				slot = TuesdayMinuteSlots - 1
				msg = fmt.Sprintf("周二（%s）已收盘，窗口 2 已冻结（共 %d 只），周三将按「周三成交额 > 周二成交额」更新窗口 3", fresh.TueDate, len(finalTue))
			}
			out = buildWednesdayOutcome(
				fresh, resState, quoteSource, liveRes.AsOfTime, "",
				slot, liveRes.RefreshedAt, "", liveRes.Quoted, w2Frozen, false,
				finalCands, finalTue, []map[string]any{}, []map[string]any{}, msg,
			)
			return nil
		}); err != nil {
			return nil, err
		}
		return out, nil
	}

	// Phase 3: After Tuesday -> ensure Window 2 is settled & frozen first (fetch outside lock).
	if !state.Window2Frozen {
		var histTueQuotes map[string]TuesdayLiveQuote
		candCodes := WednesdayCandidateCodes(state.CandidatePool, false)
		if len(candCodes) > 0 && quoteSrc != nil {
			histTueQuotes = FetchHistoricalDateQuotes(ctx, candCodes, state.TueDate, quoteSrc.FetchDailyBars)
		}
		if err := lockFn(func() error {
			fresh, err := loadState()
			if err != nil {
				return err
			}
			if !fresh.Window2Frozen {
				if len(histTueQuotes) > 0 {
					tueEvalTime := shNow
					if parsed, pErr := time.ParseInLocation("2006-01-02 15:04:05", fresh.TueDate+" 15:00:00", sh); pErr == nil {
						tueEvalTime = parsed
					}
					tueRes := EvaluateWednesdayLive(fresh.CandidatePool, "tue", fresh.TueDate, histTueQuotes, tueEvalTime)
					finalCands, finalTue, _, fErr := store.UpdateWednesdayWindow2(
						ctx, fresh.ID, tueRes.Patches, tueRes.Pool, true, "15:00", shNow.Format("15:04:05"),
					)
					if fErr != nil {
						return fErr
					}
					fresh.CandidatePool = finalCands
					fresh.TuesdayPool = finalTue
					fresh.Window2Frozen = true
					fresh.TueLastAsOfTime = "15:00"
					fresh.TueLastRefreshedAt = shNow.Format("15:04:05")
				} else {
					asOf := fresh.TueLastAsOfTime
					if asOf == "" && len(fresh.TuesdayPool) > 0 {
						asOf = "15:00"
					}
					refAt := fresh.TueLastRefreshedAt
					if refAt == "" {
						refAt = shNow.Format("15:04:05")
					}
					finalCands, finalTue, _, fErr := store.UpdateWednesdayWindow2(
						ctx, fresh.ID, nil, fresh.TuesdayPool, true, asOf, refAt,
					)
					if fErr != nil {
						return fErr
					}
					fresh.CandidatePool = finalCands
					fresh.TuesdayPool = finalTue
					fresh.Window2Frozen = true
					fresh.TueLastAsOfTime = asOf
					fresh.TueLastRefreshedAt = refAt
				}
			}
			state = fresh
			return nil
		}); err != nil {
			return nil, err
		}
	}

	if state.Window3Frozen {
		return archivedOutcome(state), nil
	}

	tueAsOf := state.TueLastAsOfTime
	if tueAsOf == "" && len(state.TuesdayPool) > 0 {
		tueAsOf = "15:00"
	}

	// Holiday Wednesday -> finalize union with Window 2 only
	if state.WedDate == "" {
		var out *WednesdayRefreshOutcome
		if err := lockFn(func() error {
			fresh, err := loadState()
			if err != nil {
				return err
			}
			if fresh.Window3Frozen {
				out = archivedOutcome(fresh)
				return nil
			}
			finalTue, finalWed, finalUnion, _, fErr := store.UpdateWednesdayWindow3AndUnion(
				ctx, fresh.ID, []map[string]any{}, BuildWednesdayUnion, true, "", shNow.Format("15:04:05"),
			)
			if fErr != nil {
				return fErr
			}
			out = buildWednesdayOutcome(
				fresh, "historical_closed", "历史收盘归档", tueAsOf, "",
				TuesdayMinuteSlots-1, fresh.TueLastRefreshedAt, shNow.Format("15:04:05"),
				len(fresh.CandidatePool), true, true,
				fresh.CandidatePool, finalTue, finalWed, finalUnion,
				fmt.Sprintf("对应周三休市，已完成归档并集（共 %d 只）", len(finalUnion)),
			)
			return nil
		}); err != nil {
			return nil, err
		}
		return out, nil
	}

	// Wednesday pre-market
	if todayStr == state.WedDate && hm < 9*60+25 {
		return buildWednesdayOutcome(
			state, "wed_pre_market", "", tueAsOf, "", 0,
			state.TueLastRefreshedAt, shNow.Format("15:04:05"), 0, true, false,
			state.CandidatePool, state.TuesdayPool, []map[string]any{}, []map[string]any{},
			fmt.Sprintf("窗口 2 已在周二收盘冻结（共 %d 只）；今日周三（%s）09:25 后实时对比「周三成交额 > 周二成交额」更新窗口 3",
				len(state.TuesdayPool), state.WedDate),
		), nil
	}

	// Fetch Wednesday quotes (historical or live, outside lock)
	wedCodes := WednesdayCandidateCodes(state.CandidatePool, true)
	isHistoricalWed := todayStr > state.WedDate
	var (
		wedQuotes   map[string]TuesdayLiveQuote
		quoteSource string
	)
	if isHistoricalWed {
		if len(wedCodes) > 0 && quoteSrc != nil {
			wedQuotes = FetchHistoricalDateQuotes(ctx, wedCodes, state.WedDate, quoteSrc.FetchDailyBars)
		}
	} else {
		quoteSource = "后端实时"
		if len(wedCodes) > 0 && quoteSrc != nil {
			var qErr error
			wedQuotes, quoteSource, qErr = quoteSrc.FetchLiveQuotes(ctx, wedCodes, true)
			if qErr != nil {
				return nil, qErr
			}
			if quoteSource == "" {
				quoteSource = "后端实时"
			}
		}
	}

	var out *WednesdayRefreshOutcome
	if err := lockFn(func() error {
		fresh, err := loadState()
		if err != nil {
			return err
		}
		if fresh.Window3Frozen {
			out = archivedOutcome(fresh)
			return nil
		}
		tAsOf := fresh.TueLastAsOfTime
		if tAsOf == "" && len(fresh.TuesdayPool) > 0 {
			tAsOf = "15:00"
		}

		if isHistoricalWed {
			var wedPool []map[string]any
			if len(wedQuotes) > 0 {
				wedEvalTime := shNow
				if parsed, pErr := time.ParseInLocation("2006-01-02 15:04:05", fresh.WedDate+" 15:00:00", sh); pErr == nil {
					wedEvalTime = parsed
				}
				w3Res := EvaluateWednesdayLive(fresh.CandidatePool, "wed", fresh.WedDate, wedQuotes, wedEvalTime)
				wedPool = w3Res.Pool
			}
			finalTue, finalWed, finalUnion, _, uErr := store.UpdateWednesdayWindow3AndUnion(
				ctx, fresh.ID, wedPool, BuildWednesdayUnion, true, "15:00", shNow.Format("15:04:05"),
			)
			if uErr != nil {
				return uErr
			}
			out = buildWednesdayOutcome(
				fresh, "historical_closed", "历史收盘归档", tAsOf, "15:00",
				TuesdayMinuteSlots-1, fresh.TueLastRefreshedAt, shNow.Format("15:04:05"),
				len(wedQuotes), true, true,
				fresh.CandidatePool, finalTue, finalWed, finalUnion,
				fmt.Sprintf("周三（%s）历史结算完成：窗口二 %d 只，窗口三 %d 只，并集最终结果 %d 只",
					fresh.WedDate, len(finalTue), len(finalWed), len(finalUnion)),
			)
			return nil
		}

		w3Res := EvaluateWednesdayLive(fresh.CandidatePool, "wed", fresh.WedDate, wedQuotes, shNow)
		freezeW3 := w3Res.MarketState == "closed"
		finalTue, finalWed, finalUnion, w3Frozen, uErr := store.UpdateWednesdayWindow3AndUnion(
			ctx, fresh.ID, w3Res.Pool, BuildWednesdayUnion, freezeW3, w3Res.AsOfTime, w3Res.RefreshedAt,
		)
		if uErr != nil {
			return uErr
		}
		resState := "wed_trading"
		msg := WednesdayLiveMessage(w3Res)
		slot := 0
		if sIdx, ok := TuesdayMinuteSlot(shNow.Hour(), shNow.Minute()); ok {
			slot = sIdx
		}
		if w3Frozen {
			resState = "wed_closed"
			slot = TuesdayMinuteSlots - 1
			msg = fmt.Sprintf("周三（%s）已收盘，窗口二（%d 只）与窗口三（%d 只）已完成并集去重，最终入选 %d 只",
				fresh.WedDate, len(finalTue), len(finalWed), len(finalUnion))
		}
		out = buildWednesdayOutcome(
			fresh, resState, quoteSource, tAsOf, w3Res.AsOfTime,
			slot, fresh.TueLastRefreshedAt, w3Res.RefreshedAt,
			w3Res.Quoted, true, w3Frozen,
			fresh.CandidatePool, finalTue, finalWed, finalUnion, msg,
		)
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}
