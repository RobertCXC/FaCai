package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/RobertCXC/FaCai/src/internal/market"
)

func TestMarketProviderAShareEarlyStopRelaxed(t *testing.T) {
	var pages atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages.Add(1)
		offset := r.URL.Query().Get("offset")
		items := make([]map[string]any, 0, 200)
		switch offset {
		case "0":
			// Page 1 ends at 5000 wan (0.5 yi): below 1.0 yi avg target, above 0.3 yi relaxed floor.
			for i := range 200 {
				items = append(items, map[string]any{
					"code":     fmt.Sprintf("sh60%04d", i),
					"name":     "测试股",
					"zxj":      "10.0",
					"zdf":      "0.5",
					"turnover": "5000.0",
					"volume":   "5000",
					"zsz":      "100.0",
				})
			}
		case "200":
			// Page 2 includes a low-volume consolidation stock with 0.4 yi (4000 wan) daily turnover.
			items = append(items, map[string]any{
				"code":     "sz002867",
				"name":     "周大生",
				"zxj":      "13.15",
				"zdf":      "-0.2",
				"turnover": "4000.0",
				"volume":   "3000",
				"zsz":      "142.74",
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{"rank_list": items},
		})
	}))
	defer srv.Close()

	client := market.NewClient(market.ClientOptions{
		Endpoints: market.Endpoints{TencentRankURL: srv.URL},
	})
	provider := newMarketProvider(client)

	rows, src, err := provider.FetchAShareSnapshots(context.Background(), 1.0, false)
	if err != nil {
		t.Fatalf("FetchAShareSnapshots failed: %v", err)
	}
	if src != "腾讯财经" || pages.Load() < 2 || pages.Load() > 5 || len(rows) != 201 {
		t.Fatalf("expected relaxed 0.3 yi early-stop to fetch wave including page 2 (201 rows), got src=%q pages=%d len=%d", src, pages.Load(), len(rows))
	}
	if rows[len(rows)-1].Code != "002867" {
		t.Fatalf("expected trailing stock 002867 included, got %s", rows[len(rows)-1].Code)
	}
}

func TestMarketProviderUSBlacklistAndQueryTranslation(t *testing.T) {
	var ranges [][]int
	tvSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Range []int `json:"range"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ranges = append(ranges, payload.Range)
		cols := market.DefaultTradingViewColumns()
		makeRow := func(sym string) []any {
			row := make([]any, len(cols))
			row[0] = sym
			row[1] = sym + " Inc."
			row[2] = "NASDAQ"
			row[3] = 100.0
			row[4] = 2.0
			return row
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"totalCount": 2,
			"data": []map[string]any{
				{"s": "NASDAQ:AAPL", "d": makeRow("AAPL")},
				{"s": "NASDAQ:CRWD", "d": makeRow("CRWD")},
			},
		})
	}))
	defer tvSrv.Close()

	client := market.NewClient(market.ClientOptions{
		Endpoints: market.Endpoints{TradingViewScanURL: tvSrv.URL},
	})
	provider := newMarketProvider(client)

	rows, src, err := provider.FetchUSSnapshots(context.Background(), "vcp", 2)
	if err != nil || src != "TradingView" {
		t.Fatalf("FetchUSSnapshots failed: src=%q err=%v", src, err)
	}
	if len(rows) != 1 || rows[0].Symbol != "CRWD" {
		t.Fatalf("expected AAPL filtered by screener blacklist leaving CRWD, got %+v", rows)
	}
	if len(ranges) != 1 || ranges[0][1] != 300 {
		t.Fatalf("expected vcp scan limit 300, got %v", ranges)
	}
}
