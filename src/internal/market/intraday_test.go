package market

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMinuteSlotMappingAndQuoteTimeParsing(t *testing.T) {
	if _, ok := MinuteSlotFromHHMM(9, 24); ok {
		t.Fatal("09:24 should be pre-match false")
	}
	cases := []struct {
		h, m     int
		wantSlot int
		wantHHMM string
	}{
		{9, 25, 0, "09:30"},
		{9, 30, 0, "09:30"},
		{9, 31, 1, "09:31"},
		{10, 0, 30, "10:00"},
		{11, 30, 120, "11:30"},
		{12, 15, 120, "11:30"},
		{13, 0, 120, "11:30"},
		{13, 1, 121, "13:01"},
		{14, 59, 239, "14:59"},
		{15, 0, 240, "15:00"},
		{15, 25, 240, "15:00"},
	}
	for _, tc := range cases {
		slot, ok := MinuteSlotFromHHMM(tc.h, tc.m)
		if !ok || slot != tc.wantSlot {
			t.Fatalf("MinuteSlotFromHHMM(%02d:%02d)=(%d,%v), want (%d,true)", tc.h, tc.m, slot, ok, tc.wantSlot)
		}
		if got := HHMMFromMinuteSlot(slot); got != tc.wantHHMM {
			t.Fatalf("HHMMFromMinuteSlot(%d)=%q, want %q", slot, got, tc.wantHHMM)
		}
	}

	d, hh, mm, ok := ParseQuoteHHMM("20261229101503")
	if !ok || d != "20261229" || hh != 10 || mm != 15 {
		t.Fatalf("ParseQuoteHHMM got (%q,%d,%d,%v)", d, hh, mm, ok)
	}
	if _, _, _, ok := ParseQuoteHHMM("bad"); ok {
		t.Fatal("expected false for invalid quote time")
	}
}

func TestFetchAShareIntradayCumAmountsFallbackChain(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 10, 15, 0, 0, shanghaiLoc)

	// 1. Primary: Tencent day/query with quiet minute gap, post-close 15:28 ignored, and cache hit.
	var txHits atomic.Int32
	txSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		txHits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"sh688981": map[string]any{
					"data": []map[string]any{
						{
							"date": "20261228",
							"data": []string{
								"0930 114.50 100 1000000",
								"0931 114.15 200 2500000",
								// 09:32 missing -> forward-filled to 2500000
								"0933 114.20 300 4000000",
								"1500 109.55 1000 90000000",
								"1528 109.55 1050 95000000", // ignored after 15:00
							},
						},
					},
				},
			},
		})
	}))
	defer txSrv.Close()

	client := NewClient(ClientOptions{
		NowFn: func() time.Time { return now },
		Endpoints: Endpoints{
			TencentDayQueryURL: txSrv.URL,
		},
	})

	curve, src, err := client.FetchAShareIntradayCumAmounts(ctx, "688981", "2026-12-28", false)
	if err != nil {
		t.Fatalf("FetchAShareIntradayCumAmounts primary failed: %v", err)
	}
	if src != "tx_day" || len(curve) != IntradayMinuteSlots {
		t.Fatalf("src=%q len=%d", src, len(curve))
	}
	if curve[0] != 1000000 || curve[1] != 2500000 || curve[2] != 2500000 || curve[3] != 4000000 || curve[240] != 90000000 {
		t.Fatalf("unexpected curve samples: [0]=%v [1]=%v [2]=%v [3]=%v [240]=%v",
			curve[0], curve[1], curve[2], curve[3], curve[240])
	}

	// Second call for historical date 2026-12-28 should hit cache even during trading hours on 2026-12-29.
	_, _, err = client.FetchAShareIntradayCumAmounts(ctx, "688981", "2026-12-28", false)
	if err != nil {
		t.Fatalf("cached call failed: %v", err)
	}
	if txHits.Load() != 1 {
		t.Fatalf("expected 1 upstream hit due to cache, got %d", txHits.Load())
	}

	// 2. Fallback to Eastmoney trends2/get when Tencent errors.
	emTrendsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"code": "300750",
				"trends": []string{
					"2026-12-28 09:30,0,200,200,200,10,100000,200",
					"2026-12-28 09:31,200,201,201,200,20,250000,200.5",
					"2026-12-28 15:00,205,206,206,205,30,500000,205.5",
				},
			},
		})
	}))
	defer emTrendsSrv.Close()

	badTxSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer badTxSrv.Close()

	client2 := NewClient(ClientOptions{
		NowFn: func() time.Time { return now },
		Endpoints: Endpoints{
			TencentDayQueryURL:  badTxSrv.URL,
			EastmoneyTrends2URL: emTrendsSrv.URL,
		},
	})
	curve2, src2, err := client2.FetchAShareIntradayCumAmounts(ctx, "300750", "2026-12-28", false)
	if err != nil {
		t.Fatalf("trends2 fallback failed: %v", err)
	}
	if src2 != "em_trends" || curve2[0] != 100000 || curve2[1] != 350000 || curve2[240] != 850000 {
		t.Fatalf("unexpected trends2 curve: src=%q [0]=%v [1]=%v [240]=%v", src2, curve2[0], curve2[1], curve2[240])
	}

	// 3. Fallback to Eastmoney 5m kline for older dates missing from 5-day endpoints.
	emKlineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "klt=5") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"klines": []string{
					"2026-12-14 09:35,10,10.1,10.2,10,100,600000",
					"2026-12-14 15:00,10.5,10.6,10.6,10.5,200,1400000",
				},
			},
		})
	}))
	defer emKlineSrv.Close()

	emptyTrendsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"trends": []string{}}})
	}))
	defer emptyTrendsSrv.Close()

	client3 := NewClient(ClientOptions{
		NowFn: func() time.Time { return now },
		Endpoints: Endpoints{
			TencentDayQueryURL:  badTxSrv.URL,
			EastmoneyTrends2URL: emptyTrendsSrv.URL,
			EastmoneyKlineURL:   emKlineSrv.URL,
		},
	})
	curve3, src3, err := client3.FetchAShareIntradayCumAmounts(ctx, "600519", "2026-12-14", false)
	if err != nil {
		t.Fatalf("5m fallback failed: %v", err)
	}
	if src3 != "em_k5" || curve3[5] != 600000 || curve3[240] != 2000000 {
		t.Fatalf("unexpected k5 curve: src=%q [5]=%v [240]=%v", src3, curve3[5], curve3[240])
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
