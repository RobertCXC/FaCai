package screener

import (
	"fmt"
	"math"
	"strings"
)

// ChartStrategyIDs lists the 5 pure price/volume chart pattern strategies in display order.
var ChartStrategyIDs = []string{
	"vcp",
	"pocket_pivot",
	"n_pullback",
	"ep_htf",
	"weekly_breakout",
}

// IsChartStrategy reports whether id is one of the 5 chart pattern strategies.
func IsChartStrategy(id string) bool {
	switch id {
	case "vcp", "pocket_pivot", "n_pullback", "ep_htf", "weekly_breakout":
		return true
	default:
		return false
	}
}

func optFloatAny(p *float64) any {
	if p == nil || !isFinite(*p) {
		return nil
	}
	return normalizeNegZero(*p)
}

// pyFloatOr matches Python's `float(val or fallback)` where nil and 0.0 both fall back.
func pyFloatOr(p *float64, fallback float64) float64 {
	if p == nil || !isFinite(*p) || *p == 0 {
		return fallback
	}
	return *p
}

// commonMetricsToMap serializes CommonMetrics using the exact keys produced by
// chart_patterns.compute_common_metrics.
func commonMetricsToMap(m CommonMetrics) map[string]any {
	return map[string]any{
		"trade_date":            m.TradeDate,
		"close":                 m.Close,
		"change_pct":            m.ChangePct,
		"rs_score":              m.RSScore,
		"perf_3m_pct":           optFloatAny(m.Perf3MPct),
		"perf_6m_pct":           optFloatAny(m.Perf6MPct),
		"perf_1y_pct":           optFloatAny(m.Perf1YPct),
		"pct_from_52w_high":     optFloatAny(m.PctFrom52WHigh),
		"pct_above_52w_low":     optFloatAny(m.PctAbove52WLow),
		"relative_volume_10d":   m.RelativeVolume10D,
		"SMA10":                 optFloatAny(m.SMA10),
		"SMA20":                 optFloatAny(m.SMA20),
		"SMA50":                 optFloatAny(m.SMA50),
		"SMA150":                optFloatAny(m.SMA150),
		"SMA200":                optFloatAny(m.SMA200),
		"dist_ma5_pct":          optFloatAny(m.DistMA5Pct),
		"dist_sma10_pct":        optFloatAny(m.DistSMA10Pct),
		"dist_ma20_pct":         optFloatAny(m.DistMA20Pct),
		"sma200_1m_chg_pct":     optFloatAny(m.SMA200_1MChgPct),
		"vol_contraction_ratio": optFloatAny(m.VolContractionRatio),
		"vol_5_30_ratio":        optFloatAny(m.Vol5To30Ratio),
		"stop_loss_7pct":        m.StopLoss7Pct,
	}
}

type swingPivot struct {
	idx  int
	kind byte // 'H' or 'L'
	val  float64
}

// extractSwingContractions ports chart_patterns._extract_swing_contractions.
func extractSwingContractions(bars []Bar, minSwingPct float64) []float64 {
	n := len(bars)
	if n < 12 {
		return []float64{}
	}
	highs := make([]float64, n)
	lows := make([]float64, n)
	for i, b := range bars {
		highs[i] = b.High
		lows[i] = b.Low
	}

	pivots := make([]swingPivot, 0)
	for i := 2; i < n-2; i++ {
		h := highs[i]
		l := lows[i]
		maxH := MaxSlice(highs[i-2 : i+3])
		minL := MinSlice(lows[i-2 : i+3])
		if h >= maxH {
			pivots = append(pivots, swingPivot{idx: i, kind: 'H', val: h})
		} else if l <= minL {
			pivots = append(pivots, swingPivot{idx: i, kind: 'L', val: l})
		}
	}

	cleaned := make([]swingPivot, 0, len(pivots))
	for _, p := range pivots {
		if len(cleaned) == 0 {
			cleaned = append(cleaned, p)
			continue
		}
		last := &cleaned[len(cleaned)-1]
		if p.kind == last.kind {
			if (p.kind == 'H' && p.val >= last.val) || (p.kind == 'L' && p.val <= last.val) {
				*last = p
			}
		} else {
			cleaned = append(cleaned, p)
		}
	}

	contractions := make([]float64, 0)
	for i := 0; i < len(cleaned)-1; i++ {
		p1 := cleaned[i]
		p2 := cleaned[i+1]
		if p1.kind == 'H' && p2.kind == 'L' && p1.val > 0 {
			depthPct := (p1.val - p2.val) / p1.val * 100.0
			if depthPct >= minSwingPct {
				contractions = append(contractions, RoundHalfEven(depthPct, 1))
			}
		}
	}
	return contractions
}

// safeStructStop ports chart_patterns._safe_struct_stop.
func safeStructStop(latestClose, rawStop, maxLossPct float64) float64 {
	floorStop := latestClose * (1.0 - maxLossPct)
	ceilStop := latestClose * 0.985
	bounded := math.Max(floorStop, math.Min(ceilStop, rawStop))
	return RoundHalfEven(bounded, 2)
}

func segmentRangeDepth(bars []Bar) float64 {
	if len(bars) == 0 {
		return 99.0
	}
	hi := bars[0].High
	lo := bars[0].Low
	for _, b := range bars[1:] {
		if b.High > hi {
			hi = b.High
		}
		if b.Low < lo {
			lo = b.Low
		}
	}
	if hi <= 0 {
		return 99.0
	}
	return (hi - lo) / hi * 100.0
}

