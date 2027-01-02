import React, { useEffect, useMemo, useState } from 'react';
import {
  CandlestickChart,
  Download,
  FileText,
  FolderPlus,
  Plus,
  Search,
  Send,
} from 'lucide-react';
import { useTableSelection } from '../../hooks/useTableSelection';
import { PATTERN_BADGE_CLASSES } from '../../styles/tokens';
import type {
  ColorScheme,
  MarketType,
} from '../../types/common';
import {
  FALLBACK_STRATEGIES,
  getStrategyShortName,
  type ResonanceStockRow,
  type StockRow,
  type StrategyInfo,
} from '../../types/screener';
import { getMoveDirectionColors } from '../../utils/colorScheme';
import { getStockCode } from '../../utils/stockCode';
import { AppearanceBadge } from '../AppearanceBadge';
import { SortableTh } from '../common/SortableTh';
import {
  StockThemeCell,
  compareStockTaxonomy,
  matchesStockTaxonomy,
} from '../StockThemeCell';

export type ScreenerSortKey =
  | 'taxonomy'
  | 'match_count'
  | 'days_30d'
  | 'close'
  | 'change_pct'
  | 'setup_score'
  | 'chart_quality_score'
  | 'rs_score'
  | 'aligned_days'
  | 'pct_from_52w_high'
  | 'relative_volume_10d'
  | 'market_cap'
  | 'dist_sma10_pct';

type AppearanceFilter = 'ALL' | 'FIRST' | '2' | '3' | '5';

export interface ScreenerStockTableProps<TRow extends StockRow> {
  resetKey: string | number;
  rows: TRow[];
  market: MarketType;
  colorScheme: ColorScheme;
  strategies?: StrategyInfo[];
  staticMode?: boolean;
  defaultSortKey: ScreenerSortKey;
  showMatchColumn?: boolean;
  showSetupScore?: boolean;
  showChartQuality?: boolean;
  showRsScore?: boolean;
  showAlignedDays?: boolean;
  showPctFrom52wHigh?: boolean;
  multiPatternTags?: boolean;
  customFilter?: (row: TRow) => boolean;
  tieBreaker?: (a: TRow, b: TRow, sortKey: ScreenerSortKey) => number;
  filterPills?: React.ReactNode;
  toolbarSubRow?: React.ReactNode;
  exportCsvLabel?: string;
  emptyText?: string;
  onExportDynamic?: (format: 'csv' | 'codes') => Promise<void>;
  onExportStaticCsv?: () => void;
  onExportStaticCodes?: () => void;
  onOpenLongbridgeSync?: () => void;
  onSelectStock: (stock: StockRow, list?: StockRow[], index?: number) => void;
  onInspectAppearance?: (stock: StockRow) => void;
  onAddStocksToTheme?: (stocks: { symbol: string; name: string }[]) => void;
}

