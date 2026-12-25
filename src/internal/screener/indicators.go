package screener

import (
	"strings"
)

// CommonMetrics holds standard price, MA, 52-week, momentum, and volume indicators
// computed from OHLCV bars (matching chart_patterns.compute_common_metrics).
type CommonMetrics struct {
	TradeDate           string   `json:"trade_date"`
	Close               float64  `json:"close"`
	ChangePct           float64  `json:"change_pct"`
	RSScore             float64  `json:"rs_score"`
	Perf1MPct           *float64 `json:"perf_1m_pct,omitempty"`
	Perf3MPct           *float64 `json:"perf_3m_pct"`
	Perf6MPct           *float64 `json:"perf_6m_pct"`
	Perf1YPct           *float64 `json:"perf_1y_pct"`
	PctFrom52WHigh      *float64 `json:"pct_from_52w_high"`
	PctAbove52WLow      *float64 `json:"pct_above_52w_low"`
	RelativeVolume10D   float64  `json:"relative_volume_10d"`
	SMA5                *float64 `json:"SMA5,omitempty"`
	SMA10               *float64 `json:"SMA10"`
	SMA20               *float64 `json:"SMA20"`
	SMA30               *float64 `json:"SMA30,omitempty"`
	SMA50               *float64 `json:"SMA50"`
	SMA60               *float64 `json:"SMA60,omitempty"`
	SMA150              *float64 `json:"SMA150"`
	SMA200              *float64 `json:"SMA200"`
	DistMA5Pct          *float64 `json:"dist_ma5_pct"`
	DistSMA10Pct        *float64 `json:"dist_sma10_pct"`
	DistMA20Pct         *float64 `json:"dist_ma20_pct"`
	SMA200_1MChgPct     *float64 `json:"sma200_1m_chg_pct"`
	VolContractionRatio *float64 `json:"vol_contraction_ratio"`
	Vol5To30Ratio       *float64 `json:"vol_5_30_ratio"`
	StopLoss7Pct        float64  `json:"stop_loss_7pct"`
}

func extractColumns(bars []Bar) (opens, highs, lows, closes, vols, amts []float64) {
	n := len(bars)
	opens = make([]float64, n)
	highs = make([]float64, n)
	lows = make([]float64, n)
	closes = make([]float64, n)
	vols = make([]float64, n)
	amts = make([]float64, n)
	for i, b := range bars {
		opens[i] = b.Open
		highs[i] = b.High
		lows[i] = b.Low
		closes[i] = b.Close
		vols[i] = b.Volume
		amts[i] = b.Amount
	}
	return
}

// dropNaN filters out non-finite values from a slice.
func dropNaN(vals []float64) []float64 {
	out := make([]float64, 0, len(vals))
	for _, v := range vals {
		if isFinite(v) {
			out = append(out, v)
		}
	}
	return out
}

// IsSMARising computes SMA(window) and checks whether the latest value is strictly greater
// than each lookback offset ago (matching Python _is_sma_rising).
// Returns (rising, non-NaN SMA series).
func IsSMARising(closes []float64, window int, lookbacks []int, requireMonotonic bool) (bool, []float64) {
	smaValid := dropNaN(SMA(closes, window))
	if len(lookbacks) == 0 {
		return false, smaValid
	}
	maxLB := 0
	for _, lb := range lookbacks {
		if lb > maxLB {
			maxLB = lb
		}
	}
	if len(smaValid) <= maxLB {
		return false, smaValid
	}
	last := len(smaValid) - 1
	nowVal := smaValid[last]
	if !isFinite(nowVal) || nowVal <= 0 {
		return false, smaValid
	}
	prevVals := make([]float64, len(lookbacks))
	for i, lb := range lookbacks {
		pv := smaValid[last-lb]
		if !isFinite(pv) || pv <= 0 || nowVal <= pv {
			return false, smaValid
		}
		prevVals[i] = pv
	}
	if requireMonotonic {
		ordered := make([]float64, 1+len(prevVals))
		ordered[0] = nowVal
		copy(ordered[1:], prevVals)
		for i := 0; i < len(ordered)-1; i++ {
			if ordered[i] <= ordered[i+1] {
				return false, smaValid
			}
		}
	}
	return true, smaValid
}

// CountSustainedMAAlignment counts consecutive trailing trading days where
// MA5 > MA10 > MA20 > MA30 > MA60 and MA5/10/20/30 are each strictly higher than the previous day.
// Also returns rounded percentage deviation of latest close from MA5 (nil if unavailable).
func CountSustainedMAAlignment(closes []float64) (int, *float64) {
	n := len(closes)
	if n == 0 {
		return 0, nil
	}
	ma5 := SMA(closes, 5)
	ma10 := SMA(closes, 10)
	ma20 := SMA(closes, 20)
	ma30 := SMA(closes, 30)
	ma60 := SMA(closes, 60)

	var distMA5 *float64
	latestClose := closes[n-1]
	latestMA5 := ma5[n-1]
	if isFinite(latestMA5) && latestMA5 > 0 && isFinite(latestClose) {
		distMA5 = ptrFloat(RoundHalfEven((latestClose-latestMA5)/latestMA5*100.0, 2))
	}

	streak := 0
	for i := n - 1; i >= 1; i-- {
		a, b, c, d, e := ma5[i], ma10[i], ma20[i], ma30[i], ma60[i]
		pa, pb, pc, pd := ma5[i-1], ma10[i-1], ma20[i-1], ma30[i-1]
		if !isFinite(a) || !isFinite(b) || !isFinite(c) || !isFinite(d) || !isFinite(e) ||
			!isFinite(pa) || !isFinite(pb) || !isFinite(pc) || !isFinite(pd) {
			break
		}
		if a > b && b > c && c > d && d > e &&
			a > pa && b > pb && c > pc && d > pd {
			streak++
		} else {
			break
		}
	}
	return streak, distMA5
}

