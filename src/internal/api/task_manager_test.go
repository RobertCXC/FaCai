package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/RobertCXC/FaCai/src/internal/config"
	"github.com/RobertCXC/FaCai/src/internal/market"
)

func TestQuoteConceptsConcurrentAndSharedMarketCache(t *testing.T) {
	var f10Calls atomic.Int64
	f10Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f10Calls.Add(1)
		code := r.URL.Query().Get("code")
		switch code {
		case "SH600519":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ssbk": []map[string]any{
					{"BOARD_NAME": "沪股通"},
					{"BOARD_NAME": "白酒概念"},
					{"BOARD_NAME": "超级品牌"},
				},
			})
		case "SZ000001":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ssbk": []map[string]any{},
			})
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer f10Srv.Close()

	mkt := market.NewClient(market.ClientOptions{
		Endpoints: market.Endpoints{EastmoneyF10URL: f10Srv.URL},
	})
	ts := httptest.NewServer(NewHandler(Options{
		Mode:    config.ModeServer,
		RootCtx: context.Background(),
		Market:  mkt,
	}))
	defer ts.Close()

	// Concurrent requests for overlapping codes (including different symbol formats & empty result code).
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := range 12 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			query := "600519.SH,000001.SZ"
			if idx%2 == 1 {
				query = "sh600519,000001"
			}
			resp, err := http.Get(ts.URL + "/api/quotes/concepts?codes=" + query)
			if err != nil {
				errs <- err
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				errs <- fmt.Errorf("unexpected status %d", resp.StatusCode)
				return
			}
			var body struct {
				Concepts map[string][]string `json:"concepts"`
			}
			if decErr := json.NewDecoder(resp.Body).Decode(&body); decErr != nil {
				errs <- decErr
				return
			}
			key := "600519.SH"
			if idx%2 == 1 {
				key = "sh600519"
			}
			if len(body.Concepts[key]) != 2 || body.Concepts[key][0] != "白酒概念" {
				errs <- fmt.Errorf("unexpected concepts for %s: %+v", key, body.Concepts)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	callsAfterHTTP := f10Calls.Load()
	// Both HTTP handler and direct market.Client.FetchCoreConcepts (used by screener/tuesday/wednesday)
	// must hit the shared market.Client conceptsCache for both positive and empty results.
	rawPos, err := mkt.FetchCoreConcepts(context.Background(), "600519", false)
	if err != nil || len(rawPos) != 3 {
		t.Fatalf("expected cached raw concepts for 600519, got %v err=%v", rawPos, err)
	}
	rawEmpty, err := mkt.FetchCoreConcepts(context.Background(), "000001", false)
	if err != nil || len(rawEmpty) != 0 {
		t.Fatalf("expected cached empty concepts for 000001, got %v err=%v", rawEmpty, err)
	}
	if f10Calls.Load() != callsAfterHTTP {
		t.Fatalf("expected shared cache hit with 0 extra upstream F10 calls, before=%d after=%d", callsAfterHTTP, f10Calls.Load())
	}
}

func TestTaskManagerPrunesFinishedTasks(t *testing.T) {
	tm := NewTaskManager(context.Background(), nil, nil, nil)
	tm.maxHistoryTasks = 5

	var ids []string
	tm.mu.Lock()
	for i := range 8 {
		e, err := tm.reserveTaskSlotLocked("ashare", fmt.Sprintf("strat_%d", i), false, []string{"stage2"}, func() {})
		if err != nil {
			tm.mu.Unlock()
			t.Fatalf("reserve %d: %v", i, err)
		}
		ids = append(ids, e.taskID)
		finishedAt := time.Date(2026, 12, 30, 10, 0, i, 0, time.UTC)
		e.status = taskStatusCompleted
		e.finishedAt = &finishedAt
		tm.activeTaskID = ""
		tm.pruneFinishedTasksLocked()
	}
	// Reserve one currently running task — must not be pruned and must not count against finished cap.
	running, err := tm.reserveTaskSlotLocked("ashare", "running_strat", false, []string{"stage2"}, func() {})
	if err != nil {
		tm.mu.Unlock()
		t.Fatalf("reserve running: %v", err)
	}
	totalStored := len(tm.tasks)
	tm.mu.Unlock()

	if totalStored != 6 {
		t.Fatalf("expected 5 finished + 1 running = 6 tasks, got %d", totalStored)
	}
	for i := range 3 {
		if got := tm.GetTask(ids[i]); got != nil {
			t.Fatalf("expected oldest task %d (%s) evicted, still present: %+v", i, ids[i], got)
		}
	}
	for i := 3; i < 8; i++ {
		if got := tm.GetTask(ids[i]); got == nil {
			t.Fatalf("expected recent finished task %d (%s) retained", i, ids[i])
		}
	}
	if active := tm.GetActiveTask(); active == nil || active.TaskID != running.taskID {
		t.Fatalf("expected running task retained as active, got %+v", active)
	}
}
