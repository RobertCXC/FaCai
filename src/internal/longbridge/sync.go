package longbridge

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/RobertCXC/FaCai/src/internal/market"
)

// DynamicReviewGroupName is the Longbridge watchlist group used for theme dynamic review pushes.
const DynamicReviewGroupName = "【动态复盘】"

// ErrUSMarketOnly is returned when syncing or pushing non-US market data to Longbridge.
var ErrUSMarketOnly = errors.New("仅支持美股同步至长桥自选")

// SyncResponse matches Python's LongbridgeSyncResponse JSON contract.
type SyncResponse struct {
	GroupName     string   `json:"group_name"`
	DryRun        bool     `json:"dry_run"`
	Action        string   `json:"action"`
	Count         int      `json:"count"`
	PreviousCount *int     `json:"previous_count"`
	Symbols       []string `json:"symbols"`
	Message       string   `json:"message"`
}

// FailedSymbol records a single security that failed during per-symbol fallback push.
type FailedSymbol struct {
	Symbol string `json:"symbol"`
	Reason string `json:"reason"`
}

// PushThemeResponse matches Python's ThemePushLongbridgeResponse JSON contract.
type PushThemeResponse struct {
	GroupName        string         `json:"group_name"`
	Action           string         `json:"action"`
	SuccessCount     int            `json:"success_count"`
	FailedCount      int            `json:"failed_count"`
	PreviousCount    int            `json:"previous_count"`
	SucceededSymbols []string       `json:"succeeded_symbols"`
	FailedSymbols    []FailedSymbol `json:"failed_symbols"`
	Message          string         `json:"message"`
}

// NormalizeLongbridgeSymbol converts raw US tickers (e.g. "AAPL", "BRK-B", "NASDAQ:BRK-B", "nvda.us")
// into Longbridge format ("AAPL.US", "BRK.B.US", "NVDA.US").
func NormalizeLongbridgeSymbol(raw string) (string, error) {
	tvTicker, _, err := market.NormalizeUSSymbol(raw)
	if err != nil {
		return "", err
	}
	return tvTicker + ".US", nil
}

// SyncRows previews or overwrites a Longbridge watchlist group with normalized US symbols from rows.
func (c *Client) SyncRows(
	ctx context.Context,
	mkt string,
	rows []map[string]any,
	groupName string,
	topN int,
	dryRun bool,
) (*SyncResponse, error) {
	if !strings.EqualFold(strings.TrimSpace(mkt), market.MarketUS) {
		return nil, ErrUSMarketOnly
	}
	groupName = strings.TrimSpace(groupName)
	if groupName == "" {
		return nil, errors.New("目标自选分组名称不能为空")
	}
	if topN < 0 {
		return nil, errors.New("topN 必须大于或等于 0")
	}

	symbols := extractNormalizedSymbols(rows)
	if topN > 0 && len(symbols) > topN {
		symbols = symbols[:topN]
	}

	if dryRun {
		var msg string
		if len(symbols) > 0 {
			msg = fmt.Sprintf("Dry-Run 预览完成：拟同步 %d 只标的至分组「%s」（未修改长桥账户）。", len(symbols), groupName)
		} else {
			msg = fmt.Sprintf("Dry-Run 预览完成：当前无符合条件标的，若真实同步将清空分组「%s」。", groupName)
		}
		return &SyncResponse{
			GroupName:     groupName,
			DryRun:        true,
			Action:        "preview",
			Count:         len(symbols),
			PreviousCount: nil,
			Symbols:       symbols,
			Message:       msg,
		}, nil
	}

	api, err := c.ensureAPI(ctx)
	if err != nil {
		return nil, err
	}

	groups, err := api.WatchedGroups(ctx)
	if err != nil {
		return nil, wrapError(err)
	}
	target := findGroupByName(groups, groupName)

	if target == nil {
		prev := 0
		if len(symbols) == 0 {
			return &SyncResponse{
				GroupName:     groupName,
				DryRun:        false,
				Action:        "noop",
				Count:         0,
				PreviousCount: &prev,
				Symbols:       []string{},
				Message:       fmt.Sprintf("分组「%s」不存在且本次无候选标的，未创建空分组。", groupName),
			}, nil
		}
		gid, err := api.CreateWatchlistGroup(ctx, groupName, symbols)
		if err != nil {
			return nil, wrapError(err)
		}
		return &SyncResponse{
			GroupName:     groupName,
			DryRun:        false,
			Action:        "created",
			Count:         len(symbols),
			PreviousCount: &prev,
			Symbols:       symbols,
			Message:       fmt.Sprintf("已新建分组「%s」(group_id=%d) 并写入 %d 只标的。", groupName, gid, len(symbols)),
		}, nil
	}

	prev := len(target.Securities)
	if len(symbols) == 0 {
		if prev > 0 {
			if err := api.UpdateWatchlistGroup(ctx, target.ID, groupName, []string{}); err != nil {
				return nil, wrapError(err)
			}
			return &SyncResponse{
				GroupName:     groupName,
				DryRun:        false,
				Action:        "cleared",
				Count:         0,
				PreviousCount: &prev,
				Symbols:       []string{},
				Message:       fmt.Sprintf("本次无符合条件标的，已清空分组「%s」原有 %d 只标的。", groupName, prev),
			}, nil
		}
		return &SyncResponse{
			GroupName:     groupName,
			DryRun:        false,
			Action:        "noop",
			Count:         0,
			PreviousCount: &prev,
			Symbols:       []string{},
			Message:       fmt.Sprintf("分组「%s」本身为空，本次无新增标的。", groupName),
		}, nil
	}

	if err := api.UpdateWatchlistGroup(ctx, target.ID, groupName, symbols); err != nil {
		return nil, wrapError(err)
	}
	return &SyncResponse{
		GroupName:     groupName,
		DryRun:        false,
		Action:        "replaced",
		Count:         len(symbols),
		PreviousCount: &prev,
		Symbols:       symbols,
		Message:       fmt.Sprintf("已清空分组「%s」原有 %d 只标的，并写入本次 %d 只标的。", groupName, prev, len(symbols)),
	}, nil
}

