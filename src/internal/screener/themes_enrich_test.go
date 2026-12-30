package screener

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
)

type stubConceptMarketProvider struct {
	concepts map[string][]string
	errs     map[string]error
	calls    atomic.Int64
}

func (s *stubConceptMarketProvider) FetchAShareSnapshots(context.Context, float64, bool) ([]AShareCandidate, string, error) {
	return nil, "", nil
}

func (s *stubConceptMarketProvider) FetchAShareDaily(context.Context, string, int, bool) ([]Bar, string, error) {
	return nil, "", nil
}

func (s *stubConceptMarketProvider) FetchUSSnapshots(context.Context, string, int) ([]USCandidate, string, error) {
	return nil, "", nil
}

func (s *stubConceptMarketProvider) FetchUSDailyBatch(context.Context, []string, string, int) (map[string][]Bar, string, error) {
	return nil, "", nil
}

func (s *stubConceptMarketProvider) FetchCoreConcepts(_ context.Context, code string, _ bool) ([]string, error) {
	s.calls.Add(1)
	if err, ok := s.errs[code]; ok {
		return nil, err
	}
	return s.concepts[code], nil
}

func TestEnrichAShareRowThemes(t *testing.T) {
	provider := &stubConceptMarketProvider{
		concepts: map[string][]string{
			"600001": {"融资融券", "有色金属", "稀土永磁", "新能源车", "HS300_"},
			"000002": {"沪股通", "算力", "CPO"},
		},
		errs: map[string]error{
			"300003": errors.New("f10 timeout"),
		},
	}

	runs := []RunOutput{
		{
			Market: MarketAShare,
			Results: []map[string]any{
				{"code": "600001", "name": "甲"},
				{"code": "000002", "name": "乙"},
				{"code": "300003", "name": "丙"},
			},
		},
		{
			Market: MarketAShare,
			Results: []map[string]any{
				{"code": "600001", "name": "甲"},
			},
		},
	}

	industryByCode := map[string]string{
		"600001": "有色金属",
	}

	if err := EnrichAShareRowThemes(context.Background(), provider, runs, industryByCode, 4, false, nil); err != nil {
		t.Fatalf("EnrichAShareRowThemes: %v", err)
	}
	if got := provider.calls.Load(); got != 3 {
		t.Fatalf("expected 3 deduplicated concept calls, got %d", got)
	}

	r1 := runs[0].Results[0]
	if r1["industry"] != "有色金属" {
		t.Fatalf("600001 industry=%#v, want 有色金属", r1["industry"])
	}
	if !reflect.DeepEqual(r1["core_themes"], []string{"稀土永磁", "新能源车"}) {
		t.Fatalf("600001 core_themes=%#v, want [稀土永磁 新能源车]", r1["core_themes"])
	}

	r2 := runs[0].Results[1]
	if r2["industry"] != "" {
		t.Fatalf("000002 industry=%#v, want empty string", r2["industry"])
	}
	if !reflect.DeepEqual(r2["core_themes"], []string{"算力", "CPO"}) {
		t.Fatalf("000002 core_themes=%#v, want [算力 CPO]", r2["core_themes"])
	}

	r3 := runs[0].Results[2]
	if ct, ok := r3["core_themes"].([]string); !ok || len(ct) != 0 {
		t.Fatalf("300003 failed core_themes=%#v, want non-nil empty []string", r3["core_themes"])
	}
}

func TestEnrichUSRowTaxonomy(t *testing.T) {
	runs := []RunOutput{
		{
			Market: MarketUS,
			Results: []map[string]any{
				{"symbol": "NVDA", "name": "NVIDIA"},
				{"symbol": "UTIL", "name": "Utility Co"},
				{"symbol": "SAME", "name": "Same Co"},
				{"symbol": "MISS", "name": "Missing Co"},
			},
		},
	}

	meta := map[string]USCandidate{
		"NVDA": {Symbol: "NVDA", Sector: "电子科技", Industry: "半导体"},
		"UTIL": {Symbol: "UTIL", Sector: "公用事业", Industry: ""},
		"SAME": {Symbol: "SAME", Sector: "金融", Industry: "金融"},
	}

	EnrichUSRowTaxonomy(runs, meta)

	if runs[0].Results[0]["industry"] != "半导体" || !reflect.DeepEqual(runs[0].Results[0]["core_themes"], []string{"电子科技"}) {
		t.Fatalf("NVDA unexpected: %#v", runs[0].Results[0])
	}
	if runs[0].Results[1]["industry"] != "公用事业" || !reflect.DeepEqual(runs[0].Results[1]["core_themes"], []string{}) {
		t.Fatalf("UTIL unexpected: %#v", runs[0].Results[1])
	}
	if runs[0].Results[2]["industry"] != "金融" || !reflect.DeepEqual(runs[0].Results[2]["core_themes"], []string{}) {
		t.Fatalf("SAME unexpected: %#v", runs[0].Results[2])
	}
	if runs[0].Results[3]["industry"] != "" || !reflect.DeepEqual(runs[0].Results[3]["core_themes"], []string{}) {
		t.Fatalf("MISS unexpected: %#v", runs[0].Results[3])
	}
}
