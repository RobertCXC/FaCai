package api

import (
	"context"
	"errors"
	"sync"

	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/market"
	"github.com/RobertCXC/FaCai/src/internal/screener"
)

type refreshLockKey struct {
	kind  string
	runID int64
}

type refCountedMutex struct {
	mu   sync.Mutex
	refs int
}

// keyedLockManager provides per-(kind, runID) serialization without blocking unrelated runs.
type keyedLockManager struct {
	mu    sync.Mutex
	locks map[refreshLockKey]*refCountedMutex
}

func newKeyedLockManager() *keyedLockManager {
	return &keyedLockManager{
		locks: make(map[refreshLockKey]*refCountedMutex),
	}
}

func (m *keyedLockManager) withLock(key refreshLockKey, fn func() error) error {
	if m == nil {
		return fn()
	}
	m.mu.Lock()
	entry := m.locks[key]
	if entry == nil {
		entry = &refCountedMutex{}
		m.locks[key] = entry
	}
	entry.refs++
	m.mu.Unlock()

	entry.mu.Lock()
	defer func() {
		entry.mu.Unlock()
		m.mu.Lock()
		entry.refs--
		if entry.refs == 0 && m.locks[key] == entry {
			delete(m.locks, key)
		}
		m.mu.Unlock()
	}()
	return fn()
}

type marketQuoteError struct {
	err error
}

func (e marketQuoteError) Error() string { return e.err.Error() }
func (e marketQuoteError) Unwrap() error { return e.err }

type weeklyQuoteAdapter struct {
	mkt market.MarketService
}

func (a weeklyQuoteAdapter) FetchLiveQuotes(ctx context.Context, codes []string, lite bool) (map[string]screener.TuesdayLiveQuote, string, error) {
	out := make(map[string]screener.TuesdayLiveQuote, len(codes))
	if a.mkt == nil || len(codes) == 0 {
		return out, "后端实时", nil
	}
	items, err := a.mkt.FetchLiveQuotesWithOptions(ctx, codes, market.LiveQuoteOptions{Lite: lite})
	if err != nil {
		return nil, "", marketQuoteError{err: err}
	}
	source := "后端实时"
	for _, q := range items {
		if q.Source != "" && source == "后端实时" {
			source = q.Source
		}
		out[q.Code] = screener.TuesdayLiveQuote{
			Code:      q.Code,
			Price:     q.Price,
			High:      q.High,
			ChangePct: q.ChangePct,
			Amount:    q.Amount,
			Time:      q.Time,
		}
	}
	return out, source, nil
}

func (a weeklyQuoteAdapter) FetchDailyBars(ctx context.Context, code string, limit int) ([]screener.Bar, error) {
	if a.mkt == nil {
		return nil, errors.New("market service unavailable")
	}
	bars, _, err := a.mkt.FetchAShareDaily(ctx, code, limit, false)
	if err != nil {
		return nil, err
	}
	return toScreenerBars(bars), nil
}

type tuesdayRefreshStoreAdapter struct {
	db *db.DB
}

func (a tuesdayRefreshStoreAdapter) GetTuesdayRun(ctx context.Context, runID int64) (*screener.TuesdayRunState, error) {
	detail, err := a.db.GetTuesdayRun(ctx, runID)
	if err != nil || detail == nil {
		return nil, err
	}
	return &screener.TuesdayRunState{
		ID:                 detail.ID,
		TueDate:            detail.TueDate,
		WedDate:            detail.WedDate,
		CandidatePool:      detail.CandidatePool,
		MatchedPool:        detail.MatchedPool,
		Window3Pool:        detail.Window3Pool,
		Window2Frozen:      detail.Window2Frozen,
		Window3Frozen:      detail.Window3Frozen,
		LastAsOfTime:       detail.LastAsOfTime,
		LastRefreshedAt:    detail.LastRefreshedAt,
		WedLastAsOfTime:    detail.WedLastAsOfTime,
		WedLastRefreshedAt: detail.WedLastRefreshedAt,
	}, nil
}

func (a tuesdayRefreshStoreAdapter) UpdateTuesdayWindow2(ctx context.Context, runID int64, matchedPool []map[string]any, freezeW2 bool, asOfTime, refreshedAt string) ([]map[string]any, bool, error) {
	return a.db.UpdateTuesdayWindow2(ctx, runID, matchedPool, freezeW2, asOfTime, refreshedAt)
}

func (a tuesdayRefreshStoreAdapter) SyncTuesdayWindow2QFQHigh(ctx context.Context, runID int64, qfqHighMap map[string]float64, syncedDate string) ([]map[string]any, error) {
	return a.db.SyncTuesdayWindow2QFQHigh(ctx, runID, qfqHighMap, syncedDate)
}

func (a tuesdayRefreshStoreAdapter) ApplyTuesdayWindow3Transfer(ctx context.Context, runID int64, remainingPatches map[string]map[string]any, triggeredItems []map[string]any, existingW3Patches map[string]map[string]any, freezeW3 bool, asOfTime, refreshedAt string) ([]map[string]any, []map[string]any, bool, error) {
	return a.db.ApplyTuesdayWindow3Transfer(ctx, runID, remainingPatches, triggeredItems, existingW3Patches, freezeW3, asOfTime, refreshedAt)
}

type wednesdayRefreshStoreAdapter struct {
	db *db.DB
}

func (a wednesdayRefreshStoreAdapter) GetWednesdayRun(ctx context.Context, runID int64) (*screener.WednesdayRunState, error) {
	detail, err := a.db.GetWednesdayRun(ctx, runID)
	if err != nil || detail == nil {
		return nil, err
	}
	return &screener.WednesdayRunState{
		ID:                 detail.ID,
		TueDate:            detail.TueDate,
		WedDate:            detail.WedDate,
		CandidatePool:      detail.CandidatePool,
		TuesdayPool:        detail.TuesdayPool,
		WednesdayPool:      detail.WednesdayPool,
		OverlapPool:        detail.OverlapPool,
		Window2Frozen:      detail.Window2Frozen,
		Window3Frozen:      detail.Window3Frozen,
		TueLastAsOfTime:    detail.TueLastAsOfTime,
		TueLastRefreshedAt: detail.TueLastRefreshedAt,
		WedLastAsOfTime:    detail.WedLastAsOfTime,
		WedLastRefreshedAt: detail.WedLastRefreshedAt,
	}, nil
}

func (a wednesdayRefreshStoreAdapter) UpdateWednesdayWindow2(ctx context.Context, runID int64, candPatches map[string]map[string]any, tuesdayPool []map[string]any, freezeW2 bool, asOfTime, refreshedAt string) ([]map[string]any, []map[string]any, bool, error) {
	return a.db.UpdateWednesdayWindow2(ctx, runID, candPatches, tuesdayPool, freezeW2, asOfTime, refreshedAt)
}

func (a wednesdayRefreshStoreAdapter) UpdateWednesdayWindow3AndUnion(ctx context.Context, runID int64, wednesdayPool []map[string]any, buildUnion func([]map[string]any, []map[string]any) []map[string]any, freezeW3 bool, asOfTime, refreshedAt string) ([]map[string]any, []map[string]any, []map[string]any, bool, error) {
	return a.db.UpdateWednesdayWindow3AndUnion(ctx, runID, wednesdayPool, buildUnion, freezeW3, asOfTime, refreshedAt)
}
