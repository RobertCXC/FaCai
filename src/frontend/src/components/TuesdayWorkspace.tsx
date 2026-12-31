import React, { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import {
  ArrowRightLeft,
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
  TrendingUp,
} from 'lucide-react';
import { api, downloadExportFile } from '../api/client';
import { getPriceChangeTextClass } from '../utils/colorScheme';
import { formatAmountYuan, formatPct, formatSignedAmountYuan } from '../utils/format';
import { fetchLiveQuotes, type LiveQuote } from '../utils/liveQuotes';
import { toAshareTxSymbol } from '../utils/stockCode';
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
  TuesdayWindow3Row,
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

function resolveWindow2LiveQuote(
  row: TuesdayMatchedRow,
  liveQuote: LiveQuote | undefined,
  marketState: TuesdayMarketState | null,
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
  if (marketState === 'wed_trading' && row.wed_price != null && row.wed_price > 0) {
    return {
      price: row.wed_price,
      changePct: row.wed_change_pct ?? null,
      amountYuan: row.wed_amount != null && row.wed_amount >= 0 ? row.wed_amount : null,
    };
  }
  if (marketState === 'trading' && row.tue_price > 0) {
    return {
      price: row.tue_price,
      changePct: row.tue_change_pct ?? null,
      amountYuan: row.tue_cum_amount >= 0 ? row.tue_cum_amount : null,
    };
  }
  return { price: null, changePct: null, amountYuan: null };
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

function toStockRowFromMatched(r: TuesdayMatchedRow, liveQuote?: LiveQuote): StockRow {
  const px =
    liveQuote && Number.isFinite(liveQuote.price) && liveQuote.price > 0
      ? liveQuote.price
      : r.wed_price || r.tue_price || r.mon_close;
  const chg =
    liveQuote && Number.isFinite(liveQuote.changePct)
      ? liveQuote.changePct
      : r.wed_change_pct ?? r.tue_change_pct ?? r.mon_change_pct ?? 0;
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
    pattern_tag: '周二见窗口二',
    mcap_yi: r.mcap_yi ?? undefined,
  };
}

function resolveWindow3LiveQuote(
  row: TuesdayWindow3Row,
  liveQuote: LiveQuote | undefined,
  marketState: TuesdayMarketState | null,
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
  if (marketState === 'wed_trading' && row.wed_price != null && row.wed_price > 0) {
    return {
      price: row.wed_price,
      changePct: row.wed_change_pct ?? null,
      amountYuan: row.wed_amount != null && row.wed_amount >= 0 ? row.wed_amount : null,
    };
  }
  return { price: null, changePct: null, amountYuan: null };
}

function toStockRowFromWindow3(r: TuesdayWindow3Row, liveQuote?: LiveQuote): StockRow {
  const px =
    liveQuote && Number.isFinite(liveQuote.price) && liveQuote.price > 0
      ? liveQuote.price
      : r.wed_price || r.tue_price || r.mon_close;
  const chg =
    liveQuote && Number.isFinite(liveQuote.changePct)
      ? liveQuote.changePct
      : r.wed_change_pct ?? 0;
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
    pattern_tag: '周二见窗口三',
    mcap_yi: r.mcap_yi ?? undefined,
  };
}

type Window3SortKey =
  | 'taxonomy'
  | 'live_price'
  | 'live_change_pct'
  | 'live_amount'
  | 'high_breakout_pct'
  | 'wed_price'
  | 'wed_change_pct'
  | 'wed_high'
  | 'tue_high'
  | 'wed_amount'
  | 'trigger_time'
  | 'mon_amount_rank'
  | 'mcap_yi';

const W3_SORT_LABELS: Record<Window3SortKey, string> = {
  taxonomy: '行业 / 主题',
  live_price: '实时价',
  live_change_pct: '实时涨跌',
  live_amount: '实时成交额',
  wed_price: '周三现价',
  wed_change_pct: '周三涨跌',
  wed_high: '周三最高',
  tue_high: '周二最高',
  high_breakout_pct: '突破幅度',
  wed_amount: '周三成交额',
  trigger_time: '触发时刻',
  mon_amount_rank: '周一额排',
  mcap_yi: '总市值(亿)',
};

