import { useEffect, useMemo, useRef, useState } from 'react';
import {
  ChevronDown,
  ChevronUp,
  Download,
  FileText,
  FolderPlus,
  Layers,
  LineChart,
  Lock,
  Plus,
  Search,
} from 'lucide-react';
import { downloadExportFile } from '../../api/client';
import { usePreserveScroll } from '../../hooks/usePreserveScroll';
import { useTableSelection } from '../../hooks/useTableSelection';
import type { ColorScheme } from '../../types/screener';
import { getPriceChangeTextClass } from '../../utils/colorScheme';
import { formatAmountYuan, formatPct } from '../../utils/format';
import { SortableTh } from '../common/SortableTh';
import {
  StockThemeCell,
  compareStockTaxonomy,
  matchesStockTaxonomy,
} from '../StockThemeCell';

export interface MondayCandidateBaseRow {
  code: string;
  symbol: string;
  name: string;
  board: string;
  industry?: string | null;
  core_themes?: string[] | null;
  user_themes?: string[] | null;
  mon_amount_rank: number;
  mon_amount: number;
  mon_close: number;
  mon_change_pct: number | null;
  mon_high: number;
  prev_high: number;
  high_diff_pct?: number | null;
  tue_amount?: number | null;
  mcap_yi?: number | null;
}

type CandidateSortKey =
  | 'taxonomy'
  | 'mon_amount_rank'
  | 'mon_amount'
  | 'mon_close'
  | 'mon_change_pct'
  | 'mon_high'
  | 'prev_high'
  | 'high_diff_pct'
  | 'tue_amount'
  | 'mcap_yi';

const PAGE_SIZE = 100;

interface MondayCandidatePoolSectionProps<TRow extends MondayCandidateBaseRow> {
  isActive?: boolean;
  mode: 'tuesday' | 'wednesday';
  runId: number;
  rows: TRow[];
  badgeText?: string;
  subtitle?: string;
  colorScheme: ColorScheme;
  isStatic?: boolean;
  emptyText?: string;
  exportUrl: (format: 'csv' | 'codes') => string;
  exportFilename: (format: 'csv' | 'codes') => string;
  onAddStocksToTheme?: (stocks: { symbol: string; name: string }[]) => void;
  onRowClick: (row: TRow, allFilteredOrPagedRows: TRow[], index: number) => void;
}

