package screener

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync/atomic"
	"testing"
	"time"
)

type mockMarketProvider struct {
	ashareSnaps  []AShareCandidate
	ashareSrc    string
	ashareErr    error
	ashareDaily  map[string][]Bar
	ashareDailyS string
	ashareDelay  time.Duration

	usSnaps  []USCandidate
	usSrc    string
	usErr    error
	usDaily  map[string][]Bar
	usDailyS string
	usDelay  time.Duration

	dailyCalls atomic.Int32
}

func (m *mockMarketProvider) FetchAShareSnapshots(ctx context.Context, minAvgAmountYi float64, useProxy bool) ([]AShareCandidate, string, error) {
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	if m.ashareErr != nil {
		return nil, "", m.ashareErr
	}
	return m.ashareSnaps, m.ashareSrc, nil
}

func (m *mockMarketProvider) FetchAShareDaily(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, string, error) {
	m.dailyCalls.Add(1)
	if m.ashareDelay > 0 {
		select {
		case <-time.After(m.ashareDelay):
		case <-ctx.Done():
			return nil, "", ctx.Err()
		}
	}
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	bars, ok := m.ashareDaily[code]
	if !ok {
		return nil, "", fmt.Errorf("missing %s", code)
	}
	src := m.ashareDailyS
	if src == "" {
		src = "tx"
	}
	return bars, src, nil
}

func (m *mockMarketProvider) FetchUSSnapshots(ctx context.Context, strategy string, top int) ([]USCandidate, string, error) {
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	if m.usErr != nil {
		return nil, "", m.usErr
	}
	return m.usSnaps, m.usSrc, nil
}

func (m *mockMarketProvider) FetchUSDailyBatch(ctx context.Context, symbols []string, rng string, workers int) (map[string][]Bar, string, error) {
	if m.usDelay > 0 {
		select {
		case <-time.After(m.usDelay):
		case <-ctx.Done():
			return nil, "", ctx.Err()
		}
	}
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	return m.usDaily, m.usDailyS, nil
}

func makeSyntheticStage2Bars(n int, accel float64, lastVolMult float64, lastChgPct float64) []Bar {
	bars := make([]Bar, n)
	day := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	idx := 0
	for idx < n {
		if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
			day = day.AddDate(0, 0, 1)
			continue
		}
		c := 10.0 + float64(idx)*0.05 + float64(idx*idx)*accel
		v := 180000.0 + float64(idx%5)*4000.0
		bars[idx] = Bar{
			Date:   day.Format("2006-01-02"),
			Open:   c * 0.996,
			High:   c * 1.007,
			Low:    c * 0.993,
			Close:  c,
			Volume: v,
			Amount: c * v * 100.0,
		}
		idx++
		day = day.AddDate(0, 0, 1)
	}
	if lastChgPct != 0 && n >= 2 {
		c := bars[n-2].Close * (1.0 + lastChgPct/100.0)
		bars[n-1].Close = c
		bars[n-1].Open = c * 0.996
		bars[n-1].High = c * 1.007
		bars[n-1].Low = c * 0.993
	}
	bars[n-1].Volume *= lastVolMult
	bars[n-1].Amount = bars[n-1].Close * bars[n-1].Volume * 100.0
	return bars
}

