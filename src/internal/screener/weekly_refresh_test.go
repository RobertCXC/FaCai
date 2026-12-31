package screener

import (
	"context"
	"errors"
	"maps"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type stubWeeklyQuotes struct {
	mu          sync.Mutex
	liveQuotes  map[string]TuesdayLiveQuote
	liveSource  string
	liveErr     error
	dailyByCode map[string][]Bar
	dailyErr    error
	lockHeld    *atomic.Bool
	assertNoLock bool
}

func (q *stubWeeklyQuotes) FetchLiveQuotes(_ context.Context, _ []string, _ bool) (map[string]TuesdayLiveQuote, string, error) {
	if q.assertNoLock && q.lockHeld != nil && q.lockHeld.Load() {
		return nil, "", errors.New("external FetchLiveQuotes invoked while holding run lock")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.liveErr != nil {
		return nil, "", q.liveErr
	}
	cp := make(map[string]TuesdayLiveQuote, len(q.liveQuotes))
	maps.Copy(cp, q.liveQuotes)
	return cp, q.liveSource, nil
}

func (q *stubWeeklyQuotes) FetchDailyBars(_ context.Context, code string, _ int) ([]Bar, error) {
	if q.assertNoLock && q.lockHeld != nil && q.lockHeld.Load() {
		return nil, errors.New("external FetchDailyBars invoked while holding run lock")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.dailyErr != nil {
		return nil, q.dailyErr
	}
	return q.dailyByCode[code], nil
}

type memTuesdayStore struct {
	mu    sync.Mutex
	state *TuesdayRunState
}

func (s *memTuesdayStore) GetTuesdayRun(_ context.Context, runID int64) (*TuesdayRunState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == nil || s.state.ID != runID {
		return nil, nil
	}
	cp := *s.state
	return &cp, nil
}

func (s *memTuesdayStore) UpdateTuesdayWindow2(_ context.Context, _ int64, matchedPool []map[string]any, freezeW2 bool, asOfTime, refreshedAt string) ([]map[string]any, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.MatchedPool = matchedPool
	if freezeW2 {
		s.state.Window2Frozen = true
	}
	s.state.LastAsOfTime = asOfTime
	s.state.LastRefreshedAt = refreshedAt
	return s.state.MatchedPool, s.state.Window2Frozen, nil
}

func (s *memTuesdayStore) SyncTuesdayWindow2QFQHigh(_ context.Context, _ int64, qfqHighMap map[string]float64, syncedDate string) ([]map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.MatchedPool {
		code, _ := s.state.MatchedPool[i]["code"].(string)
		if h, ok := qfqHighMap[code]; ok && h > 0 {
			s.state.MatchedPool[i]["tue_high"] = h
			s.state.MatchedPool[i]["tue_high_qfq_date"] = syncedDate
		}
	}
	return s.state.MatchedPool, nil
}

func (s *memTuesdayStore) ApplyTuesdayWindow3Transfer(_ context.Context, _ int64, _ map[string]map[string]any, triggeredItems []map[string]any, _ map[string]map[string]any, freezeW3 bool, asOfTime, refreshedAt string) ([]map[string]any, []map[string]any, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	triggeredSet := make(map[string]struct{}, len(triggeredItems))
	for _, it := range triggeredItems {
		if c, _ := it["code"].(string); c != "" {
			triggeredSet[c] = struct{}{}
			s.state.Window3Pool = append(s.state.Window3Pool, it)
		}
	}
	rem := make([]map[string]any, 0, len(s.state.MatchedPool))
	for _, row := range s.state.MatchedPool {
		if c, _ := row["code"].(string); c != "" {
			if _, moved := triggeredSet[c]; moved {
				continue
			}
		}
		rem = append(rem, row)
	}
	s.state.MatchedPool = rem
	if freezeW3 {
		s.state.Window3Frozen = true
	}
	s.state.WedLastAsOfTime = asOfTime
	s.state.WedLastRefreshedAt = refreshedAt
	return s.state.MatchedPool, s.state.Window3Pool, s.state.Window3Frozen, nil
}

type memWednesdayStore struct {
	mu    sync.Mutex
	state *WednesdayRunState
}

func (s *memWednesdayStore) GetWednesdayRun(_ context.Context, runID int64) (*WednesdayRunState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == nil || s.state.ID != runID {
		return nil, nil
	}
	cp := *s.state
	return &cp, nil
}

func (s *memWednesdayStore) UpdateWednesdayWindow2(_ context.Context, _ int64, _ map[string]map[string]any, tuesdayPool []map[string]any, freezeW2 bool, asOfTime, refreshedAt string) ([]map[string]any, []map[string]any, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.TuesdayPool = tuesdayPool
	if freezeW2 {
		s.state.Window2Frozen = true
	}
	s.state.TueLastAsOfTime = asOfTime
	s.state.TueLastRefreshedAt = refreshedAt
	return s.state.CandidatePool, s.state.TuesdayPool, s.state.Window2Frozen, nil
}

func (s *memWednesdayStore) UpdateWednesdayWindow3AndUnion(_ context.Context, _ int64, wednesdayPool []map[string]any, buildUnion func([]map[string]any, []map[string]any) []map[string]any, freezeW3 bool, asOfTime, refreshedAt string) ([]map[string]any, []map[string]any, []map[string]any, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.WednesdayPool = wednesdayPool
	s.state.OverlapPool = buildUnion(s.state.TuesdayPool, wednesdayPool)
	if freezeW3 {
		s.state.Window3Frozen = true
	}
	s.state.WedLastAsOfTime = asOfTime
	s.state.WedLastRefreshedAt = refreshedAt
	return s.state.TuesdayPool, s.state.WednesdayPool, s.state.OverlapPool, s.state.Window3Frozen, nil
}

func TestRefreshTuesdayRunAllPhasesAndLockFreeExternalIO(t *testing.T) {
	ctx := context.Background()
	sh := shanghaiLocFixed()
	var lockHeld atomic.Bool
	var runMu sync.Mutex
	lockFn := func(fn func() error) error {
		runMu.Lock()
		lockHeld.Store(true)
		defer func() {
			lockHeld.Store(false)
			runMu.Unlock()
		}()
		return fn()
	}

	// 1. Not found returns ErrWeeklyRunNotFound.
	emptyStore := &memTuesdayStore{}
	if _, err := RefreshTuesdayRun(ctx, 99, time.Now(), lockFn, emptyStore, nil); !errors.Is(err, ErrWeeklyRunNotFound) {
		t.Fatalf("expected ErrWeeklyRunNotFound, got %v", err)
	}

	// 2. Monday night / Tuesday pre-market -> pre_market without calling quote source.
	store := &memTuesdayStore{
		state: &TuesdayRunState{
			ID:      1,
			TueDate: "2026-12-29",
			WedDate: "2026-12-30",
			CandidatePool: []map[string]any{
				{"code": "600519", "name": "贵州茅台", "mon_amount": 2e9, "mon_high": 1500.0},
			},
		},
	}
	quotes := &stubWeeklyQuotes{
		lockHeld:     &lockHeld,
		assertNoLock: true,
		liveErr:      errors.New("should not be called in pre-market"),
	}
	out, err := RefreshTuesdayRun(ctx, 1, time.Date(2026, 12, 28, 20, 0, 0, 0, sh), lockFn, store, quotes)
	if err != nil || out.MarketState != "pre_market" {
		t.Fatalf("expected pre_market on Monday night, got %+v err=%v", out, err)
	}
	out, err = RefreshTuesdayRun(ctx, 1, time.Date(2026, 12, 29, 9, 20, 0, 0, sh), lockFn, store, quotes)
	if err != nil || out.MarketState != "pre_market" {
		t.Fatalf("expected pre_market at 09:20, got %+v err=%v", out, err)
	}

	// 3. Upstream failure during Tuesday trading propagates cleanly (external I/O happened outside lock).
	quotes.liveErr = errors.New("upstream 502")
	if _, err := RefreshTuesdayRun(ctx, 1, time.Date(2026, 12, 29, 10, 0, 0, 0, sh), lockFn, store, quotes); err == nil {
		t.Fatalf("expected upstream quote error")
	}

	// 4. Historical backfill on Thursday (run never refreshed on Tue/Wed) -> settles W2 and W3 from daily bars!
	quotes.liveErr = nil
	quotes.dailyByCode = map[string][]Bar{
		"600519": {
			{Date: "2026-12-28", Open: 1495, High: 1500, Low: 1480, Close: 1498, Volume: 1e5, Amount: 2e9},
			{Date: "2026-12-29", Open: 1500, High: 1520, Low: 1495, Close: 1515, Volume: 1.5e5, Amount: 3e9},
			{Date: "2026-12-30", Open: 1518, High: 1530, Low: 1510, Close: 1525, Volume: 1.2e5, Amount: 2.2e9},
		},
	}
	out, err = RefreshTuesdayRun(ctx, 1, time.Date(2026, 12, 31, 10, 0, 0, 0, sh), lockFn, store, quotes)
	if err != nil {
		t.Fatalf("historical Thursday backfill failed: %v", err)
	}
	if out.MarketState != "historical_closed" || !out.Window2Frozen || !out.Window3Frozen || out.Window3Count != 1 || out.MatchedCount != 0 {
		t.Fatalf("unexpected historical backfill outcome: %+v", out)
	}

	// 5. Holiday Wednesday freezes Window 2 and returns immediately.
	holidayStore := &memTuesdayStore{
		state: &TuesdayRunState{
			ID:      2,
			TueDate: "2026-12-29",
			WedDate: "",
			MatchedPool: []map[string]any{
				{"code": "600519", "mon_amount": 2e9},
			},
			Window2Frozen: true,
			LastAsOfTime:  "15:00",
		},
	}
	out, err = RefreshTuesdayRun(ctx, 2, time.Date(2026, 12, 30, 10, 0, 0, 0, sh), lockFn, holidayStore, quotes)
	if err != nil || out.MarketState != "historical_closed" || !out.Window3Frozen || out.MatchedCount != 1 {
		t.Fatalf("unexpected holiday Wed outcome: %+v err=%v", out, err)
	}
}

func TestRefreshWednesdayRunAllPhasesAndLockFreeExternalIO(t *testing.T) {
	ctx := context.Background()
	sh := shanghaiLocFixed()
	var lockHeld atomic.Bool
	var runMu sync.Mutex
	lockFn := func(fn func() error) error {
		runMu.Lock()
		lockHeld.Store(true)
		defer func() {
			lockHeld.Store(false)
			runMu.Unlock()
		}()
		return fn()
	}

	if _, err := RefreshWednesdayRun(ctx, 99, time.Now(), lockFn, &memWednesdayStore{}, nil); !errors.Is(err, ErrWeeklyRunNotFound) {
		t.Fatalf("expected ErrWeeklyRunNotFound, got %v", err)
	}

	store := &memWednesdayStore{
		state: &WednesdayRunState{
			ID:      10,
			TueDate: "2026-12-29",
			WedDate: "2026-12-30",
			CandidatePool: []map[string]any{
				{"code": "600519", "name": "贵州茅台", "mon_amount": 2e9},
				{"code": "000001", "name": "平安银行", "mon_amount": 3e9},
			},
		},
	}
	quotes := &stubWeeklyQuotes{
		lockHeld:     &lockHeld,
		assertNoLock: true,
		liveQuotes: map[string]TuesdayLiveQuote{
			"600519": {Code: "600519", Price: 1520, ChangePct: 1.5, Amount: 3.5e9, Time: "20261229150000"},
			"000001": {Code: "000001", Price: 12.1, ChangePct: 0.4, Amount: 1.0e9, Time: "20261229150000"},
		},
		liveSource: "mock-live",
	}

	// 1. Pre-market (< 09:25 Tue)
	out, err := RefreshWednesdayRun(ctx, 10, time.Date(2026, 12, 29, 9, 10, 0, 0, sh), lockFn, store, quotes)
	if err != nil || out.MarketState != "pre_market" {
		t.Fatalf("expected pre_market, got %+v err=%v", out, err)
	}

	// 2. Tuesday close (15:05) freezes Window 2 with 600519.
	out, err = RefreshWednesdayRun(ctx, 10, time.Date(2026, 12, 29, 15, 5, 0, 0, sh), lockFn, store, quotes)
	if err != nil || out.MarketState != "tue_closed" || !out.Window2Frozen || out.TuesdayCount != 1 {
		t.Fatalf("expected tue_closed with 1 match, got %+v err=%v", out, err)
	}
	// Persist tue_amount on candidate row as DB UpdateWednesdayWindow2 would.
	store.state.CandidatePool[0]["tue_amount"] = 3.5e9

	// 3. Wednesday pre-market (08:50)
	out, err = RefreshWednesdayRun(ctx, 10, time.Date(2026, 12, 30, 8, 50, 0, 0, sh), lockFn, store, quotes)
	if err != nil || out.MarketState != "wed_pre_market" {
		t.Fatalf("expected wed_pre_market, got %+v err=%v", out, err)
	}

	// 4. Wednesday live close (15:05) settles Window 3 & Union.
	quotes.liveQuotes["600519"] = TuesdayLiveQuote{Code: "600519", Price: 1550, ChangePct: 2.0, Amount: 4.5e9, Time: "20261230150000"}
	out, err = RefreshWednesdayRun(ctx, 10, time.Date(2026, 12, 30, 15, 5, 0, 0, sh), lockFn, store, quotes)
	if err != nil || out.MarketState != "wed_closed" || !out.Window3Frozen || out.WednesdayCount != 1 || out.OverlapCount != 1 {
		t.Fatalf("expected wed_closed with W3=1 overlap=1, got %+v err=%v", out, err)
	}

	// 5. Subsequent refresh after freeze returns archived outcome directly.
	quotes.liveErr = errors.New("should not hit upstream when frozen")
	out, err = RefreshWednesdayRun(ctx, 10, time.Date(2026, 12, 31, 10, 0, 0, 0, sh), lockFn, store, quotes)
	if err != nil || out.MarketState != "historical_closed" || !out.Window3Frozen {
		t.Fatalf("expected historical_closed cached outcome, got %+v err=%v", out, err)
	}

	// 6. Holiday Wednesday after Tuesday settles union directly.
	holidayStore := &memWednesdayStore{
		state: &WednesdayRunState{
			ID:      11,
			TueDate: "2026-12-29",
			WedDate: "",
			CandidatePool: []map[string]any{
				{"code": "600519", "name": "贵州茅台", "mon_amount": 2e9},
			},
			TuesdayPool: []map[string]any{
				{"code": "600519", "name": "贵州茅台", "mon_amount": 2e9, "tue_amount": 3.5e9},
			},
			Window2Frozen: true,
		},
	}
	out, err = RefreshWednesdayRun(ctx, 11, time.Date(2026, 12, 30, 10, 0, 0, 0, sh), lockFn, holidayStore, quotes)
	if err != nil || out.MarketState != "historical_closed" || !out.Window3Frozen || out.OverlapCount != 1 {
		t.Fatalf("expected holiday Wed union=1, got %+v err=%v", out, err)
	}
}
