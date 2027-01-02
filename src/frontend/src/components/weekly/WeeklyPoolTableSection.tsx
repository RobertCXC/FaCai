import React, { useEffect, useId, useMemo, useRef, useState } from 'react';
import {
  Download,
  FileText,
  FolderPlus,
  LineChart,
  Plus,
  RefreshCw,
  Search,
} from 'lucide-react';
import { downloadExportFile } from '../../api/client';
import { usePreserveScroll } from '../../hooks/usePreserveScroll';
import { useTableSelection } from '../../hooks/useTableSelection';
import { SortableTh } from '../common/SortableTh';

export interface WeeklyPoolColumn<TRow, TSortKey extends string> {
  id: string;
  label: React.ReactNode;
  sortKey?: TSortKey;
  align?: 'left' | 'right' | 'center';
  title?: string;
  thClassName?: string;
  renderCell: (row: TRow) => React.ReactNode;
}

export interface WeeklyPoolTableSectionProps<TRow, TSortKey extends string> {
  isActive?: boolean;
  title: string;
  icon?: React.ReactNode;
  subtitle: string;
  badge?: React.ReactNode;
  countLabel?: string;
  accent?: boolean;
  rows: TRow[];
  getCode: (row: TRow) => string;
  getName: (row: TRow) => string;
  matchesSearch: (row: TRow, queryLower: string) => boolean;
  columns: WeeklyPoolColumn<TRow, TSortKey>[];
  defaultSortKey: TSortKey;
  defaultSortAsc?: boolean;
  sortComparator: (a: TRow, b: TRow, sortKey: TSortKey, sortAsc: boolean) => number;
  getInitialSortAsc?: (sortKey: TSortKey) => boolean;
  getSortStatusText?: (sortKey: TSortKey, sortAsc: boolean, count: number) => string;
  tableCaption?: string;
  regionAriaLabel?: string;
  resetKey: number;
  isStatic?: boolean;
  emptyText: string;
  exportUrl: (format: 'csv' | 'codes') => string;
  exportFilename: (format: 'csv' | 'codes') => string;
  headerExtra?: React.ReactNode;
  liveLoading?: boolean;
  liveError?: string | null;
  liveSource?: string;
  liveUpdatedAt?: string;
  liveRefreshIntervalSec?: 0 | 10 | 30 | 60;
  liveRefreshSelectAriaLabel?: string;
  onRefreshLiveQuotes?: () => void;
  onLiveRefreshIntervalChange?: (sec: 0 | 10 | 30 | 60) => void;
  onAddStocksToTheme?: (stocks: { symbol: string; name: string }[]) => void;
  showRowAddToTheme?: boolean;
  actionHeaderLabel?: string;
  onRowClick: (row: TRow, filteredRows: TRow[], index: number) => void;
}

