package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/RobertCXC/FaCai/src/internal/db"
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
	writeJSON(w, http.StatusOK, deleteRunWithIDResponse{
		Deleted: true,
		ID:      runID,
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

	out, err := screener.RefreshTuesdayRun(
		r.Context(),
		runID,
		s.nowShanghai(),
		func(fn func() error) error {
			return s.refreshLocks.withLock(refreshLockKey{kind: "tuesday", runID: runID}, fn)
		},
		tuesdayRefreshStoreAdapter{db: s.opts.DB},
		weeklyQuoteAdapter{mkt: s.market},
	)
	if err != nil {
		var mErr marketQuoteError
		switch {
		case errors.Is(err, screener.ErrWeeklyRunNotFound):
			writeError(w, http.StatusNotFound, "周二见记录不存在")
		case errors.As(err, &mErr):
			writeMarketError(w, mErr.err)
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	enrichDetail := db.TuesdayRunDetail{
		ID:          out.RunID,
		MatchedPool: out.MatchedPool,
		Window3Pool: out.Window3Pool,
	}
	if eErr := s.opts.DB.EnrichTuesdayDetailThemes(r.Context(), &enrichDetail); eErr != nil {
		slog.Warn("enrich tuesday themes failed", "run_id", out.RunID, "err", eErr)
	}
	out.MatchedPool = enrichDetail.MatchedPool
	out.Window3Pool = enrichDetail.Window3Pool
	writeJSON(w, http.StatusOK, out)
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
