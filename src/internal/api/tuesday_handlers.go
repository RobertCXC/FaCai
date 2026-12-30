package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/market"
	"github.com/RobertCXC/FaCai/src/internal/screener"
)

func (s *Server) mountTuesdayRoutes(r chi.Router) {
	r.Post("/tuesday/run", s.handleCreateTuesdayRun)
	r.Get("/tuesday/latest", s.handleGetLatestTuesday)
	r.Get("/tuesday/runs", s.handleListTuesdayRuns)
	r.Get("/tuesday/{run_id}", s.handleGetTuesdayRun)
	r.Delete("/tuesday/{run_id}", s.handleDeleteTuesdayRun)
	r.Post("/tuesday/{run_id}/refresh", s.handleRefreshTuesdayRun)
	r.Get("/tuesday/{run_id}/export", s.handleExportTuesdayRun)
}

func (s *Server) nowShanghai() time.Time {
	nowFn := s.nowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	return nowFn().In(s.shanghaiLoc)
}

func (s *Server) handleCreateTuesdayRun(w http.ResponseWriter, r *http.Request) {
	params := screener.DefaultTuesdayParams()
	if r.Body != nil && r.ContentLength != 0 {
		var req struct {
			UseProxy   *bool   `json:"use_proxy"`
			Workers    *int    `json:"workers"`
			TopN       *int    `json:"top_n"`
			WeekMonday *string `json:"week_monday"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "请求参数解析失败: "+err.Error())
			return
		}
		if req.UseProxy != nil {
			params.UseProxy = *req.UseProxy
		}
		if req.Workers != nil {
			params.Workers = *req.Workers
		}
		if req.TopN != nil {
			if *req.TopN < 1 || *req.TopN > screener.TuesdayMaxTopN {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("top_n 必须在 [1, %d] 范围内", screener.TuesdayMaxTopN))
				return
			}
			params.TopN = *req.TopN
		}
		if req.WeekMonday != nil {
			params.WeekMonday = strings.TrimSpace(*req.WeekMonday)
		}
	}

	status, err := s.tasks.StartTuesdayTask(params)
	if err != nil {
		if errors.Is(err, ErrTaskConflict) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, status)
}

func (s *Server) handleGetLatestTuesday(w http.ResponseWriter, r *http.Request) {
	if s.opts.DB == nil {
		writeNullJSON(w)
		return
	}
	detail, err := s.opts.DB.GetLatestTuesdayRun(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if detail == nil {
		writeNullJSON(w)
		return
	}
	screener.SortTuesdayWindow3Pool(detail.Window3Pool)
	if err := s.opts.DB.EnrichTuesdayDetailThemes(r.Context(), detail); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleListTuesdayRuns(w http.ResponseWriter, r *http.Request) {
	if s.opts.DB == nil {
		writeJSON(w, http.StatusOK, []db.TuesdayRunSummary{})
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "无效的 limit 参数")
			return
		}
		limit = parsed
	}
	items, err := s.opts.DB.ListTuesdayRuns(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleGetTuesdayRun(w http.ResponseWriter, r *http.Request) {
	runID, err := parsePositiveID(chi.URLParam(r, "run_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 run_id")
		return
	}
	detail, err := s.opts.DB.GetTuesdayRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "周二见记录不存在")
		return
	}
	screener.SortTuesdayWindow3Pool(detail.Window3Pool)
	if err := s.opts.DB.EnrichTuesdayDetailThemes(r.Context(), detail); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleDeleteTuesdayRun(w http.ResponseWriter, r *http.Request) {
	runID, err := parsePositiveID(chi.URLParam(r, "run_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 run_id")
		return
	}
	deleted, err := s.opts.DB.DeleteTuesdayRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !deleted {
		writeError(w, http.StatusNotFound, "周二见记录不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": true,
		"id":      runID,
	})
}

func (s *Server) fetchHistoricalDateQuotes(ctx context.Context, codes []string, targetDate string) map[string]screener.TuesdayLiveQuote {
	out := make(map[string]screener.TuesdayLiveQuote)
	if s.market == nil || len(codes) == 0 || strings.TrimSpace(targetDate) == "" {
		return out
	}
	unique := make([]string, 0, len(codes))
	seen := make(map[string]struct{}, len(codes))
	for _, raw := range codes {
		c := strings.TrimSpace(raw)
		if c == "" {
			continue
		}
		if _, dup := seen[c]; !dup {
			seen[c] = struct{}{}
			unique = append(unique, c)
		}
	}
	if len(unique) == 0 {
		return out
	}

	dateCompact := strings.ReplaceAll(strings.TrimSpace(targetDate), "-", "")
	type itemRes struct {
		code string
		q    screener.TuesdayLiveQuote
		ok   bool
	}
	jobs := make(chan string, len(unique))
	for _, c := range unique {
		jobs <- c
	}
	close(jobs)

	workers := min(12, len(unique))
	resCh := make(chan itemRes, len(unique))
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for code := range jobs {
				if ctx.Err() != nil {
					return
				}
				reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
				rawBars, _, err := s.market.FetchAShareDaily(reqCtx, code, 8, false)
				cancel()
				if err != nil || len(rawBars) == 0 {
					continue
				}
				bars := toScreenerBars(rawBars)
				cl, hi, amt, chgPtr, ok := screener.ExtractDateBarMetrics(code, bars, targetDate)
				if !ok || cl <= 0 {
					continue
				}
				chg := 0.0
				if chgPtr != nil {
					chg = *chgPtr
				}
				resCh <- itemRes{
					code: code,
					q: screener.TuesdayLiveQuote{
						Code:      code,
						Price:     cl,
						High:      hi,
						ChangePct: chg,
						Amount:    amt,
						Time:      dateCompact + "150000",
					},
					ok: true,
				}
			}
		})
	}
	go func() {
		wg.Wait()
		close(resCh)
	}()
	for r := range resCh {
		if r.ok {
			out[r.code] = r.q
		}
	}
	return out
}

func (s *Server) handleRefreshTuesdayRun(w http.ResponseWriter, r *http.Request) {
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

	detail, err := s.opts.DB.GetTuesdayRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "周二见记录不存在")
		return
	}
	if err := s.opts.DB.EnrichTuesdayDetailThemes(r.Context(), detail); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	shNow := s.nowShanghai()
	todayStr := shNow.Format("2006-01-02")
	hm := shNow.Hour()*60 + shNow.Minute()

	writeState := func(
		marketState, quoteSource, asOfTime, wedAsOfTime string,
		minuteSlot int,
		refreshedAt, wedRefreshedAt string,
		quotedCount int,
		w2Frozen, w3Frozen bool,
		matchedPool, window3Pool []map[string]any,
		msg string,
	) {
		if matchedPool == nil {
			matchedPool = []map[string]any{}
		}
		if window3Pool == nil {
			window3Pool = []map[string]any{}
		}
		screener.SortTuesdayWindow3Pool(window3Pool)
		detail.MatchedPool = matchedPool
		detail.Window3Pool = window3Pool
		if eErr := s.opts.DB.EnrichTuesdayDetailThemes(r.Context(), detail); eErr != nil {
			slog.Warn("enrich tuesday themes failed", "run_id", detail.ID, "err", eErr)
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"run_id":           detail.ID,
			"tue_date":         detail.TueDate,
			"wed_date":         detail.WedDate,
			"market_state":     marketState,
			"quote_source":     quoteSource,
			"as_of_time":       asOfTime,
			"wed_as_of_time":   wedAsOfTime,
			"minute_slot":      minuteSlot,
			"refreshed_at":     refreshedAt,
			"wed_refreshed_at": wedRefreshedAt,
			"candidate_count":  len(detail.CandidatePool),
			"quoted_count":     quotedCount,
			"matched_count":    len(detail.MatchedPool),
			"window3_count":    len(detail.Window3Pool),
			"window2_frozen":   w2Frozen,
			"window3_frozen":   w3Frozen,
			"matched_pool":     detail.MatchedPool,
			"window3_pool":     detail.Window3Pool,
			"message":          msg,
		})
	}

	// Phase 1: Before Tuesday open
	if detail.TueDate != "" && todayStr < detail.TueDate {
		writeState(
			"pre_market", "", "", "", 0,
			shNow.Format("15:04:05"), "", 0,
			false, false,
			[]map[string]any{}, []map[string]any{},
			fmt.Sprintf("周二（%s）尚未开盘，窗口一候选池已冻结待命", detail.TueDate),
		)
		return
	}

	if todayStr == detail.TueDate && hm < 9*60+25 {
		writeState(
			"pre_market", "", "", "", 0,
			shNow.Format("15:04:05"), "", 0,
			false, false,
			[]map[string]any{}, []map[string]any{},
			"今日周二 09:25 集合竞价完成后开始对比周二当日成交额与周一总成交额",
		)
		return
	}

	// Phase 2: On Tuesday (09:25 .. post-close)
	if todayStr == detail.TueDate {
		if detail.Window2Frozen {
			asOf := detail.LastAsOfTime
			if asOf == "" {
				asOf = "15:00"
			}
			writeState(
				"closed", "周二收盘冻结", asOf, detail.WedLastAsOfTime,
				screener.TuesdayMinuteSlots-1,
				detail.LastRefreshedAt, detail.WedLastRefreshedAt,
				len(detail.CandidatePool),
				true, detail.Window3Frozen,
				detail.MatchedPool, detail.Window3Pool,
				fmt.Sprintf("周二（%s）收盘窗口 2 名单已冻结（共 %d 只），待周三盘中实时筛入窗口 3", detail.TueDate, len(detail.MatchedPool)),
			)
			return
		}

		codes := make([]string, 0, len(detail.CandidatePool))
		for _, row := range detail.CandidatePool {
			if code, _ := row["code"].(string); code != "" {
				codes = append(codes, code)
			}
		}

		quoteMap := make(map[string]screener.TuesdayLiveQuote, len(codes))
		quoteSource := "后端实时"
		if len(codes) > 0 {
			// Lite=false so intraday High (tue_high) is returned alongside Price/ChangePct/Amount.
			items, qErr := s.market.FetchLiveQuotesWithOptions(r.Context(), codes, market.LiveQuoteOptions{Lite: false})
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
					High:      q.High,
					ChangePct: q.ChangePct,
					Amount:    q.Amount,
					Time:      q.Time,
				}
			}
		}

		liveRes := screener.EvaluateTuesdayLive(detail.CandidatePool, detail.TueDate, quoteMap, shNow)
		freezeW2 := liveRes.MarketState == "closed"
		finalMatched, w2Frozen, uErr := s.opts.DB.UpdateTuesdayWindow2(
			r.Context(),
			detail.ID,
			liveRes.MatchedPool,
			freezeW2,
			liveRes.AsOfTime,
			liveRes.RefreshedAt,
		)
		if uErr != nil {
			writeError(w, http.StatusInternalServerError, uErr.Error())
			return
		}

		msg := ""
		if w2Frozen {
			msg = fmt.Sprintf("周二（%s）已收盘，窗口 2 股票池已冻结（共 %d 只），周三将仅按「周三日内最高价 > 周二全天最高价」转移至窗口 3", detail.TueDate, len(finalMatched))
		}
		writeState(
			liveRes.MarketState, quoteSource, liveRes.AsOfTime, detail.WedLastAsOfTime,
			liveRes.MinuteSlot,
			liveRes.RefreshedAt, detail.WedLastRefreshedAt,
			liveRes.QuotedCount,
			w2Frozen, detail.Window3Frozen,
			finalMatched, detail.Window3Pool,
			msg,
		)
		return
	}

	// Phase 3: After Tuesday (todayStr > detail.TueDate) -> Window 2 MUST be frozen; never run Tuesday turnover filter on Wednesday!
	if !detail.Window2Frozen {
		if len(detail.MatchedPool) == 0 && detail.LastAsOfTime == "" && len(detail.CandidatePool) > 0 {
			// Run was frozen on Monday and never refreshed on Tuesday: backfill Tuesday 15:00 closing pool once before freezing.
			candCodes := make([]string, 0, len(detail.CandidatePool))
			for _, row := range detail.CandidatePool {
				if c, _ := row["code"].(string); c != "" {
					candCodes = append(candCodes, c)
				}
			}
			histTueQuotes := s.fetchHistoricalDateQuotes(r.Context(), candCodes, detail.TueDate)
			if len(histTueQuotes) > 0 {
				tueEvalTime := shNow
				if parsed, pErr := time.ParseInLocation("2006-01-02 15:04:05", detail.TueDate+" 15:00:00", s.shanghaiLoc); pErr == nil {
					tueEvalTime = parsed
				}
				tueRes := screener.EvaluateTuesdayLive(detail.CandidatePool, detail.TueDate, histTueQuotes, tueEvalTime)
				frozenW2, _, fErr := s.opts.DB.UpdateTuesdayWindow2(
					r.Context(),
					detail.ID,
					tueRes.MatchedPool,
					true,
					"15:00",
					shNow.Format("15:04:05"),
				)
				if fErr != nil {
					writeError(w, http.StatusInternalServerError, fErr.Error())
					return
				}
				detail.MatchedPool = frozenW2
				detail.LastAsOfTime = "15:00"
				detail.Window2Frozen = true
			}
		}
		if !detail.Window2Frozen {
			asOf := detail.LastAsOfTime
			if asOf == "" && len(detail.MatchedPool) > 0 {
				asOf = "15:00"
			}
			refAt := detail.LastRefreshedAt
			if refAt == "" {
				refAt = shNow.Format("15:04:05")
			}
			frozenW2, _, fErr := s.opts.DB.UpdateTuesdayWindow2(
				r.Context(),
				detail.ID,
				detail.MatchedPool,
				true,
				asOf,
				refAt,
			)
			if fErr != nil {
				writeError(w, http.StatusInternalServerError, fErr.Error())
				return
			}
			detail.MatchedPool = frozenW2
			detail.LastAsOfTime = asOf
			detail.Window2Frozen = true
		}
	}

	// Align QFQ tue_high on remaining Window 2 stocks (when missing or not yet synced on todayStr)
	// without ever adding/removing Window 2 membership. Must run only after 09:25 on Wed or on past days.
	syncTuesdayQFQHigh := func() {
		if detail.Window3Frozen || len(detail.MatchedPool) == 0 {
			return
		}
		needSyncCodes := make([]string, 0, len(detail.MatchedPool))
		for _, row := range detail.MatchedPool {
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
				needSyncCodes = append(needSyncCodes, code)
			}
		}
		if len(needSyncCodes) == 0 {
			return
		}
		histTueQuotes := s.fetchHistoricalDateQuotes(r.Context(), needSyncCodes, detail.TueDate)
		qfqHighMap := make(map[string]float64, len(histTueQuotes))
		for c, q := range histTueQuotes {
			if q.High > 0 {
				qfqHighMap[c] = q.High
			}
		}
		if len(qfqHighMap) == 0 {
			return
		}
		syncedW2, sErr := s.opts.DB.SyncTuesdayWindow2QFQHigh(r.Context(), detail.ID, qfqHighMap, todayStr)
		if sErr == nil && syncedW2 != nil {
			detail.MatchedPool = syncedW2
		}
	}

	tueAsOf := detail.LastAsOfTime
	if tueAsOf == "" && (len(detail.MatchedPool) > 0 || len(detail.Window3Pool) > 0) {
		tueAsOf = "15:00"
	}

	// Holiday Wednesday or already frozen Window 3
	if detail.WedDate == "" || detail.Window3Frozen {
		state := "historical_closed"
		msg := fmt.Sprintf("周三（%s）已收盘归档，停止向窗口 3 转移；窗口 2 保留未触发标的 %d 只，窗口 3 共 %d 只",
			detail.WedDate, len(detail.MatchedPool), len(detail.Window3Pool))
		if detail.WedDate == "" {
			msg = fmt.Sprintf("对应周三休市，展示周二（%s）收盘冻结结果", detail.TueDate)
		} else if todayStr == detail.WedDate {
			state = "wed_closed"
		}
		wedAsOf := detail.WedLastAsOfTime
		if wedAsOf == "" && detail.WedDate != "" {
			wedAsOf = "15:00"
		}
		writeState(
			state, "历史收盘归档", tueAsOf, wedAsOf,
			screener.TuesdayMinuteSlots-1,
			detail.LastRefreshedAt, detail.WedLastRefreshedAt,
			len(detail.MatchedPool)+len(detail.Window3Pool),
			true, true,
			detail.MatchedPool, detail.Window3Pool,
			msg,
		)
		return
	}

	// Past Wednesday (todayStr > detail.WedDate) while Window 3 was not yet frozen:
	// settle once from exact Wednesday QFQ daily bars (never Thursday live quotes!) and freeze Window 3.
	if todayStr > detail.WedDate {
		syncTuesdayQFQHigh()
		w2Codes := make([]string, 0, len(detail.MatchedPool)+len(detail.Window3Pool))
		for _, row := range detail.MatchedPool {
			if c, _ := row["code"].(string); c != "" {
				w2Codes = append(w2Codes, c)
			}
		}
		for _, row := range detail.Window3Pool {
			if c, _ := row["code"].(string); c != "" {
				w2Codes = append(w2Codes, c)
			}
		}
		histWedQuotes := s.fetchHistoricalDateQuotes(r.Context(), w2Codes, detail.WedDate)
		var (
			triggered []map[string]any
			remPatch  map[string]map[string]any
			w3Patch   map[string]map[string]any
		)
		if len(histWedQuotes) > 0 {
			wedEvalTime := shNow
			if parsed, pErr := time.ParseInLocation("2006-01-02 15:04:05", detail.WedDate+" 15:00:00", s.shanghaiLoc); pErr == nil {
				wedEvalTime = parsed
			}
			w3Res := screener.EvaluateTuesdayWindow3Live(detail.MatchedPool, detail.Window3Pool, detail.WedDate, histWedQuotes, wedEvalTime)
			triggered = w3Res.TriggeredItems
			remPatch = w3Res.RemainingLivePatches
			w3Patch = w3Res.ExistingW3Patches
		}
		remW2, nextW3, _, tErr := s.opts.DB.ApplyTuesdayWindow3Transfer(
			r.Context(),
			detail.ID,
			remPatch,
			triggered,
			w3Patch,
			true,
			"15:00",
			shNow.Format("15:04:05"),
		)
		if tErr != nil {
			writeError(w, http.StatusInternalServerError, tErr.Error())
			return
		}
		writeState(
			"historical_closed", "历史收盘归档", tueAsOf, "15:00",
			screener.TuesdayMinuteSlots-1,
			detail.LastRefreshedAt, shNow.Format("15:04:05"),
			len(histWedQuotes),
			true, true,
			remW2, nextW3,
			fmt.Sprintf("周三（%s）为历史交易日，已归档收盘转移结果（窗口 3 共 %d 只，窗口 2 剩余 %d 只）",
				detail.WedDate, len(nextW3), len(remW2)),
		)
		return
	}

	// Wednesday pre-market (todayStr == detail.WedDate && hm < 09:25)
	if hm < 9*60+25 {
		writeState(
			"wed_pre_market", "", tueAsOf, "",
			0,
			detail.LastRefreshedAt, shNow.Format("15:04:05"),
			0,
			true, false,
			detail.MatchedPool, detail.Window3Pool,
			fmt.Sprintf("窗口 2 已在周二收盘冻结（共 %d 只）；今日周三（%s）09:25 后实时检测「周三日内最高价 > 周二全天最高价」并移入窗口 3",
				len(detail.MatchedPool), detail.WedDate),
		)
		return
	}

	// Wednesday trading hours (todayStr == detail.WedDate && hm >= 09:25 && !Window3Frozen)
	syncTuesdayQFQHigh()
	queryCodes := make([]string, 0, len(detail.MatchedPool)+len(detail.Window3Pool))
	seenQuery := make(map[string]struct{}, len(detail.MatchedPool)+len(detail.Window3Pool))
	for _, pool := range [][]map[string]any{detail.MatchedPool, detail.Window3Pool} {
		for _, row := range pool {
			code, _ := row["code"].(string)
			if code != "" {
				if _, dup := seenQuery[code]; !dup {
					seenQuery[code] = struct{}{}
					queryCodes = append(queryCodes, code)
				}
			}
		}
	}

	quoteMap := make(map[string]screener.TuesdayLiveQuote, len(queryCodes))
	quoteSource := "后端实时"
	if len(queryCodes) > 0 {
		items, qErr := s.market.FetchLiveQuotesWithOptions(r.Context(), queryCodes, market.LiveQuoteOptions{Lite: false})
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
				High:      q.High,
				ChangePct: q.ChangePct,
				Amount:    q.Amount,
				Time:      q.Time,
			}
		}
	}

	w3Res := screener.EvaluateTuesdayWindow3Live(detail.MatchedPool, detail.Window3Pool, detail.WedDate, quoteMap, shNow)
	freezeW3 := w3Res.MarketState == "wed_closed"
	remW2, nextW3, w3Frozen, tErr := s.opts.DB.ApplyTuesdayWindow3Transfer(
		r.Context(),
		detail.ID,
		w3Res.RemainingLivePatches,
		w3Res.TriggeredItems,
		w3Res.ExistingW3Patches,
		freezeW3,
		w3Res.AsOfTime,
		w3Res.RefreshedAt,
	)
	if tErr != nil {
		writeError(w, http.StatusInternalServerError, tErr.Error())
		return
	}

	msg := ""
	if w3Frozen {
		msg = fmt.Sprintf("周三（%s）已收盘，停止向窗口 3 转移；窗口 3 共 %d 只，窗口 2 剩余未触发 %d 只",
			detail.WedDate, len(nextW3), len(remW2))
	}
	writeState(
		w3Res.MarketState, quoteSource, tueAsOf, w3Res.AsOfTime,
		w3Res.MinuteSlot,
		detail.LastRefreshedAt, w3Res.RefreshedAt,
		w3Res.QuotedCount,
		true, w3Frozen,
		remW2, nextW3,
		msg,
	)
}

func (s *Server) handleExportTuesdayRun(w http.ResponseWriter, r *http.Request) {
	runID, err := parsePositiveID(chi.URLParam(r, "run_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 run_id")
		return
	}
	pool := strings.TrimSpace(r.URL.Query().Get("pool"))
	if pool == "" {
		pool = "matched"
	}
	format := strings.TrimSpace(r.URL.Query().Get("format"))
	if format == "" {
		format = "csv"
	}
	if pool != "matched" && pool != "candidate" && pool != "window3" {
		writeError(w, http.StatusBadRequest, "pool 仅支持 window3、matched 或 candidate")
		return
	}
	if format != "csv" && format != "codes" {
		writeError(w, http.StatusBadRequest, "format 仅支持 csv 或 codes")
		return
	}
	detail, err := s.opts.DB.GetTuesdayRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "周二见记录不存在")
		return
	}
	screener.SortTuesdayWindow3Pool(detail.Window3Pool)
	if err := s.opts.DB.EnrichTuesdayDetailThemes(r.Context(), detail); err != nil {
		slog.Warn("enrich tuesday export themes failed", "run_id", runID, "err", err)
	}

	rows := detail.MatchedPool
	switch pool {
	case "candidate":
		rows = detail.CandidatePool
	case "window3":
		rows = detail.Window3Pool
	}
	if format == "codes" {
		content := db.FormatTuesdayCodes(rows)
		filename := fmt.Sprintf("tuesday_%s_%s.txt", pool, detail.WeekMonday)
		writeDownload(w, "text/plain; charset=utf-8", filename, content)
		return
	}
	csvBytes, err := db.FormatTuesdayCSV(rows, pool)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	filename := fmt.Sprintf("tuesday_%s_%s.csv", pool, detail.WeekMonday)
	writeDownload(w, "text/csv; charset=utf-8", filename, csvBytes)
}