export function WeeklyPoolTableSection<TRow, TSortKey extends string>({
  isActive = true,
  title,
  icon,
  subtitle,
  badge,
  countLabel,
  accent = false,
  rows,
  getCode,
  getName,
  matchesSearch,
  columns,
  defaultSortKey,
  defaultSortAsc = false,
  sortComparator,
  getInitialSortAsc,
  getSortStatusText,
  tableCaption,
  regionAriaLabel,
  resetKey,
  isStatic = false,
  emptyText,
  exportUrl,
  exportFilename,
  headerExtra,
  liveLoading = false,
  liveError = null,
  liveSource = '',
  liveUpdatedAt = '',
  liveRefreshIntervalSec = 0,
  liveRefreshSelectAriaLabel = '实时行情自动刷新间隔',
  onRefreshLiveQuotes,
  onLiveRefreshIntervalChange,
  onAddStocksToTheme,
  showRowAddToTheme = false,
  actionHeaderLabel = '操作',
  onRowClick,
}: WeeklyPoolTableSectionProps<TRow, TSortKey>) {
  const [search, setSearch] = useState('');
  const [sortKey, setSortKey] = useState<TSortKey>(defaultSortKey);
  const [sortAsc, setSortAsc] = useState<boolean>(defaultSortAsc);
  const [sortStatusText, setSortStatusText] = useState('');
  const [exportError, setExportError] = useState<string | null>(null);
  const captionId = useId();
  const tableScrollRef = useRef<HTMLDivElement>(null);
  usePreserveScroll(tableScrollRef, isActive);

  const filteredAndSorted = useMemo(() => {
    const q = search.trim().toLowerCase();
    const filtered = q ? rows.filter((r) => matchesSearch(r, q)) : rows;
    return [...filtered].sort((a, b) => sortComparator(a, b, sortKey, sortAsc));
  }, [rows, search, sortKey, sortAsc, matchesSearch, sortComparator]);

  const {
    selectedCodes,
    setSelectedCodes,
    allSelected,
    toggleOne,
    toggleAll,
    clear: clearSelection,
  } = useTableSelection(filteredAndSorted, getCode);

  useEffect(() => {
    clearSelection();
    setSortStatusText('');
    setExportError(null);
  }, [resetKey, clearSelection]);

  // Prune codes that were atomically moved out of this pool (e.g. Window 2 -> Window 3).
  useEffect(() => {
    setSelectedCodes((prev) => {
      if (prev.size === 0) return prev;
      const valid = new Set(rows.map(getCode));
      let changed = false;
      const next = new Set<string>();
      prev.forEach((c) => {
        if (valid.has(c)) {
          next.add(c);
        } else {
          changed = true;
        }
      });
      return changed ? next : prev;
    });
  }, [rows, getCode, setSelectedCodes]);

  const handleSort = (key: TSortKey) => {
    let nextAsc: boolean;
    if (sortKey === key) {
      nextAsc = !sortAsc;
      setSortAsc(nextAsc);
    } else {
      nextAsc = getInitialSortAsc ? getInitialSortAsc(key) : false;
      setSortKey(key);
      setSortAsc(nextAsc);
    }
    if (getSortStatusText) {
      setSortStatusText(getSortStatusText(key, nextAsc, filteredAndSorted.length));
    }
  };

  const handleExport = async (format: 'csv' | 'codes') => {
    setExportError(null);
    try {
      await downloadExportFile(
        exportUrl(format),
        exportFilename(format),
        format === 'csv',
      );
    } catch (err: unknown) {
      setExportError(err instanceof Error ? err.message : '导出失败');
    }
  };

  const handleBatchAddSelected = () => {
    if (!onAddStocksToTheme) return;
    const chosen = rows
      .filter((r) => selectedCodes.has(getCode(r)))
      .map((r) => ({ symbol: getCode(r), name: getName(r) }))
      .filter((item) => item.symbol);
    if (chosen.length > 0) {
      onAddStocksToTheme(chosen);
    }
  };

  return (
    <section
      className={`bg-surface rounded-xl p-4 space-y-3 border ${
        accent ? 'border-brand/35' : 'border-hairline'
      }`}
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="space-y-1">
          <div className="flex items-center gap-2 flex-wrap">
            {icon}
            <h3 className="text-sm font-semibold text-ink">
              {title}（{countLabel ?? `${rows.length} 只`}）
            </h3>
            {badge}
          </div>
          <p className="text-xs text-ink-muted">
            {subtitle}
            {liveUpdatedAt ? ` · ${liveSource || '实时'}行情更新于 ${liveUpdatedAt}` : ''}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {headerExtra}
          {!isStatic && onRefreshLiveQuotes && (
            <div className="inline-flex items-center gap-1.5">
              <button
                type="button"
                disabled={liveLoading || rows.length === 0}
                onClick={onRefreshLiveQuotes}
                className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand/10 hover:bg-brand/20 border border-brand/30 text-xs font-medium text-brand disabled:opacity-50 transition-colors cursor-pointer"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${liveLoading ? 'animate-spin' : ''}`} />
                {liveLoading ? '行情刷新中...' : '刷新实时行情'}
              </button>
              {onLiveRefreshIntervalChange && (
                <select
                  value={liveRefreshIntervalSec}
                  onChange={(e) =>
                    onLiveRefreshIntervalChange(Number(e.target.value) as 0 | 10 | 30 | 60)
                  }
                  aria-label={liveRefreshSelectAriaLabel}
                  title={liveRefreshSelectAriaLabel}
                  className="h-8 px-2 rounded-lg border border-control bg-canvas text-xs text-ink focus:outline-none focus:border-brand cursor-pointer"
                >
                  <option value={0}>手动</option>
                  <option value={10}>10s</option>
                  <option value={30}>30s</option>
                  <option value={60}>60s</option>
                </select>
              )}
            </div>
          )}

          <div className="relative">
            <Search className="w-3.5 h-3.5 text-ink-muted absolute left-2.5 top-1/2 -translate-y-1/2" />
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="搜索代码 / 名称 / 板块 / 主题"
              className="h-8 pl-8 pr-3 rounded-lg border border-control bg-canvas text-xs text-ink placeholder:text-ink-muted focus:outline-none focus:border-brand w-52"
            />
          </div>

          {!isStatic && onAddStocksToTheme && selectedCodes.size > 0 && (
            <button
              type="button"
              onClick={handleBatchAddSelected}
              className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand hover:bg-brand/90 text-xs font-semibold text-white transition-colors cursor-pointer"
            >
              <FolderPlus className="w-3.5 h-3.5" />
              批量加入主题 ({selectedCodes.size})
            </button>
          )}

          {!isStatic && (
            <>
              <button
                type="button"
                onClick={() => void handleExport('csv')}
                className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
              >
                <Download className="w-3.5 h-3.5" />
                导出 CSV
              </button>
              <button
                type="button"
                onClick={() => void handleExport('codes')}
                className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
              >
                <FileText className="w-3.5 h-3.5" />
                导出代码
              </button>
            </>
          )}
        </div>
      </div>

      {getSortStatusText && (
        <div role="status" aria-live="polite" className="sr-only">
          {sortStatusText}
        </div>
      )}

      {liveError && (
        <div className="px-3 py-2 rounded-lg bg-crimson/10 border border-crimson/30 text-xs text-crimson">
          {liveError}
        </div>
      )}

      {exportError && (
        <div className="px-3 py-2 rounded-lg bg-crimson/10 border border-crimson/30 text-xs text-crimson">
          {exportError}
        </div>
      )}

      {filteredAndSorted.length === 0 ? (
        <div className="py-10 text-center text-xs text-ink-muted border border-dashed border-hairline rounded-lg">
          {rows.length === 0 ? emptyText : '无匹配搜索条件的标的'}
        </div>
      ) : (
        <div
          ref={tableScrollRef}
          tabIndex={0}
          role="region"
          aria-labelledby={tableCaption ? captionId : undefined}
          aria-label={tableCaption ? undefined : regionAriaLabel ?? title}
          className="overflow-x-auto max-h-[540px] overflow-y-auto border border-hairline rounded-lg"
        >
          <table className="w-full text-xs text-left border-collapse">
            {tableCaption && (
              <caption id={captionId} className="sr-only">
                {tableCaption}
              </caption>
            )}
            <thead className="sticky top-0 z-10 bg-canvas border-b border-hairline text-ink-secondary">
              <tr className="whitespace-nowrap">
                {!isStatic && onAddStocksToTheme && (
                  <th scope="col" className="py-2 px-2.5 w-8">
                    <input
                      type="checkbox"
                      checked={allSelected}
                      onChange={toggleAll}
                      title={`全选${title}`}
                      aria-label={`全选${title}`}
                      className="rounded border-control accent-brand cursor-pointer"
                    />
                  </th>
                )}
                {columns.map((col) =>
                  col.sortKey ? (
                    <SortableTh
                      key={col.id}
                      label={col.label}
                      sortKey={col.sortKey}
                      currentKey={sortKey}
                      asc={sortAsc}
                      onSort={handleSort}
                      align={col.align}
                      title={col.title}
                      showIdleIcon={false}
                      className={col.thClassName ?? 'py-2 px-2.5 font-medium'}
                    />
                  ) : (
                    <th
                      key={col.id}
                      scope="col"
                      className={col.thClassName ?? 'py-2 px-2.5 font-medium'}
                    >
                      {col.label}
                    </th>
                  ),
                )}
                <th scope="col" className="py-2 px-2.5 font-medium text-center">
                  {actionHeaderLabel}
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-hairline">
              {filteredAndSorted.map((row, rowIdx) => {
                const code = getCode(row);
                const name = getName(row);
                const checked = selectedCodes.has(code);
                return (
                  <tr
                    key={code}
                    onClick={() => onRowClick(row, filteredAndSorted, rowIdx)}
                    className={`transition-colors cursor-pointer ${
                      checked ? 'bg-brand/10 hover:bg-brand/15' : 'hover:bg-row-hover'
                    }`}
                  >
                    {!isStatic && onAddStocksToTheme && (
                      <td className="py-2 px-2.5" onClick={(e) => e.stopPropagation()}>
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={() => toggleOne(code)}
                          aria-label={`选择 ${code} ${name}`}
                          className="rounded border-control accent-brand cursor-pointer"
                        />
                      </td>
                    )}
                    {columns.map((col) => (
                      <React.Fragment key={col.id}>{col.renderCell(row)}</React.Fragment>
                    ))}
                    <td className="py-2 px-2.5 text-center whitespace-nowrap">
                      <div className="inline-flex items-center gap-1">
                        {!isStatic && showRowAddToTheme && onAddStocksToTheme && (
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation();
                              onAddStocksToTheme([{ symbol: code, name }]);
                            }}
                            title="加入细分主题"
                            className="inline-flex items-center gap-0.5 px-2 py-1 rounded-md bg-surface hover:bg-brand/10 text-[11px] font-medium text-ink-secondary hover:text-brand border border-control hover:border-brand/30 transition-colors cursor-pointer"
                          >
                            <Plus className="w-3 h-3" />
                            主题
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation();
                            onRowClick(row, filteredAndSorted, rowIdx);
                          }}
                          title="查看 K 线"
                          className="inline-flex items-center justify-center w-7 h-7 rounded-md hover:bg-brand/10 text-ink-muted hover:text-brand transition-colors cursor-pointer"
                        >
                          <LineChart className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
