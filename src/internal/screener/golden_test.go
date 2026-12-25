package screener

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

const (
	goldenDir = "../../../test/golden"
	floatTol  = 1e-4
)

func loadGoldenJSON(t *testing.T, name string, dst any) {
	t.Helper()
	path := filepath.Join(goldenDir, name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden fixture %s: %v", path, err)
	}
	if err := json.Unmarshal(data, dst); err != nil {
		t.Fatalf("unmarshal golden fixture %s: %v", path, err)
	}
}

func assertFloatNear(t *testing.T, label string, got, want, tol float64) {
	t.Helper()
	if math.IsNaN(got) || math.IsInf(got, 0) || math.Abs(got-want) > tol {
		t.Errorf("%s: got %v, want %v (tol %v)", label, got, want, tol)
	}
}

func assertRowMatchesGolden(t *testing.T, label string, got, want map[string]any, skipExtra map[string]bool) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	for k, wv := range want {
		gv, exists := got[k]
		if !exists {
			t.Errorf("%s: missing key %q (want %v)", label, k, wv)
			continue
		}
		if wv == nil {
			if gv != nil {
				t.Errorf("%s.%s: got %#v, want nil", label, k, gv)
			}
			continue
		}
		switch wt := wv.(type) {
		case float64:
			gt, ok := toTestFloat(gv)
			if !ok {
				t.Errorf("%s.%s: got non-numeric %#v, want %v", label, k, gv, wt)
				continue
			}
			assertFloatNear(t, label+"."+k, gt, wt, floatTol)
		case string:
			gt, ok := gv.(string)
			if !ok || gt != wt {
				t.Errorf("%s.%s: got %#v, want %q", label, k, gv, wt)
			}
		case bool:
			gt, ok := gv.(bool)
			if !ok || gt != wt {
				t.Errorf("%s.%s: got %#v, want %v", label, k, gv, wt)
			}
		default:
			t.Errorf("%s.%s: unexpected golden type %T (%v)", label, k, wv, wv)
		}
	}
	for k := range got {
		if _, inWant := want[k]; !inWant && !skipExtra[k] {
			t.Errorf("%s: unexpected extra key %q = %#v", label, k, got[k])
		}
	}
}

func toTestFloat(v any) (float64, bool) {
	switch tv := v.(type) {
	case float64:
		return tv, true
	case int:
		return float64(tv), true
	case int64:
		return float64(tv), true
	default:
		return 0, false
	}
}

func TestGoldenWeeklyResample(t *testing.T) {
	type expectedWeekly struct {
		Date    string  `json:"date"`
		Open    float64 `json:"open"`
		High    float64 `json:"high"`
		Low     float64 `json:"low"`
		Close   float64 `json:"close"`
		Volume  float64 `json:"volume"`
		BarDays int     `json:"bar_days"`
	}
	type fixture struct {
		Cases []struct {
			Name     string           `json:"name"`
			Bars     []Bar            `json:"bars"`
			Expected []expectedWeekly `json:"expected"`
		} `json:"cases"`
	}

	var fx fixture
	loadGoldenJSON(t, "weekly_resample.json", &fx)
	if len(fx.Cases) == 0 {
		t.Fatal("no weekly resample cases found")
	}

	for _, tc := range fx.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			gotDays := ResampleWeeklyFRIWithDays(tc.Bars)
			gotBars := ResampleWeeklyFRI(tc.Bars)
			if len(gotDays) != len(tc.Expected) {
				t.Fatalf("len(gotDays)=%d, want %d", len(gotDays), len(tc.Expected))
			}
			if len(gotBars) != len(tc.Expected) {
				t.Fatalf("len(gotBars)=%d, want %d", len(gotBars), len(tc.Expected))
			}
			for i, w := range tc.Expected {
				g := gotDays[i]
				if g.Date != w.Date {
					t.Errorf("[%d] Date: got %q, want %q", i, g.Date, w.Date)
				}
				assertFloatNear(t, "Open", g.Open, w.Open, floatTol)
				assertFloatNear(t, "High", g.High, w.High, floatTol)
				assertFloatNear(t, "Low", g.Low, w.Low, floatTol)
				assertFloatNear(t, "Close", g.Close, w.Close, floatTol)
				assertFloatNear(t, "Volume", g.Volume, w.Volume, floatTol)
				if g.BarDays != w.BarDays {
					t.Errorf("[%d] BarDays: got %d, want %d", i, g.BarDays, w.BarDays)
				}
				if gotBars[i].Date != w.Date || gotBars[i].Close != g.Close {
					t.Errorf("[%d] ResampleWeeklyFRI mismatch vs WithDays", i)
				}
			}
		})
	}
}