// EvaluateVCP ports chart_patterns.evaluate_vcp exactly.
// Pattern tags: "VCP放量突破" / "VCP临界潜伏" / "VCP缩量收敛".
func EvaluateVCP(bars []Bar, market string, cleanChartFilter bool) (map[string]any, string) {
	work := CleanBars(bars)
	n := len(work)
	if n < 225 {
		return nil, "drop_kline_short"
	}

	metrics := ComputeCommonMetrics(work)
	_, highs, lows, closes, vols, _ := extractColumns(work)
	latestClose := closes[n-1]

	if metrics.SMA50 == nil || metrics.SMA150 == nil || metrics.SMA200 == nil {
		return nil, "drop_kline_short"
	}
	sma50 := *metrics.SMA50
	sma150 := *metrics.SMA150
	sma200 := *metrics.SMA200

	sma200Series := dropNaN(SMA(closes, 200))
	sma150Series := dropNaN(SMA(closes, 150))
	if len(sma200Series) < 21 || len(sma150Series) < 11 {
		return nil, "drop_kline_short"
	}
	sma200Rising := sma200Series[len(sma200Series)-1] > sma200Series[len(sma200Series)-21]
	sma150Steady := sma150Series[len(sma150Series)-1] >= sma150Series[len(sma150Series)-11]*0.997

	if latestClose < sma50*0.985 ||
		!(sma50 > sma150 && sma150 > sma200) ||
		!(sma200Rising && sma150Steady) ||
		metrics.PctAbove52WLow == nil || *metrics.PctAbove52WLow < 25.0 ||
		metrics.PctFrom52WHigh == nil || *metrics.PctFrom52WHigh < -22.0 ||
		metrics.Perf6MPct == nil || *metrics.Perf6MPct <= 0.0 {
		return nil, "drop_trend_base"
	}

	isAShare := market == MarketAShare
	win := work[n-75:]
	rEarly := segmentRangeDepth(work[n-65 : n-30])
	rMid := segmentRangeDepth(work[n-30 : n-10])
	rRight := segmentRangeDepth(work[n-10:])

	contractions := extractSwingContractions(win, 3.0)
	maxLastContraction := 11.5
	maxRightDepth := 11.5
	maxTightSpread := 5.8
	maxCheatSpread := 4.2
	if isAShare {
		maxLastContraction = 13.0
		maxRightDepth = 13.5
		maxTightSpread = 7.0
		maxCheatSpread = 5.0
	}

	zigzagContracting := len(contractions) >= 2 &&
		contractions[len(contractions)-1] < contractions[0]*0.78 &&
		contractions[len(contractions)-1] <= maxLastContraction

	atrOK := metrics.VolContractionRatio != nil && *metrics.VolContractionRatio <= 0.80
	segmentContracting := rRight <= maxRightDepth &&
		rRight < rEarly*0.78 &&
		(rRight < rMid*0.92 || atrOK)

	if !(zigzagContracting || segmentContracting) {
		return nil, "drop_vcp_contraction"
	}

	pivotPrice := MaxSlice(highs[n-16 : n-1])
	distPivotPct := -99.0
	if pivotPrice > 0 {
		distPivotPct = (latestClose - pivotPrice) / pivotPrice * 100.0
	}

	closeSpread5d := (MaxSlice(closes[n-5:]) - MinSlice(closes[n-5:])) / latestClose * 100.0
	prevCloseSpread5d := (MaxSlice(closes[n-6:n-1]) - MinSlice(closes[n-6:n-1])) / latestClose * 100.0

	vol30 := MeanSlice(vols[n-30:])
	vol5Now := MeanSlice(vols[n-5:])
	vol5Prev := MeanSlice(vols[n-6 : n-1])
	volDryNow := vol30 > 0 && (vol5Now/vol30) <= 0.88
	volDryPrev := vol30 > 0 && (vol5Prev/vol30) <= 0.92

	relVol := metrics.RelativeVolume10D
	chg := metrics.ChangePct

	isBreakoutToday := latestClose >= pivotPrice*0.992 &&
		chg > 0.5 &&
		relVol >= 1.30 &&
		(volDryPrev || prevCloseSpread5d <= maxTightSpread*1.15)
	isTightCheat := closeSpread5d <= maxTightSpread &&
		volDryNow &&
		distPivotPct >= -10.0 &&
		chg >= -3.5

	if !(isBreakoutToday || isTightCheat) {
		return nil, "drop_vcp_contraction"
	}

	quality := EvaluateChartQuality(work, market, "vcp")
	if cleanChartFilter && !quality.Passed {
		return nil, "drop_chart_quality"
	}

	var patternTag string
	switch {
	case isBreakoutToday:
		patternTag = "VCP放量突破"
	case distPivotPct >= -4.5 && closeSpread5d <= maxCheatSpread && vol30 > 0 && vol5Now/vol30 <= 0.78:
		patternTag = "VCP临界潜伏"
	default:
		patternTag = "VCP缩量收敛"
	}

	minSpread := math.Min(closeSpread5d, prevCloseSpread5d)
	tightBonus := math.Max(0.0, (maxTightSpread-minSpread)*4.0)
	dryRatio := 1.0
	if isBreakoutToday && vol30 > 0 {
		dryRatio = vol5Prev / vol30
	} else if vol30 > 0 {
		dryRatio = vol5Now / vol30
	}
	dryBonus := math.Max(0.0, (1.0-dryRatio)*35.0)
	pivotBonus := math.Max(0.0, 20.0-math.Abs(distPivotPct)*1.5)
	breakoutBonus := 4.0
	if isBreakoutToday {
		breakoutBonus = 12.0
	}
	setupScore := RoundHalfEven(
		math.Min(100.0, 25.0+tightBonus+dryBonus+pivotBonus+breakoutBonus+quality.Score*0.15),
		1,
	)

	rawStop := MinSlice(lows[n-10:]) * 0.99
	stopStruct := safeStructStop(latestClose, rawStop, 0.085)

	var seqDesc string
	if len(contractions) >= 2 {
		start := len(contractions) - 3
		if start < 0 {
			start = 0
		}
		parts := make([]string, 0, len(contractions)-start)
		for _, c := range contractions[start:] {
			parts = append(parts, fmt.Sprintf("-%.0f%%", c))
		}
		seqDesc = strings.Join(parts, "→")
	} else {
		seqDesc = fmt.Sprintf("振幅%.0f%%→%.0f%%→%.0f%%", rEarly, rMid, rRight)
	}
	setupDetail := fmt.Sprintf("收缩%s | 5日紧绷%.1f%% | 枢轴%.2f", seqDesc, minSpread, pivotPrice)

	result := commonMetricsToMap(metrics)
	result["setup_score"] = setupScore
	result["chart_quality_score"] = quality.Score
	result["overhead_supply_pct"] = quality.OverhangRatio
	result["pivot_price"] = RoundHalfEven(pivotPrice, 2)
	result["stop_loss_struct"] = stopStruct
	result["setup_detail"] = setupDetail
	result["pattern_tag"] = patternTag
	return CleanMap(result), "kept"
}