// PushThemeToDynamicReview overwrites the 【动态复盘】 watchlist group with symbols
// from a US theme. Fatal errors abort immediately; non-fatal batch errors fall back
// to per-symbol writes so valid tickers succeed and invalid ones are reported.
func (c *Client) PushThemeToDynamicReview(
	ctx context.Context,
	mkt string,
	themeName string,
	symbols []string,
) (*PushThemeResponse, error) {
	if !strings.EqualFold(strings.TrimSpace(mkt), market.MarketUS) {
		return nil, ErrUSMarketOnly
	}
	_ = themeName // Reserved for message context; target group is always DynamicReviewGroupName.

	normalized, preFailed := normalizeAndDedupSymbols(symbols)

	api, err := c.ensureAPI(ctx)
	if err != nil {
		return nil, err
	}

	groups, err := api.WatchedGroups(ctx)
	if err != nil {
		return nil, wrapError(err)
	}
	target := findGroupByName(groups, DynamicReviewGroupName)
	previousCount := 0
	if target != nil {
		previousCount = len(target.Securities)
	}

	if len(normalized) == 0 {
		if target != nil && previousCount > 0 {
			if err := api.UpdateWatchlistGroup(ctx, target.ID, DynamicReviewGroupName, []string{}); err != nil {
				return nil, wrapError(err)
			}
			if len(preFailed) > 0 {
				return buildPushResult(previousCount, []string{}, preFailed, "failed"), nil
			}
			return &PushThemeResponse{
				GroupName:        DynamicReviewGroupName,
				Action:           "cleared",
				SuccessCount:     0,
				FailedCount:      0,
				PreviousCount:    previousCount,
				SucceededSymbols: []string{},
				FailedSymbols:    []FailedSymbol{},
				Message:          fmt.Sprintf("当前主题暂无标的，已清空长桥「%s」原有 %d 只标的。", DynamicReviewGroupName, previousCount),
			}, nil
		}
		if len(preFailed) > 0 {
			return buildPushResult(previousCount, []string{}, preFailed, "failed"), nil
		}
		return &PushThemeResponse{
			GroupName:        DynamicReviewGroupName,
			Action:           "noop",
			SuccessCount:     0,
			FailedCount:      0,
			PreviousCount:    previousCount,
			SucceededSymbols: []string{},
			FailedSymbols:    []FailedSymbol{},
			Message:          fmt.Sprintf("当前主题暂无标的，长桥「%s」分组未作变更。", DynamicReviewGroupName),
		}, nil
	}

	// Attempt batch create/replace first.
	var batchErr error
	if target == nil {
		_, batchErr = api.CreateWatchlistGroup(ctx, DynamicReviewGroupName, normalized)
	} else {
		batchErr = api.UpdateWatchlistGroup(ctx, target.ID, DynamicReviewGroupName, normalized)
	}
	if batchErr == nil {
		action := "replaced"
		msg := fmt.Sprintf("已清空「%s」原有 %d 只标的，并成功推送 %d 只美股标的。", DynamicReviewGroupName, previousCount, len(normalized))
		if target == nil {
			action = "created"
			msg = fmt.Sprintf("已新建长桥「%s」分组并写入 %d 只美股标的。", DynamicReviewGroupName, len(normalized))
		}
		if len(preFailed) > 0 {
			return buildPushResult(previousCount, normalized, preFailed, "partial"), nil
		}
		return &PushThemeResponse{
			GroupName:        DynamicReviewGroupName,
			Action:           action,
			SuccessCount:     len(normalized),
			FailedCount:      0,
			PreviousCount:    previousCount,
			SucceededSymbols: normalized,
			FailedSymbols:    []FailedSymbol{},
			Message:          msg,
		}, nil
	}

	if IsFatalError(batchErr) {
		return nil, wrapError(batchErr)
	}

	// Non-fatal batch failure: fall back to bisecting large lists or per-symbol writes for small lists.
	var (
		succeeded []string
		failed    []FailedSymbol
		fatalErr  error
	)
	if len(normalized) > 8 {
		succeeded, failed, fatalErr = pushSymbolsWithBisect(ctx, api, target, normalized)
	} else {
		succeeded, failed, fatalErr = pushSymbolsIndividually(ctx, api, target, normalized)
	}
	if fatalErr != nil {
		return nil, wrapError(fatalErr)
	}
	if len(preFailed) > 0 {
		failed = append(preFailed, failed...)
	}

	var action string
	switch {
	case len(succeeded) > 0 && len(failed) == 0:
		if target == nil {
			action = "created"
		} else {
			action = "replaced"
		}
	case len(succeeded) > 0:
		action = "partial"
	default:
		action = "failed"
	}
	return buildPushResult(previousCount, succeeded, failed, action), nil
}

