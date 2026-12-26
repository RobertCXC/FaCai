package screener

import (
	"math"
	"sort"
	"strings"
	"time"
)

// BlacklistedUSSymbols excludes mega-cap QQQM core overlap holdings (from livermore_sync.py).
var BlacklistedUSSymbols = map[string]bool{
	"AAPL":  true,
	"MSFT":  true,
	"NVDA":  true,
	"AMZN":  true,
	"MU":    true,
	"META":  true,
	"TSLA":  true,
	"AMD":   true,
	"WMT":   true,
	"GOOGL": true,
	"GOOG":  true,
	"SPCX":  true,
	"AVGO":  true,
	"COST":  true,
	"CSCO":  true,
	"PLTR":  true,
}

func shanghaiToday() time.Time {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.Now()
	}
	return time.Now().In(loc)
}

func yyyymmdd(t time.Time) int {
	return t.Year()*10000 + int(t.Month())*100 + t.Day()
}

// PrefilterAShare performs snapshot-level screening matching ashare_screener.prefilter_snapshot.
// Pass a zero today time to default to the current date in Asia/Shanghai.
func PrefilterAShare(rows []AShareCandidate, params AShareParams, today time.Time) ([]AShareCandidate, map[string]int) {
	if today.IsZero() {
		today = shanghaiToday()
	}
	strategy := params.Strategy
	if strategy == "" {
		strategy = DefaultStrategy
	}

	stats := map[string]int{
		"raw":              len(rows),
		"drop_board":       0,
		"drop_st_new":      0,
		"drop_invalid":     0,
		"drop_mcap_price":  0,
		"drop_liquidity":   0,
		"drop_crash_limit": 0,
		"drop_momentum":    0,
		"pool":             0,
	}

	cutoff := today.AddDate(0, 0, -365)
	cutoffYMD := yyyymmdd(cutoff)
	minMCapYuan := params.MinMCap * 1e8
	minDayAmountYuan := math.Max(2e7, params.MinAvgAmount*1e8*0.30)

	candidates := make([]AShareCandidate, 0, len(rows))
	for _, row := range rows {
		board := row.Board
		if board == "" {
			board = ClassifyBoard(row.Code)
			row.Board = board
		}
		if board != "沪主板" && board != "深主板" && board != "创业板" && board != "科创板" {
			stats["drop_board"]++
			continue
		}
		if !params.IncludeGEM && board == "创业板" {
			stats["drop_board"]++
			continue
		}
		if !params.IncludeSTAR && board == "科创板" {
			stats["drop_board"]++
			continue
		}
		if IsExcludedAShareName(row.Name) {
			stats["drop_st_new"]++
			continue
		}
		if row.State == "S" || row.State == "D" {
			stats["drop_invalid"]++
			continue
		}
		if row.ListDate != nil && *row.ListDate > cutoffYMD {
			stats["drop_st_new"]++
			continue
		}

		if !validPtrFloat(row.Close) || !validPtrFloat(row.ChangePct) ||
			!validPtrFloat(row.AmountYuan) || !validPtrFloat(row.MCapYuan) ||
			!validPtrFloat(row.VolumeHand) {
			stats["drop_invalid"]++
			continue
		}
		closeF := *row.Close
		chgF := *row.ChangePct
		amtF := *row.AmountYuan
		mcapF := *row.MCapYuan
		volF := *row.VolumeHand

		if closeF <= 0 || volF <= 0 || amtF <= 0 {
			stats["drop_invalid"]++
			continue
		}
		if closeF < params.MinPrice || mcapF < minMCapYuan {
			stats["drop_mcap_price"]++
			continue
		}
		if amtF < minDayAmountYuan {
			stats["drop_liquidity"]++
			continue
		}

		crashLimit := -2.0
		switch strategy {
		case "n_pullback":
			crashLimit = -3.0
		case "vcp":
			crashLimit = -4.5
		case "ep_htf", "weekly_breakout":
			crashLimit = -3.5
		case "pocket_pivot":
			crashLimit = 1.0
		case "stage2":
			crashLimit = -3.0
		}

		isOneWordLimitUp := chgF >= 9.5 && (
			(validPtrFloat(row.AmplitudePct) && *row.AmplitudePct <= 0.01) ||
				(validPtrFloat(row.High) && validPtrFloat(row.Low) && *row.High == *row.Low))
		if chgF < crashLimit || isOneWordLimitUp {
			stats["drop_crash_limit"]++
			continue
		}

		switch strategy {
		case "stage2":
			if (validPtrFloat(row.Perf60D) && *row.Perf60D <= 0) ||
				(validPtrFloat(row.Perf52W) && *row.Perf52W <= 0) {
				stats["drop_momentum"]++
				continue
			}
		case "livermore":
			if (validPtrFloat(row.VolRatio) && *row.VolRatio < 1.5) ||
				(validPtrFloat(row.Perf60D) && *row.Perf60D < -15.0) {
				stats["drop_momentum"]++
				continue
			}
		case "vcp":
			if (validPtrFloat(row.Perf60D) && *row.Perf60D < -8.0) ||
				(validPtrFloat(row.Perf52W) && *row.Perf52W <= 0) {
				stats["drop_momentum"]++
				continue
			}
		case "pocket_pivot":
			if chgF > 12.0 ||
				(validPtrFloat(row.VolRatio) && *row.VolRatio < 0.75) ||
				(validPtrFloat(row.Perf60D) && *row.Perf60D < -20.0) ||
				(validPtrFloat(row.Perf52W) && *row.Perf52W < -25.0) {
				stats["drop_momentum"]++
				continue
			}
		case "n_pullback":
			if chgF > 7.5 || (validPtrFloat(row.Perf60D) && *row.Perf60D <= -2.0) {
				stats["drop_momentum"]++
				continue
			}
		case "ep_htf":
			if chgF < 6.5 && validPtrFloat(row.Perf60D) && *row.Perf60D < 5.0 {
				stats["drop_momentum"]++
				continue
			}
			if chgF >= 6.5 && validPtrFloat(row.VolRatio) && *row.VolRatio < 1.2 {
				stats["drop_momentum"]++
				continue
			}
		case "weekly_breakout":
			if (validPtrFloat(row.Perf60D) && *row.Perf60D < -6.0) ||
				(validPtrFloat(row.Perf52W) && *row.Perf52W > 95.0) {
				stats["drop_momentum"]++
				continue
			}
		}

		candidates = append(candidates, row)
	}

	valOr := func(p *float64, fallback float64) float64 {
		if validPtrFloat(p) {
			return *p
		}
		return fallback
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		switch strategy {
		case "stage2", "vcp", "n_pullback":
			p60a, p60b := valOr(a.Perf60D, -999.0), valOr(b.Perf60D, -999.0)
			if p60a != p60b {
				return p60a > p60b
			}
			p52a, p52b := valOr(a.Perf52W, -999.0), valOr(b.Perf52W, -999.0)
			if p52a != p52b {
				return p52a > p52b
			}
			return valOr(a.AmountYuan, 0.0) > valOr(b.AmountYuan, 0.0)
		case "livermore", "pocket_pivot":
			vra, vrb := valOr(a.VolRatio, 0.0), valOr(b.VolRatio, 0.0)
			if vra != vrb {
				return vra > vrb
			}
			return valOr(a.AmountYuan, 0.0) > valOr(b.AmountYuan, 0.0)
		case "ep_htf":
			sa := math.Max(valOr(a.ChangePct, 0.0)*3.5, valOr(a.Perf60D, -999.0))
			sb := math.Max(valOr(b.ChangePct, 0.0)*3.5, valOr(b.Perf60D, -999.0))
			if sa != sb {
				return sa > sb
			}
			return valOr(a.AmountYuan, 0.0) > valOr(b.AmountYuan, 0.0)
		default:
			// weekly_breakout
			ma := 0.5
			if valOr(a.Perf60D, 0.0) > 2.0 {
				ma = 1.0
			}
			mb := 0.5
			if valOr(b.Perf60D, 0.0) > 2.0 {
				mb = 1.0
			}
			vra := a.VolRatio
			vrb := b.VolRatio
			va := 1.0
			if validPtrFloat(vra) && *vra != 0 {
				va = *vra
			}
			vb := 1.0
			if validPtrFloat(vrb) && *vrb != 0 {
				vb = *vrb
			}
			sa, sb := va*ma, vb*mb
			if sa != sb {
				return sa > sb
			}
			p60a, p60b := valOr(a.Perf60D, -999.0), valOr(b.Perf60D, -999.0)
			if p60a != p60b {
				return p60a > p60b
			}
			return valOr(a.AmountYuan, 0.0) > valOr(b.AmountYuan, 0.0)
		}
	})

	if params.ScanLimit > 0 && len(candidates) > params.ScanLimit {
		candidates = candidates[:params.ScanLimit]
	}
	stats["pool"] = len(candidates)
	return candidates, stats
}

