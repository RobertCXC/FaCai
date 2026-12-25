package screener

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
)

// AShareEvaluateFn evaluates a single A-share stock against daily bars.
type AShareEvaluateFn func(item AShareCandidate, bars []Bar, params AShareParams) (map[string]any, string)

// AShareFunnelFn builds the elimination funnel steps for an A-share strategy.
type AShareFunnelFn func(preStats, kStats map[string]int, params AShareParams) []FunnelStep

// StrategySpec combines public metadata with execution hooks for a strategy.
type StrategySpec struct {
	StrategyInfo
	AShareKlineDays int
	USRange         string
	AShareEvaluate  AShareEvaluateFn
	AShareFunnel    AShareFunnelFn
}

var (
	catalogSpecs = []StrategyInfo{
		{
			ID:             "stage2",
			Name:           "Stage 2 趋势模板",
			ShortName:      "Stage 2",
			Description:    "《股票魔法师》第二阶段趋势模板：严格多头排列、52周强度、中长线斜率与连续齐头向上。",
			Markets:        []string{MarketAShare, MarketUS},
			Category:       "trend",
			DefaultSortKey: "rs_score",
			HasRSMetrics:   true,
			UsesAlignDays:  true,
			UsesYFinance:   true,
			Order:          10,
		},
		{
			ID:             "livermore",
			Name:           "Livermore 放量波段",
			ShortName:      "Livermore",
			Description:    "利弗莫尔强势放量波段：站稳50/200日均线多头上方，叠加10日相对放量突破信号。",
			Markets:        []string{MarketAShare, MarketUS},
			Category:       "momentum",
			DefaultSortKey: "relative_volume_10d",
			HasRSMetrics:   false,
			UsesAlignDays:  false,
			UsesYFinance:   false,
			Order:          20,
		},
		{
			ID:             "vcp",
			Name:           "真·VCP 波动收缩",
			ShortName:      "真·VCP",
			Description:    "波动率逐级收缩 + 右侧紧绷地量蓄势或突破枢轴。",
			Markets:        []string{MarketAShare, MarketUS},
			Category:       "pattern",
			DefaultSortKey: "setup_score",
			HasRSMetrics:   true,
			UsesAlignDays:  false,
			UsesYFinance:   true,
			Order:          30,
		},
		{
			ID:             "pocket_pivot",
			Name:           "口袋支点 + 均线粘合",
			ShortName:      "口袋支点",
			Description:    "平台内部机构抢筹点火：放量超过近10日最大阴量且贴近粘合均线。",
			Markets:        []string{MarketAShare, MarketUS},
			Category:       "pattern",
			DefaultSortKey: "setup_score",
			HasRSMetrics:   true,
			UsesAlignDays:  false,
			UsesYFinance:   true,
			Order:          40,
		},
		{
			ID:             "n_pullback",
			Name:           "N字回踩二波",
			ShortName:      "N字回踩",
			Description:    "标志性放量启动大阳/涨停立柱后 2~7 日缩量回踩不破底，低吸或反包二波。",
			Markets:        []string{MarketAShare, MarketUS},
			Category:       "pattern",
			DefaultSortKey: "setup_score",
			HasRSMetrics:   true,
			UsesAlignDays:  false,
			UsesYFinance:   true,
			Order:          50,
		},
		{
			ID:             "ep_htf",
			Name:           "EP 跳空 / 高位旗形",
			ShortName:      "EP / 旗形",
			Description:    "标志性放量跳空突破（EP）或旗杆急涨后缩量高位紧绷旗形（HTF）且缺口不补。",
			Markets:        []string{MarketAShare, MarketUS},
			Category:       "pattern",
			DefaultSortKey: "setup_score",
			HasRSMetrics:   true,
			UsesAlignDays:  false,
			UsesYFinance:   true,
			Order:          60,
		},
		{
			ID:             "weekly_breakout",
			Name:           "周线大底突破",
			ShortName:      "周线大底",
			Description:    "Stage 1 长期大箱体底部放量突破左峰，30周均线走平转多。",
			Markets:        []string{MarketAShare, MarketUS},
			Category:       "pattern",
			DefaultSortKey: "setup_score",
			HasRSMetrics:   true,
			UsesAlignDays:  false,
			UsesYFinance:   true,
			Order:          70,
		},
	}

	registryMu sync.RWMutex
	registry   = map[string]StrategySpec{}
)

