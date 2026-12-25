package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	maxThemeNameRunes = 60
	maxThemeDescRunes = 200
	maxSubThemeRunes  = 60
	maxCoreLogicRunes = 200
)

var (
	ErrThemeExists        = errors.New("theme already exists")
	ErrThemeNotFound      = errors.New("theme not found")
	ErrThemeStockExists   = errors.New("stock already exists in theme")
	ErrThemeStockNotFound = errors.New("stock not found in theme")
	ErrInvalidTag         = errors.New("invalid tag value")
)

var allowedRelevance = map[string]struct{}{
	"核心正宗":   {},
	"产业链受益":  {},
	"纯情绪蹭概念": {},
}

var allowedCharacter = map[string]struct{}{
	"连板妖股":   {},
	"趋势中军":   {},
	"20cm弹性": {},
	"跟风老庄":   {},
}

var allowedRecognition = map[string]struct{}{
	"老龙头":  {},
	"核心前排": {},
	"补涨小弟": {},
}

// Theme represents a review theme row together with its linked stock count.
type Theme struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Market      string `json:"market"`
	Description string `json:"description"`
	IsArchived  bool   `json:"is_archived"`
	StockCount  int    `json:"stock_count"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// ThemeRefItem identifies another active theme containing the same stock.
type ThemeRefItem struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// ThemeStockItem represents a stock tagged under a theme.
type ThemeStockItem struct {
	ID            int64            `json:"id"`
	ThemeID       int64            `json:"theme_id"`
	Symbol        string           `json:"symbol"`
	Name          string           `json:"name"`
	Market        string           `json:"market"`
	SubTheme      string           `json:"sub_theme"`
	Relevance     *string          `json:"relevance"`
	Character     *string          `json:"character"`
	Recognition   *string          `json:"recognition"`
	CoreLogic     string           `json:"core_logic"`
	UpdatedAt     string           `json:"updated_at"`
	EastmoneyURL  *string          `json:"eastmoney_url"`
	OtherThemes   []ThemeRefItem   `json:"other_themes"`
	Appearance30d *AppearanceStats `json:"appearance_30d"`
}

// ThemeUpdateInput supports partial updates on a theme via Optional[T].
type ThemeUpdateInput struct {
	Name        Optional[string] `json:"name"`
	Description Optional[string] `json:"description"`
	IsArchived  Optional[bool]   `json:"is_archived"`
}

// ThemeStockCreateInput describes a stock to upsert and link to a theme.
type ThemeStockCreateInput struct {
	Symbol      string  `json:"symbol"`
	Name        string  `json:"name"`
	Market      string  `json:"market"`
	SubTheme    string  `json:"sub_theme"`
	Relevance   *string `json:"relevance"`
	Character   *string `json:"character"`
	Recognition *string `json:"recognition"`
	CoreLogic   string  `json:"core_logic"`
}

// ThemeStockUpdateInput strictly preserves three-state PATCH semantics:
// unset keeps the existing value, explicit null clears nullable tags to SQL NULL,
// and non-null updates the column.
type ThemeStockUpdateInput struct {
	SubTheme    Optional[string] `json:"sub_theme"`
	Relevance   Optional[string] `json:"relevance"`
	Character   Optional[string] `json:"character"`
	Recognition Optional[string] `json:"recognition"`
	CoreLogic   Optional[string] `json:"core_logic"`
}

// ThemeStockBatchResult summarizes a transactional batch insert into a theme.
type ThemeStockBatchResult struct {
	AddedCount     int              `json:"added_count"`
	SkippedCount   int              `json:"skipped_count"`
	AddedItems     []ThemeStockItem `json:"added_items"`
	SkippedSymbols []string         `json:"skipped_symbols"`
}

// ThemeImportStockInput represents one parsed stock row destined for theme import.
type ThemeImportStockInput struct {
	Symbol      string  `json:"symbol"`
	Name        string  `json:"name"`
	SubTheme    string  `json:"sub_theme"`
	Relevance   *string `json:"relevance"`
	Character   *string `json:"character"`
	Recognition *string `json:"recognition"`
	CoreLogic   string  `json:"core_logic"`
}

// ThemeImportStockError records a parser-level stock error carried through into the import report.
type ThemeImportStockError struct {
	Symbol string `json:"symbol"`
	Reason string `json:"reason"`
}

// ThemeImportInput represents one normalized theme block to preview or import atomically.
type ThemeImportInput struct {
	Name        string                  `json:"name"`
	Description string                  `json:"description"`
	Stocks      []ThemeImportStockInput `json:"stocks"`
	Errors      []ThemeImportStockError `json:"errors"`
	Warnings    []string                `json:"warnings"`
}

// ThemeImportStockReport reports the planned or applied operation for a single stock.
type ThemeImportStockReport struct {
	Symbol      string  `json:"symbol"`
	Name        string  `json:"name"`
	Status      string  `json:"status"`
	SubTheme    string  `json:"sub_theme"`
	Relevance   *string `json:"relevance"`
	Character   *string `json:"character"`
	Recognition *string `json:"recognition"`
	CoreLogic   string  `json:"core_logic"`
}

// ThemeImportThemeReport summarizes a single theme entry within an import preview or commit.
type ThemeImportThemeReport struct {
	ThemeID      *int64                   `json:"theme_id"`
	Name         string                   `json:"name"`
	Description  string                   `json:"description"`
	Action       string                   `json:"action"`
	AddedCount   int                      `json:"added_count"`
	UpdatedCount int                      `json:"updated_count"`
	SkippedCount int                      `json:"skipped_count"`
	ErrorCount   int                      `json:"error_count"`
	Stocks       []ThemeImportStockReport `json:"stocks"`
	Errors       []ThemeImportStockError  `json:"errors"`
	Warnings     []string                 `json:"warnings"`
}

// ThemeImportReport summarizes an entire theme import dry-run or transaction commit.
type ThemeImportReport struct {
	DetectedFormat string                   `json:"detected_format,omitempty"`
	DryRun         bool                     `json:"dry_run"`
	Market         string                   `json:"market"`
	OnDuplicate    string                   `json:"on_duplicate"`
	CreatedThemes  int                      `json:"created_themes"`
	MergedThemes   int                      `json:"merged_themes"`
	AddedStocks    int                      `json:"added_stocks"`
	UpdatedStocks  int                      `json:"updated_stocks"`
	SkippedStocks  int                      `json:"skipped_stocks"`
	ErrorCount     int                      `json:"error_count"`
	LastThemeID    *int64                   `json:"last_theme_id"`
	Warnings       []string                 `json:"warnings"`
	Themes         []ThemeImportThemeReport `json:"themes"`
}

// EastmoneyURL builds an Eastmoney quote page URL for an A-share 6-digit stock code
// (accepts forms such as "600519.SH", "002415.SZ", "SH600519", "600519", "002415").
// Returns "" for US symbols or unsupported codes.
func EastmoneyURL(symbol string) string {
	s := strings.TrimSpace(symbol)
	if s == "" {
		return ""
	}
	if code, suffix, hasDot := strings.Cut(s, "."); hasDot {
		code = strings.TrimSpace(code)
		prefix := strings.ToLower(strings.TrimSpace(suffix))
		if (prefix != "sh" && prefix != "sz") || len(code) != 6 || !allASCII(code) {
			return ""
		}
		return "https://quote.eastmoney.com/" + prefix + code + ".html"
	}
	upper := strings.ToUpper(s)
	if len(upper) == 8 && (strings.HasPrefix(upper, "SH") || strings.HasPrefix(upper, "SZ")) && allASCII(upper[2:]) {
		return "https://quote.eastmoney.com/" + strings.ToLower(upper[:2]) + upper[2:] + ".html"
	}
	if len(upper) == 6 && allASCII(upper) {
		switch upper[0] {
		case '5', '6':
			return "https://quote.eastmoney.com/sh" + upper + ".html"
		case '0', '3':
			return "https://quote.eastmoney.com/sz" + upper + ".html"
		}
	}
	return ""
}

func eastmoneyURLPtr(symbol, market string) *string {
	if market != "ashare" {
		return nil
	}
	u := EastmoneyURL(symbol)
	if u == "" {
		return nil
	}
	return &u
}

func isUniqueConstraintErr(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func validateThemeName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", errors.New("theme name cannot be empty")
	}
	if utf8.RuneCountInString(name) > maxThemeNameRunes {
		return "", fmt.Errorf("theme name exceeds %d characters", maxThemeNameRunes)
	}
	return name, nil
}

func validateThemeDesc(raw string) (string, error) {
	desc := strings.TrimSpace(raw)
	if utf8.RuneCountInString(desc) > maxThemeDescRunes {
		return "", fmt.Errorf("theme description exceeds %d characters", maxThemeDescRunes)
	}
	return desc, nil
}

func validateSubTheme(raw string) (string, error) {
	sub := strings.TrimSpace(raw)
	if utf8.RuneCountInString(sub) > maxSubThemeRunes {
		return "", fmt.Errorf("sub_theme exceeds %d characters", maxSubThemeRunes)
	}
	return sub, nil
}

func validateCoreLogic(raw string) (string, error) {
	logic := strings.TrimSpace(raw)
	if utf8.RuneCountInString(logic) > maxCoreLogicRunes {
		return "", fmt.Errorf("core_logic exceeds %d characters", maxCoreLogicRunes)
	}
	return logic, nil
}

func validateOptionalTag(field string, v *string, allowed map[string]struct{}) (*string, error) {
	if v == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*v)
	if trimmed == "" {
		return nil, nil
	}
	if _, ok := allowed[trimmed]; !ok {
		return nil, fmt.Errorf("%w: %s=%q", ErrInvalidTag, field, trimmed)
	}
	return &trimmed, nil
}

func validateStockTags(rel, char, rec *string) (*string, *string, *string, error) {
	vRel, err := validateOptionalTag("relevance", rel, allowedRelevance)
	if err != nil {
		return nil, nil, nil, err
	}
	vChar, err := validateOptionalTag("character", char, allowedCharacter)
	if err != nil {
		return nil, nil, nil, err
	}
	vRec, err := validateOptionalTag("recognition", rec, allowedRecognition)
	if err != nil {
		return nil, nil, nil, err
	}
	return vRel, vChar, vRec, nil
}

func nullableStringArg(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func scanTheme(scanner interface{ Scan(dest ...any) error }) (Theme, error) {
	var (
		t          Theme
		isArchived int
	)
	err := scanner.Scan(
		&t.ID,
		&t.Name,
		&t.Market,
		&t.Description,
		&isArchived,
		&t.CreatedAt,
		&t.UpdatedAt,
		&t.StockCount,
	)
	if err != nil {
		return t, err
	}
	t.IsArchived = isArchived != 0
	return t, nil
}

const themeSelectQuery = `
SELECT t.id, t.name, t.market, t.description, t.is_archived, t.created_at, t.updated_at, COUNT(st.id) AS stock_count
FROM themes t
LEFT JOIN stock_themes st ON st.theme_id = t.id`

type queryExecutor interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func getThemeWith(ctx context.Context, q queryExecutor, themeID int64) (*Theme, error) {
	t, err := scanTheme(q.QueryRowContext(
		ctx,
		themeSelectQuery+" WHERE t.id = ? GROUP BY t.id",
		themeID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get theme %d: %w", themeID, err)
	}
	return &t, nil
}

// ListThemes lists themes optionally filtered by market ("ashare"|"us") and archive status.
func (d *DB) ListThemes(ctx context.Context, market string, includeArchived bool) ([]Theme, error) {
	conds := make([]string, 0, 2)
	args := make([]any, 0, 2)
	if strings.TrimSpace(market) != "" {
		m, err := validateMarket(market)
		if err != nil {
			return nil, err
		}
		conds = append(conds, "t.market = ?")
		args = append(args, m)
	}
	if !includeArchived {
		conds = append(conds, "t.is_archived = 0")
	}

	whereClause := ""
	if len(conds) > 0 {
		whereClause = " WHERE " + strings.Join(conds, " AND ")
	}
	query := themeSelectQuery + whereClause + " GROUP BY t.id ORDER BY t.is_archived ASC, t.updated_at DESC, t.id DESC"

	rows, err := d.Read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list themes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := []Theme{}
	for rows.Next() {
		t, err := scanTheme(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// GetTheme returns a single theme by ID, or (nil, nil) when not found.
func (d *DB) GetTheme(ctx context.Context, themeID int64) (*Theme, error) {
	return getThemeWith(ctx, d.Read, themeID)
}

// CreateTheme inserts a new theme under "ashare" or "us".
func (d *DB) CreateTheme(ctx context.Context, name, market, description string) (*Theme, error) {
	normMarket, err := validateMarket(market)
	if err != nil {
		return nil, err
	}
	cleanName, err := validateThemeName(name)
	if err != nil {
		return nil, err
	}
	cleanDesc, err := validateThemeDesc(description)
	if err != nil {
		return nil, err
	}
	now := nowISO()

	tx, err := d.Write.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin create theme: %w", err)
	}
	res, err := tx.ExecContext(
		ctx,
		`INSERT INTO themes (name, market, description, is_archived, created_at, updated_at)
		 VALUES (?, ?, ?, 0, ?, ?)`,
		cleanName, normMarket, cleanDesc, now, now,
	)
	if err != nil {
		_ = tx.Rollback()
		if isUniqueConstraintErr(err) {
			return nil, fmt.Errorf("%w: %s/%s", ErrThemeExists, normMarket, cleanName)
		}
		return nil, fmt.Errorf("insert theme: %w", err)
	}
	themeID, err := res.LastInsertId()
	if err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("get theme id: %w", err)
	}
	t, err := getThemeWith(ctx, tx, themeID)
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit create theme: %w", err)
	}
	return t, nil
}

// UpdateTheme applies partial updates to a theme using Optional[T].
func (d *DB) UpdateTheme(ctx context.Context, themeID int64, input ThemeUpdateInput) (*Theme, error) {
	tx, err := d.Write.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin update theme: %w", err)
	}

	var market string
	err = tx.QueryRowContext(ctx, "SELECT market FROM themes WHERE id = ?", themeID).Scan(&market)
	if errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		return nil, ErrThemeNotFound
	}
	if err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("lookup theme %d: %w", themeID, err)
	}

	sets := make([]string, 0, 4)
	args := make([]any, 0, 5)
	if input.Name.Set {
		if !input.Name.Valid {
			_ = tx.Rollback()
			return nil, errors.New("theme name cannot be null")
		}
		cleanName, err := validateThemeName(input.Name.Value)
		if err != nil {
			_ = tx.Rollback()
			return nil, err
		}
		sets = append(sets, "name = ?")
		args = append(args, cleanName)
	}
	if input.Description.Set {
		descVal := ""
		if input.Description.Valid {
			descVal, err = validateThemeDesc(input.Description.Value)
			if err != nil {
				_ = tx.Rollback()
				return nil, err
			}
		}
		sets = append(sets, "description = ?")
		args = append(args, descVal)
	}
	if input.IsArchived.Set && input.IsArchived.Valid {
		val := 0
		if input.IsArchived.Value {
			val = 1
		}
		sets = append(sets, "is_archived = ?")
		args = append(args, val)
	}

	if len(sets) > 0 {
		sets = append(sets, "updated_at = ?")
		args = append(args, nowISO(), themeID)
		_, err := tx.ExecContext(
			ctx,
			fmt.Sprintf("UPDATE themes SET %s WHERE id = ?", strings.Join(sets, ", ")),
			args...,
		)
		if err != nil {
			_ = tx.Rollback()
			if isUniqueConstraintErr(err) {
				return nil, fmt.Errorf("%w: %s", ErrThemeExists, market)
			}
			return nil, fmt.Errorf("update theme %d: %w", themeID, err)
		}
	}

	t, err := getThemeWith(ctx, tx, themeID)
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit update theme %d: %w", themeID, err)
	}
	return t, nil
}

// DeleteTheme removes a theme (cascading stock_themes) and prunes orphaned stocks rows.
func (d *DB) DeleteTheme(ctx context.Context, themeID int64) (bool, error) {
	tx, err := d.Write.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin delete theme: %w", err)
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM themes WHERE id = ?", themeID)
	if err != nil {
		_ = tx.Rollback()
		return false, fmt.Errorf("delete theme %d: %w", themeID, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		_ = tx.Rollback()
		return false, err
	}
	if affected == 0 {
		_ = tx.Rollback()
		return false, nil
	}
	if _, err := tx.ExecContext(
		ctx,
		"DELETE FROM stocks WHERE symbol NOT IN (SELECT DISTINCT symbol FROM stock_themes)",
	); err != nil {
		_ = tx.Rollback()
		return false, fmt.Errorf("prune orphan stocks: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit delete theme %d: %w", themeID, err)
	}
	return true, nil
}

func (d *DB) getOtherThemesMap(ctx context.Context, q queryExecutor, symbols []string, excludeThemeID int64) (map[string][]ThemeRefItem, error) {
	if len(symbols) == 0 {
		return map[string][]ThemeRefItem{}, nil
	}
	placeholders := make([]string, len(symbols))
	args := make([]any, 0, len(symbols)+1)
	for i, s := range symbols {
		placeholders[i] = "?"
		args = append(args, s)
	}
	args = append(args, excludeThemeID)

	rows, err := q.QueryContext(
		ctx,
		fmt.Sprintf(
			`SELECT st.symbol, t.id, t.name
			 FROM stock_themes st
			 JOIN themes t ON t.id = st.theme_id
			 WHERE st.symbol IN (%s)
			   AND st.theme_id != ?
			   AND t.is_archived = 0
			 ORDER BY t.name ASC`,
			strings.Join(placeholders, ","),
		),
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("query other themes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string][]ThemeRefItem)
	for rows.Next() {
		var (
			sym string
			ref ThemeRefItem
		)
		if err := rows.Scan(&sym, &ref.ID, &ref.Name); err != nil {
			return nil, err
		}
		out[sym] = append(out[sym], ref)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func scanThemeStockRow(scanner interface{ Scan(dest ...any) error }) (ThemeStockItem, error) {
	var (
		item        ThemeStockItem
		relevance   sql.NullString
		character   sql.NullString
		recognition sql.NullString
	)
	err := scanner.Scan(
		&item.ID,
		&item.ThemeID,
		&item.Symbol,
		&item.Name,
		&item.Market,
		&item.SubTheme,
		&relevance,
		&character,
		&recognition,
		&item.CoreLogic,
		&item.UpdatedAt,
	)
	if err != nil {
		return item, err
	}
	item.Relevance = nullStringPtr(relevance)
	item.Character = nullStringPtr(character)
	item.Recognition = nullStringPtr(recognition)
	item.EastmoneyURL = eastmoneyURLPtr(item.Symbol, item.Market)
	item.OtherThemes = []ThemeRefItem{}
	return item, nil
}

const themeStockSelectCols = `st.id, st.theme_id, st.symbol, s.name, s.market, st.sub_theme, st.relevance, st.character, st.recognition, st.core_logic, st.updated_at`

func (d *DB) fetchThemeStockItems(ctx context.Context, linkIDs []int64, provider TradingDaysProvider) ([]ThemeStockItem, error) {
	if len(linkIDs) == 0 {
		return []ThemeStockItem{}, nil
	}
	placeholders := make([]string, len(linkIDs))
	args := make([]any, len(linkIDs))
	for i, id := range linkIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	rows, err := d.Read.QueryContext(
		ctx,
		fmt.Sprintf(
			`SELECT %s
			 FROM stock_themes st
			 JOIN stocks s ON s.symbol = st.symbol
			 WHERE st.id IN (%s)`,
			themeStockSelectCols,
			strings.Join(placeholders, ","),
		),
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("fetch theme stock items: %w", err)
	}
	defer func() { _ = rows.Close() }()

	byID := make(map[int64]ThemeStockItem, len(linkIDs))
	symbols := make([]string, 0, len(linkIDs))
	var themeID int64
	var market string
	for rows.Next() {
		item, err := scanThemeStockRow(rows)
		if err != nil {
			return nil, err
		}
		byID[item.ID] = item
		symbols = append(symbols, item.Symbol)
		themeID = item.ThemeID
		market = item.Market
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(byID) == 0 {
		return []ThemeStockItem{}, nil
	}

	otherMap, err := d.getOtherThemesMap(ctx, d.Read, symbols, themeID)
	if err != nil {
		return nil, err
	}
	statsMap, meta, err := d.GetAppearanceStatsMap(ctx, market, symbols, "", defaultAppearanceWindowDays, provider)
	if err != nil {
		return nil, err
	}
	empty := emptyAppearanceStats(meta)

	out := make([]ThemeStockItem, 0, len(linkIDs))
	for _, id := range linkIDs {
		item, ok := byID[id]
		if !ok {
			continue
		}
		if others := otherMap[item.Symbol]; len(others) > 0 {
			item.OtherThemes = others
		}
		normSym := normalizeHistorySymbol(item.Symbol, item.Market)
		app, exists := statsMap[normSym]
		if !exists {
			app = empty
		}
		appCopy := app
		item.Appearance30d = &appCopy
		out = append(out, item)
	}
	return out, nil
}

// ListThemeStocks returns stocks in a theme matching optional filters, enriched with
// other_themes, eastmoney_url (for ashare), and 30-trading-day appearance_30d stats.
func (d *DB) ListThemeStocks(
	ctx context.Context,
	themeID int64,
	search, relevance, character, recognition string,
	provider TradingDaysProvider,
) ([]ThemeStockItem, error) {
	conds := []string{"st.theme_id = ?"}
	args := []any{themeID}

	if rel := strings.TrimSpace(relevance); rel != "" {
		conds = append(conds, "st.relevance = ?")
		args = append(args, rel)
	}
	if ch := strings.TrimSpace(character); ch != "" {
		conds = append(conds, "st.character = ?")
		args = append(args, ch)
	}
	if rec := strings.TrimSpace(recognition); rec != "" {
		conds = append(conds, "st.recognition = ?")
		args = append(args, rec)
	}
	if kw := strings.TrimSpace(search); kw != "" {
		like := "%" + strings.ToLower(kw) + "%"
		conds = append(conds, "(LOWER(st.symbol) LIKE ? OR LOWER(s.name) LIKE ? OR LOWER(st.sub_theme) LIKE ? OR LOWER(st.core_logic) LIKE ?)")
		args = append(args, like, like, like, like)
	}

	query := fmt.Sprintf(
		`SELECT %s
		 FROM stock_themes st
		 JOIN stocks s ON s.symbol = st.symbol
		 WHERE %s
		 ORDER BY st.updated_at DESC, st.id DESC`,
		themeStockSelectCols,
		strings.Join(conds, " AND "),
	)

	rows, err := d.Read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list theme stocks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := []ThemeStockItem{}
	symbols := make([]string, 0)
	for rows.Next() {
		item, err := scanThemeStockRow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		symbols = append(symbols, item.Symbol)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return items, nil
	}

	otherMap, err := d.getOtherThemesMap(ctx, d.Read, symbols, themeID)
	if err != nil {
		return nil, err
	}
	market := items[0].Market
	statsMap, meta, err := d.GetAppearanceStatsMap(ctx, market, symbols, "", defaultAppearanceWindowDays, provider)
	if err != nil {
		return nil, err
	}
	empty := emptyAppearanceStats(meta)

	for i := range items {
		if others := otherMap[items[i].Symbol]; len(others) > 0 {
			items[i].OtherThemes = others
		}
		normSym := normalizeHistorySymbol(items[i].Symbol, market)
		app, exists := statsMap[normSym]
		if !exists {
			app = empty
		}
		appCopy := app
		items[i].Appearance30d = &appCopy
	}
	return items, nil
}

func validateThemeStockInput(input ThemeStockCreateInput) (ThemeStockCreateInput, error) {
	mkt, err := validateMarket(input.Market)
	if err != nil {
		return ThemeStockCreateInput{}, err
	}
	sym := strings.ToUpper(strings.TrimSpace(input.Symbol))
	if sym == "" {
		return ThemeStockCreateInput{}, errors.New("stock symbol cannot be empty")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = sym
	}
	sub, err := validateSubTheme(input.SubTheme)
	if err != nil {
		return ThemeStockCreateInput{}, err
	}
	logic, err := validateCoreLogic(input.CoreLogic)
	if err != nil {
		return ThemeStockCreateInput{}, err
	}
	rel, ch, rec, err := validateStockTags(input.Relevance, input.Character, input.Recognition)
	if err != nil {
		return ThemeStockCreateInput{}, err
	}
	return ThemeStockCreateInput{
		Symbol:      sym,
		Name:        name,
		Market:      mkt,
		SubTheme:    sub,
		Relevance:   rel,
		Character:   ch,
		Recognition: rec,
		CoreLogic:   logic,
	}, nil
}

// AddStockToTheme upserts the stock record and links it to themeID.
func (d *DB) AddStockToTheme(ctx context.Context, themeID int64, input ThemeStockCreateInput) (*ThemeStockItem, error) {
	clean, err := validateThemeStockInput(input)
	if err != nil {
		return nil, err
	}
	now := nowISO()

	tx, err := d.Write.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin add stock to theme: %w", err)
	}
	var themeMarket string
	err = tx.QueryRowContext(ctx, "SELECT market FROM themes WHERE id = ?", themeID).Scan(&themeMarket)
	if errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		return nil, ErrThemeNotFound
	}
	if err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("lookup theme %d: %w", themeID, err)
	}
	if themeMarket != clean.Market {
		_ = tx.Rollback()
		return nil, fmt.Errorf("theme market (%s) does not match stock market (%s)", themeMarket, clean.Market)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO stocks (symbol, name, market, created_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(symbol) DO UPDATE SET name = excluded.name`,
		clean.Symbol, clean.Name, clean.Market, now,
	); err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("upsert stock %s: %w", clean.Symbol, err)
	}

	res, err := tx.ExecContext(
		ctx,
		`INSERT INTO stock_themes (symbol, theme_id, sub_theme, relevance, character, recognition, core_logic, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		clean.Symbol,
		themeID,
		clean.SubTheme,
		nullableStringArg(clean.Relevance),
		nullableStringArg(clean.Character),
		nullableStringArg(clean.Recognition),
		clean.CoreLogic,
		now,
	)
	if err != nil {
		_ = tx.Rollback()
		if isUniqueConstraintErr(err) {
			return nil, fmt.Errorf("%w: %s", ErrThemeStockExists, clean.Symbol)
		}
		return nil, fmt.Errorf("insert stock_theme %s: %w", clean.Symbol, err)
	}
	linkID, err := res.LastInsertId()
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE themes SET updated_at = ? WHERE id = ?", now, themeID); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit add stock to theme: %w", err)
	}

	items, err := d.fetchThemeStockItems(ctx, []int64{linkID}, nil)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, ErrThemeStockNotFound
	}
	return &items[0], nil
}

// BatchAddStocksToTheme inserts multiple stocks into themeID in a single transaction,
// skipping symbols already linked to the theme (or duplicated within items).
func (d *DB) BatchAddStocksToTheme(ctx context.Context, themeID int64, items []ThemeStockCreateInput) (*ThemeStockBatchResult, error) {
	now := nowISO()
	tx, err := d.Write.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin batch add stocks: %w", err)
	}

	var themeMarket string
	err = tx.QueryRowContext(ctx, "SELECT market FROM themes WHERE id = ?", themeID).Scan(&themeMarket)
	if errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		return nil, ErrThemeNotFound
	}
	if err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("lookup theme %d: %w", themeID, err)
	}

	rows, err := tx.QueryContext(ctx, "SELECT symbol FROM stock_themes WHERE theme_id = ?", themeID)
	if err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("load existing theme symbols: %w", err)
	}
	existing := make(map[string]struct{})
	for rows.Next() {
		var sym string
		if err := rows.Scan(&sym); err != nil {
			_ = rows.Close()
			_ = tx.Rollback()
			return nil, err
		}
		existing[sym] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		_ = tx.Rollback()
		return nil, err
	}
	_ = rows.Close()

	addedIDs := make([]int64, 0, len(items))
	skippedSymbols := []string{}
	for _, raw := range items {
		clean, err := validateThemeStockInput(raw)
		if err != nil {
			_ = tx.Rollback()
			return nil, err
		}
		if clean.Market != themeMarket {
			_ = tx.Rollback()
			return nil, fmt.Errorf("stock %s market (%s) does not match theme market (%s)", clean.Symbol, clean.Market, themeMarket)
		}
		if _, dup := existing[clean.Symbol]; dup {
			skippedSymbols = append(skippedSymbols, clean.Symbol)
			continue
		}
		existing[clean.Symbol] = struct{}{}

		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO stocks (symbol, name, market, created_at)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT(symbol) DO UPDATE SET name = excluded.name`,
			clean.Symbol, clean.Name, clean.Market, now,
		); err != nil {
			_ = tx.Rollback()
			return nil, fmt.Errorf("upsert stock %s: %w", clean.Symbol, err)
		}
		res, err := tx.ExecContext(
			ctx,
			`INSERT INTO stock_themes (symbol, theme_id, sub_theme, relevance, character, recognition, core_logic, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			clean.Symbol,
			themeID,
			clean.SubTheme,
			nullableStringArg(clean.Relevance),
			nullableStringArg(clean.Character),
			nullableStringArg(clean.Recognition),
			clean.CoreLogic,
			now,
		)
		if err != nil {
			_ = tx.Rollback()
			return nil, fmt.Errorf("insert stock_theme %s: %w", clean.Symbol, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			_ = tx.Rollback()
			return nil, err
		}
		addedIDs = append(addedIDs, id)
	}

	if len(addedIDs) > 0 {
		if _, err := tx.ExecContext(ctx, "UPDATE themes SET updated_at = ? WHERE id = ?", now, themeID); err != nil {
			_ = tx.Rollback()
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit batch add stocks: %w", err)
	}

	addedItems, err := d.fetchThemeStockItems(ctx, addedIDs, nil)
	if err != nil {
		return nil, err
	}
	return &ThemeStockBatchResult{
		AddedCount:     len(addedItems),
		SkippedCount:   len(skippedSymbols),
		AddedItems:     addedItems,
		SkippedSymbols: skippedSymbols,
	}, nil
}

// UpdateStockTheme updates a stock_themes row using strict Optional[T] three-state PATCH
// semantics: absent leaves the column unchanged, explicit null clears nullable tag columns to
// SQL NULL (and resets sub_theme/core_logic to ""), and non-null updates the value.
func (d *DB) UpdateStockTheme(ctx context.Context, themeID, linkID int64, input ThemeStockUpdateInput) (*ThemeStockItem, error) {
	tx, err := d.Write.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin update stock_theme: %w", err)
	}

	var existingID int64
	err = tx.QueryRowContext(
		ctx,
		"SELECT id FROM stock_themes WHERE id = ? AND theme_id = ?",
		linkID, themeID,
	).Scan(&existingID)
	if errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		return nil, ErrThemeStockNotFound
	}
	if err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("lookup stock_theme %d: %w", linkID, err)
	}

	sets := make([]string, 0, 6)
	args := make([]any, 0, 8)

	if input.SubTheme.Set {
		val := ""
		if input.SubTheme.Valid {
			val, err = validateSubTheme(input.SubTheme.Value)
			if err != nil {
				_ = tx.Rollback()
				return nil, err
			}
		}
		sets = append(sets, "sub_theme = ?")
		args = append(args, val)
	}
	if input.Relevance.Set {
		var val *string
		if input.Relevance.Valid {
			val, err = validateOptionalTag("relevance", &input.Relevance.Value, allowedRelevance)
			if err != nil {
				_ = tx.Rollback()
				return nil, err
			}
		}
		sets = append(sets, "relevance = ?")
		args = append(args, nullableStringArg(val))
	}
	if input.Character.Set {
		var val *string
		if input.Character.Valid {
			val, err = validateOptionalTag("character", &input.Character.Value, allowedCharacter)
			if err != nil {
				_ = tx.Rollback()
				return nil, err
			}
		}
		sets = append(sets, "character = ?")
		args = append(args, nullableStringArg(val))
	}
	if input.Recognition.Set {
		var val *string
		if input.Recognition.Valid {
			val, err = validateOptionalTag("recognition", &input.Recognition.Value, allowedRecognition)
			if err != nil {
				_ = tx.Rollback()
				return nil, err
			}
		}
		sets = append(sets, "recognition = ?")
		args = append(args, nullableStringArg(val))
	}
	if input.CoreLogic.Set {
		val := ""
		if input.CoreLogic.Valid {
			val, err = validateCoreLogic(input.CoreLogic.Value)
			if err != nil {
				_ = tx.Rollback()
				return nil, err
			}
		}
		sets = append(sets, "core_logic = ?")
		args = append(args, val)
	}

	if len(sets) > 0 {
		now := nowISO()
		sets = append(sets, "updated_at = ?")
		args = append(args, now, linkID, themeID)
		if _, err := tx.ExecContext(
			ctx,
			fmt.Sprintf("UPDATE stock_themes SET %s WHERE id = ? AND theme_id = ?", strings.Join(sets, ", ")),
			args...,
		); err != nil {
			_ = tx.Rollback()
			return nil, fmt.Errorf("update stock_theme %d: %w", linkID, err)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE themes SET updated_at = ? WHERE id = ?", now, themeID); err != nil {
			_ = tx.Rollback()
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit update stock_theme %d: %w", linkID, err)
	}

	items, err := d.fetchThemeStockItems(ctx, []int64{linkID}, nil)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, ErrThemeStockNotFound
	}
	return &items[0], nil
}

// DeleteStockTheme removes a stock from a theme and prunes the stocks row if orphaned.
func (d *DB) DeleteStockTheme(ctx context.Context, themeID, linkID int64) (bool, error) {
	tx, err := d.Write.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin delete stock_theme: %w", err)
	}
	var symbol string
	err = tx.QueryRowContext(
		ctx,
		"SELECT symbol FROM stock_themes WHERE id = ? AND theme_id = ?",
		linkID, themeID,
	).Scan(&symbol)
	if errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		return false, nil
	}
	if err != nil {
		_ = tx.Rollback()
		return false, err
	}

	if _, err := tx.ExecContext(ctx, "DELETE FROM stock_themes WHERE id = ? AND theme_id = ?", linkID, themeID); err != nil {
		_ = tx.Rollback()
		return false, fmt.Errorf("delete stock_theme %d: %w", linkID, err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM stocks WHERE symbol = ? AND NOT EXISTS (SELECT 1 FROM stock_themes WHERE symbol = ?)`,
		symbol, symbol,
	); err != nil {
		_ = tx.Rollback()
		return false, fmt.Errorf("prune orphan stock %s: %w", symbol, err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE themes SET updated_at = ? WHERE id = ?", nowISO(), themeID); err != nil {
		_ = tx.Rollback()
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit delete stock_theme %d: %w", linkID, err)
	}
	return true, nil
}