// ClassifyAShareStage2Pattern matches ashare_screener.classify_stage2_pattern.
func ClassifyAShareStage2Pattern(row map[string]any) string {
	relVol := mapFloat(row, "relative_volume_10d", 0.0)
	changePct := mapFloat(row, "change_pct", 0.0)
	distSMA10 := mapFloat(row, "dist_sma10_pct", 0.0)
	pctFromHi := mapFloat(row, "pct_from_52w_high", -99.0)
	contraction, hasContraction := mapOptFloat(row, "vol_contraction_ratio")
	volRatio, hasVolRatio := mapOptFloat(row, "vol_5_30_ratio")

	if changePct >= 9.8 {
		return "涨停突破"
	}
	if relVol >= 1.5 && changePct > 0 {
		return "放量突破"
	}
	if hasContraction && hasVolRatio && contraction < 0.85 && volRatio < 0.90 && pctFromHi >= -15.0 {
		return "缩量整理(VCP潜力)"
	}
	if math.Abs(distSMA10) <= 3.0 {
		return "回踩10日线"
	}
	return "第二阶段多头"
}

// ClassifyUSStage2Pattern matches livermore_sync.classify_stage2_pattern.
func ClassifyUSStage2Pattern(row map[string]any) string {
	relVol := mapFloat(row, "relative_volume_10d", 0.0)
	changePct := mapFloat(row, "change_pct", 0.0)
	distSMA10 := mapFloat(row, "dist_sma10_pct", 0.0)
	pctFromHi := mapFloat(row, "pct_from_52w_high", -99.0)
	contraction, hasContraction := mapOptFloat(row, "vol_contraction_ratio")
	volRatio, hasVolRatio := mapOptFloat(row, "vol_5_30_ratio")

	if relVol >= 1.5 && changePct > 0 {
		return "放量突破"
	}
	if hasContraction && hasVolRatio && contraction < 0.85 && volRatio < 0.90 && pctFromHi >= -15.0 {
		return "缩量整理(VCP潜力)"
	}
	if math.Abs(distSMA10) <= 3.0 {
		return "回踩10日线"
	}
	return "第二阶段多头"
}

