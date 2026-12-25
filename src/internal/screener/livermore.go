package screener

import (
	"math"
	"sort"
	"strings"
)

// EvaluateAShareLivermore ports ashare_screener.evaluate_livermore_stock exactly.
func EvaluateAShareLivermore(
	item AShareCandidate,
	bars []Bar,
	minAvgAmountYi float64,
	cleanChartFilter bool,
) (map[string]any, string) {
	n := len(bars)
	if n < 205 {
		return nil, "drop_kline_short"
	}
	_, _, _, closes, vols, amts := extractColumns(bars)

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
	sma200 := SMA(closes, 200)[n-1]
	if !isFinite(sma10) || !isFinite(sma50) || !isFinite(sma200) ||
		sma10 <= 0 || sma50 <= 0 || sma200 <= 0 {
		return nil, "drop_kline_short"
	}

	if !(latestClose > sma50 && sma50 > sma200) {
		return nil, "drop_ma_align"
	}

	relVol10d := RelativeVolume10D(vols, false)
	if relVol10d < 1.5 {
		return nil, "drop_rel_vol"
	}

	var changePct float64
	if validPtrFloat(item.ChangePct) {
		changePct = *item.ChangePct
	} else {
		changePct = RoundHalfEven((latestClose-prevClose)/prevClose*100.0, 2)
	}
	distSMA10Pct := RoundHalfEven((latestClose-sma10)/sma10*100.0, 2)

	var patternTag string
	switch {
	case changePct >= 9.8:
		patternTag = "涨停突破"
	case math.Abs(distSMA10Pct) <= 3.0:
		patternTag = "回踩10日线"
	default:
		patternTag = "放量突破"
	}

	quality := EvaluateChartQuality(bars, MarketAShare, "livermore")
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

	board := item.Board
	if board == "" {
		board = ClassifyBoard(item.Code)
	}

	row := map[string]any{
		"code":                item.Code,
		"name":                item.Name,
		"board":               board,
		"trade_date":          bars[n-1].Date,
		"close":               RoundHalfEven(latestClose, 2),
		"change_pct":          RoundHalfEven(changePct, 2),
		"relative_volume_10d": relVol10d,
		"turnover_pct":        turnoverPct,
		"amount_20d_avg_yi":   RoundHalfEven(avgAmt20Yi, 2),
		"market_cap_yi":       mcapYi,
		"SMA10":               RoundHalfEven(sma10, 2),
		"SMA50":               RoundHalfEven(sma50, 2),
		"SMA200":              RoundHalfEven(sma200, 2),
		"dist_sma10_pct":      distSMA10Pct,
		"chart_quality_score": quality.Score,
		"overhead_supply_pct": quality.OverhangRatio,
		"pattern_tag":         patternTag,
		"stop_loss_7pct":      RoundHalfEven(latestClose*0.93, 2),
	}
	return CleanMap(row), "kept"
}

// FilterUSLivermore ports livermore_sync.filter_livermore_candidates exactly.
// Returned rows are sorted descending by relative_volume_10d.
func FilterUSLivermore(rows []USCandidate) ([]map[string]any, map[string]int) {
	stats := map[string]int{
		"raw":          len(rows),
		"blacklisted":  0,
		"invalid_data": 0,
		"drop_crash":   0,
		"drop_spike":   0,
		"kept":         0,
	}

	filtered := make([]map[string]any, 0, len(rows))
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
			!validPtrFloat(r.SMA200) || !validPtrFloat(r.RelativeVolume10D) {
			stats["invalid_data"]++
			continue
		}

		closeF := *r.Close
		changeF := *r.ChangePct
		sma10F := *r.SMA10
		sma50F := *r.SMA50
		sma200F := *r.SMA200
		relVolF := *r.RelativeVolume10D
		avgVolF := derefFloat(r.AvgVolume30D, 0.0)
		mcapF := derefFloat(r.MarketCap, 0.0)

		if closeF <= 0 || sma10F <= 0 {
			stats["invalid_data"]++
			continue
		}
		if changeF < -2.0 {
			stats["drop_crash"]++
			continue
		}
		if changeF > 25.0 {
			stats["drop_spike"]++
			continue
		}

		distSMA10Pct := RoundHalfEven((closeF-sma10F)/sma10F*100.0, 2)
		patternTag := "放量突破"
		if math.Abs(distSMA10Pct) <= 3.0 {
			patternTag = "回踩10日线"
		}
		stopLoss7Pct := RoundHalfEven(closeF*0.93, 2)

		filtered = append(filtered, CleanMap(map[string]any{
			"symbol":              ticker,
			"longbridge_symbol":   ticker + ".US",
			"name":                r.Name,
			"exchange":            r.Exchange,
			"close":               RoundHalfEven(closeF, 2),
			"change_pct":          RoundHalfEven(changeF, 2),
			"relative_volume_10d": RoundHalfEven(relVolF, 2),
			"avg_volume_30d":      int(RoundHalfEven(avgVolF, 0)),
			"market_cap_b":        RoundHalfEven(mcapF/1e9, 2),
			"SMA10":               RoundHalfEven(sma10F, 2),
			"SMA50":               RoundHalfEven(sma50F, 2),
			"SMA200":              RoundHalfEven(sma200F, 2),
			"dist_sma10_pct":      distSMA10Pct,
			"pattern_tag":         patternTag,
			"stop_loss_7pct":      stopLoss7Pct,
		}))
	}

	stats["kept"] = len(filtered)
	sort.SliceStable(filtered, func(i, j int) bool {
		return mapFloat(filtered[i], "relative_volume_10d", -math.MaxFloat64) > mapFloat(filtered[j], "relative_volume_10d", -math.MaxFloat64)
	})
	return filtered, stats
}