func TestMathHelpers(t *testing.T) {
	// Banker's rounding (half-to-even)
	if got := RoundHalfEven(2.5, 0); got != 2 {
		t.Errorf("RoundHalfEven(2.5, 0)=%v, want 2", got)
	}
	if got := RoundHalfEven(3.5, 0); got != 4 {
		t.Errorf("RoundHalfEven(3.5, 0)=%v, want 4", got)
	}
	if got := RoundHalfEven(-2.5, 0); got != -2 {
		t.Errorf("RoundHalfEven(-2.5, 0)=%v, want -2", got)
	}
	if got := RoundHalfEven(math.NaN(), 2); !math.IsNaN(got) {
		t.Errorf("expected NaN")
	}

	// CleanFloat & CleanMap JSON safety
	if CleanFloat(math.Inf(1)) != nil || CleanFloat(math.NaN()) != nil {
		t.Errorf("CleanFloat should turn non-finite into nil")
	}
	cleaned := CleanMap(map[string]any{
		"nan": math.NaN(),
		"inf": math.Inf(-1),
		"ok":  1.5,
		"sub": map[string]any{"x": math.NaN()},
		"nil": ([]any)(nil),
	})
	if cleaned["nan"] != nil || cleaned["inf"] != nil {
		t.Errorf("CleanMap did not sanitize non-finite floats: %#v", cleaned)
	}
	if _, err := json.Marshal(cleaned); err != nil {
		t.Fatalf("CleanMap result must marshal to JSON: %v", err)
	}

	// SMA NaN propagation
	sma := SMA([]float64{1, 2, math.NaN(), 4, 5}, 2)
	if !math.IsNaN(sma[0]) || sma[1] != 1.5 || !math.IsNaN(sma[2]) || !math.IsNaN(sma[3]) || sma[4] != 4.5 {
		t.Errorf("unexpected SMA: %v", sma)
	}

	// EMA, SlopePct, Max/Min/Mean/Median/Std
	ema := EMA([]float64{10, 12, 14}, 3)
	assertFloatNear(t, "EMA[0]", ema[0], 10, 1e-6)
	assertFloatNear(t, "EMA[1]", ema[1], 11, 1e-6)
	assertFloatNear(t, "EMA[2]", ema[2], 12.5, 1e-6)
	assertFloatNear(t, "SlopePct", SlopePct(110, 100), 10, 1e-6)
	if !math.IsNaN(SlopePct(10, 0)) {
		t.Errorf("SlopePct with prev=0 should be NaN")
	}
	assertFloatNear(t, "MaxSlice", MaxSlice([]float64{math.NaN(), 3, 7, 2}), 7, 1e-6)
	assertFloatNear(t, "MinSlice", MinSlice([]float64{math.NaN(), 3, 7, 2}), 2, 1e-6)
	assertFloatNear(t, "MeanSlice", MeanSlice([]float64{math.NaN(), 2, 4, 6}), 4, 1e-6)
	assertFloatNear(t, "MedianSlice(odd)", MedianSlice([]float64{5, 1, 3}), 3, 1e-6)
	assertFloatNear(t, "MedianSlice(even)", MedianSlice([]float64{1, 2, 3, 4}), 2.5, 1e-6)
	assertFloatNear(t, "StdSlice", StdSlice([]float64{2, 4, 4, 4, 5, 5, 7, 9}), 2.1380899, 1e-5)
}

func TestLimitUpAndRegistry(t *testing.T) {
	if !IsLimitUp("600519", "贵州茅台", 9.85) || IsLimitUp("600519", "贵州茅台", 9.5) {
		t.Errorf("mainboard 10%% limit-up mismatch")
	}
	if !IsLimitUp("300750", "宁德时代", 19.9) || IsLimitUp("300750", "宁德时代", 10.0) {
		t.Errorf("GEM 20%% limit-up mismatch")
	}
	if !IsLimitUp("688001", "科创龙头", 19.85) {
		t.Errorf("STAR 20%% limit-up mismatch")
	}
	if !IsLimitUp("000001", "ST示例", 4.95) || IsLimitUp("000001", "ST示例", 4.0) {
		t.Errorf("ST 5%% limit-up mismatch")
	}

	allSpecs := AllStrategySpecs()
	if len(allSpecs) != 7 {
		t.Fatalf("AllStrategySpecs len=%d, want 7", len(allSpecs))
	}
	wantIDs := []string{"stage2", "livermore", "vcp", "pocket_pivot", "n_pullback", "ep_htf", "weekly_breakout"}
	for _, market := range []string{MarketAShare, MarketUS} {
		runnable := ListStrategies(market)
		if len(runnable) != len(wantIDs) {
			t.Fatalf("ListStrategies(%s) len=%d, want %d: %+v", market, len(runnable), len(wantIDs), runnable)
		}
		for i, wid := range wantIDs {
			if runnable[i].ID != wid {
				t.Fatalf("ListStrategies(%s)[%d].ID=%q, want %q", market, i, runnable[i].ID, wid)
			}
		}
	}
	if _, err := ResolveStrategies(MarketUS, []string{"stage2", "stage2", "livermore", "vcp"}); err != nil {
		t.Fatalf("ResolveStrategies failed: %v", err)
	}
	if _, err := ResolveStrategies(MarketAShare, []string{"unknown_strategy"}); err == nil {
		t.Fatalf("expected unregistered strategy error")
	}
}