func cloneStrategyInfo(info StrategyInfo) StrategyInfo {
	mkts := make([]string, len(info.Markets))
	copy(mkts, info.Markets)
	info.Markets = mkts
	return info
}

func init() {
	RegisterStrategy(StrategySpec{
		StrategyInfo:    cloneStrategyInfo(catalogSpecs[0]), // stage2
		AShareKlineDays: DefaultAShareKlineLen,
		USRange:         DefaultUSRange,
		AShareEvaluate: func(item AShareCandidate, bars []Bar, params AShareParams) (map[string]any, string) {
			// Match Python registry.py / CLI: clean_chart_filter only gates pattern strategies.
			return EvaluateAShareStage2(item, bars, params.AlignDays, params.MinAvgAmount, false)
		},
		AShareFunnel: buildAShareStage2Funnel,
	})
	RegisterStrategy(StrategySpec{
		StrategyInfo:    cloneStrategyInfo(catalogSpecs[1]), // livermore
		AShareKlineDays: DefaultAShareKlineLen,
		USRange:         DefaultUSRange,
		AShareEvaluate: func(item AShareCandidate, bars []Bar, params AShareParams) (map[string]any, string) {
			// Match Python registry.py / CLI: clean_chart_filter only gates pattern strategies.
			return EvaluateAShareLivermore(item, bars, params.MinAvgAmount, false)
		},
		AShareFunnel: buildAShareLivermoreFunnel,
	})
	RegisterStrategy(StrategySpec{
		StrategyInfo:    cloneStrategyInfo(catalogSpecs[2]), // vcp
		AShareKlineDays: DefaultAShareKlineLen,
		USRange:         DefaultUSRange,
		AShareEvaluate: func(item AShareCandidate, bars []Bar, params AShareParams) (map[string]any, string) {
			return EvaluateAShareChartPattern(item, bars, "vcp", params.MinAvgAmount, params.CleanChartFilter)
		},
		AShareFunnel: makeAShareChartFunnel("VCP 波动逐级收缩", "drop_vcp_contraction"),
	})
	RegisterStrategy(StrategySpec{
		StrategyInfo:    cloneStrategyInfo(catalogSpecs[3]), // pocket_pivot
		AShareKlineDays: DefaultAShareKlineLen,
		USRange:         DefaultUSRange,
		AShareEvaluate: func(item AShareCandidate, bars []Bar, params AShareParams) (map[string]any, string) {
			return EvaluateAShareChartPattern(item, bars, "pocket_pivot", params.MinAvgAmount, params.CleanChartFilter)
		},
		AShareFunnel: makeAShareChartFunnel("口袋支点量价点火", "drop_pocket_vol"),
	})
	RegisterStrategy(StrategySpec{
		StrategyInfo:    cloneStrategyInfo(catalogSpecs[4]), // n_pullback
		AShareKlineDays: DefaultAShareKlineLen,
		USRange:         DefaultUSRange,
		AShareEvaluate: func(item AShareCandidate, bars []Bar, params AShareParams) (map[string]any, string) {
			return EvaluateAShareChartPattern(item, bars, "n_pullback", params.MinAvgAmount, params.CleanChartFilter)
		},
		AShareFunnel: makeAShareChartFunnel("阳柱启动 & 缩量回踩", "drop_n_pillar", "drop_n_pullback"),
	})
	RegisterStrategy(StrategySpec{
		StrategyInfo:    cloneStrategyInfo(catalogSpecs[5]), // ep_htf
		AShareKlineDays: DefaultAShareKlineLen,
		USRange:         DefaultUSRange,
		AShareEvaluate: func(item AShareCandidate, bars []Bar, params AShareParams) (map[string]any, string) {
			return EvaluateAShareChartPattern(item, bars, "ep_htf", params.MinAvgAmount, params.CleanChartFilter)
		},
		AShareFunnel: makeAShareChartFunnel("EP 跳空 / 高位旗形", "drop_ep_signal"),
	})
	RegisterStrategy(StrategySpec{
		StrategyInfo:    cloneStrategyInfo(catalogSpecs[6]), // weekly_breakout
		AShareKlineDays: WeeklyAShareKlineLen,
		USRange:         WeeklyUSRange,
		AShareEvaluate: func(item AShareCandidate, bars []Bar, params AShareParams) (map[string]any, string) {
			return EvaluateAShareChartPattern(item, bars, "weekly_breakout", params.MinAvgAmount, params.CleanChartFilter)
		},
		AShareFunnel: makeAShareChartFunnel("周线大箱体放量破左峰", "drop_weekly_base", "drop_weekly_breakout"),
	})
}