// EvaluatePocketPivot ports chart_patterns.evaluate_pocket_pivot exactly.
// Pattern tags: "均线粘合口袋支点" / "回踩均线口袋支点" / "平台内部口袋支点".
func EvaluatePocketPivot(bars []Bar, market string, cleanChartFilter bool) (map[string]any, string) {
	work := CleanBars(bars)
	n := len(work)
	if n < 205 {
		return nil, "drop_kline_short"
	}

	metrics := ComputeCommonMetrics(work)
	opens, highs, lows, closes, vols, _ := extractColumns(work)

	latestClose := closes[n-1]
	latestOpen := opens[n-1]
	latestHigh := highs[n-1]
	latestLow := lows[n-1]
	latestVol := vols[n-1]
	prevClose := closes[n-2]

	if metrics.SMA10 == nil || metrics.SMA20 == nil || metrics.SMA50 == nil || metrics.SMA200 == nil {
		return nil, "drop_kline_short"
	}
	sma10 := *metrics.SMA10
	sma20 := *metrics.SMA20
	sma50 := *metrics.SMA50
	sma200 := *metrics.SMA200

	sma50Series := dropNaN(SMA(closes, 50))
	sma50NotFalling := len(sma50Series) >= 11 && sma50Series[len(sma50Series)-1] >= sma50Series[len(sma50Series)-11]*0.985
	if !(latestClose > sma50 && latestClose > sma200 && sma50NotFalling) {
		return nil, "drop_trend_base"
	}

	isAShare := market == MarketAShare
	chg := metrics.ChangePct
	rng := latestHigh - latestLow
	closePos := 0.5
	if rng > 0 {
		closePos = (latestClose - latestLow) / rng
	}
	maxChg := 15.0
	maxSqueeze := 4.6
	if isAShare {
		maxChg = 12.0
		maxSqueeze = 5.2
	}
	if chg < 1.0 || chg > maxChg || latestClose < latestOpen*0.995 || closePos < 0.50 {
		return nil, "drop_pocket_vol"
	}

	downVols := make([]float64, 0, 10)
	for i := n - 11; i < n-1; i++ {
		if closes[i] < closes[i-1] {
			downVols = append(downVols, vols[i])
		}
	}
	vol20Avg := MeanSlice(vols[n-20:])
	if !isFinite(vol20Avg) || vol20Avg <= 0 {
		return nil, "drop_pocket_vol"
	}

	var pocketRatio float64
	if len(downVols) > 0 {
		maxDownVol := MaxSlice(downVols)
		if !isFinite(maxDownVol) || maxDownVol <= 0 || latestVol <= maxDownVol {
			return nil, "drop_pocket_vol"
		}
		pocketRatio = latestVol / maxDownVol
	} else {
		if latestVol < vol20Avg*1.35 {
			return nil, "drop_pocket_vol"
		}
		pocketRatio = latestVol / vol20Avg
	}
	if latestVol < vol20Avg*1.10 {
		return nil, "drop_pocket_vol"
	}

	// Match Python `float(metrics["dist_sma10_pct"] or 99.0)` exact truthiness.
	distMA10 := pyFloatOr(metrics.DistSMA10Pct, 99.0)
	distMA20 := pyFloatOr(metrics.DistMA20Pct, 99.0)
	if distMA10 > 6.8 || distMA20 > 9.8 {
		return nil, "drop_pocket_vol"
	}

	nearMA := false
	for _, ma := range []float64{sma10, sma20, sma50} {
		if (latestLow <= ma*1.032 && latestClose >= ma*0.992) || (prevClose <= ma*1.035 && latestClose >= ma) {
			nearMA = true
			break
		}
	}

	ma5Prev := SMA(closes, 5)[n-2]
	ma10Prev := SMA(closes, 10)[n-2]
	ma20Prev := SMA(closes, 20)[n-2]
	ma30Prev := SMA(closes, 30)[n-2]
	maBundle := []float64{ma5Prev, ma10Prev, ma20Prev, ma30Prev}
	maSqueezePct := 99.0
	if prevClose > 0 {
		maSqueezePct = (MaxSlice(maBundle) - MinSlice(maBundle)) / prevClose * 100.0
	}
	isSqueezed := maSqueezePct <= maxSqueeze

	boxHigh40d := MaxSlice(highs[n-41 : n-1])
	inBaseLaunch := latestClose <= boxHigh40d*1.05 && latestClose >= boxHigh40d*0.84

	if !(nearMA || isSqueezed) {
		return nil, "drop_pocket_vol"
	}

	quality := EvaluateChartQuality(work, market, "pocket_pivot")
	if cleanChartFilter && !quality.Passed {
		return nil, "drop_chart_quality"
	}

	var patternTag string
	switch {
	case isSqueezed:
		patternTag = "均线粘合口袋支点"
	case inBaseLaunch && latestClose < boxHigh40d*1.005:
		patternTag = "平台内部口袋支点"
	default:
		patternTag = "回踩均线口袋支点"
	}

	squeezeBonus := math.Max(0.0, (8.0-maSqueezePct)*3.5)
	volBonus := math.Min(25.0, (pocketRatio-1.0)*18.0+(latestVol/vol20Avg-1.0)*8.0)
	tightEntryBonus := math.Max(0.0, (7.0-math.Max(0.0, distMA10))*2.5)
	setupScore := RoundHalfEven(
		math.Min(100.0, 32.0+squeezeBonus+volBonus+tightEntryBonus+quality.Score*0.15),
		1,
	)

	rawStop := math.Min(latestLow, math.Min(sma10, sma20)) * 0.99
	stopStruct := safeStructStop(latestClose, rawStop, 0.075)
	setupDetail := fmt.Sprintf("量超10日最大阴量%.2fx | 均线粘合%.1f%% | 40日箱顶%.2f", pocketRatio, maSqueezePct, boxHigh40d)

	result := commonMetricsToMap(metrics)
	result["setup_score"] = setupScore
	result["chart_quality_score"] = quality.Score
	result["overhead_supply_pct"] = quality.OverhangRatio
	result["pivot_price"] = RoundHalfEven(boxHigh40d, 2)
	result["stop_loss_struct"] = stopStruct
	result["setup_detail"] = setupDetail
	result["pattern_tag"] = patternTag
	return CleanMap(result), "kept"
}