func TestRunAShareSingleSuccessSortTopAndFunnel(t *testing.T) {
	barsStrong := makeSyntheticStage2Bars(260, 0.00022, 1.0, 0)
	barsStronger := makeSyntheticStage2Bars(260, 0.00038, 2.2, 10.02)
	barsWeakVol := makeSyntheticStage2Bars(260, 0.00015, 1.0, 0)

	mkCand := func(code, name string, bars []Bar, chg, p60, p52 float64) AShareCandidate {
		last := bars[len(bars)-1]
		return AShareCandidate{
			Code: code, Name: name, Board: ClassifyBoard(code),
			Close: ptrFloat(last.Close), ChangePct: ptrFloat(chg),
			AmplitudePct: ptrFloat(3.0), High: ptrFloat(last.High), Low: ptrFloat(last.Low),
			VolumeHand: ptrFloat(last.Volume), AmountYuan: ptrFloat(last.Amount),
			TurnoverPct: ptrFloat(2.5), VolRatio: ptrFloat(1.6),
			MCapYuan: ptrFloat(200e8), Perf60D: ptrFloat(p60), Perf52W: ptrFloat(p52),
			ListDate: ptrInt(20160101),
		}
	}

	provider := &mockMarketProvider{
		ashareSrc: "Mock腾讯",
		ashareSnaps: []AShareCandidate{
			mkCand("600001", "强势A", barsStrong, 1.5, 25, 60),
			mkCand("000002", "涨停龙头B", barsStronger, 10.02, 45, 95),
			mkCand("600003", "普通C", barsWeakVol, 1.2, 18, 40),
			mkCand("000004", "ST剔除", barsStrong, 2.0, 20, 40),
		},
		ashareDaily: map[string][]Bar{
			"600001": barsStrong,
			"000002": barsStronger,
			"600003": barsWeakVol,
		},
		ashareDailyS: "tx",
	}

	params := DefaultAShareParams()
	params.Workers = 32 // should clamp to 16
	params.Top = 2
	var progressCount atomic.Int32
	out, err := RunAShareSingle(context.Background(), provider, params, func(stage string, progress float64, done, total, kept int, logLine string) {
		progressCount.Add(1)
	})
	if err != nil {
		t.Fatalf("RunAShareSingle failed: %v", err)
	}
	if out.Market != MarketAShare || out.Strategy != "stage2" || out.DataSource != "Mock腾讯" {
		t.Fatalf("unexpected header: %+v", out)
	}
	if out.Params["workers"] != MaxWorkers {
		t.Errorf("expected workers clamped to %d, got %v", MaxWorkers, out.Params["workers"])
	}
	if len(out.Results) != 2 {
		t.Fatalf("expected top=2 results, got %d", len(out.Results))
	}
	// Stronger RS score (000002) should rank first
	if out.Results[0]["code"] != "000002" {
		t.Errorf("expected 000002 first by rs_score, got %v", out.Results[0]["code"])
	}
	if out.Results[0]["pattern_tag"] != "涨停突破" {
		t.Errorf("expected 涨停突破, got %v", out.Results[0]["pattern_tag"])
	}
	if len(out.FunnelSteps) != 7 {
		t.Errorf("expected 7 funnel steps, got %d", len(out.FunnelSteps))
	}
	if out.FunnelSteps[0].Count != 4 {
		t.Errorf("funnel raw count=%d, want 4", out.FunnelSteps[0].Count)
	}
	if len(out.PatternCounts) == 0 {
		t.Errorf("expected non-empty pattern counts")
	}
	if progressCount.Load() == 0 {
		t.Errorf("expected progress callbacks")
	}

	// Verify empty slice serialization (never null)
	emptyProvider := &mockMarketProvider{ashareSrc: "Mock", ashareSnaps: []AShareCandidate{}}
	emptyOut, err := RunAShareSingle(context.Background(), emptyProvider, DefaultAShareParams(), nil)
	if err != nil {
		t.Fatalf("empty RunAShareSingle failed: %v", err)
	}
	if emptyOut.Results == nil || emptyOut.PatternCounts == nil || emptyOut.FunnelSteps == nil {
		t.Errorf("expected non-nil empty slices in RunOutput")
	}
	rawJSON, err := json.Marshal(emptyOut)
	if err != nil {
		t.Fatalf("marshal emptyOut: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(rawJSON, &decoded); err != nil {
		t.Fatalf("unmarshal emptyOut: %v", err)
	}
	if decoded["results"] == nil || decoded["pattern_counts"] == nil || decoded["funnel_steps"] == nil {
		t.Errorf("expected JSON arrays, not null: %s", string(rawJSON))
	}
}

func TestRunUSSingleStage2AndLivermore(t *testing.T) {
	barsStrong := makeSyntheticStage2Bars(260, 0.00025, 1.0, 0)
	provider := &mockMarketProvider{
		usSrc:    "TradingView",
		usDailyS: "YahooV8",
		usSnaps: []USCandidate{
			{
				Symbol: "AAA", Name: "Alpha", Exchange: "NASDAQ",
				Close: ptrFloat(100), ChangePct: ptrFloat(2.0),
				RelativeVolume10D: ptrFloat(1.8), AvgVolume30D: ptrFloat(500000), MarketCap: ptrFloat(10e9),
				SMA10: ptrFloat(96), SMA50: ptrFloat(85), SMA150: ptrFloat(75), SMA200: ptrFloat(65),
				High52W: ptrFloat(102), Low52W: ptrFloat(55),
				Perf3M: ptrFloat(20), Perf6M: ptrFloat(40), Perf1Y: ptrFloat(60),
			},
			{
				Symbol: "BRK.B", Name: "Bravo", Exchange: "NYSE",
				Close: ptrFloat(200), ChangePct: ptrFloat(1.0),
				RelativeVolume10D: ptrFloat(1.2), AvgVolume30D: ptrFloat(800000), MarketCap: ptrFloat(50e9),
				SMA10: ptrFloat(195), SMA50: ptrFloat(175), SMA150: ptrFloat(155), SMA200: ptrFloat(135),
				High52W: ptrFloat(205), Low52W: ptrFloat(110),
				Perf3M: ptrFloat(35), Perf6M: ptrFloat(55), Perf1Y: ptrFloat(85),
			},
			{
				Symbol: "AAPL", Name: "Blacklisted", Exchange: "NASDAQ",
				Close: ptrFloat(220), ChangePct: ptrFloat(1.5),
				RelativeVolume10D: ptrFloat(3.0), AvgVolume30D: ptrFloat(20000000), MarketCap: ptrFloat(3000e9),
				SMA10: ptrFloat(210), SMA50: ptrFloat(195), SMA150: ptrFloat(180), SMA200: ptrFloat(170),
				High52W: ptrFloat(225), Low52W: ptrFloat(150),
				Perf3M: ptrFloat(25), Perf6M: ptrFloat(50), Perf1Y: ptrFloat(80),
			},
		},
		usDaily: map[string][]Bar{
			"AAA":   barsStrong,
			"BRK-B": barsStrong,
		},
	}

	params := DefaultUSParams()
	params.Top = 1
	out, err := RunUSSingle(context.Background(), provider, params, nil)
	if err != nil {
		t.Fatalf("RunUSSingle stage2 failed: %v", err)
	}
	if out.DataSource != "TradingView + YahooV8" {
		t.Errorf("DataSource=%q, want TradingView + YahooV8", out.DataSource)
	}
	if len(out.Results) != 1 || out.Results[0]["symbol"] != "BRK.B" {
		t.Fatalf("expected top=1 BRK.B by rs_score, got %+v", out.Results)
	}
	if len(out.FunnelSteps) != 4 {
		t.Errorf("expected 4 US stage2 funnel steps, got %d", len(out.FunnelSteps))
	}

	lvParams := DefaultUSParams()
	lvParams.Strategy = "livermore"
	lvParams.Top = 0
	lvOut, err := RunUSSingle(context.Background(), provider, lvParams, nil)
	if err != nil {
		t.Fatalf("RunUSSingle livermore failed: %v", err)
	}
	if len(lvOut.Results) != 2 || lvOut.Results[0]["symbol"] != "AAA" {
		t.Fatalf("expected 2 livermore results sorted by rel_vol (AAA first), got %+v", lvOut.Results)
	}
	if len(lvOut.FunnelSteps) != 3 {
		t.Errorf("expected 3 US livermore funnel steps, got %d", len(lvOut.FunnelSteps))
	}
}

func TestCancellationReturnsErrCancelled(t *testing.T) {
	// Pre-cancelled context
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := &mockMarketProvider{}
	if _, err := RunAShareSingle(ctx, provider, DefaultAShareParams(), nil); !errors.Is(err, ErrCancelled) {
		t.Fatalf("expected ErrCancelled for pre-cancelled A-share run, got %v", err)
	}
	if _, err := RunUSSingle(ctx, provider, DefaultUSParams(), nil); !errors.Is(err, ErrCancelled) {
		t.Fatalf("expected ErrCancelled for pre-cancelled US run, got %v", err)
	}

	// Mid-flight cancellation during A-share worker fetch
	bars := makeSyntheticStage2Bars(260, 0.00022, 1.0, 0)
	snaps := make([]AShareCandidate, 0, 12)
	for i := 0; i < 12; i++ {
		last := bars[len(bars)-1]
		code := fmt.Sprintf("600%03d", i+1)
		snaps = append(snaps, AShareCandidate{
			Code: code, Name: "取消测试", Board: "沪主板",
			Close: ptrFloat(last.Close), ChangePct: ptrFloat(1.0),
			AmplitudePct: ptrFloat(2.0), High: ptrFloat(last.High), Low: ptrFloat(last.Low),
			VolumeHand: ptrFloat(last.Volume), AmountYuan: ptrFloat(last.Amount),
			MCapYuan: ptrFloat(200e8), Perf60D: ptrFloat(20), Perf52W: ptrFloat(40),
			ListDate: ptrInt(20160101),
		})
	}
	slowProvider := &mockMarketProvider{
		ashareSrc:   "Mock",
		ashareSnaps: snaps,
		ashareDaily: map[string][]Bar{"600001": bars},
		ashareDelay: 80 * time.Millisecond,
	}
	midCtx, midCancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer midCancel()
	params := DefaultAShareParams()
	params.Workers = 2
	if _, err := RunAShareSingle(midCtx, slowProvider, params, nil); !errors.Is(err, ErrCancelled) {
		t.Fatalf("expected ErrCancelled for mid-flight A-share cancel, got %v", err)
	}

	// Mid-flight cancellation during US daily batch
	usSlow := &mockMarketProvider{
		usSrc: "TradingView",
		usSnaps: []USCandidate{
			{
				Symbol: "ZZZ", Name: "Slow", Exchange: "NASDAQ",
				Close: ptrFloat(100), ChangePct: ptrFloat(1.5),
				SMA10: ptrFloat(95), SMA50: ptrFloat(85), SMA150: ptrFloat(75), SMA200: ptrFloat(65),
				High52W: ptrFloat(105), Low52W: ptrFloat(50),
				Perf3M: ptrFloat(20), Perf6M: ptrFloat(40), Perf1Y: ptrFloat(60),
			},
		},
		usDelay: 80 * time.Millisecond,
	}
	usCtx, usCancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer usCancel()
	if _, err := RunUSSingle(usCtx, usSlow, DefaultUSParams(), nil); !errors.Is(err, ErrCancelled) {
		t.Fatalf("expected ErrCancelled for mid-flight US cancel, got %v", err)
	}
}