// EvaluateAShareStage2 ports ashare_screener.evaluate_stage2_stock exactly.
func EvaluateAShareStage2(
	item AShareCandidate,
	bars []Bar,
	alignDays int,
	minAvgAmountYi float64,
	cleanChartFilter bool,
) (map[string]any, string) {
	n := len(bars)
	if n < 230 {
		return nil, "drop_kline_short"
	}
	_, highs, lows, closes, vols, amts := extractColumns(bars)

	latestClose := closes[n-1]
	prevClose := closes[n-2]
	if !isFinite(latestClose) || !isFinite(prevClose) || latestClose <= 0 || prevClose <= 0 {
		return nil, "drop_kline_short"
	}

	avgAmt20Yi := MeanSlice(amts[n-20:]) / 1e8
	if !isFinite(avgAmt20Yi) || avgAmt20Yi < minAvgAmountYi {
		return nil, "drop_avg_amount"
	}

	sma10 := SMA(closes, 10)[n-1]
	sma50 := SMA(closes, 50)[n-1]
	sma150 := SMA(closes, 150)[n-1]
	sma200 := SMA(closes, 200)[n-1]
	if !isFinite(sma10) || !isFinite(sma50) || !isFinite(sma150) || !isFinite(sma200) ||
		sma10 <= 0 || sma50 <= 0 || sma150 <= 0 || sma200 <= 0 {
		return nil, "drop_kline_short"
	}

	distSMA10Pct := RoundHalfEven((latestClose-sma10)/sma10*100.0, 2)
	if !(latestClose > sma50 && sma10 > sma50 && sma50 > sma150 && sma150 > sma200 && distSMA10Pct >= -2.0) {
		return nil, "drop_ma_align"
	}

	win52w := 250
	if n < win52w {
		win52w = n
	}
	hi52 := MaxSlice(highs[n-win52w:])
	lo52 := MinSlice(lows[n-win52w:])
	if !isFinite(hi52) || !isFinite(lo52) || hi52 <= 0 || lo52 <= 0 {
		return nil, "drop_kline_short"
	}
	if latestClose < lo52*1.30 || latestClose < hi52*0.75 {
		return nil, "drop_52w_pos"
	}

	idx3m := max(0, n-61)
	idx6m := max(0, n-121)
	idx1y := max(0, n-241)
	c3m, c6m, c1y := closes[idx3m], closes[idx6m], closes[idx1y]
	if !isFinite(c3m) || !isFinite(c6m) || !isFinite(c1y) || c3m <= 0 || c6m <= 0 || c1y <= 0 {
		return nil, "drop_kline_short"
	}

	perf3m := (latestClose - c3m) / c3m * 100.0
	perf6m := (latestClose - c6m) / c6m * 100.0
	perf1y := (latestClose - c1y) / c1y * 100.0
	if perf6m <= 0 || perf1y <= 0 {
		return nil, "drop_perf_neg"
	}

	ok200, sma200Valid := IsSMARising(closes, 200, []int{5, 20}, true)
	ok150, _ := IsSMARising(closes, 150, []int{5, 10}, true)
	ok50, _ := IsSMARising(closes, 50, []int{5, 10}, true)
	if !(ok200 && ok150 && ok50) {
		return nil, "drop_sma_slope"
	}

	alignedDays, distMA5 := CountSustainedMAAlignment(closes)
	if alignedDays < alignDays || distMA5 == nil || *distMA5 < -2.0 {
		return nil, "drop_ma_chop"
	}

	sma200Now := sma200Valid[len(sma200Valid)-1]
	sma200_1mAgo := sma200Valid[len(sma200Valid)-21]
	sma200_1mChgPct := RoundHalfEven((sma200Now-sma200_1mAgo)/sma200_1mAgo*100.0, 2)

	contractionRatio := computeContractionRatio(highs, lows, closes)
	vol5To30 := computeVol5To30Ratio(vols)
	relVol10d := RelativeVolume10D(vols, false)

	var changePct float64
	if validPtrFloat(item.ChangePct) {
		changePct = *item.ChangePct
	} else {
		changePct = RoundHalfEven((latestClose-prevClose)/prevClose*100.0, 2)
	}

	pctFrom52WHigh := RoundHalfEven((latestClose-hi52)/hi52*100.0, 2)
	pctAbove52WLow := RoundHalfEven((latestClose-lo52)/lo52*100.0, 2)
	rsScore := RoundHalfEven(0.4*perf3m+0.3*perf6m+0.3*perf1y, 2)

	quality := EvaluateChartQuality(bars, MarketAShare, "stage2")
	if cleanChartFilter && !quality.Passed {
		return nil, "drop_chart_quality"
	}

	var turnoverPct any
	if validPtrFloat(item.TurnoverPct) {
		turnoverPct = RoundHalfEven(*item.TurnoverPct, 2)
	}
	var mcapYi any
	if validPtrFloat(item.MCapYuan) && *item.MCapYuan != 0 {
		mcapYi = RoundHalfEven(*item.MCapYuan/1e8, 2)
	}
	var contractionAny any
	if contractionRatio != nil {
		contractionAny = *contractionRatio
	}
	var vol5To30Any any
	if vol5To30 != nil {
		vol5To30Any = *vol5To30
	}

	board := item.Board
	if board == "" {
		board = ClassifyBoard(item.Code)
	}

	row := map[string]any{
		"code":                  item.Code,
		"name":                  item.Name,
		"board":                 board,
		"trade_date":            bars[n-1].Date,
		"close":                 RoundHalfEven(latestClose, 2),
		"change_pct":            RoundHalfEven(changePct, 2),
		"rs_score":              rsScore,
		"perf_3m_pct":           RoundHalfEven(perf3m, 2),
		"perf_6m_pct":           RoundHalfEven(perf6m, 2),
		"perf_1y_pct":           RoundHalfEven(perf1y, 2),
		"pct_from_52w_high":     pctFrom52WHigh,
		"pct_above_52w_low":     pctAbove52WLow,
		"relative_volume_10d":   relVol10d,
		"turnover_pct":          turnoverPct,
		"amount_20d_avg_yi":     RoundHalfEven(avgAmt20Yi, 2),
		"market_cap_yi":         mcapYi,
		"SMA10":                 RoundHalfEven(sma10, 2),
		"SMA50":                 RoundHalfEven(sma50, 2),
		"SMA150":                RoundHalfEven(sma150, 2),
		"SMA200":                RoundHalfEven(sma200, 2),
		"aligned_days":          alignedDays,
		"dist_ma5_pct":          *distMA5,
		"dist_sma10_pct":        distSMA10Pct,
		"sma200_1m_chg_pct":     sma200_1mChgPct,
		"vol_contraction_ratio": contractionAny,
		"vol_5_30_ratio":        vol5To30Any,
		"chart_quality_score":   quality.Score,
		"overhead_supply_pct":   quality.OverhangRatio,
		"pattern_tag":           "",
		"stop_loss_7pct":        RoundHalfEven(latestClose*0.93, 2),
	}
	row["pattern_tag"] = ClassifyAShareStage2Pattern(row)
	return CleanMap(row), "kept"
}

