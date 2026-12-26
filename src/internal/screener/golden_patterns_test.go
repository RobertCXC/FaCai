package screener

import "testing"

func TestGoldenChartPatternsAShare(t *testing.T) {
	type patternCase struct {
		Name             string         `json:"name"`
		Strategy         string         `json:"strategy"`
		Series           string         `json:"series"`
		CleanChartFilter bool           `json:"clean_chart_filter"`
		ExpectedReason   string         `json:"expected_reason"`
		ExpectedRow      map[string]any `json:"expected_row"`
	}
	type wrapperCase struct {
		Name             string          `json:"name"`
		Strategy         string          `json:"strategy"`
		Series           string          `json:"series"`
		MinAvgAmountYi   float64         `json:"min_avg_amount_yi"`
		CleanChartFilter bool            `json:"clean_chart_filter"`
		Candidate        AShareCandidate `json:"candidate"`
		ExpectedReason   string          `json:"expected_reason"`
		ExpectedRow      map[string]any  `json:"expected_row"`
	}
	type fixture struct {
		Series       map[string][]Bar `json:"series"`
		Cases        []patternCase    `json:"cases"`
		WrapperCases []wrapperCase    `json:"wrapper_cases"`
	}

	var fx fixture
	loadGoldenJSON(t, "chart_patterns_ashare.json", &fx)
	if len(fx.Cases) == 0 {
		t.Fatal("no ashare chart pattern cases found")
	}

	for _, tc := range fx.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			bars := fx.Series[tc.Series]
			gotRow, gotReason, err := EvaluateChartStrategy(tc.Strategy, bars, MarketAShare, tc.CleanChartFilter)
			if err != nil {
				t.Fatalf("EvaluateChartStrategy(%s) error: %v", tc.Strategy, err)
			}
			if gotReason != tc.ExpectedReason {
				t.Errorf("reason: got %q, want %q", gotReason, tc.ExpectedReason)
			}
			if tc.ExpectedRow == nil {
				if gotRow != nil {
					t.Errorf("row: got %v, want nil", gotRow)
				}
				return
			}
			if gotRow == nil {
				t.Fatalf("row: got nil, want %v", tc.ExpectedRow)
			}
			assertRowMatchesGolden(t, tc.Name, gotRow, tc.ExpectedRow, nil)
		})
	}

	for _, tc := range fx.WrapperCases {
		t.Run(tc.Name, func(t *testing.T) {
			bars := fx.Series[tc.Series]
			gotRow, gotReason := EvaluateAShareChartPattern(tc.Candidate, bars, tc.Strategy, tc.MinAvgAmountYi, tc.CleanChartFilter)
			if gotReason != tc.ExpectedReason {
				t.Errorf("wrapper reason: got %q, want %q", gotReason, tc.ExpectedReason)
			}
			if tc.ExpectedRow == nil {
				if gotRow != nil {
					t.Errorf("wrapper row: got %v, want nil", gotRow)
				}
				return
			}
			if gotRow == nil {
				t.Fatalf("wrapper row: got nil, want %v", tc.ExpectedRow)
			}
			assertRowMatchesGolden(t, tc.Name, gotRow, tc.ExpectedRow, nil)
		})
	}
}