func pushSymbolsIndividually(
	ctx context.Context,
	api WatchlistAPI,
	target *WatchlistGroup,
	symbols []string,
) (succeeded []string, failed []FailedSymbol, fatalErr error) {
	succeeded = []string{}
	failed = []FailedSymbol{}

	hasGroup := target != nil
	var groupID int64
	if hasGroup {
		groupID = target.ID
		if len(target.Securities) > 0 {
			if err := api.UpdateWatchlistGroup(ctx, groupID, DynamicReviewGroupName, []string{}); err != nil {
				if IsFatalError(err) {
					return nil, nil, err
				}
			}
		}
	}

	for _, sym := range symbols {
		if !hasGroup {
			gid, err := api.CreateWatchlistGroup(ctx, DynamicReviewGroupName, []string{sym})
			if err != nil {
				if IsFatalError(err) {
					return nil, nil, err
				}
				failed = append(failed, FailedSymbol{Symbol: sym, Reason: errorReason(err)})
				continue
			}
			groupID = gid
			hasGroup = true
			succeeded = append(succeeded, sym)
			continue
		}

		next := make([]string, len(succeeded)+1)
		copy(next, succeeded)
		next[len(succeeded)] = sym
		if err := api.UpdateWatchlistGroup(ctx, groupID, DynamicReviewGroupName, next); err != nil {
			if IsFatalError(err) {
				return nil, nil, err
			}
			failed = append(failed, FailedSymbol{Symbol: sym, Reason: errorReason(err)})
			continue
		}
		succeeded = append(succeeded, sym)
	}
	return succeeded, failed, nil
}

