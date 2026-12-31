package market

import (
	"fmt"
	"strings"
)

// AShareSymbolMeta holds normalized A-share symbol representations across Tencent, Eastmoney, and standard notation.
type AShareSymbolMeta struct {
	Code6   string // e.g. "600519"
	Prefix  string // "sh" | "sz" | "bj"
	MktFlag int    // 1 | 0
	StdSym  string // e.g. "600519.SH"
	TxSym   string // e.g. "sh600519"
	EMSecID string // e.g. "1.600519"
	Board   string // e.g. "沪主板" | "深主板" | "创业板" | "科创板" | "北交所" | "其他"
}

// BuildAShareSymbolMeta derives standard A-share symbol metadata from a 6-digit code
// and an optional exchange flag (1=sh, 0=sz). When allowBSE is true, non-SH/SZ boards
// map to "bj" / "北交所".
func BuildAShareSymbolMeta(code6 string, marketFlag *int, allowBSE bool) AShareSymbolMeta {
	mktPrefix, mktFlag := ashareMarketPrefix(code6, marketFlag)
	board := ClassifyAShareBoard(code6)
	if allowBSE && board == "其他" {
		board = "北交所"
		mktPrefix = "bj"
	}
	return AShareSymbolMeta{
		Code6:   code6,
		Prefix:  mktPrefix,
		MktFlag: mktFlag,
		StdSym:  code6 + "." + strings.ToUpper(mktPrefix),
		TxSym:   mktPrefix + code6,
		EMSecID: fmt.Sprintf("%d.%s", mktFlag, code6),
		Board:   board,
	}
}

// NormalizeAShareSymbolMeta validates a user-entered A-share code and returns its full AShareSymbolMeta.
func NormalizeAShareSymbolMeta(raw string) (AShareSymbolMeta, error) {
	code6, prefixed, board, err := NormalizeAShareCode(raw)
	if err != nil {
		return AShareSymbolMeta{}, err
	}
	mktFlag := 0
	if prefixed == "sh" {
		mktFlag = 1
	}
	return AShareSymbolMeta{
		Code6:   code6,
		Prefix:  prefixed,
		MktFlag: mktFlag,
		StdSym:  code6 + "." + strings.ToUpper(prefixed),
		TxSym:   prefixed + code6,
		EMSecID: fmt.Sprintf("%d.%s", mktFlag, code6),
		Board:   board,
	}, nil
}
