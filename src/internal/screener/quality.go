package screener

import (
	"fmt"
	"math"
	"strings"
)

// ChartQualityResult mirrors chart_patterns.evaluate_chart_quality output.
// OverhangRatio is on the 0-100 percentage scale (matching Python overhead_supply_pct).
// BiasMA20 is the percentage extension from SMA20 (matching Python ext_ma20_pct).
// BullClosePos is the average close position (0-1) on up days within the last 20 bars.
type ChartQualityResult struct {
	Passed            bool     `json:"passed"`
	Score             float64  `json:"chart_quality_score"`
	Flags             []string `json:"flags"`
	OverhangRatio     float64  `json:"overhead_supply_pct"`
	BiasMA20          float64  `json:"bias_ma20"`
	UpperWickDays     int      `json:"long_wick_days"`
	JaggedDays        int      `json:"choppy_days"`
	BullClosePos      float64  `json:"bull_close_pos"`
	TodayShootingStar bool     `json:"today_shooting_star"`
	Note              string   `json:"quality_note"`
}

// EvaluateChartQuality is an exact port of chart_patterns.evaluate_chart_quality.
// It operates purely on trading-day bars: last 20 bars for candle quality, and
// prior ~1 year (max 250 bars excluding last 20 bars) for overhead supply volume.
func EvaluateChartQuality(bars []Bar, market string, strategy string) ChartQualityResult {
	n := len(bars)
	if n == 0 {
		return ChartQualityResult{
			Passed: false,
			Score:  0,
			Flags:  []string{"数据不足"},
			Note:   "数据不足",
		}
	}

	startIdx := n - 20
	if startIdx < 0 {
		startIdx = 0
	}
	latestClose := bars[n-1].Close
	isAShare := market == MarketAShare

	upperWickPriceThr := 2.0
	shootingStarPriceThr := 2.4
	choppyAmpThr := 8.0
	if isAShare {
		upperWickPriceThr = 2.2
		shootingStarPriceThr = 2.6
		choppyAmpThr = 8.5
	}

	longWickDays := 0
	choppyDays := 0
	upClosePositions := make([]float64, 0, n-startIdx)
	todayShootingStar := false

	for idx := startIdx; idx < n; idx++ {
		b := bars[idx]
		o, h, l, c := b.Open, b.High, b.Low, b.Close
		if !isFinite(o) || !isFinite(h) || !isFinite(l) || !isFinite(c) {
			continue
		}
		// Match pandas df["close"].shift(1).tail(len(recent)) with fallback to open on idx==0.
		pc := o
		if idx > 0 && isFinite(bars[idx-1].Close) {
			pc = bars[idx-1].Close
		}
		rng := h - l
		if rng <= 0 || c <= 0 {
			continue
		}

		topBody := math.Max(o, c)
		upperWick := h - topBody
		upperWickRatio := upperWick / rng
		upperWickPricePct := upperWick / c * 100.0
		bodyRatio := math.Abs(c-o) / rng
		barAmpPct := rng / c * 100.0
		closePos := (c - l) / rng

		if upperWickRatio >= 0.48 && upperWickPricePct >= upperWickPriceThr {
			longWickDays++
		}
		if barAmpPct >= choppyAmpThr && bodyRatio < 0.25 {
			choppyDays++
		}
		if c > pc {
			upClosePositions = append(upClosePositions, closePos)
		}
		if idx == n-1 {
			if upperWickRatio >= 0.56 && upperWickPricePct >= shootingStarPriceThr && closePos <= 0.44 {
				todayShootingStar = true
			}
		}
	}

	avgUpClosePos := 0.55
	if len(upClosePositions) > 0 {
		avgUpClosePos = MeanSlice(upClosePositions)
	}

	// Overhead historical supply ratio: prior ~1 year (max 250 bars) excluding last 20 bars.
	overheadSupplyPct := 0.0
	if n > 30 {
		lbStart := n - 250
		if lbStart < 0 {
			lbStart = 0
		}
		lbEnd := n - 20
		totalVol := 0.0
		aboveVol := 0.0
		threshold := latestClose * 1.03
		for i := lbStart; i < lbEnd; i++ {
			v := bars[i].Volume
			c := bars[i].Close
			if !isFinite(v) || !isFinite(c) {
				continue
			}
			totalVol += v
			if c > threshold {
				aboveVol += v
			}
		}
		if totalVol > 0 {
			overheadSupplyPct = RoundHalfEven(aboveVol/totalVol*100.0, 1)
		}
	}

	ma20 := latestClose
	if n >= 20 {
		sum := 0.0
		valid := true
		for i := n - 20; i < n; i++ {
			if !isFinite(bars[i].Close) {
				valid = false
				break
			}
			sum += bars[i].Close
		}
		if valid {
			ma20 = sum / 20.0
		} else {
			ma20 = math.NaN()
		}
	}
	extMA20Pct := 0.0
	if isFinite(ma20) && ma20 > 0 && isFinite(latestClose) {
		extMA20Pct = RoundHalfEven((latestClose-ma20)/ma20*100.0, 2)
	}

	var maxExtMA20, maxOverhead float64
	switch strategy {
	case "ep_htf":
		maxExtMA20 = 55.0
		maxOverhead = 45.0
	case "weekly_breakout":
		maxExtMA20 = 28.0
		maxOverhead = 42.0
	case "pocket_pivot", "n_pullback":
		if isAShare {
			maxExtMA20 = 20.0
		} else {
			maxExtMA20 = 22.0
		}
		maxOverhead = 55.0
	default:
		if isAShare {
			maxExtMA20 = 22.0
		} else {
			maxExtMA20 = 25.0
		}
		maxOverhead = 45.0
	}

	score := 100.0
	if longWickDays > 2 {
		score -= float64(longWickDays-2) * 7.0
	}
	if todayShootingStar {
		score -= 18.0
	}
	if choppyDays > 1 {
		score -= float64(choppyDays-1) * 7.0
	}
	if avgUpClosePos < 0.55 {
		score -= (0.55 - avgUpClosePos) * 45.0
	}
	if overheadSupplyPct > 15.0 {
		score -= math.Min(28.0, (overheadSupplyPct-15.0)*0.7)
	}
	if extMA20Pct > maxExtMA20*0.75 {
		score -= math.Min(18.0, (extMA20Pct-maxExtMA20*0.75)*1.2)
	}
	score = RoundHalfEven(math.Max(0.0, math.Min(100.0, score)), 1)

	flags := make([]string, 0)
	if longWickDays >= 6 {
		flags = append(flags, fmt.Sprintf("长上影偏多(%d天)", longWickDays))
	}
	if todayShootingStar && strategy != "n_pullback" {
		flags = append(flags, "当日避雷针")
	}
	if choppyDays >= 5 {
		flags = append(flags, fmt.Sprintf("毛刺锯齿(%d天)", choppyDays))
	}
	if overheadSupplyPct > maxOverhead {
		flags = append(flags, fmt.Sprintf("上方套牢重(%d%%)", int(math.RoundToEven(overheadSupplyPct))))
	}
	if extMA20Pct > maxExtMA20 {
		flags = append(flags, fmt.Sprintf("偏离MA20过大(+%.1f%%)", extMA20Pct))
	}
	if score < 52.0 && len(flags) == 0 {
		flags = append(flags, fmt.Sprintf("画质偏低(%d)", int(math.RoundToEven(score))))
	}

	passed := len(flags) == 0 && score >= 52.0
	var note string
	if passed && score >= 78 {
		note = "画质干净"
	} else if passed {
		note = "画质良好"
	} else {
		note = strings.Join(flags, " / ")
	}

	return ChartQualityResult{
		Passed:            passed,
		Score:             score,
		Flags:             flags,
		OverhangRatio:     overheadSupplyPct,
		BiasMA20:          extMA20Pct,
		UpperWickDays:     longWickDays,
		JaggedDays:        choppyDays,
		BullClosePos:      avgUpClosePos,
		TodayShootingStar: todayShootingStar,
		Note:              note,
	}
}
