package screener

import "github.com/RobertCXC/FaCai/src/internal/series"

// CleanBars normalizes raw OHLCV bars matching chart_patterns._clean_ohlcv.
func CleanBars(bars []Bar) []Bar {
	return series.CleanBars(bars)
}

// ResampleWeeklyFRIWithDays aggregates daily bars into Friday-ending week buckets
// matching pandas resample("W-FRI") in chart_patterns.resample_to_weekly.
func ResampleWeeklyFRIWithDays(bars []Bar) []WeeklyBar {
	return series.ResampleWeeklyFRIWithDays(bars)
}

// ResampleWeeklyFRI aggregates daily bars into Friday-ending week buckets
// matching pandas resample("W-FRI") in chart_patterns.resample_to_weekly.
func ResampleWeeklyFRI(bars []Bar) []Bar {
	return series.ResampleWeeklyFRI(bars)
}