func TestGoldenChartQuality(t *testing.T) {
	type expectedQuality struct {
		Score             float64 `json:"chart_quality_score"`
		LongWickDays      int     `json:"long_wick_days"`
		ChoppyDays        int     `json:"choppy_days"`
		OverheadSupplyPct float64 `json:"overhead_supply_pct"`
		TodayShootingStar bool    `json:"today_shooting_star"`
		Passed            bool    `json:"passed"`
		QualityNote       string  `json:"quality_note"`
	}
	type fixture struct {
		Series map[string][]Bar `json:"series"`
		Cases  []struct {
			Series   string          `json:"series"`
			Market   string          `json:"market"`
			Strategy string          `json:"strategy"`
			Expected expectedQuality `json:"expected"`
		} `json:"cases"`
	}

	var fx fixture
	loadGoldenJSON(t, "chart_quality.json", &fx)
	if len(fx.Cases) == 0 {
		t.Fatal("no chart quality cases found")
	}

	for _, tc := range fx.Cases {
		name := tc.Series + "/" + tc.Market + "/" + tc.Strategy
		t.Run(name, func(t *testing.T) {
			bars := fx.Series[tc.Series]
			got := EvaluateChartQuality(bars, tc.Market, tc.Strategy)
			w := tc.Expected

			if got.Passed != w.Passed {
				t.Errorf("Passed: got %v, want %v (note=%q flags=%v)", got.Passed, w.Passed, got.Note, got.Flags)
			}
			assertFloatNear(t, "Score", got.Score, w.Score, floatTol)
			assertFloatNear(t, "OverhangRatio", got.OverhangRatio, w.OverheadSupplyPct, floatTol)
			if got.UpperWickDays != w.LongWickDays {
				t.Errorf("UpperWickDays: got %d, want %d", got.UpperWickDays, w.LongWickDays)
			}
			if got.JaggedDays != w.ChoppyDays {
				t.Errorf("JaggedDays: got %d, want %d", got.JaggedDays, w.ChoppyDays)
			}
			if got.TodayShootingStar != w.TodayShootingStar {
				t.Errorf("TodayShootingStar: got %v, want %v", got.TodayShootingStar, w.TodayShootingStar)
			}
			if got.Note != w.QualityNote {
				t.Errorf("Note: got %q, want %q", got.Note, w.QualityNote)
			}
		})
	}
}

