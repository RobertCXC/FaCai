package theme

import (
	"encoding/json"
	"strings"
	"testing"
)

func strPtr(s string) *string { return &s }

func assertOptStr(t *testing.T, label string, got, want *string) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Fatalf("%s: got %q, want nil", label, *got)
		}
		return
	}
	if got == nil {
		t.Fatalf("%s: got nil, want %q", label, *want)
	}
	if *got != *want {
		t.Fatalf("%s: got %q, want %q", label, *got, *want)
	}
}

func TestNormalizeStockSymbol(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		market  string
		want    string
		wantErr string
	}{
		// A-share valid cases
		{name: "sh main plain", raw: "600519", market: MarketAShare, want: "600519.SH"},
		{name: "sh main lower prefix", raw: "sh600519", market: MarketAShare, want: "600519.SH"},
		{name: "sh main upper suffix", raw: "600519.SH", market: MarketAShare, want: "600519.SH"},
		{name: "star 688", raw: "688981", market: MarketAShare, want: "688981.SH"},
		{name: "star 689 cdr", raw: "689009.sh", market: MarketAShare, want: "689009.SH"},
		{name: "sz main", raw: "000001", market: MarketAShare, want: "000001.SZ"},
		{name: "gem 30", raw: "sz300750", market: MarketAShare, want: "300750.SZ"},
		{name: "trimmed", raw: "  300750.sz  ", market: MarketAShare, want: "300750.SZ"},

		// A-share invalid cases
		{name: "wrong suffix for sh", raw: "600519.SZ", market: MarketAShare, wantErr: "归属交易所应为 .SH"},
		{name: "wrong prefix for sz", raw: "sh300750", market: MarketAShare, wantErr: "归属交易所应为 .SZ"},
		{name: "unsupported bse prefix", raw: "430047", market: MarketAShare, wantErr: "暂不支持的 A 股代码前缀"},
		{name: "unsupported b-share prefix", raw: "900901", market: MarketAShare, wantErr: "暂不支持的 A 股代码前缀"},
		{name: "bad length", raw: "60051", market: MarketAShare, wantErr: "无效的 A 股代码格式"},
		{name: "empty code", raw: "   ", market: MarketAShare, wantErr: "请输入股票代码"},

		// US valid cases
		{name: "us lower", raw: "nvda", market: MarketUS, want: "NVDA.US"},
		{name: "us suffix", raw: "NVDA.US", market: MarketUS, want: "NVDA.US"},
		{name: "us exchange prefix", raw: "NASDAQ:nvda", market: MarketUS, want: "NVDA.US"},
		{name: "us dash class", raw: "BRK-B", market: MarketUS, want: "BRK.B.US"},
		{name: "us exchange and suffix", raw: "NYSE:brk-b.us", market: MarketUS, want: "BRK.B.US"},
		{name: "us dot class", raw: "BRK.B.US", market: MarketUS, want: "BRK.B.US"},

		// US invalid cases
		{name: "us numeric only", raw: "600519", market: MarketUS, wantErr: "无效的美股代码格式"},
		{name: "us empty after prefix", raw: "NASDAQ:.US", market: MarketUS, wantErr: "无效的美股代码格式"},

		// Invalid market rejection (unified ashare | us only)
		{name: "reject legacy CN", raw: "600519", market: "CN", wantErr: "不支持的市场类型"},
		{name: "reject legacy US", raw: "NVDA", market: "US", wantErr: "不支持的市场类型"},
		{name: "reject uppercase ASHARE", raw: "600519", market: "ASHARE", wantErr: "不支持的市场类型"},
		{name: "reject empty market", raw: "600519", market: "", wantErr: "不支持的市场类型"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeStockSymbol(tc.raw, tc.market)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil (symbol=%q)", tc.wantErr, got)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("expected error containing %q, got %q", tc.wantErr, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseAndValidateThemes_RejectsInvalidMarketAndFormat(t *testing.T) {
	if _, err := ParseAndValidateThemes(`{"name":"T","stocks":[]}`, "CN", "auto"); err == nil {
		t.Fatal("expected legacy market CN to be rejected")
	}
	if _, err := ParseAndValidateThemes(`{"name":"T","stocks":[]}`, "US", "auto"); err == nil {
		t.Fatal("expected legacy market US to be rejected")
	}
	if _, err := ParseAndValidateThemes(`{"name":"T","stocks":[]}`, "hk", "auto"); err == nil {
		t.Fatal("expected unknown market hk to be rejected")
	}
	if _, err := ParseAndValidateThemes(`{"name":"T","stocks":[]}`, MarketAShare, "yaml"); err == nil {
		t.Fatal("expected unknown format yaml to be rejected")
	}
}

func TestParseAndValidateThemes_FencedJSONWrapperObject(t *testing.T) {
	raw := "```json\r\n" + `{
  "version": "1.0",
  "market": "us",
  "themes": [
    {
      "name": "固态电池",
      "description": "半固态与全固态核心链",
      "stocks": [
        {
          "symbol": "sz300750",
          "name": "宁德时代",
          "sub_theme": "硫化物电解质",
          "relevance": "核心正宗",
          "character": "趋势中军",
          "recognition": "核心前排",
          "core_logic": "硫化物中试线领先"
        },
        {
          "code": "600519",
          "name": "贵州茅台",
          "segment": "对照观察",
          "relevance": "胡编标签",
          "character": "未标注",
          "recognition": "N/A",
          "logic": "测试非标枚举降级"
        },
        {
          "symbol": "600519.SZ",
          "name": "错误后缀"
        },
        {
          "symbol": "300750",
          "name": "重复宁德"
        },
        "688981",
        12345,
        {
          "name": "缺代码"
        }
      ]
    }
  ]
}` + "\r\n```"

	res, err := ParseAndValidateThemes(raw, MarketAShare, "auto")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.DetectedFormat != "json" {
		t.Fatalf("detected_format: got %q, want json", res.DetectedFormat)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "us") {
		t.Fatalf("expected market mismatch global warning, got %v", res.Warnings)
	}
	if len(res.Themes) != 1 {
		t.Fatalf("themes count: got %d, want 1", len(res.Themes))
	}

	th := res.Themes[0]
	if th.Name != "固态电池" || th.Description != "半固态与全固态核心链" {
		t.Fatalf("unexpected theme header: %+v", th)
	}
	// Expected: 300750.SZ, 600519.SH, 600519.SZ(err), 688981.SH, 12345(err), ""(err). Duplicate 300750 deduplicated.
	if len(th.Stocks) != 6 {
		t.Fatalf("stocks len: got %d, want 6: %+v", len(th.Stocks), th.Stocks)
	}
	// Warnings: invalid relevance for 600519.SH + duplicate 300750.SZ
	if len(th.Warnings) != 2 {
		t.Fatalf("expected 2 theme warnings, got %v", th.Warnings)
	}

	s0 := th.Stocks[0]
	if s0.Symbol != "300750.SZ" || s0.SubTheme != "硫化物电解质" || s0.Error != "" {
		t.Fatalf("unexpected s0: %+v", s0)
	}
	assertOptStr(t, "s0.Relevance", s0.Relevance, strPtr("核心正宗"))
	assertOptStr(t, "s0.Character", s0.Character, strPtr("趋势中军"))
	assertOptStr(t, "s0.Recognition", s0.Recognition, strPtr("核心前排"))

	s1 := th.Stocks[1]
	if s1.Symbol != "600519.SH" || s1.SubTheme != "对照观察" || s1.CoreLogic != "测试非标枚举降级" || s1.Error != "" {
		t.Fatalf("unexpected s1: %+v", s1)
	}
	assertOptStr(t, "s1.Relevance", s1.Relevance, nil)
	assertOptStr(t, "s1.Character", s1.Character, nil)
	assertOptStr(t, "s1.Recognition", s1.Recognition, nil)

	if th.Stocks[2].Error == "" || th.Stocks[2].Symbol != "600519.SZ" {
		t.Fatalf("expected suffix error on s2, got %+v", th.Stocks[2])
	}
	if th.Stocks[3].Symbol != "688981.SH" || th.Stocks[3].Name != "688981.SH" || th.Stocks[3].Error != "" {
		t.Fatalf("expected string shorthand stock on s3, got %+v", th.Stocks[3])
	}
	if th.Stocks[4].Error == "" || th.Stocks[4].Symbol != "12345" {
		t.Fatalf("expected invalid item error on s4, got %+v", th.Stocks[4])
	}
	if th.Stocks[5].Error == "" || th.Stocks[5].Symbol != "" {
		t.Fatalf("expected missing symbol error on s5, got %+v", th.Stocks[5])
	}
}

func TestParseAndValidateThemes_JSONSingleObjectAndArrayAndMerge(t *testing.T) {
	// Single theme object
	single := `{"name":"AI算力","desc":"单题材简写","stocks":[{"symbol":"nvda","name":"NVIDIA","relevance":"核心正宗"}]}`
	res, err := ParseAndValidateThemes(single, MarketUS, "")
	if err != nil {
		t.Fatalf("unexpected error for single object: %v", err)
	}
	if res.DetectedFormat != "json" || len(res.Themes) != 1 || res.Themes[0].Description != "单题材简写" {
		t.Fatalf("unexpected single object result: %+v", res)
	}
	if res.Themes[0].Stocks[0].Symbol != "NVDA.US" {
		t.Fatalf("got %q, want NVDA.US", res.Themes[0].Stocks[0].Symbol)
	}

	// Array with duplicate theme names to merge + non-nil empty warnings
	arr := `[
		{"name":"量子计算","stocks":[{"symbol":"IONQ","name":"IonQ"}]},
		{"name":"量子计算","stocks":[{"symbol":"RGTI","name":"Rigetti"},{"symbol":"IONQ"}]}
	]`
	res2, err := ParseAndValidateThemes(arr, MarketUS, "auto")
	if err != nil {
		t.Fatalf("unexpected error for array: %v", err)
	}
	if len(res2.Themes) != 1 {
		t.Fatalf("expected merged single theme, got %d", len(res2.Themes))
	}
	if len(res2.Themes[0].Stocks) != 2 {
		t.Fatalf("expected 2 merged stocks, got %+v", res2.Themes[0].Stocks)
	}
	if len(res2.Warnings) != 1 || !strings.Contains(res2.Warnings[0], "重复题材") {
		t.Fatalf("expected duplicate theme warning, got %v", res2.Warnings)
	}
}

func TestParseAndValidateThemes_NonNilEmptySlicesJSON(t *testing.T) {
	res, err := ParseAndValidateThemes(`[{"name":"空题材"}]`, MarketAShare, "auto")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal error: %v", err)
	}
	s := string(b)
	if strings.Contains(s, `"warnings":null`) || strings.Contains(s, `"stocks":null`) {
		t.Fatalf("expected non-nil empty JSON arrays, got %s", s)
	}
}

