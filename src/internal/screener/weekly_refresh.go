package screener

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// ErrWeeklyRunNotFound indicates the requested Tuesday/Wednesday run record does not exist.
var ErrWeeklyRunNotFound = errors.New("run not found")

// WeeklyRefreshQuotes abstracts external live quote and daily bar lookups required by
// Tuesday and Wednesday refresh state machines.
type WeeklyRefreshQuotes interface {
	FetchLiveQuotes(ctx context.Context, codes []string, lite bool) (quotes map[string]TuesdayLiveQuote, source string, err error)
	FetchDailyBars(ctx context.Context, code string, limit int) ([]Bar, error)
}

// FetchHistoricalDateQuotes concurrently loads daily QFQ bars for targetDate across codes
// and converts matching bars into TuesdayLiveQuote snapshots (15:00 closing values).
func FetchHistoricalDateQuotes(
	ctx context.Context,
	codes []string,
	targetDate string,
	fetchDaily func(ctx context.Context, code string, limit int) ([]Bar, error),
) map[string]TuesdayLiveQuote {
	out := make(map[string]TuesdayLiveQuote)
	if fetchDaily == nil || len(codes) == 0 || strings.TrimSpace(targetDate) == "" {
		return out
	}
	unique := DedupeStrings(codes)
	if len(unique) == 0 {
		return out
	}

	dateCompact := strings.ReplaceAll(strings.TrimSpace(targetDate), "-", "")
	type itemRes struct {
		code string
		q    TuesdayLiveQuote
		ok   bool
	}
	jobs := make(chan string, len(unique))
	for _, c := range unique {
		jobs <- c
	}
	close(jobs)

	workers := min(12, len(unique))
	resCh := make(chan itemRes, len(unique))
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for code := range jobs {
				if ctx.Err() != nil {
					return
				}
				reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
				bars, err := fetchDaily(reqCtx, code, 8)
				cancel()
				if err != nil || len(bars) == 0 {
					continue
				}
				cl, hi, amt, chgPtr, ok := ExtractDateBarMetrics(code, bars, targetDate)
				if !ok || cl <= 0 {
					continue
				}
				chg := 0.0
				if chgPtr != nil {
					chg = *chgPtr
				}
				resCh <- itemRes{
					code: code,
					q: TuesdayLiveQuote{
						Code:      code,
						Price:     cl,
						High:      hi,
						ChangePct: chg,
						Amount:    amt,
						Time:      dateCompact + "150000",
					},
					ok: true,
				}
			}
		})
	}
	go func() {
		wg.Wait()
		close(resCh)
	}()
	for r := range resCh {
		if r.ok {
			out[r.code] = r.q
		}
	}
	return out
}

// DedupeStrings trims, drops empty strings, and returns unique values preserving order.
func DedupeStrings(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

// ExtractRowCodes extracts deduplicated stock codes from one or more row slices.
func ExtractRowCodes(pools ...[]map[string]any) []string {
	codes := make([]string, 0)
	seen := make(map[string]struct{})
	for _, pool := range pools {
		for _, row := range pool {
			code, _ := row["code"].(string)
			code = strings.TrimSpace(code)
			if code == "" {
				continue
			}
			if _, dup := seen[code]; !dup {
				seen[code] = struct{}{}
				codes = append(codes, code)
			}
		}
	}
	return codes
}

// WednesdayCandidateCodes extracts unique candidate codes, optionally requiring positive tue_amount.
func WednesdayCandidateCodes(rows []map[string]any, requirePositiveTueAmount bool) []string {
	codes := make([]string, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if requirePositiveTueAmount {
			tueAmt := 0.0
			switch v := row["tue_amount"].(type) {
			case float64:
				tueAmt = v
			case int:
				tueAmt = float64(v)
			case int64:
				tueAmt = float64(v)
			}
			if tueAmt <= 0 {
				continue
			}
		}
		code, _ := row["code"].(string)
		code = strings.TrimSpace(code)
		if code == "" {
			continue
		}
		if _, dup := seen[code]; !dup {
			seen[code] = struct{}{}
			codes = append(codes, code)
		}
	}
	return codes
}
