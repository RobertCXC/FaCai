package market

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTranslateUSSectorAndIndustry(t *testing.T) {
	if got := TranslateUSSector("Electronic Technology"); got != "电子科技" {
		t.Fatalf("TranslateUSSector got %q, want 电子科技", got)
	}
	if got := TranslateUSSector("  technology services "); got != "科技服务" {
		t.Fatalf("TranslateUSSector case/trim got %q, want 科技服务", got)
	}
	if got := TranslateUSSector("Quantum Computing"); got != "Quantum Computing" {
		t.Fatalf("TranslateUSSector fallback got %q, want original", got)
	}
	if got := TranslateUSSector(""); got != "" {
		t.Fatalf("TranslateUSSector empty got %q, want empty", got)
	}

	if got := TranslateUSIndustry("Semiconductors"); got != "半导体" {
		t.Fatalf("TranslateUSIndustry got %q, want 半导体", got)
	}
	if got := TranslateUSIndustry("Packaged Software"); got != "应用软件" {
		t.Fatalf("TranslateUSIndustry got %q, want 应用软件", got)
	}
	if got := TranslateUSIndustry("Custom Niche Industry"); got != "Custom Niche Industry" {
		t.Fatalf("TranslateUSIndustry fallback got %q, want original", got)
	}
}

func TestTradingViewScanIncludesSectorAndIndustry(t *testing.T) {
	payload, err := BuildTradingViewScanPayload(USScanQuery{SortBy: "Perf.6M", Limit: 10})
	if err != nil {
		t.Fatalf("BuildTradingViewScanPayload: %v", err)
	}
	cols, ok := payload["columns"].([]string)
	if !ok {
		t.Fatalf("columns type=%T", payload["columns"])
	}
	hasSector, hasIndustry := false, false
	for _, col := range cols {
		if col == "sector" {
			hasSector = true
		}
		if col == "industry" {
			hasIndustry = true
		}
	}
	if !hasSector || !hasIndustry {
		t.Fatalf("expected sector and industry in tvColumns, got %v", cols)
	}

	tvSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		row := make([]any, len(tvColumns))
		for i, col := range tvColumns {
			switch col {
			case "name":
				row[i] = "ANET"
			case "description":
				row[i] = "Arista Networks"
			case "exchange":
				row[i] = "NYSE"
			case "close":
				row[i] = 100.0
			case "sector":
				row[i] = "Electronic Technology"
			case "industry":
				row[i] = "Computer Communications"
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"totalCount": 1,
			"data": []map[string]any{
				{"s": "NYSE:ANET", "d": row},
			},
		})
	}))
	defer tvSrv.Close()

	c := newTestClient(Endpoints{TradingViewScanURL: tvSrv.URL}, time.Now(), nil)
	snaps, _, err := c.ScanUSSnapshots(context.Background(), []USScanQuery{{SortBy: "Perf.6M", Limit: 10}})
	if err != nil {
		t.Fatalf("ScanUSSnapshots: %v", err)
	}
	if len(snaps) != 1 {
		t.Fatalf("got %d snapshots, want 1", len(snaps))
	}
	if snaps[0].Sector != "Electronic Technology" || snaps[0].Industry != "Computer Communications" {
		t.Fatalf("unexpected taxonomy: sector=%q industry=%q", snaps[0].Sector, snaps[0].Industry)
	}
}