func TestGoldenChartPatternsUS(t *testing.T) {
	type rawUSRow struct {
		Symbol            string   `json:"name"`
		Name              string   `json:"description"`
		Exchange          string   `json:"exchange"`
		Close             *float64 `json:"close"`
		ChangePct         *float64 `json:"change"`
		AvgVolume30D      *float64 `json:"average_volume_30d_calc"`
		MarketCap         *float64 `json:"market_cap_basic"`
		High52W           *float64 `json:"price_52_week_high"`
		Low52W            *float64 `json:"price_52_week_low"`
	}
	type patternCase struct {
		Name             string         `json:"name"`
		Strategy         string         `json:"strategy"`
		Series           string         `json:"series"`
		CleanChartFilter bool           `json:"clean_chart_filter"`
		ExpectedReason   string         `json:"expected_reason"`
		ExpectedRow      map[string]any `json:"expected_row"`
	}
	type registryCase struct {
		Strategy      string           `json:"strategy"`
		ExpectedStats map[string]int   `json:"expected_stats"`
		ExpectedRows  []map[string]any `json:"expected_rows"`
	}
	type fixture struct {
		Series        map[string][]Bar  `json:"series"`
		Cases         []patternCase     `json:"cases"`
		USRawRows     []rawUSRow        `json:"us_raw_rows"`
		OHLCVMap      map[string]string `json:"ohlcv_map"`
		RegistryCases []registryCase    `json:"registry_cases"`
	}

	var fx fixture
	loadGoldenJSON(t, "chart_patterns_us.json", &fx)
	if len(fx.Cases) == 0 {
		t.Fatal("no us chart pattern cases found")
	}

	for _, tc := range fx.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			bars := fx.Series[tc.Series]
			gotRow, gotReason, err := EvaluateChartStrategy(tc.Strategy, bars, MarketUS, tc.CleanChartFilter)
			if err != nil {
				t.Fatalf("EvaluateChartStrategy(%s) error: %v", tc.Strategy, err)
			}
			if gotReason != tc.ExpectedReason {
				t.Errorf("reason: got %q, want %q", gotReason, tc.ExpectedReason)
			}
			if tc.ExpectedRow == nil {
				if gotRow != nil {
					t.Errorf("row: got %v, want nil", gotRow)
				}
				return
			}
			if gotRow == nil {
				t.Fatalf("row: got nil, want %v", tc.ExpectedRow)
			}
			assertRowMatchesGolden(t, tc.Name, gotRow, tc.ExpectedRow, nil)
		})
	}

	candidates := make([]USCandidate, len(fx.USRawRows))
	for i, r := range fx.USRawRows {
		candidates[i] = USCandidate{
			Symbol:       r.Symbol,
			Name:         r.Name,
			Exchange:     r.Exchange,
			Close:        r.Close,
			ChangePct:    r.ChangePct,
			AvgVolume30D: r.AvgVolume30D,
			MarketCap:    r.MarketCap,
			High52W:      r.High52W,
			Low52W:       r.Low52W,
		}
	}
	ohlcvMap := make(map[string][]Bar, len(fx.OHLCVMap))
	for sym, sname := range fx.OHLCVMap {
		ohlcvMap[sym] = fx.Series[sname]
	}

	for _, tc := range fx.RegistryCases {
		t.Run("registry_"+tc.Strategy, func(t *testing.T) {
			pool, stats := PreFilterUSChartPattern(tc.Strategy, candidates, 30)
			gotRows, gotStats := VerifyUSChartPattern(tc.Strategy, pool, ohlcvMap, true, stats)
			gotRows = sortAndTrimResultsMulti(gotRows, []string{"setup_score", "rs_score"}, 30)

			for k, wv := range tc.ExpectedStats {
				// Python commit d330ffd4 tightened US ep_htf prefilter to drop change < -3.5%,
				// so the -7.0% golden fixture row is now rejected at pre-filter instead of yfinance lookup.
				if tc.Strategy == "ep_htf" {
					if k == "drop_pre_filter" && wv == 0 {
						wv = 1
					} else if k == "drop_yf_missing" && wv == 2 {
						wv = 1
					}
				}
				if gotStats[k] != wv {
					t.Errorf("stats[%q]: got %d, want %d", k, gotStats[k], wv)
				}
			}
			if len(gotRows) != len(tc.ExpectedRows) {
				t.Fatalf("len(rows)=%d, want %d", len(gotRows), len(tc.ExpectedRows))
			}
			for i, wr := range tc.ExpectedRows {
				assertRowMatchesGolden(t, tc.Strategy+"/"+wr["symbol"].(string), gotRows[i], wr, nil)
			}
		})
	}
}
