import React, { useCallback, useEffect, useId, useRef, useState } from 'react';
import { ArrowRightLeft, Calendar, Flame, Layers, Play } from 'lucide-react';
import { api } from '../api/client';
import { useAutoRefresh } from '../hooks/useAutoRefresh';
import { useLiveQuotes } from '../hooks/useLiveQuotes';
import { usePreserveScroll } from '../hooks/usePreserveScroll';
import type { LiveQuote } from '../utils/liveQuotes';
import { TaskProgressBar } from './TaskProgressBar';
import { MondayCandidatePoolSection } from './weekly/MondayCandidatePoolSection';
import {
  TuesdayWindow2Section,
  TuesdayWindow3Section,
} from './weekly/TuesdayWindowSections';
import type { ColorScheme } from '../types/common';
import type { StockRow, TaskStatus } from '../types/screener';
import type {
  TuesdayCandidateRow,
  TuesdayMarketState,
  TuesdayMatchedRow,
  TuesdayRunDetail,
  TuesdayWindow3Row,
} from '../types/weeklyWindow';

type TuesdaySubTab = 'window3' | 'window2' | 'candidate';

const TUESDAY_SUBTAB_STORAGE_KEY = 'givemimoney.tuesday.subTab.v1';

function loadSavedTuesdaySubTab(): TuesdaySubTab | null {
  try {
    const raw = window.localStorage.getItem(TUESDAY_SUBTAB_STORAGE_KEY);
    if (raw === 'window3' || raw === 'window2' || raw === 'candidate') {
      return raw;
    }
    return null;
  } catch {
    return null;
  }
}

function saveTuesdaySubTab(tab: TuesdaySubTab): void {
  try {
    window.localStorage.setItem(TUESDAY_SUBTAB_STORAGE_KEY, tab);
  } catch {
    // ignore storage errors
  }
}

interface TuesdayWorkspaceProps {
  isActive?: boolean;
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
    mcap_yi: r.mcap_yi ?? undefined,
  };
}

