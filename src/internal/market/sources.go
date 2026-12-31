package market

import "context"

type ashareSnapshotQuery struct {
	Strategy         string
	MinDayAmountYuan float64
	EnableEarlyStop  bool
	ForceTurnover    bool
	MaxRawCount      int
	IncludeBSE       bool
	UseProxy         bool
}

// AShareSnapshotSource abstracts an A-share snapshot / top-turnover upstream source.
type AShareSnapshotSource interface {
	Name() string
	fetchSnapshots(ctx context.Context, q ashareSnapshotQuery) ([]AShareSnapshot, error)
}

// DailyBarSource abstracts an A-share daily OHLCV bar upstream source.
type DailyBarSource interface {
	Name() string
	fetchDaily(ctx context.Context, txSymbol, emSecID string, limit int, useProxy bool) ([]Bar, error)
}

// LiveQuoteSource abstracts an A-share real-time quote upstream source.
type LiveQuoteSource interface {
	Name() string
	fetchLiveQuotes(ctx context.Context, items []liveCodeItem, opts LiveQuoteOptions) (map[string]LiveQuote, error)
}
