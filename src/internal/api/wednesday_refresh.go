package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/RobertCXC/FaCai/src/internal/market"
	"github.com/RobertCXC/FaCai/src/internal/screener"
)

func wednesdayCandidateCodes(rows []map[string]any, requirePositiveTueAmount bool) []string {
	codes := make([]string, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if requirePositiveTueAmount {
			tueAmt := 0.0
			switch v := row["tue_amount"].(type) {
			case float64:
				tueAmt = v
			case int:
				tueAmt = float64(v)
			case int64:
				tueAmt = float64(v)
			}
			if tueAmt <= 0 {
				continue
			}
		}
		code, _ := row["code"].(string)
		code = strings.TrimSpace(code)
		if code == "" {
			continue
		}
		if _, dup := seen[code]; !dup {
			seen[code] = struct{}{}
			codes = append(codes, code)
		}
	}
	return codes
}

func (s *Server) handleRefreshWednesdayRun(w http.ResponseWriter, r *http.Request) {
	runID, err := parsePositiveID(chi.URLParam(r, "run_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 run_id")
		return
	}
	if s.opts.DB == nil {
		writeError(w, http.StatusInternalServerError, "数据库未初始化")
		return
	}

	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	detail, err := s.opts.DB.GetWednesdayRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "周三见记录不存在")
		return
	}

	shNow := s.nowShanghai()
	todayStr := shNow.Format("2006-01-02")
	hm := shNow.Hour()*60 + shNow.Minute()

	writeState := func(
		marketState, quoteSource, tueAsOf, wedAsOf string,
		minuteSlot int,
		tueRefreshedAt, wedRefreshedAt string,
		quotedCount int,
		w2Frozen, w3Frozen bool,
		candidates, tuesdayPool, wednesdayPool, overlapPool []map[string]any,
		msg string,
	) {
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
		detail.CandidatePool = candidates
		detail.TuesdayPool = tuesdayPool
		detail.WednesdayPool = wednesdayPool
		detail.OverlapPool = overlapPool
		if err := s.opts.DB.EnrichWednesdayDetailThemes(r.Context(), detail); err != nil {
			slog.Warn("enrich wednesday refresh themes failed", "run_id", detail.ID, "err", err)
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"run_id":           detail.ID,
			"tue_date":         detail.TueDate,
			"wed_date":         detail.WedDate,
			"market_state":     marketState,
			"quote_source":     quoteSource,
			"tue_as_of_time":   tueAsOf,
			"wed_as_of_time":   wedAsOf,
			"minute_slot":      minuteSlot,
			"tue_refreshed_at": tueRefreshedAt,
			"wed_refreshed_at": wedRefreshedAt,
			"candidate_count":  len(detail.CandidatePool),
			"quoted_count":     quotedCount,
			"tuesday_count":    len(detail.TuesdayPool),
			"wednesday_count":  len(detail.WednesdayPool),
			"overlap_count":    len(detail.OverlapPool),
			"window2_frozen":   w2Frozen,
			"window3_frozen":   w3Frozen,
			"candidate_pool":   detail.CandidatePool,
			"tuesday_pool":     detail.TuesdayPool,
			"wednesday_pool":   detail.WednesdayPool,
			"overlap_pool":     detail.OverlapPool,
			"message":          msg,
		})
	}

	// Already archived / closed run
	if detail.Window3Frozen {
		state := "historical_closed"
		if todayStr == detail.WedDate {
			state = "wed_closed"
		}
		tueAsOf := detail.TueLastAsOfTime
		if tueAsOf == "" && len(detail.TuesdayPool) > 0 {
			tueAsOf = "15:00"
		}
		wedAsOf := detail.WedLastAsOfTime
		if wedAsOf == "" && detail.WedDate != "" {
			wedAsOf = "15:00"
		}
		writeState(
			state, "历史收盘归档", tueAsOf, wedAsOf,
			screener.TuesdayMinuteSlots-1,
			detail.TueLastRefreshedAt, detail.WedLastRefreshedAt,
			len(detail.CandidatePool),
			true, true,
			detail.CandidatePool, detail.TuesdayPool, detail.WednesdayPool, detail.OverlapPool,
			fmt.Sprintf("周三（%s）已收盘归档：窗口二 %d 只，窗口三 %d 只，并集最终池 %d 只",
				detail.WedDate, len(detail.TuesdayPool), len(detail.WednesdayPool), len(detail.OverlapPool)),
		)
		return
	}

	// Phase 1: Before Tuesday open (Monday night or Tuesday < 09:25)
	if detail.TueDate != "" && (todayStr < detail.TueDate || (todayStr == detail.TueDate && hm < 9*60+25)) {
		msg := fmt.Sprintf("周一候选池已冻结（共 %d 只），待周二（%s）09:25 后实时筛入窗口 2", len(detail.CandidatePool), detail.TueDate)
		if todayStr == detail.TueDate {
			msg = fmt.Sprintf("今日周二 09:25 集合竞价完成后开始实时对比周二成交额 > 周一（窗口 2），候选池 %d 只待命", len(detail.CandidatePool))
		}
		writeState(
			"pre_market", "", "", "", 0,
			shNow.Format("15:04:05"), "", 0,
			false, false,
			detail.CandidatePool, []map[string]any{}, []map[string]any{}, []map[string]any{},
			msg,
		)
		return
	}

	// Phase 2: Tuesday trading & close (todayStr == detail.TueDate && hm >= 09:25)
	if todayStr == detail.TueDate {
		if detail.Window2Frozen {
			asOf := detail.TueLastAsOfTime
			if asOf == "" {
				asOf = "15:00"
			}
			writeState(
				"tue_closed", "周二收盘冻结", asOf, "",
				screener.TuesdayMinuteSlots-1,
				detail.TueLastRefreshedAt, "",
				len(detail.CandidatePool),
				true, false,
				detail.CandidatePool, detail.TuesdayPool, []map[string]any{}, []map[string]any{},
				fmt.Sprintf("周二（%s）已收盘，窗口 2 名单已冻结（共 %d 只），待周三盘中实时筛入窗口 3", detail.TueDate, len(detail.TuesdayPool)),
			)
			return
		}

		codes := wednesdayCandidateCodes(detail.CandidatePool, false)
		quoteMap := make(map[string]screener.TuesdayLiveQuote, len(codes))
		quoteSource := "后端实时"
		if len(codes) > 0 {
			items, qErr := s.market.FetchLiveQuotesWithOptions(r.Context(), codes, market.LiveQuoteOptions{Lite: true})
			if qErr != nil {
				writeMarketError(w, qErr)
				return
			}
			for _, q := range items {
				if q.Source != "" && quoteSource == "后端实时" {
					quoteSource = q.Source
				}
				quoteMap[q.Code] = screener.TuesdayLiveQuote{
					Code:      q.Code,
					Price:     q.Price,
					ChangePct: q.ChangePct,
					Amount:    q.Amount,
					Time:      q.Time,
				}
			}
		}

		liveRes := screener.EvaluateWednesdayLive(detail.CandidatePool, "tue", detail.TueDate, quoteMap, shNow)
		freezeW2 := liveRes.MarketState == "closed"
		finalCands, finalTue, w2Frozen, uErr := s.opts.DB.UpdateWednesdayWindow2(
			r.Context(),
			detail.ID,
			liveRes.Patches,
			liveRes.Pool,
			freezeW2,
			liveRes.AsOfTime,
			liveRes.RefreshedAt,
		)
		if uErr != nil {
			writeError(w, http.StatusInternalServerError, uErr.Error())
			return
		}

		state := "tue_trading"
		msg := screener.WednesdayLiveMessage(liveRes)
		slot := 0
		if sIdx, ok := screener.TuesdayMinuteSlot(shNow.Hour(), shNow.Minute()); ok {
			slot = sIdx
		}
		if w2Frozen {
			state = "tue_closed"
			slot = screener.TuesdayMinuteSlots - 1
			msg = fmt.Sprintf("周二（%s）已收盘，窗口 2 已冻结（共 %d 只），周三将按「周三成交额 > 周二成交额」更新窗口 3", detail.TueDate, len(finalTue))
		}
		writeState(
			state, quoteSource, liveRes.AsOfTime, "",
			slot,
			liveRes.RefreshedAt, "",
			liveRes.Quoted,
			w2Frozen, false,
			finalCands, finalTue, []map[string]any{}, []map[string]any{},
			msg,
		)
		return
	}

	// Phase 3: After Tuesday (todayStr > detail.TueDate) -> ensure Window 2 is settled & frozen first.
	if !detail.Window2Frozen {
		candCodes := wednesdayCandidateCodes(detail.CandidatePool, false)
		histTueQuotes := s.fetchHistoricalDateQuotes(r.Context(), candCodes, detail.TueDate)
		if len(histTueQuotes) > 0 {
			tueEvalTime := shNow
			if parsed, pErr := time.ParseInLocation("2006-01-02 15:04:05", detail.TueDate+" 15:00:00", s.shanghaiLoc); pErr == nil {
				tueEvalTime = parsed
			}
			tueRes := screener.EvaluateWednesdayLive(detail.CandidatePool, "tue", detail.TueDate, histTueQuotes, tueEvalTime)
			finalCands, finalTue, _, fErr := s.opts.DB.UpdateWednesdayWindow2(
				r.Context(),
				detail.ID,
				tueRes.Patches,
				tueRes.Pool,
				true,
				"15:00",
				shNow.Format("15:04:05"),
			)
			if fErr != nil {
				writeError(w, http.StatusInternalServerError, fErr.Error())
				return
			}
			detail.CandidatePool = finalCands
			detail.TuesdayPool = finalTue
			detail.Window2Frozen = true
			detail.TueLastAsOfTime = "15:00"
			detail.TueLastRefreshedAt = shNow.Format("15:04:05")
		} else {
			asOf := detail.TueLastAsOfTime
			if asOf == "" && len(detail.TuesdayPool) > 0 {
				asOf = "15:00"
			}
			refAt := detail.TueLastRefreshedAt
			if refAt == "" {
				refAt = shNow.Format("15:04:05")
			}
			finalCands, finalTue, _, fErr := s.opts.DB.UpdateWednesdayWindow2(
				r.Context(),
				detail.ID,
				nil,
				detail.TuesdayPool,
				true,
				asOf,
				refAt,
			)
			if fErr != nil {
				writeError(w, http.StatusInternalServerError, fErr.Error())
				return
			}
			detail.CandidatePool = finalCands
			detail.TuesdayPool = finalTue
			detail.Window2Frozen = true
			detail.TueLastAsOfTime = asOf
			detail.TueLastRefreshedAt = refAt
		}
	}

	tueAsOf := detail.TueLastAsOfTime
	if tueAsOf == "" && len(detail.TuesdayPool) > 0 {
		tueAsOf = "15:00"
	}

	// Holiday Wednesday -> finalize union with Window 2 only
	if detail.WedDate == "" {
		finalTue, finalWed, finalUnion, _, fErr := s.opts.DB.UpdateWednesdayWindow3AndUnion(
			r.Context(),
			detail.ID,
			[]map[string]any{},
			screener.BuildWednesdayUnion,
			true,
			"",
			shNow.Format("15:04:05"),
		)
		if fErr != nil {
			writeError(w, http.StatusInternalServerError, fErr.Error())
			return
		}
		writeState(
			"historical_closed", "历史收盘归档", tueAsOf, "",
			screener.TuesdayMinuteSlots-1,
			detail.TueLastRefreshedAt, shNow.Format("15:04:05"),
			len(detail.CandidatePool),
			true, true,
			detail.CandidatePool, finalTue, finalWed, finalUnion,
			fmt.Sprintf("对应周三休市，已完成归档并集（共 %d 只）", len(finalUnion)),
		)
		return
	}

	// Past Wednesday -> settle once from Wednesday QFQ daily bars & compute Window 2 ∪ Window 3 union
	if todayStr > detail.WedDate {
		wedCodes := wednesdayCandidateCodes(detail.CandidatePool, true)
		histWedQuotes := s.fetchHistoricalDateQuotes(r.Context(), wedCodes, detail.WedDate)
		var wedPool []map[string]any
		if len(histWedQuotes) > 0 {
			wedEvalTime := shNow
			if parsed, pErr := time.ParseInLocation("2006-01-02 15:04:05", detail.WedDate+" 15:00:00", s.shanghaiLoc); pErr == nil {
				wedEvalTime = parsed
			}
			w3Res := screener.EvaluateWednesdayLive(detail.CandidatePool, "wed", detail.WedDate, histWedQuotes, wedEvalTime)
			wedPool = w3Res.Pool
		}
		finalTue, finalWed, finalUnion, _, uErr := s.opts.DB.UpdateWednesdayWindow3AndUnion(
			r.Context(),
			detail.ID,
			wedPool,
			screener.BuildWednesdayUnion,
			true,
			"15:00",
			shNow.Format("15:04:05"),
		)
		if uErr != nil {
			writeError(w, http.StatusInternalServerError, uErr.Error())
			return
		}
		writeState(
			"historical_closed", "历史收盘归档", tueAsOf, "15:00",
			screener.TuesdayMinuteSlots-1,
			detail.TueLastRefreshedAt, shNow.Format("15:04:05"),
			len(histWedQuotes),
			true, true,
			detail.CandidatePool, finalTue, finalWed, finalUnion,
			fmt.Sprintf("周三（%s）历史结算完成：窗口二 %d 只，窗口三 %d 只，并集最终结果 %d 只",
				detail.WedDate, len(finalTue), len(finalWed), len(finalUnion)),
		)
		return
	}

	// Wednesday pre-market
	if hm < 9*60+25 {
		writeState(
			"wed_pre_market", "", tueAsOf, "",
			0,
			detail.TueLastRefreshedAt, shNow.Format("15:04:05"),
			0,
			true, false,
			detail.CandidatePool, detail.TuesdayPool, []map[string]any{}, []map[string]any{},
			fmt.Sprintf("窗口 2 已在周二收盘冻结（共 %d 只）；今日周三（%s）09:25 后实时对比「周三成交额 > 周二成交额」更新窗口 3",
				len(detail.TuesdayPool), detail.WedDate),
		)
		return
	}

	// Wednesday intraday or post-close (todayStr == detail.WedDate && hm >= 09:25)
	wedCodes := wednesdayCandidateCodes(detail.CandidatePool, true)
	quoteMap := make(map[string]screener.TuesdayLiveQuote, len(wedCodes))
	quoteSource := "后端实时"
	if len(wedCodes) > 0 {
		items, qErr := s.market.FetchLiveQuotesWithOptions(r.Context(), wedCodes, market.LiveQuoteOptions{Lite: true})
		if qErr != nil {
			writeMarketError(w, qErr)
			return
		}
		for _, q := range items {
			if q.Source != "" && quoteSource == "后端实时" {
				quoteSource = q.Source
			}
			quoteMap[q.Code] = screener.TuesdayLiveQuote{
				Code:      q.Code,
				Price:     q.Price,
				ChangePct: q.ChangePct,
				Amount:    q.Amount,
				Time:      q.Time,
			}
		}
	}

	w3Res := screener.EvaluateWednesdayLive(detail.CandidatePool, "wed", detail.WedDate, quoteMap, shNow)
	freezeW3 := w3Res.MarketState == "closed"
	finalTue, finalWed, finalUnion, w3Frozen, uErr := s.opts.DB.UpdateWednesdayWindow3AndUnion(
		r.Context(),
		detail.ID,
		w3Res.Pool,
		screener.BuildWednesdayUnion,
		freezeW3,
		w3Res.AsOfTime,
		w3Res.RefreshedAt,
	)
	if uErr != nil {
		writeError(w, http.StatusInternalServerError, uErr.Error())
		return
	}

	state := "wed_trading"
	msg := screener.WednesdayLiveMessage(w3Res)
	slot := 0
	if sIdx, ok := screener.TuesdayMinuteSlot(shNow.Hour(), shNow.Minute()); ok {
		slot = sIdx
	}
	if w3Frozen {
		state = "wed_closed"
		slot = screener.TuesdayMinuteSlots - 1
		msg = fmt.Sprintf("周三（%s）已收盘，窗口二（%d 只）与窗口三（%d 只）已完成并集去重，最终入选 %d 只",
			detail.WedDate, len(finalTue), len(finalWed), len(finalUnion))
	}
	writeState(
		state, quoteSource, tueAsOf, w3Res.AsOfTime,
		slot,
		detail.TueLastRefreshedAt, w3Res.RefreshedAt,
		w3Res.Quoted,
		true, w3Frozen,
		detail.CandidatePool, finalTue, finalWed, finalUnion,
		msg,
	)
}

