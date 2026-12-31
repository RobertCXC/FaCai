package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/screener"
)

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

	out, err := screener.RefreshWednesdayRun(
		r.Context(),
		runID,
		s.nowShanghai(),
		func(fn func() error) error {
			return s.refreshLocks.withLock(refreshLockKey{kind: "wednesday", runID: runID}, fn)
		},
		wednesdayRefreshStoreAdapter{db: s.opts.DB},
		weeklyQuoteAdapter{mkt: s.market},
	)
	if err != nil {
		var mErr marketQuoteError
		switch {
		case errors.Is(err, screener.ErrWeeklyRunNotFound):
			writeError(w, http.StatusNotFound, "周三见记录不存在")
		case errors.As(err, &mErr):
			writeMarketError(w, mErr.err)
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	enrichDetail := db.WednesdayRunDetail{
		ID:            out.RunID,
		CandidatePool: out.CandidatePool,
		TuesdayPool:   out.TuesdayPool,
		WednesdayPool: out.WednesdayPool,
		OverlapPool:   out.OverlapPool,
	}
	if eErr := s.opts.DB.EnrichWednesdayDetailThemes(r.Context(), &enrichDetail); eErr != nil {
		slog.Warn("enrich wednesday refresh themes failed", "run_id", out.RunID, "err", eErr)
	}
	out.CandidatePool = enrichDetail.CandidatePool
	out.TuesdayPool = enrichDetail.TuesdayPool
	out.WednesdayPool = enrichDetail.WednesdayPool
	out.OverlapPool = enrichDetail.OverlapPool
	writeJSON(w, http.StatusOK, out)
}
