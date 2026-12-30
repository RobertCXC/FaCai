package db

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

func rowSymbolForThemeLookup(row map[string]any, market string) string {
	var raw string
	if market == "ashare" {
		raw, _ = row["code"].(string)
		if strings.TrimSpace(raw) == "" {
			raw, _ = row["symbol"].(string)
		}
	} else {
		raw, _ = row["symbol"].(string)
		if strings.TrimSpace(raw) == "" {
			raw, _ = row["code"].(string)
		}
	}
	return normalizeThemeLookupSymbol(raw, market)
}

func normalizeThemeLookupSymbol(symbol, market string) string {
	norm := normalizeHistorySymbol(symbol, market)
	if market == "us" {
		norm = strings.ReplaceAll(norm, "-", ".")
	}
	return norm
}

// LookupActiveThemesBySymbols returns a map of normalized stock symbol -> active
// (non-archived) theme names from the local themes/stock_themes tables.
func (d *DB) LookupActiveThemesBySymbols(ctx context.Context, market string, symbols []string) (map[string][]string, error) {
	normMarket, err := validateMarket(market)
	if err != nil {
		return nil, err
	}
	wanted := make(map[string]struct{}, len(symbols))
	for _, s := range symbols {
		if k := normalizeThemeLookupSymbol(s, normMarket); k != "" {
			wanted[k] = struct{}{}
		}
	}
	out := make(map[string][]string, len(wanted))
	if len(wanted) == 0 {
		return out, nil
	}

	rows, err := d.Read.QueryContext(
		ctx,
		`SELECT st.symbol, t.name
		 FROM stock_themes st
		 JOIN themes t ON t.id = st.theme_id
		 WHERE t.market = ? AND t.is_archived = 0
		 ORDER BY t.updated_at DESC, t.name ASC`,
		normMarket,
	)
	if err != nil {
		return nil, fmt.Errorf("query active stock themes: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var sym, name string
		if err := rows.Scan(&sym, &name); err != nil {
			return nil, fmt.Errorf("scan active stock theme: %w", err)
		}
		key := normalizeThemeLookupSymbol(sym, normMarket)
		if _, ok := wanted[key]; !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if !slices.Contains(out[key], name) {
			out[key] = append(out[key], name)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate active stock themes: %w", err)
	}
	return out, nil
}

func applyUserThemesToRows(rows []map[string]any, market string, themeMap map[string][]string) {
	for _, row := range rows {
		if row == nil {
			continue
		}
		key := rowSymbolForThemeLookup(row, market)
		themes := themeMap[key]
		if len(themes) == 0 {
			row["user_themes"] = []string{}
			continue
		}
		copied := make([]string, len(themes))
		copy(copied, themes)
		row["user_themes"] = copied
	}
}

// EnrichRunDetailThemes attaches active local theme names ("user_themes") from
// SQLite to each result row in detail. Always sets a non-nil []string.
func (d *DB) EnrichRunDetailThemes(ctx context.Context, detail *RunDetail) error {
	if detail == nil || len(detail.Results) == 0 {
		return nil
	}
	syms := make([]string, 0, len(detail.Results))
	for _, row := range detail.Results {
		if k := rowSymbolForThemeLookup(row, detail.Market); k != "" {
			syms = append(syms, k)
		}
	}
	themeMap, err := d.LookupActiveThemesBySymbols(ctx, detail.Market, syms)
	if err != nil {
		return err
	}
	applyUserThemesToRows(detail.Results, detail.Market, themeMap)
	return nil
}

// EnrichBatchDetailThemes attaches active local theme names ("user_themes") from
// SQLite to ResonanceResults and every child RunDetail in detail.
func (d *DB) EnrichBatchDetailThemes(ctx context.Context, detail *BatchDetail) error {
	if detail == nil {
		return nil
	}
	syms := make([]string, 0, len(detail.ResonanceResults))
	for _, row := range detail.ResonanceResults {
		if k := rowSymbolForThemeLookup(row, detail.Market); k != "" {
			syms = append(syms, k)
		}
	}
	for i := range detail.RunDetails {
		for _, row := range detail.RunDetails[i].Results {
			if k := rowSymbolForThemeLookup(row, detail.Market); k != "" {
				syms = append(syms, k)
			}
		}
	}
	themeMap, err := d.LookupActiveThemesBySymbols(ctx, detail.Market, syms)
	if err != nil {
		return err
	}
	applyUserThemesToRows(detail.ResonanceResults, detail.Market, themeMap)
	for i := range detail.RunDetails {
		applyUserThemesToRows(detail.RunDetails[i].Results, detail.Market, themeMap)
	}
	return nil
}

// EnrichTuesdayDetailThemes attaches active local theme names ("user_themes") from
// SQLite to CandidatePool, MatchedPool, and Window3Pool in detail. Always sets a non-nil []string.
func (d *DB) EnrichTuesdayDetailThemes(ctx context.Context, detail *TuesdayRunDetail) error {
	if detail == nil {
		return nil
	}
	syms := make([]string, 0, len(detail.CandidatePool)+len(detail.MatchedPool)+len(detail.Window3Pool))
	for _, row := range detail.CandidatePool {
		if k := rowSymbolForThemeLookup(row, "ashare"); k != "" {
			syms = append(syms, k)
		}
	}
	for _, row := range detail.MatchedPool {
		if k := rowSymbolForThemeLookup(row, "ashare"); k != "" {
			syms = append(syms, k)
		}
	}
	for _, row := range detail.Window3Pool {
		if k := rowSymbolForThemeLookup(row, "ashare"); k != "" {
			syms = append(syms, k)
		}
	}
	themeMap, err := d.LookupActiveThemesBySymbols(ctx, "ashare", syms)
	if err != nil {
		return err
	}
	applyUserThemesToRows(detail.CandidatePool, "ashare", themeMap)
	applyUserThemesToRows(detail.MatchedPool, "ashare", themeMap)
	applyUserThemesToRows(detail.Window3Pool, "ashare", themeMap)
	return nil
}

// EnrichWednesdayDetailThemes attaches active local theme names ("user_themes") from
// SQLite to CandidatePool, TuesdayPool, WednesdayPool, and OverlapPool in detail.
func (d *DB) EnrichWednesdayDetailThemes(ctx context.Context, detail *WednesdayRunDetail) error {
	if detail == nil {
		return nil
	}
	syms := make([]string, 0, len(detail.CandidatePool)+len(detail.TuesdayPool)+len(detail.WednesdayPool)+len(detail.OverlapPool))
	for _, pool := range [][]map[string]any{detail.CandidatePool, detail.TuesdayPool, detail.WednesdayPool, detail.OverlapPool} {
		for _, row := range pool {
			if k := rowSymbolForThemeLookup(row, "ashare"); k != "" {
				syms = append(syms, k)
			}
		}
	}
	themeMap, err := d.LookupActiveThemesBySymbols(ctx, "ashare", syms)
	if err != nil {
		return err
	}
	applyUserThemesToRows(detail.CandidatePool, "ashare", themeMap)
	applyUserThemesToRows(detail.TuesdayPool, "ashare", themeMap)
	applyUserThemesToRows(detail.WednesdayPool, "ashare", themeMap)
	applyUserThemesToRows(detail.OverlapPool, "ashare", themeMap)
	return nil
}

