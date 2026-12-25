// Package theme parses and validates standardized AI JSON and fixed-format text
// payloads for importing stock themes and stock-theme annotations.
package theme

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	// SchemaVersion identifies the standardized AI theme import JSON schema.
	SchemaVersion = "1.0"

	// Unified market identifiers across DB, backend, and frontend.
	MarketAShare = "ashare"
	MarketUS     = "us"

	maxThemeNameLen   = 60
	maxDescriptionLen = 200
	maxSubThemeLen    = 60
	maxStockNameLen   = 100
	maxCoreLogicLen   = 200
)

var (
	// ValidRelevance lists allowed values for stock relevance in a theme.
	ValidRelevance = []string{"核心正宗", "产业链受益", "纯情绪蹭概念"}
	// ValidCharacter lists allowed values for stock trading character.
	ValidCharacter = []string{"连板妖股", "趋势中军", "20cm弹性", "跟风老庄"}
	// ValidRecognition lists allowed values for stock market recognition.
	ValidRecognition = []string{"老龙头", "核心前排", "补涨小弟"}

	validRelevanceSet   = toStringSet(ValidRelevance)
	validCharacterSet   = toStringSet(ValidCharacter)
	validRecognitionSet = toStringSet(ValidRecognition)

	emptyEnumTokens = map[string]struct{}{
		"":     {},
		"无":    {},
		"空":    {},
		"未标注":  {},
		"-":    {},
		"N/A":  {},
		"null": {},
		"None": {},
	}

	cnSymbolRe         = regexp.MustCompile(`^(?:(SH|SZ)(\d{6})|(\d{6})(?:\.(SH|SZ))?)$`)
	usTickerRe         = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,7}(?:\.[A-Z0-9]{1,3})?$`)
	usExchangePrefixRe = regexp.MustCompile(`^(?:NASDAQ|NYSE|AMEX|ARCA|BATS|OTC):`)
)

// ParsedStock holds a single parsed and validated stock entry inside a theme.
// When Error is non-empty, Symbol preserves the raw code (if any) and the row
// represents a validation failure rather than an importable stock.
type ParsedStock struct {
	Symbol      string  `json:"symbol"`
	Name        string  `json:"name"`
	SubTheme    string  `json:"sub_theme"`
	Relevance   *string `json:"relevance"`
	Character   *string `json:"character"`
	Recognition *string `json:"recognition"`
	CoreLogic   string  `json:"core_logic"`
	Error       string  `json:"error,omitempty"`
}

// ParsedTheme holds a single parsed theme with its stock entries and warnings.
type ParsedTheme struct {
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Stocks      []ParsedStock `json:"stocks"`
	Warnings    []string      `json:"warnings"`
}

// ParseResult holds the detected input format, parsed themes, and global warnings.
type ParseResult struct {
	DetectedFormat string        `json:"detected_format"`
	Themes         []ParsedTheme `json:"themes"`
	Warnings       []string      `json:"warnings"`
}

func toStringSet(items []string) map[string]struct{} {
	out := make(map[string]struct{}, len(items))
	for _, item := range items {
		out[item] = struct{}{}
	}
	return out
}

func validateTargetMarket(market string) (string, error) {
	mkt := strings.TrimSpace(market)
	if mkt != MarketAShare && mkt != MarketUS {
		return "", fmt.Errorf("不支持的市场类型：%s（仅支持 %s 或 %s，不接受 CN/US）", market, MarketAShare, MarketUS)
	}
	return mkt, nil
}

// NormalizeStockSymbol normalizes a raw stock code into the canonical stored DB symbol
// format for the given unified market ("ashare" -> "600519.SH"/"300750.SZ",
// "us" -> "NVDA.US"/"BRK.B.US").
func NormalizeStockSymbol(raw, market string) (string, error) {
	mkt, err := validateTargetMarket(market)
	if err != nil {
		return "", err
	}

	cleaned := strings.ToUpper(strings.TrimSpace(raw))
	if cleaned == "" {
		return "", errors.New("请输入股票代码。")
	}

	switch mkt {
	case MarketAShare:
		m := cnSymbolRe.FindStringSubmatch(cleaned)
		if m == nil {
			return "", fmt.Errorf("无效的 A 股代码格式：%s（请输入 6 位沪深代码，如 600519 或 300750.SZ）。", raw)
		}
		prefixPart, codeFromPrefix, codeFromSuffix, suffixPart := m[1], m[2], m[3], m[4]
		code := codeFromPrefix
		if code == "" {
			code = codeFromSuffix
		}
		explicitMkt := strings.ToLower(prefixPart)
		if explicitMkt == "" {
			explicitMkt = strings.ToLower(suffixPart)
		}

		if !(strings.HasPrefix(code, "60") ||
			strings.HasPrefix(code, "688") ||
			strings.HasPrefix(code, "689") ||
			strings.HasPrefix(code, "00") ||
			strings.HasPrefix(code, "30")) {
			return "", fmt.Errorf("暂不支持的 A 股代码前缀：%s（仅支持沪深主板/创业板/科创板）。", code)
		}

		expected := "sz"
		if strings.HasPrefix(code, "6") {
			expected = "sh"
		}
		if explicitMkt != "" && explicitMkt != expected {
			return "", fmt.Errorf("A 股代码 %s 归属交易所应为 .%s，而非 .%s。", code, strings.ToUpper(expected), strings.ToUpper(explicitMkt))
		}
		return code + "." + strings.ToUpper(expected), nil

	case MarketUS:
		ticker := usExchangePrefixRe.ReplaceAllString(cleaned, "")
		ticker = strings.TrimSuffix(ticker, ".US")
		ticker = strings.ReplaceAll(ticker, "-", ".")
		if !usTickerRe.MatchString(ticker) {
			return "", fmt.Errorf("无效的美股代码格式：%s（示例：NVDA、NVDA.US、BRK.B）。", raw)
		}
		return ticker + ".US", nil
	}

	return "", fmt.Errorf("不支持的市场类型：%s", market)
}