type MatchedSortKey =
  | 'taxonomy'
  | 'live_price'
  | 'live_change_pct'
  | 'live_amount'
  | 'tue_vs_mon_full_ratio'
  | 'diff_amount'
  | 'tue_cum_amount'
  | 'mon_amount'
  | 'tue_price'
  | 'tue_change_pct'
  | 'tue_high'
  | 'wed_high'
  | 'mon_amount_rank'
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
  const w3TableCaptionId = useId();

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
  const [statusMessage, setStatusMessage] = useState<string>('');
  const [refreshLoading, setRefreshLoading] = useState(false);
  const [refreshError, setRefreshError] = useState<string | null>(null);
  const [refreshIntervalSec, setRefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);

  // Window 3 local search / sort / selection / export / live quotes
  const [w3Search, setW3Search] = useState('');
  const [w3SortKey, setW3SortKey] = useState<Window3SortKey>('high_breakout_pct');
  const [w3SortAsc, setW3SortAsc] = useState(false);
  const [w3SortStatusText, setW3SortStatusText] = useState('');
  const [w3ExportError, setW3ExportError] = useState<string | null>(null);
  const [selectedW3Codes, setSelectedW3Codes] = useState<Set<string>>(new Set());
  const [w3LiveQuotes, setW3LiveQuotes] = useState<Record<string, LiveQuote>>({});
  const [w3LiveSource, setW3LiveSource] = useState<string>('');
  const [w3LiveUpdatedAt, setW3LiveUpdatedAt] = useState<string>('');
  const [w3LiveLoading, setW3LiveLoading] = useState(false);
  const [w3LiveError, setW3LiveError] = useState<string | null>(null);
  const [w3RefreshIntervalSec, setW3RefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);

  // Window 2 local search / sort / selection / export / live quotes
  const [matchedSearch, setMatchedSearch] = useState('');
  const [matchedSortKey, setMatchedSortKey] = useState<MatchedSortKey>('tue_vs_mon_full_ratio');
  const [matchedSortAsc, setMatchedSortAsc] = useState(false);
  const [matchedExportError, setMatchedExportError] = useState<string | null>(null);
  const [selectedMatchedCodes, setSelectedMatchedCodes] = useState<Set<string>>(new Set());
  const [w2LiveQuotes, setW2LiveQuotes] = useState<Record<string, LiveQuote>>({});
  const [w2LiveSource, setW2LiveSource] = useState<string>('');
  const [w2LiveUpdatedAt, setW2LiveUpdatedAt] = useState<string>('');
  const [w2LiveLoading, setW2LiveLoading] = useState(false);
  const [w2LiveError, setW2LiveError] = useState<string | null>(null);
  const [w2RefreshIntervalSec, setW2RefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);

  // Window 1 (Frozen Monday candidate pool) state
  const [showCandidatePool, setShowCandidatePool] = useState(true);
  const [candSearch, setCandSearch] = useState('');
  const [candSortKey, setCandSortKey] = useState<CandidateSortKey>('mon_amount_rank');
  const [candSortAsc, setCandSortAsc] = useState(true);
  const [candPage, setCandPage] = useState(1);
  const [candExportError, setCandExportError] = useState<string | null>(null);
  const [selectedCandCodes, setSelectedCandCodes] = useState<Set<string>>(new Set());

  const refreshReqRef = useRef<{ id: number; inFlight: boolean }>({ id: 0, inFlight: false });
  const w3LiveReqRef = useRef<{
    id: number;
    controller: AbortController | null;
    inFlight: boolean;
  }>({ id: 0, controller: null, inFlight: false });
  const w3LiveQuotesRef = useRef<Record<string, LiveQuote>>({});
  const w3AutoFetchedRunIdRef = useRef<number | null>(null);
  const window3RowsRef = useRef<TuesdayWindow3Row[]>(window3Rows);
  window3RowsRef.current = window3Rows;
  const w2LiveReqRef = useRef<{
    id: number;
    controller: AbortController | null;
    inFlight: boolean;
  }>({ id: 0, controller: null, inFlight: false });
  const w2LiveQuotesRef = useRef<Record<string, LiveQuote>>({});
  const w2AutoFetchedRunIdRef = useRef<number | null>(null);
  const matchedRowsRef = useRef<TuesdayMatchedRow[]>(matchedRows);
  matchedRowsRef.current = matchedRows;
  const detailRef = useRef<TuesdayRunDetail | null>(detail);
  detailRef.current = detail;

  const handleRefreshW3LiveQuotes = useCallback(async (opts?: { skipIfInFlight?: boolean }) => {
    const rows = window3RowsRef.current;
    if (rows.length === 0) return;
    if (opts?.skipIfInFlight && w3LiveReqRef.current.inFlight) return;

    w3LiveReqRef.current.controller?.abort();
    const controller = new AbortController();
    const reqId = w3LiveReqRef.current.id + 1;
    w3LiveReqRef.current = { id: reqId, controller, inFlight: true };
    setW3LiveLoading(true);
    setW3LiveError(null);

    try {
      const seen = new Set<string>();
      const queryItems: Array<{ code: string; tx_symbol: string }> = [];
      for (const r of rows) {
        const code = (r.code || '').trim();
        if (!code || seen.has(code)) continue;
        seen.add(code);
        queryItems.push({
          code,
          tx_symbol: r.tx_symbol || toAshareTxSymbol(code),
        });
      }
      if (queryItems.length === 0) return;

      const { quotes, source } = await fetchLiveQuotes(queryItems, true, {
        signal: controller.signal,
      });
      if (w3LiveReqRef.current.id !== reqId) return;
      w3LiveQuotesRef.current = quotes;
      setW3LiveQuotes(quotes);
      setW3LiveSource(source);
      setW3LiveUpdatedAt(new Date().toLocaleTimeString('zh-CN', { hour12: false }));
    } catch (err: unknown) {
      if (
        w3LiveReqRef.current.id !== reqId ||
        controller.signal.aborted ||
        (err instanceof DOMException && err.name === 'AbortError')
      ) {
        return;
      }
      setW3LiveError(err instanceof Error ? err.message : '窗口三实时行情获取失败');
    } finally {
      if (w3LiveReqRef.current.id === reqId) {
        w3LiveReqRef.current.inFlight = false;
        setW3LiveLoading(false);
      }
    }
  }, []);

  const handleRefreshW2LiveQuotes = useCallback(async (opts?: { skipIfInFlight?: boolean }) => {
    const rows = matchedRowsRef.current;
    if (rows.length === 0) return;
    if (opts?.skipIfInFlight && w2LiveReqRef.current.inFlight) return;

    w2LiveReqRef.current.controller?.abort();
    const controller = new AbortController();
    const reqId = w2LiveReqRef.current.id + 1;
    w2LiveReqRef.current = { id: reqId, controller, inFlight: true };
    setW2LiveLoading(true);
    setW2LiveError(null);

    try {
      const seen = new Set<string>();
      const queryItems: Array<{ code: string; tx_symbol: string }> = [];
      for (const r of rows) {
        const code = (r.code || '').trim();
        if (!code || seen.has(code)) continue;
        seen.add(code);
        queryItems.push({
          code,
          tx_symbol: r.tx_symbol || toAshareTxSymbol(code),
        });
      }
      if (queryItems.length === 0) return;

      const { quotes, source } = await fetchLiveQuotes(queryItems, true, {
        signal: controller.signal,
      });
      if (w2LiveReqRef.current.id !== reqId) return;
      w2LiveQuotesRef.current = quotes;
      setW2LiveQuotes(quotes);
      setW2LiveSource(source);
      setW2LiveUpdatedAt(new Date().toLocaleTimeString('zh-CN', { hour12: false }));
    } catch (err: unknown) {
      if (
        w2LiveReqRef.current.id !== reqId ||
        controller.signal.aborted ||
        (err instanceof DOMException && err.name === 'AbortError')
      ) {
        return;
      }
      setW2LiveError(err instanceof Error ? err.message : '窗口二实时行情获取失败');
    } finally {
      if (w2LiveReqRef.current.id === reqId) {
        w2LiveReqRef.current.inFlight = false;
        setW2LiveLoading(false);
      }
    }
  }, []);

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
      setStatusMessage(res.message || '');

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
      w2LiveQuotesRef.current = nextQuotes;
      setW2LiveQuotes(nextQuotes);
      if (
        (res.market_state === 'trading' || res.market_state === 'wed_trading') &&
        Object.keys(nextQuotes).length > 0
      ) {
        setW2LiveSource(res.quote_source || '后端实时');
        setW2LiveUpdatedAt(
          (res.market_state === 'wed_trading' ? res.wed_refreshed_at : res.refreshed_at) ||
            new Date().toLocaleTimeString('zh-CN', { hour12: false }),
        );
        setW2LiveError(null);
      }

      const hasMissingLiveQuote = nextMatched.some(
        (r) => Boolean(r.code) && !nextQuotes[r.code],
      );
      if (hasMissingLiveQuote && w2AutoFetchedRunIdRef.current !== cur.id) {
        w2AutoFetchedRunIdRef.current = cur.id;
        void handleRefreshW2LiveQuotes();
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
      w3LiveQuotesRef.current = nextW3Quotes;
      setW3LiveQuotes(nextW3Quotes);
      if (res.market_state === 'wed_trading' && Object.keys(nextW3Quotes).length > 0) {
        setW3LiveSource(res.quote_source || '后端实时');
        setW3LiveUpdatedAt(
          res.wed_refreshed_at || new Date().toLocaleTimeString('zh-CN', { hour12: false }),
        );
        setW3LiveError(null);
      }

      const hasMissingW3LiveQuote = nextW3.some(
        (r) => Boolean(r.code) && !nextW3Quotes[r.code],
      );
      if (hasMissingW3LiveQuote && w3AutoFetchedRunIdRef.current !== cur.id) {
        w3AutoFetchedRunIdRef.current = cur.id;
        void handleRefreshW3LiveQuotes();
      }

      // Clean up any selected Window 2 checkboxes that were atomically moved to Window 3
      const movedSet = new Set(nextW3.map((r) => r.code));
      if (movedSet.size > 0) {
        setSelectedMatchedCodes((prev) => {
          let changed = false;
          const next = new Set(prev);
          movedSet.forEach((c) => {
            if (next.delete(c)) changed = true;
          });
          return changed ? next : prev;
        });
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
        w2AutoFetchedRunIdRef.current !== cur.id &&
        matchedRowsRef.current.some((r) => Boolean(r.code) && !w2LiveQuotesRef.current[r.code])
      ) {
        w2AutoFetchedRunIdRef.current = cur.id;
        void handleRefreshW2LiveQuotes();
      }
      if (
        w3AutoFetchedRunIdRef.current !== cur.id &&
        window3RowsRef.current.some((r) => Boolean(r.code) && !w3LiveQuotesRef.current[r.code])
      ) {
        w3AutoFetchedRunIdRef.current = cur.id;
        void handleRefreshW3LiveQuotes();
      }
    } finally {
      if (refreshReqRef.current.id === reqId) {
        refreshReqRef.current.inFlight = false;
        setRefreshLoading(false);
      }
    }
  }, [onDetailUpdated, handleRefreshW2LiveQuotes, handleRefreshW3LiveQuotes]);

  useEffect(() => {
    refreshReqRef.current.id += 1;
    refreshReqRef.current.inFlight = false;
    w3LiveReqRef.current.controller?.abort();
    w3LiveReqRef.current = { id: w3LiveReqRef.current.id + 1, controller: null, inFlight: false };
    w3LiveQuotesRef.current = {};
    w3AutoFetchedRunIdRef.current = null;
    setW3LiveQuotes({});
    setW3LiveSource('');
    setW3LiveUpdatedAt('');
    setW3LiveError(null);
    setW3LiveLoading(false);
    setW3SortStatusText('');
    w2LiveReqRef.current.controller?.abort();
    w2LiveReqRef.current = { id: w2LiveReqRef.current.id + 1, controller: null, inFlight: false };
    w2LiveQuotesRef.current = {};
    w2AutoFetchedRunIdRef.current = null;
    setW2LiveQuotes({});
    setW2LiveSource('');
    setW2LiveUpdatedAt('');
    setW2LiveError(null);
    setW2LiveLoading(false);
    setRefreshError(null);
    setStatusMessage('');
    setCandPage(1);
    setSelectedW3Codes(new Set());
    setSelectedMatchedCodes(new Set());
    setSelectedCandCodes(new Set());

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

    matchedRowsRef.current = detail.matched_pool || [];
    window3RowsRef.current = detail.window3_pool || [];
    setWindow3Rows(detail.window3_pool || []);
    setMatchedRows(detail.matched_pool || []);
    setWindow2Frozen(Boolean(detail.window2_frozen));
    setWindow3Frozen(Boolean(detail.window3_frozen));
    setAsOfTime(detail.last_as_of_time || '');
    setWedAsOfTime(detail.wed_last_as_of_time || '');
    setRefreshedAt(detail.last_refreshed_at || '');
    setWedRefreshedAt(detail.wed_last_refreshed_at || '');
    setMarketState(null);
    void handleRefreshTuesday();

    return () => {
      w3LiveReqRef.current.controller?.abort();
      w3LiveReqRef.current.inFlight = false;
      w2LiveReqRef.current.controller?.abort();
      w2LiveReqRef.current.inFlight = false;
    };
  }, [detail?.id]);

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

  // Auto-refresh interval during Tuesday or Wednesday trading hours.
  useEffect(() => {
    if (refreshIntervalSec <= 0 || !detail) return;
    if (
      marketState === 'historical_closed' ||
      marketState === 'pre_market' ||
      marketState === 'wed_pre_market' ||
      marketState === 'wed_closed'
    ) {
      return;
    }
    const timer = window.setInterval(() => {
      if (document.hidden) return;
      void handleRefreshTuesday({ skipIfInFlight: true });
    }, refreshIntervalSec * 1000);
    return () => window.clearInterval(timer);
  }, [refreshIntervalSec, detail?.id, marketState, handleRefreshTuesday]);

  // Window 3 independent live-quote auto-refresh (works on any trading day, even after W2/W3 freeze).
  useEffect(() => {
    if (w3RefreshIntervalSec <= 0 || !detail || window3Rows.length === 0) return;
    const timer = window.setInterval(() => {
      if (document.hidden) return;
      void handleRefreshW3LiveQuotes({ skipIfInFlight: true });
    }, w3RefreshIntervalSec * 1000);
    return () => window.clearInterval(timer);
  }, [w3RefreshIntervalSec, detail?.id, window3Rows.length, handleRefreshW3LiveQuotes]);

  // Window 2 independent live-quote auto-refresh (works on any trading day, even after W2/W3 freeze).
  useEffect(() => {
    if (w2RefreshIntervalSec <= 0 || !detail || matchedRows.length === 0) return;
    const timer = window.setInterval(() => {
      if (document.hidden) return;
      void handleRefreshW2LiveQuotes({ skipIfInFlight: true });
    }, w2RefreshIntervalSec * 1000);
    return () => window.clearInterval(timer);
  }, [w2RefreshIntervalSec, detail?.id, matchedRows.length, handleRefreshW2LiveQuotes]);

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

  const handleW3Sort = (key: Window3SortKey) => {
    let nextAsc: boolean;
    if (w3SortKey === key) {
      nextAsc = !w3SortAsc;
      setW3SortAsc(nextAsc);
    } else {
      nextAsc = key === 'mon_amount_rank' || key === 'taxonomy' || key === 'trigger_time';
      setW3SortKey(key);
      setW3SortAsc(nextAsc);
    }
    setW3SortStatusText(
      `已按${W3_SORT_LABELS[key]}${nextAsc ? '升序' : '降序'}排列，共 ${filteredWindow3.length} 条`,
    );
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

  const filteredWindow3 = useMemo(() => {
    const q = w3Search.trim().toLowerCase();
    const list = q
      ? window3Rows.filter(
          (r) =>
            r.code.toLowerCase().includes(q) ||
            r.name.toLowerCase().includes(q) ||
            r.board.toLowerCase().includes(q) ||
            matchesStockTaxonomy(r, q),
        )
      : window3Rows;

    return [...list].sort((a, b) => {
      if (w3SortKey === 'taxonomy') {
        const cmp = compareStockTaxonomy(a, b, w3SortAsc);
        if (cmp !== 0) return cmp;
        return (b.high_breakout_pct ?? 0) - (a.high_breakout_pct ?? 0);
      }
      if (w3SortKey === 'trigger_time') {
        const ta = a.trigger_time || '';
        const tb = b.trigger_time || '';
        if (!ta && !tb) return 0;
        if (!ta) return 1;
        if (!tb) return -1;
        const cmp = ta.localeCompare(tb);
        if (cmp !== 0) return w3SortAsc ? cmp : -cmp;
        return (b.high_breakout_pct ?? 0) - (a.high_breakout_pct ?? 0);
      }
      if (
        w3SortKey === 'live_price' ||
        w3SortKey === 'live_change_pct' ||
        w3SortKey === 'live_amount'
      ) {
        const la = resolveWindow3LiveQuote(a, w3LiveQuotes[a.code], marketState);
        const lb = resolveWindow3LiveQuote(b, w3LiveQuotes[b.code], marketState);
        const va =
          w3SortKey === 'live_price'
            ? la.price
            : w3SortKey === 'live_change_pct'
              ? la.changePct
              : la.amountYuan;
        const vb =
          w3SortKey === 'live_price'
            ? lb.price
            : w3SortKey === 'live_change_pct'
              ? lb.changePct
              : lb.amountYuan;
        if (va == null && vb == null) return 0;
        if (va == null) return 1;
        if (vb == null) return -1;
        const diff = va - vb;
        return w3SortAsc ? diff : -diff;
      }
      const va = a[w3SortKey];
      const vb = b[w3SortKey];
      if (va == null && vb == null) return 0;
      if (va == null) return 1;
      if (vb == null) return -1;
      const diff = Number(va) - Number(vb);
      return w3SortAsc ? diff : -diff;
    });
  }, [window3Rows, w3Search, w3SortKey, w3SortAsc, w3LiveQuotes, marketState]);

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
        return (b.tue_vs_mon_full_ratio ?? 0) - (a.tue_vs_mon_full_ratio ?? 0);
      }
      if (
        matchedSortKey === 'live_price' ||
        matchedSortKey === 'live_change_pct' ||
        matchedSortKey === 'live_amount'
      ) {
        const la = resolveWindow2LiveQuote(a, w2LiveQuotes[a.code], marketState);
        const lb = resolveWindow2LiveQuote(b, w2LiveQuotes[b.code], marketState);
        const va =
          matchedSortKey === 'live_price'
            ? la.price
            : matchedSortKey === 'live_change_pct'
              ? la.changePct
              : la.amountYuan;
        const vb =
          matchedSortKey === 'live_price'
            ? lb.price
            : matchedSortKey === 'live_change_pct'
              ? lb.changePct
              : lb.amountYuan;
        if (va == null && vb == null) return 0;
        if (va == null) return 1;
        if (vb == null) return -1;
        const diff = va - vb;
        return matchedSortAsc ? diff : -diff;
      }
      const va = a[matchedSortKey];
      const vb = b[matchedSortKey];
      if (va == null && vb == null) return 0;
      if (va == null) return 1;
      if (vb == null) return -1;
      const diff = Number(va) - Number(vb);
      return matchedSortAsc ? diff : -diff;
    });
  }, [matchedRows, matchedSearch, matchedSortKey, matchedSortAsc, w2LiveQuotes, marketState]);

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

  // Window 3 selection helpers
  const filteredW3Codes = useMemo(
    () => filteredWindow3.map((r) => r.code).filter(Boolean),
    [filteredWindow3],
  );
  const allW3Selected =
    filteredW3Codes.length > 0 && filteredW3Codes.every((c) => selectedW3Codes.has(c));

  const toggleSelectAllW3 = () => {
    setSelectedW3Codes((prev) => {
      const next = new Set(prev);
      if (allW3Selected) {
        filteredW3Codes.forEach((c) => next.delete(c));
      } else {
        filteredW3Codes.forEach((c) => next.add(c));
      }
      return next;
    });
  };

  const toggleSelectW3Code = (code: string) => {
    setSelectedW3Codes((prev) => {
      const next = new Set(prev);
      if (next.has(code)) next.delete(code);
      else next.add(code);
      return next;
    });
  };

  const handleBatchAddW3 = () => {
    if (!onAddStocksToTheme) return;
    const chosen = window3Rows
      .filter((r) => selectedW3Codes.has(r.code))
      .map((r) => ({ symbol: r.code, name: r.name }));
    if (chosen.length > 0) onAddStocksToTheme(chosen);
  };

  // Window 2 selection helpers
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

  // Window 1 selection helpers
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

  const handleExport = async (
    pool: 'window3' | 'matched' | 'candidate',
    format: 'csv' | 'codes',
  ) => {
    if (!detail) return;
    const setErr =
      pool === 'window3'
        ? setW3ExportError
        : pool === 'matched'
          ? setMatchedExportError
          : setCandExportError;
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
  const stateBadge = detail
    ? marketStateBadge(marketState, detail.tue_date, detail.wed_date, asOfTime, wedAsOfTime)
    : null;
  const showWedPreviewOnW2 = useMemo(
    () => matchedRows.some((r) => typeof r.wed_high === 'number' && r.wed_high > 0),
    [matchedRows],
  );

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
            {/* Summary Metrics */}
            <section className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
              <div className="bg-surface border border-hairline rounded-xl p-3">
                <div className="text-[11px] text-ink-muted">基准交易周与数据源</div>
                <div className="text-xs font-semibold text-ink mt-1 tabular-nums">
                  周一 {detail.mon_date}（前高 {detail.prev_trade_date}）
                </div>
                <div className="text-[11px] text-ink-muted mt-0.5 tabular-nums truncate">
                  周二 {detail.tue_date}
                  {detail.wed_date ? ` → 周三 ${detail.wed_date.slice(5)}` : ''} ·{' '}
                  {detail.data_source || '在线行情'}
                </div>
              </div>

              <div className="bg-surface border border-hairline rounded-xl p-3">
                <div className="text-[11px] text-ink-muted flex items-center gap-1">
                  <Lock className="w-3 h-3 text-ink-muted" />
                  窗口一 · 周一收盘冻结池
                </div>
                <div className="text-lg font-semibold text-ink mt-0.5 tabular-nums">
                  {detail.candidate_pool.length}
                  <span className="text-xs font-normal text-ink-muted ml-1">只</span>
                </div>
                <div className="text-[11px] text-ink-muted">
                  Top {stats.monday_top_count ?? detail.top_n} 中 周一高 ≤ 前高
                </div>
              </div>

              <div className="bg-surface border border-hairline rounded-xl p-3">
                <div className="text-[11px] text-ink-secondary font-medium flex items-center gap-1">
                  {window2Frozen && <Lock className="w-3 h-3 text-brand" />}
                  窗口二 · 周二放量当前池
                </div>
                <div className="text-lg font-semibold text-ink mt-0.5 tabular-nums">
                  {matchedRows.length}
                  <span className="text-xs font-normal text-ink-muted ml-1">只</span>
                </div>
                <div className="text-[11px] text-ink-muted tabular-nums">
                  {window2Frozen
                    ? `周二收盘已冻结（已移出 ${window3Rows.length} 只至窗口三）`
                    : asOfTime
                      ? `周二 ${asOfTime}（当日额 > 周一总额）`
                      : '待周二开盘实时筛选'}
                </div>
              </div>

              <div className="bg-surface border border-brand/40 rounded-xl p-3">
                <div className="text-[11px] text-brand font-medium flex items-center gap-1">
                  <TrendingUp className="w-3 h-3" />
                  窗口三 · 周三破周二高点（独立窗口）
                </div>
                <div className="text-lg font-bold text-brand mt-0.5 tabular-nums">
                  {window3Rows.length}
                  <span className="text-xs font-normal ml-1">只</span>
                </div>
                <div className="text-[11px] text-ink-muted tabular-nums">
                  {window3Frozen
                    ? `周三收盘已锁定（${wedAsOfTime || '15:00'} 停止转移）`
                    : wedAsOfTime
                      ? `周三 ${wedAsOfTime}（日内高 > 周二高，原子转移）`
                      : detail.wed_date
                        ? `待周三（${detail.wed_date}）盘中破高转移`
                        : '对应周三休市'}
                </div>
              </div>
            </section>

            {/* Shared Live Refresh & Status Strip */}
            {(refreshError || statusMessage) && (
              <div className="space-y-2">
                {refreshError && (
                  <div className="px-3.5 py-2.5 rounded-xl bg-crimson/10 border border-crimson/30 text-xs text-crimson">
                    {refreshError}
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

            {/* Window 3: Independent Wednesday Intraday High Breakout Window */}
            <section className="bg-surface border border-brand/35 rounded-xl p-4 space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="space-y-1">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="inline-flex items-center justify-center w-5 h-5 rounded-md bg-brand/10 text-brand">
                      <ArrowRightLeft className="w-3.5 h-3.5" />
                    </span>
                    <h3 className="text-sm font-semibold text-ink">
                      窗口三 · 周三突破周二最高价独立窗口（{window3Rows.length} 只）
                    </h3>
                    {window3Frozen ? (
                      <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-medium bg-brand/10 text-brand border border-brand/30">
                        <Lock className="w-3 h-3" />
                        周三已收盘 · 停止转移
                      </span>
                    ) : stateBadge ? (
                      <span
                        className={`inline-flex items-center px-2 py-0.5 rounded-full text-[11px] font-medium border ${stateBadge.cls}`}
                      >
                        {stateBadge.label}
                      </span>
                    ) : null}
                  </div>
                  <p className="text-xs text-ink-muted">
                    数据源自周二收盘冻结的窗口二：周三盘中满足「周三截至当前日内最高价 ＞ 周二全天最高价」（严格大于、前复权、不看成交额）即原子移入本窗口并从窗口二移出，按股票代码去重且永不回写窗口二
                    {wedRefreshedAt
                      ? ` · ${quoteSource || '实时'}更新于 ${wedRefreshedAt}`
                      : refreshedAt
                        ? ` · 最近刷新 ${refreshedAt}`
                        : ''}
                    {w3LiveUpdatedAt
                      ? ` · ${w3LiveSource || '实时'}行情更新于 ${w3LiveUpdatedAt}`
                      : ''}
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
                    {refreshLoading ? '刷新中...' : '刷新实时筛选'}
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

                  <div className="inline-flex items-center gap-1.5">
                    <button
                      type="button"
                      disabled={w3LiveLoading || window3Rows.length === 0}
                      onClick={() => void handleRefreshW3LiveQuotes()}
                      className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand/10 hover:bg-brand/20 border border-brand/30 text-xs font-medium text-brand disabled:opacity-50 transition-colors cursor-pointer"
                    >
                      <RefreshCw className={`w-3.5 h-3.5 ${w3LiveLoading ? 'animate-spin' : ''}`} />
                      {w3LiveLoading ? '行情刷新中...' : '刷新实时行情'}
                    </button>
                    <select
                      value={w3RefreshIntervalSec}
                      onChange={(e) =>
                        setW3RefreshIntervalSec(Number(e.target.value) as 0 | 10 | 30 | 60)
                      }
                      aria-label="窗口三实时行情自动刷新间隔"
                      title="窗口三实时行情自动刷新间隔"
                      className="h-8 px-2 rounded-lg border border-control bg-canvas text-xs text-ink focus:outline-none focus:border-brand cursor-pointer"
                    >
                      <option value={0}>手动</option>
                      <option value={10}>10s</option>
                      <option value={30}>30s</option>
                      <option value={60}>60s</option>
                    </select>
                  </div>

                  <div className="relative">
                    <Search className="w-3.5 h-3.5 text-ink-muted absolute left-2.5 top-1/2 -translate-y-1/2" />
                    <input
                      type="text"
                      value={w3Search}
                      onChange={(e) => setW3Search(e.target.value)}
                      placeholder="搜索代码 / 名称 / 板块 / 主题"
                      className="h-8 pl-8 pr-3 rounded-lg border border-control bg-canvas text-xs text-ink placeholder:text-ink-muted focus:outline-none focus:border-brand w-56"
                    />
                  </div>

                  {onAddStocksToTheme && selectedW3Codes.size > 0 && (
                    <button
                      type="button"
                      onClick={handleBatchAddW3}
                      className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand hover:bg-brand/90 text-xs font-semibold text-white transition-colors cursor-pointer"
                    >
                      <FolderPlus className="w-3.5 h-3.5" />
                      批量加入主题 ({selectedW3Codes.size})
                    </button>
                  )}

                  <button
                    type="button"
                    onClick={() => void handleExport('window3', 'csv')}
                    className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
                  >
                    <Download className="w-3.5 h-3.5" />
                    导出 CSV
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleExport('window3', 'codes')}
                    className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
                  >
                    <FileText className="w-3.5 h-3.5" />
                    导出代码
                  </button>
                </div>
              </div>

              {w3LiveError && (
                <div className="px-3 py-2 rounded-lg bg-crimson/10 border border-crimson/30 text-xs text-crimson">
                  {w3LiveError}
                </div>
              )}

              {w3ExportError && (
                <div className="px-3 py-2 rounded-lg bg-crimson/10 border border-crimson/30 text-xs text-crimson">
                  {w3ExportError}
                </div>
              )}

              <div role="status" aria-live="polite" className="sr-only">
                {w3SortStatusText}
              </div>

              {filteredWindow3.length === 0 ? (
                <div className="py-10 text-center text-xs text-ink-muted border border-dashed border-hairline rounded-lg">
                  {!window2Frozen
                    ? `待周二（${detail.tue_date}）收盘冻结窗口二后，于周三（${detail.wed_date || '下一交易日'}）盘中自动将突破周二最高价的标的移入窗口三。`
                    : marketState === 'wed_pre_market'
                      ? `窗口二已冻结（共 ${matchedRows.length} 只）；周三（${detail.wed_date}）09:25 后满足「周三日内最高价 > 周二全天最高价」将自动移入窗口三。`
                      : w3Search.trim()
                        ? '窗口三中暂无匹配当前搜索词的标的'
                        : '当前暂无从窗口二突破周二全天最高价移入窗口三的标的'}
                </div>
              ) : (
                <div
                  tabIndex={0}
                  role="region"
                  aria-labelledby={w3TableCaptionId}
                  className="overflow-x-auto max-h-[520px] overflow-y-auto border border-hairline rounded-lg"
                >
                  <table className="w-full text-xs text-left border-collapse">
                    <caption id={w3TableCaptionId} className="sr-only">
                      周二见窗口三突破列表
                    </caption>
                    <thead className="sticky top-0 z-10 bg-canvas border-b border-hairline text-ink-secondary">
                      <tr>
                        {onAddStocksToTheme && (
                          <th scope="col" className="py-2 px-2.5 w-8">
                            <input
                              type="checkbox"
                              checked={allW3Selected}
                              onChange={toggleSelectAllW3}
                              title="全选窗口三当前列表"
                              aria-label="全选窗口三当前列表"
                              className="rounded border-control accent-brand cursor-pointer"
                            />
                          </th>
                        )}
                        <th scope="col" className="py-2 px-3 font-medium">代码 / 名称</th>
                        <th scope="col" className="py-2 px-2.5 font-medium">板块</th>
                        <th
                          scope="col"
                          aria-sort={
                            w3SortKey === 'taxonomy'
                              ? w3SortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleW3Sort('taxonomy')}
                            title="按行业与主题中文拼音排序"
                            className="inline-flex items-center min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            行业 / 主题
                            {w3SortKey === 'taxonomy' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {w3SortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            w3SortKey === 'live_price'
                              ? w3SortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right text-brand whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleW3Sort('live_price')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            实时价
                            {w3SortKey === 'live_price' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {w3SortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            w3SortKey === 'live_change_pct'
                              ? w3SortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right text-brand whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleW3Sort('live_change_pct')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            实时涨跌
                            {w3SortKey === 'live_change_pct' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {w3SortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            w3SortKey === 'live_amount'
                              ? w3SortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right text-brand whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleW3Sort('live_amount')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            实时成交额
                            {w3SortKey === 'live_amount' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {w3SortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            w3SortKey === 'wed_price'
                              ? w3SortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleW3Sort('wed_price')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            周三现价
                            {w3SortKey === 'wed_price' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {w3SortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            w3SortKey === 'wed_change_pct'
                              ? w3SortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleW3Sort('wed_change_pct')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            周三涨跌
                            {w3SortKey === 'wed_change_pct' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {w3SortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            w3SortKey === 'wed_high'
                              ? w3SortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right text-brand whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleW3Sort('wed_high')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            周三最高
                            {w3SortKey === 'wed_high' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {w3SortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            w3SortKey === 'tue_high'
                              ? w3SortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleW3Sort('tue_high')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            周二最高
                            {w3SortKey === 'tue_high' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {w3SortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            w3SortKey === 'high_breakout_pct'
                              ? w3SortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right text-brand whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleW3Sort('high_breakout_pct')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            突破幅度
                            {w3SortKey === 'high_breakout_pct' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {w3SortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            w3SortKey === 'wed_amount'
                              ? w3SortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleW3Sort('wed_amount')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            周三成交额
                            {w3SortKey === 'wed_amount' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {w3SortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            w3SortKey === 'trigger_time'
                              ? w3SortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleW3Sort('trigger_time')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            触发时刻
                            {w3SortKey === 'trigger_time' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {w3SortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            w3SortKey === 'mon_amount_rank'
                              ? w3SortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleW3Sort('mon_amount_rank')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            周一额排
                            {w3SortKey === 'mon_amount_rank' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {w3SortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            w3SortKey === 'mcap_yi'
                              ? w3SortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleW3Sort('mcap_yi')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            总市值(亿)
                            {w3SortKey === 'mcap_yi' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {w3SortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th scope="col" className="py-2 px-2.5 font-medium text-center">操作</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-hairline">
                      {filteredWindow3.map((row, rowIdx) => {
                        const checked = selectedW3Codes.has(row.code);
                        const live = resolveWindow3LiveQuote(
                          row,
                          w3LiveQuotes[row.code],
                          marketState,
                        );
                        return (
                          <tr
                            key={row.code}
                            onClick={() => {
                              const list = filteredWindow3.map((item) =>
                                toStockRowFromWindow3(item, w3LiveQuotes[item.code]),
                              );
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
                                  onChange={() => toggleSelectW3Code(row.code)}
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
                              {live.price != null ? live.price.toFixed(2) : '-'}
                            </td>
                            <td
                              className={`py-2 px-2.5 text-right tabular-nums font-semibold bg-brand/5 ${getPriceChangeTextClass(
                                live.changePct,
                                colorScheme,
                              )}`}
                            >
                              {formatPct(live.changePct)}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-ink bg-brand/5">
                              {formatAmountYuan(live.amountYuan)}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums font-medium text-ink">
                              {row.wed_price != null ? row.wed_price.toFixed(2) : '-'}
                            </td>
                            <td
                              className={`py-2 px-2.5 text-right tabular-nums font-medium ${getPriceChangeTextClass(
                                row.wed_change_pct,
                                colorScheme,
                              )}`}
                            >
                              {formatPct(row.wed_change_pct)}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums font-bold text-brand bg-brand/5">
                              {row.wed_high != null ? row.wed_high.toFixed(2) : '-'}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                              {row.tue_high != null ? row.tue_high.toFixed(2) : '-'}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums font-bold text-brand bg-brand/5">
                              {formatPct(row.high_breakout_pct)}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                              {formatAmountYuan(row.wed_amount)}
                            </td>
                            <td className="py-2 px-2.5 text-right font-mono tabular-nums text-ink-secondary">
                              {row.trigger_time || row.as_of_time || '-'}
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
                                    const list = filteredWindow3.map((item) =>
                                      toStockRowFromWindow3(item, w3LiveQuotes[item.code]),
                                    );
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

            {/* Window 2: Tuesday Dynamic Intraday Turnover Comparison -> Frozen post Tuesday Close */}
            <section className="bg-surface border border-hairline rounded-xl p-4 space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="space-y-1">
                  <div className="flex items-center gap-2 flex-wrap">
                    <h3 className="text-sm font-semibold text-ink flex items-center gap-1.5">
                      {window2Frozen && <Lock className="w-3.5 h-3.5 text-brand" />}
                      窗口二 · 周二超周一总成交额池（当前剩余 {matchedRows.length} 只）
                    </h3>
                    {window2Frozen ? (
                      <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-medium bg-canvas border border-hairline text-ink-secondary">
                        周二收盘已冻结 · 已向窗口三移出 {window3Rows.length} 只
                      </span>
                    ) : (
                      stateBadge && (
                        <span
                          className={`inline-flex items-center px-2 py-0.5 rounded-full text-[11px] font-medium border ${stateBadge.cls}`}
                        >
                          {stateBadge.label}
                        </span>
                      )
                    )}
                  </div>
                  <p className="text-xs text-ink-muted">
                    {window2Frozen
                      ? `周二（${detail.tue_date}）收盘后名单已锁定，周三不再重算成交额；触发突破周二最高价的标的自动移入窗口三，未触发标的保留在此供复盘对比`
                      : `仅在冻结候选池（${detail.candidate_pool.length} 只）中动态筛选：周二当日成交金额 ＞ 该股周一总成交金额`}
                    {refreshedAt ? ` · 周二更新于 ${refreshedAt}` : ''}
                    {w2LiveUpdatedAt
                      ? ` · ${w2LiveSource || '实时'}行情更新于 ${w2LiveUpdatedAt}`
                      : ''}
                  </p>
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  {!window2Frozen && (
                    <button
                      type="button"
                      disabled={refreshLoading}
                      onClick={() => void handleRefreshTuesday()}
                      className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand/10 hover:bg-brand/20 border border-brand/30 text-xs font-medium text-brand disabled:opacity-50 transition-colors cursor-pointer"
                    >
                      <RefreshCw className={`w-3.5 h-3.5 ${refreshLoading ? 'animate-spin' : ''}`} />
                      {refreshLoading ? '刷新中...' : '刷新周二对比'}
                    </button>
                  )}

                  <div className="inline-flex items-center gap-1.5">
                    <button
                      type="button"
                      disabled={w2LiveLoading || matchedRows.length === 0}
                      onClick={() => void handleRefreshW2LiveQuotes()}
                      className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand/10 hover:bg-brand/20 border border-brand/30 text-xs font-medium text-brand disabled:opacity-50 transition-colors cursor-pointer"
                    >
                      <RefreshCw className={`w-3.5 h-3.5 ${w2LiveLoading ? 'animate-spin' : ''}`} />
                      {w2LiveLoading ? '行情刷新中...' : '刷新实时行情'}
                    </button>
                    <select
                      value={w2RefreshIntervalSec}
                      onChange={(e) =>
                        setW2RefreshIntervalSec(Number(e.target.value) as 0 | 10 | 30 | 60)
                      }
                      aria-label="窗口二实时行情自动刷新间隔"
                      title="窗口二实时行情自动刷新间隔"
                      className="h-8 px-2 rounded-lg border border-control bg-canvas text-xs text-ink focus:outline-none focus:border-brand cursor-pointer"
                    >
                      <option value={0}>手动</option>
                      <option value={10}>10s</option>
                      <option value={30}>30s</option>
                      <option value={60}>60s</option>
                    </select>
                  </div>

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

              {w2LiveError && (
                <div className="px-3 py-2 rounded-lg bg-crimson/10 border border-crimson/30 text-xs text-crimson">
                  {w2LiveError}
                </div>
              )}

              {matchedExportError && (
                <div className="px-3 py-2 rounded-lg bg-crimson/10 border border-crimson/30 text-xs text-crimson">
                  {matchedExportError}
                </div>
              )}

              {filteredMatched.length === 0 ? (
                <div className="py-10 text-center text-xs text-ink-muted border border-dashed border-hairline rounded-lg">
                  {marketState === 'pre_market'
                    ? `周二（${detail.tue_date}）尚未进入交易时段，09:25 集合竞价后可点击「刷新实时筛选」动态筛选。`
                    : window3Rows.length > 0 && !matchedSearch.trim()
                      ? `窗口二全部 ${window3Rows.length} 只标的均已在周三突破周二最高价并移入窗口三`
                      : '当前暂无满足条件的窗口二剩余标的'}
                </div>
              ) : (
                <div
                  tabIndex={0}
                  role="region"
                  aria-label="周二见窗口二列表"
                  className="overflow-x-auto max-h-[520px] overflow-y-auto border border-hairline rounded-lg"
                >
                  <table className="w-full text-xs text-left border-collapse">
                    <thead className="sticky top-0 z-10 bg-canvas border-b border-hairline text-ink-secondary">
                      <tr>
                        {onAddStocksToTheme && (
                          <th scope="col" className="py-2 px-2.5 w-8">
                            <input
                              type="checkbox"
                              checked={allMatchedSelected}
                              onChange={toggleSelectAllMatched}
                              title="全选当前列表"
                              aria-label="全选当前窗口二列表"
                              className="rounded border-control accent-brand cursor-pointer"
                            />
                          </th>
                        )}
                        <th scope="col" className="py-2 px-3 font-medium">代码 / 名称</th>
                        <th scope="col" className="py-2 px-2.5 font-medium">板块</th>
                        <th
                          scope="col"
                          aria-sort={
                            matchedSortKey === 'taxonomy'
                              ? matchedSortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleMatchedSort('taxonomy')}
                            title="按行业与主题中文拼音排序（无行业/主题排在最后）"
                            className="inline-flex items-center min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            行业 / 主题
                            {matchedSortKey === 'taxonomy' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {matchedSortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            matchedSortKey === 'live_price'
                              ? matchedSortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right text-brand whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleMatchedSort('live_price')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            实时价
                            {matchedSortKey === 'live_price' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {matchedSortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            matchedSortKey === 'live_change_pct'
                              ? matchedSortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right text-brand whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleMatchedSort('live_change_pct')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            实时涨跌
                            {matchedSortKey === 'live_change_pct' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {matchedSortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            matchedSortKey === 'live_amount'
                              ? matchedSortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right text-brand whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleMatchedSort('live_amount')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            实时成交额
                            {matchedSortKey === 'live_amount' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {matchedSortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            matchedSortKey === 'tue_price'
                              ? matchedSortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleMatchedSort('tue_price')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            周二价格
                            {matchedSortKey === 'tue_price' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {matchedSortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            matchedSortKey === 'tue_change_pct'
                              ? matchedSortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleMatchedSort('tue_change_pct')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            周二涨跌
                            {matchedSortKey === 'tue_change_pct' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {matchedSortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            matchedSortKey === 'tue_high'
                              ? matchedSortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleMatchedSort('tue_high')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            周二最高
                            {matchedSortKey === 'tue_high' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {matchedSortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        {showWedPreviewOnW2 && (
                          <th
                            scope="col"
                            aria-sort={
                              matchedSortKey === 'wed_high'
                                ? matchedSortAsc
                                  ? 'ascending'
                                  : 'descending'
                                : undefined
                            }
                            className="py-2 px-2.5 font-medium text-right whitespace-nowrap"
                          >
                            <button
                              type="button"
                              aria-description="Sortable"
                              onClick={() => handleMatchedSort('wed_high')}
                              className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                            >
                              周三最高
                              {matchedSortKey === 'wed_high' && (
                                <span aria-hidden="true" className="ml-0.5">
                                  {matchedSortAsc ? '↑' : '↓'}
                                </span>
                              )}
                            </button>
                          </th>
                        )}
                        <th
                          scope="col"
                          aria-sort={
                            matchedSortKey === 'tue_cum_amount'
                              ? matchedSortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right text-brand whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleMatchedSort('tue_cum_amount')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            周二当日额
                            {matchedSortKey === 'tue_cum_amount' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {matchedSortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            matchedSortKey === 'mon_amount'
                              ? matchedSortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleMatchedSort('mon_amount')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            周一总成交额
                            {matchedSortKey === 'mon_amount' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {matchedSortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            matchedSortKey === 'tue_vs_mon_full_ratio'
                              ? matchedSortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right text-brand whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleMatchedSort('tue_vs_mon_full_ratio')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            超周一量比
                            {matchedSortKey === 'tue_vs_mon_full_ratio' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {matchedSortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            matchedSortKey === 'diff_amount'
                              ? matchedSortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleMatchedSort('diff_amount')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            超额增量
                            {matchedSortKey === 'diff_amount' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {matchedSortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            matchedSortKey === 'mon_amount_rank'
                              ? matchedSortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleMatchedSort('mon_amount_rank')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            周一额排
                            {matchedSortKey === 'mon_amount_rank' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {matchedSortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th
                          scope="col"
                          aria-sort={
                            matchedSortKey === 'mcap_yi'
                              ? matchedSortAsc
                                ? 'ascending'
                                : 'descending'
                              : undefined
                          }
                          className="py-2 px-2.5 font-medium text-right whitespace-nowrap"
                        >
                          <button
                            type="button"
                            aria-description="Sortable"
                            onClick={() => handleMatchedSort('mcap_yi')}
                            className="inline-flex items-center justify-end min-h-[24px] hover:text-ink focus-visible:outline-2 focus-visible:outline-brand rounded cursor-pointer"
                          >
                            总市值(亿)
                            {matchedSortKey === 'mcap_yi' && (
                              <span aria-hidden="true" className="ml-0.5">
                                {matchedSortAsc ? '↑' : '↓'}
                              </span>
                            )}
                          </button>
                        </th>
                        <th scope="col" className="py-2 px-2.5 font-medium text-center">操作</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-hairline">
                      {filteredMatched.map((row, rowIdx) => {
                        const checked = selectedMatchedCodes.has(row.code);
                        const live = resolveWindow2LiveQuote(
                          row,
                          w2LiveQuotes[row.code],
                          marketState,
                        );
                        return (
                          <tr
                            key={row.code}
                            onClick={() => {
                              const list = filteredMatched.map((item) =>
                                toStockRowFromMatched(item, w2LiveQuotes[item.code]),
                              );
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
                              {live.price != null ? live.price.toFixed(2) : '-'}
                            </td>
                            <td
                              className={`py-2 px-2.5 text-right tabular-nums font-semibold bg-brand/5 ${getPriceChangeTextClass(
                                live.changePct,
                                colorScheme,
                              )}`}
                            >
                              {formatPct(live.changePct)}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-ink bg-brand/5">
                              {formatAmountYuan(live.amountYuan)}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums font-medium text-ink">
                              {row.tue_price.toFixed(2)}
                            </td>
                            <td
                              className={`py-2 px-2.5 text-right tabular-nums font-medium ${getPriceChangeTextClass(
                                row.tue_change_pct,
                                colorScheme,
                              )}`}
                            >
                              {formatPct(row.tue_change_pct)}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums font-medium text-ink">
                              {row.tue_high != null ? row.tue_high.toFixed(2) : '-'}
                            </td>
                            {showWedPreviewOnW2 && (
                              <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                                {row.wed_high != null ? row.wed_high.toFixed(2) : '-'}
                              </td>
                            )}
                            <td className="py-2 px-2.5 text-right tabular-nums font-medium text-ink bg-brand/5">
                              {formatAmountYuan(row.tue_cum_amount)}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                              {formatAmountYuan(row.mon_amount)}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums font-bold text-brand bg-brand/5">
                              {row.tue_vs_mon_full_ratio != null
                                ? `${row.tue_vs_mon_full_ratio.toFixed(2)}x`
                                : '-'}
                            </td>
                            <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
                              {formatSignedAmountYuan(row.diff_amount)}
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
                                    const list = filteredMatched.map((item) =>
                                      toStockRowFromMatched(item, w2LiveQuotes[item.code]),
                                    );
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
                    在 {detail.mon_date} 收盘后冻结（Top {stats.raw_top_count ?? detail.top_n} 剔除 ST/北交所/停牌 {stats.excluded_in_top_count ?? 0} 只、不补足，有效 {stats.monday_top_count ?? detail.top_n} 只），周二/周三均不重新计算 Top {detail.top_n}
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
                              <th scope="col" className="py-2 px-2.5 w-8">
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
                            <th scope="col" className="py-2 px-3 font-medium">代码 / 名称</th>
                            <th scope="col" className="py-2 px-2.5 font-medium">板块</th>
                            <th
                              scope="col"
                              onClick={() => handleCandSort('taxonomy')}
                              title="按行业与主题中文拼音排序（无行业/主题排在最后）"
                              className="py-2 px-2.5 font-medium cursor-pointer hover:text-ink select-none whitespace-nowrap"
                            >
                              行业 / 主题{candSortKey === 'taxonomy' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              scope="col"
                              onClick={() => handleCandSort('mon_amount_rank')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              周一额排{candSortKey === 'mon_amount_rank' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              scope="col"
                              onClick={() => handleCandSort('mon_amount')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              周一成交额{candSortKey === 'mon_amount' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              scope="col"
                              onClick={() => handleCandSort('mon_close')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              周一收盘{candSortKey === 'mon_close' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              scope="col"
                              onClick={() => handleCandSort('mon_change_pct')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              周一涨跌{candSortKey === 'mon_change_pct' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              scope="col"
                              onClick={() => handleCandSort('mon_high')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              周一最高{candSortKey === 'mon_high' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              scope="col"
                              onClick={() => handleCandSort('prev_high')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              前日最高{candSortKey === 'prev_high' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              scope="col"
                              onClick={() => handleCandSort('high_diff_pct')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              高点差幅{candSortKey === 'high_diff_pct' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th
                              scope="col"
                              onClick={() => handleCandSort('mcap_yi')}
                              className="py-2 px-2.5 font-medium text-right cursor-pointer hover:text-ink select-none"
                            >
                              总市值(亿){candSortKey === 'mcap_yi' ? (candSortAsc ? ' ↑' : ' ↓') : ''}
                            </th>
                            <th scope="col" className="py-2 px-2.5 font-medium text-center">操作</th>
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
                                  className={`py-2 px-2.5 text-right tabular-nums font-medium ${getPriceChangeTextClass(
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