func TestParseAndValidateThemes_FixedTextFormat(t *testing.T) {
	raw := `
// 这是注释行
---
# 忽略的单井号注释

【量子计算】Quantum hardware leaders
| --- | --- |
> 离子阱路线
IONQ ｜ IonQ ｜ 核心正宗 ｜ 趋势中军 ｜ 核心前排 ｜ 离子阱路线领先 | 海外标杆
[超导路线]
BRK-B | Berkshire | 随便写 | 跟风老庄 | 老龙头 | 价值对比观察
- [光量子路线]
RGTI | Rigetti | 产业链受益
- [简写逻辑]
QBTS | D-Wave | 退火量子计算先驱
`
	res, err := ParseAndValidateThemes(raw, MarketUS, "auto")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.DetectedFormat != "text" {
		t.Fatalf("detected_format: got %q, want text", res.DetectedFormat)
	}
	if len(res.Themes) != 1 {
		t.Fatalf("themes count: got %d, want 1", len(res.Themes))
	}
	th := res.Themes[0]
	if th.Name != "量子计算" || th.Description != "Quantum hardware leaders" {
		t.Fatalf("unexpected header: %+v", th)
	}
	if len(th.Stocks) != 4 {
		t.Fatalf("stocks len: got %d, want 4: %+v", len(th.Stocks), th.Stocks)
	}

	s0 := th.Stocks[0]
	if s0.Symbol != "IONQ.US" || s0.SubTheme != "离子阱路线" || s0.CoreLogic != "离子阱路线领先 | 海外标杆" {
		t.Fatalf("unexpected s0: %+v", s0)
	}
	assertOptStr(t, "s0.Relevance", s0.Relevance, strPtr("核心正宗"))
	assertOptStr(t, "s0.Character", s0.Character, strPtr("趋势中军"))
	assertOptStr(t, "s0.Recognition", s0.Recognition, strPtr("核心前排"))

	s1 := th.Stocks[1]
	if s1.Symbol != "BRK.B.US" || s1.SubTheme != "超导路线" {
		t.Fatalf("unexpected s1: %+v", s1)
	}
	assertOptStr(t, "s1.Relevance", s1.Relevance, nil)
	assertOptStr(t, "s1.Character", s1.Character, strPtr("跟风老庄"))
	assertOptStr(t, "s1.Recognition", s1.Recognition, strPtr("老龙头"))
	if len(th.Warnings) != 1 || !strings.Contains(th.Warnings[0], "随便写") {
		t.Fatalf("expected invalid enum warning for BRK.B.US, got %v", th.Warnings)
	}

	s2 := th.Stocks[2]
	if s2.Symbol != "RGTI.US" || s2.SubTheme != "光量子路线" || s2.CoreLogic != "" {
		t.Fatalf("unexpected s2: %+v", s2)
	}
	assertOptStr(t, "s2.Relevance", s2.Relevance, strPtr("产业链受益"))

	s3 := th.Stocks[3]
	if s3.Symbol != "QBTS.US" || s3.SubTheme != "简写逻辑" || s3.CoreLogic != "退火量子计算先驱" {
		t.Fatalf("unexpected s3: %+v", s3)
	}
	assertOptStr(t, "s3.Relevance", s3.Relevance, nil)
}

