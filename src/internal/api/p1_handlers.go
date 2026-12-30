package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/screener"
	"github.com/RobertCXC/FaCai/src/internal/theme"
)

type runDetailResponse struct {
	*db.RunDetail
	AppearanceMeta *db.AppearanceMeta `json:"appearance_meta"`
}

type batchDetailResponse struct {
	*db.BatchDetail
	AppearanceMeta *db.AppearanceMeta `json:"appearance_meta"`
}

func (s *Server) tradingDaysProvider() db.TradingDaysProvider {
	return func(ctx context.Context, mkt string, windowDays int) ([]string, error) {
		return s.market.GetTradingDays(ctx, mkt, windowDays)
	}
}

func (s *Server) mountP1Routes(r chi.Router) {
	// Multi-strategy batches & resonance
	r.Post("/batches", s.handleCreateBatch)
	r.Get("/batches", s.handleListBatches)
	r.Get("/batches/{batch_id}", s.handleGetBatch)
	r.Delete("/batches/{batch_id}", s.handleDeleteBatch)
	r.Get("/batches/{batch_id}/export", s.handleExportBatch)

	// Stock appearance history (30 trading days)
	r.Get("/stocks/appearances", s.handleGetStockAppearances)

	// Theme & stock tagging review (unified market: ashare | us)
	r.Get("/themes", s.handleListThemes)
	r.Post("/themes", s.handleCreateTheme)
	r.Post("/themes/import", s.handleImportThemes)
	r.Patch("/themes/{theme_id}", s.handleUpdateTheme)
	r.Delete("/themes/{theme_id}", s.handleDeleteTheme)
	r.Get("/themes/{theme_id}/stocks", s.handleListThemeStocks)
	r.Post("/themes/{theme_id}/stocks", s.handleAddStockToTheme)
	r.Post("/themes/{theme_id}/stocks/batch", s.handleBatchAddStocksToTheme)
	r.Patch("/themes/{theme_id}/stocks/{link_id}", s.handleUpdateThemeStock)
	r.Delete("/themes/{theme_id}/stocks/{link_id}", s.handleDeleteThemeStock)
}

type createBatchRequest struct {
	Market       string                 `json:"market"`
	Strategies   []string               `json:"strategies"`
	AShareParams *screener.AShareParams `json:"ashare_params"`
	USParams     *screener.USParams     `json:"us_params"`
}

