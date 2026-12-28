import React, { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import {
  Calendar,
  Download,
  FileText,
  LineChart,
  Play,
  RefreshCw,
  Search,
  Sparkles,
} from 'lucide-react';
import { api, downloadExportFile } from '../api/client';
import { fetchLiveQuotes, type LiveQuote } from '../utils/liveQuotes';
import { TaskProgressBar } from './TaskProgressBar';
import type {
  ColorScheme,
  StockRow,
  TaskStatus,
  WednesdayRunDetail,
  WednesdayStockRow,
} from '../types/screener';

interface WednesdayWorkspaceProps {
  detail: WednesdayRunDetail | null;
  activeTask?: TaskStatus | null;
  colorScheme: ColorScheme;
  isStatic?: boolean;
  onStartRun?: (opts: { use_proxy: boolean; top_n?: number; week_monday?: string }) => void;
  onCancelTask?: () => void;
  onDismissTask?: () => void;
  onOpenKline: (stock: StockRow, list?: StockRow[], index?: number) => void;
}

const DEFAULT_WEDNESDAY_TOP_N = 1500;
const MAX_WEDNESDAY_TOP_N = 10000;

function parseWednesdayTopN(raw: string): { value: number | null; error: string | null } {
  const trimmed = raw.trim();
  if (!/^\d+$/.test(trimmed)) {
    return {
      value: null,
      error: `请输入 1 ~ ${MAX_WEDNESDAY_TOP_N} 的整数`,
    };
  }
  const num = Number(trimmed);
  if (!Number.isSafeInteger(num) || num < 1 || num > MAX_WEDNESDAY_TOP_N) {
    return {
      value: null,
      error: `Top 股票数需在 1 ~ ${MAX_WEDNESDAY_TOP_N} 之间`,
    };
  }
  return { value: num, error: null };
}

type SortKey =
  | 'mon_amount_rank'
  | 'core_themes'
  | 'close'
  | 'change_pct'
  | 'live_price'
  | 'live_change_pct'
  | 'live_amount'
  | 'live_vs_mon_ratio'
  | 'mon_amount'
  | 'tue_amount'
  | 'wed_amount'
  | 'tue_vs_mon_ratio'
  | 'wed_vs_mon_ratio'
  | 'mcap_yi';

function formatAmountYuan(amountYuan: number | null | undefined): string {
  if (amountYuan == null || Number.isNaN(amountYuan)) return '-';
  if (amountYuan >= 1e8) {
    return `${(amountYuan / 1e8).toFixed(2)} 亿`;
  }
  if (amountYuan >= 1e4) {
    return `${Math.round(amountYuan / 1e4).toLocaleString()} 万`;
  }
  return `${Math.round(amountYuan).toLocaleString()} 元`;
}

function formatPct(val: number | null | undefined): string {
  if (val == null || Number.isNaN(val)) return '-';
  const sign = val > 0 ? '+' : '';
  return `${sign}${val.toFixed(2)}%`;
}

function pctColorClass(val: number | null | undefined, colorScheme: ColorScheme): string {
  if (val == null || val === 0) return 'text-ink-secondary';
  const up = val > 0;
  if (colorScheme === 'cn') {
    return up ? 'text-crimson' : 'text-emerald';
  }
  return up ? 'text-emerald' : 'text-crimson';
}

function toStockRow(r: WednesdayStockRow): StockRow {
  return {
    code: r.code,
    symbol: r.symbol,
    name: r.name,
    board: r.board,
    close: r.close,
    change_pct: r.change_pct ?? 0,
    pattern_tag: '周三见',
    stop_loss_7pct: Number((r.close * 0.93).toFixed(2)),
    mcap_yi: r.mcap_yi ?? undefined,
  };
}

interface PoolTableProps {
  title: string;
  subtitle: string;
  rows: WednesdayStockRow[];
  poolType: 'overlap' | 'tuesday' | 'wednesday';
  runId: number;
  weekMonday: string;
  isStatic?: boolean;
  defaultHideHistoryCols?: boolean;
  liveQuotes?: Record<string, LiveQuote>;
  liveControls?: React.ReactNode;
  colorScheme: ColorScheme;
  defaultSortKey: SortKey;
  onOpenKline: (stock: StockRow, list?: StockRow[], index?: number) => void;
}

function downloadStaticWednesdayExport(
  rows: WednesdayStockRow[],
  poolType: 'overlap' | 'tuesday' | 'wednesday',
  weekMonday: string,
  format: 'csv' | 'codes',
) {
  let content = '';
  let mime = 'text/plain;charset=utf-8';
  let ext = 'txt';
  if (format === 'codes') {
    content = rows.map((r) => r.code).join('\n');
  } else {
    ext = 'csv';
    mime = 'text/csv;charset=utf-8';
    const headers = [
      'code',
      'name',
      'board',
      'close',
      'change_pct',
      'mon_amount_rank',
      'prev_high',
      'mon_high',
      'mon_amount',
      'tue_amount',
      'wed_amount',
      'tue_vs_mon_ratio',
      'wed_vs_mon_ratio',
      'mon_change_pct',
      'tue_change_pct',
      'wed_change_pct',
      'mcap_yi',
    ];
    const lines = [headers.join(',')];
    for (const r of rows) {
      const vals = headers.map((h) => {
        const v = (r as unknown as Record<string, unknown>)[h];
        if (v == null) return '';
        const s = String(v);
        return s.includes(',') || s.includes('"') ? `"${s.replace(/"/g, '""')}"` : s;
      });
      lines.push(vals.join(','));
    }
    content = '\uFEFF' + lines.join('\n');
  }
  const blob = new Blob([content], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `wednesday_${poolType}_${weekMonday}.${ext}`;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

const WednesdayPoolTable: React.FC<PoolTableProps> = ({
  title,
  subtitle,
  rows,
  poolType,
  runId,
  weekMonday,
  isStatic,
  defaultHideHistoryCols = false,
  liveQuotes,
  liveControls,
  colorScheme,
  defaultSortKey,
  onOpenKline,
}) => {
  const [search, setSearch] = useState('');
  const [sortKey, setSortKey] = useState<SortKey>(defaultSortKey);
  const [sortAsc, setSortAsc] = useState(false);
  const [showHistoryCols, setShowHistoryCols] = useState(!defaultHideHistoryCols);
  const [exportError, setExportError] = useState<string | null>(null);

  const handleExport = async (format: 'csv' | 'codes') => {
    setExportError(null);
    const ext = format === 'csv' ? 'csv' : 'txt';
    try {
      await downloadExportFile(
        api.getWednesdayExportUrl(runId, poolType, format),
        `wednesday_${poolType}_${weekMonday}.${ext}`,
        format === 'csv',
      );
    } catch (err: unknown) {
      setExportError(err instanceof Error ? err.message : '导出失败');
    }
  };

  const showLiveCols = liveQuotes !== undefined;

  const getSortValue = (r: WednesdayStockRow, key: SortKey): number | null => {
    const lq = liveQuotes?.[r.code];
    if (key === 'live_price') return lq ? lq.price : null;
    if (key === 'live_change_pct') return lq ? lq.changePct : null;
    if (key === 'live_amount') return lq ? lq.amountYuan : null;
    if (key === 'live_vs_mon_ratio') {
      return lq && r.mon_amount && r.mon_amount > 0 ? lq.amountYuan / r.mon_amount : null;
    }
    if (key === 'mon_amount_rank') {
      const rank = r.mon_amount_rank ?? r.mon_vol_rank;
      return rank == null ? null : Number(rank);
    }
    if (key === 'core_themes') return null;
    const v = r[key];
    return v == null ? null : Number(v);
  };

  const filteredAndSorted = useMemo(() => {
    const q = search.trim().toLowerCase();
    const filtered = q
      ? rows.filter(
          (r) =>
            r.code.toLowerCase().includes(q) ||
            r.name.toLowerCase().includes(q) ||
            r.board.toLowerCase().includes(q) ||
            (r.core_themes || []).some((t) => t.toLowerCase().includes(q)),
        )
      : rows;

    return [...filtered].sort((a, b) => {
      if (sortKey === 'core_themes') {
        const ta = (a.core_themes || []).join(' / ');
        const tb = (b.core_themes || []).join(' / ');
        if (!ta && !tb) return 0;
        if (!ta) return 1;
        if (!tb) return -1;
        const cmp = ta.localeCompare(tb, 'zh-CN');
        if (cmp !== 0) return sortAsc ? cmp : -cmp;
        return (b.wed_vs_mon_ratio ?? 0) - (a.wed_vs_mon_ratio ?? 0);
      }
      const va = getSortValue(a, sortKey);
      const vb = getSortValue(b, sortKey);
      if (va == null && vb == null) return 0;
      if (va == null) return 1;
      if (vb == null) return -1;
      const diff = va - vb;
      return sortAsc ? diff : -diff;
    });
  }, [rows, search, sortKey, sortAsc, liveQuotes]);

  const handleSort = (key: SortKey) => {
    if (sortKey === key) {
      setSortAsc((prev) => !prev);
    } else {
      setSortKey(key);
      setSortAsc(key === 'mon_amount_rank' || key === 'core_themes');
    }
  };

  const renderSortArrow = (key: SortKey) => {
    if (sortKey !== key) return null;
    return <span className="ml-1 text-brand">{sortAsc ? '↑' : '↓'}</span>;
  };

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h3 className="text-sm font-semibold text-ink">{title}</h3>
          <p className="text-xs text-ink-muted mt-0.5">{subtitle}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {liveControls}
          {defaultHideHistoryCols && (
            <button
              type="button"
              onClick={() => setShowHistoryCols((prev) => !prev)}
              className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
            >
              {showHistoryCols ? '隐藏周一~周三' : '显示周一~周三'}
            </button>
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
          {isStatic ? (
            <>
              <button
                type="button"
                onClick={() =>
                  downloadStaticWednesdayExport(filteredAndSorted, poolType, weekMonday, 'csv')
                }
                className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
              >
                <Download className="w-3.5 h-3.5" />
                导出 CSV
              </button>
              <button
                type="button"
                onClick={() =>
                  downloadStaticWednesdayExport(filteredAndSorted, poolType, weekMonday, 'codes')
                }
                className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
              >
                <FileText className="w-3.5 h-3.5" />
                导出代码
              </button>
            </>
          ) : (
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

      {exportError && (
        <div className="px-3 py-2 rounded-lg bg-crimson/10 border border-crimson/30 text-xs text-crimson">
          {exportError}
        </div>
      )}

      {filteredAndSorted.length === 0 ? (
        <div className="py-10 text-center text-xs text-ink-muted border border-dashed border-hairline rounded-lg">
          暂无符合条件的标的
        </div>
      ) : (
        <div className="overflow-x-auto border border-hairline rounded-lg">
          <table className="w-full text-xs text-left border-collapse">
            <thead>
              <tr className="bg-canvas/70 border-b border-hairline text-ink-secondary">
                <th className="py-2 px-3 font-medium">代码 / 名称</th>
                <th className="py-2 px-2.5 font-medium">板块</th>
                <th
                  onClick={() => handleSort('core_themes')}
                  className="py-2 px-2.5 font-medium cursor-pointer hover:text-ink select-none"
                >
                  核心主题{renderSortArrow('core_themes')}
                </th>
                {showLiveCols && (
                  <>
                    <th
                      onClick={() => handleSort('live_price')}
                      className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none text-brand"
                    >
                      实时价{renderSortArrow('live_price')}
                    </th>
                    <th
                      onClick={() => handleSort('live_change_pct')}
                      className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none text-brand"
                    >
                      实时涨跌{renderSortArrow('live_change_pct')}
                    </th>
                    <th
                      onClick={() => handleSort('live_amount')}
                      className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none text-brand"
                    >
                      实时成交额{renderSortArrow('live_amount')}
                    </th>
                    <th
                      onClick={() => handleSort('live_vs_mon_ratio')}
                      className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none text-brand"
                    >
                      实时/周一{renderSortArrow('live_vs_mon_ratio')}
                    </th>
                  </>
                )}
                {showHistoryCols && (
                  <>
                    <th
                      onClick={() => handleSort('mon_amount_rank')}
                      className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                    >
                      周一额排{renderSortArrow('mon_amount_rank')}
                    </th>
                    <th
                      onClick={() => handleSort('close')}
                      className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                    >
                      周三收盘{renderSortArrow('close')}
                    </th>
                    <th
                      onClick={() => handleSort('change_pct')}
                      className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                    >
                      周三涨跌{renderSortArrow('change_pct')}
                    </th>
                    <th
                      onClick={() => handleSort('mon_amount')}
                      className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                    >
                      周一成交额{renderSortArrow('mon_amount')}
                    </th>
                    <th
                      onClick={() => handleSort('tue_amount')}
                      className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                    >
                      周二成交额{renderSortArrow('tue_amount')}
                    </th>
                    <th
                      onClick={() => handleSort('tue_vs_mon_ratio')}
                      className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                    >
                      周二/周一{renderSortArrow('tue_vs_mon_ratio')}
                    </th>
                    <th
                      onClick={() => handleSort('wed_amount')}
                      className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                    >
                      周三成交额{renderSortArrow('wed_amount')}
                    </th>
                    <th
                      onClick={() => handleSort('wed_vs_mon_ratio')}
                      className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                    >
                      周三/周一{renderSortArrow('wed_vs_mon_ratio')}
                    </th>
                  </>
                )}
                <th
                  onClick={() => handleSort('mcap_yi')}
                  className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                >
                  总市值(亿){renderSortArrow('mcap_yi')}
                </th>
                <th className="py-2 px-2.5 font-medium text-center">K 线</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-hairline">
              {filteredAndSorted.map((row, rowIdx) => {
                const lq = liveQuotes?.[row.code];
                const liveRatio =
                  lq && row.mon_amount && row.mon_amount > 0
                    ? lq.amountYuan / row.mon_amount
                    : null;
                const rankVal = row.mon_amount_rank ?? row.mon_vol_rank;
                const themes = (row.core_themes || []).slice(0, 2);
                return (
                <tr
                  key={row.code}
                  onClick={() => {
                    const list = filteredAndSorted.map(toStockRow);
                    onOpenKline(list[rowIdx], list, rowIdx);
                  }}
                  className="hover:bg-row-hover transition-colors cursor-pointer"
                >
                  <td className="py-2 px-3">
                    <div className="font-semibold text-ink">{row.name}</div>
                    <div className="text-[11px] text-ink-muted tabular-nums">{row.code}</div>
                  </td>
                  <td className="py-2 px-2.5 whitespace-nowrap">
                    <span className="inline-flex px-1.5 py-0.5 rounded bg-canvas border border-hairline text-[11px] text-ink-secondary">
                      {row.board}
                    </span>
                  </td>
                  <td className="py-2 px-2.5 whitespace-nowrap">
                    {themes.length > 0 ? (
                      <div className="inline-flex items-center gap-1">
                        {themes.map((t, idx) => (
                          <span
                            key={t}
                            className={`inline-flex px-1.5 py-0.5 rounded text-[11px] font-medium ${
                              idx === 0
                                ? 'bg-brand/10 text-brand border border-brand/20'
                                : 'bg-canvas text-ink-secondary border border-hairline'
                            }`}
                          >
                            {t}
                          </span>
                        ))}
                      </div>
                    ) : (
                      <span className="text-ink-muted">-</span>
                    )}
                  </td>
                  {showLiveCols && (
                    <>
                      <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-ink bg-brand/5">
                        {lq ? lq.price.toFixed(2) : '-'}
                      </td>
                      <td
                        className={`py-2 px-2.5 text-right tabular-nums font-semibold bg-brand/5 ${pctColorClass(
                          lq?.changePct,
                          colorScheme,
                        )}`}
                      >
                        {lq ? formatPct(lq.changePct) : '-'}
                      </td>
                      <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary bg-brand/5">
                        {lq ? formatAmountYuan(lq.amountYuan) : '-'}
                      </td>
                      <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-brand bg-brand/5">
                        {liveRatio != null ? `${liveRatio.toFixed(2)}x` : '-'}
                      </td>
                    </>
                  )}
                  {showHistoryCols && (
                    <>
                      <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                        {rankVal != null ? `#${rankVal}` : '-'}
                      </td>
                      <td className="py-2 px-2.5 text-right tabular-nums font-medium text-ink">
                        {row.close.toFixed(2)}
                      </td>
                      <td
                        className={`py-2 px-2.5 text-right tabular-nums font-medium ${pctColorClass(
                          row.change_pct,
                          colorScheme,
                        )}`}
                      >
                        {formatPct(row.change_pct)}
                      </td>
                      <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                        {formatAmountYuan(row.mon_amount)}
                      </td>
                      <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                        {formatAmountYuan(row.tue_amount)}
                      </td>
                      <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-brand">
                        {row.tue_vs_mon_ratio != null ? `${row.tue_vs_mon_ratio.toFixed(2)}x` : '-'}
                      </td>
                      <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                        {formatAmountYuan(row.wed_amount)}
                      </td>
                      <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-brand">
                        {row.wed_vs_mon_ratio != null ? `${row.wed_vs_mon_ratio.toFixed(2)}x` : '-'}
                      </td>
                    </>
                  )}
                  <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                    {row.mcap_yi != null ? row.mcap_yi.toFixed(1) : '-'}
                  </td>
                  <td className="py-2 px-2.5 text-center">
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation();
                        const list = filteredAndSorted.map(toStockRow);
                        onOpenKline(list[rowIdx], list, rowIdx);
                      }}
                      title="查看 K 线"
                      className="inline-flex items-center justify-center w-7 h-7 rounded-md hover:bg-brand/10 text-ink-muted hover:text-brand transition-colors cursor-pointer"
                    >
                      <LineChart className="w-3.5 h-3.5" />
                    </button>
                  </td>
                </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
};

export const WednesdayWorkspace: React.FC<WednesdayWorkspaceProps> = ({
  detail,
  activeTask,
  colorScheme,
  isStatic = false,
  onStartRun,
  onCancelTask,
  onDismissTask,
  onOpenKline,
}) => {
  const [selectedWeekMonday, setSelectedWeekMonday] = useState<string>('');
  const [topNInput, setTopNInput] = useState<string>(String(DEFAULT_WEDNESDAY_TOP_N));
  const [topNTouched, setTopNTouched] = useState(false);
  const [topNError, setTopNError] = useState<string | null>(null);
  const topNInputRef = useRef<HTMLInputElement>(null);
  const headingId = useId();
  const topNId = useId();
  const topNErrorId = useId();
  const weekSelectId = useId();

  const [liveQuotes, setLiveQuotes] = useState<Record<string, LiveQuote>>({});
  const [liveLoading, setLiveLoading] = useState(false);
  const [liveError, setLiveError] = useState<string | null>(null);
  const [liveUpdatedAt, setLiveUpdatedAt] = useState<string | null>(null);
  const [liveSource, setLiveSource] = useState<string | null>(null);
  const [refreshIntervalSec, setRefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);
  const liveRequestRef = useRef<{
    id: number;
    controller: AbortController | null;
    inFlight: boolean;
  }>({ id: 0, controller: null, inFlight: false });

  const handleRefreshLive = useCallback(async (opts?: { skipIfInFlight?: boolean }) => {
    if (!detail || detail.overlap_pool.length === 0) return;
    if (opts?.skipIfInFlight && liveRequestRef.current.inFlight) return;

    liveRequestRef.current.controller?.abort();
    const controller = new AbortController();
    const reqId = liveRequestRef.current.id + 1;
    liveRequestRef.current = { id: reqId, controller, inFlight: true };

    setLiveLoading(true);
    setLiveError(null);
    try {
      const { quotes, source } = await fetchLiveQuotes(
        detail.overlap_pool.map((r) => ({ code: r.code, tx_symbol: r.tx_symbol })),
        !isStatic,
        { signal: controller.signal },
      );
      if (liveRequestRef.current.id !== reqId) return;
      setLiveQuotes(quotes);
      setLiveSource(source);
      const now = new Date();
      setLiveUpdatedAt(
        now.toLocaleTimeString('zh-CN', { hour12: false }),
      );
    } catch (err: unknown) {
      if (
        liveRequestRef.current.id !== reqId ||
        controller.signal.aborted ||
        (err instanceof DOMException && err.name === 'AbortError')
      ) {
        return;
      }
      setLiveError(err instanceof Error ? err.message : '实时行情刷新失败');
    } finally {
      if (liveRequestRef.current.id === reqId) {
        liveRequestRef.current.inFlight = false;
        setLiveLoading(false);
      }
    }
  }, [detail, isStatic]);

  useEffect(() => {
    liveRequestRef.current.controller?.abort();
    liveRequestRef.current.inFlight = false;
    setLiveQuotes({});
    setLiveUpdatedAt(null);
    setLiveSource(null);
    setLiveError(null);
    if (detail && detail.overlap_pool.length > 0) {
      void handleRefreshLive();
    }
    return () => {
      liveRequestRef.current.controller?.abort();
      liveRequestRef.current.inFlight = false;
    };
  }, [detail?.id, detail?.week_monday, handleRefreshLive]);

  useEffect(() => {
    if (refreshIntervalSec <= 0 || !detail || detail.overlap_pool.length === 0) {
      return;
    }
    const timer = window.setInterval(() => {
      void handleRefreshLive({ skipIfInFlight: true });
    }, refreshIntervalSec * 1000);
    return () => window.clearInterval(timer);
  }, [refreshIntervalSec, detail, handleRefreshLive]);

  const handleStartSubmit = (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const { value, error } = parseWednesdayTopN(topNInput);
    if (error != null || value == null) {
      setTopNTouched(true);
      setTopNError(error ?? `请输入 1 ~ ${MAX_WEDNESDAY_TOP_N} 的整数`);
      topNInputRef.current?.focus();
      return;
    }
    setTopNError(null);
    onStartRun?.({
      use_proxy: false,
      top_n: value,
      week_monday: selectedWeekMonday || undefined,
    });
  };

  const handleTopNChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const next = e.target.value;
    setTopNInput(next);
    if (topNError) {
      const { error } = parseWednesdayTopN(next);
      if (error == null) {
        setTopNError(null);
      }
    }
  };

  const handleTopNBlur = () => {
    if (!topNTouched && topNInput.trim() === String(DEFAULT_WEDNESDAY_TOP_N)) {
      return;
    }
    setTopNTouched(true);
    setTopNError(parseWednesdayTopN(topNInput).error);
  };

  const previewTopN = parseWednesdayTopN(topNInput).value ?? DEFAULT_WEDNESDAY_TOP_N;
  const isRunning = activeTask?.status === 'running';
  const isWednesdayTask = activeTask?.strategy === 'wednesday_see';
  const isWednesdayTaskRunning = isRunning && isWednesdayTask;

  const stats = detail?.stats || {};
  const availableWeeks = detail?.available_weeks || [];

  return (
    <main className="flex-1 overflow-y-auto">
      <div className="max-w-[1480px] mx-auto p-4 space-y-4">
        {/* Control Card */}
        <section className="bg-surface border border-hairline rounded-xl p-4 space-y-3">
          <div className="flex flex-wrap items-start justify-between gap-4">
            <div className="space-y-1">
              <div className="flex items-center gap-2">
                <span className="inline-flex items-center justify-center w-6 h-6 rounded-lg bg-brand/10 text-brand">
                  <Sparkles className="w-3.5 h-3.5" />
                </span>
                <h2 id={headingId} className="text-base font-semibold text-ink">
                  周三见 · A 股成交额放大筛选
                </h2>
                <span className="px-2 py-0.5 rounded-full text-[11px] font-medium bg-canvas border border-hairline text-ink-secondary">
                  主板 + 创业板 + 科创板 · 剔除 ST / 北交所
                </span>
              </div>
              <p className="text-xs text-ink-secondary">
                每周一重置：提取周一成交金额 <strong className="text-ink">Top {previewTopN}</strong> 中
                <strong className="text-ink"> 周一最高价 &gt; 上一交易日最高价</strong> 且周内未停牌的标的作为
                <strong className="text-ink"> 周一池</strong>，分别筛选
                <strong className="text-ink"> 周二成交额 &gt; 周一</strong>、
                <strong className="text-ink">周三成交额 &gt; 周二</strong> 并取并集去重作为最终标的。
              </p>
            </div>

            {!isStatic && (
              <form
                aria-labelledby={headingId}
                onSubmit={handleStartSubmit}
                noValidate
                className="flex flex-col items-end gap-1.5"
              >
                <div className="flex flex-wrap items-center gap-3">
                  <div className="inline-flex items-center gap-1.5 text-xs text-ink-secondary">
                    <label htmlFor={topNId} className="whitespace-nowrap">
                      Top 股票数:
                    </label>
                    <input
                      ref={topNInputRef}
                      id={topNId}
                      name="top_n"
                      type="text"
                      inputMode="numeric"
                      pattern="[0-9]*"
                      autoComplete="off"
                      autoCorrect="off"
                      autoCapitalize="none"
                      spellCheck={false}
                      enterKeyHint="done"
                      required
                      disabled={isRunning}
                      value={topNInput}
                      onChange={handleTopNChange}
                      onBlur={handleTopNBlur}
                      aria-invalid={topNError ? 'true' : undefined}
                      aria-describedby={topNError ? topNErrorId : undefined}
                      className={`h-8 w-24 px-2.5 rounded-lg border bg-canvas text-xs font-mono text-ink tabular-nums focus:outline-none ${
                        topNError
                          ? 'border-crimson focus:border-crimson'
                          : 'border-control focus:border-brand'
                      }`}
                    />
                  </div>

                  {availableWeeks.length > 0 && (
                    <div className="inline-flex items-center gap-1.5 text-xs text-ink-secondary">
                      <Calendar className="w-3.5 h-3.5 text-ink-muted" aria-hidden="true" />
                      <label htmlFor={weekSelectId}>基准周:</label>
                      <select
                        id={weekSelectId}
                        name="week_monday"
                        value={selectedWeekMonday}
                        onChange={(e) => setSelectedWeekMonday(e.target.value)}
                        disabled={isRunning}
                        className="h-8 px-2.5 rounded-lg border border-control bg-canvas text-xs text-ink focus:outline-none focus:border-brand"
                      >
                        <option value="">最新完整周（默认）</option>
                        {availableWeeks.map((w) => (
                          <option key={w.week_monday} value={w.week_monday}>
                            {w.label}
                          </option>
                        ))}
                      </select>
                    </div>
                  )}

                  {isWednesdayTaskRunning ? (
                    <button
                      type="button"
                      onClick={onCancelTask}
                      className="inline-flex items-center gap-1.5 h-8 px-4 rounded-lg border border-crimson/40 bg-crimson/10 hover:bg-crimson/20 text-crimson text-xs font-medium transition-colors cursor-pointer"
                    >
                      取消任务
                    </button>
                  ) : (
                    <button
                      type="submit"
                      disabled={isRunning}
                      className="inline-flex items-center gap-1.5 h-8 px-4 rounded-lg bg-brand hover:bg-brand/90 disabled:opacity-50 text-white text-xs font-medium transition-colors cursor-pointer"
                    >
                      <Play className="w-3.5 h-3.5" aria-hidden="true" />
                      开始「周三见」筛选
                    </button>
                  )}
                </div>

                {topNError && (
                  <span
                    id={topNErrorId}
                    role="status"
                    aria-live="polite"
                    className="text-[11px] text-crimson"
                  >
                    {topNError}
                  </span>
                )}
              </form>
            )}
          </div>

          {!isStatic && isWednesdayTask && activeTask && (
            <TaskProgressBar
              task={activeTask}
              onDismiss={onDismissTask}
            />
          )}
        </section>

        {!detail ? (
          <section className="bg-surface border border-hairline rounded-xl py-16 px-4 text-center">
            <div className="max-w-md mx-auto space-y-2">
              <p className="text-sm font-medium text-ink">尚未运行「周三见」筛选</p>
              <p className="text-xs text-ink-muted">
                点击右上角「开始『周三见』筛选」，系统将拉取全 A 股近期日线，从周一成交额 Top {previewTopN} 中筛出周一最高价高于前一交易日且未停牌的标的，并输出周二 &gt; 周一与周三 &gt; 周二的去重并集结果。
              </p>
            </div>
          </section>
        ) : (
          <>
            {/* Summary Metrics */}
            <section className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <div className="bg-surface border border-hairline rounded-xl p-3">
                <div className="text-[11px] text-ink-muted">基准周交易日</div>
                <div className="text-xs font-semibold text-ink mt-1 tabular-nums">
                  {detail.mon_date} ~ {detail.wed_date}
                </div>
                <div className="text-[11px] text-ink-muted mt-0.5">
                  数据源：{detail.data_source || '在线行情'} · {detail.duration_sec.toFixed(1)}s
                </div>
              </div>

              <div className="bg-surface border border-hairline rounded-xl p-3">
                <div className="text-[11px] text-ink-muted">周一池（Top {stats.monday_top_count ?? 1500} ∩ 周一创前日新高）</div>
                <div className="text-lg font-semibold text-ink mt-0.5 tabular-nums">
                  {stats.monday_pool_count ?? stats.monday_top_count ?? 1500}
                  <span className="text-xs font-normal text-ink-muted ml-1">只</span>
                </div>
                <div className="text-[11px] text-ink-muted">
                  全 A 有效池 {stats.universe_count ?? '-'} 只
                </div>
              </div>

              <div className="bg-surface border border-brand/40 rounded-xl p-3">
                <div className="text-[11px] text-brand font-medium">最终筛选结果</div>
                <div className="text-lg font-bold text-brand mt-0.5 tabular-nums">
                  {detail.overlap_pool.length}
                  <span className="text-xs font-normal ml-1">只</span>
                </div>
                <div className="text-[11px] text-ink-muted">
                  周二（{detail.tue_date}）&gt; 周一 或 周三（{detail.wed_date}）&gt; 周二（并集去重）
                </div>
              </div>
            </section>

            {/* Final Result Table */}
            <section className="bg-surface border border-hairline rounded-xl p-4 space-y-2">
              {liveError && (
                <div className="px-3 py-2 rounded-lg bg-crimson/10 border border-crimson/30 text-xs text-crimson">
                  {liveError}
                </div>
              )}
              <WednesdayPoolTable
                title={`最终筛选结果（${detail.overlap_pool.length} 只）`}
                subtitle={`周一池中满足「周二(${detail.tue_date})成交额 > 周一(${detail.mon_date})」或「周三(${detail.wed_date})成交额 > 周二(${detail.tue_date})」的去重并集标的${
                  liveUpdatedAt ? ` · ${liveSource || '实时'}更新于 ${liveUpdatedAt}` : ''
                }`}
                rows={detail.overlap_pool}
                poolType="overlap"
                runId={detail.id}
                weekMonday={detail.week_monday}
                isStatic={isStatic}
                defaultHideHistoryCols
                liveQuotes={liveQuotes}
                liveControls={
                  <div className="inline-flex items-center gap-1.5">
                    <button
                      type="button"
                      disabled={liveLoading || detail.overlap_pool.length === 0}
                      onClick={() => void handleRefreshLive()}
                      className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand/10 hover:bg-brand/20 border border-brand/30 text-xs font-medium text-brand disabled:opacity-50 transition-colors cursor-pointer"
                    >
                      <RefreshCw className={`w-3.5 h-3.5 ${liveLoading ? 'animate-spin' : ''}`} />
                      {liveLoading ? '刷新中...' : '刷新实时行情'}
                    </button>
                    <select
                      value={refreshIntervalSec}
                      onChange={(e) =>
                        setRefreshIntervalSec(Number(e.target.value) as 0 | 10 | 30 | 60)
                      }
                      aria-label="自动刷新间隔"
                      title="自动刷新间隔"
                      className="h-8 px-2 rounded-lg border border-control bg-canvas text-xs text-ink focus:outline-none focus:border-brand cursor-pointer"
                    >
                      <option value={0}>手动刷新</option>
                      <option value={10}>每 10 秒</option>
                      <option value={30}>每 30 秒</option>
                      <option value={60}>每 60 秒</option>
                    </select>
                  </div>
                }
                colorScheme={colorScheme}
                defaultSortKey="wed_vs_mon_ratio"
                onOpenKline={onOpenKline}
              />
            </section>
          </>
        )}
      </div>
    </main>
  );
};