// EvaluateNPullback ports chart_patterns.evaluate_n_pullback exactly.
// Pattern tags: "N字反包启动" / "涨停后N字回踩" / "缩量回踩低吸".
func EvaluateNPullback(bars []Bar, market string, cleanChartFilter bool) (map[string]any, string) {
	work := CleanBars(bars)
	n := len(work)
	if n < 120 {
		return nil, "drop_kline_short"
	}

	metrics := ComputeCommonMetrics(work)
	opens, highs, lows, closes, vols, _ := extractColumns(work)

	latestClose := closes[n-1]
	latestOpen := opens[n-1]
	latestLow := lows[n-1]
	latestVol := vols[n-1]
	prevClose := closes[n-2]
	prevHigh := highs[n-2]

	if metrics.SMA10 == nil || metrics.SMA20 == nil || metrics.SMA50 == nil {
		return nil, "drop_kline_short"
	}
	sma10 := *metrics.SMA10
	sma20 := *metrics.SMA20
	sma50 := *metrics.SMA50

	ma20Series := dropNaN(SMA(closes, 20))
	ma20Rising := len(ma20Series) >= 10 && ma20Series[len(ma20Series)-1] > ma20Series[len(ma20Series)-10]
	aboveLong := metrics.SMA200 == nil || (latestClose > *metrics.SMA200 && sma50 >= *metrics.SMA200*0.96)
	if !(latestClose > sma50 && ma20Rising && aboveLong) {
		return nil, "drop_trend_base"
	}

	isAShare := market == MarketAShare
	minPillarChg := 4.0
	maxDD := -11.0
	if isAShare {
		minPillarChg = 4.5
		maxDD = -13.0
	}
	chg := metrics.ChangePct

	type pillarCand struct {
		offset      int
		pChg        float64
		pVolMult    float64
		pLow        float64
		pHigh       float64
		postPeak    float64
		dryAvgRatio float64
		dryMinRatio float64
		drawdown    float64
		isReversal  bool
		pbMinLow    float64
	}

	var best *pillarCand
	foundAnyPillar := false

	for offset := 2; offset < 8; offset++ {
		pIdx := n - 1 - offset
		if pIdx < 21 {
			continue
		}
		pOpen := opens[pIdx]
		pClose := closes[pIdx]
		pHigh := highs[pIdx]
		pLow := lows[pIdx]
		pVol := vols[pIdx]
		pPrevClose := closes[pIdx-1]
		if pPrevClose <= 0 || pVol <= 0 {
			continue
		}

		pChg := (pClose - pPrevClose) / pPrevClose * 100.0
		pRng := pHigh - pLow
		pClosePos := 0.5
		if pRng > 0 {
			pClosePos = (pClose - pLow) / pRng
		}
		pre10Vol := MeanSlice(vols[pIdx-10 : pIdx])
		pVolMult := 0.0
		if isFinite(pre10Vol) && pre10Vol > 0 {
			pVolMult = pVol / pre10Vol
		}
		prior20High := MaxSlice(closes[pIdx-20 : pIdx])

		isPillar := pChg >= minPillarChg &&
			pClose > pOpen &&
			pClosePos >= 0.58 &&
			pVolMult >= 1.45 &&
			pClose >= prior20High*0.985
		if !isPillar {
			continue
		}
		foundAnyPillar = true

		pbVols := vols[pIdx+1:]
		pbCloses := closes[pIdx+1:]
		pbLows := lows[pIdx+1:]

		isReversalToday := latestClose > latestOpen &&
			latestClose > prevClose &&
			(latestClose >= prevHigh*0.995 || chg >= 1.5)

		dryVols := pbVols
		if isReversalToday && len(pbVols) >= 2 {
			dryVols = pbVols[:len(pbVols)-1]
		}
		dryAvgRatio := MeanSlice(dryVols) / pVol
		dryMinRatio := MinSlice(dryVols) / pVol

		postPeak := MaxSlice(highs[pIdx:])
		drawdown := -99.0
		if postPeak > 0 {
			drawdown = (latestClose - postPeak) / postPeak * 100.0
		}
		pbMinLow := MinSlice(pbLows)
		heldPillarBase := MinSlice(pbCloses) >= pOpen*0.985 &&
			pbMinLow >= pLow*0.985 &&
			latestClose >= sma20*0.98

		if !(dryAvgRatio <= 0.68 &&
			dryMinRatio <= 0.58 &&
			heldPillarBase &&
			drawdown >= maxDD &&
			drawdown <= -1.0) {
			continue
		}

		nearSupport := math.Abs((latestClose-sma10)/sma10*100.0) <= 4.0 ||
			math.Abs((latestClose-sma20)/sma20*100.0) <= 4.5 ||
			latestLow <= sma10*1.015
		isDryDipToday := latestVol <= pVol*0.58 && chg >= -3.0 && chg <= 3.5 && nearSupport
		if !(isReversalToday || isDryDipToday) {
			continue
		}

		cand := &pillarCand{
			offset:      offset,
			pChg:        pChg,
			pVolMult:    pVolMult,
			pLow:        pLow,
			pHigh:       pHigh,
			postPeak:    postPeak,
			dryAvgRatio: dryAvgRatio,
			dryMinRatio: dryMinRatio,
			drawdown:    drawdown,
			isReversal:  isReversalToday,
			pbMinLow:    pbMinLow,
		}
		if best == nil || (cand.pChg+(1.0-cand.dryMinRatio)*20.0) > (best.pChg+(1.0-best.dryMinRatio)*20.0) {
			best = cand
		}
	}

	if best == nil {
		if foundAnyPillar {
			return nil, "drop_n_pullback"
		}
		return nil, "drop_n_pillar"
	}

	quality := EvaluateChartQuality(work, market, "n_pullback")
	if cleanChartFilter && !quality.Passed {
		return nil, "drop_chart_quality"
	}

	var patternTag string
	switch {
	case isAShare && best.pChg >= 9.5:
		patternTag = "涨停后N字回踩"
	case best.isReversal:
		patternTag = "N字反包启动"
	default:
		patternTag = "缩量回踩低吸"
	}

	pillarBonus := math.Min(22.0, best.pChg*2.0)
	dryBonus := math.Max(0.0, (0.70-best.dryMinRatio)*55.0)
	revBonus := 6.0
	if best.isReversal {
		revBonus = 12.0
	}
	setupScore := RoundHalfEven(
		math.Min(100.0, 30.0+pillarBonus+dryBonus+revBonus+quality.Score*0.15),
		1,
	)

	rawStop := math.Min(best.pLow, best.pbMinLow) * 0.99
	stopStruct := safeStructStop(latestClose, rawStop, 0.085)
	setupDetail := fmt.Sprintf(
		"%d日前阳柱+%.1f%%(%.1fx量) | 缩量至%.0f%% | 回撤%.1f%%",
		best.offset, best.pChg, best.pVolMult, best.dryMinRatio*100.0, best.drawdown,
	)

	result := commonMetricsToMap(metrics)
	result["setup_score"] = setupScore
	result["chart_quality_score"] = quality.Score
	result["overhead_supply_pct"] = quality.OverhangRatio
	result["pivot_price"] = RoundHalfEven(best.postPeak, 2)
	result["stop_loss_struct"] = stopStruct
	result["setup_detail"] = setupDetail
	result["pattern_tag"] = patternTag
	return CleanMap(result), "kept"
}

