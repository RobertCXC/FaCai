package screener

import (
	"sort"
	"time"
)

// CleanBars normalizes raw OHLCV bars matching chart_patterns._clean_ohlcv:
// drops non-finite values, enforces close > 0, high >= low, volume >= 0,
// trims Date to YYYY-MM-DD, deduplicates by Date keeping the last entry,
// and sorts ascending by Date.
func CleanBars(bars []Bar) []Bar {
	if len(bars) == 0 {
		return []Bar{}
	}
	byDate := make(map[string]Bar, len(bars))
	noDate := make([]Bar, 0)
	for _, b := range bars {
		if !isFinite(b.Open) || !isFinite(b.High) || !isFinite(b.Low) || !isFinite(b.Close) || !isFinite(b.Volume) {
			continue
		}
		if b.Close <= 0 || b.High < b.Low || b.Volume < 0 {
			continue
		}
		amt := b.Amount
		if !isFinite(amt) {
			amt = 0
		}
		d := b.Date
		if len(d) > 10 {
			d = d[:10]
		}
		cleaned := Bar{
			Date:   d,
			Open:   b.Open,
			High:   b.High,
			Low:    b.Low,
			Close:  b.Close,
			Volume: b.Volume,
			Amount: amt,
		}
		if d == "" {
			noDate = append(noDate, cleaned)
		} else {
			byDate[d] = cleaned
		}
	}
	out := make([]Bar, 0, len(byDate)+len(noDate))
	for _, b := range byDate {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Date < out[j].Date
	})
	out = append(out, noDate...)
	return out
}

// fridayBucketKey maps a calendar date to the Friday-ending week bucket used by pandas resample("W-FRI").
// Saturday and Sunday map forward to the following week's Friday; Mon-Fri map to that week's Friday.
func fridayBucketKey(t time.Time) string {
	daysToFri := (int(time.Friday) - int(t.Weekday()) + 7) % 7
	return t.AddDate(0, 0, daysToFri).Format("2006-01-02")
}

// ResampleWeeklyFRIWithDays aggregates daily bars into Friday-ending week buckets
// matching pandas resample("W-FRI") in chart_patterns.resample_to_weekly.
// Output Date is the last trading bar date in each week bucket (not the calendar Friday if absent).
func ResampleWeeklyFRIWithDays(bars []Bar) []WeeklyBar {
	cleaned := CleanBars(bars)
	if len(cleaned) == 0 {
		return []WeeklyBar{}
	}

	out := make([]WeeklyBar, 0, len(cleaned)/5+2)
	curBucket := ""
	curIdx := -1

	for _, b := range cleaned {
		t, err := time.Parse("2006-01-02", b.Date)
		if err != nil {
			continue
		}
		bucket := fridayBucketKey(t)
		if bucket != curBucket {
			curBucket = bucket
			out = append(out, WeeklyBar{
				Bar: Bar{
					Date:   b.Date,
					Open:   b.Open,
					High:   b.High,
					Low:    b.Low,
					Close:  b.Close,
					Volume: b.Volume,
					Amount: b.Amount,
				},
				BarDays: 1,
			})
			curIdx = len(out) - 1
			continue
		}
		wb := &out[curIdx]
		if b.High > wb.High {
			wb.High = b.High
		}
		if b.Low < wb.Low {
			wb.Low = b.Low
		}
		wb.Close = b.Close
		wb.Volume += b.Volume
		wb.Amount += b.Amount
		wb.Date = b.Date
		wb.BarDays++
	}
	return out
}

// ResampleWeeklyFRI aggregates daily bars into Friday-ending week buckets
// matching pandas resample("W-FRI") in chart_patterns.resample_to_weekly.
// Date is the last trading bar date in each bucket; Open=first, High=max, Low=min, Close=last,
// Volume=sum, Amount=sum.
func ResampleWeeklyFRI(bars []Bar) []Bar {
	weekly := ResampleWeeklyFRIWithDays(bars)
	out := make([]Bar, len(weekly))
	for i, wb := range weekly {
		out[i] = wb.Bar
	}
	return out
}
