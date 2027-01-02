package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTTLCacheLifecycleAndConcurrency(t *testing.T) {
	now := time.Date(2026, 4, 20, 10, 0, 0, 0, shanghaiLoc)
	c := NewTTLCache[string, int](5 * time.Minute)
	c.nowFn = func() time.Time { return now }

	if _, ok := c.Get("missing"); ok {
		t.Fatal("expected miss on empty cache")
	}

	c.Set("a", 1)
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Fatalf("expected (1, true), got (%d, %v)", v, ok)
	}

	c.Set("a", 2)
	if v, ok := c.Get("a"); !ok || v != 2 {
		t.Fatalf("expected overwrite (2, true), got (%d, %v)", v, ok)
	}

	c.SetWithTTL("short", 9, 10*time.Second)
	now = now.Add(11 * time.Second)
	if _, ok := c.Get("short"); ok {
		t.Fatal("expected short entry to expire")
	}
	if v, ok := c.Get("a"); !ok || v != 2 {
		t.Fatalf("expected long entry to remain, got (%d, %v)", v, ok)
	}
	if c.Len() != 1 {
		t.Fatalf("expected Len()=1, got %d", c.Len())
	}

	c.Delete("a")
	if c.Len() != 0 {
		t.Fatalf("expected Len()=0 after Delete, got %d", c.Len())
	}

	c.Set("x", 10)
	c.Set("y", 20)
	c.Clear()
	if c.Len() != 0 {
		t.Fatalf("expected Len()=0 after Clear, got %d", c.Len())
	}

	// Concurrency smoke test (run with -race).
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				key := fmt.Sprintf("k-%d-%d", id, j%10)
				c.Set(key, j)
				_, _ = c.Get(key)
				if j%50 == 0 {
					c.Delete(key)
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestBoundedTTLCacheEvictionAndFetchCoreConceptsCache(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, shanghaiLoc)
	bc := NewBoundedTTLCache[string, int](time.Hour, 3)
	bc.nowFn = func() time.Time { return now }

	bc.SetWithTTL("expired_first", 1, 5*time.Minute)
	bc.Set("keep_a", 2)
	bc.Set("keep_b", 3)

	// Advance past expired_first TTL; inserting keep_c should prune expired_first rather than evicting keep_a.
	now = now.Add(6 * time.Minute)
	bc.Set("keep_c", 4)
	if _, ok := bc.Get("expired_first"); ok {
		t.Fatal("expected expired_first pruned")
	}
	if v, ok := bc.Get("keep_a"); !ok || v != 2 {
		t.Fatalf("expected keep_a preserved after pruning expired entry, got (%d,%v)", v, ok)
	}

	// Touch keep_a via Set so keep_b becomes oldest, then insert keep_d -> keep_b must be evicted.
	bc.Set("keep_a", 20)
	bc.Set("keep_d", 5)
	if bc.Len() != 3 {
		t.Fatalf("expected bounded Len()=3, got %d", bc.Len())
	}
	if _, ok := bc.Get("keep_b"); ok {
		t.Fatal("expected oldest entry keep_b evicted")
	}
	if v, ok := bc.Get("keep_a"); !ok || v != 20 {
		t.Fatalf("expected updated keep_a=20 retained, got (%d,%v)", v, ok)
	}

	// FetchCoreConcepts positive (24h TTL) & empty (10m TTL) caching + cancelled ctx isolation.
	var f10Calls atomic.Int64
	f10Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f10Calls.Add(1)
		switch r.URL.Query().Get("code") {
		case "SH600519":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ssbk": []map[string]any{{"BOARD_NAME": "白酒概念"}, {"BOARD_NAME": "超级品牌"}},
			})
		case "SZ000001":
			_ = json.NewEncoder(w).Encode(map[string]any{"ssbk": []any{}})
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer f10Srv.Close()

	client := newTestClient(Endpoints{EastmoneyF10URL: f10Srv.URL}, now, nil)
	client.nowFn = func() time.Time { return now }
	client.conceptsCache.nowFn = func() time.Time { return now }

	got1, err := client.FetchCoreConcepts(context.Background(), "600519.SH", false)
	if err != nil || len(got1) != 2 {
		t.Fatalf("unexpected concepts: %v err=%v", got1, err)
	}
	got1[0] = "mutated" // Mutating caller slice must not corrupt cache.

	got2, err := client.FetchCoreConcepts(context.Background(), "sh600519", false)
	if err != nil || len(got2) != 2 || got2[0] != "白酒概念" || f10Calls.Load() != 1 {
		t.Fatalf("expected cached concepts without extra call, got=%v calls=%d err=%v", got2, f10Calls.Load(), err)
	}

	// Empty result cached for 10m.
	empty1, err := client.FetchCoreConcepts(context.Background(), "000001", false)
	if err != nil || len(empty1) != 0 {
		t.Fatalf("expected empty slice, got %v err=%v", empty1, err)
	}
	if _, err := client.FetchCoreConcepts(context.Background(), "000001.SZ", false); err != nil || f10Calls.Load() != 2 {
		t.Fatalf("expected empty result cached within 10m, calls=%d err=%v", f10Calls.Load(), err)
	}

	// After 11m: empty expires (refetches), positive still hits 24h cache.
	now = now.Add(11 * time.Minute)
	if _, err := client.FetchCoreConcepts(context.Background(), "000001", false); err != nil || f10Calls.Load() != 3 {
		t.Fatalf("expected empty cache expired after 11m, calls=%d err=%v", f10Calls.Load(), err)
	}
	if _, err := client.FetchCoreConcepts(context.Background(), "600519", false); err != nil || f10Calls.Load() != 3 {
		t.Fatalf("expected positive cache still valid after 11m, calls=%d err=%v", f10Calls.Load(), err)
	}

	// After 24h: positive expires and refetches.
	now = now.Add(24 * time.Hour)
	if _, err := client.FetchCoreConcepts(context.Background(), "600519", false); err != nil || f10Calls.Load() != 4 {
		t.Fatalf("expected positive cache expired after 24h, calls=%d err=%v", f10Calls.Load(), err)
	}

	// Cancelled ctx returns ctx.Err() without hitting upstream.
	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.FetchCoreConcepts(cCtx, "300750", false); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if f10Calls.Load() != 4 {
		t.Fatalf("expected no upstream call on pre-cancelled ctx, calls=%d", f10Calls.Load())
	}
}

type memoryConceptsStore struct {
	data map[string]struct {
		concepts  []string
		fetchedAt time.Time
	}
}

func (m *memoryConceptsStore) GetStockConcepts(_ context.Context, code6 string) ([]string, time.Time, bool, error) {
	entry, ok := m.data[code6]
	if !ok {
		return nil, time.Time{}, false, nil
	}
	return cloneStringSlice(entry.concepts), entry.fetchedAt, true, nil
}

func (m *memoryConceptsStore) SaveStockConcepts(_ context.Context, code6 string, concepts []string, fetchedAt time.Time) error {
	if m.data == nil {
		m.data = make(map[string]struct {
			concepts  []string
			fetchedAt time.Time
		})
	}
	m.data[code6] = struct {
		concepts  []string
		fetchedAt time.Time
	}{
		concepts:  cloneStringSlice(concepts),
		fetchedAt: fetchedAt,
	}
	return nil
}

