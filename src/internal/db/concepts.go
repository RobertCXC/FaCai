package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// GetStockConcepts reads persisted Eastmoney F10 concepts for a 6-digit A-share code.
// Returns (nil, zeroTime, false, nil) when no cached record exists or when stored data is invalid.
func (d *DB) GetStockConcepts(ctx context.Context, code6 string) ([]string, time.Time, bool, error) {
	code6 = strings.TrimSpace(code6)
	if code6 == "" {
		return nil, time.Time{}, false, nil
	}
	var rawJSON, fetchedAtStr string
	err := d.Read.QueryRowContext(
		ctx,
		`SELECT concepts_json, fetched_at FROM stock_concepts_cache WHERE code6 = ?`,
		code6,
	).Scan(&rawJSON, &fetchedAtStr)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, time.Time{}, false, nil
		}
		return nil, time.Time{}, false, fmt.Errorf("query stock_concepts_cache %s: %w", code6, err)
	}

	fetchedAt, err := time.Parse(time.RFC3339, fetchedAtStr)
	if err != nil {
		return nil, time.Time{}, false, nil
	}
	var concepts []string
	if err := json.Unmarshal([]byte(rawJSON), &concepts); err != nil {
		return nil, time.Time{}, false, nil
	}
	if concepts == nil {
		concepts = []string{}
	}
	return concepts, fetchedAt, true, nil
}

// SaveStockConcepts upserts Eastmoney F10 concepts for a 6-digit A-share code.
func (d *DB) SaveStockConcepts(ctx context.Context, code6 string, concepts []string, fetchedAt time.Time) error {
	code6 = strings.TrimSpace(code6)
	if code6 == "" {
		return nil
	}
	if concepts == nil {
		concepts = []string{}
	}
	rawJSON, err := json.Marshal(concepts)
	if err != nil {
		return fmt.Errorf("marshal stock concepts %s: %w", code6, err)
	}
	if fetchedAt.IsZero() {
		fetchedAt = time.Now().UTC()
	}
	_, err = d.Write.ExecContext(
		ctx,
		`INSERT INTO stock_concepts_cache (code6, concepts_json, fetched_at)
		 VALUES (?, ?, ?)
		 ON CONFLICT(code6) DO UPDATE SET
			concepts_json = excluded.concepts_json,
			fetched_at = excluded.fetched_at`,
		code6,
		string(rawJSON),
		fetchedAt.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("save stock_concepts_cache %s: %w", code6, err)
	}
	return nil
}