// EvaluateEPHTF ports chart_patterns.evaluate_ep_htf exactly.
// Pattern tags: "EP放量跳空" / "EP缺口不补HTF" / "高位紧绷旗形".
func EvaluateEPHTF(bars []Bar, market string, cleanChartFilter bool) (map[string]any, string) {
	work := CleanBars(bars)
	n := len(work)
	if n < 120 {
		return nil, "drop_kline_short"
	}

	metrics := ComputeCommonMetrics(work)
	opens, highs, lows, closes, vols, _ := extractColumns(work)

	latestClose := closes[n-1]
	latestOpen := opens[n-1]
	latestHigh := highs[n-1]
	latestLow := lows[n-1]
	latestVol := vols[n-1]
	prevClose := closes[n-2]

	if metrics.SMA10 == nil || metrics.SMA50 == nil || latestClose < *metrics.SMA50 {
		return nil, "drop_trend_base"
	}
	sma10 := *metrics.SMA10

	isAShare := market == MarketAShare
	vol20Prev := MeanSlice(vols[n-21 : n-1])
	if !isFinite(vol20Prev) || vol20Prev <= 0 {
		return nil, "drop_ep_signal"
	}

	// Phase A: fresh EP gap + volume surge today.
	gapPctToday := 0.0
	if prevClose > 0 {
		gapPctToday = (latestOpen - prevClose) / prevClose * 100.0
	}
	chgToday := metrics.ChangePct
	volMultToday := latestVol / vol20Prev
	rngToday := latestHigh - latestLow
	closePosToday := 1.0
	if rngToday > 0 {
		closePosToday = (latestClose - latestLow) / rngToday
	}
	prior40High := MaxSlice(highs[n-41 : n-1])
	prior20Gain := 0.0
	if closes[n-22] > 0 {
		prior20Gain = (prevClose - closes[n-22]) / closes[n-22] * 100.0
	}

	epGapThr, epChgThr, epBigChgThr, epVolThr := 5.5, 7.5, 10.0, 2.4
	htfGapThr, htfChgThr, htfPoleThr, maxFlagDD := 4.5, 6.5, 25.0, -12.0
	if isAShare {
		epGapThr, epChgThr, epBigChgThr, epVolThr = 4.0, 6.5, 8.5, 2.1
		htfGapThr, htfChgThr, htfPoleThr, maxFlagDD = 3.2, 5.5, 22.0, -13.5
	}

	isOneWord := isAShare && rngToday <= 1e-6 && chgToday >= 9.5
	isFreshEP := !isOneWord &&
		((gapPctToday >= epGapThr && chgToday >= epChgThr) || (gapPctToday >= 2.5 && chgToday >= epBigChgThr)) &&
		volMultToday >= epVolThr &&
		latestClose >= latestOpen*0.985 &&
		closePosToday >= 0.55 &&
		latestClose >= prior40High*0.975 &&
		prior20Gain <= 35.0

	var (
		matchedMode string
		pivotPrice  float64
		rawStop     float64
		setupDetail string
		setupBonus  float64
	)

	if isFreshEP {
		matchedMode = "EP放量跳空"
		pivotPrice = latestHigh
		rawStop = latestLow * 0.99
		setupBonus = math.Min(38.0, gapPctToday*2.5+volMultToday*5.0)
		setupDetail = fmt.Sprintf("当日跳空+%.1f%% | 涨幅+%.1f%% | 天量%.1fx", gapPctToday, chgToday, volMultToday)
	} else {
		// Phase B: 3~12 trading days after an EP gap or sharp pole, tight flag with unfilled gap.
		type htfCand struct {
			offset      int
			isEPBar     bool
			eGap        float64
			eChg        float64
			poleGain    float64
			flagDD      float64
			flagLow     float64
			flagPeak    float64
			volDryRatio float64
		}
		var bestHTF *htfCand

		for offset := 3; offset < 13; offset++ {
			eIdx := n - 1 - offset
			if eIdx < 25 {
				continue
			}
			eOpen := opens[eIdx]
			eClose := closes[eIdx]
			eVol := vols[eIdx]
			ePrev := closes[eIdx-1]
			if ePrev <= 0 || eVol <= 0 {
				continue
			}

			eGap := (eOpen - ePrev) / ePrev * 100.0
			eChg := (eClose - ePrev) / ePrev * 100.0
			ePre20Vol := MeanSlice(vols[eIdx-20 : eIdx])
			eVolMult := 0.0
			if isFinite(ePre20Vol) && ePre20Vol > 0 {
				eVolMult = eVol / ePre20Vol
			}

			isEPBar := eGap >= htfGapThr && eChg >= htfChgThr && eVolMult >= 1.9
			poleStart := max(0, eIdx-10)
			poleBase := MinSlice(lows[poleStart : eIdx+1])
			poleGain := 0.0
			if poleBase > 0 {
				poleGain = (eClose - poleBase) / poleBase * 100.0
			}
			isHTFPole := poleGain >= htfPoleThr && eVolMult >= 1.5

			if !(isEPBar || isHTFPole) {
				continue
			}

			flagLow := MinSlice(lows[eIdx+1:])
			flagHigh := MaxSlice(highs[eIdx+1:])
			flagPeak := math.Max(highs[eIdx], flagHigh)
			flagDD := -99.0
			if flagPeak > 0 {
				flagDD = (flagLow - flagPeak) / flagPeak * 100.0
			}
			flagVolStart := n - min(5, n-(eIdx+1))
			flagVolAvg := MeanSlice(vols[flagVolStart:n])
			volDryRatio := flagVolAvg / eVol

			gapHeld := !isEPBar || (flagLow >= ePrev*1.005 && flagLow >= eOpen*0.965)
			if gapHeld &&
				flagDD >= maxFlagDD &&
				volDryRatio <= 0.72 &&
				latestClose >= sma10*0.97 &&
				chgToday >= -3.5 {
				cand := &htfCand{
					offset:      offset,
					isEPBar:     isEPBar,
					eGap:        eGap,
					eChg:        eChg,
					poleGain:    poleGain,
					flagDD:      flagDD,
					flagLow:     flagLow,
					flagPeak:    flagPeak,
					volDryRatio: volDryRatio,
				}
				// Match Python exact tie-break condition and operator precedence.
				if bestHTF == nil || (cand.isEPBar && !bestHTF.isEPBar) || (cand.volDryRatio < bestHTF.volDryRatio) {
					bestHTF = cand
				}
			}
		}

		if bestHTF == nil {
			return nil, "drop_ep_signal"
		}

		if bestHTF.isEPBar {
			matchedMode = "EP缺口不补HTF"
			setupDetail = fmt.Sprintf(
				"%d日前EP跳空+%.1f%% | 缺口未补回撤%.1f%% | 缩量至%.0f%%",
				bestHTF.offset, bestHTF.eGap, bestHTF.flagDD, bestHTF.volDryRatio*100.0,
			)
		} else {
			matchedMode = "高位紧绷旗形"
			setupDetail = fmt.Sprintf(
				"旗杆+%.0f%%后%d日紧绷横盘 | 回撤%.1f%% | 缩量至%.0f%%",
				bestHTF.poleGain, bestHTF.offset, bestHTF.flagDD, bestHTF.volDryRatio*100.0,
			)
		}
		pivotPrice = bestHTF.flagPeak
		rawStop = bestHTF.flagLow * 0.99
		setupBonus = math.Min(
			38.0,
			math.Max(0.0, (0.75-bestHTF.volDryRatio)*40.0)+math.Max(0.0, (14.0+bestHTF.flagDD)*1.8),
		)
	}

	quality := EvaluateChartQuality(work, market, "ep_htf")
	if cleanChartFilter && !quality.Passed {
		return nil, "drop_chart_quality"
	}

	setupScore := RoundHalfEven(math.Min(100.0, 38.0+setupBonus+quality.Score*0.18), 1)
	stopStruct := safeStructStop(latestClose, rawStop, 0.09)

	result := commonMetricsToMap(metrics)
	result["setup_score"] = setupScore
	result["chart_quality_score"] = quality.Score
	result["overhead_supply_pct"] = quality.OverhangRatio
	result["pivot_price"] = RoundHalfEven(pivotPrice, 2)
	result["stop_loss_struct"] = stopStruct
	result["setup_detail"] = setupDetail
	result["pattern_tag"] = matchedMode
	return CleanMap(result), "kept"
}

