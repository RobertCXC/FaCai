package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// GetAShareDailyCache reads persisted QFQ daily bars JSON for an A-share txSymbol (e.g. "sh600519").
// Returns (nil, 0, "", zeroTime, false, nil) when absent or unparseable.
func (d *DB) GetAShareDailyCache(ctx context.Context, txSymbol string) (barsJSON []byte, days int, source string, fetchedAt time.Time, ok bool, err error) {
	txSymbol = strings.TrimSpace(txSymbol)
	if txSymbol == "" {
		return nil, 0, "", time.Time{}, false, nil
	}
	var rawJSON, fetchedAtStr string
	err = d.Read.QueryRowContext(
		ctx,
		`SELECT bars_json, days, source, fetched_at FROM ashare_daily_cache WHERE tx_symbol = ?`,
		txSymbol,
	).Scan(&rawJSON, &days, &source, &fetchedAtStr)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, 0, "", time.Time{}, false, nil
		}
		return nil, 0, "", time.Time{}, false, fmt.Errorf("query ashare_daily_cache %s: %w", txSymbol, err)
	}
	fetchedAt, err = time.Parse(time.RFC3339, fetchedAtStr)
	if err != nil || len(rawJSON) == 0 || days <= 0 {
		return nil, 0, "", time.Time{}, false, nil
	}
	return []byte(rawJSON), days, source, fetchedAt, true, nil
}

// SaveAShareDailyCache upserts persisted QFQ daily bars JSON for an A-share txSymbol.
func (d *DB) SaveAShareDailyCache(ctx context.Context, txSymbol string, days int, source string, barsJSON []byte, fetchedAt time.Time) error {
	txSymbol = strings.TrimSpace(txSymbol)
	if txSymbol == "" || days <= 0 || len(barsJSON) == 0 {
		return nil
	}
	if fetchedAt.IsZero() {
		fetchedAt = time.Now().UTC()
	}
	_, err := d.Write.ExecContext(
		ctx,
		`INSERT INTO ashare_daily_cache (tx_symbol, days, source, bars_json, fetched_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(tx_symbol) DO UPDATE SET
			days = excluded.days,
			source = excluded.source,
			bars_json = excluded.bars_json,
			fetched_at = excluded.fetched_at`,
		txSymbol,
		days,
		strings.TrimSpace(source),
		string(barsJSON),
		fetchedAt.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("save ashare_daily_cache %s: %w", txSymbol, err)
	}
	return nil
}

// LookupStockName checks the local stocks dictionary table by normalized market ("ashare"|"us")
// and canonical symbol (e.g. "600519.SH" or "NVDA.US").
func (d *DB) LookupStockName(ctx context.Context, market, stdSymbol string) (string, bool, error) {
	mkt := strings.TrimSpace(market)
	sym := strings.TrimSpace(stdSymbol)
	if (mkt != "ashare" && mkt != "us") || sym == "" {
		return "", false, nil
	}
	var name string
	err := d.Read.QueryRowContext(
		ctx,
		`SELECT name FROM stocks WHERE symbol = ? AND market = ?`,
		sym, mkt,
	).Scan(&name)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("query stocks %s/%s: %w", mkt, sym, err)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false, nil
	}
	return name, true, nil
}