// PreFilterUSStage2 ports the snapshot filtering stage of livermore_sync.filter_stage2_candidates.
// Returned candidates are sorted descending by rs_score.
func PreFilterUSStage2(rows []USCandidate) ([]map[string]any, map[string]int) {
	stats := map[string]int{
		"raw":                len(rows),
		"blacklisted":        0,
		"invalid_data":       0,
		"drop_ma_align":      0,
		"drop_52w_pos":       0,
		"drop_crash":         0,
		"drop_spike":         0,
		"drop_sma_slope":     0,
		"drop_ma_chop":       0,
		"drop_yf_missing":    0,
		"drop_chart_quality": 0,
		"kept":               0,
	}

	preFiltered := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		ticker := strings.ToUpper(strings.TrimSpace(r.Symbol))
		if ticker == "" {
			stats["invalid_data"]++
			continue
		}
		if BlacklistedUSSymbols[ticker] {
			stats["blacklisted"]++
			continue
		}

		if !validPtrFloat(r.Close) || !validPtrFloat(r.ChangePct) ||
			!validPtrFloat(r.SMA10) || !validPtrFloat(r.SMA50) ||
			!validPtrFloat(r.SMA150) || !validPtrFloat(r.SMA200) ||
			!validPtrFloat(r.High52W) || !validPtrFloat(r.Low52W) {
			stats["invalid_data"]++
			continue
		}

		closeF := *r.Close
		changeF := *r.ChangePct
		sma10F := *r.SMA10
		sma50F := *r.SMA50
		sma150F := *r.SMA150
		sma200F := *r.SMA200
		hi52F := *r.High52W
		lo52F := *r.Low52W

		relVolF := derefFloat(r.RelativeVolume10D, 0.0)
		avgVolF := derefFloat(r.AvgVolume30D, 0.0)
		mcapF := derefFloat(r.MarketCap, 0.0)
		perf3m := derefFloat(r.Perf3M, 0.0)
		perf6m := derefFloat(r.Perf6M, 0.0)
		perfY := derefFloat(r.Perf1Y, 0.0)

		if closeF <= 0 || sma10F <= 0 || hi52F <= 0 || lo52F <= 0 {
			stats["invalid_data"]++
			continue
		}

		distSMA10Pct := RoundHalfEven((closeF-sma10F)/sma10F*100.0, 2)
		if !(closeF > sma50F && sma10F > sma50F && sma50F > sma150F && sma150F > sma200F && distSMA10Pct >= -2.0) {
			stats["drop_ma_align"]++
			continue
		}

		if closeF < lo52F*1.30 || closeF < hi52F*0.75 {
			stats["drop_52w_pos"]++
			continue
		}

		if changeF < -3.0 {
			stats["drop_crash"]++
			continue
		}
		if changeF > 25.0 {
			stats["drop_spike"]++
			continue
		}

		pctFrom52WHigh := RoundHalfEven((closeF-hi52F)/hi52F*100.0, 2)
		pctAbove52WLow := RoundHalfEven((closeF-lo52F)/lo52F*100.0, 2)
		rsScore := RoundHalfEven(0.4*perf3m+0.3*perf6m+0.3*perfY, 2)

		item := map[string]any{
			"symbol":                ticker,
			"longbridge_symbol":     ticker + ".US",
			"name":                  r.Name,
			"exchange":              r.Exchange,
			"close":                 RoundHalfEven(closeF, 2),
			"change_pct":            RoundHalfEven(changeF, 2),
			"rs_score":              rsScore,
			"perf_3m_pct":           RoundHalfEven(perf3m, 2),
			"perf_6m_pct":           RoundHalfEven(perf6m, 2),
			"perf_1y_pct":           RoundHalfEven(perfY, 2),
			"pct_from_52w_high":     pctFrom52WHigh,
			"pct_above_52w_low":     pctAbove52WLow,
			"relative_volume_10d":   RoundHalfEven(relVolF, 2),
			"avg_volume_30d":        int(RoundHalfEven(avgVolF, 0)),
			"market_cap_b":          RoundHalfEven(mcapF/1e9, 2),
			"SMA10":                 RoundHalfEven(sma10F, 2),
			"SMA50":                 RoundHalfEven(sma50F, 2),
			"SMA150":                RoundHalfEven(sma150F, 2),
			"SMA200":                RoundHalfEven(sma200F, 2),
			"aligned_days":          nil,
			"dist_ma5_pct":          nil,
			"sma200_1m_chg_pct":     nil,
			"vol_contraction_ratio": nil,
			"vol_5_30_ratio":        nil,
			"dist_sma10_pct":        distSMA10Pct,
			"pattern_tag":           "",
			"stop_loss_7pct":        RoundHalfEven(closeF*0.93, 2),
		}
		item["pattern_tag"] = ClassifyUSStage2Pattern(item)
		preFiltered = append(preFiltered, CleanMap(item))
	}

	stats["kept"] = len(preFiltered)
	sort.SliceStable(preFiltered, func(i, j int) bool {
		return mapFloat(preFiltered[i], "rs_score", -math.MaxFloat64) > mapFloat(preFiltered[j], "rs_score", -math.MaxFloat64)
	})
	return preFiltered, stats
}