func TestGoldenAShareStage2AndLivermore(t *testing.T) {
	type evalExpected struct {
		Reason string         `json:"reason"`
		Row    map[string]any `json:"row"`
	}
	type prefilterExpected struct {
		Codes []string       `json:"codes"`
		Stats map[string]int `json:"stats"`
	}
	type fixture struct {
		Series map[string][]Bar `json:"series"`
		Cases  []struct {
			Name              string          `json:"name"`
			Series            string          `json:"series"`
			AlignDays         int             `json:"align_days"`
			MinAvgAmountYi    float64         `json:"min_avg_amount_yi"`
			CleanChartFilter  bool            `json:"clean_chart_filter"`
			Candidate         AShareCandidate `json:"candidate"`
			ExpectedStage2    evalExpected    `json:"expected_stage2"`
			ExpectedLivermore evalExpected    `json:"expected_livermore"`
		} `json:"cases"`
		PrefilterRows              []AShareCandidate `json:"prefilter_rows"`
		ExpectedPrefilterStage2    prefilterExpected `json:"expected_prefilter_stage2"`
		ExpectedPrefilterLivermore prefilterExpected `json:"expected_prefilter_livermore"`
	}

	var fx fixture
	loadGoldenJSON(t, "stage2_livermore_ashare.json", &fx)

	for _, tc := range fx.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			bars := fx.Series[tc.Series]

			s2Row, s2Reason := EvaluateAShareStage2(tc.Candidate, bars, tc.AlignDays, tc.MinAvgAmountYi, tc.CleanChartFilter)
			if s2Reason != tc.ExpectedStage2.Reason {
				t.Errorf("stage2 reason: got %q, want %q", s2Reason, tc.ExpectedStage2.Reason)
			}
			if tc.ExpectedStage2.Row == nil {
				if s2Row != nil {
					t.Errorf("stage2 row: got %v, want nil", s2Row)
				}
			} else {
				assertRowMatchesGolden(t, "stage2", s2Row, tc.ExpectedStage2.Row, nil)
			}

			lvRow, lvReason := EvaluateAShareLivermore(tc.Candidate, bars, tc.MinAvgAmountYi, tc.CleanChartFilter)
			if lvReason != tc.ExpectedLivermore.Reason {
				t.Errorf("livermore reason: got %q, want %q", lvReason, tc.ExpectedLivermore.Reason)
			}
			if tc.ExpectedLivermore.Row == nil {
				if lvRow != nil {
					t.Errorf("livermore row: got %v, want nil", lvRow)
				}
			} else {
				assertRowMatchesGolden(t, "livermore", lvRow, tc.ExpectedLivermore.Row, nil)
			}
		})
	}

	// Prefilter parity
	for _, tc := range []struct {
		strategy string
		want     prefilterExpected
	}{
		{"stage2", fx.ExpectedPrefilterStage2},
		{"livermore", fx.ExpectedPrefilterLivermore},
	} {
		t.Run("prefilter_"+tc.strategy, func(t *testing.T) {
			params := DefaultAShareParams()
			params.Strategy = tc.strategy
			got, gotStats := PrefilterAShare(fx.PrefilterRows, params, shanghaiToday())
			if len(got) != len(tc.want.Codes) {
				t.Fatalf("len(got)=%d, want %d", len(got), len(tc.want.Codes))
			}
			for i, wc := range tc.want.Codes {
				if got[i].Code != wc {
					t.Errorf("[%d] code: got %q, want %q", i, got[i].Code, wc)
				}
			}
			for k, wv := range tc.want.Stats {
				if gotStats[k] != wv {
					t.Errorf("stats[%q]: got %d, want %d", k, gotStats[k], wv)
				}
			}
		})
	}
}