func pushSymbolsWithBisect(
	ctx context.Context,
	api WatchlistAPI,
	target *WatchlistGroup,
	symbols []string,
) (succeeded []string, failed []FailedSymbol, fatalErr error) {
	succeeded = []string{}
	failed = []FailedSymbol{}

	hasGroup := target != nil
	var groupID int64
	if hasGroup {
		groupID = target.ID
	}

	var walk func(chunk []string, skipTry bool) error
	walk = func(chunk []string, skipTry bool) error {
		if len(chunk) == 0 {
			return nil
		}
		if !skipTry {
			candidate := make([]string, len(succeeded)+len(chunk))
			copy(candidate, succeeded)
			copy(candidate[len(succeeded):], chunk)

			var err error
			if !hasGroup {
				var gid int64
				gid, err = api.CreateWatchlistGroup(ctx, DynamicReviewGroupName, candidate)
				if err == nil {
					groupID = gid
					hasGroup = true
				}
			} else {
				err = api.UpdateWatchlistGroup(ctx, groupID, DynamicReviewGroupName, candidate)
			}
			if err == nil {
				succeeded = candidate
				return nil
			}
			if IsFatalError(err) {
				return err
			}
			if len(chunk) == 1 {
				failed = append(failed, FailedSymbol{Symbol: chunk[0], Reason: errorReason(err)})
				return nil
			}
		}

		mid := len(chunk) / 2
		if err := walk(chunk[:mid], false); err != nil {
			return err
		}
		return walk(chunk[mid:], false)
	}

	// Top-level batch call already failed non-fatally; split directly to avoid duplicating it.
	if err := walk(symbols, true); err != nil {
		return nil, nil, err
	}
	if len(succeeded) == 0 && hasGroup && target != nil && len(target.Securities) > 0 {
		if err := api.UpdateWatchlistGroup(ctx, groupID, DynamicReviewGroupName, []string{}); err != nil && IsFatalError(err) {
			return nil, nil, err
		}
	}
	return succeeded, failed, nil
}

func buildPushResult(previousCount int, succeeded []string, failed []FailedSymbol, action string) *PushThemeResponse {
	if succeeded == nil {
		succeeded = []string{}
	}
	if failed == nil {
		failed = []FailedSymbol{}
	}
	failedCodes := make([]string, 0, len(failed))
	for _, f := range failed {
		failedCodes = append(failedCodes, f.Symbol)
	}

	var msg string
	switch action {
	case "created", "replaced":
		msg = fmt.Sprintf("已成功推送 %d 只美股标的至「%s」。", len(succeeded), DynamicReviewGroupName)
	case "partial":
		msg = fmt.Sprintf("部分推送完成：成功 %d 只，失败 %d 只（%s）。",
			len(succeeded), len(failed), strings.Join(failedCodes, ", "))
	default:
		msg = fmt.Sprintf("推送失败：全部 %d 只标的未能写入长桥（%s）。",
			len(failed), strings.Join(failedCodes, ", "))
	}

	return &PushThemeResponse{
		GroupName:        DynamicReviewGroupName,
		Action:           action,
		SuccessCount:     len(succeeded),
		FailedCount:      len(failed),
		PreviousCount:    previousCount,
		SucceededSymbols: succeeded,
		FailedSymbols:    failed,
		Message:          msg,
	}
}

func findGroupByName(groups []WatchlistGroup, name string) *WatchlistGroup {
	for i := range groups {
		if groups[i].Name == name {
			return &groups[i]
		}
	}
	return nil
}

func extractNormalizedSymbols(rows []map[string]any) []string {
	out := []string{}
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		raw := firstNonEmptyString(row["longbridge_symbol"], row["symbol"])
		if raw == "" {
			continue
		}
		norm, err := NormalizeLongbridgeSymbol(raw)
		if err != nil {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return out
}

func normalizeAndDedupSymbols(symbols []string) (normalized []string, failed []FailedSymbol) {
	normalized = []string{}
	failed = []FailedSymbol{}
	seen := make(map[string]struct{}, len(symbols))
	for _, raw := range symbols {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		norm, err := NormalizeLongbridgeSymbol(trimmed)
		if err != nil {
			upper := strings.ToUpper(trimmed)
			if _, dup := seen[upper]; dup {
				continue
			}
			seen[upper] = struct{}{}
			failed = append(failed, FailedSymbol{Symbol: upper, Reason: err.Error()})
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		normalized = append(normalized, norm)
	}
	return normalized, failed
}

func firstNonEmptyString(vals ...any) string {
	for _, v := range vals {
		if s, ok := v.(string); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}