func TestFetchCoreConceptsPersistentStoreAcrossRestarts(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, shanghaiLoc)
	var f10Calls atomic.Int64
	var failUpstream atomic.Bool
	f10Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f10Calls.Add(1)
		if failUpstream.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ssbk": []map[string]any{{"BOARD_NAME": "白酒概念"}, {"BOARD_NAME": "超级品牌"}},
		})
	}))
	defer f10Srv.Close()

	store := &memoryConceptsStore{}
	c1 := NewClient(ClientOptions{
		Endpoints:          Endpoints{EastmoneyF10URL: f10Srv.URL},
		NowFn:              func() time.Time { return now },
		ConceptsStore:      store,
		ConceptsPersistTTL: 14 * 24 * time.Hour,
	})

	got1, err := c1.FetchCoreConcepts(context.Background(), "600519.SH", false)
	if err != nil || len(got1) != 2 || f10Calls.Load() != 1 {
		t.Fatalf("unexpected first fetch: got=%v calls=%d err=%v", got1, f10Calls.Load(), err)
	}

	// Simulate process restart: new Client with empty in-memory cache sharing the same store.
	now = now.Add(3 * 24 * time.Hour)
	c2 := NewClient(ClientOptions{
		Endpoints:          Endpoints{EastmoneyF10URL: f10Srv.URL},
		NowFn:              func() time.Time { return now },
		ConceptsStore:      store,
		ConceptsPersistTTL: 14 * 24 * time.Hour,
	})
	got2, err := c2.FetchCoreConcepts(context.Background(), "sh600519", false)
	if err != nil || len(got2) != 2 || got2[0] != "白酒概念" || f10Calls.Load() != 1 {
		t.Fatalf("expected persistent store hit without upstream call, got=%v calls=%d err=%v", got2, f10Calls.Load(), err)
	}

	// After 14d TTL expires: if upstream fails, do NOT overwrite persistent store with empty.
	now = now.Add(12 * 24 * time.Hour)
	failUpstream.Store(true)
	c3 := NewClient(ClientOptions{
		Endpoints:          Endpoints{EastmoneyF10URL: f10Srv.URL},
		NowFn:              func() time.Time { return now },
		ConceptsStore:      store,
		ConceptsPersistTTL: 14 * 24 * time.Hour,
	})
	got3, err := c3.FetchCoreConcepts(context.Background(), "600519", false)
	if err != nil || len(got3) != 0 || f10Calls.Load() != 2 {
		t.Fatalf("expected graceful empty degradation on expired+failing upstream, got=%v calls=%d err=%v", got3, f10Calls.Load(), err)
	}
	if len(store.data["600519"].concepts) != 2 {
		t.Fatalf("expected persistent store not overwritten with empty on upstream error, got=%v", store.data["600519"].concepts)
	}

	// When upstream recovers, fresh fetch updates persistent store.
	failUpstream.Store(false)
	now = now.Add(11 * time.Minute)
	got4, err := c3.FetchCoreConcepts(context.Background(), "600519", false)
	if err != nil || len(got4) != 2 || f10Calls.Load() != 3 {
		t.Fatalf("expected refetch after empty TTL, got=%v calls=%d err=%v", got4, f10Calls.Load(), err)
	}
}

func TestAShareDailyCacheRolloverAndTradingHours(t *testing.T) {
	dc := newAShareDailyCache[string, string]()
	// Monday 10:00 CST (trading hours)
	tradingTime := time.Date(2026, 4, 20, 10, 0, 0, 0, shanghaiLoc)
	if !IsAShareTradingNow(tradingTime) {
		t.Fatal("expected Monday 10:00 CST to be trading hours")
	}
	dc.Set("sh600519:320", "v1", tradingTime)
	if _, ok := dc.Get("sh600519:320", tradingTime); ok {
		t.Fatal("expected cache disabled during trading hours")
	}

	// Monday 16:00 CST (after close)
	afterClose := time.Date(2026, 4, 20, 16, 0, 0, 0, shanghaiLoc)
	if IsAShareTradingNow(afterClose) {
		t.Fatal("expected Monday 16:00 CST to be non-trading hours")
	}
	dc.Set("sh600519:320", "v1", afterClose)
	if v, ok := dc.Get("sh600519:320", afterClose); !ok || v != "v1" {
		t.Fatalf("expected cache hit after close, got (%q, %v)", v, ok)
	}

	// Tuesday 08:30 CST (next calendar day before open -> invalidated)
	nextDayPreOpen := time.Date(2026, 4, 21, 8, 30, 0, 0, shanghaiLoc)
	if _, ok := dc.Get("sh600519:320", nextDayPreOpen); ok {
		t.Fatal("expected cache invalidated across Asia/Shanghai calendar date rollover")
	}

	// Saturday 11:00 CST (weekend -> non-trading hours)
	weekend := time.Date(2026, 4, 25, 11, 0, 0, 0, shanghaiLoc)
	if IsAShareTradingNow(weekend) {
		t.Fatal("expected Saturday to be non-trading hours")
	}
	dc.Set("sh600519:320", "wk", weekend)
	if v, ok := dc.Get("sh600519:320", weekend); !ok || v != "wk" {
		t.Fatalf("expected cache hit on weekend, got (%q, %v)", v, ok)
	}
}

func TestFlexFloatAndFlexIntEdgeCases(t *testing.T) {
	type payload struct {
		F1 FlexFloat `json:"f1"`
		F2 FlexFloat `json:"f2"`
		F3 FlexFloat `json:"f3"`
		F4 FlexFloat `json:"f4"`
		F5 FlexFloat `json:"f5"`
		F6 FlexFloat `json:"f6"`
		F7 FlexFloat `json:"f7"`
		F8 FlexFloat `json:"f8"`
		I1 FlexInt   `json:"i1"`
		I2 FlexInt   `json:"i2"`
		I3 FlexInt   `json:"i3"`
		I4 FlexInt   `json:"i4"`
		I5 FlexInt   `json:"i5"`
		I6 FlexInt   `json:"i6"`
		I7 FlexInt   `json:"i7"`
	}
	raw := `{
		"f1": "-",
		"f2": "",
		"f3": null,
		"f4": "N/A",
		"f5": "123.45",
		"f6": 67,
		"f7": "NaN",
		"f8": [1, 2],
		"i1": "-",
		"i2": "",
		"i3": null,
		"i4": "N/A",
		"i5": "20200115",
		"i6": 42.9,
		"i7": {"bad": true}
	}`
	var p payload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatalf("unexpected unmarshal error: %v", err)
	}

	for name, f := range map[string]FlexFloat{"f1": p.F1, "f2": p.F2, "f3": p.F3, "f4": p.F4, "f7": p.F7, "f8": p.F8} {
		if f.Valid || f.Ptr() != nil {
			t.Errorf("%s expected invalid, got %+v", name, f)
		}
	}
	if !p.F5.Valid || p.F5.Float64() != 123.45 {
		t.Errorf("f5 expected 123.45, got %+v", p.F5)
	}
	if !p.F6.Valid || p.F6.Float64() != 67 {
		t.Errorf("f6 expected 67, got %+v", p.F6)
	}

	for name, iv := range map[string]FlexInt{"i1": p.I1, "i2": p.I2, "i3": p.I3, "i4": p.I4, "i7": p.I7} {
		if iv.Valid || iv.Ptr() != nil {
			t.Errorf("%s expected invalid, got %+v", name, iv)
		}
	}
	if !p.I5.Valid || p.I5.Int() != 20200115 {
		t.Errorf("i5 expected 20200115, got %+v", p.I5)
	}
	if !p.I6.Valid || p.I6.Int64() != 42 {
		t.Errorf("i6 expected 42, got %+v", p.I6)
	}

	// Marshaling invalid / NaN produces JSON null.
	b, err := json.Marshal(FlexFloat{Val: math.NaN(), Valid: true})
	if err != nil || string(b) != "null" {
		t.Fatalf("expected null for NaN FlexFloat, got %q err=%v", string(b), err)
	}
}

func newTestClient(ep Endpoints, now time.Time, fb HistoryFallback) *Client {
	return NewClient(ClientOptions{
		Endpoints:       ep,
		AShareTransport: http.DefaultTransport,
		USTransport:     http.DefaultTransport,
		USFallback:      fb,
		NowFn:           func() time.Time { return now },
		SleepFn:         func(context.Context, time.Duration) error { return nil },
	})
}