func TestParseAndValidateThemes_MarkdownHeadingAndFencedText(t *testing.T) {
	raw := "```text\n## 低空经济 | eVTOL核心链\n> 整机\n600519 | 贵州茅台\n```"
	res, err := ParseAndValidateThemes(raw, MarketAShare, "auto")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.DetectedFormat != "text" || len(res.Themes) != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.Themes[0].Name != "低空经济" || res.Themes[0].Description != "eVTOL核心链" {
		t.Fatalf("unexpected theme: %+v", res.Themes[0])
	}
	if res.Themes[0].Stocks[0].Symbol != "600519.SH" {
		t.Fatalf("unexpected symbol: %+v", res.Themes[0].Stocks[0])
	}
}

func TestParseAndValidateThemes_TruncationByRunes(t *testing.T) {
	longTheme := strings.Repeat("题", 80)
	longDesc := strings.Repeat("述", 250)
	longSub := strings.Repeat("细", 80)
	longName := strings.Repeat("名", 130)
	longLogic := strings.Repeat("逻", 240)

	payload := map[string]any{
		"name":        longTheme,
		"description": longDesc,
		"stocks": []any{
			map[string]any{
				"symbol":     "600519",
				"name":       longName,
				"sub_theme":  longSub,
				"core_logic": longLogic,
			},
		},
	}
	b, _ := json.Marshal(payload)

	res, err := ParseAndValidateThemes(string(b), MarketAShare, "json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	th := res.Themes[0]
	st := th.Stocks[0]
	if got := len([]rune(th.Name)); got != 60 {
		t.Fatalf("theme name runes: got %d, want 60", got)
	}
	if got := len([]rune(th.Description)); got != 200 {
		t.Fatalf("theme description runes: got %d, want 200", got)
	}
	if got := len([]rune(st.SubTheme)); got != 60 {
		t.Fatalf("sub_theme runes: got %d, want 60", got)
	}
	if got := len([]rune(st.Name)); got != 100 {
		t.Fatalf("stock name runes: got %d, want 100", got)
	}
	if got := len([]rune(st.CoreLogic)); got != 200 {
		t.Fatalf("core_logic runes: got %d, want 200", got)
	}
}

func TestParseAndValidateThemes_Errors(t *testing.T) {
	cases := []struct {
		name    string
		content string
		market  string
		format  string
		wantErr string
	}{
		{name: "empty content", content: "   ", market: MarketAShare, format: "auto", wantErr: "请先粘贴"},
		{name: "empty fenced block", content: "```json\n   \n```", market: MarketAShare, format: "auto", wantErr: "请先粘贴"},
		{name: "broken json", content: "{\n  \"name\": bad\n}", market: MarketAShare, format: "json", wantErr: "第 2 行"},
		{name: "json wrong top level", content: `"hello"`, market: MarketAShare, format: "json", wantErr: "对象或数组"},
		{name: "json bad object schema", content: `{"foo":"bar"}`, market: MarketAShare, format: "json", wantErr: "JSON 结构不符合规范"},
		{name: "json empty array", content: `[]`, market: MarketAShare, format: "json", wantErr: "没有包含任何题材"},
		{name: "json theme not object", content: `[123]`, market: MarketAShare, format: "json", wantErr: "第 1 个题材项"},
		{name: "json theme missing name", content: `[{"stocks":[]}]`, market: MarketAShare, format: "json", wantErr: "缺少 name"},
		{name: "json stocks not array", content: `[{"name":"T","stocks":"oops"}]`, market: MarketAShare, format: "json", wantErr: "必须是数组"},
		{name: "text missing header", content: "600519 | 贵州茅台", market: MarketAShare, format: "text", wantErr: "未找到题材标题行"},
		{name: "text comments only", content: "// just comment\n---\n# ignored", market: MarketAShare, format: "text", wantErr: "未解析出任何题材"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseAndValidateThemes(tc.content, tc.market, tc.format); err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			} else if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %q", tc.wantErr, err.Error())
			}
		})
	}
}
