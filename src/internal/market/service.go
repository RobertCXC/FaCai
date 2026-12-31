package market

import "context"

// MarketService defines the market data contract consumed by internal/api and other callers,
// enabling clean interface mocking without coupling to *Client HTTP internals.
type MarketService interface {
	FetchAShareSnapshots(ctx context.Context, opts AShareSnapshotOptions) ([]AShareSnapshot, string, error)
	FetchAShareTopTurnover(ctx context.Context, topN int, useProxy bool) ([]AShareSnapshot, string, error)
	FetchAShareDaily(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, string, error)
	FetchAShareIndexDaily(ctx context.Context, indexCode string, limit int, useProxy bool) ([]Bar, string, error)
	ScanUSSnapshots(ctx context.Context, queries []USScanQuery) ([]USSnapshot, string, error)
	FetchUSDaily(ctx context.Context, symbol, rng string) ([]Bar, string, string, error)
	FetchUSDailyBatch(ctx context.Context, symbols []string, rng string, workers int) (map[string][]Bar, int, error)
	FetchLiveQuotesWithOptions(ctx context.Context, codes []string, opts LiveQuoteOptions) ([]LiveQuote, error)
	FetchCoreConcepts(ctx context.Context, code string, useProxy bool) ([]string, error)
	GetKline(ctx context.Context, market, symbol, interval string) (*KlineData, error)
	LookupStock(ctx context.Context, market, rawSymbol string) (*StockLookup, error)
	GetTradingDays(ctx context.Context, market string, windowDays int) ([]string, error)
}

var _ MarketService = (*Client)(nil)