// RelativeVolume10D computes latest volume / mean(previous 10 trading days' volume), rounded to 2 decimals.
// When fewer than 11 bars are provided, if fallbackMean is true it divides by MeanSlice(vols)
// (matching chart_patterns.compute_common_metrics); otherwise it returns 0.0 (matching stage2/livermore).
func RelativeVolume10D(vols []float64, fallbackMean bool) float64 {
	n := len(vols)
	if n == 0 {
		return 0
	}
	var prev10 float64
	if n >= 11 {
		prev10 = MeanSlice(vols[n-11 : n-1])
	} else if fallbackMean {
		prev10 = MeanSlice(vols)
	} else {
		return 0
	}
	if !isFinite(prev10) || prev10 <= 0 {
		return 0
	}
	return RoundHalfEven(vols[n-1]/prev10, 2)
}

// ComputeCommonMetrics computes standard indicators matching chart_patterns.compute_common_metrics.
// Uses trading-day bar counts: 250 bars for 52-week high/low and 20/60/120/240 bars for 1M/3M/6M/1Y momentum.
func ComputeCommonMetrics(bars []Bar) CommonMetrics {
	n := len(bars)
	if n == 0 {
		return CommonMetrics{}
	}
	_, highs, lows, closes, vols, _ := extractColumns(bars)
	latestClose := closes[n-1]
	prevClose := latestClose
	if n >= 2 {
		prevClose = closes[n-2]
	}
	changePct := 0.0
	if prevClose > 0 && isFinite(prevClose) && isFinite(latestClose) {
		changePct = RoundHalfEven((latestClose-prevClose)/prevClose*100.0, 2)
	}

	smaLast := func(w int) *float64 {
		if n < w {
			return nil
		}
		s := SMA(closes, w)
		v := s[n-1]
		if isFinite(v) && v > 0 {
			return ptrFloat(RoundHalfEven(v, 2))
		}
		return nil
	}

	sma5 := smaLast(5)
	sma10 := smaLast(10)
	sma20 := smaLast(20)
	sma30 := smaLast(30)
	sma50 := smaLast(50)
	sma60 := smaLast(60)
	sma150 := smaLast(150)
	sma200 := smaLast(200)

	var distMA5, distSMA10, distMA20 *float64
	if sma5 != nil && *sma5 > 0 {
		distMA5 = ptrFloat(RoundHalfEven((latestClose-*sma5)/(*sma5)*100.0, 2))
	}
	if sma10 != nil && *sma10 > 0 {
		distSMA10 = ptrFloat(RoundHalfEven((latestClose-*sma10)/(*sma10)*100.0, 2))
	}
	if sma20 != nil && *sma20 > 0 {
		distMA20 = ptrFloat(RoundHalfEven((latestClose-*sma20)/(*sma20)*100.0, 2))
	}

	win52w := 250
	if n < win52w {
		win52w = n
	}
	hi52 := MaxSlice(highs[n-win52w:])
	lo52 := MinSlice(lows[n-win52w:])
	var pctFromHi, pctAboveLo *float64
	if isFinite(hi52) && hi52 > 0 {
		pctFromHi = ptrFloat(RoundHalfEven((latestClose-hi52)/hi52*100.0, 2))
	}
	if isFinite(lo52) && lo52 > 0 {
		pctAboveLo = ptrFloat(RoundHalfEven((latestClose-lo52)/lo52*100.0, 2))
	}

	perf := func(days int) *float64 {
		if n <= 1 {
			return nil
		}
		idx := n - 1 - days
		if idx < 0 {
			idx = 0
		}
		base := closes[idx]
		if !isFinite(base) || base <= 0 {
			return nil
		}
		return ptrFloat(RoundHalfEven((latestClose-base)/base*100.0, 2))
	}
	perf1m := perf(20)
	perf3m := perf(60)
	perf6m := perf(120)
	perf1y := perf(240)

	rsScore := 0.0
	if perf3m != nil && perf6m != nil && perf1y != nil {
		rsScore = RoundHalfEven(0.4*(*perf3m)+0.3*(*perf6m)+0.3*(*perf1y), 2)
	} else if perf3m != nil && perf6m != nil {
		rsScore = RoundHalfEven(0.55*(*perf3m)+0.45*(*perf6m), 2)
	} else if perf3m != nil {
		rsScore = *perf3m
	}

	relVol10d := RelativeVolume10D(vols, true)
	contractionRatio := computeContractionRatio(highs, lows, closes)
	vol5To30 := computeVol5To30Ratio(vols)

	var sma200Chg1M *float64
	if n >= 221 {
		sma200Valid := dropNaN(SMA(closes, 200))
		if len(sma200Valid) >= 21 {
			vNow := sma200Valid[len(sma200Valid)-1]
			vOld := sma200Valid[len(sma200Valid)-21]
			if isFinite(vOld) && vOld > 0 {
				sma200Chg1M = ptrFloat(RoundHalfEven((vNow-vOld)/vOld*100.0, 2))
			}
		}
	}

	return CommonMetrics{
		TradeDate:           bars[n-1].Date,
		Close:               RoundHalfEven(latestClose, 2),
		ChangePct:           changePct,
		RSScore:             rsScore,
		Perf1MPct:           perf1m,
		Perf3MPct:           perf3m,
		Perf6MPct:           perf6m,
		Perf1YPct:           perf1y,
		PctFrom52WHigh:      pctFromHi,
		PctAbove52WLow:      pctAboveLo,
		RelativeVolume10D:   relVol10d,
		SMA5:                sma5,
		SMA10:               sma10,
		SMA20:               sma20,
		SMA30:               sma30,
		SMA50:               sma50,
		SMA60:               sma60,
		SMA150:              sma150,
		SMA200:              sma200,
		DistMA5Pct:          distMA5,
		DistSMA10Pct:        distSMA10,
		DistMA20Pct:         distMA20,
		SMA200_1MChgPct:     sma200Chg1M,
		VolContractionRatio: contractionRatio,
		Vol5To30Ratio:       vol5To30,
		StopLoss7Pct:        RoundHalfEven(latestClose*0.93, 2),
	}
}

