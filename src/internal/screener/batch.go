package screener

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// BatchProgressFunc reports incremental multi-strategy batch screening progress.
type BatchProgressFunc func(stage string, progress float64, done, total, kept int, logLine string, strategyCounts map[string]int)

// BatchOutput holds the combined result of a multi-strategy batch run sharing fetched market data.
type BatchOutput struct {
	Market             string         `json:"market"`
	Strategies         []string       `json:"strategies"`
	Params             map[string]any `json:"params"`
	DataSource         string         `json:"data_source"`
	DurationSec        float64        `json:"duration_sec"`
	DedupSavedRequests int            `json:"dedup_saved_requests"`
	Runs               []RunOutput    `json:"runs"`
}

func cloneCounts(src map[string]int) map[string]int {
	if src == nil {
		return nil
	}
	dst := make(map[string]int, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func safeBatchEmit(
	emit BatchProgressFunc,
	stage string,
	progress float64,
	done, total, kept int,
	logLine string,
	strategyCounts map[string]int,
) {
	if emit != nil {
		emit(stage, progress, done, total, kept, logLine, cloneCounts(strategyCounts))
	}
}

func sortAndTrimResultsMulti(rows []map[string]any, sortKeys []string, top int) []map[string]any {
	if len(rows) == 0 {
		return []map[string]any{}
	}
	out := make([]map[string]any, len(rows))
	for i, r := range rows {
		out[i] = CleanMap(r)
	}
	if len(sortKeys) > 0 {
		sort.SliceStable(out, func(i, j int) bool {
			for _, key := range sortKeys {
				vi, oki := mapOptFloat(out[i], key)
				vj, okj := mapOptFloat(out[j], key)
				if oki != okj {
					return oki
				}
				if !oki || vi == vj {
					continue
				}
				return vi > vj
			}
			return false
		})
	}
	if top > 0 && len(out) > top {
		out = out[:top]
	}
	return out
}

func initStrategyCounts(specs []StrategySpec) map[string]int {
	counts := make(map[string]int, len(specs))
	for _, s := range specs {
		counts[s.ID] = 0
	}
	return counts
}

// RunAShareBatch executes one or more A-share strategies in a single pass:
// snapshots are fetched once, candidate pools are unioned and deduplicated by code,
// daily klines are fetched once per unique stock (420 bars if weekly_breakout is included, else 320),
// and each strategy evaluates independently over the shared bars.
func RunAShareBatch(
	ctx context.Context,
	provider MarketProvider,
	strategies []string,
	params AShareParams,
	emit BatchProgressFunc,
) (*BatchOutput, error) {
	if provider == nil {
		return nil, fmt.Errorf("market provider must not be nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return nil, ErrCancelled
	}

	specs, err := ResolveStrategies(MarketAShare, strategies)
	if err != nil {
		return nil, err
	}
	for _, spec := range specs {
		if spec.AShareEvaluate == nil || spec.AShareFunnel == nil {
			return nil, fmt.Errorf("策略「%s」暂不支持 %s 市场。", spec.Name, MarketAShare)
		}
	}

	if params.AlignDays <= 0 {
		params.AlignDays = DefaultAlignDays
	}
	params.Workers = normalizeWorkers(params.Workers)

	t0 := time.Now()
	shortNames := make([]string, len(specs))
	stratIDs := make([]string, len(specs))
	for i, s := range specs {
		shortNames[i] = s.ShortName
		stratIDs[i] = s.ID
	}

	safeBatchEmit(emit, "拉取全市场快照", 5.0, 0, 0, 0,
		fmt.Sprintf("开始拉取 A 股全市场初筛快照（策略：%s；腾讯主力 / 东财 / 新浪回退）...", strings.Join(shortNames, " / ")),
		initStrategyCounts(specs))

	rawRows, snapshotSource, err := provider.FetchAShareSnapshots(ctx, params.MinAvgAmount, params.UseProxy)
	if ctx.Err() != nil {
		return nil, ErrCancelled
	}
	if err != nil {
		return nil, fmt.Errorf("fetch A-share snapshots: %w", err)
	}

	industryByCode := make(map[string]string, len(rawRows))
	for _, r := range rawRows {
		code := strings.TrimSpace(r.Code)
		ind := strings.TrimSpace(r.Industry)
		if code != "" && ind != "" {
			industryByCode[code] = ind
		}
	}

	safeBatchEmit(emit, "初筛过滤", 14.0, 0, len(rawRows), 0,
		fmt.Sprintf("快照获取成功（数据源：%s，原始 %d 只），正在为 %d 个策略执行快速初筛...", snapshotSource, len(rawRows), len(specs)),
		nil)

	if ctx.Err() != nil {
		return nil, ErrCancelled
	}

	preStatsMap := make(map[string]map[string]int, len(specs))
	unionItems := make(map[string]AShareCandidate)
	unionOrder := make([]string, 0)
	codeToSpecs := make(map[string][]StrategySpec)
	codeToKlineDays := make(map[string]int)
	totalPreCandidates := 0
	today := shanghaiToday()

	for _, spec := range specs {
		if ctx.Err() != nil {
			return nil, ErrCancelled
		}
		perParams := params
		perParams.Strategy = spec.ID
		cands, preStats := PrefilterAShare(rawRows, perParams, today)
		preStatsMap[spec.ID] = preStats
		totalPreCandidates += len(cands)
		specDays := spec.AShareKlineDays
		if specDays < 120 {
			specDays = DefaultAShareKlineLen
		}
		for _, item := range cands {
			if _, exists := unionItems[item.Code]; !exists {
				unionItems[item.Code] = item
				unionOrder = append(unionOrder, item.Code)
				codeToKlineDays[item.Code] = specDays
			} else if specDays > codeToKlineDays[item.Code] {
				codeToKlineDays[item.Code] = specDays
			}
			codeToSpecs[item.Code] = append(codeToSpecs[item.Code], spec)
		}
	}

	savedRequests := max(0, totalPreCandidates-len(unionOrder))
	totalUnion := len(unionOrder)

	var logMsg string
	if len(specs) > 1 {
		poolParts := make([]string, len(specs))
		for i, s := range specs {
			poolParts[i] = fmt.Sprintf("%s(%d只)", s.ShortName, preStatsMap[s.ID]["pool"])
		}
		logMsg = fmt.Sprintf("多策略初筛完成：%s，去重后共需拉取 %d 只（复用节省 %d 次日线请求），并发线程=%d",
			strings.Join(poolParts, "、"), totalUnion, savedRequests, params.Workers)
	} else {
		logMsg = fmt.Sprintf("初筛完成，进入 K 线精筛池：%d 只（并发线程=%d）", totalUnion, params.Workers)
	}

	safeBatchEmit(emit, "历史日线精筛", 20.0, 0, totalUnion, 0, logMsg, initStrategyCounts(specs))

	kStatsMap := make(map[string]map[string]int, len(specs))
	keptRowsMap := make(map[string][]map[string]any, len(specs))
	for _, spec := range specs {
		kStatsMap[spec.ID] = newKlineStats(preStatsMap[spec.ID]["pool"])
		keptRowsMap[spec.ID] = make([]map[string]any, 0)
	}
	uniqueKeptCodes := make(map[string]struct{})

	if totalUnion > 0 {
		tK := time.Now()
		type fetchResult struct {
			item   AShareCandidate
			bars   []Bar
			source string
			err    error
		}

		workerCtx, cancelWorkers := context.WithCancel(ctx)
		defer cancelWorkers()

		jobs := make(chan AShareCandidate, totalUnion)
		for _, code := range unionOrder {
			jobs <- unionItems[code]
		}
		close(jobs)

		resultsCh := make(chan fetchResult, totalUnion)
		var wg sync.WaitGroup
		workerCount := min(params.Workers, totalUnion)
		for range workerCount {
			wg.Go(func() {
				for item := range jobs {
					if workerCtx.Err() != nil {
						return
					}
					reqDays := codeToKlineDays[item.Code]
					if reqDays <= 0 {
						reqDays = DefaultAShareKlineLen
					}
					bars, src, fetchErr := provider.FetchAShareDaily(workerCtx, item.Code, reqDays, params.UseProxy)
					if workerCtx.Err() != nil {
						return
					}
					resultsCh <- fetchResult{item: item, bars: bars, source: src, err: fetchErr}
				}
			})
		}

		go func() {
			wg.Wait()
			close(resultsCh)
		}()

		doneCount := 0
		cancelled := false
		for res := range resultsCh {
			if ctx.Err() != nil {
				cancelWorkers()
				cancelled = true
				continue
			}
			doneCount++
			targetSpecs := codeToSpecs[res.item.Code]
			if res.err != nil || len(res.bars) == 0 {
				for _, spec := range targetSpecs {
					kStatsMap[spec.ID]["kline_fail"]++
				}
			} else {
				statKey := classifyKlineSource(res.source)
				for _, spec := range targetSpecs {
					kStatsMap[spec.ID][statKey]++
					perParams := params
					perParams.Strategy = spec.ID
					row, reason := spec.AShareEvaluate(res.item, res.bars, perParams)
					if row != nil {
						keptRowsMap[spec.ID] = append(keptRowsMap[spec.ID], row)
						kStatsMap[spec.ID]["kept"]++
						uniqueKeptCodes[res.item.Code] = struct{}{}
					} else {
						kStatsMap[spec.ID][reason]++
					}
				}
			}

			if doneCount%5 == 0 || doneCount == totalUnion {
				pct := RoundHalfEven(20.0+75.0*float64(doneCount)/float64(totalUnion), 1)
				strategyCounts := make(map[string]int, len(specs))
				for _, s := range specs {
					strategyCounts[s.ID] = kStatsMap[s.ID]["kept"]
				}
				keptDisplay := kStatsMap[specs[0].ID]["kept"]
				if len(specs) > 1 {
					keptDisplay = len(uniqueKeptCodes)
				}
				var line string
				if doneCount%150 == 0 || doneCount == totalUnion {
					if len(specs) > 1 {
						hitParts := make([]string, len(specs))
						for i, s := range specs {
							hitParts[i] = fmt.Sprintf("%s:%d", s.ShortName, strategyCounts[s.ID])
						}
						line = fmt.Sprintf("进度：%d/%d （耗时 %.1fs，去重命中 %d 只 | %s）",
							doneCount, totalUnion, time.Since(tK).Seconds(), len(uniqueKeptCodes), strings.Join(hitParts, " / "))
					} else {
						ks := kStatsMap[specs[0].ID]
						okTotal := ks["kline_tx"] + ks["kline_em"] + ks["kline_cache"]
						cacheNote := ""
						if ks["kline_cache"] > 0 {
							cacheNote = fmt.Sprintf("，缓存 %d", ks["kline_cache"])
						}
						line = fmt.Sprintf("进度：%d/%d （耗时 %.1fs，成功 %d%s，命中 %d）",
							doneCount, totalUnion, time.Since(tK).Seconds(), okTotal, cacheNote, ks["kept"])
					}
				}
				safeBatchEmit(emit, "历史日线精筛", pct, doneCount, totalUnion, keptDisplay, line, strategyCounts)
			}
		}

		wg.Wait()
		if cancelled || ctx.Err() != nil {
			return nil, ErrCancelled
		}
	}

	if ctx.Err() != nil {
		return nil, ErrCancelled
	}

	durationSec := RoundHalfEven(time.Since(t0).Seconds(), 2)
	runs := make([]RunOutput, 0, len(specs))
	finalCounts := make(map[string]int, len(specs))
	allFinalCodes := make(map[string]struct{})

	for _, spec := range specs {
		finalResults := sortAndTrimResults(keptRowsMap[spec.ID], spec.DefaultSortKey, params.Top)
		perParams := params
		perParams.Strategy = spec.ID
		funnelSteps := spec.AShareFunnel(preStatsMap[spec.ID], kStatsMap[spec.ID], perParams)
		if funnelSteps == nil {
			funnelSteps = []FunnelStep{}
		}
		patternCounts := computePatternCounts(finalResults)
		finalCounts[spec.ID] = len(finalResults)
		for _, r := range finalResults {
			if code, ok := r["code"].(string); ok && code != "" {
				allFinalCodes[code] = struct{}{}
			}
		}
		statsMap := map[string]any{
			"pre_stats":      preStatsMap[spec.ID],
			"k_stats":        kStatsMap[spec.ID],
			"funnel_steps":   funnelSteps,
			"pattern_counts": patternCounts,
		}
		runs = append(runs, RunOutput{
			Market:        MarketAShare,
			Strategy:      spec.ID,
			Params:        perParams.ToMap(),
			Stats:         CleanMap(statsMap),
			FunnelSteps:   funnelSteps,
			PatternCounts: patternCounts,
			DataSource:    snapshotSource,
			DurationSec:   durationSec,
			Results:       finalResults,
		})
	}

	if err := EnrichAShareRowThemes(ctx, provider, runs, industryByCode, params.Workers, params.UseProxy, emit); err != nil {
		return nil, err
	}
	durationSec = RoundHalfEven(time.Since(t0).Seconds(), 2)
	for i := range runs {
		runs[i].DurationSec = durationSec
	}

	var doneMsg string
	keptDone := finalCounts[specs[0].ID]
	if len(specs) > 1 {
		summaryParts := make([]string, len(specs))
		for i, s := range specs {
			summaryParts[i] = fmt.Sprintf("%s %d 只", s.ShortName, finalCounts[s.ID])
		}
		keptDone = len(allFinalCodes)
		doneMsg = fmt.Sprintf("A 股批量选股完成！去重共命中 %d 只（%s），总耗时 %.1fs。",
			len(allFinalCodes), strings.Join(summaryParts, " / "), durationSec)
	} else {
		doneMsg = fmt.Sprintf("A 股选股完成！最终命中 %d 只标的，总耗时 %.1fs。", keptDone, durationSec)
	}

	safeBatchEmit(emit, "完成", 100.0, totalUnion, totalUnion, keptDone, doneMsg, finalCounts)

	return &BatchOutput{
		Market:             MarketAShare,
		Strategies:         stratIDs,
		Params:             params.ToMap(),
		DataSource:         snapshotSource,
		DurationSec:        durationSec,
		DedupSavedRequests: savedRequests,
		Runs:               runs,
	}, nil
}

type usStrategyPrep struct {
	totalCount int
	scanSource string
	rawCount   int
	rawBySym   map[string]USCandidate
	preList    []map[string]any
	candidates []map[string]any
	yfTickers  []string
	stats      map[string]int
}

func usRangeRankScreener(rng string) int {
	switch strings.TrimSpace(rng) {
	case "6mo":
		return 135
	case "1y":
		return 260
	case "15mo":
		return 330
	case "18mo":
		return 395
	case "2y":
		return 520
	case "5y":
		return 1300
	default:
		return 395
	}
}

// RunUSBatch executes one or more US strategies in a single pass:
// TradingView snapshots are scanned concurrently per strategy (up to 4 in parallel),
// yfinance/Yahoo ticker lists ('.' -> '-') are unioned and deduplicated, and
// FetchUSDailyBatch is invoked grouped by required range (longest first so shorter
// groups can slice downward from cache).
func RunUSBatch(
	ctx context.Context,
	provider MarketProvider,
	strategies []string,
	params USParams,
	emit BatchProgressFunc,
) (*BatchOutput, error) {
	if provider == nil {
		return nil, fmt.Errorf("market provider must not be nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return nil, ErrCancelled
	}

	specs, err := ResolveStrategies(MarketUS, strategies)
	if err != nil {
		return nil, err
	}

	if params.AlignDays <= 0 {
		params.AlignDays = DefaultAlignDays
	}

	t0 := time.Now()
	shortNames := make([]string, len(specs))
	stratIDs := make([]string, len(specs))
	for i, s := range specs {
		shortNames[i] = s.ShortName
		stratIDs[i] = s.ID
	}

	safeBatchEmit(emit, "扫描 TradingView 美股", 10.0, 0, len(specs), 0,
		fmt.Sprintf("正在请求 TradingView 美股扫描接口（策略：%s）...", strings.Join(shortNames, " / ")),
		initStrategyCounts(specs))

	prepareSpec := func(specCtx context.Context, spec StrategySpec) (*usStrategyPrep, error) {
		rawRows, scanSource, fetchErr := provider.FetchUSSnapshots(specCtx, spec.ID, params.Top)
		if specCtx.Err() != nil {
			return nil, ErrCancelled
		}
		if fetchErr != nil {
			return nil, fmt.Errorf("fetch US snapshots (%s): %w", spec.ID, fetchErr)
		}
		if scanSource == "" {
			scanSource = "TradingView"
		}

		rawBySym := make(map[string]USCandidate, len(rawRows))
		for _, r := range rawRows {
			sym := strings.ToUpper(strings.TrimSpace(r.Symbol))
			if sym != "" {
				rawBySym[sym] = r
			}
		}

		prep := &usStrategyPrep{
			totalCount: len(rawRows),
			scanSource: scanSource,
			rawCount:   len(rawRows),
			rawBySym:   rawBySym,
		}

		switch {
		case spec.ID == "stage2":
			preList, stats := PreFilterUSStage2(rawRows)
			prep.preList = preList
			prep.stats = stats
			if params.UseYFinance && len(preList) > 0 {
				poolLimit := 250
				if params.Top > 0 {
					poolLimit = max(params.Top*5, 140)
				}
				if len(preList) < poolLimit {
					poolLimit = len(preList)
				}
				prep.candidates = preList[:poolLimit]
				prep.yfTickers = make([]string, len(prep.candidates))
				for i, c := range prep.candidates {
					sym, _ := c["symbol"].(string)
					prep.yfTickers[i] = strings.ReplaceAll(sym, ".", "-")
				}
			}

		case spec.ID == "livermore":
			finalRows, stats := FilterUSLivermore(rawRows)
			prep.preList = finalRows
			prep.stats = stats

		case IsChartStrategy(spec.ID):
			pool, stats := PreFilterUSChartPattern(spec.ID, rawRows, params.Top)
			prep.candidates = pool
			prep.stats = stats
			prep.yfTickers = make([]string, len(pool))
			for i, c := range pool {
				sym, _ := c["symbol"].(string)
				prep.yfTickers[i] = strings.ReplaceAll(sym, ".", "-")
			}

		default:
			return nil, fmt.Errorf("策略「%s」暂不支持 %s 市场。", spec.Name, MarketUS)
		}
		return prep, nil
	}

	prepMap := make(map[string]*usStrategyPrep, len(specs))
	if len(specs) > 1 {
		type tvResult struct {
			spec StrategySpec
			prep *usStrategyPrep
			err  error
		}
		tvCtx, cancelTV := context.WithCancel(ctx)
		defer cancelTV()

		sem := make(chan struct{}, min(4, len(specs)))
		resultsCh := make(chan tvResult, len(specs))
		var wg sync.WaitGroup
		for _, spec := range specs {
			wg.Go(func() {
				select {
				case sem <- struct{}{}:
				case <-tvCtx.Done():
					resultsCh <- tvResult{spec: spec, err: ErrCancelled}
					return
				}
				defer func() { <-sem }()
				prep, pErr := prepareSpec(tvCtx, spec)
				resultsCh <- tvResult{spec: spec, prep: prep, err: pErr}
			})
		}
		go func() {
			wg.Wait()
			close(resultsCh)
		}()

		var firstErr error
		doneTV := 0
		for res := range resultsCh {
			if res.err != nil {
				if firstErr == nil {
					firstErr = res.err
					cancelTV()
				}
				continue
			}
			prepMap[res.spec.ID] = res.prep
			doneTV++
			safeBatchEmit(emit, "扫描 TradingView 美股",
				RoundHalfEven(10.0+30.0*float64(doneTV)/float64(len(specs)), 1),
				doneTV, len(specs), 0,
				fmt.Sprintf("策略「%s」TradingView 命中 %d，拉取头部 %d 只。", res.spec.ShortName, res.prep.totalCount, res.prep.rawCount),
				nil)
		}
		wg.Wait()
		if ctx.Err() != nil {
			return nil, ErrCancelled
		}
		if firstErr != nil {
			return nil, firstErr
		}
	} else {
		spec := specs[0]
		prep, pErr := prepareSpec(ctx, spec)
		if pErr != nil {
			return nil, pErr
		}
		prepMap[spec.ID] = prep
		safeBatchEmit(emit, "扫描 TradingView 美股", 40.0, 1, 1, 0,
			fmt.Sprintf("策略「%s」TradingView 命中 %d，拉取头部 %d 只。", spec.ShortName, prep.totalCount, prep.rawCount),
			nil)
	}

	unionYFTickers := make([]string, 0)
	seenYF := make(map[string]bool)
	tickerRange := make(map[string]string)
	totalYFRequests := 0
	needsChartYF := false

	for _, spec := range specs {
		if IsChartStrategy(spec.ID) {
			needsChartYF = true
		}
		prep := prepMap[spec.ID]
		specRange := spec.USRange
		if specRange == "" {
			specRange = DefaultUSRange
		}
		totalYFRequests += len(prep.yfTickers)
		for _, tk := range prep.yfTickers {
			if tk == "" {
				continue
			}
			if !seenYF[tk] {
				seenYF[tk] = true
				unionYFTickers = append(unionYFTickers, tk)
			}
			prevRng, ok := tickerRange[tk]
			if !ok || usRangeRankScreener(specRange) > usRangeRankScreener(prevRng) {
				tickerRange[tk] = specRange
			}
		}
	}

	savedRequests := max(0, totalYFRequests-len(unionYFTickers))

	var (
		sharedOHLCV map[string][]Bar
		dailySource string
	)
	if (params.UseYFinance || needsChartYF) && len(unionYFTickers) > 0 {
		if ctx.Err() != nil {
			return nil, ErrCancelled
		}
		tickersByRange := make(map[string][]string)
		for _, tk := range unionYFTickers {
			rng := tickerRange[tk]
			if rng == "" {
				rng = DefaultUSRange
			}
			tickersByRange[rng] = append(tickersByRange[rng], tk)
		}
		ranges := make([]string, 0, len(tickersByRange))
		for rng := range tickersByRange {
			ranges = append(ranges, rng)
		}
		sort.Slice(ranges, func(i, j int) bool {
			return usRangeRankScreener(ranges[i]) > usRangeRankScreener(ranges[j])
		})
		rangeParts := make([]string, len(ranges))
		for i, rng := range ranges {
			rangeParts[i] = fmt.Sprintf("%s:%d只", rng, len(tickersByRange[rng]))
		}
		savedNote := ""
		if savedRequests > 0 {
			savedNote = fmt.Sprintf("（多策略去重节省 %d 次下载）", savedRequests)
		}
		safeBatchEmit(emit, "yfinance 历史 K 线校验", 55.0, 0, len(unionYFTickers), 0,
			fmt.Sprintf("正在按需拉取 %d 只美股复权日线（%s）%s...", len(unionYFTickers), strings.Join(rangeParts, " / "), savedNote),
			nil)

		sharedOHLCV = make(map[string][]Bar, len(unionYFTickers))
		for _, rng := range ranges {
			part, src, fetchErr := provider.FetchUSDailyBatch(ctx, tickersByRange[rng], rng, DefaultWorkers)
			if ctx.Err() != nil {
				return nil, ErrCancelled
			}
			if fetchErr != nil {
				return nil, fmt.Errorf("fetch US daily batch (%s): %w", rng, fetchErr)
			}
			for sym, bars := range part {
				sharedOHLCV[sym] = bars
			}
			if src != "" && dailySource == "" {
				dailySource = src
			}
		}
		if dailySource == "" {
			dailySource = "yfinance"
		}
	}

	runs := make([]RunOutput, 0, len(specs))
	finalCounts := make(map[string]int, len(specs))
	usedSources := make([]string, 0, 2)
	seenSources := make(map[string]bool)
	allFinalSyms := make(map[string]struct{})
	totalKeptSoFar := 0

	for idx, spec := range specs {
		if ctx.Err() != nil {
			return nil, ErrCancelled
		}
		prep := prepMap[spec.ID]
		filterStats := make(map[string]int, len(prep.stats))
		for k, v := range prep.stats {
			filterStats[k] = v
		}

		var (
			finalRows   []map[string]any
			funnelSteps []FunnelStep
			sortKeys    []string
			dataSource  = prep.scanSource
		)

		switch {
		case spec.ID == "livermore":
			finalRows = prep.preList
			funnelSteps = buildUSLivermoreFunnel(prep.totalCount, filterStats)
			sortKeys = []string{spec.DefaultSortKey}

		case spec.ID == "stage2":
			if params.UseYFinance && len(prep.candidates) > 0 {
				// Match Python registry.py / CLI: clean_chart_filter only gates pattern strategies.
				verified, dropSlope, dropChop, dropMissing, dropQuality := VerifyUSStage2(
					prep.candidates, sharedOHLCV, params.AlignDays, false,
				)
				filterStats["drop_sma_slope"] = dropSlope
				filterStats["drop_ma_chop"] = dropChop
				filterStats["drop_yf_missing"] = dropMissing
				filterStats["drop_chart_quality"] = dropQuality
				finalRows = verified
				dataSource = fmt.Sprintf("%s + %s", prep.scanSource, dailySource)
			} else {
				finalRows = prep.preList
			}
			filterStats["kept"] = len(finalRows)
			funnelSteps = buildUSStage2Funnel(prep.totalCount, filterStats, params.UseYFinance)
			sortKeys = []string{spec.DefaultSortKey}

		case IsChartStrategy(spec.ID):
			kept, updatedStats := VerifyUSChartPattern(
				spec.ID, prep.candidates, sharedOHLCV, params.CleanChartFilter, filterStats,
			)
			filterStats = updatedStats
			finalRows = kept
			if dailySource != "" {
				dataSource = fmt.Sprintf("%s + %s", prep.scanSource, dailySource)
			} else {
				dataSource = prep.scanSource + " + yfinance"
			}
			funnelSteps = buildUSChartFunnel(prep.totalCount, len(prep.candidates), filterStats, spec, params.CleanChartFilter)
			sortKeys = []string{"setup_score", "rs_score"}
		}

		if !seenSources[dataSource] {
			seenSources[dataSource] = true
			usedSources = append(usedSources, dataSource)
		}

		finalResults := sortAndTrimResultsMulti(finalRows, sortKeys, params.Top)
		if funnelSteps == nil {
			funnelSteps = []FunnelStep{}
		}
		patternCounts := computePatternCounts(finalResults)
		perParams := params
		perParams.Strategy = spec.ID
		finalCounts[spec.ID] = len(finalResults)
		totalKeptSoFar += len(finalResults)
		for _, r := range finalResults {
			if sym, ok := r["symbol"].(string); ok && sym != "" {
				allFinalSyms[sym] = struct{}{}
			}
		}

		statsMap := map[string]any{
			"total_count":    prep.totalCount,
			"filter_stats":   filterStats,
			"funnel_steps":   funnelSteps,
			"pattern_counts": patternCounts,
		}
		runs = append(runs, RunOutput{
			Market:        MarketUS,
			Strategy:      spec.ID,
			Params:        perParams.ToMap(),
			Stats:         CleanMap(statsMap),
			FunnelSteps:   funnelSteps,
			PatternCounts: patternCounts,
			DataSource:    dataSource,
			Results:       finalResults,
		})

		safeBatchEmit(emit, "技术面与趋势校验",
			RoundHalfEven(75.0+20.0*float64(idx+1)/float64(len(specs)), 1),
			idx+1, len(specs), totalKeptSoFar,
			fmt.Sprintf("策略「%s」完成，命中 %d 只。", spec.ShortName, len(finalResults)),
			finalCounts)
	}

	usMetaBySym := make(map[string]USCandidate)
	for _, prep := range prepMap {
		for sym, cand := range prep.rawBySym {
			if prev, exists := usMetaBySym[sym]; !exists || (prev.Industry == "" && cand.Industry != "") || (prev.Sector == "" && cand.Sector != "") {
				usMetaBySym[sym] = cand
			}
		}
	}
	EnrichUSRowTaxonomy(runs, usMetaBySym)

	durationSec := RoundHalfEven(time.Since(t0).Seconds(), 2)
	for i := range runs {
		runs[i].DurationSec = durationSec
	}

	combinedSource := "TradingView"
	if len(usedSources) > 0 {
		combinedSource = usedSources[0]
		for _, s := range usedSources {
			if strings.Contains(s, " + ") {
				combinedSource = s
				break
			}
		}
	}

	var doneMsg string
	keptDone := finalCounts[specs[0].ID]
	if len(specs) > 1 {
		summaryParts := make([]string, len(specs))
		for i, s := range specs {
			summaryParts[i] = fmt.Sprintf("%s %d 只", s.ShortName, finalCounts[s.ID])
		}
		keptDone = len(allFinalSyms)
		doneMsg = fmt.Sprintf("美股批量选股完成！去重共命中 %d 只（%s），总耗时 %.1fs。",
			len(allFinalSyms), strings.Join(summaryParts, " / "), durationSec)
	} else {
		doneMsg = fmt.Sprintf("美股选股完成！最终命中 %d 只标的，总耗时 %.1fs。", keptDone, durationSec)
	}

	safeBatchEmit(emit, "完成", 100.0, len(specs), len(specs), keptDone, doneMsg, finalCounts)

	return &BatchOutput{
		Market:             MarketUS,
		Strategies:         stratIDs,
		Params:             params.ToMap(),
		DataSource:         combinedSource,
		DurationSec:        durationSec,
		DedupSavedRequests: savedRequests,
		Runs:               runs,
	}, nil
}
