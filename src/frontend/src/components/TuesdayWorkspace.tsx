import React, { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import {
  Calendar,
  ChevronDown,
  ChevronUp,
  Download,
  FileText,
  Flame,
  FolderPlus,
  LineChart,
  Lock,
  Play,
  Plus,
  RefreshCw,
  Search,
} from 'lucide-react';
import { api, downloadExportFile } from '../api/client';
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
  TuesdayCandidateRow,
  TuesdayMarketState,
  TuesdayMatchedRow,
  TuesdayRunDetail,
} from '../types/screener';

interface TuesdayWorkspaceProps {
  detail: TuesdayRunDetail | null;
  activeTask?: TaskStatus | null;
  colorScheme: ColorScheme;
  onStartRun?: (opts: { use_proxy: boolean; top_n?: number; week_monday?: string }) => void;
  onCancelTask?: () => void;
  onDismissTask?: () => void;
  onOpenKline: (stock: StockRow, list?: StockRow[], index?: number) => void;
  onAddStocksToTheme?: (stocks: { symbol: string; name: string }[]) => void;
  onDetailUpdated?: (detail: TuesdayRunDetail) => void;
}

const DEFAULT_TUESDAY_TOP_N = 2500;
const MAX_TUESDAY_TOP_N = 10000;
const CANDIDATE_PAGE_SIZE = 100;

function parseTuesdayTopN(raw: string): { value: number | null; error: string | null } {
  const trimmed = raw.trim();
  if (!/^\d+$/.test(trimmed)) {
    return {
      value: null,
      error: `请输入 1 ~ ${MAX_TUESDAY_TOP_N} 的整数`,
    };
  }
  const num = Number(trimmed);
  if (!Number.isSafeInteger(num) || num < 1 || num > MAX_TUESDAY_TOP_N) {
    return {
      value: null,
      error: `Top 股票数需在 1 ~ ${MAX_TUESDAY_TOP_N} 之间`,
    };
  }
  return { value: num, error: null };
}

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

