package screener

import (
	"fmt"
	"maps"
	"strings"
	"time"
)

// WednesdayLiveResult is the outcome of one real-time evaluation of the Monday-frozen candidate pool.
type WednesdayLiveResult struct {
	// Day is "tue" (Window 2) or "wed" (Window 3).
	Day string
	// MarketState is one of pre_market / trading / closed / historical_closed.
	MarketState string
	AsOfTime    string
	RefreshedAt string
	// Patches carries per-candidate metric updates (keyed by code) to merge onto candidates_json.
	Patches map[string]map[string]any
	// Pool is the freshly evaluated pool for the day (rows sorted by ratio descending).
	Pool []map[string]any
	// Quoted is the number of candidates with a valid live quote.
	Quoted int
}

// WednesdayDayPhase classifies tradeDate relative to now (Asia/Shanghai):
// "future", "pre_market", "trading", "closed" (today after 15:00) or "historical_closed".
func WednesdayDayPhase(tradeDate string, now time.Time) string {
	sh := now.In(shanghaiLocFixed())
	today := sh.Format("2006-01-02")
	hm := sh.Hour()*60 + sh.Minute()
	switch {
	case tradeDate == "" || tradeDate > today:
		return "future"
	case tradeDate < today:
		return "historical_closed"
	case hm < 9*60+25:
		return "pre_market"
	case hm >= 15*60:
		return "closed"
	default:
		return "trading"
	}
}

// EvaluateWednesdayLive applies the original "周三见" turnover rules to the frozen candidate pool:
//
//	day == "tue": tue_amount > mon_amount  → Window 2
//	day == "wed": wed_amount > tue_amount  → Window 3 (tue_amount is the frozen Tuesday full-day turnover)
//
// Stocks without a valid quote (suspended / missing) are never admitted. Candidate rows are never mutated.
func EvaluateWednesdayLive(
	candidates []map[string]any,
	day string,
	tradeDate string,
	quotes map[string]TuesdayLiveQuote,
	now time.Time,
) WednesdayLiveResult {
	phase := WednesdayDayPhase(tradeDate, now)
	sh := now.In(shanghaiLocFixed())
	res := WednesdayLiveResult{
		Day:         day,
		MarketState: phase,
		RefreshedAt: sh.Format("15:04:05"),
		Patches:     map[string]map[string]any{},
		Pool:        []map[string]any{},
	}
	if phase == "future" {
		res.MarketState = "pre_market"
	}
	if phase == "future" || phase == "pre_market" {
		return res
	}
	switch phase {
	case "closed", "historical_closed":
		res.AsOfTime = "15:00"
	default:
		res.AsOfTime = sh.Format("15:04")
	}

	for _, cand := range candidates {
		code := rowCodeKeyLocal(cand)
		q, ok := quotes[code]
		if !ok || q.Price <= 0 || q.Amount <= 0 {
			continue
		}
		res.Quoted++
		monAmt, okMon := mapOptFloat(cand, "mon_amount")
		if !okMon || monAmt <= 0 {
			continue
		}

		row := make(map[string]any, len(cand)+8)
		maps.Copy(row, cand)
		patch := map[string]any{}
		amt := RoundHalfEven(q.Amount, 0)
		ratio := RoundHalfEven(q.Amount/monAmt, 2)

		var hit bool
		switch day {
		case "tue":
			hit = q.Amount > monAmt
			patch["tue_price"] = RoundHalfEven(q.Price, 2)
			patch["tue_close"] = RoundHalfEven(q.Price, 2)
			patch["tue_amount"] = amt
			patch["tue_vs_mon_ratio"] = ratio
			patch["tue_change_pct"] = RoundHalfEven(q.ChangePct, 2)
			patch["in_tuesday_pool"] = hit
		case "wed":
			tueAmt, okTue := mapOptFloat(cand, "tue_amount")
			if !okTue || tueAmt <= 0 {
				continue
			}
			hit = q.Amount > tueAmt
			patch["wed_price"] = RoundHalfEven(q.Price, 2)
			patch["wed_amount"] = amt
			patch["wed_vs_tue_ratio"] = RoundHalfEven(q.Amount/tueAmt, 2)
			patch["wed_vs_mon_ratio"] = ratio
			patch["wed_change_pct"] = RoundHalfEven(q.ChangePct, 2)
			patch["in_wednesday_pool"] = hit
		default:
			continue
		}
		patch["close"] = RoundHalfEven(q.Price, 2)
		patch["change_pct"] = RoundHalfEven(q.ChangePct, 2)
		patch["as_of_time"] = res.AsOfTime
		maps.Copy(row, patch)
		res.Patches[code] = patch
		if hit {
			res.Pool = append(res.Pool, CleanMap(row))
		}
	}

	if day == "tue" {
		sortPoolByRatio(res.Pool, []string{"tue_vs_mon_ratio"})
	} else {
		sortPoolByRatio(res.Pool, []string{"wed_vs_mon_ratio"})
	}
	return res
}

// BuildWednesdayUnion returns the code-deduplicated union of Window 2 and Window 3 pools
// (Window 3 row wins on duplicates since it carries the later metrics), sorted by wed then tue ratio.
func BuildWednesdayUnion(tuesdayPool, wednesdayPool []map[string]any) []map[string]any {
	byCode := make(map[string]map[string]any, len(tuesdayPool)+len(wednesdayPool))
	order := make([]string, 0, len(tuesdayPool)+len(wednesdayPool))
	add := func(rows []map[string]any) {
		for _, r := range rows {
			code := rowCodeKeyLocal(r)
			if code == "" {
				continue
			}
			if _, seen := byCode[code]; !seen {
				order = append(order, code)
				byCode[code] = maps.Clone(r)
				continue
			}
			merged := byCode[code]
			maps.Copy(merged, r)
		}
	}
	add(tuesdayPool)
	add(wednesdayPool)
	out := make([]map[string]any, 0, len(order))
	for _, code := range order {
		out = append(out, byCode[code])
	}
	sortPoolByRatio(out, []string{"wed_vs_mon_ratio", "tue_vs_mon_ratio"})
	return out
}

func rowCodeKeyLocal(row map[string]any) string {
	code, _ := row["code"].(string)
	return strings.TrimSpace(code)
}

// WednesdayLiveMessage is a short human-readable status line for UI toasts.
func WednesdayLiveMessage(res WednesdayLiveResult) string {
	label := "窗口 2"
	if res.Day == "wed" {
		label = "窗口 3"
	}
	return fmt.Sprintf("%s：行情 %d 只，命中 %d 只（截至 %s）", label, res.Quoted, len(res.Pool), res.AsOfTime)
}
