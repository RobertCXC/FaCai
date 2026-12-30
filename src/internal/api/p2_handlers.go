package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/longbridge"
	"github.com/RobertCXC/FaCai/src/internal/market"
	"github.com/RobertCXC/FaCai/src/internal/screener"
)

func (s *Server) mountP2Routes(r chi.Router) {
	// Real-time A-share quote proxy & core concept lookup for local server / Wails desktop.
	r.Get("/quotes/live", s.handleLiveQuotes)
	r.Get("/quotes/concepts", s.handleQuoteConcepts)

	// Wednesday ("周三见") weekly amount breakout endpoints.
	r.Post("/wednesday/run", s.handleCreateWednesdayRun)
	r.Get("/wednesday/latest", s.handleGetLatestWednesday)
	r.Get("/wednesday/runs", s.handleListWednesdayRuns)
	r.Get("/wednesday/{run_id}", s.handleGetWednesdayRun)
	r.Post("/wednesday/{run_id}/refresh", s.handleRefreshWednesdayRun)
	r.Delete("/wednesday/{run_id}", s.handleDeleteWednesdayRun)
	r.Get("/wednesday/{run_id}/export", s.handleExportWednesdayRun)

	// Tuesday ("周二见") frozen candidate pool & intraday turnover comparison endpoints.
	s.mountTuesdayRoutes(r)

	// Longbridge OpenAPI watchlist sync endpoints.
	r.Get("/longbridge/status", s.handleLongbridgeStatus)
	r.Post("/longbridge/sync", s.handleLongbridgeSync)
	r.Post("/themes/{theme_id}/push-longbridge", s.handlePushThemeLongbridge)
}

type liteLiveQuoteDTO struct {
	Price     float64 `json:"price"`
	ChangePct float64 `json:"change_pct"`
	Amount    float64 `json:"amount"`
}

func isTruthyQueryFlag(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func (s *Server) handleLiveQuotes(w http.ResponseWriter, r *http.Request) {
	lite := isTruthyQueryFlag(r.URL.Query().Get("lite"))
	rawCodes := strings.TrimSpace(r.URL.Query().Get("codes"))
	if rawCodes == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"source": "后端实时",
			"quotes": map[string]market.LiveQuote{},
		})
		return
	}
	parts := strings.Split(rawCodes, ",")
	codes := make([]string, 0, len(parts))
	for _, p := range parts {
		c := strings.TrimSpace(p)
		if c != "" {
			codes = append(codes, c)
		}
	}
	if len(codes) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"source": "后端实时",
			"quotes": map[string]market.LiveQuote{},
		})
		return
	}
	if len(codes) > 300 {
		writeError(w, http.StatusBadRequest, "单次查询 codes 不能超过 300 只")
		return
	}

	items, err := s.market.FetchLiveQuotesWithOptions(r.Context(), codes, market.LiveQuoteOptions{Lite: lite})
	if err != nil {
		writeMarketError(w, err)
		return
	}

	source := "后端实时"
	for _, q := range items {
		if q.Source != "" {
			source = q.Source
			break
		}
	}
	if lite {
		quoteMap := make(map[string]liteLiveQuoteDTO, len(items))
		for _, q := range items {
			quoteMap[q.Code] = liteLiveQuoteDTO{
				Price:     q.Price,
				ChangePct: q.ChangePct,
				Amount:    q.Amount,
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"source": source,
			"quotes": quoteMap,
		})
		return
	}

	quoteMap := make(map[string]market.LiveQuote, len(items))
	for _, q := range items {
		quoteMap[q.Code] = q
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source": source,
		"quotes": quoteMap,
	})
}