func TestAShareSnapshotsFallbackAndEarlyStop(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 4, 20, 16, 0, 0, 0, shanghaiLoc)

	// 1. Tencent early-stop vs full scan.
	var txPages atomic.Int32
	txServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		offset := r.URL.Query().Get("offset")
		txPages.Add(1)
		items := make([]map[string]any, 0, tencentRankPageSize)
		if offset == "0" {
			for i := 0; i < tencentRankPageSize; i++ {
				turnoverWan := 50000.0 - float64(i)*100.0 // ends at 30100 wan (3.01 yi)
				if i == tencentRankPageSize-1 {
					turnoverWan = 2000.0 // 0.20 yi -> triggers early stop if threshold > 0.20
				}
				items = append(items, map[string]any{
					"code":     fmt.Sprintf("sh60%04d", i),
					"name":     fmt.Sprintf("测试%d", i),
					"zxj":      "12.5",
					"zdf":      "2.1",
					"turnover": fmt.Sprintf("%.1f", turnoverWan),
					"volume":   "1000",
					"hsl":      "1.5",
					"zsz":      "100.0",
					"ltsz":     "80.0",
				})
			}
		} else {
			items = append(items, map[string]any{
				"code":     "sz000001",
				"name":     "*ST测试",
				"zxj":      "10.0",
				"zdf":      "-1.0",
				"turnover": "1000.0",
				"volume":   "500",
				"zsz":      "50.0",
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{"rank_list": items},
		})
	}))
	defer txServer.Close()

	c := newTestClient(Endpoints{TencentRankURL: txServer.URL}, now, nil)

	// Early-stop at 0.3 yi (3000 wan) -> only 1 page fetched.
	rows, src, err := c.FetchAShareSnapshots(ctx, AShareSnapshotOptions{
		Strategy:             "stage2",
		EarlyStopMinAmountYi: 0.3,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if src != "腾讯财经" || len(rows) != tencentRankPageSize || txPages.Load() != 1 {
		t.Fatalf("expected 1 page (early stop), got src=%q len=%d pages=%d", src, len(rows), txPages.Load())
	}

	// Full scan (EarlyStopMinAmountYi = 0) -> fetches 2nd page too.
	txPages.Store(0)
	rows, _, err = c.FetchAShareSnapshots(ctx, AShareSnapshotOptions{
		Strategy:             "stage2",
		EarlyStopMinAmountYi: 0,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if txPages.Load() < 2 || txPages.Load() > 7 || len(rows) != tencentRankPageSize+1 {
		t.Fatalf("expected wave scan including page 2 (201 rows), got len=%d pages=%d", len(rows), txPages.Load())
	}
	if !rows[len(rows)-1].IsST {
		t.Errorf("expected *ST stock to have IsST=true")
	}

	// 2. Tencent fail -> Eastmoney ok.
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failSrv.Close()

	emSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"diff": []map[string]any{
					{
						"f12": "688981",
						"f13": 1,
						"f14": "中芯国际",
						"f2":  "90.5",
						"f3":  "3.2",
						"f5":  "50000",
						"f6":  "450000000",
						"f8":  "2.5",
						"f20": 700000000000.0,
						"f21": 200000000000.0,
						"f24": -1.0,
						"f26": 20200716,
					},
				},
			},
		})
	}))
	defer emSrv.Close()

	c2 := newTestClient(Endpoints{
		TencentRankURL:    failSrv.URL,
		EastmoneyClistURL: emSrv.URL,
	}, now, nil)
	rows, src, err = c2.FetchAShareSnapshots(ctx, AShareSnapshotOptions{Strategy: "stage2", EarlyStopMinAmountYi: 0.3})
	if err != nil {
		t.Fatalf("expected Eastmoney fallback ok, got err=%v", err)
	}
	if src != "东方财富(备用)" || len(rows) != 1 || rows[0].Board != "科创板" || rows[0].Symbol != "688981.SH" {
		t.Fatalf("unexpected Eastmoney result: src=%q rows=%+v", src, rows)
	}

	// 3. Tencent fail + Eastmoney fail -> error.
	c3 := newTestClient(Endpoints{
		TencentRankURL:    failSrv.URL,
		EastmoneyClistURL: failSrv.URL,
	}, now, nil)
	if _, _, err := c3.FetchAShareSnapshots(ctx, AShareSnapshotOptions{Strategy: "stage2", EarlyStopMinAmountYi: 0.3}); err == nil {
		t.Fatalf("expected error when both Tencent and Eastmoney fail")
	}
}

func TestAShareDailyFallbackAndSTARNormalization(t *testing.T) {
	ctx := context.Background()
	afterClose := time.Date(2026, 4, 20, 16, 0, 0, 0, shanghaiLoc)

	txSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		param := r.URL.Query().Get("param")
		if strings.HasPrefix(param, "sh688981") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"sh688981": map[string]any{
						"qfqday": [][]any{
							// row[8] present (1234.5 万元 -> 12,345,000 元)
							{"2026-04-17", "50.0", "51.0", "52.0", "49.5", "240000", map[string]any{}, "1.2", "1234.5"},
							// row[8] missing -> STAR fallback uses close * volume (NOT * 100)
							{"2026-04-20", "51.0", "50.0", "52.0", "49.0", "100000"},
						},
					},
				},
			})
			return
		}
		if strings.HasPrefix(param, "sh600519") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"sh600519": map[string]any{
						"qfqday": [][]any{
							// row[8] missing -> mainboard fallback uses close * volume * 100
							{"2026-04-20", "1500.0", "1500.0", "1510.0", "1490.0", "1000"},
						},
					},
				},
			})
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer txSrv.Close()

	emSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"name": "宁德时代",
				"klines": []string{
					"2026-04-20,248.0,250.0,252.0,247.0,10000,250000000.0",
				},
			},
		})
	}))
	defer emSrv.Close()

	c := newTestClient(Endpoints{
		TencentKlineURL:   txSrv.URL,
		EastmoneyKlineURL: emSrv.URL,
	}, afterClose, nil)

	starBars, src, err := c.FetchAShareDaily(ctx, "688981.SH", 10, false)
	if err != nil {
		t.Fatalf("unexpected STAR error: %v", err)
	}
	if src != "tx" || len(starBars) != 2 {
		t.Fatalf("expected tx 2 bars, got src=%q len=%d", src, len(starBars))
	}
	if starBars[0].Amount != 12345000 {
		t.Errorf("STAR row[8] expected 12345000 yuan, got %v", starBars[0].Amount)
	}
	if starBars[1].Amount != 5000000 {
		t.Errorf("STAR fallback expected close*vol=5000000 yuan, got %v", starBars[1].Amount)
	}

	// Non-trading hours cache hit.
	_, src2, err := c.FetchAShareDaily(ctx, "688981", 10, false)
	if err != nil || src2 != "cache" {
		t.Fatalf("expected cache hit after close, got src=%q err=%v", src2, err)
	}

	// Mainboard fallback amount uses * 100.
	mbBars, _, err := c.FetchAShareDaily(ctx, "600519", 10, false)
	if err != nil || len(mbBars) != 1 {
		t.Fatalf("unexpected mainboard error: %v", err)
	}
	if mbBars[0].Amount != 150000000 {
		t.Errorf("mainboard fallback expected close*vol*100=150000000 yuan, got %v", mbBars[0].Amount)
	}

	// Tencent fail -> Eastmoney fallback.
	emBars, emSrc, err := c.FetchAShareDaily(ctx, "300750.SZ", 10, false)
	if err != nil || emSrc != "em" || len(emBars) != 1 {
		t.Fatalf("expected em fallback ok, got src=%q len=%d err=%v", emSrc, len(emBars), err)
	}
	if emBars[0].Amount != 250000000 {
		t.Errorf("Eastmoney amount mismatch: %v", emBars[0].Amount)
	}
}

type stubUSFallback struct {
	called atomic.Int32
	bars   []Bar
	err    error
}

func (s *stubUSFallback) FetchUSHistory(_ context.Context, _, _ string) ([]Bar, error) {
	s.called.Add(1)
	return s.bars, s.err
}

func TestUSSnapshotsYahooAdjustAndFallback(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 4, 20, 16, 0, 0, 0, newYorkLoc)

	// TradingView mock returning 1 blacklisted (AAPL) + 1 valid (CRWD).
	tvSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("invalid TV JSON payload: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"totalCount": 2,
			"data": []map[string]any{
				{
					"s": "NASDAQ:AAPL",
					"d": []any{"AAPL", "Apple Inc.", "NASDAQ", 200.0, 1.0, 5e7, 1.2, 3e12, 195.0, 190.0, 180.0, 175.0, 210.0, 160.0, 3.0, 8.0, 15.0, 20.0, "Electronic Technology", "Computer Processing Hardware"},
				},
				{
					"s": "NASDAQ:CRWD",
					"d": []any{"CRWD", "CrowdStrike Holdings", "NASDAQ", 350.0, 2.5, 3e6, 1.8, 8.5e10, 340.0, 320.0, 290.0, 270.0, 360.0, 210.0, 10.0, 25.0, 45.0, 60.0, "Technology Services", "Packaged Software"},
				},
			},
		})
	}))
	defer tvSrv.Close()

	// Yahoo v8 mock: returns adjclose ratio 0.5 for BRK-B, fails 500 for FAIL.
	yahooSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/FAIL") {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		ts := time.Date(2026, 4, 17, 16, 0, 0, 0, newYorkLoc).Unix()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"chart": map[string]any{
				"result": []map[string]any{
					{
						"meta": map[string]any{
							"symbol":               "BRK-B",
							"shortName":            "Berkshire Hathaway Inc.",
							"exchangeTimezoneName": "America/New_York",
							"regularMarketPrice":   410.0,
						},
						"timestamp": []int64{ts},
						"indicators": map[string]any{
							"quote": []map[string]any{
								{
									"open":   []float64{400.0},
									"high":   []float64{420.0},
									"low":    []float64{390.0},
									"close":  []float64{400.0},
									"volume": []float64{3000000},
								},
							},
							"adjclose": []map[string]any{
								{"adjclose": []float64{200.0}},
							},
						},
					},
				},
			},
		})
	}))
	defer yahooSrv.Close()

	fb := &stubUSFallback{
		bars: []Bar{{Date: "2026-04-17", Open: 10, High: 11, Low: 9, Close: 10.5, Volume: 1000}},
	}
	c := newTestClient(Endpoints{
		TradingViewScanURL: tvSrv.URL,
		YahooChartBaseURL:  yahooSrv.URL,
	}, now, fb)

	// Symbol normalization.
	tvTick, yfSym, err := NormalizeUSSymbol("NYSE:BRK-B.US")
	if err != nil || tvTick != "BRK.B" || yfSym != "BRK-B" {
		t.Fatalf("unexpected normalize result: %q %q err=%v", tvTick, yfSym, err)
	}

	// Raw declarative TradingView scan returns all matched rows without strategy blacklist filtering.
	snaps, src, err := c.ScanUSSnapshots(ctx, []USScanQuery{{SortBy: "Perf.6M", Limit: 30}})
	if err != nil || src != "TradingView" {
		t.Fatalf("unexpected TV error: src=%q err=%v", src, err)
	}
	if len(snaps) != 2 || snaps[0].Ticker != "AAPL" || snaps[1].Ticker != "CRWD" || snaps[1].Symbol != "CRWD.US" {
		t.Fatalf("expected raw TV snapshots [AAPL CRWD], got %+v", snaps)
	}

	// Yahoo adjclose auto-adjustment (ratio 0.5).
	bars, name, ySrc, err := c.FetchUSDaily(ctx, "BRK.B", "18mo")
	if err != nil || ySrc != "yahoo_v8" || name != "Berkshire Hathaway Inc." {
		t.Fatalf("unexpected Yahoo result: name=%q src=%q err=%v", name, ySrc, err)
	}
	if len(bars) != 1 || bars[0].Open != 200 || bars[0].High != 210 || bars[0].Low != 195 || bars[0].Close != 200 {
		t.Fatalf("expected adjclose ratio 0.5 applied, got %+v", bars)
	}

	// Yahoo error triggers HistoryFallback.
	fbBars, _, fbSrc, err := c.FetchUSDaily(ctx, "FAIL", "18mo")
	if err != nil || fbSrc != "fallback" || fb.called.Load() != 1 || len(fbBars) != 1 {
		t.Fatalf("expected fallback invoked once, got src=%q called=%d err=%v", fbSrc, fb.called.Load(), err)
	}

	// Batch download.
	batch, failed, err := c.FetchUSDailyBatch(ctx, []string{"BRK-B", "FAIL", "BRK-B"}, "18mo", 4)
	if err != nil || failed != 0 || len(batch) != 2 {
		t.Fatalf("expected batch 2 ok / 0 fail, got len=%d failed=%d err=%v", len(batch), failed, err)
	}
}

