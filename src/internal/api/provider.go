package api

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/RobertCXC/FaCai/src/internal/market"
	"github.com/RobertCXC/FaCai/src/internal/screener"
)

// marketProvider adapts market.MarketService to screener.MarketProvider while keeping
// internal/screener completely decoupled from internal/market.
type marketProvider struct {
	client market.MarketService
}

func ensureMarketService(svc market.MarketService) market.MarketService {
	if svc == nil {
		return market.NewClient(market.ClientOptions{})
	}
	if c, ok := svc.(*market.Client); ok && c == nil {
		return market.NewClient(market.ClientOptions{})
	}
	return svc
}

// NewMarketProvider adapts market.MarketService (including *market.Client) to screener.MarketProvider
// so cmd/server and other entrypoints can reuse the same adapter without coupling screener to market.
func NewMarketProvider(client market.MarketService) screener.MarketProvider {
	return newMarketProvider(client)
}

func newMarketProvider(client market.MarketService) screener.MarketProvider {
	return &marketProvider{client: ensureMarketService(client)}
}

func (p *marketProvider) FetchAShareSnapshots(ctx context.Context, minAvgAmountYi float64, useProxy bool) ([]screener.AShareCandidate, string, error) {
	// Relax snapshot early-stop to 30% of target 20d avg amount (min 0.2 yi = 2000 wan),
	// matching screener.PrefilterAShare and ashare_screener.py so low-volume pullback/VCP/HTF
	// consolidation days are not dropped before 20d avg amount verification.
	earlyStopYi := math.Max(0.2, minAvgAmountYi*0.30)
	rows, src, err := p.client.FetchAShareSnapshots(ctx, market.AShareSnapshotOptions{
		EarlyStopMinAmountYi: earlyStopYi,
		UseProxy:             useProxy,
	})
	if err != nil {
		return nil, src, err
	}
	return snapshotsToCandidates(rows), src, nil
}

func snapshotsToCandidates(rows []market.AShareSnapshot) []screener.AShareCandidate {
	out := make([]screener.AShareCandidate, 0, len(rows))
	for _, r := range rows {
		out = append(out, screener.AShareCandidate{
			Code:          r.Code,
			TXSymbol:      r.TxSymbol,
			EMSecID:       r.EMSecID,
			Name:          r.Name,
			Board:         r.Board,
			Industry:      r.Industry,
			Close:         r.Close,
			ChangePct:     r.ChangePct,
			AmplitudePct:  r.AmplitudePct,
			High:          r.High,
			Low:           r.Low,
			VolumeHand:    r.Volume,
			AmountYuan:    r.Amount,
			TurnoverPct:   r.TurnoverRate,
			VolRatio:      r.VolRatio,
			MCapYuan:      scaleFloatPtr(r.MarketCapYi, 1e8),
			FloatMCapYuan: scaleFloatPtr(r.FloatCapYi, 1e8),
			Perf60D:       r.Perf60D,
			Perf52W:       r.Perf52W,
			ListDate:      r.ListDate,
			State:         r.State,
		})
	}
	return out
}

func (p *marketProvider) FetchAShareDaily(ctx context.Context, code string, limit int, useProxy bool) ([]screener.Bar, string, error) {
	bars, src, err := p.client.FetchAShareDaily(ctx, code, limit, useProxy)
	if err != nil {
		return nil, src, err
	}
	return toScreenerBars(bars), src, nil
}

func (p *marketProvider) FetchCoreConcepts(ctx context.Context, code string, useProxy bool) ([]string, error) {
	return p.client.FetchCoreConcepts(ctx, code, useProxy)
}