func (s *Server) handleCreateWednesdayRun(w http.ResponseWriter, r *http.Request) {
	params := screener.DefaultWednesdayParams()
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
			if *req.TopN < 1 || *req.TopN > screener.WednesdayMaxTopN {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("top_n 必须在 [1, %d] 范围内", screener.WednesdayMaxTopN))
				return
			}
			params.TopN = *req.TopN
		}
		if req.WeekMonday != nil {
			params.WeekMonday = strings.TrimSpace(*req.WeekMonday)
		}
	}

	status, err := s.tasks.StartWednesdayTask(params)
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

func (s *Server) handleGetLatestWednesday(w http.ResponseWriter, r *http.Request) {
	if s.opts.DB == nil {
		writeNullJSON(w)
		return
	}
	detail, err := s.opts.DB.GetLatestWednesdayRun(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if detail == nil {
		writeNullJSON(w)
		return
	}
	if err := s.opts.DB.EnrichWednesdayDetailThemes(r.Context(), detail); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleListWednesdayRuns(w http.ResponseWriter, r *http.Request) {
	if s.opts.DB == nil {
		writeJSON(w, http.StatusOK, []db.WednesdayRunSummary{})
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
	items, err := s.opts.DB.ListWednesdayRuns(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleGetWednesdayRun(w http.ResponseWriter, r *http.Request) {
	runID, err := parsePositiveID(chi.URLParam(r, "run_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 run_id")
		return
	}
	detail, err := s.opts.DB.GetWednesdayRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "周三见记录不存在")
		return
	}
	if err := s.opts.DB.EnrichWednesdayDetailThemes(r.Context(), detail); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleDeleteWednesdayRun(w http.ResponseWriter, r *http.Request) {
	runID, err := parsePositiveID(chi.URLParam(r, "run_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 run_id")
		return
	}
	deleted, err := s.opts.DB.DeleteWednesdayRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !deleted {
		writeError(w, http.StatusNotFound, "周三见记录不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": true,
		"id":      runID,
	})
}

func (s *Server) handleExportWednesdayRun(w http.ResponseWriter, r *http.Request) {
	runID, err := parsePositiveID(chi.URLParam(r, "run_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 run_id")
		return
	}
	pool := strings.TrimSpace(r.URL.Query().Get("pool"))
	if pool == "" {
		pool = "overlap"
	}
	format := strings.TrimSpace(r.URL.Query().Get("format"))
	if format == "" {
		format = "csv"
	}
	if pool != "overlap" && pool != "tuesday" && pool != "wednesday" && pool != "candidate" {
		writeError(w, http.StatusBadRequest, "pool 仅支持 overlap、tuesday、wednesday 或 candidate")
		return
	}
	if format != "csv" && format != "codes" {
		writeError(w, http.StatusBadRequest, "format 仅支持 csv 或 codes")
		return
	}
	detail, err := s.opts.DB.GetWednesdayRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "周三见记录不存在")
		return
	}
	if err := s.opts.DB.EnrichWednesdayDetailThemes(r.Context(), detail); err != nil {
		slog.Warn("enrich wednesday export themes failed", "run_id", runID, "err", err)
	}

	var rows []map[string]any
	switch pool {
	case "overlap":
		rows = detail.OverlapPool
	case "tuesday":
		rows = detail.TuesdayPool
	case "wednesday":
		rows = detail.WednesdayPool
	case "candidate":
		rows = detail.CandidatePool
	}
	if format == "codes" {
		content := db.FormatWednesdayCodes(rows)
		filename := fmt.Sprintf("wednesday_%s_%s.txt", pool, detail.WeekMonday)
		writeDownload(w, "text/plain; charset=utf-8", filename, content)
		return
	}
	csvBytes, err := db.FormatWednesdayPoolCSV(rows, pool)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	filename := fmt.Sprintf("wednesday_%s_%s.csv", pool, detail.WeekMonday)
	writeDownload(w, "text/csv; charset=utf-8", filename, csvBytes)
}

func (s *Server) handleLongbridgeStatus(w http.ResponseWriter, _ *http.Request) {
	if s.lb == nil {
		writeJSON(w, http.StatusOK, longbridge.StatusResponse{
			SDKInstalled: true,
			Configured:   false,
			AuthMode:     longbridge.AuthModeNone,
			HasDotEnv:    false,
			Message:      "未初始化长桥客户端",
		})
		return
	}
	writeJSON(w, http.StatusOK, s.lb.Status())
}

func (s *Server) handleLongbridgeSync(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RunID     *int64 `json:"run_id"`
		BatchID   *int64 `json:"batch_id"`
		MinHits   *int   `json:"min_hits"`
		GroupName string `json:"group_name"`
		TopN      *int   `json:"top_n"`
		DryRun    *bool  `json:"dry_run"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数解析失败: "+err.Error())
		return
	}
	if req.RunID == nil && req.BatchID == nil {
		writeError(w, http.StatusBadRequest, "请指定 run_id 或 batch_id")
		return
	}
	groupName := strings.TrimSpace(req.GroupName)
	if groupName == "" {
		groupName = "Livermore"
	}
	topN := 30
	if req.TopN != nil {
		topN = *req.TopN
	}
	if topN < 0 || topN > 500 {
		writeError(w, http.StatusBadRequest, "top_n 必须在 [0, 500] 范围内")
		return
	}
	minHits := 1
	if req.MinHits != nil {
		minHits = *req.MinHits
	}
	if minHits < 1 || minHits > 50 {
		writeError(w, http.StatusBadRequest, "min_hits 必须在 [1, 50] 范围内")
		return
	}
	dryRun := true
	if req.DryRun != nil {
		dryRun = *req.DryRun
	}

	var (
		mkt  string
		rows []map[string]any
	)
	if req.BatchID != nil {
		detail, err := s.opts.DB.GetBatchDetail(r.Context(), *req.BatchID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if detail == nil {
			writeError(w, http.StatusNotFound, "批量运行记录不存在")
			return
		}
		mkt = detail.Market
		rows = make([]map[string]any, 0, len(detail.ResonanceResults))
		for _, row := range detail.ResonanceResults {
			if intFromAny(row["match_count"]) >= minHits {
				rows = append(rows, row)
			}
		}
	} else {
		detail, err := s.opts.DB.GetRunDetail(r.Context(), *req.RunID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if detail == nil {
			writeError(w, http.StatusNotFound, "运行记录不存在")
			return
		}
		mkt = detail.Market
		rows = detail.Results
	}

	if s.lb == nil {
		writeError(w, http.StatusBadGateway, "长桥客户端未初始化")
		return
	}
	res, err := s.lb.SyncRows(r.Context(), mkt, rows, groupName, topN, dryRun)
	if err != nil {
		if errors.Is(err, longbridge.ErrUSMarketOnly) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if strings.Contains(err.Error(), "无效") || strings.Contains(err.Error(), "空") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePushThemeLongbridge(w http.ResponseWriter, r *http.Request) {
	themeID, err := parsePositiveID(chi.URLParam(r, "theme_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 theme_id")
		return
	}
	themeRow, err := s.opts.DB.GetTheme(r.Context(), themeID)
	if err != nil {
		writeThemeDBError(w, err)
		return
	}
	if themeRow == nil {
		writeError(w, http.StatusNotFound, "主题不存在")
		return
	}
	if s.lb == nil {
		writeError(w, http.StatusBadGateway, "长桥客户端未初始化")
		return
	}
	stocks, err := s.opts.DB.ListThemeStocks(r.Context(), themeID, "", "", "", "", nil)
	if err != nil {
		writeThemeDBError(w, err)
		return
	}
	symbols := make([]string, 0, len(stocks))
	for _, st := range stocks {
		symbols = append(symbols, st.Symbol)
	}

	res, err := s.lb.PushThemeToDynamicReview(r.Context(), themeRow.Market, themeRow.Name, symbols)
	if err != nil {
		if errors.Is(err, longbridge.ErrUSMarketOnly) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
