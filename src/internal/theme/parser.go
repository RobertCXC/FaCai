package theme

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	fenceRe         = regexp.MustCompile("(?is)^\\s*```(?:json|text|txt|markdown|md)?[ \\t]*\\r?\\n(.*?)\\r?\\n[ \\t]*```\\s*$")
	bracketHeaderRe = regexp.MustCompile(`^【\s*(.+?)\s*】\s*(?:[:：\-—|｜]\s*)?(.*)$`)
	mdHeaderRe      = regexp.MustCompile(`^#{2,3}\s+(.+?)(?:\s*[|｜\-—]\s*(.*))?$`)
	subThemeRe      = regexp.MustCompile(`^(?:>\s*(.*)|[-*]\s*\[(.+?)\]\s*$|\[([^\[\]]+)\]\s*)$`)
	pipeSplitRe     = regexp.MustCompile(`[|｜]`)
	separatorLineRe = regexp.MustCompile(`^[-=*_—─|｜:\s]+$`)
)

type rawTheme struct {
	name        string
	description string
	market      string
	stocks      []rawStock
}

type rawStock struct {
	symbol      string
	name        string
	subTheme    string
	relevance   any
	character   any
	recognition any
	coreLogic   string
	invalidItem string
	isInvalid   bool
}

// ParseAndValidateThemes parses raw AI JSON or fixed-format text content and validates
// all themes and stock entries against the unified targetMarket ("ashare" or "us").
// requestedFormat must be "", "auto", "json", or "text".
func ParseAndValidateThemes(rawContent, targetMarket, requestedFormat string) (*ParseResult, error) {
	mkt, err := validateTargetMarket(targetMarket)
	if err != nil {
		return nil, err
	}

	reqFmt := strings.ToLower(strings.TrimSpace(requestedFormat))
	if reqFmt == "" {
		reqFmt = "auto"
	}
	if reqFmt != "auto" && reqFmt != "json" && reqFmt != "text" {
		return nil, fmt.Errorf("不支持的导入格式：%s（仅支持 auto、json 或 text）", requestedFormat)
	}

	cleaned := stripCodeFence(rawContent)
	if cleaned == "" {
		return nil, errors.New("请先粘贴 AI 导出的 JSON 或固定格式文本。")
	}

	detected := detectFormat(cleaned, reqFmt)
	var rawThemes []rawTheme
	if detected == "json" {
		rawThemes, err = parseJSONThemes(cleaned, mkt)
	} else {
		rawThemes, err = parseTextThemes(cleaned, mkt)
	}
	if err != nil {
		return nil, err
	}
	if len(rawThemes) == 0 {
		return nil, errors.New("导入内容中没有包含任何题材。")
	}

	globalWarnings := []string{}
	validatedThemes := make([]ParsedTheme, 0, len(rawThemes))
	themeIdxByName := make(map[string]int, len(rawThemes))
	seenSymbolsByTheme := make(map[string]map[string]struct{}, len(rawThemes))

	for _, rawT := range rawThemes {
		themeMarket := rawT.market
		if themeMarket == "" {
			themeMarket = mkt
		}
		if themeMarket != mkt {
			globalWarnings = append(globalWarnings, fmt.Sprintf(
				"题材「%s」标注市场为 %s，已按当前导入市场 %s 校验。",
				rawT.name, themeMarket, mkt,
			))
			themeMarket = mkt
		}

		idx, exists := themeIdxByName[rawT.name]
		if exists {
			globalWarnings = append(globalWarnings, fmt.Sprintf("输入中存在重复题材「%s」，将自动合并。", rawT.name))
		} else {
			idx = len(validatedThemes)
			themeIdxByName[rawT.name] = idx
			seenSymbolsByTheme[rawT.name] = make(map[string]struct{})
			validatedThemes = append(validatedThemes, ParsedTheme{
				Name:        rawT.name,
				Description: rawT.description,
				Stocks:      []ParsedStock{},
				Warnings:    []string{},
			})
		}

		target := &validatedThemes[idx]
		seenSymbols := seenSymbolsByTheme[rawT.name]

		for _, rawS := range rawT.stocks {
			if rawS.isInvalid {
				target.Stocks = append(target.Stocks, ParsedStock{
					Symbol: truncateRunes(rawS.invalidItem, 24),
					Error:  "标的项格式不正确",
				})
				continue
			}

			rawSym := strings.TrimSpace(rawS.symbol)
			if rawSym == "" {
				target.Stocks = append(target.Stocks, ParsedStock{
					Name:      cleanText(rawS.name, maxStockNameLen),
					SubTheme:  cleanText(rawS.subTheme, maxSubThemeLen),
					CoreLogic: cleanText(rawS.coreLogic, maxCoreLogicLen),
					Error:     "缺少股票代码 symbol",
				})
				continue
			}

			symbol, normErr := NormalizeStockSymbol(rawSym, themeMarket)
			if normErr != nil {
				target.Stocks = append(target.Stocks, ParsedStock{
					Symbol:    rawSym,
					Name:      cleanText(rawS.name, maxStockNameLen),
					SubTheme:  cleanText(rawS.subTheme, maxSubThemeLen),
					CoreLogic: cleanText(rawS.coreLogic, maxCoreLogicLen),
					Error:     normErr.Error(),
				})
				continue
			}

			if _, dup := seenSymbols[symbol]; dup {
				target.Warnings = append(target.Warnings, fmt.Sprintf("输入内重复代码 %s，已自动去重", symbol))
				continue
			}
			seenSymbols[symbol] = struct{}{}

			rel := normalizeOptionalEnum(rawS.relevance, validRelevanceSet, symbol+" 相关度", &target.Warnings)
			char := normalizeOptionalEnum(rawS.character, validCharacterSet, symbol+" 股性", &target.Warnings)
			rec := normalizeOptionalEnum(rawS.recognition, validRecognitionSet, symbol+" 辨识度", &target.Warnings)

			name := cleanText(rawS.name, maxStockNameLen)
			if name == "" {
				name = symbol
			}
			target.Stocks = append(target.Stocks, ParsedStock{
				Symbol:      symbol,
				Name:        name,
				SubTheme:    cleanText(rawS.subTheme, maxSubThemeLen),
				Relevance:   rel,
				Character:   char,
				Recognition: rec,
				CoreLogic:   cleanText(rawS.coreLogic, maxCoreLogicLen),
			})
		}
	}

	return &ParseResult{
		DetectedFormat: detected,
		Themes:         validatedThemes,
		Warnings:       globalWarnings,
	}, nil
}