// handleQuoteConcepts returns filtered A-share core concept tags (max 3 per stock)
// via Eastmoney F10 CoreConception, backed by market.Client's shared bounded TTL cache.
func (s *Server) handleQuoteConcepts(w http.ResponseWriter, r *http.Request) {
	rawCodes := strings.TrimSpace(r.URL.Query().Get("codes"))
	if rawCodes == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"concepts": map[string][]string{},
		})
		return
	}

	parts := strings.Split(rawCodes, ",")
	requested := make([]string, 0, len(parts))
	seenReq := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		c := strings.TrimSpace(p)
		if c == "" {
			continue
		}
		if _, dup := seenReq[c]; !dup {
			seenReq[c] = struct{}{}
			requested = append(requested, c)
		}
	}
	if len(requested) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"concepts": map[string][]string{},
		})
		return
	}
	if len(requested) > 100 {
		writeError(w, http.StatusBadRequest, "单次查询 codes 不能超过 100 只")
		return
	}

	out := make(map[string][]string, len(requested))
	code6ByReq := make(map[string]string, len(requested))
	uniqueCode6 := make([]string, 0, len(requested))
	seenCode6 := make(map[string]struct{}, len(requested))
	for _, reqCode := range requested {
		code6, _, _, normErr := market.NormalizeAShareCode(reqCode)
		if normErr != nil {
			out[reqCode] = []string{}
			continue
		}
		code6ByReq[reqCode] = code6
		if _, dup := seenCode6[code6]; !dup {
			seenCode6[code6] = struct{}{}
			uniqueCode6 = append(uniqueCode6, code6)
		}
	}

	if len(uniqueCode6) > 0 && s.market != nil {
		type fetchRes struct {
			code6    string
			concepts []string
		}
		jobs := make(chan string, len(uniqueCode6))
		for _, c6 := range uniqueCode6 {
			jobs <- c6
		}
		close(jobs)

		workers := min(8, len(uniqueCode6))
		resCh := make(chan fetchRes, len(uniqueCode6))
		var wg sync.WaitGroup
		for range workers {
			wg.Go(func() {
				for code6 := range jobs {
					if r.Context().Err() != nil {
						return
					}
					reqCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
					raw, fErr := s.market.FetchCoreConcepts(reqCtx, code6, false)
					cancel()
					if fErr != nil || len(raw) == 0 {
						resCh <- fetchRes{code6: code6, concepts: []string{}}
						continue
					}
					filtered := screener.FilterWednesdayConcepts(raw, nil, 3)
					resCh <- fetchRes{code6: code6, concepts: filtered}
				}
			})
		}
		go func() {
			wg.Wait()
			close(resCh)
		}()

		byCode6 := make(map[string][]string, len(uniqueCode6))
		for res := range resCh {
			byCode6[res.code6] = res.concepts
		}
		for reqCode, code6 := range code6ByReq {
			if concepts, ok := byCode6[code6]; ok {
				copied := make([]string, len(concepts))
				copy(copied, concepts)
				out[reqCode] = copied
			}
		}
	}

	for _, reqCode := range requested {
		if _, ok := out[reqCode]; !ok {
			out[reqCode] = []string{}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"concepts": out,
	})
}