func TestLookupStockCachingAndValidation(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 4, 20, 16, 0, 0, 0, shanghaiLoc)

	var cnHits, usHits atomic.Int32
	txSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cnHits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"sh600519": map[string]any{
					"qfqday": [][]any{{"2026-04-20", "1500", "1505", "1510", "1495", "1000"}},
					"qt": map[string]any{
						"sh600519": []any{"1", "贵州茅台", "600519", "1505.00"},
					},
				},
			},
		})
	}))
	defer txSrv.Close()

	yahooSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		usHits.Add(1)
		if strings.HasSuffix(r.URL.Path, "/NOPE") {
			_ = json.NewEncoder(w).Encode(map[string]any{"chart": map[string]any{"result": []any{}}})
			return
		}
		ts := time.Date(2026, 4, 17, 16, 0, 0, 0, newYorkLoc).Unix()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"chart": map[string]any{
				"result": []map[string]any{
					{
						"meta":       map[string]any{"shortName": "NVIDIA Corp.", "regularMarketPrice": 120.0},
						"timestamp":  []int64{ts},
						"indicators": map[string]any{"quote": []map[string]any{{"open": []float64{118}, "high": []float64{121}, "low": []float64{117}, "close": []float64{120}, "volume": []float64{1000}}}},
					},
				},
			},
		})
	}))
	defer yahooSrv.Close()

	tvSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
	}))
	defer tvSrv.Close()

	c := newTestClient(Endpoints{
		TencentKlineURL:    txSrv.URL,
		YahooChartBaseURL:  yahooSrv.URL,
		TradingViewScanURL: tvSrv.URL,
	}, now, nil)

	// Invalid market rejected cleanly.
	if _, err := c.LookupStock(ctx, "CN", "600519"); err == nil {
		t.Fatal("expected invalid market 'CN' to be rejected")
	}

	// A-share lookup + cache hit.
	res1, err := c.LookupStock(ctx, MarketAShare, "600519")
	if err != nil {
		t.Fatalf("unexpected ashare lookup error: %v", err)
	}
	res2, err := c.LookupStock(ctx, MarketAShare, "sh600519")
	if err != nil {
		t.Fatalf("unexpected cached ashare lookup error: %v", err)
	}
	if res1.Symbol != "600519.SH" || res1.Name != "贵州茅台" || res1.EastmoneyURL != "https://quote.eastmoney.com/sh600519.html" {
		t.Fatalf("unexpected ashare lookup payload: %+v", res1)
	}
	if res2.Name != "贵州茅台" || cnHits.Load() != 1 {
		t.Fatalf("expected 1 upstream call due to cache, got hits=%d", cnHits.Load())
	}

	// US lookup + cache hit.
	u1, err := c.LookupStock(ctx, MarketUS, "nvda.us")
	if err != nil || u1.Symbol != "NVDA.US" || u1.Name != "NVIDIA Corp." || u1.Source != "Yahoo Finance" {
		t.Fatalf("unexpected US lookup: %+v err=%v", u1, err)
	}
	if _, err := c.LookupStock(ctx, MarketUS, "NVDA"); err != nil || usHits.Load() != 1 {
		t.Fatalf("expected 1 US Yahoo hit due to cache, got hits=%d err=%v", usHits.Load(), err)
	}

	// Not found returns ErrStockNotFound.
	if _, err := c.LookupStock(ctx, MarketUS, "NOPE"); !errors.Is(err, ErrStockNotFound) {
		t.Fatalf("expected ErrStockNotFound, got %v", err)
	}
}

func TestGetKlineDailyWeeklyMAsAndCache(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 4, 20, 16, 0, 0, 0, shanghaiLoc)

	// Build 60 consecutive weekdays of bars starting 2026-01-05 (Monday).
	// Use distinct amounts on the last week so weekly LatestAmount proves it takes
	// the last daily bar's amount rather than the weekly sum.
	var rawRows [][]any
	d := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	price := 100.0
	for len(rawRows) < 60 {
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			amtWan := "1000.0"
			if len(rawRows) == 59 {
				amtWan = "2345.6"
			}
			rawRows = append(rawRows, []any{
				d.Format("2006-01-02"),
				fmt.Sprintf("%.2f", price),
				fmt.Sprintf("%.2f", price+1.0),
				fmt.Sprintf("%.2f", price+2.0),
				fmt.Sprintf("%.2f", price-1.0),
				"1000",
				map[string]any{},
				"1.0",
				amtWan,
			})
			price += 1.0
		}
		d = d.AddDate(0, 0, 1)
	}

	var hits atomic.Int32
	txSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"sh600519": map[string]any{"qfqday": rawRows},
			},
		})
	}))
	defer txSrv.Close()

	c := newTestClient(Endpoints{TencentKlineURL: txSrv.URL}, now, nil)

	daily, err := c.GetKline(ctx, MarketAShare, "600519", "daily")
	if err != nil {
		t.Fatalf("unexpected daily kline error: %v", err)
	}
	if len(daily.Candles) != 60 {
		t.Fatalf("expected 60 daily candles, got %d", len(daily.Candles))
	}
	if len(daily.MA["ma5"]) != 56 || len(daily.MA["ma50"]) != 11 {
		t.Fatalf("unexpected MA lengths: ma5=%d ma50=%d", len(daily.MA["ma5"]), len(daily.MA["ma50"]))
	}
	// Empty MA200 must be non-nil slice [].
	if daily.MA["ma200"] == nil || len(daily.MA["ma200"]) != 0 {
		t.Fatalf("expected non-nil empty ma200 slice, got %#v", daily.MA["ma200"])
	}
	if daily.LatestClose == nil || *daily.LatestClose != 160.0 {
		t.Fatalf("expected latest_close=160.0, got %v", daily.LatestClose)
	}
	const wantLatestAmt = 23456000.0
	if daily.LatestAmount == nil || *daily.LatestAmount != wantLatestAmt {
		t.Fatalf("expected daily latest_amount=%v, got %v", wantLatestAmt, daily.LatestAmount)
	}
	// StopLoss7Pct is a strategy rule computed by screener/api rather than market.GetKline.
	if daily.StopLoss7Pct != nil {
		t.Fatalf("expected market.GetKline StopLoss7Pct=nil, got %v", *daily.StopLoss7Pct)
	}

	// Second call hits klineCache and returns an independent clone.
	cachedDaily, err := c.GetKline(ctx, MarketAShare, "600519", "daily")
	if err != nil || hits.Load() != 1 {
		t.Fatalf("expected kline cache hit, got hits=%d err=%v", hits.Load(), err)
	}
	if cachedDaily.LatestAmount == nil || *cachedDaily.LatestAmount != wantLatestAmt {
		t.Fatalf("expected cached daily latest_amount=%v, got %v", wantLatestAmt, cachedDaily.LatestAmount)
	}
	*cachedDaily.LatestAmount = 1
	cachedDailyAgain, err := c.GetKline(ctx, MarketAShare, "600519", "daily")
	if err != nil || cachedDailyAgain.LatestAmount == nil || *cachedDailyAgain.LatestAmount != wantLatestAmt {
		t.Fatalf("expected cloneKlineData to isolate cached latest_amount=%v, got %v", wantLatestAmt, cachedDailyAgain.LatestAmount)
	}

	// Weekly resampling: 60 weekdays == 12 exact W-FRI weeks.
	weekly, err := c.GetKline(ctx, MarketAShare, "600519", "weekly")
	if err != nil {
		t.Fatalf("unexpected weekly kline error: %v", err)
	}
	if len(weekly.Candles) != 12 {
		t.Fatalf("expected 12 weekly candles, got %d", len(weekly.Candles))
	}
	if weekly.LatestAmount == nil || *weekly.LatestAmount != wantLatestAmt {
		t.Fatalf("expected weekly latest_amount=%v (last daily bar), got %v", wantLatestAmt, weekly.LatestAmount)
	}
	if len(weekly.MA["ma5"]) != 8 || len(weekly.MA["ma10"]) != 3 {
		t.Fatalf("unexpected weekly MA lengths: ma5=%d ma10=%d", len(weekly.MA["ma5"]), len(weekly.MA["ma10"]))
	}
	if weekly.MA["ma40"] == nil || len(weekly.MA["ma40"]) != 0 {
		t.Fatalf("expected non-nil empty weekly ma40 slice, got %#v", weekly.MA["ma40"])
	}
}

