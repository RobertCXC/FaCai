package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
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
	detail, curves, err := s.opts.DB.GetTuesdayRunWithCurves(r.Context(), runID)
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

	if detail.TueDate != "" && todayStr < detail.TueDate {
		writeJSON(w, http.StatusOK, map[string]any{
			"run_id":          detail.ID,
			"tue_date":        detail.TueDate,
			"market_state":    "pre_market",
			"quote_source":    "",
			"as_of_time":      "",
			"minute_slot":     0,
			"refreshed_at":    shNow.Format("15:04:05"),
			"candidate_count": len(detail.CandidatePool),
			"quoted_count":    0,
			"matched_count":   0,
			"matched_pool":    []map[string]any{},
			"message":         fmt.Sprintf("周二（%s）尚未开盘，候选池已冻结待命", detail.TueDate),
		})
		return
	}

	if detail.TueDate != "" && todayStr > detail.TueDate {
		asOf := detail.LastAsOfTime
		if asOf == "" && len(detail.MatchedPool) > 0 {
			asOf = "15:00"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"run_id":          detail.ID,
			"tue_date":        detail.TueDate,
			"market_state":    "historical_closed",
			"quote_source":    "历史收盘归档",
			"as_of_time":      asOf,
			"minute_slot":     screener.TuesdayMinuteSlots - 1,
			"refreshed_at":    detail.LastRefreshedAt,
			"candidate_count": len(detail.CandidatePool),
			"quoted_count":    len(detail.CandidatePool),
			"matched_count":   len(detail.MatchedPool),
			"matched_pool":    detail.MatchedPool,
			"message":         fmt.Sprintf("周二（%s）为历史交易日，展示当日收盘对标结果", detail.TueDate),
		})
		return
	}

	if hm < 9*60+25 {
		writeJSON(w, http.StatusOK, map[string]any{
			"run_id":          detail.ID,
			"tue_date":        detail.TueDate,
			"market_state":    "pre_market",
			"quote_source":    "",
			"as_of_time":      "",
			"minute_slot":     0,
			"refreshed_at":    shNow.Format("15:04:05"),
			"candidate_count": len(detail.CandidatePool),
			"quoted_count":    0,
			"matched_count":   0,
			"matched_pool":    []map[string]any{},
			"message":         "今日周二 09:25 集合竞价完成后开始与周一同期累计成交额对比",
		})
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

	liveRes := screener.EvaluateTuesdayLive(detail.CandidatePool, curves, detail.TueDate, quoteMap, shNow)

	if err := s.opts.DB.UpdateTuesdayMatched(r.Context(), detail.ID, liveRes.MatchedPool, liveRes.AsOfTime, liveRes.RefreshedAt); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"run_id":          detail.ID,
		"tue_date":        liveRes.TueDate,
		"market_state":    liveRes.MarketState,
		"quote_source":    quoteSource,
		"as_of_time":      liveRes.AsOfTime,
		"minute_slot":     liveRes.MinuteSlot,
		"refreshed_at":    liveRes.RefreshedAt,
		"candidate_count": liveRes.CandidateCount,
		"quoted_count":    liveRes.QuotedCount,
		"matched_count":   liveRes.MatchedCount,
		"matched_pool":    liveRes.MatchedPool,
		"message":         "",
	})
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
	if pool != "matched" && pool != "candidate" {
		writeError(w, http.StatusBadRequest, "pool 仅支持 matched 或 candidate")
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
	_ = s.opts.DB.EnrichTuesdayDetailThemes(r.Context(), detail)

	rows := detail.MatchedPool
	if pool == "candidate" {
		rows = detail.CandidatePool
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