// ImportThemes previews (dryRun=true, zero writes) or atomically imports normalized themes and
// stock links in a single SQLite transaction. onDuplicate must be "skip" (default if empty) or "update".
func (d *DB) ImportThemes(
	ctx context.Context,
	market string,
	onDuplicate string,
	dryRun bool,
	payload []ThemeImportInput,
) (*ThemeImportReport, error) {
	normMarket, err := validateMarket(market)
	if err != nil {
		return nil, err
	}
	dupMode := strings.TrimSpace(onDuplicate)
	if dupMode == "" {
		dupMode = "skip"
	}
	if dupMode != "skip" && dupMode != "update" {
		return nil, fmt.Errorf("invalid on_duplicate mode %q: must be skip or update", onDuplicate)
	}

	var (
		tx *sql.Tx
		q  queryExecutor
	)
	if dryRun {
		q = d.Read
	} else {
		tx, err = d.Write.BeginTx(ctx, nil)
		if err != nil {
			return nil, fmt.Errorf("begin import themes tx: %w", err)
		}
		q = tx
	}
	rollback := func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}

	now := nowISO()
	report := &ThemeImportReport{
		DryRun:      dryRun,
		Market:      normMarket,
		OnDuplicate: dupMode,
		Warnings:    []string{},
		Themes:      make([]ThemeImportThemeReport, 0, len(payload)),
	}

	// Track virtual/created themes and links so duplicate names/symbols within the same payload
	// produce consistent counts in both dry-run and real transaction commit modes.
	virtualThemes := make(map[string]map[string]int64)
	themeIDByName := make(map[string]int64)

	for _, t := range payload {
		themeName, err := validateThemeName(t.Name)
		if err != nil {
			rollback()
			return nil, err
		}
		themeDesc, err := validateThemeDesc(t.Description)
		if err != nil {
			rollback()
			return nil, err
		}
		rowErrors := make([]ThemeImportStockError, len(t.Errors))
		copy(rowErrors, t.Errors)
		warnings := make([]string, len(t.Warnings))
		copy(warnings, t.Warnings)
		report.ErrorCount += len(rowErrors)

		var (
			themeID       *int64
			action        string
			existingLinks map[string]int64
		)

		if knownLinks, seenInPayload := virtualThemes[themeName]; seenInPayload {
			action = "merge"
			report.MergedThemes++
			existingLinks = knownLinks
			if id, ok := themeIDByName[themeName]; ok {
				idCopy := id
				themeID = &idCopy
			}
		} else {
			var (
				existingID   int64
				existingDesc string
			)
			err = q.QueryRowContext(
				ctx,
				"SELECT id, description FROM themes WHERE name = ? AND market = ?",
				themeName, normMarket,
			).Scan(&existingID, &existingDesc)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				rollback()
				return nil, fmt.Errorf("lookup theme %q: %w", themeName, err)
			}

			if err == nil {
				idCopy := existingID
				themeID = &idCopy
				action = "merge"
				report.MergedThemes++
				existingLinks = make(map[string]int64)

				linkRows, qErr := q.QueryContext(ctx, "SELECT id, symbol FROM stock_themes WHERE theme_id = ?", existingID)
				if qErr != nil {
					rollback()
					return nil, fmt.Errorf("load existing links for theme %d: %w", existingID, qErr)
				}
				for linkRows.Next() {
					var (
						lid int64
						sym string
					)
					if sErr := linkRows.Scan(&lid, &sym); sErr != nil {
						_ = linkRows.Close()
						rollback()
						return nil, sErr
					}
					existingLinks[sym] = lid
				}
				if rErr := linkRows.Err(); rErr != nil {
					_ = linkRows.Close()
					rollback()
					return nil, rErr
				}
				_ = linkRows.Close()

				if !dryRun {
					if themeDesc != "" && strings.TrimSpace(existingDesc) == "" {
						_, execErr := tx.ExecContext(ctx, "UPDATE themes SET description = ?, updated_at = ? WHERE id = ?", themeDesc, now, existingID)
						if execErr != nil {
							rollback()
							return nil, fmt.Errorf("update merged theme %d: %w", existingID, execErr)
						}
					} else {
						if _, execErr := tx.ExecContext(ctx, "UPDATE themes SET updated_at = ? WHERE id = ?", now, existingID); execErr != nil {
							rollback()
							return nil, fmt.Errorf("touch merged theme %d: %w", existingID, execErr)
						}
					}
				}
				themeIDByName[themeName] = existingID
			} else {
				action = "create"
				report.CreatedThemes++
				existingLinks = make(map[string]int64)
				if !dryRun {
					res, execErr := tx.ExecContext(
						ctx,
						`INSERT INTO themes (name, market, description, is_archived, created_at, updated_at)
						 VALUES (?, ?, ?, 0, ?, ?)`,
						themeName, normMarket, themeDesc, now, now,
					)
					if execErr != nil {
						rollback()
						return nil, fmt.Errorf("insert theme %q: %w", themeName, execErr)
					}
					newID, idErr := res.LastInsertId()
					if idErr != nil {
						rollback()
						return nil, idErr
					}
					themeID = &newID
					themeIDByName[themeName] = newID
				}
			}
			virtualThemes[themeName] = existingLinks
		}

		if themeID != nil {
			idCopy := *themeID
			report.LastThemeID = &idCopy
		}

		tAdded := 0
		tUpdated := 0
		tSkipped := 0
		stockReports := make([]ThemeImportStockReport, 0, len(t.Stocks))

		for _, rawStock := range t.Stocks {
			sym := strings.ToUpper(strings.TrimSpace(rawStock.Symbol))
			if sym == "" {
				rollback()
				return nil, fmt.Errorf("theme %q contains empty stock symbol", themeName)
			}
			name := strings.TrimSpace(rawStock.Name)
			if name == "" {
				name = sym
			}
			sub, sErr := validateSubTheme(rawStock.SubTheme)
			if sErr != nil {
				rollback()
				return nil, sErr
			}
			logic, sErr := validateCoreLogic(rawStock.CoreLogic)
			if sErr != nil {
				rollback()
				return nil, sErr
			}
			rel, ch, rec, sErr := validateStockTags(rawStock.Relevance, rawStock.Character, rawStock.Recognition)
			if sErr != nil {
				rollback()
				return nil, sErr
			}

			var status string
			if linkID, exists := existingLinks[sym]; exists {
				if dupMode == "update" {
					tUpdated++
					report.UpdatedStocks++
					status = "update"
					if !dryRun && linkID > 0 {
						if _, execErr := tx.ExecContext(
							ctx,
							`INSERT INTO stocks (symbol, name, market, created_at)
							 VALUES (?, ?, ?, ?)
							 ON CONFLICT(symbol) DO UPDATE SET name = excluded.name`,
							sym, name, normMarket, now,
						); execErr != nil {
							rollback()
							return nil, fmt.Errorf("upsert stock %s: %w", sym, execErr)
						}
						sets := []string{"updated_at = ?"}
						args := []any{now}
						if sub != "" {
							sets = append(sets, "sub_theme = ?")
							args = append(args, sub)
						}
						if rel != nil {
							sets = append(sets, "relevance = ?")
							args = append(args, *rel)
						}
						if ch != nil {
							sets = append(sets, "character = ?")
							args = append(args, *ch)
						}
						if rec != nil {
							sets = append(sets, "recognition = ?")
							args = append(args, *rec)
						}
						if logic != "" {
							sets = append(sets, "core_logic = ?")
							args = append(args, logic)
						}
						args = append(args, linkID)
						if _, execErr := tx.ExecContext(
							ctx,
							fmt.Sprintf("UPDATE stock_themes SET %s WHERE id = ?", strings.Join(sets, ", ")),
							args...,
						); execErr != nil {
							rollback()
							return nil, fmt.Errorf("update stock_theme %s: %w", sym, execErr)
						}
					}
				} else {
					tSkipped++
					report.SkippedStocks++
					status = "skip"
				}
			} else {
				tAdded++
				report.AddedStocks++
				status = "add"
				if !dryRun && themeID != nil {
					if _, execErr := tx.ExecContext(
						ctx,
						`INSERT INTO stocks (symbol, name, market, created_at)
						 VALUES (?, ?, ?, ?)
						 ON CONFLICT(symbol) DO UPDATE SET name = excluded.name`,
						sym, name, normMarket, now,
					); execErr != nil {
						rollback()
						return nil, fmt.Errorf("upsert stock %s: %w", sym, execErr)
					}
					res, execErr := tx.ExecContext(
						ctx,
						`INSERT INTO stock_themes (symbol, theme_id, sub_theme, relevance, character, recognition, core_logic, updated_at)
						 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
						sym,
						*themeID,
						sub,
						nullableStringArg(rel),
						nullableStringArg(ch),
						nullableStringArg(rec),
						logic,
						now,
					)
					if execErr != nil {
						rollback()
						return nil, fmt.Errorf("insert stock_theme %s: %w", sym, execErr)
					}
					newLinkID, idErr := res.LastInsertId()
					if idErr != nil {
						rollback()
						return nil, idErr
					}
					existingLinks[sym] = newLinkID
				} else {
					existingLinks[sym] = -1
				}
			}

			stockReports = append(stockReports, ThemeImportStockReport{
				Symbol:      sym,
				Name:        name,
				Status:      status,
				SubTheme:    sub,
				Relevance:   rel,
				Character:   ch,
				Recognition: rec,
				CoreLogic:   logic,
			})
		}

		report.Themes = append(report.Themes, ThemeImportThemeReport{
			ThemeID:      themeID,
			Name:         themeName,
			Description:  themeDesc,
			Action:       action,
			AddedCount:   tAdded,
			UpdatedCount: tUpdated,
			SkippedCount: tSkipped,
			ErrorCount:   len(rowErrors),
			Stocks:       stockReports,
			Errors:       rowErrors,
			Warnings:     warnings,
		})
	}

	if !dryRun {
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("commit import themes tx: %w", err)
		}
	}
	return report, nil
}