func TestBuildKlineDataLatestAmountGuards(t *testing.T) {
	bars := []Bar{
		{Date: "2026-04-17", Open: 10, High: 11, Low: 9, Close: 10.5, Volume: 1000, Amount: 12345678.9},
		{Date: "2026-04-20", Open: 10.5, High: 11.5, Low: 10, Close: 11, Volume: 2000, Amount: 0},
	}

	// Latest daily bar has Amount == 0 -> LatestAmount must be nil and omitted from JSON.
	zeroData := buildKlineData(MarketAShare, "600519", "daily", "test", bars)
	if zeroData.LatestAmount != nil {
		t.Fatalf("expected nil LatestAmount when last bar amount=0, got %v", *zeroData.LatestAmount)
	}
	rawZero, err := json.Marshal(zeroData)
	if err != nil {
		t.Fatalf("marshal zeroData: %v", err)
	}
	if strings.Contains(string(rawZero), "latest_amount") {
		t.Fatalf("expected latest_amount omitted from JSON, got %s", string(rawZero))
	}

	// US market -> LatestAmount must be nil even when bar Amount > 0.
	usBars := []Bar{
		{Date: "2026-04-20", Open: 100, High: 102, Low: 99, Close: 101, Volume: 5000, Amount: 505000},
	}
	usData := buildKlineData(MarketUS, "AAPL", "daily", "test", usBars)
	if usData.LatestAmount != nil {
		t.Fatalf("expected nil LatestAmount for US market, got %v", *usData.LatestAmount)
	}
	rawUS, err := json.Marshal(usData)
	if err != nil {
		t.Fatalf("marshal usData: %v", err)
	}
	if strings.Contains(string(rawUS), "latest_amount") {
		t.Fatalf("expected latest_amount omitted for US market, got %s", string(rawUS))
	}
}

func TestGetTradingDays(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 4, 20, 16, 0, 0, 0, shanghaiLoc)

	txSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Query().Get("param"), "sh000001") {
			t.Errorf("expected sh000001 benchmark, got %s", r.URL.Query().Get("param"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"sh000001": map[string]any{
					"qfqday": [][]any{
						{"2026-04-15", "3000", "3010", "3020", "2990", "1000"},
						{"2026-04-16", "3010", "3020", "3030", "3000", "1000"},
						{"2026-04-17", "3020", "3030", "3040", "3010", "1000"},
						{"2026-04-20", "3030", "3040", "3050", "3020", "1000"},
					},
				},
			},
		})
	}))
	defer txSrv.Close()

	yahooSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/SPY") {
			t.Errorf("expected SPY benchmark, got %s", r.URL.Path)
		}
		t1 := time.Date(2026, 4, 15, 16, 0, 0, 0, newYorkLoc).Unix()
		t2 := time.Date(2026, 4, 16, 16, 0, 0, 0, newYorkLoc).Unix()
		t3 := time.Date(2026, 4, 17, 16, 0, 0, 0, newYorkLoc).Unix()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"chart": map[string]any{
				"result": []map[string]any{
					{
						"meta":      map[string]any{"shortName": "SPDR S&P 500", "exchangeTimezoneName": "America/New_York"},
						"timestamp": []int64{t1, t2, t3},
						"indicators": map[string]any{
							"quote": []map[string]any{
								{
									"open":   []float64{500, 501, 502},
									"high":   []float64{505, 506, 507},
									"low":    []float64{499, 500, 501},
									"close":  []float64{502, 503, 504},
									"volume": []float64{1e7, 1e7, 1e7},
								},
							},
						},
					},
				},
			},
		})
	}))
	defer yahooSrv.Close()

	c := newTestClient(Endpoints{
		TencentKlineURL:   txSrv.URL,
		YahooChartBaseURL: yahooSrv.URL,
	}, now, nil)

	cnDays, err := c.GetTradingDays(ctx, MarketAShare, 2)
	if err != nil {
		t.Fatalf("unexpected ashare calendar error: %v", err)
	}
	if len(cnDays) != 2 || cnDays[0] != "2026-04-17" || cnDays[1] != "2026-04-20" {
		t.Fatalf("unexpected ashare trading days: %v", cnDays)
	}

	usDays, err := c.GetTradingDays(ctx, MarketUS, 2)
	if err != nil {
		t.Fatalf("unexpected us calendar error: %v", err)
	}
	if len(usDays) != 2 || usDays[0] != "2026-04-16" || usDays[1] != "2026-04-17" {
		t.Fatalf("unexpected us trading days: %v", usDays)
	}

	// Slicing a different windowDays on the same day must hit calendarCache without extra HTTP calls.
	cnDays3, err := c.GetTradingDays(ctx, MarketAShare, 3)
	if err != nil {
		t.Fatalf("unexpected ashare 3-day slice error: %v", err)
	}
	if len(cnDays3) != 3 || cnDays3[0] != "2026-04-16" || cnDays3[2] != "2026-04-20" {
		t.Fatalf("unexpected ashare 3-day slice: %v", cnDays3)
	}
}