// VerifyUSStage2 verifies pre-filtered US Stage 2 candidates against daily OHLCV bars,
// matching livermore_sync.verify_sma200_and_vcp_with_yfinance and registry._verify_stage2_from_ohlcv_map.
// Returns (verifiedRows, dropSlope, dropChop, dropMissing, dropChartQuality).
func VerifyUSStage2(
	candidates []map[string]any,
	ohlcvMap map[string][]Bar,
	alignDays int,
	cleanChartFilter bool,
) ([]map[string]any, int, int, int, int) {
	verified := make([]map[string]any, 0, len(candidates))
	dropSlope := 0
	dropChop := 0
	dropMissing := 0
	dropQuality := 0

	for _, item := range candidates {
		sym, _ := item["symbol"].(string)
		key := strings.ReplaceAll(sym, ".", "-")
		bars, ok := ohlcvMap[key]
		if !ok || len(bars) < 225 {
			dropMissing++
			continue
		}

		_, highs, lows, closes, vols, _ := extractColumns(bars)

		ok200, sma200 := IsSMARising(closes, 200, []int{5, 20}, true)
		ok150, _ := IsSMARising(closes, 150, []int{5, 10}, true)
		ok50, _ := IsSMARising(closes, 50, []int{5, 10}, true)
		if !(ok200 && ok150 && ok50) {
			dropSlope++
			continue
		}

		alignedDays, distMA5 := CountSustainedMAAlignment(closes)
		if alignedDays < alignDays || distMA5 == nil || *distMA5 < -2.0 {
			dropChop++
			continue
		}

		quality := EvaluateChartQuality(bars, MarketUS, "stage2")
		if cleanChartFilter && !quality.Passed {
			dropQuality++
			continue
		}

		sma200Now := sma200[len(sma200)-1]
		sma200_1mAgo := sma200[len(sma200)-21]
		sma200_1mChgPct := RoundHalfEven((sma200Now-sma200_1mAgo)/sma200_1mAgo*100.0, 2)

		contractionRatio := computeContractionRatio(highs, lows, closes)
		vol5To30 := computeVol5To30Ratio(vols)

		enriched := make(map[string]any, len(item)+6)
		for k, v := range item {
			enriched[k] = v
		}
		enriched["trade_date"] = bars[len(bars)-1].Date
		enriched["aligned_days"] = alignedDays
		enriched["dist_ma5_pct"] = *distMA5
		enriched["sma200_1m_chg_pct"] = sma200_1mChgPct
		if contractionRatio != nil {
			enriched["vol_contraction_ratio"] = *contractionRatio
		} else {
			enriched["vol_contraction_ratio"] = nil
		}
		if vol5To30 != nil {
			enriched["vol_5_30_ratio"] = *vol5To30
		} else {
			enriched["vol_5_30_ratio"] = nil
		}
		enriched["chart_quality_score"] = quality.Score
		enriched["overhead_supply_pct"] = quality.OverhangRatio
		enriched["pattern_tag"] = ClassifyUSStage2Pattern(enriched)
		verified = append(verified, CleanMap(enriched))
	}
	return verified, dropSlope, dropChop, dropMissing, dropQuality
}

func derefFloat(p *float64, fallback float64) float64 {
	if validPtrFloat(p) {
		return *p
	}
	return fallback
}

func mapOptFloat(m map[string]any, key string) (float64, bool) {
	v, ok := m[key]
	if !ok || v == nil {
		return 0, false
	}
	switch tv := v.(type) {
	case float64:
		if !isFinite(tv) {
			return 0, false
		}
		return tv, true
	case int:
		return float64(tv), true
	case int64:
		return float64(tv), true
	default:
		return 0, false
	}
}

func mapFloat(m map[string]any, key string, fallback float64) float64 {
	if v, ok := mapOptFloat(m, key); ok {
		return v
	}
	return fallback
}