func stripCodeFence(raw string) string {
	text := strings.TrimSpace(raw)
	if m := fenceRe.FindStringSubmatch(text); m != nil {
		return strings.TrimSpace(m[1])
	}
	return text
}

func detectFormat(text, requested string) string {
	if requested == "json" || requested == "text" {
		return requested
	}
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return "json"
	}
	return "text"
}

func parseJSONThemes(text, defaultMarket string) ([]rawTheme, error) {
	var data any
	if err := json.Unmarshal([]byte(text), &data); err != nil {
		var synErr *json.SyntaxError
		if errors.As(err, &synErr) {
			line, col := offsetToLineCol(text, synErr.Offset)
			return nil, fmt.Errorf("JSON 格式解析失败（第 %d 行第 %d 列）：%s", line, col, synErr.Error())
		}
		return nil, fmt.Errorf("JSON 格式解析失败：%s", err.Error())
	}

	var rawItems []any
	globalMarket := defaultMarket

	switch v := data.(type) {
	case map[string]any:
		if mktStr, ok := v["market"].(string); ok && strings.TrimSpace(mktStr) != "" {
			globalMarket = strings.TrimSpace(mktStr)
		}
		if themesVal, ok := v["themes"].([]any); ok {
			rawItems = themesVal
		} else if _, hasName := v["name"]; hasName {
			if _, hasStocks := v["stocks"].([]any); hasStocks {
				rawItems = []any{v}
			} else {
				return nil, errors.New("JSON 结构不符合规范：请提供包含 themes 数组的对象，或单个包含 name 和 stocks 的题材对象。")
			}
		} else {
			return nil, errors.New("JSON 结构不符合规范：请提供包含 themes 数组的对象，或单个包含 name 和 stocks 的题材对象。")
		}
	case []any:
		rawItems = v
	default:
		return nil, errors.New("JSON 顶层必须是对象或数组。")
	}

	parsed := make([]rawTheme, 0, len(rawItems))
	for i, item := range rawItems {
		idx := i + 1
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("第 %d 个题材项不是有效的 JSON 对象。", idx)
		}
		name := cleanText(obj["name"], maxThemeNameLen)
		if name == "" {
			return nil, fmt.Errorf("第 %d 个题材缺少 name（题材名称）。", idx)
		}
		desc := cleanText(firstNonEmpty(obj["description"], obj["desc"]), maxDescriptionLen)

		themeMarket := globalMarket
		if mktStr, ok := obj["market"].(string); ok && strings.TrimSpace(mktStr) != "" {
			themeMarket = strings.TrimSpace(mktStr)
		}

		var stockItems []any
		if rawStocksVal, exists := obj["stocks"]; exists && rawStocksVal != nil {
			arr, ok := rawStocksVal.([]any)
			if !ok {
				return nil, fmt.Errorf("题材「%s」的 stocks 必须是数组。", name)
			}
			stockItems = arr
		}

		stocks := make([]rawStock, 0, len(stockItems))
		for _, sItem := range stockItems {
			switch sv := sItem.(type) {
			case string:
				stocks = append(stocks, rawStock{symbol: strings.TrimSpace(sv)})
			case map[string]any:
				stocks = append(stocks, rawStock{
					symbol:      firstNonEmpty(sv["symbol"], sv["code"]),
					name:        anyToString(sv["name"]),
					subTheme:    firstNonEmpty(sv["sub_theme"], sv["segment"], sv["branch"], sv["sub_category"]),
					relevance:   sv["relevance"],
					character:   sv["character"],
					recognition: sv["recognition"],
					coreLogic:   firstNonEmpty(sv["core_logic"], sv["logic"]),
				})
			default:
				stocks = append(stocks, rawStock{
					invalidItem: anyToString(sItem),
					isInvalid:   true,
				})
			}
		}

		parsed = append(parsed, rawTheme{
			name:        name,
			description: desc,
			market:      themeMarket,
			stocks:      stocks,
		})
	}

	return parsed, nil
}