function formatSignedAmountYuan(amountYuan: number | null | undefined): string {
  if (amountYuan == null || Number.isNaN(amountYuan)) return '-';
  const sign = amountYuan > 0 ? '+' : '';
  return `${sign}${formatAmountYuan(amountYuan)}`;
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

function toStockRowFromCandidate(r: TuesdayCandidateRow): StockRow {
  return {
    code: r.code,
    symbol: r.symbol,
    name: r.name,
    board: r.board,
    industry: r.industry ?? undefined,
    core_themes: r.core_themes ?? undefined,
    user_themes: r.user_themes ?? undefined,
    close: r.mon_close,
    change_pct: r.mon_change_pct ?? 0,
    pattern_tag: '周二见候选',
    stop_loss_7pct: Number((r.mon_close * 0.93).toFixed(2)),
    mcap_yi: r.mcap_yi ?? undefined,
  };
}

function toStockRowFromMatched(r: TuesdayMatchedRow): StockRow {
  const px = r.tue_price || r.mon_close;
  return {
    code: r.code,
    symbol: r.symbol,
    name: r.name,
    board: r.board,
    industry: r.industry ?? undefined,
    core_themes: r.core_themes ?? undefined,
    user_themes: r.user_themes ?? undefined,
    close: px,
    change_pct: r.tue_change_pct ?? r.mon_change_pct ?? 0,
    pattern_tag: '周二见放量',
    stop_loss_7pct: Number((px * 0.93).toFixed(2)),
    mcap_yi: r.mcap_yi ?? undefined,
  };
}

type MatchedSortKey =
  | 'taxonomy'
  | 'tue_vs_mon_same_time_ratio'
  | 'diff_amount'
  | 'tue_cum_amount'
  | 'mon_same_time_amount'
  | 'tue_vs_mon_full_ratio'
  | 'tue_price'
  | 'tue_change_pct'
  | 'mon_amount_rank'
  | 'mon_amount'
  | 'mcap_yi';

type CandidateSortKey =
  | 'taxonomy'
  | 'mon_amount_rank'
  | 'mon_amount'
  | 'mon_close'
  | 'mon_change_pct'
  | 'mon_high'
  | 'prev_high'
  | 'high_diff_pct'
  | 'mcap_yi';

function marketStateBadge(state: TuesdayMarketState | null, tueDate: string, asOfTime: string) {
  switch (state) {
    case 'trading':
      return {
        label: `周二盘中实时 · 对标时刻 ${asOfTime || '--:--'}`,
        cls: 'bg-emerald/10 text-emerald border-emerald/30',
      };
    case 'closed':
      return {
        label: `周二已收盘 · 对标 ${asOfTime || '15:00'}`,
        cls: 'bg-brand/10 text-brand border-brand/30',
      };
    case 'historical_closed':
      return {
        label: `历史周二归档（${tueDate}）· 对标 ${asOfTime || '15:00'}`,
        cls: 'bg-canvas text-ink-secondary border-hairline',
      };
    case 'pre_market':
    default:
      return {
        label: `待周二（${tueDate}）开盘后实时对比`,
        cls: 'bg-[#FFFBEB] text-[#B45309] border-[#FDE68A]',
      };
  }
}

export const TuesdayWorkspace: React.FC<TuesdayWorkspaceProps> = ({
  detail,
  activeTask,
  colorScheme,
  onStartRun,
  onCancelTask,
  onDismissTask,
  onOpenKline,
  onAddStocksToTheme,
  onDetailUpdated,
}) => {
  const [selectedWeekMonday, setSelectedWeekMonday] = useState<string>('');
  const [topNInput, setTopNInput] = useState<string>(String(DEFAULT_TUESDAY_TOP_N));
  const [topNTouched, setTopNTouched] = useState(false);
  const [topNError, setTopNError] = useState<string | null>(null);
  const topNInputRef = useRef<HTMLInputElement>(null);
  const headingId = useId();
  const topNId = useId();
  const topNErrorId = useId();
  const weekSelectId = useId();

  // Window 2 (Tuesday intraday dynamic filter) state
  const [matchedRows, setMatchedRows] = useState<TuesdayMatchedRow[]>([]);
  const [marketState, setMarketState] = useState<TuesdayMarketState | null>(null);
  const [asOfTime, setAsOfTime] = useState<string>('');
  const [quoteSource, setQuoteSource] = useState<string>('');
  const [refreshedAt, setRefreshedAt] = useState<string>('');
  const [statusMessage, setStatusMessage] = useState<string>('');
  const [refreshLoading, setRefreshLoading] = useState(false);
  const [refreshError, setRefreshError] = useState<string | null>(null);
  const [refreshIntervalSec, setRefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);
  const [matchedSearch, setMatchedSearch] = useState('');
  const [matchedSortKey, setMatchedSortKey] = useState<MatchedSortKey>('tue_vs_mon_same_time_ratio');
  const [matchedSortAsc, setMatchedSortAsc] = useState(false);
  const [matchedExportError, setMatchedExportError] = useState<string | null>(null);
  const [selectedMatchedCodes, setSelectedMatchedCodes] = useState<Set<string>>(new Set());

  // Window 1 (Frozen Monday candidate pool) state
  const [showCandidatePool, setShowCandidatePool] = useState(true);
  const [candSearch, setCandSearch] = useState('');
  const [candSortKey, setCandSortKey] = useState<CandidateSortKey>('mon_amount_rank');
  const [candSortAsc, setCandSortAsc] = useState(true);
  const [candPage, setCandPage] = useState(1);
  const [candExportError, setCandExportError] = useState<string | null>(null);
  const [selectedCandCodes, setSelectedCandCodes] = useState<Set<string>>(new Set());

  const refreshReqRef = useRef<{ id: number; inFlight: boolean }>({ id: 0, inFlight: false });
  const detailRef = useRef<TuesdayRunDetail | null>(detail);
  detailRef.current = detail;

  const handleRefreshTuesday = useCallback(async (opts?: { skipIfInFlight?: boolean }) => {
    const cur = detailRef.current;
    if (!cur) return;
    if (opts?.skipIfInFlight && refreshReqRef.current.inFlight) return;

    const reqId = refreshReqRef.current.id + 1;
    refreshReqRef.current = { id: reqId, inFlight: true };
    setRefreshLoading(true);
    setRefreshError(null);

    try {
      const res = await api.refreshTuesdayRun(cur.id);
      if (refreshReqRef.current.id !== reqId) return;
      setMatchedRows(res.matched_pool || []);
      setMarketState(res.market_state);
      setAsOfTime(res.as_of_time || '');
      setQuoteSource(res.quote_source || '');
      setRefreshedAt(res.refreshed_at || '');
      setStatusMessage(res.message || '');
      onDetailUpdated?.({
        ...cur,
        matched_pool: res.matched_pool || [],
        last_as_of_time: res.as_of_time || cur.last_as_of_time,
        last_refreshed_at: res.refreshed_at || cur.last_refreshed_at,
        stats: {
          ...cur.stats,
          matched_count: res.matched_count,
        },
      });
    } catch (err: unknown) {
      if (refreshReqRef.current.id !== reqId) return;
      setRefreshError(err instanceof Error ? err.message : '周二同期对比刷新失败');
    } finally {
      if (refreshReqRef.current.id === reqId) {
        refreshReqRef.current.inFlight = false;
        setRefreshLoading(false);
      }
    }
  }, [onDetailUpdated]);

  // Sync local Window 2 state when switching between frozen runs, then perform an initial refresh.
  useEffect(() => {
    refreshReqRef.current.id += 1;
    refreshReqRef.current.inFlight = false;
    setRefreshError(null);
    setStatusMessage('');
    setCandPage(1);
    setSelectedMatchedCodes(new Set());
    setSelectedCandCodes(new Set());

    if (!detail) {
      setMatchedRows([]);
      setMarketState(null);
      setAsOfTime('');
      setQuoteSource('');
      setRefreshedAt('');
      return;
    }

    setMatchedRows(detail.matched_pool || []);
    setAsOfTime(detail.last_as_of_time || '');
    setRefreshedAt(detail.last_refreshed_at || '');
    setMarketState(null);
    void handleRefreshTuesday();
  }, [detail?.id]); // eslint-disable-line react-hooks/exhaustive-deps

  // Keep matchedRows in sync when parent detail updates (e.g., user_themes refreshed after tagging).
  useEffect(() => {
    if (!detail) return;
    setMatchedRows(detail.matched_pool || []);
  }, [detail?.matched_pool]);

  // Auto-refresh interval during Tuesday trading hours.
  useEffect(() => {
    if (refreshIntervalSec <= 0 || !detail) return;
    if (marketState === 'historical_closed' || marketState === 'pre_market') return;
    const timer = window.setInterval(() => {
      void handleRefreshTuesday({ skipIfInFlight: true });
    }, refreshIntervalSec * 1000);
    return () => window.clearInterval(timer);
  }, [refreshIntervalSec, detail?.id, marketState, handleRefreshTuesday]);

  const handleStartSubmit = (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const { value, error } = parseTuesdayTopN(topNInput);
    if (error != null || value == null) {
      setTopNTouched(true);
      setTopNError(error ?? `请输入 1 ~ ${MAX_TUESDAY_TOP_N} 的整数`);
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
      const { error } = parseTuesdayTopN(next);
      if (error == null) setTopNError(null);
    }
  };

  const handleTopNBlur = () => {
    if (!topNTouched && topNInput.trim() === String(DEFAULT_TUESDAY_TOP_N)) return;
    setTopNTouched(true);
    setTopNError(parseTuesdayTopN(topNInput).error);
  };

  const handleMatchedSort = (key: MatchedSortKey) => {
    if (matchedSortKey === key) {
      setMatchedSortAsc((p) => !p);
    } else {
      setMatchedSortKey(key);
      setMatchedSortAsc(key === 'mon_amount_rank' || key === 'taxonomy');
    }
  };

  const handleCandSort = (key: CandidateSortKey) => {
    if (candSortKey === key) {
      setCandSortAsc((p) => !p);
    } else {
      setCandSortKey(key);
      setCandSortAsc(key === 'mon_amount_rank' || key === 'taxonomy');
    }
    setCandPage(1);
  };

  const filteredMatched = useMemo(() => {
    const q = matchedSearch.trim().toLowerCase();
    const list = q
      ? matchedRows.filter(
          (r) =>
            r.code.toLowerCase().includes(q) ||
            r.name.toLowerCase().includes(q) ||
            r.board.toLowerCase().includes(q) ||
            matchesStockTaxonomy(r, q),
        )
      : matchedRows;

    return [...list].sort((a, b) => {
      if (matchedSortKey === 'taxonomy') {
        const cmp = compareStockTaxonomy(a, b, matchedSortAsc);
        if (cmp !== 0) return cmp;
        return (b.tue_vs_mon_same_time_ratio ?? 0) - (a.tue_vs_mon_same_time_ratio ?? 0);
      }
      const va = a[matchedSortKey];
      const vb = b[matchedSortKey];
      if (va == null && vb == null) return 0;
      if (va == null) return 1;
      if (vb == null) return -1;
      const diff = Number(va) - Number(vb);
      return matchedSortAsc ? diff : -diff;
    });
  }, [matchedRows, matchedSearch, matchedSortKey, matchedSortAsc]);

  const filteredCandidates = useMemo(() => {
    const src = detail?.candidate_pool || [];
    const q = candSearch.trim().toLowerCase();
    const list = q
      ? src.filter(
          (r) =>
            r.code.toLowerCase().includes(q) ||
            r.name.toLowerCase().includes(q) ||
            r.board.toLowerCase().includes(q) ||
            matchesStockTaxonomy(r, q),
        )
      : src;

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
  }, [detail?.candidate_pool, candSearch, candSortKey, candSortAsc]);

  const totalCandPages = Math.max(1, Math.ceil(filteredCandidates.length / CANDIDATE_PAGE_SIZE));
  const safeCandPage = Math.min(candPage, totalCandPages);
  const pagedCandidates = useMemo(() => {
    const start = (safeCandPage - 1) * CANDIDATE_PAGE_SIZE;
    return filteredCandidates.slice(start, start + CANDIDATE_PAGE_SIZE);
  }, [filteredCandidates, safeCandPage]);

  const filteredMatchedCodes = useMemo(
    () => filteredMatched.map((r) => r.code).filter(Boolean),
    [filteredMatched],
  );
  const allMatchedSelected =
    filteredMatchedCodes.length > 0 &&
    filteredMatchedCodes.every((c) => selectedMatchedCodes.has(c));

  const toggleSelectAllMatched = () => {
    setSelectedMatchedCodes((prev) => {
      const next = new Set(prev);
      if (allMatchedSelected) {
        filteredMatchedCodes.forEach((c) => next.delete(c));
      } else {
        filteredMatchedCodes.forEach((c) => next.add(c));
      }
      return next;
    });
  };

  const toggleSelectMatchedCode = (code: string) => {
    setSelectedMatchedCodes((prev) => {
      const next = new Set(prev);
      if (next.has(code)) next.delete(code);
      else next.add(code);
      return next;
    });
  };

  const handleBatchAddMatched = () => {
    if (!onAddStocksToTheme) return;
    const chosen = matchedRows
      .filter((r) => selectedMatchedCodes.has(r.code))
      .map((r) => ({ symbol: r.code, name: r.name }));
    if (chosen.length > 0) onAddStocksToTheme(chosen);
  };

  const pagedCandCodes = useMemo(
    () => pagedCandidates.map((r) => r.code).filter(Boolean),
    [pagedCandidates],
  );
  const allPagedCandSelected =
    pagedCandCodes.length > 0 && pagedCandCodes.every((c) => selectedCandCodes.has(c));

  const toggleSelectAllCand = () => {
    setSelectedCandCodes((prev) => {
      const next = new Set(prev);
      if (allPagedCandSelected) {
        pagedCandCodes.forEach((c) => next.delete(c));
      } else {
        pagedCandCodes.forEach((c) => next.add(c));
      }
      return next;
    });
  };

  const toggleSelectCandCode = (code: string) => {
    setSelectedCandCodes((prev) => {
      const next = new Set(prev);
      if (next.has(code)) next.delete(code);
      else next.add(code);
      return next;
    });
  };

  const handleBatchAddCand = () => {
    if (!onAddStocksToTheme || !detail) return;
    const chosen = detail.candidate_pool
      .filter((r) => selectedCandCodes.has(r.code))
      .map((r) => ({ symbol: r.code, name: r.name }));
    if (chosen.length > 0) onAddStocksToTheme(chosen);
  };

  const handleExport = async (pool: 'matched' | 'candidate', format: 'csv' | 'codes') => {
    if (!detail) return;
    const setErr = pool === 'matched' ? setMatchedExportError : setCandExportError;
    setErr(null);
    const ext = format === 'csv' ? 'csv' : 'txt';
    try {
      await downloadExportFile(
        api.getTuesdayExportUrl(detail.id, pool, format),
        `tuesday_${pool}_${detail.week_monday}.${ext}`,
        format === 'csv',
      );
    } catch (err: unknown) {
      setErr(err instanceof Error ? err.message : '导出失败');
    }
  };

  const previewTopN = parseTuesdayTopN(topNInput).value ?? DEFAULT_TUESDAY_TOP_N;
  const isRunning = activeTask?.status === 'running';
  const isTuesdayTask = activeTask?.strategy === 'tuesday_see';
  const isTuesdayTaskRunning = isRunning && isTuesdayTask;
  const stats = detail?.stats || {};
  const availableWeeks = detail?.available_weeks || [];
  const stateBadge = detail ? marketStateBadge(marketState, detail.tue_date, asOfTime) : null;

  return (
    <main className="flex-1 overflow-y-auto">
      <div className="max-w-[1480px] mx-auto p-4 space-y-4">
        {/* Control Card */}
        <section className="bg-surface border border-hairline rounded-xl p-4 space-y-3">
          <div className="flex flex-wrap items-start justify-between gap-4">
            <div className="space-y-1">
              <div className="flex items-center gap-2 flex-wrap">
                <span className="inline-flex items-center justify-center w-6 h-6 rounded-lg bg-brand/10 text-brand">
                  <Flame className="w-3.5 h-3.5" />
                </span>
                <h2 id={headingId} className="text-base font-semibold text-ink">
                  周二见 · 周一冻结候选池 &amp; 周二同期放量实时精选
                </h2>
                <span className="px-2 py-0.5 rounded-full text-[11px] font-medium bg-canvas border border-hairline text-ink-secondary">
                  主板 + 创业板 + 科创板 · 剔除 ST / 北交所 · 前复权口径
                </span>
              </div>
              <p className="text-xs text-ink-secondary leading-relaxed">
                1) 每周一收盘后取全 A 股周一全天成交额 <strong className="text-ink">Top {previewTopN}</strong>，保留{' '}
                <strong className="text-ink">周一最高价 ≤ 上周最后交易日最高价</strong> 形成冻结候选池（周二不重算 Top {previewTopN}）；
                2) 周二交易时段内动态刷新筛选{' '}
                <strong className="text-ink">周二截至当前累计成交额 ＞ 周一同期累计成交额</strong> 的标的。
              </p>
            </div>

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
                    spellCheck={false}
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
                    <label htmlFor={weekSelectId}>基准周一:</label>
                    <select
                      id={weekSelectId}
                      name="week_monday"
                      value={selectedWeekMonday}
                      onChange={(e) => setSelectedWeekMonday(e.target.value)}
                      disabled={isRunning}
                      className="h-8 px-2.5 rounded-lg border border-control bg-canvas text-xs text-ink focus:outline-none focus:border-brand"
                    >
                      <option value="">最新已收盘周一（默认）</option>
                      {availableWeeks.map((w) => (
                        <option key={w.week_monday} value={w.week_monday}>
                          {w.label}
                        </option>
                      ))}
                    </select>
                  </div>
                )}

                {isTuesdayTaskRunning ? (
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
                    生成 / 冻结周二候选池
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
          </div>

          {isTuesdayTask && activeTask && (
            <TaskProgressBar task={activeTask} onDismiss={onDismissTask} />
          )}
        </section>

        {!detail ? (
          <section className="bg-surface border border-hairline rounded-xl py-16 px-4 text-center">
            <div className="max-w-lg mx-auto space-y-2">
              <p className="text-sm font-medium text-ink">尚未生成「周二见」冻结候选池</p>
              <p className="text-xs text-ink-muted leading-relaxed">
                周一收盘后点击右上角「生成 / 冻结周二候选池」，系统将从全 A 股周一全天成交额 Top {previewTopN} 中筛选「周一最高价 ≤ 上周最后交易日最高价」并冻结周一分时累计成交额曲线；周二交易时段即可独立刷新对比同期成交额。
              </p>
            </div>
          </section>
        ) : (
          <>
            {/* Summary Metrics */}
            <section className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
              <div className="bg-surface border border-hairline rounded-xl p-3">
                <div className="text-[11px] text-ink-muted">基准周一 vs 上周最后交易日</div>
                <div className="text-xs font-semibold text-ink mt-1 tabular-nums">
                  {detail.mon_date}（前高 {detail.prev_trade_date}）
                </div>
                <div className="text-[11px] text-ink-muted mt-0.5 tabular-nums">
                  对应周二：{detail.tue_date} · {detail.duration_sec.toFixed(1)}s
                </div>
              </div>

              <div className="bg-surface border border-hairline rounded-xl p-3">
                <div className="text-[11px] text-ink-muted flex items-center gap-1">
                  <Lock className="w-3 h-3 text-ink-muted" />
                  窗口一 · 周二冻结候选池
                </div>
                <div className="text-lg font-semibold text-ink mt-0.5 tabular-nums">
                  {detail.candidate_pool.length}
                  <span className="text-xs font-normal text-ink-muted ml-1">只</span>
                </div>
                <div className="text-[11px] text-ink-muted">
                  Top {stats.monday_top_count ?? detail.top_n} 中 周一高 ≤ 前高（分时曲线 {stats.curves_ok ?? '-'} 只）
                </div>
              </div>

              <div className="bg-surface border border-brand/40 rounded-xl p-3">
                <div className="text-[11px] text-brand font-medium">窗口二 · 周二同期放量精选</div>
                <div className="text-lg font-bold text-brand mt-0.5 tabular-nums">
                  {matchedRows.length}
                  <span className="text-xs font-normal ml-1">只</span>
                </div>
                <div className="text-[11px] text-ink-muted tabular-nums">
                  {asOfTime ? `对标时刻 ${asOfTime}（周二累计 > 周一同期）` : '待周二开盘实时筛选'}
                </div>
              </div>

              <div className="bg-surface border border-hairline rounded-xl p-3">
                <div className="text-[11px] text-ink-muted">冻结状态与数据源</div>
                <div className="text-xs font-semibold text-ink mt-1">
                  已冻结（周二不重算 Top {detail.top_n}）
                </div>
                <div className="text-[11px] text-ink-muted mt-0.5 truncate">
                  {detail.data_source || '在线行情'} · {detail.frozen_at.slice(0, 16).replace('T', ' ')}
                </div>
              </div>
            </section>

            {/* Window 2: Tuesday Dynamic Intraday Turnover Comparison */}
            <section className="bg-surface border border-hairline rounded-xl p-4 space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="space-y-1">
                  <div className="flex items-center gap-2 flex-wrap">
                    <h3 className="text-sm font-semibold text-ink">
                      窗口二 · 周二同期放量动态精选（{matchedRows.length} 只）
                    </h3>
                    {stateBadge && (
                      <span
                        className={`inline-flex items-center px-2 py-0.5 rounded-full text-[11px] font-medium border ${stateBadge.cls}`}
                      >
                        {stateBadge.label}
                      </span>
                    )}
                  </div>
                  <p className="text-xs text-ink-muted">
                    仅在冻结候选池（{detail.candidate_pool.length} 只）中动态对比：周二截至当前累计成交额 ＞ 该股周一同期累计成交额
                    {refreshedAt ? ` · ${quoteSource || '实时'}更新于 ${refreshedAt}` : ''}
                  </p>
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  <button
                    type="button"
                    disabled={refreshLoading}
                    onClick={() => void handleRefreshTuesday()}
                    className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand/10 hover:bg-brand/20 border border-brand/30 text-xs font-medium text-brand disabled:opacity-50 transition-colors cursor-pointer"
                  >
                    <RefreshCw className={`w-3.5 h-3.5 ${refreshLoading ? 'animate-spin' : ''}`} />
                    {refreshLoading ? '刷新中...' : '刷新同期对比'}
                  </button>
                  <select
                    value={refreshIntervalSec}
                    onChange={(e) =>
                      setRefreshIntervalSec(Number(e.target.value) as 0 | 10 | 30 | 60)
                    }
                    aria-label="周二见自动刷新间隔"
                    title="自动刷新间隔"
                    className="h-8 px-2 rounded-lg border border-control bg-canvas text-xs text-ink focus:outline-none focus:border-brand cursor-pointer"
                  >
                    <option value={0}>手动刷新</option>
                    <option value={10}>每 10 秒</option>
                    <option value={30}>每 30 秒</option>
                    <option value={60}>每 60 秒</option>
                  </select>

                  <div className="relative">
                    <Search className="w-3.5 h-3.5 text-ink-muted absolute left-2.5 top-1/2 -translate-y-1/2" />
                    <input
                      type="text"
                      value={matchedSearch}
                      onChange={(e) => setMatchedSearch(e.target.value)}
                      placeholder="搜索代码 / 名称 / 板块 / 主题"
                      className="h-8 pl-8 pr-3 rounded-lg border border-control bg-canvas text-xs text-ink placeholder:text-ink-muted focus:outline-none focus:border-brand w-56"
                    />
                  </div>

                  {onAddStocksToTheme && selectedMatchedCodes.size > 0 && (
                    <button
                      type="button"
                      onClick={handleBatchAddMatched}
                      className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand hover:bg-brand/90 text-xs font-semibold text-white transition-colors cursor-pointer"
                    >
                      <FolderPlus className="w-3.5 h-3.5" />
                      批量加入主题 ({selectedMatchedCodes.size})
                    </button>
                  )}

                  <button
                    type="button"
                    onClick={() => void handleExport('matched', 'csv')}
                    className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
                  >
                    <Download className="w-3.5 h-3.5" />
                    导出 CSV
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleExport('matched', 'codes')}
                    className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
                  >
                    <FileText className="w-3.5 h-3.5" />
                    导出代码
                  </button>
                </div>
              </div>

              {refreshError && (
                <div className="px-3 py-2 rounded-lg bg-crimson/10 border border-crimson/30 text-xs text-crimson">
                  {refreshError}
                </div>
              )}
              {matchedExportError && (
                <div className="px-3 py-2 rounded-lg bg-crimson/10 border border-crimson/30 text-xs text-crimson">
                  {matchedExportError}
                </div>
              )}
              {statusMessage && (
                <div className="px-3 py-2 rounded-lg bg-canvas border border-hairline text-xs text-ink-secondary">
                  {statusMessage}
                </div>
              )}

              {filteredMatched.length === 0 ? (
                <div className="py-10 text-center text-xs text-ink-muted border border-dashed border-hairline rounded-lg">
                  {marketState === 'pre_market'
                    ? `周二（${detail.tue_date}）尚未进入交易时段，09:25 集合竞价后可点击「刷新同期对比」动态筛选。`
                    : '当前时刻暂无满足「周二累计成交额 > 周一同期累计成交额」的候选标的'}
                </div>
              ) : (
                <div className="overflow-x-auto max-h-[520px] overflow-y-auto border border-hairline rounded-lg">
                  <table className="w-full text-xs text-left border-collapse">
                    <thead className="sticky top-0 z-10 bg-canvas border-b border-hairline text-ink-secondary">
                      <tr>
                        {onAddStocksToTheme && (
                          <th className="py-2 px-2.5 w-8">
                            <input
                              type="checkbox"
                              checked={allMatchedSelected}
                              onChange={toggleSelectAllMatched}
                              title="全选当前列表"
                              aria-label="全选当前动态精选列表"
                              className="rounded border-control accent-brand cursor-pointer"
                            />
                          </th>
                        )}
                        <th className="py-2 px-3 font-medium">代码 / 名称</th>
                        <th className="py-2 px-2.5 font-medium">板块</th>
                        <th
                          onClick={() => handleMatchedSort('taxonomy')}
                          title="按行业与主题中文拼音排序（无行业/主题排在最后）"
                          className="py-2 px-2.5 font-medium cursor-pointer hover:text-ink select-none whitespace-nowrap"
                        >
                          行业 / 主题{matchedSortKey === 'taxonomy' ? (matchedSortAsc ? ' ↑' : ' ↓') : ''}
                        </th>
                        <th
                          onClick={() => handleMatchedSort('tue_price')}
                          className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none text-brand"
                        >
                          周二实时价{matchedSortKey === 'tue_price' ? (matchedSortAsc ? ' ↑' : ' ↓') : ''}
                        </th>
                        <th
                          onClick={() => handleMatchedSort('tue_change_pct')}
                          className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none text-brand"
                        >
                          周二涨跌{matchedSortKey === 'tue_change_pct' ? (matchedSortAsc ? ' ↑' : ' ↓') : ''}
                        </th>
                        <th
                          onClick={() => handleMatchedSort('tue_cum_amount')}
                          className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none text-brand"
                        >
                          周二累计额{matchedSortKey === 'tue_cum_amount' ? (matchedSortAsc ? ' ↑' : ' ↓') : ''}
                        </th>
                        <th
                          onClick={() => handleMatchedSort('mon_same_time_amount')}
                          className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                        >
                          周一同期额{matchedSortKey === 'mon_same_time_amount' ? (matchedSortAsc ? ' ↑' : ' ↓') : ''}
                        </th>
                        <th
                          onClick={() => handleMatchedSort('tue_vs_mon_same_time_ratio')}
                          className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none text-brand"
                        >
                          同期比{matchedSortKey === 'tue_vs_mon_same_time_ratio' ? (matchedSortAsc ? ' ↑' : ' ↓') : ''}
                        </th>
                        <th
                          onClick={() => handleMatchedSort('diff_amount')}
                          className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                        >
                          增量{matchedSortKey === 'diff_amount' ? (matchedSortAsc ? ' ↑' : ' ↓') : ''}
                        </th>
                        <th
                          onClick={() => handleMatchedSort('mon_amount')}
                          className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                        >
                          周一全天额{matchedSortKey === 'mon_amount' ? (matchedSortAsc ? ' ↑' : ' ↓') : ''}
                        </th>
                        <th
                          onClick={() => handleMatchedSort('mon_amount_rank')}
                          className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                        >
                          周一额排{matchedSortKey === 'mon_amount_rank' ? (matchedSortAsc ? ' ↑' : ' ↓') : ''}
                        </th>
                        <th
                          onClick={() => handleMatchedSort('mcap_yi')}
                          className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                        >
                          总市值(亿){matchedSortKey === 'mcap_yi' ? (matchedSortAsc ? ' ↑' : ' ↓') : ''}
                        </th>
                        <th className="py-2 px-2.5 font-medium text-center">操作</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-hairline">
                      {filteredMatched.map((row, rowIdx) => {
                        const checked = selectedMatchedCodes.has(row.code);
                        return (
                          <tr
                            key={row.code}
                            onClick={() => {
                              const list = filteredMatched.map(toStockRowFromMatched);
                              onOpenKline(list[rowIdx], list, rowIdx);
                            }}
                            className={`transition-colors cursor-pointer ${
                              checked ? 'bg-brand/10 hover:bg-brand/15' : 'hover:bg-row-hover'
                            }`}
                          >
                            {onAddStocksToTheme && (
                              <td className="py-2 px-2.5" onClick={(e) => e.stopPropagation()}>
                                <input
                                  type="checkbox"
                                  checked={checked}
                                  onChange={() => toggleSelectMatchedCode(row.code)}
                                  aria-label={`选择 ${row.code} ${row.name}`}
                                  className="rounded border-control accent-brand cursor-pointer"
                                />
                              </td>
                            )}
                            <td className="py-2 px-3">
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
                            <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-ink bg-brand/5">
                              {row.tue_price.toFixed(2)}
                            </td>
                            <td
                              className={`py-2 px-2.5 text-right tabular-nums font-semibold bg-brand/5 ${pctColorClass(
                                row.tue_change_pct,
                                colorScheme,
                              )}`}
                            >
                              {formatPct(row.tue_change_pct)}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums font-medium text-ink bg-brand/5">
                              {formatAmountYuan(row.tue_cum_amount)}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                              {formatAmountYuan(row.mon_same_time_amount)}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums font-bold text-brand bg-brand/5">
                              {row.tue_vs_mon_same_time_ratio != null
                                ? `${row.tue_vs_mon_same_time_ratio.toFixed(2)}x`
                                : '∞'}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                              {formatSignedAmountYuan(row.diff_amount)}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                              {formatAmountYuan(row.mon_amount)}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                              #{row.mon_amount_rank}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                              {row.mcap_yi != null ? row.mcap_yi.toFixed(1) : '-'}
                            </td>
                            <td className="py-2 px-2.5 text-center whitespace-nowrap">
                              <div className="inline-flex items-center gap-1">
                                {onAddStocksToTheme && (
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
                                    const list = filteredMatched.map(toStockRowFromMatched);
                                    onOpenKline(list[rowIdx], list, rowIdx);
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

            {/* Window 1: Frozen Monday Candidate Pool */}
            <section className="bg-surface border border-hairline rounded-xl p-4 space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="space-y-0.5">
                  <div className="flex items-center gap-2">
                    <h3 className="text-sm font-semibold text-ink flex items-center gap-1.5">
                      <Lock className="w-3.5 h-3.5 text-ink-secondary" />
                      窗口一 · 周一收盘冻结候选池（{detail.candidate_pool.length} 只）
                    </h3>
                    <span className="px-2 py-0.5 rounded-full text-[11px] font-medium bg-canvas border border-hairline text-ink-secondary">
                      周一 Top {detail.top_n} ∩ 周一最高价 ≤ {detail.prev_trade_date} 最高价
                    </span>
                  </div>
                  <p className="text-xs text-ink-muted">
                    在 {detail.mon_date} 收盘后冻结（Top {stats.raw_top_count ?? detail.top_n} 剔除 ST/北交所/停牌 {stats.excluded_in_top_count ?? 0} 只、不补足，有效 {stats.monday_top_count ?? detail.top_n} 只），周二不重新计算 Top {detail.top_n}
                  </p>
                </div>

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
                      className="h-8 pl-8 pr-3 rounded-lg border border-control bg-canvas text-xs text-ink placeholder:text-ink-muted focus:outline-none focus:border-brand w-56"
                    />
                  </div>
                  {onAddStocksToTheme && selectedCandCodes.size > 0 && (
                    <button
                      type="button"
                      onClick={handleBatchAddCand}
                      className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand hover:bg-brand/90 text-xs font-semibold text-white transition-colors cursor-pointer"
                    >
                      <FolderPlus className="w-3.5 h-3.5" />
                      批量加入主题 ({selectedCandCodes.size})
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => void handleExport('candidate', 'csv')}
                    className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
                  >
                    <Download className="w-3.5 h-3.5" />
                    导出 CSV
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleExport('candidate', 'codes')}
                    className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
                  >
                    <FileText className="w-3.5 h-3.5" />
                    导出代码
                  </button>
                  <button
                    type="button"
                    onClick={() => setShowCandidatePool((p) => !p)}
                    className="inline-flex items-center gap-1 h-8 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
                  >
                    {showCandidatePool ? (
                      <>
                        收起 <ChevronUp className="w-3.5 h-3.5" />
                      </>
                    ) : (
                      <>
                        展开 <ChevronDown className="w-3.5 h-3.5" />
                      </>
                    )}
                  </button>
                </div>
              </div>

              {candExportError && (
                <div className="px-3 py-2 rounded-lg bg-crimson/10 border border-crimson/30 text-xs text-crimson">
                  {candExportError}
                </div>
              )}

              {showCandidatePool && (
                <>
                  {pagedCandidates.length === 0 ? (
                    <div className="py-10 text-center text-xs text-ink-muted border border-dashed border-hairline rounded-lg">
                      暂无符合条件的候选标的
                    </div>
                  ) : (
                    <div className="overflow-x-auto max-h-[460px] overflow-y-auto border border-hairline rounded-lg">
                      <table className="w-full text-xs text-left border-collapse">
                        <thead className="sticky top-0 z-10 bg-canvas border-b border-hairline text-ink-secondary">
                          <tr>
                            {onAddStocksToTheme && (
                              <th className="py-2 px-2.5 w-8">
                                <input
                                  type="checkbox"
                                  checked={allPagedCandSelected}
                                  onChange={toggleSelectAllCand}
                                  title="全选当前页"
                                  aria-label="全选当前候选池页"
                                  className="rounded border-control accent-brand cursor-pointer"
                                />
                              </th>
                            )}
                            <th className="py-2 px-3 font-medium">代码 / 名称</th>
                            <th className="py-2 px-2.5 font-medium">板块</th>
                            <th
                              onClick={() => handleCandSort('taxonomy')}
                              title="按行业与主题中文拼音排序（无行业/主题排在最后）"
                              className="py-2 px-2.5 font-medium cursor-pointer hover:text-ink select-none whitespace-nowrap"
                            >
                              行业 / 主题{candSortKey === 'taxonomy' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              onClick={() => handleCandSort('mon_amount_rank')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              周一额排{candSortKey === 'mon_amount_rank' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              onClick={() => handleCandSort('mon_amount')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              周一成交额{candSortKey === 'mon_amount' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              onClick={() => handleCandSort('mon_close')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              周一收盘{candSortKey === 'mon_close' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              onClick={() => handleCandSort('mon_change_pct')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              周一涨跌{candSortKey === 'mon_change_pct' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              onClick={() => handleCandSort('mon_high')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              周一最高{candSortKey === 'mon_high' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              onClick={() => handleCandSort('prev_high')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              前日最高{candSortKey === 'prev_high' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              onClick={() => handleCandSort('high_diff_pct')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              高点差幅{candSortKey === 'high_diff_pct' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              onClick={() => handleCandSort('mcap_yi')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              总市值(亿){candSortKey === 'mcap_yi' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th className="py-2 px-2.5 font-medium text-center">操作</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-hairline">
                          {pagedCandidates.map((row, rowIdx) => {
                            const checked = selectedCandCodes.has(row.code);
                            return (
                              <tr
                                key={row.code}
                                onClick={() => {
                                  const list = filteredCandidates.map(toStockRowFromCandidate);
                                  const globalIdx = (safeCandPage - 1) * CANDIDATE_PAGE_SIZE + rowIdx;
                                  onOpenKline(list[globalIdx], list, globalIdx);
                                }}
                                className={`transition-colors cursor-pointer ${
                                  checked ? 'bg-brand/10 hover:bg-brand/15' : 'hover:bg-row-hover'
                                }`}
                              >
                                {onAddStocksToTheme && (
                                  <td className="py-2 px-2.5" onClick={(e) => e.stopPropagation()}>
                                    <input
                                      type="checkbox"
                                      checked={checked}
                                      onChange={() => toggleSelectCandCode(row.code)}
                                      aria-label={`选择 ${row.code} ${row.name}`}
                                      className="rounded border-control accent-brand cursor-pointer"
                                    />
                                  </td>
                                )}
                                <td className="py-2 px-3">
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
                                <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                                  {formatAmountYuan(row.mon_amount)}
                                </td>
                                <td className="py-2 px-2.5 text-right tabular-nums font-medium text-ink">
                                  {row.mon_close.toFixed(2)}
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
                                  {row.mon_high.toFixed(2)}
                                </td>
                                <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                                  {row.prev_high.toFixed(2)}
                                </td>
                                <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                                  {formatPct(row.high_diff_pct)}
                                </td>
                                <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                                  {row.mcap_yi != null ? row.mcap_yi.toFixed(1) : '-'}
                                </td>
                                <td className="py-2 px-2.5 text-center whitespace-nowrap">
                                  <div className="inline-flex items-center gap-1">
                                    {onAddStocksToTheme && (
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
                                        const list = filteredCandidates.map(toStockRowFromCandidate);
                                        const globalIdx =
                                          (safeCandPage - 1) * CANDIDATE_PAGE_SIZE + rowIdx;
                                        onOpenKline(list[globalIdx], list, globalIdx);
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

                  {totalCandPages > 1 && (
                    <div className="flex items-center justify-between text-xs text-ink-secondary pt-1">
                      <span className="tabular-nums">
                        第 {safeCandPage} / {totalCandPages} 页（共 {filteredCandidates.length} 只）
                      </span>
                      <div className="inline-flex items-center gap-2">
                        <button
                          type="button"
                          disabled={safeCandPage <= 1}
                          onClick={() => setCandPage((p) => Math.max(1, p - 1))}
                          className="h-7 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover disabled:opacity-40 cursor-pointer"
                        >
                          上一页
                        </button>
                        <button
                          type="button"
                          disabled={safeCandPage >= totalCandPages}
                          onClick={() => setCandPage((p) => Math.min(totalCandPages, p + 1))}
                          className="h-7 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover disabled:opacity-40 cursor-pointer"
                        >
                          下一页
                        </button>
                      </div>
                    </div>
                  )}
                </>
              )}
            </section>
          </>
        )}
      </div>
    </main>
  );
};