// AllStrategySpecs returns metadata for all 7 catalog strategies (including P1 placeholders),
// sorted by Order then ID.
func AllStrategySpecs() []StrategyInfo {
	out := make([]StrategyInfo, len(catalogSpecs))
	for i, s := range catalogSpecs {
		out[i] = cloneStrategyInfo(s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// RegisterStrategy registers or replaces a runnable strategy specification.
func RegisterStrategy(spec StrategySpec) {
	registryMu.Lock()
	defer registryMu.Unlock()
	spec.StrategyInfo = cloneStrategyInfo(spec.StrategyInfo)
	registry[spec.ID] = spec
}

// GetStrategy looks up a registered runnable strategy by ID.
func GetStrategy(id string) (StrategySpec, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	spec, ok := registry[id]
	if !ok {
		return StrategySpec{}, false
	}
	spec.StrategyInfo = cloneStrategyInfo(spec.StrategyInfo)
	return spec, true
}

// ListStrategies returns all registered runnable strategies sorted by Order then ID,
// optionally filtered by market ("ashare" or "us").
func ListStrategies(market string) []StrategyInfo {
	registryMu.RLock()
	defer registryMu.RUnlock()
	out := make([]StrategyInfo, 0, len(registry))
	for _, spec := range registry {
		if market != "" && !slices.Contains(spec.Markets, market) {
			continue
		}
		out = append(out, cloneStrategyInfo(spec.StrategyInfo))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// ResolveStrategies validates and deduplicates strategy IDs for the given market.
func ResolveStrategies(market string, ids []string) ([]StrategySpec, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("请至少选择一个选股策略。")
	}
	resolved := make([]StrategySpec, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, raw := range ids {
		sid := strings.TrimSpace(raw)
		if sid == "" || seen[sid] {
			continue
		}
		spec, ok := GetStrategy(sid)
		if !ok {
			return nil, fmt.Errorf("未注册的选股策略：%s", sid)
		}
		if !slices.Contains(spec.Markets, market) {
			return nil, fmt.Errorf("策略「%s」暂不支持 %s 市场。", spec.Name, market)
		}
		seen[sid] = true
		resolved = append(resolved, spec)
	}
	if len(resolved) == 0 {
		return nil, fmt.Errorf("请至少选择一个有效的选股策略。")
	}
	return resolved, nil
}

func buildAShareCommonFunnel(preStats, kStats map[string]int) ([]FunnelStep, int, int) {
	raw := preStats["raw"]
	afterBoardST := max(0, raw-preStats["drop_board"]-preStats["drop_st_new"]-preStats["drop_invalid"])
	afterMCapLiq := max(0, afterBoardST-preStats["drop_mcap_price"]-preStats["drop_liquidity"])
	pool := preStats["pool"]
	klineOK := kStats["kline_tx"] + kStats["kline_em"] + kStats["kline_cache"]
	afterBasicK := max(0, klineOK-kStats["drop_kline_short"]-kStats["drop_avg_amount"])
	afterMA := max(0, afterBasicK-kStats["drop_ma_align"])
	kept := kStats["kept"]

	steps := []FunnelStep{
		{Name: "全市场快照拉取", Count: raw, Dropped: 0, Note: "活跃 A 股初始快照"},
		{
			Name:    "剔除板块 / ST / 次新",
			Count:   afterBoardST,
			Dropped: raw - afterBoardST,
			Note:    fmt.Sprintf("板块-%d / ST次新-%d", preStats["drop_board"], preStats["drop_st_new"]),
		},
		{
			Name:    "市值 / 股价 / 流动性",
			Count:   afterMCapLiq,
			Dropped: afterBoardST - afterMCapLiq,
			Note:    fmt.Sprintf("市值股价-%d / 成交额-%d", preStats["drop_mcap_price"], preStats["drop_liquidity"]),
		},
		{
			Name:    "进入 K 线精筛池",
			Count:   pool,
			Dropped: max(0, afterMCapLiq-pool),
			Note:    "风控/动量过滤 + 扫描上限",
		},
		{
			Name:    "日线有效 & 20日均额",
			Count:   afterBasicK,
			Dropped: max(0, pool-afterBasicK),
			Note:    fmt.Sprintf("拉取成功 %d，均额不足-%d", klineOK, kStats["drop_avg_amount"]),
		},
		{
			Name:    "均线多头排列校验",
			Count:   afterMA,
			Dropped: max(0, afterBasicK-afterMA),
			Note:    fmt.Sprintf("排列不符-%d", kStats["drop_ma_align"]),
		},
	}
	return steps, afterMA, kept
}

func buildAShareStage2Funnel(preStats, kStats map[string]int, _ AShareParams) []FunnelStep {
	steps, afterMA, kept := buildAShareCommonFunnel(preStats, kStats)
	steps = append(steps, FunnelStep{
		Name:    "52周位置 & 斜率 & 齐头向上",
		Count:   kept,
		Dropped: max(0, afterMA-kept),
		Note: fmt.Sprintf(
			"52周-%d / 斜率-%d / 均线缠绕-%d",
			kStats["drop_52w_pos"], kStats["drop_sma_slope"], kStats["drop_ma_chop"],
		),
	})
	return steps
}

func buildAShareLivermoreFunnel(preStats, kStats map[string]int, _ AShareParams) []FunnelStep {
	steps, afterMA, kept := buildAShareCommonFunnel(preStats, kStats)
	steps = append(steps, FunnelStep{
		Name:    "10日相对量能 >= 1.5",
		Count:   kept,
		Dropped: max(0, afterMA-kept),
		Note:    fmt.Sprintf("量能不足-%d", kStats["drop_rel_vol"]),
	})
	return steps
}

func buildUSStage2Funnel(totalCount int, stats map[string]int, useYFinance bool) []FunnelStep {
	raw := stats["raw"]
	afterBL := max(0, raw-stats["blacklisted"]-stats["invalid_data"])
	kept := stats["kept"]
	afterTVRules := max(
		0,
		afterBL-stats["drop_ma_align"]-stats["drop_52w_pos"]-stats["drop_crash"]-stats["drop_spike"],
	)
	steps := []FunnelStep{
		{
			Name:    "TradingView 扫描命中",
			Count:   totalCount,
			Dropped: 0,
			Note:    fmt.Sprintf("拉取头部 %d 只", raw),
		},
		{
			Name:    "剔除黑名单 / 缺失数据",
			Count:   afterBL,
			Dropped: max(0, raw-afterBL),
			Note:    fmt.Sprintf("黑名单-%d", stats["blacklisted"]),
		},
		{
			Name:    "多头排列 & 52周位置 & 风控",
			Count:   afterTVRules,
			Dropped: max(0, afterBL-afterTVRules),
			Note: fmt.Sprintf(
				"均线-%d / 52周-%d / 涨跌风控-%d",
				stats["drop_ma_align"], stats["drop_52w_pos"], stats["drop_crash"]+stats["drop_spike"],
			),
		},
	}
	if useYFinance {
		steps = append(steps, FunnelStep{
			Name:    "yfinance 斜率 & 齐头向上",
			Count:   kept,
			Dropped: max(0, afterTVRules-kept),
			Note: fmt.Sprintf(
				"斜率-%d / 缠绕-%d",
				stats["drop_sma_slope"], stats["drop_ma_chop"],
			),
		})
	}
	return steps
}

func makeAShareChartFunnel(stepLabel string, patternDropKeys ...string) AShareFunnelFn {
	keys := append([]string(nil), patternDropKeys...)
	return func(preStats, kStats map[string]int, params AShareParams) []FunnelStep {
		raw := preStats["raw"]
		afterBoardST := max(0, raw-preStats["drop_board"]-preStats["drop_st_new"]-preStats["drop_invalid"])
		afterMCapLiq := max(0, afterBoardST-preStats["drop_mcap_price"]-preStats["drop_liquidity"])
		pool := preStats["pool"]
		klineOK := kStats["kline_tx"] + kStats["kline_em"] + kStats["kline_cache"]
		afterBasicK := max(0, klineOK-kStats["drop_kline_short"]-kStats["drop_avg_amount"])
		afterTrend := max(0, afterBasicK-kStats["drop_trend_base"])
		patternDrops := 0
		for _, k := range keys {
			patternDrops += kStats[k]
		}
		afterPattern := max(0, afterTrend-patternDrops)
		kept := kStats["kept"]

		steps := []FunnelStep{
			{Name: "全市场快照拉取", Count: raw, Dropped: 0, Note: "活跃 A 股初始快照"},
			{
				Name:    "剔除板块 / ST / 次新",
				Count:   afterBoardST,
				Dropped: raw - afterBoardST,
				Note:    fmt.Sprintf("板块-%d / ST次新-%d", preStats["drop_board"], preStats["drop_st_new"]),
			},
			{
				Name:    "市值 / 股价 / 流动性",
				Count:   afterMCapLiq,
				Dropped: afterBoardST - afterMCapLiq,
				Note:    fmt.Sprintf("市值股价-%d / 成交额-%d", preStats["drop_mcap_price"], preStats["drop_liquidity"]),
			},
			{
				Name:    "进入 K 线精筛池",
				Count:   pool,
				Dropped: max(0, afterMCapLiq-pool),
				Note:    "风控/初筛排序 + 扫描上限",
			},
			{
				Name:    "日线有效 & 20日均额",
				Count:   afterBasicK,
				Dropped: max(0, pool-afterBasicK),
				Note:    fmt.Sprintf("拉取成功 %d，均额不足-%d", klineOK, kStats["drop_avg_amount"]),
			},
			{
				Name:    "趋势底座校验",
				Count:   afterTrend,
				Dropped: max(0, afterBasicK-afterTrend),
				Note:    fmt.Sprintf("趋势底座不符-%d", kStats["drop_trend_base"]),
			},
			{
				Name:    stepLabel,
				Count:   afterPattern,
				Dropped: max(0, afterTrend-afterPattern),
				Note:    fmt.Sprintf("形态未达标-%d", patternDrops),
			},
		}
		if params.CleanChartFilter {
			steps = append(steps, FunnelStep{
				Name:    "画质过滤（去毛刺/重套牢）",
				Count:   kept,
				Dropped: max(0, afterPattern-kept),
				Note:    fmt.Sprintf("画质淘汰-%d", kStats["drop_chart_quality"]),
			})
		}
		return steps
	}
}

func chartStrategyFunnelMeta(id string) (string, []string) {
	switch id {
	case "vcp":
		return "VCP 波动逐级收缩", []string{"drop_vcp_contraction"}
	case "pocket_pivot":
		return "口袋支点量价点火", []string{"drop_pocket_vol"}
	case "n_pullback":
		return "阳柱启动 & 缩量回踩", []string{"drop_n_pillar", "drop_n_pullback"}
	case "ep_htf":
		return "EP 跳空 / 高位旗形", []string{"drop_ep_signal"}
	case "weekly_breakout":
		return "周线大箱体放量破左峰", []string{"drop_weekly_base", "drop_weekly_breakout"}
	default:
		return id, nil
	}
}

func buildUSChartFunnel(
	totalCount int,
	poolLen int,
	stats map[string]int,
	spec StrategySpec,
	cleanChartFilter bool,
) []FunnelStep {
	stepLabel, patternDropKeys := chartStrategyFunnelMeta(spec.ID)
	raw := stats["raw"]
	afterBL := max(0, raw-stats["blacklisted"]-stats["invalid_data"])
	afterPre := max(0, afterBL-stats["drop_pre_filter"])
	afterYF := max(0, poolLen-stats["drop_yf_missing"]-stats["drop_kline_short"])
	afterTrend := max(0, afterYF-stats["drop_trend_base"])
	patternDrops := 0
	for _, k := range patternDropKeys {
		patternDrops += stats[k]
	}
	afterPattern := max(0, afterTrend-patternDrops)
	kept := stats["kept"]

	steps := []FunnelStep{
		{
			Name:    "TradingView 扫描命中",
			Count:   totalCount,
			Dropped: 0,
			Note:    fmt.Sprintf("拉取头部 %d 只", raw),
		},
		{
			Name:    "黑名单 & 轻量前置初筛",
			Count:   afterPre,
			Dropped: max(0, raw-afterPre),
			Note:    fmt.Sprintf("黑名单-%d / 前置-%d", stats["blacklisted"], stats["drop_pre_filter"]),
		},
		{
			Name:    "yfinance 行情 & 趋势底座",
			Count:   afterTrend,
			Dropped: max(0, poolLen-afterTrend),
			Note: fmt.Sprintf(
				"缺失-%d / 趋势-%d",
				stats["drop_yf_missing"]+stats["drop_kline_short"], stats["drop_trend_base"],
			),
		},
		{
			Name:    stepLabel,
			Count:   afterPattern,
			Dropped: max(0, afterTrend-afterPattern),
			Note:    fmt.Sprintf("形态未达标-%d", patternDrops),
		},
	}
	if cleanChartFilter {
		steps = append(steps, FunnelStep{
			Name:    "画质过滤（去毛刺/重套牢）",
			Count:   kept,
			Dropped: max(0, afterPattern-kept),
			Note:    fmt.Sprintf("画质淘汰-%d", stats["drop_chart_quality"]),
		})
	}
	return steps
}

func buildUSLivermoreFunnel(totalCount int, stats map[string]int) []FunnelStep {
	raw := stats["raw"]
	afterBL := max(0, raw-stats["blacklisted"]-stats["invalid_data"])
	kept := stats["kept"]
	return []FunnelStep{
		{
			Name:    "TradingView 扫描命中",
			Count:   totalCount,
			Dropped: 0,
			Note:    fmt.Sprintf("拉取头部 %d 只", raw),
		},
		{
			Name:    "剔除黑名单 / 缺失数据",
			Count:   afterBL,
			Dropped: max(0, raw-afterBL),
			Note:    fmt.Sprintf("黑名单-%d", stats["blacklisted"]),
		},
		{
			Name:    "涨跌风控过滤",
			Count:   kept,
			Dropped: max(0, afterBL-kept),
			Note:    fmt.Sprintf("暴跌-%d / 脉冲-%d", stats["drop_crash"], stats["drop_spike"]),
		},
	}
}