// EvaluateWeeklyBreakout ports chart_patterns.evaluate_weekly_breakout exactly.
// Uses ResampleWeeklyFRIWithDays for W-FRI aggregation and midweek volume normalization.
// Pattern tags: "周线放量破大底" / "周线大箱体临破" / "周线突破回踩确认".
func EvaluateWeeklyBreakout(bars []Bar, market string, cleanChartFilter bool) (map[string]any, string) {
	work := CleanBars(bars)
	if len(work) < 220 {
		return nil, "drop_kline_short"
	}

	wbars := ResampleWeeklyFRIWithDays(work)
	wn := len(wbars)
	if wn < 42 {
		return nil, "drop_kline_short"
	}

	metrics := ComputeCommonMetrics(work)
	wCloses := make([]float64, wn)
	wHighs := make([]float64, wn)
	wLows := make([]float64, wn)
	wVols := make([]float64, wn)
	for i, wb := range wbars {
		wCloses[i] = wb.Close
		wHighs[i] = wb.High
		wLows[i] = wb.Low
		wVols[i] = wb.Volume
	}

	curWClose := wCloses[wn-1]
	wma30Series := dropNaN(SMA(wCloses, 30))
	if len(wma30Series) < 10 {
		return nil, "drop_kline_short"
	}

	wma30Now := wma30Series[len(wma30Series)-1]
	wma30_4w := wma30Series[len(wma30Series)-5]
	wma30_10w := wma30Series[len(wma30Series)-min(11, len(wma30Series))]

	if !(curWClose > wma30Now &&
		curWClose <= wma30Now*1.38 &&
		wma30Now >= wma30_4w*1.001 &&
		wma30Now >= wma30_10w*0.965) {
		return nil, "drop_trend_base"
	}

	baseLen := min(52, wn-2)
	if baseLen < 24 {
		return nil, "drop_kline_short"
	}
	baseStart := wn - 2 - baseLen
	baseEnd := wn - 2
	baseHigh := MaxSlice(wHighs[baseStart:baseEnd])
	baseLow := MinSlice(wLows[baseStart:baseEnd])
	baseCloseCeil := MaxSlice(wCloses[baseStart:baseEnd])
	if !isFinite(baseHigh) || !isFinite(baseLow) || baseHigh <= 0 || baseLow <= 0 {
		return nil, "drop_weekly_base"
	}

	baseDepthPct := (baseHigh - baseLow) / baseHigh * 100.0
	if baseDepthPct > 52.0 || baseDepthPct < 10.0 {
		return nil, "drop_weekly_base"
	}

	boxResistance := math.Max(baseCloseCeil, baseHigh*0.97)
	distBoxPct := (curWClose - boxResistance) / boxResistance * 100.0
	prev4wClose := wCloses[wn-5]
	if !(distBoxPct >= -2.5 && distBoxPct <= 16.0 && prev4wClose <= boxResistance*1.015) {
		return nil, "drop_weekly_breakout"
	}

	curDays := wbars[wn-1].BarDays
	if curDays < 1 {
		curDays = 1
	} else if curDays > 5 {
		curDays = 5
	}
	estCurWVol := wVols[wn-1] * (5.0 / float64(curDays))
	prevWVol := wVols[wn-2]
	var avg10wVol float64
	if wn >= 12 {
		avg10wVol = MeanSlice(wVols[wn-12 : wn-2])
	} else {
		avg10wVol = MeanSlice(wVols[:wn-2])
	}
	if !isFinite(avg10wVol) || avg10wVol <= 0 {
		return nil, "drop_weekly_breakout"
	}

	wVolRatioCur := estCurWVol / avg10wVol
	wVolRatioPrev := prevWVol / avg10wVol
	peakWVolRatio := math.Max(wVolRatioCur, wVolRatioPrev)
	if peakWVolRatio < 1.25 {
		return nil, "drop_weekly_breakout"
	}

	quality := EvaluateChartQuality(work, market, "weekly_breakout")
	if cleanChartFilter && !quality.Passed {
		return nil, "drop_chart_quality"
	}

	prevWClose := wCloses[wn-2]
	var patternTag string
	switch {
	case distBoxPct < 0.0:
		patternTag = "周线大箱体临破"
	case prevWClose >= boxResistance*0.995 && distBoxPct <= 6.0:
		patternTag = "周线突破回踩确认"
	default:
		patternTag = "周线放量破大底"
	}

	volBonus := math.Min(28.0, (peakWVolRatio-1.0)*18.0)
	freshBonus := math.Max(0.0, 20.0-math.Abs(distBoxPct-3.0)*1.5)
	baseBonus := math.Min(14.0, float64(baseLen)/52.0*14.0)
	setupScore := RoundHalfEven(
		math.Min(100.0, 26.0+volBonus+freshBonus+baseBonus+quality.Score*0.15),
		1,
	)

	// Match Python: latest_close = float(metrics["close"]) (rounded to 2 decimals).
	latestClose := metrics.Close
	rawStop := math.Max(wma30Now*0.97, math.Min(wLows[wn-1], wLows[wn-2])*0.985)
	stopStruct := safeStructStop(latestClose, rawStop, 0.095)
	setupDetail := fmt.Sprintf(
		"%d周大箱体(深%.0f%%) | 30周线%.2f拐头 | 周量%.1fx | 箱顶%.2f",
		baseLen, baseDepthPct, wma30Now, peakWVolRatio, boxResistance,
	)

	result := commonMetricsToMap(metrics)
	result["setup_score"] = setupScore
	result["chart_quality_score"] = quality.Score
	result["overhead_supply_pct"] = quality.OverhangRatio
	result["pivot_price"] = RoundHalfEven(boxResistance, 2)
	result["stop_loss_struct"] = stopStruct
	result["setup_detail"] = setupDetail
	result["pattern_tag"] = patternTag
	return CleanMap(result), "kept"
}

