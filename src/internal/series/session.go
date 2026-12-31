package series

import (
	"fmt"
	"strconv"
	"strings"
)

// MinuteSlots is the number of canonical 1-minute slots in an A-share session [09:30..15:00].
const MinuteSlots = 241

// MinuteSlot maps (hour, minute) in Asia/Shanghai onto the 241-slot intraday grid
// [0..240]: 0=09:30, 1..120=09:31..11:30, 121..240=13:01..15:00.
func MinuteSlot(hour, minute int) (int, bool) {
	if hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, false
	}
	hm := hour*60 + minute
	if hm < 9*60+25 {
		return 0, false
	}
	if hm <= 9*60+30 {
		return 0, true
	}
	if hm <= 11*60+30 {
		return 1 + hm - (9*60 + 31), true
	}
	if hm <= 13*60 {
		return 120, true
	}
	if hm <= 15*60 {
		return 121 + hm - (13*60 + 1), true
	}
	return 240, true
}

// SlotHHMM formats a canonical minute slot [0..240] into "HH:MM".
func SlotHHMM(slot int) string {
	if slot <= 0 {
		return "09:30"
	}
	if slot >= 240 {
		return "15:00"
	}
	if slot <= 120 {
		total := 9*60 + 30 + slot
		return fmt.Sprintf("%02d:%02d", total/60, total%60)
	}
	total := 13*60 + (slot - 120)
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

// ParseQuoteTime parses Tencent/Sina-style YYYYMMDDHHMM[SS] timestamps into (dateCompact, hour, minute, ok).
func ParseQuoteTime(quoteTime string) (dateCompact string, hour, minute int, ok bool) {
	s := strings.TrimSpace(quoteTime)
	if len(s) < 12 {
		return "", 0, 0, false
	}
	for i := 0; i < 12; i++ {
		if s[i] < '0' || s[i] > '9' {
			return "", 0, 0, false
		}
	}
	hh, err1 := strconv.Atoi(s[8:10])
	mm, err2 := strconv.Atoi(s[10:12])
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return "", 0, 0, false
	}
	return s[:8], hh, mm, true
}

var usRangeBars = map[string]int{
	"6mo":  135,
	"1y":   260,
	"15mo": 330,
	"18mo": 395,
	"2y":   520,
	"5y":   1300,
}

// USRangeRank maps a Yahoo range string ("6mo", "1y", "18mo", "2y", etc.) to approximate trading bar count
// so both market caching and screener range grouping share one canonical ordering.
func USRangeRank(rng string) int {
	if n, ok := usRangeBars[strings.TrimSpace(rng)]; ok {
		return n
	}
	return 395
}