func (r *createBatchRequest) decodeWithDefaults(req *http.Request) error {
	defer req.Body.Close()
	body, err := io.ReadAll(io.LimitReader(req.Body, 4<<20))
	if err != nil {
		return err
	}
	var envelope struct {
		Market       string          `json:"market"`
		Strategies   []string        `json:"strategies"`
		AShareParams json.RawMessage `json:"ashare_params"`
		USParams     json.RawMessage `json:"us_params"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return err
	}
	r.Market = strings.TrimSpace(envelope.Market)
	r.Strategies = envelope.Strategies
	r.AShareParams, r.USParams, err = decodeMarketParams(envelope.AShareParams, envelope.USParams)
	return err
}

func (s *Server) handleCreateBatch(w http.ResponseWriter, r *http.Request) {
	var req createBatchRequest
	if err := req.decodeWithDefaults(r); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数解析失败: "+err.Error())
		return
	}
	if len(req.Strategies) == 0 || len(req.Strategies) > 50 {
		writeError(w, http.StatusBadRequest, "strategies 长度必须在 [1, 50] 范围内")
		return
	}
	status, err := s.tasks.StartBatchTask(req.Market, req.Strategies, req.AShareParams, req.USParams)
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

func (s *Server) handleListBatches(w http.ResponseWriter, r *http.Request) {
	if s.opts.DB == nil {
		writeJSON(w, http.StatusOK, []db.BatchSummary{})
		return
	}
	limit, err := parseIntQueryRange(r, "limit", 50, 1, 200)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mkt, err := parseMarketQuery(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	items, err := s.opts.DB.ListBatches(r.Context(), limit, mkt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []db.BatchSummary{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleGetBatch(w http.ResponseWriter, r *http.Request) {
	batchID, err := parsePositiveID(chi.URLParam(r, "batch_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 batch_id")
		return
	}
	detail, err := s.opts.DB.GetBatchDetail(r.Context(), batchID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "批量运行记录不存在")
		return
	}
	meta, err := s.opts.DB.EnrichBatchDetailAppearances(r.Context(), detail, s.tradingDaysProvider())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.opts.DB.EnrichBatchDetailThemes(r.Context(), detail); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, batchDetailResponse{
		BatchDetail:    detail,
		AppearanceMeta: meta,
	})
}

func (s *Server) handleDeleteBatch(w http.ResponseWriter, r *http.Request) {
	batchID, err := parsePositiveID(chi.URLParam(r, "batch_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 batch_id")
		return
	}
	deleted, err := s.opts.DB.DeleteBatch(r.Context(), batchID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !deleted {
		writeError(w, http.StatusNotFound, "批量运行记录不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleExportBatch(w http.ResponseWriter, r *http.Request) {
	batchID, err := parsePositiveID(chi.URLParam(r, "batch_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 batch_id")
		return
	}
	format := strings.TrimSpace(r.URL.Query().Get("format"))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "codes" {
		writeError(w, http.StatusBadRequest, "format 仅支持 csv 或 codes")
		return
	}
	minHits, err := parseIntQueryRange(r, "min_hits", 1, 1, 50)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	detail, err := s.opts.DB.GetBatchDetail(r.Context(), batchID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "批量运行记录不存在")
		return
	}
	if _, err := s.opts.DB.EnrichBatchDetailAppearances(r.Context(), detail, s.tradingDaysProvider()); err != nil {
		slog.Warn("enrich batch export appearances failed", "batch_id", batchID, "err", err)
	}
	if err := s.opts.DB.EnrichBatchDetailThemes(r.Context(), detail); err != nil {
		slog.Warn("enrich batch export themes failed", "batch_id", batchID, "err", err)
	}

	suffix := ""
	if minHits > 1 {
		suffix = fmt.Sprintf("_hits%d", minHits)
	}
	if format == "codes" {
		filtered := make([]map[string]any, 0, len(detail.ResonanceResults))
		for _, row := range detail.ResonanceResults {
			if intFromAny(row["match_count"]) >= minHits {
				filtered = append(filtered, row)
			}
		}
		content := db.FormatCodesText(filtered)
		filename := fmt.Sprintf("%s_batch%d%s_codes.txt", detail.Market, batchID, suffix)
		writeDownload(w, "text/plain; charset=utf-8", filename, content)
		return
	}
	csvBytes, err := db.FormatBatchCSV(detail, minHits)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	filename := fmt.Sprintf("%s_batch%d%s_summary.csv", detail.Market, batchID, suffix)
	writeDownload(w, "text/csv; charset=utf-8", filename, csvBytes)
}

func (s *Server) handleGetStockAppearances(w http.ResponseWriter, r *http.Request) {
	sym := strings.TrimSpace(r.URL.Query().Get("symbol"))
	asOf := strings.TrimSpace(r.URL.Query().Get("as_of"))
	if sym == "" {
		writeError(w, http.StatusBadRequest, "symbol 不能为空")
		return
	}
	mkt, err := parseMarketQuery(r, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	days, err := parseIntQueryRange(r, "days", 30, 1, 365)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hist, err := s.opts.DB.GetStockAppearanceHistory(r.Context(), mkt, sym, asOf, days, s.tradingDaysProvider())
	if err != nil {
		if errors.Is(err, db.ErrInvalidMarket) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, hist)
}

// --- Theme CRUD & Import ---

func (s *Server) handleListThemes(w http.ResponseWriter, r *http.Request) {
	mkt, err := parseMarketQuery(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	incArchived := strings.EqualFold(r.URL.Query().Get("include_archived"), "true") || r.URL.Query().Get("include_archived") == "1"
	themes, err := s.opts.DB.ListThemes(r.Context(), mkt, incArchived)
	if err != nil {
		writeThemeDBError(w, err)
		return
	}
	if themes == nil {
		themes = []db.Theme{}
	}
	writeJSON(w, http.StatusOK, themes)
}

func (s *Server) handleCreateTheme(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		Market      string `json:"market"`
		Description string `json:"description"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数解析失败: "+err.Error())
		return
	}
	created, err := s.opts.DB.CreateTheme(r.Context(), req.Name, req.Market, req.Description)
	if err != nil {
		writeThemeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateTheme(w http.ResponseWriter, r *http.Request) {
	themeID, err := parsePositiveID(chi.URLParam(r, "theme_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 theme_id")
		return
	}
	var req struct {
		Name        db.Optional[string] `json:"name"`
		Description db.Optional[string] `json:"description"`
		IsArchived  db.Optional[bool]   `json:"is_archived"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数解析失败: "+err.Error())
		return
	}
	updated, err := s.opts.DB.UpdateTheme(r.Context(), themeID, db.ThemeUpdateInput{
		Name:        req.Name,
		Description: req.Description,
		IsArchived:  req.IsArchived,
	})
	if err != nil {
		writeThemeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteTheme(w http.ResponseWriter, r *http.Request) {
	themeID, err := parsePositiveID(chi.URLParam(r, "theme_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 theme_id")
		return
	}
	deleted, err := s.opts.DB.DeleteTheme(r.Context(), themeID)
	if err != nil {
		writeThemeDBError(w, err)
		return
	}
	if !deleted {
		writeError(w, http.StatusNotFound, "主题不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleListThemeStocks(w http.ResponseWriter, r *http.Request) {
	themeID, err := parsePositiveID(chi.URLParam(r, "theme_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 theme_id")
		return
	}
	existing, err := s.opts.DB.GetTheme(r.Context(), themeID)
	if err != nil {
		writeThemeDBError(w, err)
		return
	}
	if existing == nil {
		writeError(w, http.StatusNotFound, "主题不存在")
		return
	}
	q := r.URL.Query()
	items, err := s.opts.DB.ListThemeStocks(
		r.Context(),
		themeID,
		strings.TrimSpace(q.Get("search")),
		strings.TrimSpace(q.Get("relevance")),
		strings.TrimSpace(q.Get("character")),
		strings.TrimSpace(q.Get("recognition")),
		s.tradingDaysProvider(),
	)
	if err != nil {
		writeThemeDBError(w, err)
		return
	}
	if items == nil {
		items = []db.ThemeStockItem{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleAddStockToTheme(w http.ResponseWriter, r *http.Request) {
	themeID, err := parsePositiveID(chi.URLParam(r, "theme_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 theme_id")
		return
	}
	existing, err := s.opts.DB.GetTheme(r.Context(), themeID)
	if err != nil {
		writeThemeDBError(w, err)
		return
	}
	if existing == nil {
		writeError(w, http.StatusNotFound, "主题不存在")
		return
	}
	var req struct {
		Symbol      string  `json:"symbol"`
		SubTheme    string  `json:"sub_theme"`
		Relevance   *string `json:"relevance"`
		Character   *string `json:"character"`
		Recognition *string `json:"recognition"`
		CoreLogic   string  `json:"core_logic"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数解析失败: "+err.Error())
		return
	}
	info, err := s.market.LookupStock(r.Context(), existing.Market, req.Symbol)
	if err != nil {
		writeMarketError(w, err)
		return
	}
	added, err := s.opts.DB.AddStockToTheme(r.Context(), themeID, db.ThemeStockCreateInput{
		Symbol:      info.Symbol,
		Name:        info.Name,
		Market:      existing.Market,
		SubTheme:    req.SubTheme,
		Relevance:   req.Relevance,
		Character:   req.Character,
		Recognition: req.Recognition,
		CoreLogic:   req.CoreLogic,
	})
	if err != nil {
		writeThemeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, added)
}

func (s *Server) handleBatchAddStocksToTheme(w http.ResponseWriter, r *http.Request) {
	themeID, err := parsePositiveID(chi.URLParam(r, "theme_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 theme_id")
		return
	}
	existing, err := s.opts.DB.GetTheme(r.Context(), themeID)
	if err != nil {
		writeThemeDBError(w, err)
		return
	}
	if existing == nil {
		writeError(w, http.StatusNotFound, "主题不存在")
		return
	}
	var req struct {
		Items []struct {
			Symbol      string  `json:"symbol"`
			Name        string  `json:"name"`
			SubTheme    string  `json:"sub_theme"`
			Relevance   *string `json:"relevance"`
			Character   *string `json:"character"`
			Recognition *string `json:"recognition"`
			CoreLogic   string  `json:"core_logic"`
		} `json:"items"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数解析失败: "+err.Error())
		return
	}
	if len(req.Items) == 0 || len(req.Items) > 500 {
		writeError(w, http.StatusBadRequest, "items 数量必须在 [1, 500] 范围内")
		return
	}
	inputs := make([]db.ThemeStockCreateInput, 0, len(req.Items))
	for _, it := range req.Items {
		norm, err := theme.NormalizeStockSymbol(it.Symbol, existing.Market)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		name := strings.TrimSpace(it.Name)
		if name == "" {
			name = norm
		}
		inputs = append(inputs, db.ThemeStockCreateInput{
			Symbol:      norm,
			Name:        name,
			Market:      existing.Market,
			SubTheme:    it.SubTheme,
			Relevance:   it.Relevance,
			Character:   it.Character,
			Recognition: it.Recognition,
			CoreLogic:   it.CoreLogic,
		})
	}
	res, err := s.opts.DB.BatchAddStocksToTheme(r.Context(), themeID, inputs)
	if err != nil {
		writeThemeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleUpdateThemeStock(w http.ResponseWriter, r *http.Request) {
	themeID, err := parsePositiveID(chi.URLParam(r, "theme_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 theme_id")
		return
	}
	linkID, err := parsePositiveID(chi.URLParam(r, "link_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 link_id")
		return
	}
	var req struct {
		SubTheme    db.Optional[string] `json:"sub_theme"`
		Relevance   db.Optional[string] `json:"relevance"`
		Character   db.Optional[string] `json:"character"`
		Recognition db.Optional[string] `json:"recognition"`
		CoreLogic   db.Optional[string] `json:"core_logic"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数解析失败: "+err.Error())
		return
	}
	updated, err := s.opts.DB.UpdateStockTheme(r.Context(), themeID, linkID, db.ThemeStockUpdateInput{
		SubTheme:    req.SubTheme,
		Relevance:   req.Relevance,
		Character:   req.Character,
		Recognition: req.Recognition,
		CoreLogic:   req.CoreLogic,
	})
	if err != nil {
		writeThemeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteThemeStock(w http.ResponseWriter, r *http.Request) {
	themeID, err := parsePositiveID(chi.URLParam(r, "theme_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 theme_id")
		return
	}
	linkID, err := parsePositiveID(chi.URLParam(r, "link_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 link_id")
		return
	}
	deleted, err := s.opts.DB.DeleteStockTheme(r.Context(), themeID, linkID)
	if err != nil {
		writeThemeDBError(w, err)
		return
	}
	if !deleted {
		writeError(w, http.StatusNotFound, "主题关联标的记录不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleImportThemes(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Content     string `json:"content"`
		Market      string `json:"market"`
		Format      string `json:"format"`
		OnDuplicate string `json:"on_duplicate"`
		DryRun      *bool  `json:"dry_run"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数解析失败: "+err.Error())
		return
	}
	if strings.TrimSpace(req.Content) == "" || len(req.Content) > 200000 {
		writeError(w, http.StatusBadRequest, "content 长度必须在 [1, 200000] 范围内")
		return
	}
	reqFmt := strings.TrimSpace(req.Format)
	if reqFmt == "" {
		reqFmt = "auto"
	}
	onDup := strings.TrimSpace(req.OnDuplicate)
	if onDup == "" {
		onDup = "skip"
	}
	dryRun := true
	if req.DryRun != nil {
		dryRun = *req.DryRun
	}

	parsed, err := theme.ParseAndValidateThemes(req.Content, req.Market, reqFmt)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	payload := make([]db.ThemeImportInput, 0, len(parsed.Themes))
	for _, pt := range parsed.Themes {
		stocks := make([]db.ThemeImportStockInput, 0, len(pt.Stocks))
		errs := make([]db.ThemeImportStockError, 0)
		for _, ps := range pt.Stocks {
			if ps.Error != "" {
				errs = append(errs, db.ThemeImportStockError{
					Symbol: ps.Symbol,
					Reason: ps.Error,
				})
				continue
			}
			stocks = append(stocks, db.ThemeImportStockInput{
				Symbol:      ps.Symbol,
				Name:        ps.Name,
				SubTheme:    ps.SubTheme,
				Relevance:   ps.Relevance,
				Character:   ps.Character,
				Recognition: ps.Recognition,
				CoreLogic:   ps.CoreLogic,
			})
		}
		payload = append(payload, db.ThemeImportInput{
			Name:        pt.Name,
			Description: pt.Description,
			Stocks:      stocks,
			Errors:      errs,
			Warnings:    pt.Warnings,
		})
	}

	report, err := s.opts.DB.ImportThemes(r.Context(), req.Market, onDup, dryRun, payload)
	if err != nil {
		writeThemeDBError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, struct {
		DetectedFormat string   `json:"detected_format"`
		Warnings       []string `json:"warnings"`
		*db.ThemeImportReport
	}{
		DetectedFormat:    parsed.DetectedFormat,
		Warnings:          parsed.Warnings,
		ThemeImportReport: report,
	})
}

func writeThemeDBError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, db.ErrThemeNotFound), errors.Is(err, db.ErrThemeStockNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, db.ErrThemeExists), errors.Is(err, db.ErrThemeStockExists):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, db.ErrInvalidMarket), errors.Is(err, db.ErrInvalidTag):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		if strings.Contains(err.Error(), "已存在") {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if strings.Contains(err.Error(), "无效") || strings.Contains(err.Error(), "不能为空") || strings.Contains(err.Error(), "不能超过") || strings.Contains(err.Error(), "仅支持") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func intFromAny(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	default:
		return 0
	}
}