func TestFetchLiveQuotesTencentAndEastmoneyFallback(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 4, 20, 14, 0, 0, 0, shanghaiLoc)

	// Build a valid 38+ field Tencent quote line containing a GBK 2-byte sequence with 0x7E ('~') trail byte in the name.
	fields := make([]string, 40)
	fields[0] = "1"
	fields[1] = string([]byte{0x81, 0x7E, 'A'}) // fake GBK char whose trail byte is '~'
	fields[2] = "600519"
	fields[3] = "1500.50"
	fields[4] = "1490.00"
	fields[5] = "1495.00"
	fields[6] = "12345"
	fields[30] = "20260420140000"
	fields[32] = "0.70"
	fields[33] = "1510.00"
	fields[34] = "1488.00"
	fields[35] = "1500.50/12345/1850123456"
	fields[37] = "185012"
	txBody := append([]byte(`v_sh600519="`), []byte(strings.Join(fields, "~"))...)
	txBody = append(txBody, []byte(`";`)...)

	txSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(txBody)
	}))
	defer txSrv.Close()

	c := newTestClient(Endpoints{TencentQuoteURL: txSrv.URL + "?q="}, now, nil)
	quotes, err := c.FetchLiveQuotes(ctx, []string{"600519.SH"})
	if err != nil {
		t.Fatalf("unexpected Tencent live quote error: %v", err)
	}
	if len(quotes) != 1 {
		t.Fatalf("expected 1 quote, got %d", len(quotes))
	}
	q := quotes[0]
	if q.Code != "600519" || q.Price != 1500.50 || q.PrevClose != 1490.00 || q.ChangePct != 0.70 ||
		q.Amount != 1850123456 || q.High != 1510.00 || q.Low != 1488.00 || q.Open != 1495.00 ||
		q.Volume != 12345 || q.Time != "20260420140000" || q.Source != "腾讯实时" {
		t.Fatalf("unexpected Tencent quote parsed: %+v", q)
	}

	// Tencent fail -> Eastmoney fallback.
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer failSrv.Close()

	emSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"diff": []map[string]any{
					{
						"f12": "000001",
						"f2":  11.25,
						"f18": 11.10,
						"f3":  1.35,
						"f6":  987654321.0,
						"f15": 11.30,
						"f16": 11.05,
						"f17": 11.12,
						"f5":  880000.0,
					},
				},
			},
		})
	}))
	defer emSrv.Close()

	c2 := newTestClient(Endpoints{
		TencentQuoteURL:   failSrv.URL + "?q=",
		EastmoneyUlistURL: emSrv.URL,
	}, now, nil)
	quotes, err = c2.FetchLiveQuotes(ctx, []string{"sz000001"})
	if err != nil {
		t.Fatalf("unexpected Eastmoney fallback error: %v", err)
	}
	if len(quotes) != 1 || quotes[0].Code != "000001" || quotes[0].Source != "东财实时" || quotes[0].Amount != 987654321 {
		t.Fatalf("unexpected Eastmoney quote: %+v", quotes)
	}

	// Lite mode omits extra Eastmoney fields and backfills only missing codes when Tencent partially fails.
	var seenEMFields string
	var seenEMSecids []string
	partialTxSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawQ := r.URL.RawQuery
		if strings.Contains(rawQ, "sh600000") {
			var sb strings.Builder
			for i := 0; i < 60; i++ {
				code := fmt.Sprintf("600%03d", i)
				f := make([]string, 40)
				f[2] = code
				f[3] = "10.50"
				f[32] = "1.20"
				f[35] = "10.50/1000/1050000"
				fmt.Fprintf(&sb, `v_sh%s="%s";`, code, strings.Join(f, "~"))
			}
			_, _ = w.Write([]byte(sb.String()))
			return
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer partialTxSrv.Close()

	liteEM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenEMFields = r.URL.Query().Get("fields")
		seenEMSecids = append(seenEMSecids, r.URL.Query().Get("secids"))
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"diff": []map[string]any{
					{"f12": "000001", "f2": 12.34, "f3": 2.5, "f6": 555666777.0},
				},
			},
		})
	}))
	defer liteEM.Close()

	codes := make([]string, 0, 61)
	for i := 0; i < 60; i++ {
		codes = append(codes, fmt.Sprintf("600%03d", i))
	}
	codes = append(codes, "000001") // falls into batch #2 which fails on Tencent

	c3 := newTestClient(Endpoints{
		TencentQuoteURL:   partialTxSrv.URL + "?q=",
		EastmoneyUlistURL: liteEM.URL,
	}, now, nil)
	quotes, err = c3.FetchLiveQuotesWithOptions(ctx, codes, LiveQuoteOptions{Lite: true})
	if err != nil {
		t.Fatalf("unexpected partial fallback error: %v", err)
	}
	if seenEMFields != "f12,f2,f3,f6" {
		t.Fatalf("expected lite Eastmoney fields f12,f2,f3,f6, got %q", seenEMFields)
	}
	if len(seenEMSecids) != 1 || seenEMSecids[0] != "0.000001" {
		t.Fatalf("expected Eastmoney backfill only for missing 0.000001, got %v", seenEMSecids)
	}
	if len(quotes) != 61 || quotes[0].Code != "600000" || quotes[60].Code != "000001" || quotes[60].Amount != 555666777 {
		t.Fatalf("unexpected merged partial quotes: len=%d first=%+v last=%+v", len(quotes), quotes[0], quotes[len(quotes)-1])
	}
}

func TestFetchLiveQuotesSuspendedVsUpstreamError(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 4, 20, 14, 0, 0, 0, shanghaiLoc)

	// 1. All-suspended Tencent response (valid 38+ fields with price=0) returns empty slice, no error, and no Eastmoney fallback.
	emCalled := false
	emShouldNotRun := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		emCalled = true
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer emShouldNotRun.Close()

	suspFields := make([]string, 40)
	suspFields[0] = "1"
	suspFields[1] = "停牌股"
	suspFields[2] = "600519"
	suspFields[3] = "0.00"
	suspFields[4] = "1500.00"
	suspTx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `v_sh600519="%s";`, strings.Join(suspFields, "~"))
	}))
	defer suspTx.Close()

	c1 := newTestClient(Endpoints{
		TencentQuoteURL:   suspTx.URL + "?q=",
		EastmoneyUlistURL: emShouldNotRun.URL,
	}, now, nil)
	quotes, err := c1.FetchLiveQuotes(ctx, []string{"600519"})
	if err != nil {
		t.Fatalf("expected nil error for suspended batch, got %v", err)
	}
	if len(quotes) != 0 || emCalled {
		t.Fatalf("expected empty quotes without Eastmoney fallback, got len=%d emCalled=%v", len(quotes), emCalled)
	}

	// 2. Tencent HTTP 502 -> Eastmoney all-suspended ("-") returns empty slice, no error.
	failTx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer failTx.Close()

	suspEM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"diff": []map[string]any{
					{"f12": "600519", "f2": "-"},
				},
			},
		})
	}))
	defer suspEM.Close()

	c2 := newTestClient(Endpoints{
		TencentQuoteURL:   failTx.URL + "?q=",
		EastmoneyUlistURL: suspEM.URL,
	}, now, nil)
	quotes, err = c2.FetchLiveQuotes(ctx, []string{"600519"})
	if err != nil {
		t.Fatalf("expected nil error for suspended Eastmoney batch, got %v", err)
	}
	if len(quotes) != 0 {
		t.Fatalf("expected 0 quotes, got %d", len(quotes))
	}

	// 3. Empty/unrecognized body on both upstreams still returns an error.
	emptySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":null}`))
	}))
	defer emptySrv.Close()

	c3 := newTestClient(Endpoints{
		TencentQuoteURL:   emptySrv.URL + "?q=",
		EastmoneyUlistURL: emptySrv.URL,
	}, now, nil)
	if _, err := c3.FetchLiveQuotes(ctx, []string{"600519"}); err == nil {
		t.Fatal("expected error when both upstreams return empty/null payloads")
	}
}

func TestFetchAShareIndexDaily(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, shanghaiLoc)

	var lastTxParam string
	txSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastTxParam = r.URL.Query().Get("param")
		sym := strings.Split(lastTxParam, ",")[0]
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				sym: map[string]any{
					"day": [][]any{
						{"2026-12-24", "3300", "3320", "3330", "3295", "100000"},
						{"2026-12-25", "3320", "3350", "3360", "3310", "110000"},
					},
				},
			},
		})
	}))
	defer txSrv.Close()

	var lastEMSecID string
	emSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastEMSecID = r.URL.Query().Get("secid")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"name":   "上证指数",
				"klines": []string{"2026-12-25,3320,3350,3360,3310,110000,450000000000"},
			},
		})
	}))
	defer emSrv.Close()

	c := newTestClient(Endpoints{
		TencentKlineURL:   txSrv.URL,
		EastmoneyKlineURL: emSrv.URL,
	}, now, nil)

	// sh000001 (SSE Composite) must NOT be rejected by stock exchange validation for 000001.SZ.
	bars, src, err := c.FetchAShareIndexDaily(ctx, "sh000001", 40, false)
	if err != nil {
		t.Fatalf("FetchAShareIndexDaily(sh000001) failed: %v", err)
	}
	if src != "tx" || len(bars) != 2 || !strings.HasPrefix(lastTxParam, "sh000001,") {
		t.Fatalf("unexpected tx index result: src=%s len=%d param=%s", src, len(bars), lastTxParam)
	}

	// Suffix form 000001.SH also maps to sh000001 and reuses the 40-day cache entry for 20 days.
	bars, src, err = c.FetchAShareIndexDaily(ctx, "000001.SH", 20, false)
	if err != nil {
		t.Fatalf("FetchAShareIndexDaily(000001.SH) failed: %v", err)
	}
	if src != "cache" || len(bars) != 2 || !strings.HasPrefix(lastTxParam, "sh000001,") {
		t.Fatalf("unexpected suffix index cache result: src=%s len=%d param=%s", src, len(bars), lastTxParam)
	}

	// SZ index works too.
	bars, src, err = c.FetchAShareIndexDaily(ctx, "sz399001", 40, false)
	if err != nil {
		t.Fatalf("FetchAShareIndexDaily(sz399001) failed: %v", err)
	}
	if src != "tx" || len(bars) != 2 || !strings.HasPrefix(lastTxParam, "sz399001,") {
		t.Fatalf("unexpected sz index result: src=%s len=%d param=%s", src, len(bars), lastTxParam)
	}

	// Eastmoney fallback uses secid 1.000001 for sh000001.
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	defer failSrv.Close()
	cFallback := newTestClient(Endpoints{
		TencentKlineURL:   failSrv.URL,
		EastmoneyKlineURL: emSrv.URL,
	}, now, nil)
	bars, src, err = cFallback.FetchAShareIndexDaily(ctx, "sh000001", 40, false)
	if err != nil {
		t.Fatalf("Eastmoney fallback failed: %v", err)
	}
	if src != "em" || len(bars) != 1 || lastEMSecID != "1.000001" {
		t.Fatalf("unexpected em fallback result: src=%s len=%d secid=%s", src, len(bars), lastEMSecID)
	}

	// Bare 000001 without exchange prefix/suffix must be rejected to avoid stock/index ambiguity.
	for _, bad := range []string{"", "000001", "BAD"} {
		if _, _, err := c.FetchAShareIndexDaily(ctx, bad, 40, false); err == nil {
			t.Fatalf("expected error for invalid index code %q", bad)
		}
	}
}

