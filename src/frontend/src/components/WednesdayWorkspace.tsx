import React, { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import {
  Calendar,
  ChevronDown,
  ChevronUp,
  Download,
  FileText,
  FolderPlus,
  Layers,
  LineChart,
  Lock,
  Play,
  RefreshCw,
  Search,
  Sparkles,
  TrendingUp,
} from 'lucide-react';
import { api, downloadExportFile } from '../api/client';
import { fetchLiveQuotes, type LiveQuote } from '../utils/liveQuotes';
import {
  StockThemeCell,
  compareStockTaxonomy,
  matchesStockTaxonomy,
} from './StockThemeCell';
import { TaskProgressBar } from './TaskProgressBar';
import type {
  ColorScheme,
  StockRow,
  TaskStatus,
  WednesdayCandidateRow,
  WednesdayMarketState,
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
  onAddStocksToTheme?: (stocks: { symbol: string; name: string }[]) => void;
  onDetailUpdated?: (detail: WednesdayRunDetail) => void;
}

const DEFAULT_WEDNESDAY_TOP_N = 1500;
const MAX_WEDNESDAY_TOP_N = 10000;
const CANDIDATE_PAGE_SIZE = 100;

function parseWednesdayTopN(raw: string): { value: number | null; error: string | null } {
  const trimmed = raw.trim();
  if (!/^\d+$/.test(trimmed)) {
    return { value: null, error: `请输入 1 ~ ${MAX_WEDNESDAY_TOP_N} 的整数` };
  }
  const num = Number(trimmed);
  if (!Number.isSafeInteger(num) || num < 1 || num > MAX_WEDNESDAY_TOP_N) {
    return { value: null, error: `Top 股票数需在 1 ~ ${MAX_WEDNESDAY_TOP_N} 之间` };
  }
  return { value: num, error: null };
}

function formatAmountYuan(amountYuan: number | null | undefined): string {
  if (amountYuan == null || Number.isNaN(amountYuan)) return '-';
  if (amountYuan >= 1e8) return `${(amountYuan / 1e8).toFixed(2)} 亿`;
  if (amountYuan >= 1e4) return `${Math.round(amountYuan / 1e4).toLocaleString()} 万`;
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
  if (colorScheme === 'cn') return up ? 'text-crimson' : 'text-emerald';
  return up ? 'text-emerald' : 'text-crimson';
}

function toAshareTxSymbol(code: string): string {
  const c = code.trim();
  if (!c) return '';
  if (c.startsWith('sh') || c.startsWith('sz') || c.startsWith('bj')) return c;
  if (c.startsWith('6') || c.startsWith('5') || c.startsWith('9')) return `sh${c}`;
  return `sz${c}`;
}

function resolveWednesdayLiveQuote(
  row: WednesdayStockRow,
  liveQuote: LiveQuote | undefined,
  marketState: WednesdayMarketState | null,
  poolType: 'overlap' | 'tuesday' | 'wednesday',
): { price: number | null; changePct: number | null; amountYuan: number | null } {
  if (liveQuote && Number.isFinite(liveQuote.price) && liveQuote.price > 0) {
    return {
      price: liveQuote.price,
      changePct: Number.isFinite(liveQuote.changePct) ? liveQuote.changePct : null,
      amountYuan:
        Number.isFinite(liveQuote.amountYuan) && liveQuote.amountYuan >= 0
          ? liveQuote.amountYuan
          : null,
    };
  }
  if (marketState === 'tue_trading' && Number.isFinite(row.close) && row.close > 0) {
    return {
      price: row.close,
      changePct: row.change_pct ?? null,
      amountYuan: row.tue_amount != null && row.tue_amount >= 0 ? row.tue_amount : null,
    };
  }
  if (
    marketState === 'wed_trading' &&
    (poolType === 'wednesday' || (poolType === 'overlap' && row.in_wednesday_pool)) &&
    Number.isFinite(row.close) &&
    row.close > 0
  ) {
    return {
      price: row.close,
      changePct: row.change_pct ?? null,
      amountYuan: row.wed_amount != null && row.wed_amount >= 0 ? row.wed_amount : null,
    };
  }
  return { price: null, changePct: null, amountYuan: null };
}

function toStockRowFromWed(
  r: WednesdayStockRow,
  tag: string,
  liveQuote?: LiveQuote,
): StockRow {
  const px =
    liveQuote && Number.isFinite(liveQuote.price) && liveQuote.price > 0
      ? liveQuote.price
      : r.close;
  const chg =
    liveQuote && Number.isFinite(liveQuote.changePct)
      ? liveQuote.changePct
      : r.change_pct ?? 0;
  return {
    code: r.code,
    symbol: r.symbol,
    name: r.name,
    board: r.board,
    industry: r.industry ?? undefined,
    core_themes: r.core_themes ?? undefined,
    user_themes: r.user_themes ?? undefined,
    close: px,
    change_pct: chg,
    pattern_tag: tag,
    mcap_yi: r.mcap_yi ?? undefined,
  };
}

function toStockRowFromCandidate(r: WednesdayCandidateRow): StockRow {
  return {
    code: r.code,
    symbol: r.symbol,
    name: r.name,
    board: r.board,
    industry: r.industry ?? undefined,
    core_themes: r.core_themes ?? undefined,
    user_themes: r.user_themes ?? undefined,
    close: r.tue_close || r.mon_close,
    change_pct: r.tue_change_pct ?? r.mon_change_pct ?? 0,
    pattern_tag: '周三见候选',
    mcap_yi: r.mcap_yi ?? undefined,
  };
}

function marketStateBadge(
  state: WednesdayMarketState | null,
  tueDate: string,
  wedDate: string,
  tueAsOf: string,
  wedAsOf: string,
) {
  switch (state) {
    case 'tue_trading':
      return {
        label: `周二盘中实时（窗口二） · 行情时刻 ${tueAsOf || '--:--'}`,
        cls: 'bg-emerald/10 text-emerald border-emerald/30',
      };
    case 'tue_closed':
      return {
        label: `周二已收盘 · 窗口二名单已冻结（${tueAsOf || '15:00'}）`,
        cls: 'bg-brand/10 text-brand border-brand/30',
      };
    case 'wed_pre_market':
      return {
        label: `窗口二已冻结 · 待周三（${wedDate}）09:25 实时筛入窗口三`,
        cls: 'bg-[#FFFBEB] text-[#B45309] border-[#FDE68A]',
      };
    case 'wed_trading':
      return {
        label: `周三盘中实时（窗口三） · 行情时刻 ${wedAsOf || '--:--'}`,
        cls: 'bg-emerald/10 text-emerald border-emerald/30',
      };
    case 'wed_closed':
      return {
        label: `周三已收盘 · 窗口二 ∪ 窗口三并集已锁定（${wedAsOf || '15:00'}）`,
        cls: 'bg-brand/10 text-brand border-brand/30',
      };
    case 'historical_closed':
      return {
        label: `历史归档（周二 ${tueDate} / 周三 ${wedDate}）`,
        cls: 'bg-canvas text-ink-secondary border-hairline',
      };
    case 'pre_market':
    default:
      return {
        label: `周一池已冻结 · 待周二（${tueDate}）开盘实时筛选`,
        cls: 'bg-[#FFFBEB] text-[#B45309] border-[#FDE68A]',
      };
  }
}

type PoolSortKey =
  | 'taxonomy'
  | 'mon_amount_rank'
  | 'live_price'
  | 'live_change_pct'
  | 'live_amount'
  | 'mon_amount'
  | 'tue_amount'
  | 'tue_vs_mon_ratio'
  | 'wed_amount'
  | 'wed_vs_tue_ratio'
  | 'wed_vs_mon_ratio'
  | 'mcap_yi';

type CandidateSortKey =
  | 'taxonomy'
  | 'mon_amount_rank'
  | 'mon_close'
  | 'mon_change_pct'
  | 'mon_high'
  | 'prev_high'
  | 'high_diff_pct'
  | 'mon_amount'
  | 'tue_amount'
  | 'mcap_yi';

interface PoolWindowSectionProps {
  title: string;
  subtitle: string;
  badge?: React.ReactNode;
  accent?: boolean;
  rows: WednesdayStockRow[];
  poolType: 'overlap' | 'tuesday' | 'wednesday';
  runId: number;
  weekMonday: string;
  isStatic?: boolean;
  emptyText: string;
  colorScheme: ColorScheme;
  defaultSortKey: PoolSortKey;
  showWednesdayCols: boolean;
  liveQuotes: Record<string, LiveQuote>;
  marketState: WednesdayMarketState | null;
  liveLoading?: boolean;
  liveSource?: string;
  liveUpdatedAt?: string;
  liveRefreshIntervalSec?: 0 | 10 | 30 | 60;
  onRefreshLiveQuotes?: () => void;
  onLiveRefreshIntervalChange?: (sec: 0 | 10 | 30 | 60) => void;
  headerExtra?: React.ReactNode;
  selectedCodes: Set<string>;
  onToggleCode: (code: string) => void;
  onToggleAll: (codes: string[], allSelected: boolean) => void;
  onBatchAddToTheme?: () => void;
  onOpenKline: (stock: StockRow, list?: StockRow[], index?: number) => void;
}

const PoolWindowSection: React.FC<PoolWindowSectionProps> = ({
  title,
  subtitle,
  badge,
  accent = false,
  rows,
  poolType,
  runId,
  weekMonday,
  isStatic,
  emptyText,
  colorScheme,
  defaultSortKey,
  showWednesdayCols,
  liveQuotes,
  marketState,
  liveLoading = false,
  liveSource = '',
  liveUpdatedAt = '',
  liveRefreshIntervalSec = 0,
  onRefreshLiveQuotes,
  onLiveRefreshIntervalChange,
  headerExtra,
  selectedCodes,
  onToggleCode,
  onToggleAll,
  onBatchAddToTheme,
  onOpenKline,
}) => {
  const [search, setSearch] = useState('');
  const [sortKey, setSortKey] = useState<PoolSortKey>(defaultSortKey);
  const [sortAsc, setSortAsc] = useState(false);
  const [exportError, setExportError] = useState<string | null>(null);

  const filteredAndSorted = useMemo(() => {
    const q = search.trim().toLowerCase();
    const filtered = q
      ? rows.filter(
          (r) =>
            r.code.toLowerCase().includes(q) ||
            r.name.toLowerCase().includes(q) ||
            r.board.toLowerCase().includes(q) ||
            matchesStockTaxonomy(r, q),
        )
      : rows;

    return [...filtered].sort((a, b) => {
      if (sortKey === 'taxonomy') {
        const cmp = compareStockTaxonomy(a, b, sortAsc);
        if (cmp !== 0) return cmp;
        return (b.wed_vs_mon_ratio ?? b.tue_vs_mon_ratio ?? 0) -
          (a.wed_vs_mon_ratio ?? a.tue_vs_mon_ratio ?? 0);
      }
      const getVal = (r: WednesdayStockRow): number | null => {
        if (
          sortKey === 'live_price' ||
          sortKey === 'live_change_pct' ||
          sortKey === 'live_amount'
        ) {
          const lq = resolveWednesdayLiveQuote(r, liveQuotes[r.code], marketState, poolType);
          if (sortKey === 'live_price') return lq.price;
          if (sortKey === 'live_change_pct') return lq.changePct;
          return lq.amountYuan;
        }
        if (sortKey === 'wed_vs_tue_ratio') {
          if (r.wed_vs_tue_ratio != null) return Number(r.wed_vs_tue_ratio);
          if (r.wed_amount != null && r.tue_amount != null && r.tue_amount > 0) {
            return r.wed_amount / r.tue_amount;
          }
          return null;
        }
        const v = r[sortKey];
        return v == null ? null : Number(v);
      };
      const va = getVal(a);
      const vb = getVal(b);
      if (va == null && vb == null) return 0;
      if (va == null) return 1;
      if (vb == null) return -1;
      const diff = va - vb;
      return sortAsc ? diff : -diff;
    });
  }, [rows, search, sortKey, sortAsc, liveQuotes, marketState, poolType]);

  const handleSort = (key: PoolSortKey) => {
    if (sortKey === key) {
      setSortAsc((p) => !p);
    } else {
      setSortKey(key);
      setSortAsc(key === 'mon_amount_rank' || key === 'taxonomy');
    }
  };

  const renderSortButton = (label: string, key: PoolSortKey, alignRight = false) => (
    <button
      type="button"
      aria-description="Sortable"
      onClick={() => handleSort(key)}
      className={`inline-flex items-center gap-1 min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded transition-colors cursor-pointer ${
        alignRight ? 'justify-end w-full' : ''
      }`}
    >
      <span>{label}</span>
      {sortKey === key && (
        <span aria-hidden="true" className="text-brand">
          {sortAsc ? '↑' : '↓'}
        </span>
      )}
    </button>
  );

  const visibleCodes = useMemo(
    () => filteredAndSorted.map((r) => r.code).filter(Boolean),
    [filteredAndSorted],
  );
  const allSelected =
    visibleCodes.length > 0 && visibleCodes.every((c) => selectedCodes.has(c));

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

  const tagLabel =
    poolType === 'overlap' ? '周三见并集' : poolType === 'wednesday' ? '周三见窗口三' : '周三见窗口二';

  return (
    <section
      className={`bg-surface rounded-xl p-4 space-y-3 border ${
        accent ? 'border-brand/35' : 'border-hairline'
      }`}
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="space-y-1">
          <div className="flex items-center gap-2 flex-wrap">
            <h3 className="text-sm font-semibold text-ink">
              {title}（{rows.length} 只）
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
                  aria-label="周三见实时行情自动刷新间隔"
                  title="周三见实时行情自动刷新间隔"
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

          {!isStatic && onBatchAddToTheme && selectedCodes.size > 0 && (
            <button
              type="button"
              onClick={onBatchAddToTheme}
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
          tabIndex={0}
          role="region"
          aria-label={title}
          className="overflow-x-auto border border-hairline rounded-lg max-h-[540px]"
        >
          <table className="w-full text-xs text-left border-collapse">
            <thead className="sticky top-0 z-10 bg-canvas">
              <tr className="border-b border-hairline text-ink-secondary whitespace-nowrap">
                {onBatchAddToTheme && (
                  <th scope="col" className="py-2 px-2.5 w-8">
                    <input
                      type="checkbox"
                      checked={allSelected}
                      onChange={() => onToggleAll(visibleCodes, allSelected)}
                      aria-label={`全选${title}`}
                      className="rounded border-control cursor-pointer"
                    />
                  </th>
                )}
                <th scope="col" className="py-2 px-3 font-medium">代码 / 名称</th>
                <th scope="col" className="py-2 px-2.5 font-medium">板块</th>
                <th
                  scope="col"
                  aria-sort={
                    sortKey === 'taxonomy' ? (sortAsc ? 'ascending' : 'descending') : undefined
                  }
                  className="py-2 px-2.5 font-medium"
                >
                  {renderSortButton('行业 / 主题', 'taxonomy')}
                </th>
                <th
                  scope="col"
                  aria-sort={
                    sortKey === 'mon_amount_rank'
                      ? sortAsc
                        ? 'ascending'
                        : 'descending'
                      : undefined
                  }
                  className="py-2 px-2.5 font-medium text-right"
                >
                  {renderSortButton('周一额排', 'mon_amount_rank', true)}
                </th>
                <th
                  scope="col"
                  aria-sort={
                    sortKey === 'live_price' ? (sortAsc ? 'ascending' : 'descending') : undefined
                  }
                  className="py-2 px-2.5 font-medium text-right text-brand"
                >
                  {renderSortButton('实时价', 'live_price', true)}
                </th>
                <th
                  scope="col"
                  aria-sort={
                    sortKey === 'live_change_pct'
                      ? sortAsc
                        ? 'ascending'
                        : 'descending'
                      : undefined
                  }
                  className="py-2 px-2.5 font-medium text-right text-brand"
                >
                  {renderSortButton('实时涨跌', 'live_change_pct', true)}
                </th>
                <th
                  scope="col"
                  aria-sort={
                    sortKey === 'live_amount' ? (sortAsc ? 'ascending' : 'descending') : undefined
                  }
                  className="py-2 px-2.5 font-medium text-right text-brand"
                >
                  {renderSortButton('实时成交额', 'live_amount', true)}
                </th>
                <th
                  scope="col"
                  aria-sort={
                    sortKey === 'mon_amount' ? (sortAsc ? 'ascending' : 'descending') : undefined
                  }
                  className="py-2 px-2.5 font-medium text-right"
                >
                  {renderSortButton('周一额', 'mon_amount', true)}
                </th>
                <th
                  scope="col"
                  aria-sort={
                    sortKey === 'tue_amount' ? (sortAsc ? 'ascending' : 'descending') : undefined
                  }
                  className="py-2 px-2.5 font-medium text-right"
                >
                  {renderSortButton('周二额', 'tue_amount', true)}
                </th>
                <th
                  scope="col"
                  aria-sort={
                    sortKey === 'tue_vs_mon_ratio'
                      ? sortAsc
                        ? 'ascending'
                        : 'descending'
                      : undefined
                  }
                  className="py-2 px-2.5 font-medium text-right"
                >
                  {renderSortButton('周二/周一', 'tue_vs_mon_ratio', true)}
                </th>
                {showWednesdayCols && (
                  <>
                    <th
                      scope="col"
                      aria-sort={
                        sortKey === 'wed_amount'
                          ? sortAsc
                            ? 'ascending'
                            : 'descending'
                          : undefined
                      }
                      className="py-2 px-2.5 font-medium text-right"
                    >
                      {renderSortButton('周三额', 'wed_amount', true)}
                    </th>
                    <th
                      scope="col"
                      aria-sort={
                        sortKey === 'wed_vs_tue_ratio'
                          ? sortAsc
                            ? 'ascending'
                            : 'descending'
                          : undefined
                      }
                      className="py-2 px-2.5 font-medium text-right"
                    >
                      {renderSortButton('周三/周二', 'wed_vs_tue_ratio', true)}
                    </th>
                    <th
                      scope="col"
                      aria-sort={
                        sortKey === 'wed_vs_mon_ratio'
                          ? sortAsc
                            ? 'ascending'
                            : 'descending'
                          : undefined
                      }
                      className="py-2 px-2.5 font-medium text-right"
                    >
                      {renderSortButton('周三/周一', 'wed_vs_mon_ratio', true)}
                    </th>
                  </>
                )}
                {poolType === 'overlap' && <th scope="col" className="py-2 px-2.5 font-medium">入选窗口</th>}
                <th
                  scope="col"
                  aria-sort={
                    sortKey === 'mcap_yi' ? (sortAsc ? 'ascending' : 'descending') : undefined
                  }
                  className="py-2 px-2.5 font-medium text-right"
                >
                  {renderSortButton('市值(亿)', 'mcap_yi', true)}
                </th>
                <th scope="col" className="py-2 px-2.5 font-medium text-center">K 线</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-hairline">
              {filteredAndSorted.map((row, rowIdx) => {
                const rankVal = row.mon_amount_rank ?? row.mon_vol_rank;
                const wedVsTue =
                  row.wed_vs_tue_ratio ??
                  (row.wed_amount != null && row.tue_amount != null && row.tue_amount > 0
                    ? row.wed_amount / row.tue_amount
                    : null);
                const live = resolveWednesdayLiveQuote(
                  row,
                  liveQuotes[row.code],
                  marketState,
                  poolType,
                );
                return (
                  <tr
                    key={row.code}
                    onClick={() => {
                      const list = filteredAndSorted.map((x) =>
                        toStockRowFromWed(x, tagLabel, liveQuotes[x.code]),
                      );
                      onOpenKline(list[rowIdx], list, rowIdx);
                    }}
                    className="hover:bg-row-hover transition-colors cursor-pointer"
                  >
                    {onBatchAddToTheme && (
                      <td
                        className="py-2 px-2.5"
                        onClick={(e) => {
                          e.stopPropagation();
                        }}
                      >
                        <input
                          type="checkbox"
                          checked={selectedCodes.has(row.code)}
                          onChange={() => onToggleCode(row.code)}
                          aria-label={`选择 ${row.name}`}
                          className="rounded border-control cursor-pointer"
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
                      {rankVal != null ? `#${rankVal}` : '-'}
                    </td>
                    <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-ink bg-brand/5">
                      {live.price != null ? live.price.toFixed(2) : '-'}
                    </td>
                    <td
                      className={`py-2 px-2.5 text-right tabular-nums font-semibold bg-brand/5 ${pctColorClass(
                        live.changePct,
                        colorScheme,
                      )}`}
                    >
                      {formatPct(live.changePct)}
                    </td>
                    <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-ink bg-brand/5">
                      {formatAmountYuan(live.amountYuan)}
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
                    {showWednesdayCols && (
                      <>
                        <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                          {formatAmountYuan(row.wed_amount)}
                        </td>
                        <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-brand">
                          {wedVsTue != null ? `${wedVsTue.toFixed(2)}x` : '-'}
                        </td>
                        <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-ink">
                          {row.wed_vs_mon_ratio != null ? `${row.wed_vs_mon_ratio.toFixed(2)}x` : '-'}
                        </td>
                      </>
                    )}
                    {poolType === 'overlap' && (
                      <td className="py-2 px-2.5 whitespace-nowrap">
                        <div className="inline-flex items-center gap-1">
                          {row.in_tuesday_pool && (
                            <span className="px-1.5 py-0.5 rounded text-[10px] font-medium bg-canvas border border-hairline text-ink-secondary">
                              周二
                            </span>
                          )}
                          {row.in_wednesday_pool && (
                            <span className="px-1.5 py-0.5 rounded text-[10px] font-medium bg-brand/10 border border-brand/25 text-brand">
                              周三
                            </span>
                          )}
                        </div>
                      </td>
                    )}
                    <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                      {row.mcap_yi != null ? row.mcap_yi.toFixed(1) : '-'}
                    </td>
                    <td className="py-2 px-2.5 text-center">
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          const list = filteredAndSorted.map((x) =>
                            toStockRowFromWed(x, tagLabel, liveQuotes[x.code]),
                          );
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
    </section>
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
  onAddStocksToTheme,
  onDetailUpdated,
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

  // Live refresh & freeze states
  const [candidateRows, setCandidateRows] = useState<WednesdayCandidateRow[]>([]);
  const [tuesdayRows, setTuesdayRows] = useState<WednesdayStockRow[]>([]);
  const [wednesdayRows, setWednesdayRows] = useState<WednesdayStockRow[]>([]);
  const [overlapRows, setOverlapRows] = useState<WednesdayStockRow[]>([]);
  const [window2Frozen, setWindow2Frozen] = useState(false);
  const [window3Frozen, setWindow3Frozen] = useState(false);
  const [marketState, setMarketState] = useState<WednesdayMarketState | null>(null);
  const [tueAsOf, setTueAsOf] = useState('');
  const [wedAsOf, setWedAsOf] = useState('');
  const [tueRefreshedAt, setTueRefreshedAt] = useState('');
  const [wedRefreshedAt, setWedRefreshedAt] = useState('');
  const [quoteSource, setQuoteSource] = useState('');
  const [statusMessage, setStatusMessage] = useState('');
  const [refreshLoading, setRefreshLoading] = useState(false);
  const [refreshError, setRefreshError] = useState<string | null>(null);
  const [refreshIntervalSec, setRefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);
  const [liveQuotes, setLiveQuotes] = useState<Record<string, LiveQuote>>({});
  const [liveSource, setLiveSource] = useState<string>('');
  const [liveUpdatedAt, setLiveUpdatedAt] = useState<string>('');
  const [liveLoading, setLiveLoading] = useState(false);
  const [liveError, setLiveError] = useState<string | null>(null);
  const [liveRefreshIntervalSec, setLiveRefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);

  // Selections per window
  const [selectedOverlapCodes, setSelectedOverlapCodes] = useState<Set<string>>(new Set());
  const [selectedWedCodes, setSelectedWedCodes] = useState<Set<string>>(new Set());
  const [selectedTueCodes, setSelectedTueCodes] = useState<Set<string>>(new Set());
  const [selectedCandCodes, setSelectedCandCodes] = useState<Set<string>>(new Set());

  // Window 1 (Frozen Monday candidate pool) UI state
  const [showCandidatePool, setShowCandidatePool] = useState(true);
  const [candSearch, setCandSearch] = useState('');
  const [candSortKey, setCandSortKey] = useState<CandidateSortKey>('mon_amount_rank');
  const [candSortAsc, setCandSortAsc] = useState(true);
  const [candPage, setCandPage] = useState(1);
  const [candExportError, setCandExportError] = useState<string | null>(null);

  const refreshReqRef = useRef<{ id: number; inFlight: boolean }>({ id: 0, inFlight: false });
  const liveReqRef = useRef<{
    id: number;
    controller: AbortController | null;
    inFlight: boolean;
  }>({ id: 0, controller: null, inFlight: false });
  const liveQuotesRef = useRef<Record<string, LiveQuote>>({});
  const liveAutoFetchedRunIdRef = useRef<number | null>(null);
  const tuesdayRowsRef = useRef<WednesdayStockRow[]>(tuesdayRows);
  tuesdayRowsRef.current = tuesdayRows;
  const wednesdayRowsRef = useRef<WednesdayStockRow[]>(wednesdayRows);
  wednesdayRowsRef.current = wednesdayRows;
  const overlapRowsRef = useRef<WednesdayStockRow[]>(overlapRows);
  overlapRowsRef.current = overlapRows;
  const detailRef = useRef<WednesdayRunDetail | null>(detail);
  detailRef.current = detail;

  const handleRefreshWedLiveQuotes = useCallback(
    async (opts?: { skipIfInFlight?: boolean }) => {
      if (isStatic) return;
      const pools = [
        overlapRowsRef.current,
        wednesdayRowsRef.current,
        tuesdayRowsRef.current,
      ];
      const seen = new Set<string>();
      const queryItems: Array<{ code: string; tx_symbol: string }> = [];
      for (const pool of pools) {
        for (const r of pool) {
          const code = (r.code || '').trim();
          if (!code || seen.has(code)) continue;
          seen.add(code);
          queryItems.push({
            code,
            tx_symbol: r.tx_symbol || toAshareTxSymbol(code),
          });
        }
      }
      if (queryItems.length === 0) return;
      if (opts?.skipIfInFlight && liveReqRef.current.inFlight) return;

      liveReqRef.current.controller?.abort();
      const controller = new AbortController();
      const reqId = liveReqRef.current.id + 1;
      liveReqRef.current = { id: reqId, controller, inFlight: true };
      setLiveLoading(true);
      setLiveError(null);

      try {
        const { quotes, source } = await fetchLiveQuotes(queryItems, true, {
          signal: controller.signal,
        });
        if (liveReqRef.current.id !== reqId) return;
        liveQuotesRef.current = quotes;
        setLiveQuotes(quotes);
        setLiveSource(source);
        setLiveUpdatedAt(new Date().toLocaleTimeString('zh-CN', { hour12: false }));
      } catch (err: unknown) {
        if (
          liveReqRef.current.id !== reqId ||
          controller.signal.aborted ||
          (err instanceof DOMException && err.name === 'AbortError')
        ) {
          return;
        }
        setLiveError(err instanceof Error ? err.message : '周三见实时行情获取失败');
      } finally {
        if (liveReqRef.current.id === reqId) {
          liveReqRef.current.inFlight = false;
          setLiveLoading(false);
        }
      }
    },
    [isStatic],
  );

  const handleRefreshWednesday = useCallback(
    async (opts?: { skipIfInFlight?: boolean }) => {
      const cur = detailRef.current;
      if (!cur || isStatic) return;
      if (opts?.skipIfInFlight && refreshReqRef.current.inFlight) return;

      const reqId = refreshReqRef.current.id + 1;
      refreshReqRef.current = { id: reqId, inFlight: true };
      setRefreshLoading(true);
      setRefreshError(null);

      try {
        const res = await api.refreshWednesdayRun(cur.id);
        if (refreshReqRef.current.id !== reqId) return;
        const nextCands = res.candidate_pool || [];
        const nextTue = res.tuesday_pool || [];
        const nextWed = res.wednesday_pool || [];
        const nextOverlap = res.overlap_pool || [];
        tuesdayRowsRef.current = nextTue;
        wednesdayRowsRef.current = nextWed;
        overlapRowsRef.current = nextOverlap;
        setCandidateRows(nextCands);
        setTuesdayRows(nextTue);
        setWednesdayRows(nextWed);
        setOverlapRows(nextOverlap);
        setWindow2Frozen(Boolean(res.window2_frozen));
        setWindow3Frozen(Boolean(res.window3_frozen));
        setMarketState(res.market_state);
        setTueAsOf(res.tue_as_of_time || '');
        setWedAsOf(res.wed_as_of_time || '');
        setTueRefreshedAt(res.tue_refreshed_at || '');
        setWedRefreshedAt(res.wed_refreshed_at || '');
        setQuoteSource(res.quote_source || '');
        setStatusMessage(res.message || '');

        const nextQuotes: Record<string, LiveQuote> = {};
        const prevQuotes = liveQuotesRef.current;
        const seedRow = (r: WednesdayStockRow, isLiveToday: boolean, amt?: number | null) => {
          const code = (r.code || '').trim();
          if (!code) return;
          if (isLiveToday && Number.isFinite(r.close) && r.close > 0) {
            nextQuotes[code] = {
              code,
              price: r.close,
              changePct: r.change_pct != null && Number.isFinite(r.change_pct) ? r.change_pct : 0,
              amountYuan: amt != null && Number.isFinite(amt) && amt >= 0 ? amt : 0,
            };
          } else if (!nextQuotes[code] && prevQuotes[code]) {
            nextQuotes[code] = prevQuotes[code];
          }
        };

        for (const r of nextTue) {
          seedRow(r, res.market_state === 'tue_trading', r.tue_amount);
        }
        for (const r of nextWed) {
          seedRow(r, res.market_state === 'wed_trading', r.wed_amount);
        }
        for (const r of nextOverlap) {
          const isWedLive = res.market_state === 'wed_trading' && Boolean(r.in_wednesday_pool);
          const isTueLive = res.market_state === 'tue_trading';
          seedRow(
            r,
            isWedLive || isTueLive,
            isWedLive ? r.wed_amount : r.tue_amount,
          );
        }

        liveQuotesRef.current = nextQuotes;
        setLiveQuotes(nextQuotes);
        if (
          (res.market_state === 'tue_trading' || res.market_state === 'wed_trading') &&
          Object.keys(nextQuotes).length > 0
        ) {
          setLiveSource(res.quote_source || '后端实时');
          setLiveUpdatedAt(
            (res.market_state === 'wed_trading' ? res.wed_refreshed_at : res.tue_refreshed_at) ||
              new Date().toLocaleTimeString('zh-CN', { hour12: false }),
          );
          setLiveError(null);
        }

        const allActiveRows = [...nextOverlap, ...nextWed, ...nextTue];
        const hasMissingLiveQuote = allActiveRows.some(
          (r) => Boolean(r.code) && !nextQuotes[r.code],
        );
        if (hasMissingLiveQuote && liveAutoFetchedRunIdRef.current !== cur.id) {
          liveAutoFetchedRunIdRef.current = cur.id;
          void handleRefreshWedLiveQuotes();
        }

        onDetailUpdated?.({
          ...cur,
          candidate_pool: nextCands,
          tuesday_pool: nextTue,
          wednesday_pool: nextWed,
          overlap_pool: nextOverlap,
          window2_frozen: Boolean(res.window2_frozen),
          window3_frozen: Boolean(res.window3_frozen),
          tue_last_as_of_time: res.tue_as_of_time || cur.tue_last_as_of_time,
          tue_last_refreshed_at: res.tue_refreshed_at || cur.tue_last_refreshed_at,
          wed_last_as_of_time: res.wed_as_of_time || cur.wed_last_as_of_time,
          wed_last_refreshed_at: res.wed_refreshed_at || cur.wed_last_refreshed_at,
          stats: {
            ...cur.stats,
            tuesday_pool_count: res.tuesday_count,
            wednesday_pool_count: res.wednesday_count,
            overlap_count: res.overlap_count,
          },
        });
      } catch (err: unknown) {
        if (refreshReqRef.current.id !== reqId) return;
        setRefreshError(err instanceof Error ? err.message : '周三见实时刷新失败');
        const allActiveRows = [
          ...overlapRowsRef.current,
          ...wednesdayRowsRef.current,
          ...tuesdayRowsRef.current,
        ];
        if (
          liveAutoFetchedRunIdRef.current !== cur.id &&
          allActiveRows.some((r) => Boolean(r.code) && !liveQuotesRef.current[r.code])
        ) {
          liveAutoFetchedRunIdRef.current = cur.id;
          void handleRefreshWedLiveQuotes();
        }
      } finally {
        if (refreshReqRef.current.id === reqId) {
          refreshReqRef.current.inFlight = false;
          setRefreshLoading(false);
        }
      }
    },
    [isStatic, onDetailUpdated, handleRefreshWedLiveQuotes],
  );

  useEffect(() => {
    refreshReqRef.current.id += 1;
    refreshReqRef.current.inFlight = false;
    liveReqRef.current.controller?.abort();
    liveReqRef.current = { id: liveReqRef.current.id + 1, controller: null, inFlight: false };
    liveQuotesRef.current = {};
    liveAutoFetchedRunIdRef.current = null;
    setLiveQuotes({});
    setLiveSource('');
    setLiveUpdatedAt('');
    setLiveError(null);
    setLiveLoading(false);
    setRefreshError(null);
    setStatusMessage('');
    setCandPage(1);
    setSelectedOverlapCodes(new Set());
    setSelectedWedCodes(new Set());
    setSelectedTueCodes(new Set());
    setSelectedCandCodes(new Set());

    if (!detail) {
      tuesdayRowsRef.current = [];
      wednesdayRowsRef.current = [];
      overlapRowsRef.current = [];
      setCandidateRows([]);
      setTuesdayRows([]);
      setWednesdayRows([]);
      setOverlapRows([]);
      setWindow2Frozen(false);
      setWindow3Frozen(false);
      setMarketState(null);
      setTueAsOf('');
      setWedAsOf('');
      setTueRefreshedAt('');
      setWedRefreshedAt('');
      setQuoteSource('');
      return;
    }

    tuesdayRowsRef.current = detail.tuesday_pool || [];
    wednesdayRowsRef.current = detail.wednesday_pool || [];
    overlapRowsRef.current = detail.overlap_pool || [];
    setCandidateRows(detail.candidate_pool || []);
    setTuesdayRows(detail.tuesday_pool || []);
    setWednesdayRows(detail.wednesday_pool || []);
    setOverlapRows(detail.overlap_pool || []);
    setWindow2Frozen(Boolean(detail.window2_frozen));
    setWindow3Frozen(Boolean(detail.window3_frozen));
    setTueAsOf(detail.tue_last_as_of_time || '');
    setWedAsOf(detail.wed_last_as_of_time || '');
    setTueRefreshedAt(detail.tue_last_refreshed_at || '');
    setWedRefreshedAt(detail.wed_last_refreshed_at || '');
    setMarketState(null);
    if (!isStatic) {
      void handleRefreshWednesday();
    }

    return () => {
      liveReqRef.current.controller?.abort();
      liveReqRef.current.inFlight = false;
    };
  }, [detail?.id]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!detail) return;
    setCandidateRows(detail.candidate_pool || []);
    setTuesdayRows(detail.tuesday_pool || []);
    setWednesdayRows(detail.wednesday_pool || []);
    setOverlapRows(detail.overlap_pool || []);
    setWindow2Frozen(Boolean(detail.window2_frozen));
    setWindow3Frozen(Boolean(detail.window3_frozen));
  }, [
    detail?.candidate_pool,
    detail?.tuesday_pool,
    detail?.wednesday_pool,
    detail?.overlap_pool,
    detail?.window2_frozen,
    detail?.window3_frozen,
  ]);

  useEffect(() => {
    if (refreshIntervalSec <= 0 || !detail || isStatic) return;
    if (
      marketState === 'historical_closed' ||
      marketState === 'pre_market' ||
      marketState === 'tue_closed' ||
      marketState === 'wed_pre_market' ||
      marketState === 'wed_closed'
    ) {
      return;
    }
    const timer = window.setInterval(() => {
      void handleRefreshWednesday({ skipIfInFlight: true });
    }, refreshIntervalSec * 1000);
    return () => window.clearInterval(timer);
  }, [refreshIntervalSec, detail?.id, isStatic, marketState, handleRefreshWednesday]);

  const hasLivePoolRows =
    overlapRows.length > 0 || wednesdayRows.length > 0 || tuesdayRows.length > 0;
  useEffect(() => {
    if (liveRefreshIntervalSec <= 0 || !detail || isStatic || !hasLivePoolRows) return;
    const timer = window.setInterval(() => {
      void handleRefreshWedLiveQuotes({ skipIfInFlight: true });
    }, liveRefreshIntervalSec * 1000);
    return () => window.clearInterval(timer);
  }, [liveRefreshIntervalSec, detail?.id, isStatic, hasLivePoolRows, handleRefreshWedLiveQuotes]);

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
      if (error == null) setTopNError(null);
    }
  };

  const handleTopNBlur = () => {
    if (!topNTouched && topNInput.trim() === String(DEFAULT_WEDNESDAY_TOP_N)) return;
    setTopNTouched(true);
    setTopNError(parseWednesdayTopN(topNInput).error);
  };

  const toggleCodeIn =
    (setter: React.Dispatch<React.SetStateAction<Set<string>>>) => (code: string) => {
      setter((prev) => {
        const next = new Set(prev);
        if (next.has(code)) next.delete(code);
        else next.add(code);
        return next;
      });
    };

  const toggleAllIn =
    (setter: React.Dispatch<React.SetStateAction<Set<string>>>) =>
    (codes: string[], allSelected: boolean) => {
      setter((prev) => {
        const next = new Set(prev);
        if (allSelected) {
          codes.forEach((c) => next.delete(c));
        } else {
          codes.forEach((c) => next.add(c));
        }
        return next;
      });
    };

  const handleBatchAdd = (rows: { code: string; name: string }[], selected: Set<string>) => {
    if (!onAddStocksToTheme) return;
    const chosen = rows
      .filter((r) => selected.has(r.code))
      .map((r) => ({ symbol: r.code, name: r.name }));
    if (chosen.length > 0) onAddStocksToTheme(chosen);
  };

  const filteredCandidates = useMemo(() => {
    const q = candSearch.trim().toLowerCase();
    const list = q
      ? candidateRows.filter(
          (r) =>
            r.code.toLowerCase().includes(q) ||
            r.name.toLowerCase().includes(q) ||
            r.board.toLowerCase().includes(q) ||
            matchesStockTaxonomy(r, q),
        )
      : candidateRows;

    return [...list].sort((a, b) => {
      if (candSortKey === 'taxonomy') {
        const cmp = compareStockTaxonomy(a, b, candSortAsc);
        if (cmp !== 0) return cmp;
        return a.mon_amount_rank - b.mon_amount_rank;
      }
      const va = a[candSortKey];
      const vb = b[candSortKey];
      if (va == null && vb == null) return 0;
      if (va == null) return 1;
      if (vb == null) return -1;
      const diff = Number(va) - Number(vb);
      return candSortAsc ? diff : -diff;
    });
  }, [candidateRows, candSearch, candSortKey, candSortAsc]);

  const totalCandPages = Math.max(1, Math.ceil(filteredCandidates.length / CANDIDATE_PAGE_SIZE));
  const safeCandPage = Math.min(candPage, totalCandPages);
  const pagedCandidates = useMemo(() => {
    const start = (safeCandPage - 1) * CANDIDATE_PAGE_SIZE;
    return filteredCandidates.slice(start, start + CANDIDATE_PAGE_SIZE);
  }, [filteredCandidates, safeCandPage]);

  const handleCandSort = (key: CandidateSortKey) => {
    if (candSortKey === key) {
      setCandSortAsc((p) => !p);
    } else {
      setCandSortKey(key);
      setCandSortAsc(key === 'mon_amount_rank' || key === 'taxonomy');
    }
    setCandPage(1);
  };

  const handleExportCand = async (format: 'csv' | 'codes') => {
    if (!detail) return;
    setCandExportError(null);
    const ext = format === 'csv' ? 'csv' : 'txt';
    try {
      await downloadExportFile(
        api.getWednesdayExportUrl(detail.id, 'candidate', format),
        `wednesday_candidate_${detail.week_monday}.${ext}`,
        format === 'csv',
      );
    } catch (err: unknown) {
      setCandExportError(err instanceof Error ? err.message : '导出失败');
    }
  };

  const previewTopN = parseWednesdayTopN(topNInput).value ?? DEFAULT_WEDNESDAY_TOP_N;
  const isRunning = activeTask?.status === 'running';
  const isWednesdayTask = activeTask?.strategy === 'wednesday_see';
  const isWednesdayTaskRunning = isRunning && isWednesdayTask;
  const stats = detail?.stats || {};
  const availableWeeks = detail?.available_weeks || [];
  const stateBadge = detail
    ? marketStateBadge(marketState, detail.tue_date, detail.wed_date, tueAsOf, wedAsOf)
    : null;

  const candCodesVisible = useMemo(
    () => pagedCandidates.map((r) => r.code).filter(Boolean),
    [pagedCandidates],
  );
  const allCandSelected =
    candCodesVisible.length > 0 && candCodesVisible.every((c) => selectedCandCodes.has(c));

  const refreshToolbar = !isStatic ? (
    <div className="inline-flex items-center gap-1.5">
      <button
        type="button"
        disabled={refreshLoading}
        onClick={() => void handleRefreshWednesday()}
        className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand/10 hover:bg-brand/20 border border-brand/30 text-xs font-medium text-brand disabled:opacity-50 transition-colors cursor-pointer"
      >
        <RefreshCw className={`w-3.5 h-3.5 ${refreshLoading ? 'animate-spin' : ''}`} />
        {refreshLoading ? '刷新中...' : '刷新实时筛选'}
      </button>
      <select
        value={refreshIntervalSec}
        onChange={(e) => setRefreshIntervalSec(Number(e.target.value) as 0 | 10 | 30 | 60)}
        aria-label="周三见自动刷新间隔"
        title="自动刷新间隔"
        className="h-8 px-2 rounded-lg border border-control bg-canvas text-xs text-ink focus:outline-none focus:border-brand cursor-pointer"
      >
        <option value={0}>手动刷新</option>
        <option value={10}>每 10 秒</option>
        <option value={30}>每 30 秒</option>
        <option value={60}>每 60 秒</option>
      </select>
    </div>
  ) : null;

  return (
    <main className="flex-1 overflow-y-auto">
      <div className="max-w-[1480px] mx-auto p-4 space-y-4">
        {/* Control Card */}
        <section className="bg-surface border border-hairline rounded-xl p-4 space-y-3">
          <div className="flex flex-wrap items-start justify-between gap-4">
            <div className="space-y-1">
              <div className="flex items-center gap-2 flex-wrap">
                <span className="inline-flex items-center justify-center w-6 h-6 rounded-lg bg-brand/10 text-brand">
                  <Sparkles className="w-3.5 h-3.5" />
                </span>
                <h2 id={headingId} className="text-base font-semibold text-ink">
                  周三见 · 周一冻结 / 周二三实时成交额放大筛选
                </h2>
                <span className="px-2 py-0.5 rounded-full text-[11px] font-medium bg-canvas border border-hairline text-ink-secondary">
                  主板 + 创业板 + 科创板 · 剔除 ST / 北交所
                </span>
              </div>
              <p className="text-xs text-ink-secondary">
                <strong className="text-ink">窗口一（周一冻结）</strong>：取周一成交额{' '}
                <strong className="text-ink">Top {previewTopN}</strong> 中{' '}
                <strong className="text-ink">周一最高价 &gt; 前一交易日最高价</strong> 标的；
                <strong className="text-ink">窗口二（周二实时）</strong>：周二成交额 &gt; 周一，收盘冻结；
                <strong className="text-ink">窗口三（周三实时）</strong>：周三成交额 &gt; 周二，周三收盘后取{' '}
                <strong className="text-ink">窗口二 ∪ 窗口三</strong> 去重并集作为最终结果。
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
                        <option value="">最新可用周（默认）</option>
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
                      生成 / 冻结周三见候选池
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
            <TaskProgressBar task={activeTask} onDismiss={onDismissTask} />
          )}
        </section>

        {!detail ? (
          <section className="bg-surface border border-hairline rounded-xl py-16 px-4 text-center">
            <div className="max-w-lg mx-auto space-y-2">
              <p className="text-sm font-medium text-ink">尚未生成「周三见」候选池</p>
              <p className="text-xs text-ink-muted leading-relaxed">
                周一收盘后点击右上角「生成 / 冻结周三见候选池」，系统将冻结窗口一候选池；周二盘中实时更新窗口二并在收盘冻结；周三盘中实时更新窗口三并在收盘后取窗口二 ∪ 窗口三并集作为最终结果。
              </p>
            </div>
          </section>
        ) : (
          <>
            {/* Summary Metrics */}
            <section className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
              <div className="bg-surface border border-hairline rounded-xl p-3">
                <div className="text-[11px] text-ink-muted">基准交易周与数据源</div>
                <div className="text-xs font-semibold text-ink mt-1 tabular-nums">
                  {detail.mon_date} ~ {detail.wed_date}
                </div>
                <div className="text-[11px] text-ink-muted mt-0.5 truncate">
                  {detail.data_source || '在线行情'} · {detail.duration_sec.toFixed(1)}s
                </div>
              </div>

              <div className="bg-surface border border-hairline rounded-xl p-3">
                <div className="text-[11px] text-ink-muted flex items-center gap-1">
                  <Lock className="w-3 h-3 text-ink-muted" />
                  窗口一 · 周一冻结候选池
                </div>
                <div className="text-lg font-semibold text-ink mt-0.5 tabular-nums">
                  {candidateRows.length > 0
                    ? candidateRows.length
                    : (stats.monday_pool_count ?? 0)}
                  <span className="text-xs font-normal text-ink-muted ml-1">只</span>
                </div>
                <div className="text-[11px] text-ink-muted">
                  Top {stats.monday_top_count ?? detail.top_n ?? 1500} 中 周一高 &gt; 前高
                </div>
              </div>

              <div className="bg-surface border border-hairline rounded-xl p-3">
                <div className="text-[11px] text-ink-secondary font-medium flex items-center gap-1">
                  {window2Frozen && <Lock className="w-3 h-3 text-brand" />}
                  窗口二 · 周二额 &gt; 周一
                </div>
                <div className="text-lg font-semibold text-ink mt-0.5 tabular-nums">
                  {tuesdayRows.length}
                  <span className="text-xs font-normal text-ink-muted ml-1">只</span>
                </div>
                <div className="text-[11px] text-ink-muted tabular-nums">
                  {window2Frozen
                    ? `周二收盘已冻结（${tueAsOf || '15:00'}）`
                    : tueAsOf
                      ? `周二盘中 ${tueAsOf}`
                      : `待周二（${detail.tue_date}）盘中筛选`}
                </div>
              </div>

              <div className="bg-surface border border-brand/40 rounded-xl p-3">
                <div className="text-[11px] text-brand font-medium flex items-center gap-1">
                  <TrendingUp className="w-3 h-3" />
                  窗口三 ({wednesdayRows.length}) / 最终并集 ({overlapRows.length})
                </div>
                <div className="text-lg font-bold text-brand mt-0.5 tabular-nums">
                  {overlapRows.length}
                  <span className="text-xs font-normal ml-1">只</span>
                  <span className="text-xs font-normal text-ink-muted ml-2">
                    （周三实时 {wednesdayRows.length} 只）
                  </span>
                </div>
                <div className="text-[11px] text-ink-muted tabular-nums">
                  {window3Frozen
                    ? `周三收盘已并集锁定（${wedAsOf || '15:00'}）`
                    : wedAsOf
                      ? `周三盘中 ${wedAsOf}（收盘取并集）`
                      : `待周三（${detail.wed_date}）盘中与收盘并集`}
                </div>
              </div>
            </section>

            {/* Shared Live Refresh & Status Strip */}
            {(refreshError || liveError || statusMessage) && (
              <div className="space-y-2">
                {refreshError && (
                  <div className="px-3.5 py-2.5 rounded-xl bg-crimson/10 border border-crimson/30 text-xs text-crimson">
                    {refreshError}
                  </div>
                )}
                {liveError && (
                  <div className="px-3.5 py-2.5 rounded-xl bg-crimson/10 border border-crimson/30 text-xs text-crimson">
                    {liveError}
                  </div>
                )}
                {statusMessage && (
                  <div className="px-3.5 py-2.5 rounded-xl bg-surface border border-hairline text-xs text-ink-secondary flex items-center justify-between gap-3">
                    <span>{statusMessage}</span>
                    {stateBadge && (
                      <span
                        className={`inline-flex items-center px-2 py-0.5 rounded-full text-[11px] font-medium border shrink-0 ${stateBadge.cls}`}
                      >
                        {stateBadge.label}
                      </span>
                    )}
                  </div>
                )}
              </div>
            )}

            {/* Final Union Pool: Window 2 ∪ Window 3 */}
            <PoolWindowSection
              title="最终结果 · 窗口二 ∪ 窗口三并集"
              subtitle={`周三（${detail.wed_date}）收盘结束后，将窗口二与窗口三标的按代码去重合并作为本周最终池${
                wedRefreshedAt ? ` · ${quoteSource || '实时'}更新于 ${wedRefreshedAt}` : ''
              }`}
              badge={
                window3Frozen ? (
                  <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-medium bg-brand/10 text-brand border border-brand/30">
                    <Lock className="w-3 h-3" />
                    周三收盘已锁定并集
                  </span>
                ) : stateBadge ? (
                  <span
                    className={`inline-flex items-center px-2 py-0.5 rounded-full text-[11px] font-medium border ${stateBadge.cls}`}
                  >
                    {stateBadge.label}
                  </span>
                ) : null
              }
              accent
              rows={overlapRows}
              poolType="overlap"
              runId={detail.id}
              weekMonday={detail.week_monday}
              isStatic={isStatic}
              emptyText={
                window3Frozen
                  ? '本周窗口二与窗口三均无符合条件的标的'
                  : '周三收盘（15:00）后自动将窗口二与窗口三标的取并集去重写入此处；盘中请查看下方窗口二与窗口三'
              }
              colorScheme={colorScheme}
              defaultSortKey="wed_vs_mon_ratio"
              showWednesdayCols
              liveQuotes={liveQuotes}
              marketState={marketState}
              liveLoading={liveLoading}
              liveSource={liveSource}
              liveUpdatedAt={liveUpdatedAt}
              liveRefreshIntervalSec={liveRefreshIntervalSec}
              onRefreshLiveQuotes={() => void handleRefreshWedLiveQuotes()}
              onLiveRefreshIntervalChange={setLiveRefreshIntervalSec}
              headerExtra={refreshToolbar}
              selectedCodes={selectedOverlapCodes}
              onToggleCode={toggleCodeIn(setSelectedOverlapCodes)}
              onToggleAll={toggleAllIn(setSelectedOverlapCodes)}
              onBatchAddToTheme={
                onAddStocksToTheme
                  ? () => handleBatchAdd(overlapRows, selectedOverlapCodes)
                  : undefined
              }
              onOpenKline={onOpenKline}
            />

            {/* Window 3: Wednesday Live (wed_amount > tue_amount) */}
            <PoolWindowSection
              title="窗口三 · 周三放量池（周三成交额 > 周二成交额）"
              subtitle={`周三（${detail.wed_date}）盘中对比冻结候选池当日成交额与周二全天成交额${
                wedRefreshedAt ? ` · 更新于 ${wedRefreshedAt}` : ''
              }`}
              badge={
                window3Frozen ? (
                  <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-medium bg-brand/10 text-brand border border-brand/30">
                    <Lock className="w-3 h-3" />
                    周三收盘已冻结
                  </span>
                ) : undefined
              }
              rows={wednesdayRows}
              poolType="wednesday"
              runId={detail.id}
              weekMonday={detail.week_monday}
              isStatic={isStatic}
              emptyText={
                marketState === 'wed_trading'
                  ? '当前暂无「周三成交额 > 周二」标的'
                  : `待周三（${detail.wed_date}）09:25 后实时筛入窗口三`
              }
              colorScheme={colorScheme}
              defaultSortKey="wed_vs_mon_ratio"
              showWednesdayCols
              liveQuotes={liveQuotes}
              marketState={marketState}
              liveLoading={liveLoading}
              liveSource={liveSource}
              liveUpdatedAt={liveUpdatedAt}
              liveRefreshIntervalSec={liveRefreshIntervalSec}
              onRefreshLiveQuotes={() => void handleRefreshWedLiveQuotes()}
              onLiveRefreshIntervalChange={setLiveRefreshIntervalSec}
              selectedCodes={selectedWedCodes}
              onToggleCode={toggleCodeIn(setSelectedWedCodes)}
              onToggleAll={toggleAllIn(setSelectedWedCodes)}
              onBatchAddToTheme={
                onAddStocksToTheme
                  ? () => handleBatchAdd(wednesdayRows, selectedWedCodes)
                  : undefined
              }
              onOpenKline={onOpenKline}
            />

            {/* Window 2: Tuesday Live / Frozen (tue_amount > mon_amount) */}
            <PoolWindowSection
              title="窗口二 · 周二放量池（周二成交额 > 周一成交额）"
              subtitle={`周二（${detail.tue_date}）盘中实时筛出超周一成交额标的，周二收盘后冻结供周三对比与并集使用${
                tueRefreshedAt ? ` · 周二更新于 ${tueRefreshedAt}` : ''
              }`}
              badge={
                window2Frozen ? (
                  <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-medium bg-brand/10 text-brand border border-brand/30">
                    <Lock className="w-3 h-3" />
                    周二收盘已冻结
                  </span>
                ) : undefined
              }
              rows={tuesdayRows}
              poolType="tuesday"
              runId={detail.id}
              weekMonday={detail.week_monday}
              isStatic={isStatic}
              emptyText={
                marketState === 'tue_trading'
                  ? '当前暂无「周二成交额 > 周一」标的'
                  : `待周二（${detail.tue_date}）09:25 后实时筛入窗口二`
              }
              colorScheme={colorScheme}
              defaultSortKey="tue_vs_mon_ratio"
              showWednesdayCols={false}
              liveQuotes={liveQuotes}
              marketState={marketState}
              liveLoading={liveLoading}
              liveSource={liveSource}
              liveUpdatedAt={liveUpdatedAt}
              liveRefreshIntervalSec={liveRefreshIntervalSec}
              onRefreshLiveQuotes={() => void handleRefreshWedLiveQuotes()}
              onLiveRefreshIntervalChange={setLiveRefreshIntervalSec}
              selectedCodes={selectedTueCodes}
              onToggleCode={toggleCodeIn(setSelectedTueCodes)}
              onToggleAll={toggleAllIn(setSelectedTueCodes)}
              onBatchAddToTheme={
                onAddStocksToTheme
                  ? () => handleBatchAdd(tuesdayRows, selectedTueCodes)
                  : undefined
              }
              onOpenKline={onOpenKline}
            />

            {/* Window 1: Frozen Monday Candidate Pool (Collapsible + Paginated) */}
            <section className="bg-surface border border-hairline rounded-xl p-4 space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <button
                  type="button"
                  onClick={() => setShowCandidatePool((p) => !p)}
                  className="inline-flex items-center gap-2 text-left cursor-pointer group"
                >
                  <span className="inline-flex items-center justify-center w-5 h-5 rounded-md bg-canvas border border-hairline text-ink-secondary">
                    <Layers className="w-3.5 h-3.5" />
                  </span>
                  <span className="text-sm font-semibold text-ink group-hover:text-brand transition-colors">
                    窗口一 · 周一收盘冻结候选池（{candidateRows.length} 只）
                  </span>
                  <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] bg-canvas border border-hairline text-ink-muted">
                    <Lock className="w-3 h-3" />
                    只读冻结池
                  </span>
                  {showCandidatePool ? (
                    <ChevronUp className="w-4 h-4 text-ink-muted" />
                  ) : (
                    <ChevronDown className="w-4 h-4 text-ink-muted" />
                  )}
                </button>

                {showCandidatePool && candidateRows.length > 0 && (
                  <div className="flex flex-wrap items-center gap-2">
                    <div className="relative">
                      <Search className="w-3.5 h-3.5 text-ink-muted absolute left-2.5 top-1/2 -translate-y-1/2" />
                      <input
                        type="text"
                        value={candSearch}
                        onChange={(e) => {
                          setCandSearch(e.target.value);
                          setCandPage(1);
                        }}
                        placeholder="搜索代码 / 名称 / 板块 / 主题"
                        className="h-8 pl-8 pr-3 rounded-lg border border-control bg-canvas text-xs text-ink placeholder:text-ink-muted focus:outline-none focus:border-brand w-52"
                      />
                    </div>

                    {!isStatic && onAddStocksToTheme && selectedCandCodes.size > 0 && (
                      <button
                        type="button"
                        onClick={() => handleBatchAdd(candidateRows, selectedCandCodes)}
                        className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand hover:bg-brand/90 text-xs font-semibold text-white transition-colors cursor-pointer"
                      >
                        <FolderPlus className="w-3.5 h-3.5" />
                        批量加入主题 ({selectedCandCodes.size})
                      </button>
                    )}

                    {!isStatic && (
                      <>
                        <button
                          type="button"
                          onClick={() => void handleExportCand('csv')}
                          className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
                        >
                          <Download className="w-3.5 h-3.5" />
                          导出 CSV
                        </button>
                        <button
                          type="button"
                          onClick={() => void handleExportCand('codes')}
                          className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
                        >
                          <FileText className="w-3.5 h-3.5" />
                          导出代码
                        </button>
                      </>
                    )}
                  </div>
                )}
              </div>

              {candExportError && (
                <div className="px-3 py-2 rounded-lg bg-crimson/10 border border-crimson/30 text-xs text-crimson">
                  {candExportError}
                </div>
              )}

              {showCandidatePool &&
                (candidateRows.length === 0 ? (
                  <div className="py-8 text-center text-xs text-ink-muted border border-dashed border-hairline rounded-lg">
                    该历史记录为旧版全量归档，未单独保存窗口一候选池快照
                  </div>
                ) : filteredCandidates.length === 0 ? (
                  <div className="py-8 text-center text-xs text-ink-muted border border-dashed border-hairline rounded-lg">
                    无匹配搜索条件的候选标的
                  </div>
                ) : (
                  <div className="space-y-2">
                    <div className="overflow-x-auto border border-hairline rounded-lg max-h-[520px]">
                      <table className="w-full text-xs text-left border-collapse">
                        <thead className="sticky top-0 z-10 bg-canvas">
                          <tr className="border-b border-hairline text-ink-secondary whitespace-nowrap">
                            {onAddStocksToTheme && (
                              <th className="py-2 px-2.5 w-8">
                                <input
                                  type="checkbox"
                                  checked={allCandSelected}
                                  onChange={() =>
                                    toggleAllIn(setSelectedCandCodes)(
                                      candCodesVisible,
                                      allCandSelected,
                                    )
                                  }
                                  aria-label="全选当前页窗口一"
                                  className="rounded border-control cursor-pointer"
                                />
                              </th>
                            )}
                            <th className="py-2 px-3 font-medium">代码 / 名称</th>
                            <th className="py-2 px-2.5 font-medium">板块</th>
                            <th
                              aria-sort={
                                candSortKey === 'taxonomy'
                                  ? candSortAsc
                                    ? 'ascending'
                                    : 'descending'
                                  : 'none'
                              }
                              className="py-2 px-2.5 font-medium"
                            >
                              <button
                                type="button"
                                onClick={() => handleCandSort('taxonomy')}
                                className="inline-flex items-center gap-1 hover:text-ink cursor-pointer"
                              >
                                行业 / 主题
                                {candSortKey === 'taxonomy' && (
                                  <span className="text-brand">{candSortAsc ? '↑' : '↓'}</span>
                                )}
                              </button>
                            </th>
                            <th
                              aria-sort={
                                candSortKey === 'mon_amount_rank'
                                  ? candSortAsc
                                    ? 'ascending'
                                    : 'descending'
                                  : 'none'
                              }
                              className="py-2 px-2.5 font-medium text-right"
                            >
                              <button
                                type="button"
                                onClick={() => handleCandSort('mon_amount_rank')}
                                className="inline-flex items-center justify-end gap-1 w-full hover:text-ink cursor-pointer"
                              >
                                周一额排
                                {candSortKey === 'mon_amount_rank' && (
                                  <span className="text-brand">{candSortAsc ? '↑' : '↓'}</span>
                                )}
                              </button>
                            </th>
                            <th className="py-2 px-2.5 font-medium text-right">
                              <button
                                type="button"
                                onClick={() => handleCandSort('mon_close')}
                                className="inline-flex items-center justify-end gap-1 w-full hover:text-ink cursor-pointer"
                              >
                                周一收盘
                                {candSortKey === 'mon_close' && (
                                  <span className="text-brand">{candSortAsc ? '↑' : '↓'}</span>
                                )}
                              </button>
                            </th>
                            <th className="py-2 px-2.5 font-medium text-right">
                              <button
                                type="button"
                                onClick={() => handleCandSort('mon_change_pct')}
                                className="inline-flex items-center justify-end gap-1 w-full hover:text-ink cursor-pointer"
                              >
                                周一涨跌
                                {candSortKey === 'mon_change_pct' && (
                                  <span className="text-brand">{candSortAsc ? '↑' : '↓'}</span>
                                )}
                              </button>
                            </th>
                            <th className="py-2 px-2.5 font-medium text-right">
                              <button
                                type="button"
                                onClick={() => handleCandSort('mon_high')}
                                className="inline-flex items-center justify-end gap-1 w-full hover:text-ink cursor-pointer"
                              >
                                周一最高
                                {candSortKey === 'mon_high' && (
                                  <span className="text-brand">{candSortAsc ? '↑' : '↓'}</span>
                                )}
                              </button>
                            </th>
                            <th className="py-2 px-2.5 font-medium text-right">
                              <button
                                type="button"
                                onClick={() => handleCandSort('prev_high')}
                                className="inline-flex items-center justify-end gap-1 w-full hover:text-ink cursor-pointer"
                              >
                                前交易日高
                                {candSortKey === 'prev_high' && (
                                  <span className="text-brand">{candSortAsc ? '↑' : '↓'}</span>
                                )}
                              </button>
                            </th>
                            <th className="py-2 px-2.5 font-medium text-right">
                              <button
                                type="button"
                                onClick={() => handleCandSort('mon_amount')}
                                className="inline-flex items-center justify-end gap-1 w-full hover:text-ink cursor-pointer"
                              >
                                周一成交额
                                {candSortKey === 'mon_amount' && (
                                  <span className="text-brand">{candSortAsc ? '↑' : '↓'}</span>
                                )}
                              </button>
                            </th>
                            <th className="py-2 px-2.5 font-medium text-right">
                              <button
                                type="button"
                                onClick={() => handleCandSort('tue_amount')}
                                className="inline-flex items-center justify-end gap-1 w-full hover:text-ink cursor-pointer"
                              >
                                周二成交额
                                {candSortKey === 'tue_amount' && (
                                  <span className="text-brand">{candSortAsc ? '↑' : '↓'}</span>
                                )}
                              </button>
                            </th>
                            <th className="py-2 px-2.5 font-medium text-right">
                              <button
                                type="button"
                                onClick={() => handleCandSort('mcap_yi')}
                                className="inline-flex items-center justify-end gap-1 w-full hover:text-ink cursor-pointer"
                              >
                                市值(亿)
                                {candSortKey === 'mcap_yi' && (
                                  <span className="text-brand">{candSortAsc ? '↑' : '↓'}</span>
                                )}
                              </button>
                            </th>
                            <th className="py-2 px-2.5 font-medium text-center">K 线</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-hairline">
                          {pagedCandidates.map((row, rowIdx) => (
                            <tr
                              key={row.code}
                              onClick={() => {
                                const list = pagedCandidates.map(toStockRowFromCandidate);
                                onOpenKline(list[rowIdx], list, rowIdx);
                              }}
                              className="hover:bg-row-hover transition-colors cursor-pointer"
                            >
                              {onAddStocksToTheme && (
                                <td
                                  className="py-2 px-2.5"
                                  onClick={(e) => {
                                    e.stopPropagation();
                                  }}
                                >
                                  <input
                                    type="checkbox"
                                    checked={selectedCandCodes.has(row.code)}
                                    onChange={() => toggleCodeIn(setSelectedCandCodes)(row.code)}
                                    aria-label={`选择 ${row.name}`}
                                    className="rounded border-control cursor-pointer"
                                  />
                                </td>
                              )}
                              <td className="py-2 px-3 whitespace-nowrap">
                                <div className="font-semibold text-ink">{row.name}</div>
                                <div className="text-[11px] text-ink-muted tabular-nums">
                                  {row.code}
                                </div>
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
                              <td className="py-2 px-2.5 text-right tabular-nums font-medium text-ink">
                                {Number.isFinite(row.mon_close) ? row.mon_close.toFixed(2) : '-'}
                              </td>
                              <td
                                className={`py-2 px-2.5 text-right tabular-nums font-medium ${pctColorClass(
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
                              <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                                {formatAmountYuan(row.mon_amount)}
                              </td>
                              <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                                {formatAmountYuan(row.tue_amount)}
                              </td>
                              <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                                {row.mcap_yi != null ? row.mcap_yi.toFixed(1) : '-'}
                              </td>
                              <td className="py-2 px-2.5 text-center">
                                <button
                                  type="button"
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    const list = pagedCandidates.map(toStockRowFromCandidate);
                                    onOpenKline(list[rowIdx], list, rowIdx);
                                  }}
                                  title="查看 K 线"
                                  className="inline-flex items-center justify-center w-7 h-7 rounded-md hover:bg-brand/10 text-ink-muted hover:text-brand transition-colors cursor-pointer"
                                >
                                  <LineChart className="w-3.5 h-3.5" />
                                </button>
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>

                    {totalCandPages > 1 && (
                      <div className="flex items-center justify-between text-xs text-ink-muted pt-1">
                        <span>
                          共 {filteredCandidates.length} 只（第 {safeCandPage} / {totalCandPages}{' '}
                          页）
                        </span>
                        <div className="inline-flex items-center gap-1.5">
                          <button
                            type="button"
                            disabled={safeCandPage <= 1}
                            onClick={() => setCandPage((p) => Math.max(1, p - 1))}
                            className="h-7 px-2.5 rounded border border-control bg-surface hover:bg-row-hover disabled:opacity-40 cursor-pointer"
                          >
                            上一页
                          </button>
                          <button
                            type="button"
                            disabled={safeCandPage >= totalCandPages}
                            onClick={() => setCandPage((p) => Math.min(totalCandPages, p + 1))}
                            className="h-7 px-2.5 rounded border border-control bg-surface hover:bg-row-hover disabled:opacity-40 cursor-pointer"
                          >
                            下一页
                          </button>
                        </div>
                      </div>
                    )}
                  </div>
                ))}
            </section>
          </>
        )}
      </div>
    </main>
  );
};