func (p *marketProvider) FetchUSSnapshots(ctx context.Context, strategy string, top int) ([]screener.USCandidate, string, error) {
	stratQueries, err := screener.BuildUSScanQueries(strategy, top)
	if err != nil {
		return nil, "", err
	}
	mktQueries := make([]market.USScanQuery, len(stratQueries))
	for i, sq := range stratQueries {
		filters := make([]market.USScanFilter, len(sq.Filters))
		for j, f := range sq.Filters {
			filters[j] = market.USScanFilter{
				Left:      f.Left,
				Operation: f.Operation,
				Right:     f.Right,
			}
		}
		mktQueries[i] = market.USScanQuery{
			Filters:   filters,
			SortBy:    sq.SortBy,
			SortOrder: sq.SortOrder,
			Limit:     sq.Limit,
		}
	}

	rows, src, err := p.client.ScanUSSnapshots(ctx, mktQueries)
	if err != nil {
		return nil, src, err
	}
	out := make([]screener.USCandidate, 0, len(rows))
	for _, r := range rows {
		// screener.USCandidate.Symbol expects TradingView ticker style (e.g. "BRK.B"), not "BRK.B.US".
		ticker := strings.TrimSpace(r.Ticker)
		if ticker == "" {
			ticker = strings.TrimSuffix(strings.ToUpper(strings.TrimSpace(r.Symbol)), ".US")
		}
		if screener.IsBlacklistedUSSymbol(ticker) {
			continue
		}
		out = append(out, screener.USCandidate{
			Symbol:            ticker,
			TVSymbol:          r.TVSymbol,
			Name:              r.Name,
			Exchange:          r.Exchange,
			Sector:            market.TranslateUSSector(r.Sector),
			Industry:          market.TranslateUSIndustry(r.Industry),
			Close:             r.Close,
			ChangePct:         r.ChangePct,
			Volume:            r.Volume,
			AvgVolume30D:      r.AvgVolume30D,
			RelativeVolume10D: r.RelativeVolume10D,
			MarketCap:         r.MarketCap,
			SMA10:             r.SMA10,
			SMA50:             r.SMA50,
			SMA150:            r.SMA150,
			SMA200:            r.SMA200,
			High52W:           r.High52W,
			Low52W:            r.Low52W,
			Perf1M:            r.Perf1M,
			Perf3M:            r.Perf3M,
			Perf6M:            r.Perf6M,
			Perf1Y:            r.PerfY,
		})
	}
	return out, src, nil
}

func (p *marketProvider) FetchUSDailyBatch(ctx context.Context, symbols []string, rng string, workers int) (map[string][]screener.Bar, string, error) {
	raw, failedCount, err := p.client.FetchUSDailyBatch(ctx, symbols, rng, workers)
	if err != nil {
		return nil, "yahoo_v8", err
	}
	out := make(map[string][]screener.Bar, len(raw))
	for sym, bars := range raw {
		out[sym] = toScreenerBars(bars)
	}
	src := "yahoo_v8"
	if failedCount > 0 {
		src = fmt.Sprintf("yahoo_v8(failed=%d)", failedCount)
	}
	return out, src, nil
}

func toScreenerBars(in []market.Bar) []screener.Bar {
	out := make([]screener.Bar, len(in))
	for i, b := range in {
		out[i] = screener.Bar{
			Date:   b.Date,
			Open:   b.Open,
			High:   b.High,
			Low:    b.Low,
			Close:  b.Close,
			Volume: b.Volume,
			Amount: b.Amount,
		}
	}
	return out
}

func scaleFloatPtr(v *float64, factor float64) *float64 {
	if v == nil {
		return nil
	}
	out := *v * factor
	return &out
}

type wednesdayProvider struct {
	client market.MarketService
}

func newWednesdayProvider(client market.MarketService) screener.WednesdayProvider {
	return &wednesdayProvider{client: ensureMarketService(client)}
}

func (p *wednesdayProvider) FetchIndexDaily(ctx context.Context, code string, limit int, useProxy bool) ([]screener.Bar, error) {
	bars, _, err := p.client.FetchAShareIndexDaily(ctx, code, limit, useProxy)
	if err != nil {
		return nil, err
	}
	return toScreenerBars(bars), nil
}

func (p *wednesdayProvider) FetchFullSnapshots(ctx context.Context, useProxy bool) ([]screener.AShareCandidate, string, error) {
	// EarlyStopMinAmountYi == 0 disables turnover early-stop for full-market Wednesday scans.
	rows, src, err := p.client.FetchAShareSnapshots(ctx, market.AShareSnapshotOptions{
		EarlyStopMinAmountYi: 0,
		UseProxy:             useProxy,
	})
	if err != nil {
		return nil, src, err
	}
	return snapshotsToCandidates(rows), src, nil
}

func (p *wednesdayProvider) FetchDaily(ctx context.Context, code string, limit int, useProxy bool) ([]screener.Bar, string, error) {
	bars, src, err := p.client.FetchAShareDaily(ctx, code, limit, useProxy)
	if err != nil {
		return nil, src, err
	}
	return toScreenerBars(bars), src, nil
}

func (p *wednesdayProvider) FetchCoreConcepts(ctx context.Context, code string, useProxy bool) ([]string, error) {
	return p.client.FetchCoreConcepts(ctx, code, useProxy)
}

type tuesdayProvider struct {
	*wednesdayProvider
}

func newTuesdayProvider(client market.MarketService) screener.TuesdayProvider {
	return &tuesdayProvider{
		wednesdayProvider: &wednesdayProvider{client: ensureMarketService(client)},
	}
}

func (p *tuesdayProvider) FetchTopTurnoverSnapshots(ctx context.Context, topN int, useProxy bool) ([]screener.AShareCandidate, string, error) {
	rows, src, err := p.client.FetchAShareTopTurnover(ctx, topN, useProxy)
	if err != nil {
		return nil, src, err
	}
	return snapshotsToCandidates(rows), src, nil
}