// EvaluateChartStrategy dispatches to one of the 5 chart pattern evaluators.
func EvaluateChartStrategy(strategy string, bars []Bar, market string, cleanChartFilter bool) (map[string]any, string, error) {
	switch strategy {
	case "vcp":
		row, reason := EvaluateVCP(bars, market, cleanChartFilter)
		return row, reason, nil
	case "pocket_pivot":
		row, reason := EvaluatePocketPivot(bars, market, cleanChartFilter)
		return row, reason, nil
	case "n_pullback":
		row, reason := EvaluateNPullback(bars, market, cleanChartFilter)
		return row, reason, nil
	case "ep_htf":
		row, reason := EvaluateEPHTF(bars, market, cleanChartFilter)
		return row, reason, nil
	case "weekly_breakout":
		row, reason := EvaluateWeeklyBreakout(bars, market, cleanChartFilter)
		return row, reason, nil
	default:
		return nil, "", fmt.Errorf("不支持的图像策略：%s", strategy)
	}
}

// EvaluateAShareChartPattern ports ashare_screener.evaluate_chart_pattern_stock.
func EvaluateAShareChartPattern(
	item AShareCandidate,
	bars []Bar,
	strategy string,
	minAvgAmountYi float64,
	cleanChartFilter bool,
) (map[string]any, string) {
	n := len(bars)
	if n < 120 {
		return nil, "drop_kline_short"
	}

	amts := make([]float64, 20)
	for i := 0; i < 20; i++ {
		amts[i] = bars[n-20+i].Amount
	}
	avgAmt20Yi := MeanSlice(amts) / 1e8
	if !isFinite(avgAmt20Yi) || avgAmt20Yi < minAvgAmountYi {
		return nil, "drop_avg_amount"
	}

	chartRes, reason, err := EvaluateChartStrategy(strategy, bars, MarketAShare, cleanChartFilter)
	if err != nil || chartRes == nil {
		return nil, reason
	}

	changePct := mapFloat(chartRes, "change_pct", 0.0)
	if validPtrFloat(item.ChangePct) {
		changePct = RoundHalfEven(*item.ChangePct, 2)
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

	row := make(map[string]any, len(chartRes)+7)
	for k, v := range chartRes {
		row[k] = v
	}
	row["code"] = item.Code
	row["name"] = item.Name
	row["board"] = board
	row["change_pct"] = changePct
	row["turnover_pct"] = turnoverPct
	row["amount_20d_avg_yi"] = RoundHalfEven(avgAmt20Yi, 2)
	row["market_cap_yi"] = mcapYi
	return CleanMap(row), "kept"
}

// PreFilterUSChartPattern ports backend/strategies/registry.py _make_chart_us_prepare.
// Returns the capped candidate pool (max(top*8, 220)) and initial filter stats.
func PreFilterUSChartPattern(strategy string, rows []USCandidate, top int) ([]map[string]any, map[string]int) {
	stats := map[string]int{
		"raw":                  len(rows),
		"blacklisted":          0,
		"invalid_data":         0,
		"drop_pre_filter":      0,
		"drop_yf_missing":      0,
		"drop_kline_short":     0,
		"drop_trend_base":      0,
		"drop_vcp_contraction": 0,
		"drop_pocket_vol":      0,
		"drop_n_pillar":        0,
		"drop_n_pullback":      0,
		"drop_ep_signal":       0,
		"drop_weekly_base":     0,
		"drop_weekly_breakout": 0,
		"drop_chart_quality":   0,
		"kept":                 0,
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

		if !validPtrFloat(r.Close) || !validPtrFloat(r.ChangePct) {
			stats["invalid_data"]++
			continue
		}
		closeF := *r.Close
		changeF := *r.ChangePct
		if closeF <= 0 {
			stats["invalid_data"]++
			continue
		}
		avgVolF := derefFloat(r.AvgVolume30D, 0.0)
		mcapF := derefFloat(r.MarketCap, 0.0)
		hasHi52 := validPtrFloat(r.High52W) && *r.High52W != 0
		hasLo52 := validPtrFloat(r.Low52W) && *r.Low52W != 0

		switch strategy {
		case "vcp":
			if hasHi52 && hasLo52 && (closeF < *r.Low52W*1.22 || closeF < *r.High52W*0.76) {
				stats["drop_pre_filter"]++
				continue
			}
			if validPtrFloat(r.SMA50) && validPtrFloat(r.SMA150) && validPtrFloat(r.SMA200) &&
				!(closeF >= *r.SMA50*0.985 && *r.SMA50 > *r.SMA150 && *r.SMA150 > *r.SMA200) {
				stats["drop_pre_filter"]++
				continue
			}
		case "pocket_pivot":
			if changeF < 1.0 || changeF > 15.0 {
				stats["drop_pre_filter"]++
				continue
			}
		case "n_pullback":
			if changeF < -3.0 || changeF > 9.0 {
				stats["drop_pre_filter"]++
				continue
			}
		case "ep_htf":
			if changeF < -3.5 {
				stats["drop_pre_filter"]++
				continue
			}
		case "weekly_breakout":
			if hasHi52 && closeF < *r.High52W*0.78 {
				stats["drop_pre_filter"]++
				continue
			}
		}

		preFiltered = append(preFiltered, CleanMap(map[string]any{
			"symbol":            ticker,
			"longbridge_symbol": ticker + ".US",
			"name":              r.Name,
			"exchange":          r.Exchange,
			"tv_change_pct":     RoundHalfEven(changeF, 2),
			"avg_volume_30d":    int(RoundHalfEven(avgVolF, 0)),
			"market_cap_b":      RoundHalfEven(mcapF/1e9, 2),
		}))
	}

	poolLimit := 220
	if top > 0 {
		poolLimit = max(top*5, 120)
	}
	if len(preFiltered) > poolLimit {
		preFiltered = preFiltered[:poolLimit]
	}
	return preFiltered, stats
}

// VerifyUSChartPattern ports the evaluation loop of backend/strategies/registry.py _make_chart_us_finalize.
// Expects ohlcvMap keys normalized with '.' replaced by '-'.
// Returned rows include trade_date from the evaluated bars.
func VerifyUSChartPattern(
	strategy string,
	pool []map[string]any,
	ohlcvMap map[string][]Bar,
	cleanChartFilter bool,
	stats map[string]int,
) ([]map[string]any, map[string]int) {
	if stats == nil {
		stats = map[string]int{}
	}
	kept := make([]map[string]any, 0, len(pool))
	for _, meta := range pool {
		sym, _ := meta["symbol"].(string)
		key := strings.ReplaceAll(sym, ".", "-")
		bars, ok := ohlcvMap[key]
		if !ok || len(bars) == 0 {
			stats["drop_yf_missing"]++
			continue
		}
		chartRes, reason, err := EvaluateChartStrategy(strategy, bars, MarketUS, cleanChartFilter)
		if err != nil || chartRes == nil {
			stats[reason]++
			continue
		}
		row := make(map[string]any, len(chartRes)+6)
		for k, v := range chartRes {
			row[k] = v
		}
		row["symbol"] = meta["symbol"]
		row["longbridge_symbol"] = meta["longbridge_symbol"]
		row["name"] = meta["name"]
		row["exchange"] = meta["exchange"]
		row["avg_volume_30d"] = meta["avg_volume_30d"]
		row["market_cap_b"] = meta["market_cap_b"]
		kept = append(kept, CleanMap(row))
	}
	stats["kept"] = len(kept)
	return kept, stats
}
