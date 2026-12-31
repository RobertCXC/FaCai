package screener

import "testing"

func TestBuildUSScanQueriesAndLimits(t *testing.T) {
	hasFilter := func(q USScanQuery, left, op string) (any, bool) {
		for _, f := range q.Filters {
			if f.Left == left && f.Operation == op {
				return f.Right, true
			}
		}
		return nil, false
	}

	pp, err := BuildUSScanQueries("pocket_pivot", 10)
	if err != nil || len(pp) != 1 || pp[0].Limit != 300 {
		t.Fatalf("pocket_pivot query unexpected: %+v err=%v", pp, err)
	}
	val, ok := hasFilter(pp[0], "change", "in_range")
	rng, isSlice := val.([]float64)
	if !ok || !isSlice || len(rng) != 2 || rng[0] != 1.0 || rng[1] != 15.0 {
		t.Fatalf("pocket_pivot change filter unexpected: %#v", val)
	}

	np, err := BuildUSScanQueries("n_pullback", 10)
	if err != nil || len(np) != 1 {
		t.Fatalf("n_pullback query unexpected: %+v err=%v", np, err)
	}
	val, ok = hasFilter(np[0], "change", "in_range")
	rng, isSlice = val.([]float64)
	if !ok || !isSlice || len(rng) != 2 || rng[0] != -3.0 || rng[1] != 9.0 {
		t.Fatalf("n_pullback change filter unexpected: %#v", val)
	}

	ep, err := BuildUSScanQueries("ep_htf", 30)
	if err != nil || len(ep) != 2 || ep[0].Limit != 120 || ep[1].Limit != 200 {
		t.Fatalf("ep_htf queries unexpected: %+v err=%v", ep, err)
	}
	val, ok = hasFilter(ep[1], "change", "greater")
	if !ok || val != -3.5 {
		t.Fatalf("ep_htf change filter unexpected: %#v", val)
	}

	liv, err := BuildUSScanQueries("livermore", 20)
	if err != nil || len(liv) != 1 || liv[0].Limit != 80 {
		t.Fatalf("livermore default limit unexpected: %+v err=%v", liv, err)
	}

	if _, err := BuildUSScanQueries("unknown_strat", 10); err == nil {
		t.Fatalf("expected error for unsupported US strategy")
	}
}

func TestIsBlacklistedUSSymbolAndStopLoss(t *testing.T) {
	if !IsBlacklistedUSSymbol(" aapl ") || IsBlacklistedUSSymbol("CRWD") {
		t.Fatalf("unexpected blacklist classification")
	}
	if got := CalcStopLoss7Pct(100); got != 93 {
		t.Fatalf("CalcStopLoss7Pct(100) = %v, want 93", got)
	}
}