func computeContractionRatio(highs, lows, closes []float64) *float64 {
	ranges := make([]float64, 0, len(closes))
	for i := range closes {
		if closes[i] > 0 && isFinite(highs[i]) && isFinite(lows[i]) && isFinite(closes[i]) {
			ranges = append(ranges, (highs[i]-lows[i])/closes[i]*100.0)
		}
	}
	if len(ranges) < 40 {
		return nil
	}
	atr10 := MeanSlice(ranges[len(ranges)-10:])
	atr40 := MeanSlice(ranges[len(ranges)-40:])
	if !isFinite(atr10) || !isFinite(atr40) || atr40 <= 0 {
		return nil
	}
	return ptrFloat(RoundHalfEven(atr10/atr40, 2))
}

func computeVol5To30Ratio(vols []float64) *float64 {
	if len(vols) < 30 {
		return nil
	}
	vol5 := MeanSlice(vols[len(vols)-5:])
	vol30 := MeanSlice(vols[len(vols)-30:])
	if !isFinite(vol5) || !isFinite(vol30) || vol30 <= 0 {
		return nil
	}
	return ptrFloat(RoundHalfEven(vol5/vol30, 2))
}

// ClassifyBoard maps a 6-digit A-share stock code to its board name.
func ClassifyBoard(code string) string {
	switch {
	case strings.HasPrefix(code, "688"), strings.HasPrefix(code, "689"):
		return "科创板"
	case strings.HasPrefix(code, "300"), strings.HasPrefix(code, "301"):
		return "创业板"
	case strings.HasPrefix(code, "60"):
		return "沪主板"
	case strings.HasPrefix(code, "00"):
		return "深主板"
	default:
		return "其他"
	}
}

// IsExcludedAShareName excludes ST / *ST / delisting / PT / new-IPO N/C stocks.
func IsExcludedAShareName(name string) bool {
	upper := strings.ToUpper(strings.TrimSpace(name))
	if upper == "" {
		return true
	}
	if strings.Contains(upper, "ST") || strings.Contains(upper, "退") || strings.Contains(upper, "PT") {
		return true
	}
	if strings.HasPrefix(upper, "N") || strings.HasPrefix(upper, "C") {
		return true
	}
	return false
}

// LimitUpThreshold returns the nominal daily limit-up percentage for an A-share stock:
// ST/*ST = 5%, GEM/STAR (300/301/688/689) = 20%, mainboard = 10%.
func LimitUpThreshold(code, name string) float64 {
	upper := strings.ToUpper(strings.TrimSpace(name))
	if strings.Contains(upper, "ST") {
		return 5.0
	}
	if strings.HasPrefix(code, "300") || strings.HasPrefix(code, "301") ||
		strings.HasPrefix(code, "688") || strings.HasPrefix(code, "689") {
		return 20.0
	}
	return 10.0
}

// IsLimitUp checks whether an A-share stock hit its board-aware daily price limit
// (allowing 0.2% rounding tolerance: 9.8% for 10%, 19.8% for 20%, 4.8% for ST 5%).
func IsLimitUp(code, name string, changePct float64) bool {
	return changePct >= LimitUpThreshold(code, name)-0.2
}