export function ScreenerStockTable<TRow extends StockRow>({
  resetKey,
  rows,
  market,
  colorScheme,
  strategies = FALLBACK_STRATEGIES,
  staticMode = false,
  defaultSortKey,
  showMatchColumn = false,
  showSetupScore = false,
  showChartQuality = false,
  showRsScore = false,
  showAlignedDays = false,
  showPctFrom52wHigh = false,
  multiPatternTags = false,
  customFilter,
  tieBreaker,
  filterPills,
  toolbarSubRow,
  exportCsvLabel = '导出 CSV',
  emptyText = '没有符合当前过滤条件的标的',
  onExportDynamic,
  onExportStaticCsv,
  onExportStaticCodes,
  onOpenLongbridgeSync,
  onSelectStock,
  onInspectAppearance,
  onAddStocksToTheme,
}: ScreenerStockTableProps<TRow>) {
  const [search, setSearch] = useState('');
  const [selectedBoard, setSelectedBoard] = useState<string>('ALL');
  const [appearanceFilter, setAppearanceFilter] = useState<AppearanceFilter>('ALL');
  const [sortKey, setSortKey] = useState<ScreenerSortKey>(defaultSortKey);
  const [sortAsc, setSortAsc] = useState(false);
  const [exportError, setExportError] = useState<string | null>(null);

  const isAshare = market === 'ashare';
  const { upText: upColor, downText: downColor } = getMoveDirectionColors(colorScheme);

  const boards = useMemo(() => {
    const set = new Set<string>();
    for (const r of rows) {
      const b = isAshare ? r.board : r.exchange;
      if (b) set.add(String(b));
    }
    return Array.from(set);
  }, [rows, isAshare]);

  const filteredRows = useMemo(() => {
    const kw = search.trim().toLowerCase();
    const list = rows.filter((row) => {
      if (customFilter && !customFilter(row)) return false;
      const boardVal = String((isAshare ? row.board : row.exchange) || '');
      if (selectedBoard !== 'ALL' && boardVal !== selectedBoard) return false;
      if (appearanceFilter !== 'ALL') {
        const days = row.appearance_30d?.days_30d ?? 0;
        if (appearanceFilter === 'FIRST' && days !== 1) return false;
        if (appearanceFilter === '2' && days < 2) return false;
        if (appearanceFilter === '3' && days < 3) return false;
        if (appearanceFilter === '5' && days < 5) return false;
      }
      if (kw) {
        const code = getStockCode(row).toLowerCase();
        const name = String(row.name || '').toLowerCase();
        if (!code.includes(kw) && !name.includes(kw) && !matchesStockTaxonomy(row, kw)) {
          return false;
        }
      }
      return true;
    });

    const getVal = (row: TRow, key: ScreenerSortKey): number => {
      if (key === 'days_30d') {
        return row.appearance_30d?.days_30d ?? -1;
      }
      if (key === 'market_cap') {
        const v = isAshare ? row.market_cap_yi : row.market_cap_b;
        return typeof v === 'number' ? v : -1e9;
      }
      if (key === 'match_count') {
        const mc = (row as Partial<ResonanceStockRow>).match_count;
        return typeof mc === 'number' ? mc : -1e9;
      }
      const v = row[key];
      return typeof v === 'number' ? v : -1e9;
    };

    return [...list].sort((a, b) => {
      if (sortKey === 'taxonomy') {
        const cmp = compareStockTaxonomy(a, b, sortAsc);
        if (cmp !== 0) return cmp;
        return tieBreaker ? tieBreaker(a, b, sortKey) : 0;
      }
      const diff = getVal(a, sortKey) - getVal(b, sortKey);
      if (diff !== 0) return sortAsc ? diff : -diff;
      return tieBreaker ? tieBreaker(a, b, sortKey) : 0;
    });
  }, [
    rows,
    customFilter,
    search,
    selectedBoard,
    appearanceFilter,
    sortKey,
    sortAsc,
    isAshare,
    tieBreaker,
  ]);

  const {
    selectedCodes,
    allSelected: allFilteredSelected,
    toggleOne: toggleSelectCode,
    toggleAll: toggleSelectAllFiltered,
    clear: clearSelection,
  } = useTableSelection(filteredRows, getStockCode);

  useEffect(() => {
    clearSelection();
    setSelectedBoard('ALL');
    setAppearanceFilter('ALL');
    setSearch('');
    setSortKey(defaultSortKey);
    setSortAsc(false);
    setExportError(null);
  }, [resetKey, defaultSortKey, clearSelection]);

  const handleDynamicExport = async (format: 'csv' | 'codes') => {
    if (!onExportDynamic) return;
    setExportError(null);
    try {
      await onExportDynamic(format);
    } catch (err: unknown) {
      setExportError(err instanceof Error ? err.message : '导出失败');
    }
  };

  const handleBatchAddSelected = () => {
    const chosen = rows
      .filter((r) => selectedCodes.has(getStockCode(r)))
      .map((r) => ({
        symbol: getStockCode(r),
        name: String(r.name || ''),
      }))
      .filter((item) => item.symbol);
    if (chosen.length > 0 && onAddStocksToTheme) {
      onAddStocksToTheme(chosen);
    }
  };

  const toggleSort = (key: ScreenerSortKey) => {
    if (sortKey === key) {
      setSortAsc((v) => !v);
    } else {
      setSortKey(key);
      setSortAsc(key === 'taxonomy');
    }
  };

  const colSpan =
    11 +
    (!staticMode ? 1 : 0) +
    (showMatchColumn ? 1 : 0) +
    (showSetupScore ? 1 : 0) +
    (showChartQuality ? 1 : 0) +
    (showRsScore ? 1 : 0) +
    (showAlignedDays ? 1 : 0) +
    (showPctFrom52wHigh ? 1 : 0);

  return (
    <section className="rounded-xl bg-surface shadow-card overflow-hidden">
      {/* Toolbar */}
      <div
        className={`px-4 py-3.5 border-b border-hairline ${
          toolbarSubRow ? 'space-y-2.5' : 'flex flex-wrap items-center justify-between gap-2.5'
        }`}
      >
        <div
          className={
            toolbarSubRow
              ? 'flex flex-wrap items-center justify-between gap-2.5'
              : 'contents'
          }
        >
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative">
              <Search className="w-3.5 h-3.5 text-ink-muted absolute left-2.5 top-1/2 -translate-y-1/2" />
              <input
                type="text"
                placeholder="搜索代码、名称或行业主题..."
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                className="h-8 pl-8 pr-3 w-52 rounded-lg bg-surface border border-control text-xs text-ink placeholder:text-ink-muted focus:border-brand focus:outline-none"
              />
            </div>

            {boards.length > 0 && (
              <select
                value={selectedBoard}
                onChange={(e) => setSelectedBoard(e.target.value)}
                className="h-8 rounded-lg bg-surface border border-control px-2.5 text-xs text-ink focus:border-brand focus:outline-none cursor-pointer"
              >
                <option value="ALL">全部{isAshare ? '板块' : '交易所'}</option>
                {boards.map((b) => (
                  <option key={b} value={b}>
                    {b}
                  </option>
                ))}
              </select>
            )}

            <select
              value={appearanceFilter}
              onChange={(e) => setAppearanceFilter(e.target.value as AppearanceFilter)}
              title="按近 30 天去重上榜天数筛选"
              aria-label="按近30天上榜天数筛选"
              className="h-8 rounded-lg bg-surface border border-control px-2.5 text-xs text-ink focus:border-brand focus:outline-none cursor-pointer"
            >
              <option value="ALL">30日频次：不限</option>
              <option value="2">复现 &ge; 2 天</option>
              <option value="3">常驻 &ge; 3 天</option>
              <option value="5">高频 &ge; 5 天</option>
              <option value="FIRST">仅首次上榜</option>
            </select>

            {filterPills}
          </div>

          {/* Right Actions */}
          <div className="flex flex-wrap items-center gap-2">
            {!staticMode && selectedCodes.size > 0 && onAddStocksToTheme && (
              <button
                type="button"
                onClick={handleBatchAddSelected}
                className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-xs font-semibold bg-brand hover:bg-brand-hover text-white transition-colors cursor-pointer"
              >
                <FolderPlus className="w-3.5 h-3.5" />
                批量加入主题 ({selectedCodes.size})
              </button>
            )}

            {staticMode ? (
              <>
                {onExportStaticCsv && (
                  <button
                    type="button"
                    onClick={onExportStaticCsv}
                    className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-xs font-medium bg-surface hover:bg-row-hover text-ink-secondary hover:text-ink border border-control transition-colors cursor-pointer"
                  >
                    <Download className="w-3.5 h-3.5" />
                    {exportCsvLabel}
                  </button>
                )}
                {onExportStaticCodes && (
                  <button
                    type="button"
                    onClick={onExportStaticCodes}
                    className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-xs font-medium bg-surface hover:bg-row-hover text-ink-secondary hover:text-ink border border-control transition-colors cursor-pointer"
                  >
                    <FileText className="w-3.5 h-3.5" />
                    导出代码
                  </button>
                )}
              </>
            ) : (
              <>
                {onExportDynamic && (
                  <>
                    <button
                      type="button"
                      onClick={() => void handleDynamicExport('csv')}
                      className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-xs font-medium bg-surface hover:bg-row-hover text-ink-secondary hover:text-ink border border-control transition-colors cursor-pointer"
                    >
                      <Download className="w-3.5 h-3.5" />
                      {exportCsvLabel}
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleDynamicExport('codes')}
                      className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-xs font-medium bg-surface hover:bg-row-hover text-ink-secondary hover:text-ink border border-control transition-colors cursor-pointer"
                    >
                      <FileText className="w-3.5 h-3.5" />
                      导出代码
                    </button>
                  </>
                )}

                {market === 'us' && onOpenLongbridgeSync && (
                  <button
                    type="button"
                    onClick={onOpenLongbridgeSync}
                    className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-xs font-semibold bg-brand-tint hover:bg-brand hover:text-white text-brand transition-colors cursor-pointer"
                  >
                    <Send className="w-3.5 h-3.5" />
                    同步到长桥自选
                  </button>
                )}
              </>
            )}
          </div>
        </div>

        {toolbarSubRow}

        {exportError && toolbarSubRow && (
          <div className="rounded-lg bg-crimson-bg px-3 py-1.5 text-xs text-crimson">
            {exportError}
          </div>
        )}
      </div>

      {exportError && !toolbarSubRow && (
        <div className="px-4 py-2 bg-crimson-bg text-xs text-crimson border-b border-hairline">
          {exportError}
        </div>
      )}

      {/* Data Table */}
      <div className="overflow-x-auto max-h-[65vh]">
        <table className="w-full text-left border-collapse">
          <thead className="sticky top-0 z-10 bg-[#F9FAFB]">
            <tr className="border-b border-hairline text-[11px] font-semibold text-ink-secondary whitespace-nowrap">
              {!staticMode && (
                <th scope="col" className="py-3 px-3.5 w-8">
                  <input
                    type="checkbox"
                    checked={allFilteredSelected}
                    onChange={toggleSelectAllFiltered}
                    title="全选当前列表"
                    aria-label="全选当前列表"
                    className="rounded border-control accent-brand cursor-pointer"
                  />
                </th>
              )}
              <th scope="col" className="py-3 px-3.5">
                #
              </th>
              <th scope="col" className="py-3 px-3.5">
                代码 / 名称
              </th>
              {showMatchColumn && (
                <SortableTh
                  label="命中策略"
                  sortKey="match_count"
                  currentKey={sortKey}
                  asc={sortAsc}
                  onSort={toggleSort}
                />
              )}
              <SortableTh
                label="30日出现"
                sortKey="days_30d"
                currentKey={sortKey}
                asc={sortAsc}
                onSort={toggleSort}
                align="right"
                title="近 30 天内出现在选股结果中的去重交易日数（越高频通常越可靠）"
              />
              <th scope="col" className="py-3 px-3.5">
                {isAshare ? '板块' : '交易所'}
              </th>
              <SortableTh
                label="行业 / 主题"
                sortKey="taxonomy"
                currentKey={sortKey}
                asc={sortAsc}
                onSort={toggleSort}
                title="按行业与主题中文拼音排序（无行业/主题排在最后）"
              />
              <SortableTh
                label="收盘价"
                sortKey="close"
                currentKey={sortKey}
                asc={sortAsc}
                onSort={toggleSort}
                align="right"
              />
              <SortableTh
                label="涨跌幅"
                sortKey="change_pct"
                currentKey={sortKey}
                asc={sortAsc}
                onSort={toggleSort}
                align="right"
              />
              {showSetupScore && (
                <SortableTh
                  label="形态评分"
                  sortKey="setup_score"
                  currentKey={sortKey}
                  asc={sortAsc}
                  onSort={toggleSort}
                  align="right"
                />
              )}
              {showChartQuality && (
                <SortableTh
                  label="画质"
                  sortKey="chart_quality_score"
                  currentKey={sortKey}
                  asc={sortAsc}
                  onSort={toggleSort}
                  align="right"
                />
              )}
              {showRsScore && (
                <SortableTh
                  label="RS评分"
                  sortKey="rs_score"
                  currentKey={sortKey}
                  asc={sortAsc}
                  onSort={toggleSort}
                  align="right"
                />
              )}
              {showAlignedDays && (
                <SortableTh
                  label="齐头天数"
                  sortKey="aligned_days"
                  currentKey={sortKey}
                  asc={sortAsc}
                  onSort={toggleSort}
                  align="right"
                />
              )}
              {showPctFrom52wHigh && (
                <SortableTh
                  label="距52周高"
                  sortKey="pct_from_52w_high"
                  currentKey={sortKey}
                  asc={sortAsc}
                  onSort={toggleSort}
                  align="right"
                />
              )}
              <SortableTh
                label="10日量比"
                sortKey="relative_volume_10d"
                currentKey={sortKey}
                asc={sortAsc}
                onSort={toggleSort}
                align="right"
              />
              <SortableTh
                label="偏离MA10"
                sortKey="dist_sma10_pct"
                currentKey={sortKey}
                asc={sortAsc}
                onSort={toggleSort}
                align="right"
              />
              <SortableTh
                label={`市值(${isAshare ? '亿' : 'B'})`}
                sortKey="market_cap"
                currentKey={sortKey}
                asc={sortAsc}
                onSort={toggleSort}
                align="right"
              />
              <th scope="col" className="py-3 px-3.5">
                形态标签
              </th>
              <th scope="col" className="py-3 px-3.5 text-center">
                操作
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-[#F1F3F5] text-xs bg-surface">
            {filteredRows.length === 0 ? (
              <tr>
                <td colSpan={colSpan} className="py-12 text-center text-ink-muted">
                  {emptyText}
                </td>
              </tr>
            ) : (
              filteredRows.map((row, idx) => {
                const code = getStockCode(row);
                const chg = Number(row.change_pct ?? 0);
                const chgClass = chg > 0 ? upColor : chg < 0 ? downColor : 'text-ink-secondary';
                const mcap = isAshare ? row.market_cap_yi : row.market_cap_b;
                const checked = selectedCodes.has(code);
                const resonance = showMatchColumn ? (row as Partial<ResonanceStockRow>) : null;
                const isResonant = (resonance?.match_count ?? 0) >= 2;
                const tags = multiPatternTags
                  ? resonance?.pattern_tags && resonance.pattern_tags.length > 0
                    ? resonance.pattern_tags
                    : row.pattern_tag
                      ? [row.pattern_tag]
                      : []
                  : [];
                const singleBadgeClass =
                  PATTERN_BADGE_CLASSES[row.pattern_tag] || 'bg-subtle text-ink-secondary';

                return (
                  <tr
                    key={`${code}-${idx}`}
                    onClick={() => onSelectStock(row, filteredRows, idx)}
                    className={`cursor-pointer transition-colors ${
                      checked ? 'bg-brand-tint/50 hover:bg-brand-tint/70' : 'hover:bg-row-hover'
                    }`}
                  >
                    {!staticMode && (
                      <td className="py-3 px-3.5" onClick={(e) => e.stopPropagation()}>
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={() => toggleSelectCode(code)}
                          aria-label={`选择 ${code} ${row.name}`}
                          className="rounded border-control accent-brand cursor-pointer"
                        />
                      </td>
                    )}
                    <td className="py-3 px-3.5 font-mono tabular-nums text-ink-muted">
                      {idx + 1}
                    </td>
                    <td className="py-3 px-3.5">
                      <div className="font-mono font-semibold text-ink leading-tight">{code}</div>
                      <div className="text-[11px] text-ink-secondary truncate max-w-[140px] leading-tight mt-0.5">
                        {row.name}
                      </div>
                    </td>
                    {showMatchColumn && resonance && (
                      <td className="py-3 px-3.5">
                        <div className="flex flex-wrap items-center gap-1">
                          <span
                            className={`inline-flex items-center px-1.5 py-0.5 rounded-md text-[10px] font-mono font-semibold tabular-nums ${
                              isResonant
                                ? 'bg-emerald-bg text-emerald'
                                : 'bg-subtle text-ink-secondary'
                            }`}
                          >
                            {resonance.match_count}/{resonance.total_strategies}
                          </span>
                          {(resonance.matched_strategies ?? []).map((sid) => (
                            <span
                              key={sid}
                              className="inline-flex items-center px-1.5 py-0.5 rounded-md text-[10px] font-medium bg-subtle text-ink"
                            >
                              {getStrategyShortName(sid, strategies)}
                            </span>
                          ))}
                        </div>
                      </td>
                    )}
                    <td className="py-3 px-3.5 text-right">
                      <AppearanceBadge
                        stats={row.appearance_30d}
                        onClick={
                          onInspectAppearance ? () => onInspectAppearance(row) : undefined
                        }
                      />
                    </td>
                    <td className="py-3 px-3.5 text-ink-secondary whitespace-nowrap">
                      {String((isAshare ? row.board : row.exchange) || '—')}
                    </td>
                    <td className="py-3 px-3.5">
                      <StockThemeCell row={row} />
                    </td>
                    <td className="py-3 px-3.5 text-right font-mono font-semibold tabular-nums text-ink">
                      {typeof row.close === 'number' ? row.close.toFixed(2) : '—'}
                    </td>
                    <td className={`py-3 px-3.5 text-right font-mono font-medium tabular-nums ${chgClass}`}>
                      {chg > 0 ? `+${chg.toFixed(2)}%` : `${chg.toFixed(2)}%`}
                    </td>
                    {showSetupScore && (
                      <td className="py-3 px-3.5 text-right font-mono font-semibold tabular-nums text-brand">
                        {typeof row.setup_score === 'number' ? row.setup_score.toFixed(1) : '—'}
                      </td>
                    )}
                    {showChartQuality && (
                      <td
                        className={`py-3 px-3.5 text-right font-mono tabular-nums ${
                          typeof row.chart_quality_score === 'number'
                            ? row.chart_quality_score >= 78
                              ? 'text-emerald font-medium'
                              : row.chart_quality_score >= 60
                                ? 'text-ink-secondary'
                                : 'text-ochre'
                            : 'text-ink-muted'
                        }`}
                        title={
                          typeof row.overhead_supply_pct === 'number'
                            ? `上方套牢占比 ${row.overhead_supply_pct.toFixed(0)}%`
                            : undefined
                        }
                      >
                        {typeof row.chart_quality_score === 'number'
                          ? row.chart_quality_score.toFixed(0)
                          : '—'}
                      </td>
                    )}
                    {showRsScore && (
                      <td className="py-3 px-3.5 text-right font-mono font-medium tabular-nums text-ink">
                        {typeof row.rs_score === 'number' ? row.rs_score.toFixed(1) : '—'}
                      </td>
                    )}
                    {showAlignedDays && (
                      <td className="py-3 px-3.5 text-right font-mono tabular-nums text-ink-secondary">
                        {typeof row.aligned_days === 'number' ? `${row.aligned_days}日` : '—'}
                      </td>
                    )}
                    {showPctFrom52wHigh && (
                      <td className="py-3 px-3.5 text-right font-mono tabular-nums text-ink-secondary">
                        {typeof row.pct_from_52w_high === 'number'
                          ? `${row.pct_from_52w_high.toFixed(1)}%`
                          : '—'}
                      </td>
                    )}
                    <td className="py-3 px-3.5 text-right font-mono tabular-nums text-ink">
                      {typeof row.relative_volume_10d === 'number'
                        ? row.relative_volume_10d.toFixed(2)
                        : '—'}
                    </td>
                    <td className="py-3 px-3.5 text-right font-mono tabular-nums text-ink-secondary">
                      {typeof row.dist_sma10_pct === 'number'
                        ? `${row.dist_sma10_pct > 0 ? '+' : ''}${row.dist_sma10_pct.toFixed(2)}%`
                        : '—'}
                    </td>
                    <td className="py-3 px-3.5 text-right font-mono tabular-nums text-ink-secondary">
                      {typeof mcap === 'number' ? mcap.toFixed(1) : '—'}
                    </td>
                    <td className="py-3 px-3.5">
                      {multiPatternTags ? (
                        <div className="flex flex-wrap gap-1">
                          {tags.length > 0 ? (
                            tags.map((tag) => {
                              const badgeClass =
                                PATTERN_BADGE_CLASSES[tag] || 'bg-subtle text-ink-secondary';
                              return (
                                <span
                                  key={tag}
                                  className={`inline-flex items-center px-2 py-0.5 rounded-full text-[11px] font-medium whitespace-nowrap ${badgeClass}`}
                                >
                                  {tag}
                                </span>
                              );
                            })
                          ) : (
                            <span className="text-ink-muted">—</span>
                          )}
                        </div>
                      ) : (
                        <div className="flex flex-col gap-0.5">
                          {row.pattern_tag ? (
                            <span
                              className={`inline-flex items-center self-start whitespace-nowrap px-2.5 py-0.5 rounded-full text-[11px] font-medium ${singleBadgeClass}`}
                            >
                              {row.pattern_tag}
                            </span>
                          ) : (
                            <span className="text-ink-muted">—</span>
                          )}
                          {row.setup_detail && (
                            <span
                              className="text-[10px] text-ink-muted truncate max-w-[240px]"
                              title={String(row.setup_detail)}
                            >
                              {String(row.setup_detail)}
                            </span>
                          )}
                        </div>
                      )}
                    </td>
                    <td className="py-3 px-3.5 text-center whitespace-nowrap">
                      <div className="inline-flex items-center gap-1.5">
                        {!staticMode && onAddStocksToTheme && (
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation();
                              onAddStocksToTheme([{ symbol: code, name: String(row.name || code) }]);
                            }}
                            className="inline-flex items-center gap-0.5 px-2.5 py-1 rounded-lg bg-surface hover:bg-brand-tint text-[11px] font-medium text-ink-secondary hover:text-brand border border-control hover:border-brand-border transition-colors cursor-pointer"
                            title="加入细分主题"
                          >
                            <Plus className="w-3 h-3" />
                            主题
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation();
                            onSelectStock(row, filteredRows, idx);
                          }}
                          className="p-1.5 rounded-lg bg-surface hover:bg-brand-tint text-ink-secondary hover:text-brand border border-control hover:border-brand-border transition-colors cursor-pointer"
                          title="查看交互式 K 线与多均线"
                          aria-label={`查看 ${code} K线`}
                        >
                          <CandlestickChart className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </div>
    </section>
  );
}
