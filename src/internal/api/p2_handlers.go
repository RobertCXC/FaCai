package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/longbridge"
	"github.com/RobertCXC/FaCai/src/internal/market"
	"github.com/RobertCXC/FaCai/src/internal/screener"
)

func (s *Server) mountP2Routes() {
	// Real-time A-share quote proxy for local server / Wails desktop (avoids JSONP/CORS/Referer issues).
	s.mux.HandleFunc("GET /api/quotes/live", s.wrapAuth(false, s.handleLiveQuotes))

	// Wednesday ("周三见") weekly amount breakout endpoints.
	s.mux.HandleFunc("POST /api/wednesday/run", s.wrapAuth(false, s.handleCreateWednesdayRun))
	s.mux.HandleFunc("GET /api/wednesday/latest", s.wrapAuth(false, s.handleGetLatestWednesday))
	s.mux.HandleFunc("GET /api/wednesday/{run_id}", s.wrapAuth(false, s.handleGetWednesdayRun))
	s.mux.HandleFunc("GET /api/wednesday/{run_id}/export", s.wrapAuth(false, s.handleExportWednesdayRun))

	// Longbridge OpenAPI watchlist sync endpoints.
	s.mux.HandleFunc("GET /api/longbridge/status", s.wrapAuth(false, s.handleLongbridgeStatus))
	s.mux.HandleFunc("POST /api/longbridge/sync", s.wrapAuth(false, s.handleLongbridgeSync))
	s.mux.HandleFunc("POST /api/themes/{theme_id}/push-longbridge", s.wrapAuth(false, s.handlePushThemeLongbridge))
}

func (s *Server) handleLiveQuotes(w http.ResponseWriter, r *http.Request) {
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

	items, err := s.market.FetchLiveQuotes(r.Context(), codes)
	if err != nil {
		if strings.Contains(err.Error(), "没有有效的 A 股代码") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	quoteMap := make(map[string]market.LiveQuote, len(items))
	source := "后端实时"
	for i, q := range items {
		quoteMap[q.Code] = q
		if i == 0 && q.Source != "" {
			source = q.Source
		}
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
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("null"))
		return
	}
	detail, err := s.opts.DB.GetLatestWednesdayRun(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if detail == nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("null"))
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleGetWednesdayRun(w http.ResponseWriter, r *http.Request) {
	runID, err := parsePositiveID(r.PathValue("run_id"))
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
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleExportWednesdayRun(w http.ResponseWriter, r *http.Request) {
	runID, err := parsePositiveID(r.PathValue("run_id"))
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
	if pool != "overlap" && pool != "tuesday" && pool != "wednesday" {
		writeError(w, http.StatusBadRequest, "pool 仅支持 overlap、tuesday 或 wednesday")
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

	var rows []map[string]any
	switch pool {
	case "overlap":
		rows = detail.OverlapPool
	case "tuesday":
		rows = detail.TuesdayPool
	case "wednesday":
		rows = detail.WednesdayPool
	}
	if format == "codes" {
		content := db.FormatWednesdayCodes(rows)
		filename := fmt.Sprintf("wednesday_%s_%s.txt", pool, detail.WeekMonday)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(content)
		return
	}
	csvBytes, err := db.FormatWednesdayCSV(rows)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	filename := fmt.Sprintf("wednesday_%s_%s.csv", pool, detail.WeekMonday)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(csvBytes)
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
	themeID, err := parsePositiveID(r.PathValue("theme_id"))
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