export function MondayCandidatePoolSection<TRow extends MondayCandidateBaseRow>({
  isActive = true,
  mode,
  runId,
  rows,
  badgeText,
  subtitle,
  colorScheme,
  isStatic = false,
  emptyText = '暂无符合条件的候选标的',
  exportUrl,
  exportFilename,
  onAddStocksToTheme,
  onRowClick,
}: MondayCandidatePoolSectionProps<TRow>) {
  const [open, setOpen] = useState(true);
  const [search, setSearch] = useState('');
  const [sortKey, setSortKey] = useState<CandidateSortKey>('mon_amount_rank');
  const [sortAsc, setSortAsc] = useState(true);
  const [page, setPage] = useState(1);
  const [exportError, setExportError] = useState<string | null>(null);
  const tableScrollRef = useRef<HTMLDivElement>(null);
  usePreserveScroll(tableScrollRef, isActive && open);

  const filteredCandidates = useMemo(() => {
    const q = search.trim().toLowerCase();
    const list = q
      ? rows.filter(
          (r) =>
            r.code.toLowerCase().includes(q) ||
            r.name.toLowerCase().includes(q) ||
            r.board.toLowerCase().includes(q) ||
            matchesStockTaxonomy(r, q),
        )
      : rows;

    return [...list].sort((a, b) => {
      if (sortKey === 'taxonomy') {
        const cmp = compareStockTaxonomy(a, b, sortAsc);
        if (cmp !== 0) return cmp;
        return a.mon_amount_rank - b.mon_amount_rank;
      }
      const va = a[sortKey];
      const vb = b[sortKey];
      if (va == null && vb == null) return 0;
      if (va == null) return 1;
      if (vb == null) return -1;
      const diff = Number(va) - Number(vb);
      return sortAsc ? diff : -diff;
    });
  }, [rows, search, sortKey, sortAsc]);

  const totalPages = Math.max(1, Math.ceil(filteredCandidates.length / PAGE_SIZE));
  const safePage = Math.min(page, totalPages);
  const pagedCandidates = useMemo(() => {
    const start = (safePage - 1) * PAGE_SIZE;
    return filteredCandidates.slice(start, start + PAGE_SIZE);
  }, [filteredCandidates, safePage]);

  const {
    selectedCodes,
    allSelected,
    toggleOne,
    toggleAll,
    clear: clearSelection,
  } = useTableSelection(pagedCandidates, (r) => r.code);

  useEffect(() => {
    setPage(1);
    clearSelection();
    setExportError(null);
  }, [runId, clearSelection]);

  const handleSort = (key: CandidateSortKey) => {
    if (sortKey === key) {
      setSortAsc((p) => !p);
    } else {
      setSortKey(key);
      setSortAsc(key === 'mon_amount_rank' || key === 'taxonomy');
    }
    setPage(1);
  };

  const handleExport = async (format: 'csv' | 'codes') => {
    setExportError(null);
    try {
      await downloadExportFile(exportUrl(format), exportFilename(format), format === 'csv');
    } catch (err: unknown) {
      setExportError(err instanceof Error ? err.message : '导出失败');
    }
  };

  const handleBatchAdd = () => {
    if (!onAddStocksToTheme) return;
    const chosen = rows
      .filter((r) => selectedCodes.has(r.code))
      .map((r) => ({ symbol: r.code, name: r.name }));
    if (chosen.length > 0) {
      onAddStocksToTheme(chosen);
    }
  };

  const isTuesdayMode = mode === 'tuesday';

  return (
    <section className="bg-surface border border-hairline rounded-xl p-4 space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        {isTuesdayMode ? (
          <div className="space-y-0.5">
            <div className="flex items-center gap-2 flex-wrap">
              <h3 className="text-sm font-semibold text-ink flex items-center gap-1.5">
                <Lock className="w-3.5 h-3.5 text-ink-secondary" />
                窗口一 · 周一收盘冻结候选池（{rows.length} 只）
              </h3>
              {badgeText && (
                <span className="px-2 py-0.5 rounded-full text-[11px] font-medium bg-canvas border border-hairline text-ink-secondary">
                  {badgeText}
                </span>
              )}
            </div>
            {subtitle && <p className="text-xs text-ink-muted">{subtitle}</p>}
          </div>
        ) : (
          <button
            type="button"
            onClick={() => setOpen((p) => !p)}
            className="inline-flex items-center gap-2 text-left cursor-pointer group"
          >
            <span className="inline-flex items-center justify-center w-5 h-5 rounded-md bg-canvas border border-hairline text-ink-secondary">
              <Layers className="w-3.5 h-3.5" />
            </span>
            <span className="text-sm font-semibold text-ink group-hover:text-brand transition-colors">
              窗口一 · 周一收盘冻结候选池（{rows.length} 只）
            </span>
            <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] bg-canvas border border-hairline text-ink-muted">
              <Lock className="w-3 h-3" />
              只读冻结池
            </span>
            {open ? (
              <ChevronUp className="w-4 h-4 text-ink-muted" />
            ) : (
              <ChevronDown className="w-4 h-4 text-ink-muted" />
            )}
          </button>
        )}

        {(isTuesdayMode || (open && rows.length > 0)) && (
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative">
              <Search className="w-3.5 h-3.5 text-ink-muted absolute left-2.5 top-1/2 -translate-y-1/2" />
              <input
                type="text"
                value={search}
                onChange={(e) => {
                  setSearch(e.target.value);
                  setPage(1);
                }}
                placeholder="搜索代码 / 名称 / 板块 / 主题"
                className={`h-8 pl-8 pr-3 rounded-lg border border-control bg-canvas text-xs text-ink placeholder:text-ink-muted focus:outline-none focus:border-brand ${
                  isTuesdayMode ? 'w-56' : 'w-52'
                }`}
              />
            </div>

            {!isStatic && onAddStocksToTheme && selectedCodes.size > 0 && (
              <button
                type="button"
                onClick={handleBatchAdd}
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

            {isTuesdayMode && (
              <button
                type="button"
                onClick={() => setOpen((p) => !p)}
                className="inline-flex items-center gap-1 h-8 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
              >
                {open ? (
                  <>
                    收起 <ChevronUp className="w-3.5 h-3.5" />
                  </>
                ) : (
                  <>
                    展开 <ChevronDown className="w-3.5 h-3.5" />
                  </>
                )}
              </button>
            )}
          </div>
        )}
      </div>

      {exportError && (
        <div className="px-3 py-2 rounded-lg bg-crimson/10 border border-crimson/30 text-xs text-crimson">
          {exportError}
        </div>
      )}

      {open &&
        (rows.length === 0 ? (
          <div className="py-8 text-center text-xs text-ink-muted border border-dashed border-hairline rounded-lg">
            {emptyText}
          </div>
        ) : pagedCandidates.length === 0 ? (
          <div className="py-10 text-center text-xs text-ink-muted border border-dashed border-hairline rounded-lg">
            {isTuesdayMode ? '暂无符合条件的候选标的' : '无匹配搜索条件的候选标的'}
          </div>
        ) : (
          <div className="space-y-2">
            <div
              ref={tableScrollRef}
              className="overflow-x-auto max-h-[520px] overflow-y-auto border border-hairline rounded-lg"
            >
              <table className="w-full text-xs text-left border-collapse">
                <thead className="sticky top-0 z-10 bg-canvas border-b border-hairline text-ink-secondary">
                  <tr className="whitespace-nowrap">
                    {!isStatic && onAddStocksToTheme && (
                      <th scope="col" className="py-2 px-2.5 w-8">
                        <input
                          type="checkbox"
                          checked={allSelected}
                          onChange={toggleAll}
                          title="全选当前页"
                          aria-label="全选当前候选池页"
                          className="rounded border-control accent-brand cursor-pointer"
                        />
                      </th>
                    )}
                    <th scope="col" className="py-2 px-3 font-medium">
                      代码 / 名称
                    </th>
                    <th scope="col" className="py-2 px-2.5 font-medium">
                      板块
                    </th>
                    <SortableTh
                      label="行业 / 主题"
                      sortKey="taxonomy"
                      currentKey={sortKey}
                      asc={sortAsc}
                      onSort={handleSort}
                      title="按行业与主题中文拼音排序（无行业/主题排在最后）"
                      showIdleIcon={false}
                      className="py-2 px-2.5 font-medium whitespace-nowrap"
                    />
                    <SortableTh
                      label="周一额排"
                      sortKey="mon_amount_rank"
                      currentKey={sortKey}
                      asc={sortAsc}
                      onSort={handleSort}
                      align="right"
                      showIdleIcon={false}
                      className="py-2 px-2.5 font-medium"
                    />
                    {isTuesdayMode && (
                      <SortableTh
                        label="周一成交额"
                        sortKey="mon_amount"
                        currentKey={sortKey}
                        asc={sortAsc}
                        onSort={handleSort}
                        align="right"
                        showIdleIcon={false}
                        className="py-2 px-2.5 font-medium"
                      />
                    )}
                    <SortableTh
                      label="周一收盘"
                      sortKey="mon_close"
                      currentKey={sortKey}
                      asc={sortAsc}
                      onSort={handleSort}
                      align="right"
                      showIdleIcon={false}
                      className="py-2 px-2.5 font-medium"
                    />
                    <SortableTh
                      label="周一涨跌"
                      sortKey="mon_change_pct"
                      currentKey={sortKey}
                      asc={sortAsc}
                      onSort={handleSort}
                      align="right"
                      showIdleIcon={false}
                      className="py-2 px-2.5 font-medium"
                    />
                    <SortableTh
                      label="周一最高"
                      sortKey="mon_high"
                      currentKey={sortKey}
                      asc={sortAsc}
                      onSort={handleSort}
                      align="right"
                      showIdleIcon={false}
                      className="py-2 px-2.5 font-medium"
                    />
                    <SortableTh
                      label={isTuesdayMode ? '前日最高' : '前交易日高'}
                      sortKey="prev_high"
                      currentKey={sortKey}
                      asc={sortAsc}
                      onSort={handleSort}
                      align="right"
                      showIdleIcon={false}
                      className="py-2 px-2.5 font-medium"
                    />
                    {isTuesdayMode ? (
                      <SortableTh
                        label="高点差幅"
                        sortKey="high_diff_pct"
                        currentKey={sortKey}
                        asc={sortAsc}
                        onSort={handleSort}
                        align="right"
                        showIdleIcon={false}
                        className="py-2 px-2.5 font-medium"
                      />
                    ) : (
                      <>
                        <SortableTh
                          label="周一成交额"
                          sortKey="mon_amount"
                          currentKey={sortKey}
                          asc={sortAsc}
                          onSort={handleSort}
                          align="right"
                          showIdleIcon={false}
                          className="py-2 px-2.5 font-medium"
                        />
                        <SortableTh
                          label="周二成交额"
                          sortKey="tue_amount"
                          currentKey={sortKey}
                          asc={sortAsc}
                          onSort={handleSort}
                          align="right"
                          showIdleIcon={false}
                          className="py-2 px-2.5 font-medium"
                        />
                      </>
                    )}
                    <SortableTh
                      label={isTuesdayMode ? '总市值(亿)' : '市值(亿)'}
                      sortKey="mcap_yi"
                      currentKey={sortKey}
                      asc={sortAsc}
                      onSort={handleSort}
                      align="right"
                      showIdleIcon={false}
                      className="py-2 px-2.5 font-medium"
                    />
                    <th scope="col" className="py-2 px-2.5 font-medium text-center">
                      {isTuesdayMode ? '操作' : 'K 线'}
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-hairline">
                  {pagedCandidates.map((row, rowIdx) => {
                    const checked = selectedCodes.has(row.code);
                    const listForClick = isTuesdayMode ? filteredCandidates : pagedCandidates;
                    const idxForClick = isTuesdayMode
                      ? (safePage - 1) * PAGE_SIZE + rowIdx
                      : rowIdx;
                    return (
                      <tr
                        key={row.code}
                        onClick={() => onRowClick(row, listForClick, idxForClick)}
                        className={`transition-colors cursor-pointer ${
                          checked ? 'bg-brand/10 hover:bg-brand/15' : 'hover:bg-row-hover'
                        }`}
                      >
                        {!isStatic && onAddStocksToTheme && (
                          <td className="py-2 px-2.5" onClick={(e) => e.stopPropagation()}>
                            <input
                              type="checkbox"
                              checked={checked}
                              onChange={() => toggleOne(row.code)}
                              aria-label={`选择 ${row.code} ${row.name}`}
                              className="rounded border-control accent-brand cursor-pointer"
                            />
                          </td>
                        )}
                        <td className="py-2 px-3 whitespace-nowrap">
                          <div className="font-semibold text-ink">{row.name}</div>
                          <div className="text-[11px] text-ink-muted tabular-nums">{row.code}</div>
                        </td>
                        <td className="py-2 px-2.5 whitespace-nowrap">
                          <span className="inline-flex px-1.5 py-0.5 rounded bg-canvas border border-hairline text-[11px] text-ink-secondary">
                            {row.board}
                          </span>
                        </td>
                        <td className="py-2 px-2.5">
                          <StockThemeCell row={row} />
                        </td>
                        <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                          #{row.mon_amount_rank}
                        </td>
                        {isTuesdayMode && (
                          <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                            {formatAmountYuan(row.mon_amount)}
                          </td>
                        )}
                        <td className="py-2 px-2.5 text-right tabular-nums font-medium text-ink">
                          {Number.isFinite(row.mon_close) ? row.mon_close.toFixed(2) : '-'}
                        </td>
                        <td
                          className={`py-2 px-2.5 text-right tabular-nums font-medium ${getPriceChangeTextClass(
                            row.mon_change_pct,
                            colorScheme,
                          )}`}
                        >
                          {formatPct(row.mon_change_pct)}
                        </td>
                        <td className="py-2 px-2.5 text-right tabular-nums text-ink">
                          {Number.isFinite(row.mon_high) ? row.mon_high.toFixed(2) : '-'}
                        </td>
                        <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                          {Number.isFinite(row.prev_high) ? row.prev_high.toFixed(2) : '-'}
                        </td>
                        {isTuesdayMode ? (
                          <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                            {formatPct(row.high_diff_pct)}
                          </td>
                        ) : (
                          <>
                            <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                              {formatAmountYuan(row.mon_amount)}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                              {formatAmountYuan(row.tue_amount)}
                            </td>
                          </>
                        )}
                        <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                          {row.mcap_yi != null ? row.mcap_yi.toFixed(1) : '-'}
                        </td>
                        <td className="py-2 px-2.5 text-center whitespace-nowrap">
                          <div className="inline-flex items-center gap-1">
                            {isTuesdayMode && !isStatic && onAddStocksToTheme && (
                              <button
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  onAddStocksToTheme([{ symbol: row.code, name: row.name }]);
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
                                onRowClick(row, listForClick, idxForClick);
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

            {totalPages > 1 && (
              <div className="flex items-center justify-between text-xs text-ink-secondary pt-1">
                <span className="tabular-nums">
                  第 {safePage} / {totalPages} 页（共 {filteredCandidates.length} 只）
                </span>
                <div className="inline-flex items-center gap-2">
                  <button
                    type="button"
                    disabled={safePage <= 1}
                    onClick={() => setPage((p) => Math.max(1, p - 1))}
                    className="h-7 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover disabled:opacity-40 cursor-pointer"
                  >
                    上一页
                  </button>
                  <button
                    type="button"
                    disabled={safePage >= totalPages}
                    onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                    className="h-7 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover disabled:opacity-40 cursor-pointer"
                  >
                    下一页
                  </button>
                </div>
              </div>
            )}
          </div>
        ))}
    </section>
  );
}