func TestGoldenUSStage2AndLivermore(t *testing.T) {
	type rawUSRow struct {
		Symbol            string   `json:"name"`
		TVSymbol          string   `json:"tv_symbol"`
		Name              string   `json:"description"`
		Exchange          string   `json:"exchange"`
		Close             *float64 `json:"close"`
		ChangePct         *float64 `json:"change"`
		Volume            *float64 `json:"volume"`
		AvgVolume30D      *float64 `json:"average_volume_30d_calc"`
		RelativeVolume10D *float64 `json:"relative_volume_10d_calc"`
		MarketCap         *float64 `json:"market_cap_basic"`
		SMA10             *float64 `json:"SMA10"`
		SMA50             *float64 `json:"SMA50"`
		SMA150            *float64 `json:"SMA150"`
		SMA200            *float64 `json:"SMA200"`
		High52W           *float64 `json:"price_52_week_high"`
		Low52W            *float64 `json:"price_52_week_low"`
		Perf1M            *float64 `json:"Perf.1M"`
		Perf3M            *float64 `json:"Perf.3M"`
		Perf6M            *float64 `json:"Perf.6M"`
		Perf1Y            *float64 `json:"Perf.Y"`
	}
	type listExpected struct {
		Stats map[string]int   `json:"stats"`
		Rows  []map[string]any `json:"rows"`
	}
	type verifyExpected struct {
		Drops map[string]int   `json:"drops"`
		Rows  []map[string]any `json:"rows"`
	}
	type fixture struct {
		Series                      map[string][]Bar  `json:"series"`
		OHLCVMap                    map[string]string `json:"ohlcv_map"`
		USRows                      []rawUSRow        `json:"us_rows"`
		ExpectedLivermore           listExpected      `json:"expected_livermore"`
		ExpectedStage2Prefilter     listExpected      `json:"expected_stage2_prefilter"`
		ExpectedStage2VerifiedRaw   verifyExpected    `json:"expected_stage2_verified_raw"`
		ExpectedStage2VerifiedClean verifyExpected    `json:"expected_stage2_verified_clean"`
	}

	var fx fixture
	loadGoldenJSON(t, "stage2_livermore_us.json", &fx)

	candidates := make([]USCandidate, len(fx.USRows))
	for i, r := range fx.USRows {
		candidates[i] = USCandidate{
			Symbol:            r.Symbol,
			TVSymbol:          r.TVSymbol,
			Name:              r.Name,
			Exchange:          r.Exchange,
			Close:             r.Close,
			ChangePct:         r.ChangePct,
			Volume:            r.Volume,
			AvgVolume30D:      r.AvgVolume30D,
			RelativeVolume10D: r.RelativeVolume10D,
			MarketCap:         r.MarketCap,
			SMA10:             r.SMA10,
			SMA50:             r.SMA50,
			SMA150:            r.SMA150,
			SMA200:            r.SMA200,
			High52W:           r.High52W,
			Low52W:            r.Low52W,
			Perf1M:            r.Perf1M,
			Perf3M:            r.Perf3M,
			Perf6M:            r.Perf6M,
			Perf1Y:            r.Perf1Y,
		}
	}

	// US Livermore
	t.Run("livermore", func(t *testing.T) {
		gotRows, gotStats := FilterUSLivermore(candidates)
		for k, wv := range fx.ExpectedLivermore.Stats {
			if gotStats[k] != wv {
				t.Errorf("stats[%q]: got %d, want %d", k, gotStats[k], wv)
			}
		}
		if len(gotRows) != len(fx.ExpectedLivermore.Rows) {
			t.Fatalf("len(rows)=%d, want %d", len(gotRows), len(fx.ExpectedLivermore.Rows))
		}
		for i, wr := range fx.ExpectedLivermore.Rows {
			assertRowMatchesGolden(t, wr["symbol"].(string), gotRows[i], wr, nil)
		}
	})

	// US Stage 2 prefilter
	preRows, preStats := PreFilterUSStage2(candidates)
	t.Run("stage2_prefilter", func(t *testing.T) {
		for k, wv := range fx.ExpectedStage2Prefilter.Stats {
			if preStats[k] != wv {
				t.Errorf("stats[%q]: got %d, want %d", k, preStats[k], wv)
			}
		}
		if len(preRows) != len(fx.ExpectedStage2Prefilter.Rows) {
			t.Fatalf("len(rows)=%d, want %d", len(preRows), len(fx.ExpectedStage2Prefilter.Rows))
		}
		for i, wr := range fx.ExpectedStage2Prefilter.Rows {
			assertRowMatchesGolden(t, wr["symbol"].(string), preRows[i], wr, nil)
		}
	})

	ohlcvMap := make(map[string][]Bar, len(fx.OHLCVMap))
	for sym, seriesName := range fx.OHLCVMap {
		ohlcvMap[sym] = fx.Series[seriesName]
	}

	// Deliberate Go contract enhancement: VerifyUSStage2 attaches trade_date for 30-trading-day appearance tracking.
	skipExtra := map[string]bool{"trade_date": true}

	for _, tc := range []struct {
		name        string
		cleanFilter bool
		want        verifyExpected
	}{
		{"stage2_verified_raw", false, fx.ExpectedStage2VerifiedRaw},
		{"stage2_verified_clean", true, fx.ExpectedStage2VerifiedClean},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gotRows, dSlope, dChop, dMiss, dQual := VerifyUSStage2(preRows, ohlcvMap, 7, tc.cleanFilter)
			if dSlope != tc.want.Drops["slope"] {
				t.Errorf("drop_sma_slope: got %d, want %d", dSlope, tc.want.Drops["slope"])
			}
			if dChop != tc.want.Drops["chop"] {
				t.Errorf("drop_ma_chop: got %d, want %d", dChop, tc.want.Drops["chop"])
			}
			if dMiss != tc.want.Drops["missing"] {
				t.Errorf("drop_yf_missing: got %d, want %d", dMiss, tc.want.Drops["missing"])
			}
			if dQual != tc.want.Drops["quality"] {
				t.Errorf("drop_chart_quality: got %d, want %d", dQual, tc.want.Drops["quality"])
			}
			if len(gotRows) != len(tc.want.Rows) {
				t.Fatalf("len(rows)=%d, want %d", len(gotRows), len(tc.want.Rows))
			}
			for i, wr := range tc.want.Rows {
				assertRowMatchesGolden(t, wr["symbol"].(string), gotRows[i], wr, skipExtra)
				if td, ok := gotRows[i]["trade_date"].(string); !ok || td == "" {
					t.Errorf("%s: expected non-empty trade_date", wr["symbol"])
				}
			}
		})
	}
}