func parseTextThemes(text, defaultMarket string) ([]rawTheme, error) {
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(normalized, "\n")

	themes := []rawTheme{}
	currentIdx := -1
	currentSubTheme := ""

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "```") || separatorLineRe.MatchString(line) {
			continue
		}

		if m := bracketHeaderRe.FindStringSubmatch(line); m != nil {
			name := cleanText(m[1], maxThemeNameLen)
			desc := cleanText(m[2], maxDescriptionLen)
			if name == "" {
				continue
			}
			themes = append(themes, rawTheme{
				name:        name,
				description: desc,
				market:      defaultMarket,
				stocks:      []rawStock{},
			})
			currentIdx = len(themes) - 1
			currentSubTheme = ""
			continue
		}

		if m := mdHeaderRe.FindStringSubmatch(line); m != nil {
			name := cleanText(m[1], maxThemeNameLen)
			desc := cleanText(m[2], maxDescriptionLen)
			if name == "" {
				continue
			}
			themes = append(themes, rawTheme{
				name:        name,
				description: desc,
				market:      defaultMarket,
				stocks:      []rawStock{},
			})
			currentIdx = len(themes) - 1
			currentSubTheme = ""
			continue
		}

		// Ignore single '#' comment lines or deeper markdown headings without theme names.
		if strings.HasPrefix(line, "#") {
			continue
		}

		if currentIdx < 0 {
			return nil, fmt.Errorf("未找到题材标题行。请以「【题材名称】简要说明」开头（出错行：%s）。", truncateRunes(line, 40))
		}

		if m := subThemeRe.FindStringSubmatch(line); m != nil {
			subLabel := m[1]
			if subLabel == "" {
				subLabel = m[2]
			}
			if subLabel == "" {
				subLabel = m[3]
			}
			currentSubTheme = cleanText(subLabel, maxSubThemeLen)
			continue
		}

		rawParts := pipeSplitRe.Split(line, -1)
		parts := make([]string, len(rawParts))
		for i, p := range rawParts {
			parts[i] = strings.TrimSpace(p)
		}
		if len(parts) == 0 || parts[0] == "" {
			continue
		}

		rawSymbol := parts[0]
		rawName := ""
		if len(parts) >= 2 {
			rawName = parts[1]
		}

		var rel, char, rec any
		logic := ""
		if len(parts) == 3 {
			// Shorthand: symbol | name | relevance (if standard enum) or core_logic.
			if _, ok := validRelevanceSet[parts[2]]; ok {
				rel = parts[2]
			} else {
				logic = parts[2]
			}
		} else {
			if len(parts) >= 3 {
				rel = parts[2]
			}
			if len(parts) >= 4 {
				char = parts[3]
			}
			if len(parts) >= 5 {
				rec = parts[4]
			}
			if len(parts) >= 6 {
				logic = strings.Join(parts[5:], " | ")
			}
		}

		themes[currentIdx].stocks = append(themes[currentIdx].stocks, rawStock{
			symbol:      rawSymbol,
			name:        rawName,
			subTheme:    currentSubTheme,
			relevance:   rel,
			character:   char,
			recognition: rec,
			coreLogic:   logic,
		})
	}

	if len(themes) == 0 {
		return nil, errors.New("未解析出任何题材，请检查输入格式是否为【题材名称】+ 标的列表。")
	}
	return themes, nil
}

func normalizeOptionalEnum(value any, allowed map[string]struct{}, fieldLabel string, warnings *[]string) *string {
	if value == nil {
		return nil
	}
	s := strings.TrimSpace(anyToString(value))
	if _, isEmpty := emptyEnumTokens[s]; isEmpty {
		return nil
	}
	if _, ok := allowed[s]; ok {
		v := s
		return &v
	}
	*warnings = append(*warnings, fmt.Sprintf("%s「%s」不在标准枚举中，已自动留空", fieldLabel, s))
	return nil
}

func cleanText(value any, maxLen int) string {
	s := strings.TrimSpace(anyToString(value))
	if s == "" {
		return ""
	}
	return truncateRunes(s, maxLen)
}

func truncateRunes(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen])
}

func firstNonEmpty(values ...any) string {
	for _, v := range values {
		s := strings.TrimSpace(anyToString(v))
		if s != "" {
			return s
		}
	}
	return ""
}

func anyToString(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		return fmt.Sprint(x)
	}
}

func offsetToLineCol(text string, offset int64) (line, col int) {
	line, col = 1, 1
	if offset <= 0 {
		return line, col
	}
	if offset > int64(len(text)) {
		offset = int64(len(text))
	}
	for _, r := range text[:offset] {
		if r == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}