func TestScanUSSnapshotsConcurrentDeduplication(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 4, 20, 16, 0, 0, 0, shanghaiLoc)

	var (
		mu         sync.Mutex
		seenRanges [][]int
	)
	tvSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Range []int `json:"range"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		seenRanges = append(seenRanges, payload.Range)
		mu.Unlock()
		data := make([]map[string]any, 0, 5)
		for i := range 5 {
			sym := fmt.Sprintf("STK%d", i+1)
			row := make([]any, len(tvColumns))
			row[0] = sym
			row[1] = sym + " Inc."
			row[2] = "NASDAQ"
			row[3] = 50.0
			row[4] = 1.0
			data = append(data, map[string]any{"s": "NASDAQ:" + sym, "d": row})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"totalCount": 100, "data": data})
	}))
	defer tvSrv.Close()

	c := newTestClient(Endpoints{TradingViewScanURL: tvSrv.URL}, now, nil)

	snaps, _, err := c.ScanUSSnapshots(ctx, []USScanQuery{{SortBy: "Perf.3M", Limit: 300}})
	if err != nil {
		t.Fatalf("ScanUSSnapshots single failed: %v", err)
	}
	if len(snaps) != 5 {
		t.Fatalf("expected all 5 raw candidates preserved, got %d", len(snaps))
	}
	if len(seenRanges) != 1 || seenRanges[0][1] != 300 {
		t.Fatalf("expected TradingView range [0, 300], got %v", seenRanges)
	}

	mu.Lock()
	seenRanges = nil
	mu.Unlock()
	snaps, _, err = c.ScanUSSnapshots(ctx, []USScanQuery{
		{SortBy: "change", Limit: 120},
		{SortBy: "Perf.1M", Limit: 200},
	})
	if err != nil {
		t.Fatalf("ScanUSSnapshots multi failed: %v", err)
	}
	if len(snaps) != 5 {
		t.Fatalf("expected 5 deduplicated candidates for multi-query scan, got %d", len(snaps))
	}
	gotLimits := []int{seenRanges[0][1], seenRanges[1][1]}
	if gotLimits[0] > gotLimits[1] {
		gotLimits[0], gotLimits[1] = gotLimits[1], gotLimits[0]
	}
	if len(seenRanges) != 2 || gotLimits[0] != 120 || gotLimits[1] != 200 {
		t.Fatalf("expected ranges [0,120] and [0,200], got %v", seenRanges)
	}
}

func TestAShareDailyCacheDownwardSlice(t *testing.T) {
	ctx := context.Background()
	afterClose := time.Date(2026, 4, 20, 16, 0, 0, 0, shanghaiLoc)

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		rows := make([][]any, 0, 420)
		base := time.Date(2025, 1, 1, 0, 0, 0, 0, shanghaiLoc)
		for i := range 420 {
			d := base.AddDate(0, 0, i).Format("2006-01-02")
			rows = append(rows, []any{d, "10.0", "10.5", "11.0", "9.8", "1000", map[string]any{}, "1.0", "105.0"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"sh600519": map[string]any{"qfqday": rows},
			},
		})
	}))
	defer srv.Close()

	c := newTestClient(Endpoints{TencentKlineURL: srv.URL}, afterClose, nil)

	b420, src, err := c.FetchAShareDaily(ctx, "600519", 420, false)
	if err != nil || src != "tx" || len(b420) != 420 {
		t.Fatalf("initial 420 fetch failed: len=%d src=%q err=%v", len(b420), src, err)
	}
	b280, src, err := c.FetchAShareDaily(ctx, "600519", 280, false)
	if err != nil || src != "cache" || len(b280) != 280 {
		t.Fatalf("expected 280 served from cache: len=%d src=%q err=%v", len(b280), src, err)
	}
	if b280[len(b280)-1].Date != b420[len(b420)-1].Date {
		t.Fatalf("sliced tail date mismatch: %s vs %s", b280[len(b280)-1].Date, b420[len(b420)-1].Date)
	}
	b12, src, err := c.FetchAShareDaily(ctx, "600519", 12, false)
	if err != nil || src != "cache" || len(b12) != 12 {
		t.Fatalf("expected 12 served from cache: len=%d src=%q err=%v", len(b12), src, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected only 1 HTTP call, got %d", hits.Load())
	}
}

func TestUSDailyCacheDownwardSlice(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 4, 20, 16, 0, 0, 0, newYorkLoc)

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		n := 500
		ts := make([]int64, n)
		o := make([]float64, n)
		h := make([]float64, n)
		l := make([]float64, n)
		cl := make([]float64, n)
		v := make([]float64, n)
		base := time.Date(2024, 6, 1, 16, 0, 0, 0, newYorkLoc)
		for i := range n {
			ts[i] = base.AddDate(0, 0, i).Unix()
			o[i], h[i], l[i], cl[i], v[i] = 100, 102, 99, 101, 1000000
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"chart": map[string]any{
				"result": []map[string]any{{
					"meta": map[string]any{
						"symbol":               "CRWD",
						"shortName":            "CrowdStrike",
						"exchangeTimezoneName": "America/New_York",
					},
					"timestamp": ts,
					"indicators": map[string]any{
						"quote": []map[string]any{{
							"open": o, "high": h, "low": l, "close": cl, "volume": v,
						}},
					},
				}},
			},
		})
	}))
	defer srv.Close()

	c := newTestClient(Endpoints{YahooChartBaseURL: srv.URL}, now, nil)

	b2y, _, src, err := c.FetchUSDaily(ctx, "CRWD", "2y")
	if err != nil || src != "yahoo_v8" || len(b2y) != 500 {
		t.Fatalf("initial 2y fetch failed: len=%d src=%q err=%v", len(b2y), src, err)
	}
	b18m, _, src, err := c.FetchUSDaily(ctx, "CRWD", "18mo")
	if err != nil || src != "yahoo_v8" || len(b18m) != 395 {
		t.Fatalf("expected 18mo sliced to 395 from cache: len=%d src=%q err=%v", len(b18m), src, err)
	}
	if b18m[len(b18m)-1].Date != b2y[len(b2y)-1].Date {
		t.Fatalf("US sliced tail mismatch: %s vs %s", b18m[len(b18m)-1].Date, b2y[len(b2y)-1].Date)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected only 1 Yahoo HTTP call, got %d", hits.Load())
	}
}

func TestBuildTradingViewScanPayloadDeclarative(t *testing.T) {
	payload, err := BuildTradingViewScanPayload(USScanQuery{
		Filters: []USScanFilter{
			{Left: "change", Operation: "in_range", Right: []float64{1.0, 15.0}},
		},
		SortBy: "Perf.6M",
		Limit:  100,
	})
	if err != nil {
		t.Fatal(err)
	}
	filters, ok := payload["filter"].([]USScanFilter)
	if !ok || len(filters) != 1 || filters[0].Left != "change" {
		t.Fatalf("unexpected filter slice: %#v", payload["filter"])
	}
	rng, ok := payload["range"].([]int)
	if !ok || len(rng) != 2 || rng[0] != 0 || rng[1] != 100 {
		t.Fatalf("unexpected range: %#v", payload["range"])
	}
	if _, err := BuildTradingViewScanPayload(USScanQuery{Limit: 0}); err == nil {
		t.Fatalf("expected error for non-positive limit")
	}
}

func TestFetchTencentSnapshotsWaveConcurrency(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 4, 20, 16, 0, 0, 0, shanghaiLoc)

	var (
		mu          sync.Mutex
		seenOffsets []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		offStr := r.URL.Query().Get("offset")
		off, _ := strconv.Atoi(offStr)
		mu.Lock()
		seenOffsets = append(seenOffsets, offStr)
		mu.Unlock()

		var items []map[string]any
		switch off {
		case 0:
			for i := range 200 {
				items = append(items, map[string]any{"code": fmt.Sprintf("sh60%04d", i), "name": "股票", "zxj": "10.0", "turnover": "50000"})
			}
		case 200:
			for i := range 200 {
				items = append(items, map[string]any{"code": fmt.Sprintf("sz00%04d", i), "name": "股票", "zxj": "10.0", "turnover": "40000"})
			}
		case 400:
			// Short page terminates wave iteration.
			items = append(items, map[string]any{"code": "sz300001", "name": "尾页", "zxj": "10.0", "turnover": "30000"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"rank_list": items}})
	}))
	defer srv.Close()

	c := newTestClient(Endpoints{TencentRankURL: srv.URL}, now, nil)
	snaps, err := c.fetchTencentSnapshotsWithOpts(ctx, 0, 0, false, false)
	if err != nil {
		t.Fatalf("fetchTencentSnapshotsWithOpts failed: %v", err)
	}
	if len(snaps) != 401 {
		t.Fatalf("expected 401 rows across 3 pages, got %d", len(snaps))
	}
	if snaps[0].Code != "600000" || snaps[200].Code != "000000" || snaps[400].Code != "300001" {
		t.Fatalf("expected offset-ordered results, got first=%s mid=%s last=%s", snaps[0].Code, snaps[200].Code, snaps[400].Code)
	}
}

func TestFetchAShareTopTurnoverStopsAtTopNAndIncludesBSE(t *testing.T) {
	var pageCalls atomic.Int32
	txRankSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pageCalls.Add(1)
		offset := r.URL.Query().Get("offset")
		if offset != "0" {
			t.Fatalf("expected only offset=0 fetched for topN=3, got offset=%s", offset)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"rank_list": []map[string]any{
					{"code": "sh600519", "name": "贵州茅台", "turnover": "500000"},
					{"code": "bj830799", "name": "北交测试", "turnover": "450000"},
					{"code": "sz000001", "name": "*ST测试", "turnover": "400000"},
					{"code": "sz300750", "name": "宁德时代", "turnover": "350000"},
				},
			},
		})
	}))
	defer txRankSrv.Close()

	client := NewClient(ClientOptions{
		Endpoints: Endpoints{TencentRankURL: txRankSrv.URL},
	})
	rows, src, err := client.FetchAShareTopTurnover(context.Background(), 3, false)
	if err != nil {
		t.Fatalf("FetchAShareTopTurnover failed: %v", err)
	}
	if pageCalls.Load() != 1 || len(rows) != 3 || !strings.Contains(src, "腾讯") {
		t.Fatalf("calls=%d len=%d src=%q", pageCalls.Load(), len(rows), src)
	}
	if rows[1].Code != "830799" || rows[1].Board != "北交所" {
		t.Fatalf("expected bj830799 preserved in raw top 3, got %+v", rows[1])
	}
}

type memAShareDailyStore struct {
	mu    sync.Mutex
	items map[string]struct {
		raw       []byte
		days      int
		source    string
		fetchedAt time.Time
	}
}

func (m *memAShareDailyStore) GetAShareDailyCache(_ context.Context, txSymbol string) ([]byte, int, string, time.Time, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[txSymbol]
	if !ok {
		return nil, 0, "", time.Time{}, false, nil
	}
	return it.raw, it.days, it.source, it.fetchedAt, true, nil
}

func (m *memAShareDailyStore) SaveAShareDailyCache(_ context.Context, txSymbol string, days int, source string, barsJSON []byte, fetchedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.items == nil {
		m.items = make(map[string]struct {
			raw       []byte
			days      int
			source    string
			fetchedAt time.Time
		})
	}
	cp := make([]byte, len(barsJSON))
	copy(cp, barsJSON)
	m.items[txSymbol] = struct {
		raw       []byte
		days      int
		source    string
		fetchedAt time.Time
	}{raw: cp, days: days, source: source, fetchedAt: fetchedAt}
	return nil
}

type memStockLookupStore struct {
	items map[string]string
}

func (m *memStockLookupStore) LookupStockName(_ context.Context, market, stdSymbol string) (string, bool, error) {
	name, ok := m.items[market+":"+stdSymbol]
	return name, ok, nil
}

func TestAShareDailyPersistentStoreAndExDividendSafety(t *testing.T) {
	ctx := context.Background()
	var upstreamHits atomic.Int32
	txSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		rows := make([][]any, 0, 20)
		base := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
		for i := range 20 {
			rows = append(rows, []any{
				base.AddDate(0, 0, i).Format("2006-01-02"),
				"10.0", "10.5", "10.8", "9.9", "1000", map[string]any{}, "1.0", "1050",
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"sh600519": map[string]any{"qfqday": rows},
			},
		})
	}))
	defer txSrv.Close()

	store := &memAShareDailyStore{}
	friPostClose := time.Date(2026, 4, 17, 16, 0, 0, 0, shanghaiLoc)
	c1 := NewClient(ClientOptions{
		Endpoints:        Endpoints{TencentKlineURL: txSrv.URL},
		AShareDailyStore: store,
		NowFn:            func() time.Time { return friPostClose },
	})
	bars1, src1, err := c1.FetchAShareDaily(ctx, "600519", 10, false)
	if err != nil || len(bars1) != 20 || src1 == "" || upstreamHits.Load() != 1 {
		t.Fatalf("first fetch failed: len=%d src=%q hits=%d err=%v", len(bars1), src1, upstreamHits.Load(), err)
	}

	// Simulated app restart on Sunday -> hits persistent store with 0 upstream requests.
	sunday := time.Date(2026, 4, 19, 11, 0, 0, 0, shanghaiLoc)
	c2 := NewClient(ClientOptions{
		Endpoints:        Endpoints{TencentKlineURL: txSrv.URL},
		AShareDailyStore: store,
		NowFn:            func() time.Time { return sunday },
	})
	bars2, src2, err := c2.FetchAShareDaily(ctx, "600519", 10, false)
	if err != nil || len(bars2) != 10 || src2 != "cache" || upstreamHits.Load() != 1 {
		t.Fatalf("weekend store hit failed: len=%d src=%q hits=%d err=%v", len(bars2), src2, upstreamHits.Load(), err)
	}

	// Monday pre-market (< 09:15) must NOT reuse Friday's cache (ex-dividend safety).
	monPreMarket := time.Date(2026, 4, 20, 8, 30, 0, 0, shanghaiLoc)
	c3 := NewClient(ClientOptions{
		Endpoints:        Endpoints{TencentKlineURL: txSrv.URL},
		AShareDailyStore: store,
		NowFn:            func() time.Time { return monPreMarket },
	})
	if _, _, err := c3.FetchAShareDaily(ctx, "600519", 10, false); err != nil || upstreamHits.Load() != 2 {
		t.Fatalf("expected pre-market refresh, hits=%d err=%v", upstreamHits.Load(), err)
	}
}

func TestLookupStockLocalStoreHit(t *testing.T) {
	ctx := context.Background()
	var upstreamHits atomic.Int32
	txSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		http.Error(w, "should not be called", http.StatusBadGateway)
	}))
	defer txSrv.Close()

	c := NewClient(ClientOptions{
		Endpoints:        Endpoints{TencentKlineURL: txSrv.URL},
		StockLookupStore: &memStockLookupStore{items: map[string]string{"ashare:600519.SH": "贵州茅台"}},
	})
	got, err := c.LookupStock(ctx, MarketAShare, "600519")
	if err != nil {
		t.Fatalf("LookupStock local hit failed: %v", err)
	}
	if got.Symbol != "600519.SH" || got.Name != "贵州茅台" || got.Source != "本地字典" || upstreamHits.Load() != 0 {
		t.Fatalf("unexpected local lookup result: %+v hits=%d", got, upstreamHits.Load())
	}
}

func TestYahoo429CooldownTriggersSleep(t *testing.T) {
	ctx := context.Background()
	var sleepCalls atomic.Int32
	var hits atomic.Int32
	yhSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"chart": map[string]any{
				"result": []map[string]any{
					{
						"meta":       map[string]any{"symbol": "NVDA", "shortName": "NVIDIA", "exchangeTimezoneName": "America/New_York"},
						"timestamp":  []int64{1766955600},
						"indicators": map[string]any{"quote": []map[string]any{{"open": []float64{100}, "high": []float64{105}, "low": []float64{99}, "close": []float64{104}, "volume": []float64{1000}}}},
					},
				},
			},
		})
	}))
	defer yhSrv.Close()

	now := time.Date(2026, 4, 20, 16, 0, 0, 0, shanghaiLoc)
	c := NewClient(ClientOptions{
		Endpoints: Endpoints{YahooChartBaseURL: yhSrv.URL},
		NowFn:     func() time.Time { return now },
		SleepFn: func(_ context.Context, _ time.Duration) error {
			sleepCalls.Add(1)
			return nil
		},
	})
	bars, _, src, err := c.FetchUSDaily(ctx, "NVDA", "18mo")
	if err != nil || len(bars) != 1 || src != "yahoo_v8" {
		t.Fatalf("FetchUSDaily after 429 failed: len=%d src=%q err=%v", len(bars), src, err)
	}
	if sleepCalls.Load() < 2 {
		t.Fatalf("expected retry backoff + cooldown sleep calls >= 2, got %d", sleepCalls.Load())
	}
}