function marketStateBadge(
  state: TuesdayMarketState | null,
  tueDate: string,
  wedDate: string,
  tueAsOf: string,
  wedAsOf: string,
) {
  switch (state) {
    case 'trading':
      return {
        label: `周二盘中实时（窗口二） · 行情时刻 ${tueAsOf || '--:--'}`,
        cls: 'bg-emerald/10 text-emerald border-emerald/30',
      };
    case 'closed':
      return {
        label: `周二已收盘 · 窗口二名单已冻结（${tueAsOf || '15:00'}）`,
        cls: 'bg-brand/10 text-brand border-brand/30',
      };
    case 'wed_pre_market':
      return {
        label: `窗口二已冻结 · 待周三（${wedDate}）09:25 实时转移至窗口三`,
        cls: 'bg-[#FFFBEB] text-[#B45309] border-[#FDE68A]',
      };
    case 'wed_trading':
      return {
        label: `周三盘中实时转移（窗口三） · 行情时刻 ${wedAsOf || '--:--'}`,
        cls: 'bg-emerald/10 text-emerald border-emerald/30',
      };
    case 'wed_closed':
      return {
        label: `周三已收盘锁定 · 停止转移（${wedAsOf || '15:00'}）`,
        cls: 'bg-brand/10 text-brand border-brand/30',
      };
    case 'historical_closed':
      return {
        label: `历史归档（周二 ${tueDate}${wedDate ? ` / 周三 ${wedDate}` : ''}）`,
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
  isActive = true,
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
  const mainRef = useRef<HTMLElement>(null);
  usePreserveScroll(mainRef, isActive);

  const hasSavedSubTabRef = useRef<boolean>(loadSavedTuesdaySubTab() !== null);
  const [activeSubTab, setActiveSubTab] = useState<TuesdaySubTab>(
    () => loadSavedTuesdaySubTab() ?? 'window3',
  );
  const handleSelectSubTab = useCallback((tab: TuesdaySubTab) => {
    hasSavedSubTabRef.current = true;
    saveTuesdaySubTab(tab);
    setActiveSubTab(tab);
  }, []);
  const [selectedWeekMonday, setSelectedWeekMonday] = useState<string>('');
  const [topNInput, setTopNInput] = useState<string>(String(DEFAULT_TUESDAY_TOP_N));
  const [topNTouched, setTopNTouched] = useState(false);
  const [topNError, setTopNError] = useState<string | null>(null);
  const topNInputRef = useRef<HTMLInputElement>(null);
  const headingId = useId();
  const topNId = useId();
  const topNErrorId = useId();
  const weekSelectId = useId();

  // Live refresh & freeze states across Window 2 and Window 3
  const [window3Rows, setWindow3Rows] = useState<TuesdayWindow3Row[]>([]);
  const [matchedRows, setMatchedRows] = useState<TuesdayMatchedRow[]>([]);
  const [window2Frozen, setWindow2Frozen] = useState<boolean>(false);
  const [window3Frozen, setWindow3Frozen] = useState<boolean>(false);
  const [marketState, setMarketState] = useState<TuesdayMarketState | null>(null);
  const [asOfTime, setAsOfTime] = useState<string>('');
  const [wedAsOfTime, setWedAsOfTime] = useState<string>('');
  const [quoteSource, setQuoteSource] = useState<string>('');
  const [refreshedAt, setRefreshedAt] = useState<string>('');
  const [wedRefreshedAt, setWedRefreshedAt] = useState<string>('');
  const [refreshLoading, setRefreshLoading] = useState(false);
  const [refreshError, setRefreshError] = useState<string | null>(null);
  const [refreshIntervalSec, setRefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);
  const [w3RefreshIntervalSec, setW3RefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);
  const [w2RefreshIntervalSec, setW2RefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);

  const refreshReqRef = useRef<{ id: number; inFlight: boolean }>({ id: 0, inFlight: false });
  const pendingRefreshRunIdRef = useRef<number | null>(null);
  const w3AutoFetchedRunIdRef = useRef<number | null>(null);
  const window3RowsRef = useRef<TuesdayWindow3Row[]>(window3Rows);
  window3RowsRef.current = window3Rows;
  const w2AutoFetchedRunIdRef = useRef<number | null>(null);
  const matchedRowsRef = useRef<TuesdayMatchedRow[]>(matchedRows);
  matchedRowsRef.current = matchedRows;
  const detailRef = useRef<TuesdayRunDetail | null>(detail);
  detailRef.current = detail;
  const isActiveRef = useRef(isActive);
  isActiveRef.current = isActive;
  const activeSubTabRef = useRef<TuesdaySubTab>(activeSubTab);
  activeSubTabRef.current = activeSubTab;

  const isRefreshLiveTrading =
    marketState === 'trading' || marketState === 'wed_trading';

  const {
    quotes: w3LiveQuotes,
    quotesRef: w3LiveQuotesRef,
    source: w3LiveSource,
    updatedAt: w3LiveUpdatedAt,
    loading: w3LiveLoading,
    error: w3LiveError,
    refresh: handleRefreshW3LiveQuotes,
    seedQuotes: seedW3LiveQuotes,
    reset: resetW3LiveQuotes,
  } = useLiveQuotes({
    items: window3Rows,
    enabled: isActive && Boolean(detail) && activeSubTab === 'window3',
    intervalSec:
      refreshIntervalSec > 0 && isRefreshLiveTrading ? 0 : w3RefreshIntervalSec,
    resetKey: detail?.id ?? null,
    errorMessage: '窗口三实时行情获取失败',
  });

  const {
    quotes: w2LiveQuotes,
    quotesRef: w2LiveQuotesRef,
    source: w2LiveSource,
    updatedAt: w2LiveUpdatedAt,
    loading: w2LiveLoading,
    error: w2LiveError,
    refresh: handleRefreshW2LiveQuotes,
    seedQuotes: seedW2LiveQuotes,
    reset: resetW2LiveQuotes,
  } = useLiveQuotes({
    items: matchedRows,
    enabled: isActive && Boolean(detail) && activeSubTab === 'window2',
    intervalSec:
      refreshIntervalSec > 0 && isRefreshLiveTrading ? 0 : w2RefreshIntervalSec,
    resetKey: detail?.id ?? null,
    errorMessage: '窗口二实时行情获取失败',
  });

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
      const nextMatched = res.matched_pool || [];
      const nextW3 = res.window3_pool || [];
      matchedRowsRef.current = nextMatched;
      window3RowsRef.current = nextW3;
      setMatchedRows(nextMatched);
      setWindow3Rows(nextW3);
      setWindow2Frozen(Boolean(res.window2_frozen));
      setWindow3Frozen(Boolean(res.window3_frozen));
      setMarketState(res.market_state);
      setAsOfTime(res.as_of_time || '');
      setWedAsOfTime(res.wed_as_of_time || '');
      setQuoteSource(res.quote_source || '');
      setRefreshedAt(res.refreshed_at || '');
      setWedRefreshedAt(res.wed_refreshed_at || '');

      const nextQuotes: Record<string, LiveQuote> = {};
      const prevQuotes = w2LiveQuotesRef.current;
      for (const r of nextMatched) {
        const code = (r.code || '').trim();
        if (!code) continue;
        if (
          res.market_state === 'wed_trading' &&
          r.wed_price != null &&
          Number.isFinite(r.wed_price) &&
          r.wed_price > 0
        ) {
          nextQuotes[code] = {
            code,
            price: r.wed_price,
            changePct:
              r.wed_change_pct != null && Number.isFinite(r.wed_change_pct) ? r.wed_change_pct : 0,
            amountYuan: r.wed_amount != null && Number.isFinite(r.wed_amount) ? r.wed_amount : 0,
          };
        } else if (
          res.market_state === 'trading' &&
          Number.isFinite(r.tue_price) &&
          r.tue_price > 0
        ) {
          nextQuotes[code] = {
            code,
            price: r.tue_price,
            changePct:
              r.tue_change_pct != null && Number.isFinite(r.tue_change_pct) ? r.tue_change_pct : 0,
            amountYuan: Number.isFinite(r.tue_cum_amount) ? r.tue_cum_amount : 0,
          };
        } else if (prevQuotes[code]) {
          nextQuotes[code] = prevQuotes[code];
        }
      }
      const isLivePhase =
        res.market_state === 'trading' || res.market_state === 'wed_trading';
      seedW2LiveQuotes(
        nextQuotes,
        isLivePhase && Object.keys(nextQuotes).length > 0
          ? {
              source: res.quote_source || '后端实时',
              updatedAt:
                (res.market_state === 'wed_trading' ? res.wed_refreshed_at : res.refreshed_at) ||
                new Date().toLocaleTimeString('zh-CN', { hour12: false }),
              clearError: true,
            }
          : undefined,
      );

      if (
        !isLivePhase &&
        isActiveRef.current &&
        activeSubTabRef.current === 'window2' &&
        w2AutoFetchedRunIdRef.current !== cur.id
      ) {
        const missingW2 = nextMatched.filter((r) => Boolean(r.code) && !nextQuotes[r.code]);
        if (missingW2.length > 0) {
          w2AutoFetchedRunIdRef.current = cur.id;
          void handleRefreshW2LiveQuotes({ itemsOverride: missingW2, merge: true });
        }
      }

      const nextW3Quotes: Record<string, LiveQuote> = {};
      const prevW3Quotes = w3LiveQuotesRef.current;
      for (const r of nextW3) {
        const code = (r.code || '').trim();
        if (!code) continue;
        if (
          res.market_state === 'wed_trading' &&
          r.wed_price != null &&
          Number.isFinite(r.wed_price) &&
          r.wed_price > 0
        ) {
          nextW3Quotes[code] = {
            code,
            price: r.wed_price,
            changePct:
              r.wed_change_pct != null && Number.isFinite(r.wed_change_pct) ? r.wed_change_pct : 0,
            amountYuan: r.wed_amount != null && Number.isFinite(r.wed_amount) ? r.wed_amount : 0,
          };
        } else if (prevW3Quotes[code]) {
          nextW3Quotes[code] = prevW3Quotes[code];
        } else if (prevQuotes[code]) {
          nextW3Quotes[code] = prevQuotes[code];
        }
      }
      seedW3LiveQuotes(
        nextW3Quotes,
        res.market_state === 'wed_trading' && Object.keys(nextW3Quotes).length > 0
          ? {
              source: res.quote_source || '后端实时',
              updatedAt:
                res.wed_refreshed_at || new Date().toLocaleTimeString('zh-CN', { hour12: false }),
              clearError: true,
            }
          : undefined,
      );

      if (
        res.market_state !== 'wed_trading' &&
        isActiveRef.current &&
        activeSubTabRef.current === 'window3' &&
        w3AutoFetchedRunIdRef.current !== cur.id
      ) {
        const missingW3 = nextW3.filter((r) => Boolean(r.code) && !nextW3Quotes[r.code]);
        if (missingW3.length > 0) {
          w3AutoFetchedRunIdRef.current = cur.id;
          void handleRefreshW3LiveQuotes({ itemsOverride: missingW3, merge: true });
        }
      }

      onDetailUpdated?.({
        ...cur,
        wed_date: res.wed_date || cur.wed_date,
        matched_pool: nextMatched,
        window3_pool: nextW3,
        window2_frozen: Boolean(res.window2_frozen),
        window3_frozen: Boolean(res.window3_frozen),
        last_as_of_time: res.as_of_time || cur.last_as_of_time,
        last_refreshed_at: res.refreshed_at || cur.last_refreshed_at,
        wed_last_as_of_time: res.wed_as_of_time || cur.wed_last_as_of_time,
        wed_last_refreshed_at: res.wed_refreshed_at || cur.wed_last_refreshed_at,
        stats: {
          ...cur.stats,
          matched_count: res.matched_count,
          window3_count: res.window3_count,
        },
      });
    } catch (err: unknown) {
      if (refreshReqRef.current.id !== reqId) return;
      setRefreshError(err instanceof Error ? err.message : '周二见实时筛选刷新失败');
      if (
        isActiveRef.current &&
        activeSubTabRef.current === 'window2' &&
        w2AutoFetchedRunIdRef.current !== cur.id
      ) {
        const missingW2 = matchedRowsRef.current.filter(
          (r) => Boolean(r.code) && !w2LiveQuotesRef.current[r.code],
        );
        if (missingW2.length > 0) {
          w2AutoFetchedRunIdRef.current = cur.id;
          void handleRefreshW2LiveQuotes({ itemsOverride: missingW2, merge: true });
        }
      }
      if (
        isActiveRef.current &&
        activeSubTabRef.current === 'window3' &&
        w3AutoFetchedRunIdRef.current !== cur.id
      ) {
        const missingW3 = window3RowsRef.current.filter(
          (r) => Boolean(r.code) && !w3LiveQuotesRef.current[r.code],
        );
        if (missingW3.length > 0) {
          w3AutoFetchedRunIdRef.current = cur.id;
          void handleRefreshW3LiveQuotes({ itemsOverride: missingW3, merge: true });
        }
      }
    } finally {
      if (refreshReqRef.current.id === reqId) {
        refreshReqRef.current.inFlight = false;
        setRefreshLoading(false);
      }
    }
  }, [
    onDetailUpdated,
    handleRefreshW2LiveQuotes,
    handleRefreshW3LiveQuotes,
    seedW2LiveQuotes,
    seedW3LiveQuotes,
    w2LiveQuotesRef,
    w3LiveQuotesRef,
  ]);

  useEffect(() => {
    refreshReqRef.current.id += 1;
    refreshReqRef.current.inFlight = false;
    pendingRefreshRunIdRef.current = null;
    resetW3LiveQuotes();
    w3AutoFetchedRunIdRef.current = null;
    resetW2LiveQuotes();
    w2AutoFetchedRunIdRef.current = null;
    setRefreshError(null);

    if (!detail) {
      matchedRowsRef.current = [];
      window3RowsRef.current = [];
      setWindow3Rows([]);
      setMatchedRows([]);
      setWindow2Frozen(false);
      setWindow3Frozen(false);
      setMarketState(null);
      setAsOfTime('');
      setWedAsOfTime('');
      setQuoteSource('');
      setRefreshedAt('');
      setWedRefreshedAt('');
      return;
    }

    const nextMatched = detail.matched_pool || [];
    const nextW3 = detail.window3_pool || [];
    matchedRowsRef.current = nextMatched;
    window3RowsRef.current = nextW3;
    setWindow3Rows(nextW3);
    setMatchedRows(nextMatched);
    setWindow2Frozen(Boolean(detail.window2_frozen));
    setWindow3Frozen(Boolean(detail.window3_frozen));
    setAsOfTime(detail.last_as_of_time || '');
    setWedAsOfTime(detail.wed_last_as_of_time || '');
    setRefreshedAt(detail.last_refreshed_at || '');
    setWedRefreshedAt(detail.wed_last_refreshed_at || '');
    setMarketState(null);
    if (!hasSavedSubTabRef.current) {
      setActiveSubTab(
        nextW3.length > 0 ? 'window3' : nextMatched.length > 0 ? 'window2' : 'window3',
      );
    }
    if (isActiveRef.current) {
      void handleRefreshTuesday();
    } else {
      pendingRefreshRunIdRef.current = detail.id;
    }
  }, [detail?.id]);

  useEffect(() => {
    if (!isActive || !detail) return;
    if (pendingRefreshRunIdRef.current === detail.id) {
      pendingRefreshRunIdRef.current = null;
      void handleRefreshTuesday();
    }
  }, [isActive, detail, handleRefreshTuesday]);

  // On-demand one-shot live quote hydration when activating Window 2 or Window 3 sub-tab in non-live phase
  useEffect(() => {
    if (!isActive || !detail || marketState == null) return;
    if (activeSubTab === 'window2') {
      const isLivePhase = marketState === 'trading' || marketState === 'wed_trading';
      if (!isLivePhase && w2AutoFetchedRunIdRef.current !== detail.id) {
        const missingW2 = matchedRowsRef.current.filter(
          (r) => Boolean(r.code) && !w2LiveQuotesRef.current[r.code],
        );
        if (missingW2.length > 0) {
          w2AutoFetchedRunIdRef.current = detail.id;
          void handleRefreshW2LiveQuotes({ itemsOverride: missingW2, merge: true });
        }
      }
    } else if (activeSubTab === 'window3') {
      if (marketState !== 'wed_trading' && w3AutoFetchedRunIdRef.current !== detail.id) {
        const missingW3 = window3RowsRef.current.filter(
          (r) => Boolean(r.code) && !w3LiveQuotesRef.current[r.code],
        );
        if (missingW3.length > 0) {
          w3AutoFetchedRunIdRef.current = detail.id;
          void handleRefreshW3LiveQuotes({ itemsOverride: missingW3, merge: true });
        }
      }
    }
  }, [
    isActive,
    activeSubTab,
    detail?.id,
    marketState,
    handleRefreshW2LiveQuotes,
    handleRefreshW3LiveQuotes,
    w2LiveQuotesRef,
    w3LiveQuotesRef,
  ]);

  useEffect(() => {
    if (!detail) return;
    const nextMatched = detail.matched_pool || [];
    const nextW3 = detail.window3_pool || [];
    matchedRowsRef.current = nextMatched;
    window3RowsRef.current = nextW3;
    setMatchedRows(nextMatched);
    setWindow3Rows(nextW3);
    setWindow2Frozen(Boolean(detail.window2_frozen));
    setWindow3Frozen(Boolean(detail.window3_frozen));
  }, [detail?.matched_pool, detail?.window3_pool, detail?.window2_frozen, detail?.window3_frozen]);

  const isClosedOrPreMarket =
    marketState === 'historical_closed' ||
    marketState === 'pre_market' ||
    marketState === 'closed' ||
    marketState === 'wed_pre_market' ||
    marketState === 'wed_closed';
  useAutoRefresh(
    handleRefreshTuesday,
    refreshIntervalSec,
    isActive && Boolean(detail) && !isClosedOrPreMarket && activeSubTab !== 'candidate',
  );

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

  const previewTopN = parseTuesdayTopN(topNInput).value ?? DEFAULT_TUESDAY_TOP_N;
  const isRunning = activeTask?.status === 'running';
  const isTuesdayTask = activeTask?.strategy === 'tuesday_see';
  const isTuesdayTaskRunning = isRunning && isTuesdayTask;
  const stats = detail?.stats || {};
  const availableWeeks = detail?.available_weeks || [];
  const stateBadge = detail
    ? marketStateBadge(marketState, detail.tue_date, detail.wed_date, asOfTime, wedAsOfTime)
    : null;

  return (
    <main ref={mainRef} className="flex-1 overflow-y-auto">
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
                  周二见 · 周一冻结候选池 → 周二放量冻结 → 周三破周二高点原子转移
                </h2>
                <span className="px-2 py-0.5 rounded-full text-[11px] font-medium bg-canvas border border-hairline text-ink-secondary">
                  主板 + 创业板 + 科创板 · 剔除 ST / 北交所 · 统一前复权口径
                </span>
              </div>
              <p className="text-xs text-ink-secondary leading-relaxed">
                1) <strong className="text-ink">窗口一</strong>：周一收盘取全 A 股成交额{' '}
                <strong className="text-ink">Top {previewTopN}</strong> 中{' '}
                <strong className="text-ink">周一最高价 ≤ 上周最后交易日最高价</strong> 冻结；
                2) <strong className="text-ink">窗口二</strong>：周二盘中筛选{' '}
                <strong className="text-ink">周二成交额 ＞ 周一总成交额</strong>，周二收盘后冻结名单；
                3) <strong className="text-ink">窗口三</strong>：周三盘中遍历窗口二剩余标的，满足{' '}
                <strong className="text-ink">周三日内最高价 ＞ 周二全天最高价</strong>（不看成交额）即原子移入窗口三并移出窗口二，周三收盘停止转移。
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
                周一收盘后点击右上角「生成 / 冻结周二候选池」，系统将冻结窗口一候选池；周二盘中动态筛选超周一总成交额标的进入窗口二并于收盘冻结；周三盘中自动将突破周二全天最高价的标的从窗口二原子移入独立窗口三。
              </p>
            </div>
          </section>
        ) : (
          <>
            {refreshError && (
              <div className="px-3.5 py-2.5 rounded-xl bg-crimson/10 border border-crimson/30 text-xs text-crimson">
                {refreshError}
              </div>
            )}

            {/* Sub-Tab Bar */}
            <div
              className="bg-surface border border-hairline rounded-xl px-3 flex items-center gap-1 overflow-x-auto"
              role="tablist"
              aria-label="周二见数据窗口视图"
            >
              <button
                type="button"
                role="tab"
                aria-selected={activeSubTab === 'window3'}
                onClick={() => handleSelectSubTab('window3')}
                className={`shrink-0 inline-flex items-center gap-1.5 px-3 py-2.5 text-xs border-b-2 transition-colors cursor-pointer ${
                  activeSubTab === 'window3'
                    ? 'border-brand text-brand font-semibold'
                    : 'border-transparent text-ink-secondary hover:text-ink font-medium'
                }`}
              >
                <ArrowRightLeft className="w-3.5 h-3.5" />
                <span>窗口三 · 周三破周二高点</span>
                <span className="font-mono tabular-nums text-[11px] px-1.5 py-0.2 rounded bg-subtle text-ink-secondary">
                  {window3Rows.length}
                </span>
                {w3RefreshIntervalSec > 0 && (
                  <span className="font-mono text-[10px] px-1.5 py-0.2 rounded-full bg-brand/10 text-brand">
                    {activeSubTab === 'window3' ? `自动 ${w3RefreshIntervalSec}s` : '已暂停'}
                  </span>
                )}
              </button>

              <button
                type="button"
                role="tab"
                aria-selected={activeSubTab === 'window2'}
                onClick={() => handleSelectSubTab('window2')}
                className={`shrink-0 inline-flex items-center gap-1.5 px-3 py-2.5 text-xs border-b-2 transition-colors cursor-pointer ${
                  activeSubTab === 'window2'
                    ? 'border-brand text-brand font-semibold'
                    : 'border-transparent text-ink-secondary hover:text-ink font-medium'
                }`}
              >
                <Flame className="w-3.5 h-3.5" />
                <span>窗口二 · 周二放量当前池</span>
                <span className="font-mono tabular-nums text-[11px] px-1.5 py-0.2 rounded bg-subtle text-ink-secondary">
                  {matchedRows.length}
                </span>
                {w2RefreshIntervalSec > 0 && (
                  <span className="font-mono text-[10px] px-1.5 py-0.2 rounded-full bg-brand/10 text-brand">
                    {activeSubTab === 'window2' ? `自动 ${w2RefreshIntervalSec}s` : '已暂停'}
                  </span>
                )}
              </button>

              <button
                type="button"
                role="tab"
                aria-selected={activeSubTab === 'candidate'}
                onClick={() => handleSelectSubTab('candidate')}
                className={`shrink-0 inline-flex items-center gap-1.5 px-3 py-2.5 text-xs border-b-2 transition-colors cursor-pointer ${
                  activeSubTab === 'candidate'
                    ? 'border-brand text-brand font-semibold'
                    : 'border-transparent text-ink-secondary hover:text-ink font-medium'
                }`}
              >
                <Layers className="w-3.5 h-3.5" />
                <span>窗口一 · 周一收盘冻结池</span>
                <span className="font-mono tabular-nums text-[11px] px-1.5 py-0.2 rounded bg-subtle text-ink-secondary">
                  {detail.candidate_pool.length}
                </span>
              </button>
            </div>

            <div className={activeSubTab === 'window3' ? '' : 'hidden'} aria-hidden={activeSubTab !== 'window3'}>
              <TuesdayWindow3Section
                isActive={isActive && activeSubTab === 'window3'}
                detail={detail}
                rows={window3Rows}
                window3Frozen={window3Frozen}
                marketState={marketState}
                stateBadge={stateBadge}
                quoteSource={quoteSource}
                refreshedAt={refreshedAt}
                wedRefreshedAt={wedRefreshedAt}
                refreshLoading={refreshLoading}
                refreshIntervalSec={refreshIntervalSec}
                onRefreshTuesday={() => void handleRefreshTuesday()}
                onRefreshIntervalChange={setRefreshIntervalSec}
                liveQuotes={w3LiveQuotes}
                liveLoading={w3LiveLoading}
                liveError={w3LiveError}
                liveSource={w3LiveSource}
                liveUpdatedAt={w3LiveUpdatedAt}
                liveRefreshIntervalSec={w3RefreshIntervalSec}
                onRefreshLiveQuotes={() => void handleRefreshW3LiveQuotes()}
                onLiveRefreshIntervalChange={setW3RefreshIntervalSec}
                colorScheme={colorScheme}
                onAddStocksToTheme={onAddStocksToTheme}
                onOpenKline={onOpenKline}
              />
            </div>

            <div className={activeSubTab === 'window2' ? '' : 'hidden'} aria-hidden={activeSubTab !== 'window2'}>
              <TuesdayWindow2Section
                isActive={isActive && activeSubTab === 'window2'}
                detail={detail}
                rows={matchedRows}
                window3Count={window3Rows.length}
                window2Frozen={window2Frozen}
                marketState={marketState}
                stateBadge={stateBadge}
                refreshedAt={refreshedAt}
                refreshLoading={refreshLoading}
                refreshIntervalSec={refreshIntervalSec}
                onRefreshTuesday={() => void handleRefreshTuesday()}
                onRefreshIntervalChange={setRefreshIntervalSec}
                liveQuotes={w2LiveQuotes}
                liveLoading={w2LiveLoading}
                liveError={w2LiveError}
                liveSource={w2LiveSource}
                liveUpdatedAt={w2LiveUpdatedAt}
                liveRefreshIntervalSec={w2RefreshIntervalSec}
                onRefreshLiveQuotes={() => void handleRefreshW2LiveQuotes()}
                onLiveRefreshIntervalChange={setW2RefreshIntervalSec}
                colorScheme={colorScheme}
                onAddStocksToTheme={onAddStocksToTheme}
                onOpenKline={onOpenKline}
              />
            </div>

            <div className={activeSubTab === 'candidate' ? '' : 'hidden'} aria-hidden={activeSubTab !== 'candidate'}>
              <MondayCandidatePoolSection
                isActive={isActive && activeSubTab === 'candidate'}
                mode="tuesday"
                runId={detail.id}
                rows={detail.candidate_pool}
                badgeText={`周一 Top ${detail.top_n} ∩ 周一最高价 ≤ ${detail.prev_trade_date} 最高价`}
                subtitle={`在 ${detail.mon_date} 收盘后冻结（Top ${stats.raw_top_count ?? detail.top_n} 剔除 ST/北交所/停牌 ${stats.excluded_in_top_count ?? 0} 只、不补足，有效 ${stats.monday_top_count ?? detail.top_n} 只），周二/周三均不重新计算 Top ${detail.top_n}`}
                colorScheme={colorScheme}
                exportUrl={(format) => api.getTuesdayExportUrl(detail.id, 'candidate', format)}
                exportFilename={(format) =>
                  `tuesday_candidate_${detail.week_monday}.${format === 'csv' ? 'csv' : 'txt'}`
                }
                onAddStocksToTheme={onAddStocksToTheme}
                onRowClick={(_, list, idx) => {
                  const stockList = list.map(toStockRowFromCandidate);
                  onOpenKline(stockList[idx], stockList, idx);
                }}
              />
            </div>
          </>
        )}
      </div>
    </main>
  );
};
