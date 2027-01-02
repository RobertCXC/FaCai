import React, { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { Calendar, Flame, Layers, Lock, Play, RefreshCw, Sparkles, TrendingUp } from 'lucide-react';
import { api } from '../api/client';
import { useAutoRefresh } from '../hooks/useAutoRefresh';
import { useLiveQuotes } from '../hooks/useLiveQuotes';
import { usePreserveScroll } from '../hooks/usePreserveScroll';
import { getPriceChangeTextClass } from '../utils/colorScheme';
import { formatAmountYuan, formatPct } from '../utils/format';
import type { LiveQuote } from '../utils/liveQuotes';
import {
  StockThemeCell,
  compareStockTaxonomy,
  matchesStockTaxonomy,
} from './StockThemeCell';
import { TaskProgressBar } from './TaskProgressBar';
import { MondayCandidatePoolSection } from './weekly/MondayCandidatePoolSection';
import {
  WeeklyPoolTableSection,
  type WeeklyPoolColumn,
} from './weekly/WeeklyPoolTableSection';
import type { ColorScheme } from '../types/common';
import type { StockRow, TaskStatus } from '../types/screener';
import type {
  WednesdayCandidateRow,
  WednesdayMarketState,
  WednesdayRunDetail,
  WednesdayStockRow,
} from '../types/weeklyWindow';

type WednesdaySubTab = 'overlap' | 'wednesday' | 'tuesday' | 'candidate';

const WEDNESDAY_SUBTAB_STORAGE_KEY = 'givemimoney.wednesday.subTab.v1';

function loadSavedWednesdaySubTab(): WednesdaySubTab | null {
  try {
    const raw = window.localStorage.getItem(WEDNESDAY_SUBTAB_STORAGE_KEY);
    if (
      raw === 'overlap' ||
      raw === 'wednesday' ||
      raw === 'tuesday' ||
      raw === 'candidate'
    ) {
      return raw;
    }
    return null;
  } catch {
    return null;
  }
}

function saveWednesdaySubTab(tab: WednesdaySubTab): void {
  try {
    window.localStorage.setItem(WEDNESDAY_SUBTAB_STORAGE_KEY, tab);
  } catch {
    // ignore storage errors
  }
}

interface WednesdayWorkspaceProps {
  isActive?: boolean;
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

interface PoolWindowSectionProps {
  isActive?: boolean;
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
  liveError?: string | null;
  liveSource?: string;
  liveUpdatedAt?: string;
  liveRefreshIntervalSec?: 0 | 10 | 30 | 60;
  liveRefreshSelectAriaLabel?: string;
  onRefreshLiveQuotes?: () => void;
  onLiveRefreshIntervalChange?: (sec: 0 | 10 | 30 | 60) => void;
  headerExtra?: React.ReactNode;
  onBatchAddToTheme?: (stocks: { symbol: string; name: string }[]) => void;
  onOpenKline: (stock: StockRow, list?: StockRow[], index?: number) => void;
}

const PoolWindowSection: React.FC<PoolWindowSectionProps> = ({
  isActive = true,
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
  liveError = null,
  liveSource = '',
  liveUpdatedAt = '',
  liveRefreshIntervalSec = 0,
  liveRefreshSelectAriaLabel,
  onRefreshLiveQuotes,
  onLiveRefreshIntervalChange,
  headerExtra,
  onBatchAddToTheme,
  onOpenKline,
}) => {
  const tagLabel =
    poolType === 'overlap'
      ? '周三见并集'
      : poolType === 'wednesday'
        ? '周三见窗口三'
        : '周三见窗口二';

  const matchesSearch = useCallback((r: WednesdayStockRow, q: string) => {
    return (
      r.code.toLowerCase().includes(q) ||
      r.name.toLowerCase().includes(q) ||
      r.board.toLowerCase().includes(q) ||
      matchesStockTaxonomy(r, q)
    );
  }, []);

  const sortComparator = useCallback(
    (a: WednesdayStockRow, b: WednesdayStockRow, sortKey: PoolSortKey, sortAsc: boolean) => {
      if (sortKey === 'taxonomy') {
        const cmp = compareStockTaxonomy(a, b, sortAsc);
        if (cmp !== 0) return cmp;
        return (
          (b.wed_vs_mon_ratio ?? b.tue_vs_mon_ratio ?? 0) -
          (a.wed_vs_mon_ratio ?? a.tue_vs_mon_ratio ?? 0)
        );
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
    },
    [liveQuotes, marketState, poolType],
  );

  const columns = useMemo<WeeklyPoolColumn<WednesdayStockRow, PoolSortKey>[]>(() => {
    const baseCols: WeeklyPoolColumn<WednesdayStockRow, PoolSortKey>[] = [
      {
        id: 'name',
        label: '代码 / 名称',
        thClassName: 'py-2 px-3 font-medium',
        renderCell: (row) => (
          <td className="py-2 px-3 whitespace-nowrap">
            <div className="font-semibold text-ink">{row.name}</div>
            <div className="text-[11px] text-ink-muted tabular-nums">{row.code}</div>
          </td>
        ),
      },
      {
        id: 'board',
        label: '板块',
        renderCell: (row) => (
          <td className="py-2 px-2.5 whitespace-nowrap">
            <span className="inline-flex px-1.5 py-0.5 rounded bg-canvas border border-hairline text-[11px] text-ink-secondary">
              {row.board}
            </span>
          </td>
        ),
      },
      {
        id: 'taxonomy',
        label: '行业 / 主题',
        sortKey: 'taxonomy',
        thClassName: 'py-2 px-2.5 font-medium',
        renderCell: (row) => (
          <td className="py-2 px-2.5">
            <StockThemeCell row={row} />
          </td>
        ),
      },
      {
        id: 'mon_amount_rank',
        label: '周一额排',
        sortKey: 'mon_amount_rank',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium',
        renderCell: (row) => {
          const rankVal = row.mon_amount_rank ?? row.mon_vol_rank;
          return (
            <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
              {rankVal != null ? `#${rankVal}` : '-'}
            </td>
          );
        },
      },
      {
        id: 'live_price',
        label: '实时价',
        sortKey: 'live_price',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium text-brand',
        renderCell: (row) => {
          const live = resolveWednesdayLiveQuote(
            row,
            liveQuotes[row.code],
            marketState,
            poolType,
          );
          return (
            <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-ink bg-brand/5">
              {live.price != null ? live.price.toFixed(2) : '-'}
            </td>
          );
        },
      },
      {
        id: 'live_change_pct',
        label: '实时涨跌',
        sortKey: 'live_change_pct',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium text-brand',
        renderCell: (row) => {
          const live = resolveWednesdayLiveQuote(
            row,
            liveQuotes[row.code],
            marketState,
            poolType,
          );
          return (
            <td
              className={`py-2 px-2.5 text-right tabular-nums font-semibold bg-brand/5 ${getPriceChangeTextClass(
                live.changePct,
                colorScheme,
              )}`}
            >
              {formatPct(live.changePct)}
            </td>
          );
        },
      },
      {
        id: 'live_amount',
        label: '实时成交额',
        sortKey: 'live_amount',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium text-brand',
        renderCell: (row) => {
          const live = resolveWednesdayLiveQuote(
            row,
            liveQuotes[row.code],
            marketState,
            poolType,
          );
          return (
            <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-ink bg-brand/5">
              {formatAmountYuan(live.amountYuan)}
            </td>
          );
        },
      },
      {
        id: 'mon_amount',
        label: '周一额',
        sortKey: 'mon_amount',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
            {formatAmountYuan(row.mon_amount)}
          </td>
        ),
      },
      {
        id: 'tue_amount',
        label: '周二额',
        sortKey: 'tue_amount',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
            {formatAmountYuan(row.tue_amount)}
          </td>
        ),
      },
      {
        id: 'tue_vs_mon_ratio',
        label: '周二/周一',
        sortKey: 'tue_vs_mon_ratio',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-brand">
            {row.tue_vs_mon_ratio != null ? `${row.tue_vs_mon_ratio.toFixed(2)}x` : '-'}
          </td>
        ),
      },
    ];

    if (showWednesdayCols) {
      baseCols.push(
        {
          id: 'wed_amount',
          label: '周三额',
          sortKey: 'wed_amount',
          align: 'right',
          thClassName: 'py-2 px-2.5 font-medium',
          renderCell: (row) => (
            <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
              {formatAmountYuan(row.wed_amount)}
            </td>
          ),
        },
        {
          id: 'wed_vs_tue_ratio',
          label: '周三/周二',
          sortKey: 'wed_vs_tue_ratio',
          align: 'right',
          thClassName: 'py-2 px-2.5 font-medium',
          renderCell: (row) => {
            const wedVsTue =
              row.wed_vs_tue_ratio ??
              (row.wed_amount != null && row.tue_amount != null && row.tue_amount > 0
                ? row.wed_amount / row.tue_amount
                : null);
            return (
              <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-brand">
                {wedVsTue != null ? `${wedVsTue.toFixed(2)}x` : '-'}
              </td>
            );
          },
        },
        {
          id: 'wed_vs_mon_ratio',
          label: '周三/周一',
          sortKey: 'wed_vs_mon_ratio',
          align: 'right',
          thClassName: 'py-2 px-2.5 font-medium',
          renderCell: (row) => (
            <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-ink">
              {row.wed_vs_mon_ratio != null ? `${row.wed_vs_mon_ratio.toFixed(2)}x` : '-'}
            </td>
          ),
        },
      );
    }

    if (poolType === 'overlap') {
      baseCols.push({
        id: 'window_source',
        label: '入选窗口',
        renderCell: (row) => (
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
        ),
      });
    }

    baseCols.push({
      id: 'mcap_yi',
      label: '市值(亿)',
      sortKey: 'mcap_yi',
      align: 'right',
      thClassName: 'py-2 px-2.5 font-medium',
      renderCell: (row) => (
        <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
          {row.mcap_yi != null ? row.mcap_yi.toFixed(1) : '-'}
        </td>
      ),
    });

    return baseCols;
  }, [liveQuotes, marketState, poolType, colorScheme, showWednesdayCols]);

  return (
    <WeeklyPoolTableSection
      isActive={isActive}
      title={title}
      subtitle={subtitle}
      badge={badge}
      accent={accent}
      rows={rows}
      getCode={(r) => r.code}
      getName={(r) => r.name}
      matchesSearch={matchesSearch}
      columns={columns}
      defaultSortKey={defaultSortKey}
      sortComparator={sortComparator}
      getInitialSortAsc={(key) => key === 'mon_amount_rank' || key === 'taxonomy'}
      regionAriaLabel={title}
      resetKey={runId}
      isStatic={isStatic}
      emptyText={emptyText}
      exportUrl={(format) => api.getWednesdayExportUrl(runId, poolType, format)}
      exportFilename={(format) =>
        `wednesday_${poolType}_${weekMonday}.${format === 'csv' ? 'csv' : 'txt'}`
      }
      headerExtra={headerExtra}
      liveLoading={liveLoading}
      liveError={liveError}
      liveSource={liveSource}
      liveUpdatedAt={liveUpdatedAt}
      liveRefreshIntervalSec={liveRefreshIntervalSec}
      liveRefreshSelectAriaLabel={liveRefreshSelectAriaLabel ?? `${title}实时行情自动刷新间隔`}
      onRefreshLiveQuotes={onRefreshLiveQuotes}
      onLiveRefreshIntervalChange={onLiveRefreshIntervalChange}
      onAddStocksToTheme={onBatchAddToTheme}
      actionHeaderLabel="K 线"
      onRowClick={(_, list, idx) => {
        const stockList = list.map((x) => toStockRowFromWed(x, tagLabel, liveQuotes[x.code]));
        onOpenKline(stockList[idx], stockList, idx);
      }}
    />
  );
};

export const WednesdayWorkspace: React.FC<WednesdayWorkspaceProps> = ({
  isActive = true,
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
  const mainRef = useRef<HTMLElement>(null);
  usePreserveScroll(mainRef, isActive);

  const hasSavedSubTabRef = useRef<boolean>(loadSavedWednesdaySubTab() !== null);
  const [activeSubTab, setActiveSubTab] = useState<WednesdaySubTab>(
    () => loadSavedWednesdaySubTab() ?? 'overlap',
  );
  const handleSelectSubTab = useCallback((tab: WednesdaySubTab) => {
    hasSavedSubTabRef.current = true;
    saveWednesdaySubTab(tab);
    setActiveSubTab(tab);
  }, []);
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
  const [refreshLoading, setRefreshLoading] = useState(false);
  const [refreshError, setRefreshError] = useState<string | null>(null);
  const [refreshIntervalSec, setRefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);
  const [overlapRefreshIntervalSec, setOverlapRefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);
  const [wedRefreshIntervalSec, setWedRefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);
  const [tueRefreshIntervalSec, setTueRefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);

  const refreshReqRef = useRef<{ id: number; inFlight: boolean }>({ id: 0, inFlight: false });
  const pendingRefreshRunIdRef = useRef<number | null>(null);
  const overlapAutoFetchedRunIdRef = useRef<number | null>(null);
  const wedAutoFetchedRunIdRef = useRef<number | null>(null);
  const tueAutoFetchedRunIdRef = useRef<number | null>(null);
  const tuesdayRowsRef = useRef<WednesdayStockRow[]>(tuesdayRows);
  tuesdayRowsRef.current = tuesdayRows;
  const wednesdayRowsRef = useRef<WednesdayStockRow[]>(wednesdayRows);
  wednesdayRowsRef.current = wednesdayRows;
  const overlapRowsRef = useRef<WednesdayStockRow[]>(overlapRows);
  overlapRowsRef.current = overlapRows;
  const detailRef = useRef<WednesdayRunDetail | null>(detail);
  detailRef.current = detail;
  const isActiveRef = useRef(isActive);
  isActiveRef.current = isActive;
  const activeSubTabRef = useRef<WednesdaySubTab>(activeSubTab);
  activeSubTabRef.current = activeSubTab;

  const isRefreshLiveTrading = marketState === 'tue_trading';

  const {
    quotes: overlapLiveQuotes,
    quotesRef: overlapLiveQuotesRef,
    source: overlapLiveSource,
    updatedAt: overlapLiveUpdatedAt,
    loading: overlapLiveLoading,
    error: overlapLiveError,
    refresh: handleRefreshOverlapLiveQuotes,
    seedQuotes: seedOverlapLiveQuotes,
    reset: resetOverlapLiveQuotes,
  } = useLiveQuotes({
    items: overlapRows,
    enabled: isActive && Boolean(detail) && !isStatic && activeSubTab === 'overlap',
    intervalSec:
      refreshIntervalSec > 0 && isRefreshLiveTrading ? 0 : overlapRefreshIntervalSec,
    resetKey: detail?.id ?? null,
    errorMessage: '最终并集实时行情获取失败',
  });

  const {
    quotes: wedLiveQuotes,
    quotesRef: wedLiveQuotesRef,
    source: wedLiveSource,
    updatedAt: wedLiveUpdatedAt,
    loading: wedLiveLoading,
    error: wedLiveError,
    refresh: handleRefreshWedLiveQuotes,
    seedQuotes: seedWedLiveQuotes,
    reset: resetWedLiveQuotes,
  } = useLiveQuotes({
    items: wednesdayRows,
    enabled: isActive && Boolean(detail) && !isStatic && activeSubTab === 'wednesday',
    intervalSec:
      refreshIntervalSec > 0 && isRefreshLiveTrading ? 0 : wedRefreshIntervalSec,
    resetKey: detail?.id ?? null,
    errorMessage: '窗口三实时行情获取失败',
  });

  const {
    quotes: tueLiveQuotes,
    quotesRef: tueLiveQuotesRef,
    source: tueLiveSource,
    updatedAt: tueLiveUpdatedAt,
    loading: tueLiveLoading,
    error: tueLiveError,
    refresh: handleRefreshTueLiveQuotes,
    seedQuotes: seedTueLiveQuotes,
    reset: resetTueLiveQuotes,
  } = useLiveQuotes({
    items: tuesdayRows,
    enabled: isActive && Boolean(detail) && !isStatic && activeSubTab === 'tuesday',
    intervalSec:
      refreshIntervalSec > 0 && isRefreshLiveTrading ? 0 : tueRefreshIntervalSec,
    resetKey: detail?.id ?? null,
    errorMessage: '窗口二实时行情获取失败',
  });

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

        const nextQuotes: Record<string, LiveQuote> = {};
        const prevQuotes = {
          ...tueLiveQuotesRef.current,
          ...wedLiveQuotesRef.current,
          ...overlapLiveQuotesRef.current,
        };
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

        const isLivePhase =
          res.market_state === 'tue_trading' || res.market_state === 'wed_trading';
        const seedMeta =
          isLivePhase && Object.keys(nextQuotes).length > 0
            ? {
                source: res.quote_source || '后端实时',
                updatedAt:
                  (res.market_state === 'wed_trading'
                    ? res.wed_refreshed_at
                    : res.tue_refreshed_at) ||
                  new Date().toLocaleTimeString('zh-CN', { hour12: false }),
                clearError: true,
              }
            : undefined;
        seedOverlapLiveQuotes(nextQuotes, seedMeta);
        seedWedLiveQuotes(nextQuotes, seedMeta);
        seedTueLiveQuotes(nextQuotes, seedMeta);

        if (isActiveRef.current && res.market_state !== 'tue_trading') {
          const currentTab = activeSubTabRef.current;
          if (currentTab === 'overlap' && overlapAutoFetchedRunIdRef.current !== cur.id) {
            const missing = nextOverlap.filter((r) => Boolean(r.code) && !nextQuotes[r.code]);
            if (missing.length > 0) {
              overlapAutoFetchedRunIdRef.current = cur.id;
              void handleRefreshOverlapLiveQuotes({ itemsOverride: missing, merge: true });
            }
          } else if (currentTab === 'wednesday' && wedAutoFetchedRunIdRef.current !== cur.id) {
            const missing = nextWed.filter((r) => Boolean(r.code) && !nextQuotes[r.code]);
            if (missing.length > 0) {
              wedAutoFetchedRunIdRef.current = cur.id;
              void handleRefreshWedLiveQuotes({ itemsOverride: missing, merge: true });
            }
          } else if (currentTab === 'tuesday' && tueAutoFetchedRunIdRef.current !== cur.id) {
            const wedCodes = new Set(nextWed.map((r) => r.code));
            const missing = (
              res.market_state === 'wed_trading'
                ? nextTue.filter((r) => !wedCodes.has(r.code))
                : nextTue
            ).filter((r) => Boolean(r.code) && !nextQuotes[r.code]);
            if (missing.length > 0) {
              tueAutoFetchedRunIdRef.current = cur.id;
              void handleRefreshTueLiveQuotes({ itemsOverride: missing, merge: true });
            }
          }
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
        if (isActiveRef.current) {
          const currentTab = activeSubTabRef.current;
          if (currentTab === 'overlap' && overlapAutoFetchedRunIdRef.current !== cur.id) {
            const missing = overlapRowsRef.current.filter(
              (r) => Boolean(r.code) && !overlapLiveQuotesRef.current[r.code],
            );
            if (missing.length > 0) {
              overlapAutoFetchedRunIdRef.current = cur.id;
              void handleRefreshOverlapLiveQuotes({ itemsOverride: missing, merge: true });
            }
          } else if (currentTab === 'wednesday' && wedAutoFetchedRunIdRef.current !== cur.id) {
            const missing = wednesdayRowsRef.current.filter(
              (r) => Boolean(r.code) && !wedLiveQuotesRef.current[r.code],
            );
            if (missing.length > 0) {
              wedAutoFetchedRunIdRef.current = cur.id;
              void handleRefreshWedLiveQuotes({ itemsOverride: missing, merge: true });
            }
          } else if (currentTab === 'tuesday' && tueAutoFetchedRunIdRef.current !== cur.id) {
            const missing = tuesdayRowsRef.current.filter(
              (r) => Boolean(r.code) && !tueLiveQuotesRef.current[r.code],
            );
            if (missing.length > 0) {
              tueAutoFetchedRunIdRef.current = cur.id;
              void handleRefreshTueLiveQuotes({ itemsOverride: missing, merge: true });
            }
          }
        }
      } finally {
        if (refreshReqRef.current.id === reqId) {
          refreshReqRef.current.inFlight = false;
          setRefreshLoading(false);
        }
      }
    },
    [
      isStatic,
      onDetailUpdated,
      handleRefreshOverlapLiveQuotes,
      handleRefreshWedLiveQuotes,
      handleRefreshTueLiveQuotes,
      overlapLiveQuotesRef,
      wedLiveQuotesRef,
      tueLiveQuotesRef,
      seedOverlapLiveQuotes,
      seedWedLiveQuotes,
      seedTueLiveQuotes,
    ],
  );

  useEffect(() => {
    refreshReqRef.current.id += 1;
    refreshReqRef.current.inFlight = false;
    pendingRefreshRunIdRef.current = null;
    resetOverlapLiveQuotes();
    resetWedLiveQuotes();
    resetTueLiveQuotes();
    overlapAutoFetchedRunIdRef.current = null;
    wedAutoFetchedRunIdRef.current = null;
    tueAutoFetchedRunIdRef.current = null;
    setRefreshError(null);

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

    const nextTue = detail.tuesday_pool || [];
    const nextWed = detail.wednesday_pool || [];
    const nextOverlap = detail.overlap_pool || [];
    tuesdayRowsRef.current = nextTue;
    wednesdayRowsRef.current = nextWed;
    overlapRowsRef.current = nextOverlap;
    setCandidateRows(detail.candidate_pool || []);
    setTuesdayRows(nextTue);
    setWednesdayRows(nextWed);
    setOverlapRows(nextOverlap);
    setWindow2Frozen(Boolean(detail.window2_frozen));
    setWindow3Frozen(Boolean(detail.window3_frozen));
    setTueAsOf(detail.tue_last_as_of_time || '');
    setWedAsOf(detail.wed_last_as_of_time || '');
    setTueRefreshedAt(detail.tue_last_refreshed_at || '');
    setWedRefreshedAt(detail.wed_last_refreshed_at || '');
    setMarketState(null);
    if (!hasSavedSubTabRef.current) {
      setActiveSubTab(
        nextOverlap.length > 0
          ? 'overlap'
          : nextWed.length > 0
            ? 'wednesday'
            : nextTue.length > 0
              ? 'tuesday'
              : 'overlap',
      );
    }
    if (!isStatic) {
      if (isActiveRef.current) {
        void handleRefreshWednesday();
      } else {
        pendingRefreshRunIdRef.current = detail.id;
      }
    }
  }, [detail?.id]);

  useEffect(() => {
    if (!isActive || isStatic || !detail) return;
    if (pendingRefreshRunIdRef.current === detail.id) {
      pendingRefreshRunIdRef.current = null;
      void handleRefreshWednesday();
    }
  }, [isActive, isStatic, detail, handleRefreshWednesday]);

  // On-demand one-shot live quote hydration when switching to a pool sub-tab in non-live phase
  useEffect(() => {
    if (!isActive || isStatic || !detail || marketState == null || marketState === 'tue_trading') {
      return;
    }
    if (activeSubTab === 'overlap' && overlapAutoFetchedRunIdRef.current !== detail.id) {
      const missing = overlapRowsRef.current.filter(
        (r) => Boolean(r.code) && !overlapLiveQuotesRef.current[r.code],
      );
      if (missing.length > 0) {
        overlapAutoFetchedRunIdRef.current = detail.id;
        void handleRefreshOverlapLiveQuotes({ itemsOverride: missing, merge: true });
      }
    } else if (activeSubTab === 'wednesday' && wedAutoFetchedRunIdRef.current !== detail.id) {
      const missing = wednesdayRowsRef.current.filter(
        (r) => Boolean(r.code) && !wedLiveQuotesRef.current[r.code],
      );
      if (missing.length > 0) {
        wedAutoFetchedRunIdRef.current = detail.id;
        void handleRefreshWedLiveQuotes({ itemsOverride: missing, merge: true });
      }
    } else if (activeSubTab === 'tuesday' && tueAutoFetchedRunIdRef.current !== detail.id) {
      const wedCodes = new Set(wednesdayRowsRef.current.map((r) => r.code));
      const missing = (
        marketState === 'wed_trading'
          ? tuesdayRowsRef.current.filter((r) => !wedCodes.has(r.code))
          : tuesdayRowsRef.current
      ).filter((r) => Boolean(r.code) && !tueLiveQuotesRef.current[r.code]);
      if (missing.length > 0) {
        tueAutoFetchedRunIdRef.current = detail.id;
        void handleRefreshTueLiveQuotes({ itemsOverride: missing, merge: true });
      }
    }
  }, [
    isActive,
    isStatic,
    activeSubTab,
    detail?.id,
    marketState,
    handleRefreshOverlapLiveQuotes,
    handleRefreshWedLiveQuotes,
    handleRefreshTueLiveQuotes,
    overlapLiveQuotesRef,
    wedLiveQuotesRef,
    tueLiveQuotesRef,
  ]);

  useEffect(() => {
    if (!detail) return;
    const nextTue = detail.tuesday_pool || [];
    const nextWed = detail.wednesday_pool || [];
    const nextOverlap = detail.overlap_pool || [];
    tuesdayRowsRef.current = nextTue;
    wednesdayRowsRef.current = nextWed;
    overlapRowsRef.current = nextOverlap;
    setCandidateRows(detail.candidate_pool || []);
    setTuesdayRows(nextTue);
    setWednesdayRows(nextWed);
    setOverlapRows(nextOverlap);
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

  const isClosedOrPreMarket =
    marketState === 'historical_closed' ||
    marketState === 'pre_market' ||
    marketState === 'tue_closed' ||
    marketState === 'wed_pre_market' ||
    marketState === 'wed_closed';
  useAutoRefresh(
    handleRefreshWednesday,
    refreshIntervalSec,
    isActive && Boolean(detail) && !isStatic && !isClosedOrPreMarket && activeSubTab !== 'candidate',
  );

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

  const previewTopN = parseWednesdayTopN(topNInput).value ?? DEFAULT_WEDNESDAY_TOP_N;
  const isRunning = activeTask?.status === 'running';
  const isWednesdayTask = activeTask?.strategy === 'wednesday_see';
  const isWednesdayTaskRunning = isRunning && isWednesdayTask;
  const stats = detail?.stats || {};
  const availableWeeks = detail?.available_weeks || [];
  const stateBadge = detail
    ? marketStateBadge(marketState, detail.tue_date, detail.wed_date, tueAsOf, wedAsOf)
    : null;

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
    <main ref={mainRef} className="flex-1 overflow-y-auto">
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
            {refreshError && (
              <div className="px-3.5 py-2.5 rounded-xl bg-crimson/10 border border-crimson/30 text-xs text-crimson">
                {refreshError}
              </div>
            )}

            {/* Sub-Tab Bar */}
            <div
              className="bg-surface border border-hairline rounded-xl px-3 flex items-center gap-1 overflow-x-auto"
              role="tablist"
              aria-label="周三见数据窗口视图"
            >
              <button
                type="button"
                role="tab"
                aria-selected={activeSubTab === 'overlap'}
                onClick={() => handleSelectSubTab('overlap')}
                className={`shrink-0 inline-flex items-center gap-1.5 px-3 py-2.5 text-xs border-b-2 transition-colors cursor-pointer ${
                  activeSubTab === 'overlap'
                    ? 'border-brand text-brand font-semibold'
                    : 'border-transparent text-ink-secondary hover:text-ink font-medium'
                }`}
              >
                <Sparkles className="w-3.5 h-3.5" />
                <span>最终结果 · 窗口二 ∪ 三并集</span>
                <span className="font-mono tabular-nums text-[11px] px-1.5 py-0.2 rounded bg-subtle text-ink-secondary">
                  {overlapRows.length}
                </span>
                {!isStatic && overlapRefreshIntervalSec > 0 && (
                  <span className="font-mono text-[10px] px-1.5 py-0.2 rounded-full bg-brand/10 text-brand">
                    {activeSubTab === 'overlap' ? `自动 ${overlapRefreshIntervalSec}s` : '已暂停'}
                  </span>
                )}
              </button>

              <button
                type="button"
                role="tab"
                aria-selected={activeSubTab === 'wednesday'}
                onClick={() => handleSelectSubTab('wednesday')}
                className={`shrink-0 inline-flex items-center gap-1.5 px-3 py-2.5 text-xs border-b-2 transition-colors cursor-pointer ${
                  activeSubTab === 'wednesday'
                    ? 'border-brand text-brand font-semibold'
                    : 'border-transparent text-ink-secondary hover:text-ink font-medium'
                }`}
              >
                <TrendingUp className="w-3.5 h-3.5" />
                <span>窗口三 · 周三放量池</span>
                <span className="font-mono tabular-nums text-[11px] px-1.5 py-0.2 rounded bg-subtle text-ink-secondary">
                  {wednesdayRows.length}
                </span>
                {!isStatic && wedRefreshIntervalSec > 0 && (
                  <span className="font-mono text-[10px] px-1.5 py-0.2 rounded-full bg-brand/10 text-brand">
                    {activeSubTab === 'wednesday' ? `自动 ${wedRefreshIntervalSec}s` : '已暂停'}
                  </span>
                )}
              </button>

              <button
                type="button"
                role="tab"
                aria-selected={activeSubTab === 'tuesday'}
                onClick={() => handleSelectSubTab('tuesday')}
                className={`shrink-0 inline-flex items-center gap-1.5 px-3 py-2.5 text-xs border-b-2 transition-colors cursor-pointer ${
                  activeSubTab === 'tuesday'
                    ? 'border-brand text-brand font-semibold'
                    : 'border-transparent text-ink-secondary hover:text-ink font-medium'
                }`}
              >
                <Flame className="w-3.5 h-3.5" />
                <span>窗口二 · 周二放量池</span>
                <span className="font-mono tabular-nums text-[11px] px-1.5 py-0.2 rounded bg-subtle text-ink-secondary">
                  {tuesdayRows.length}
                </span>
                {!isStatic && tueRefreshIntervalSec > 0 && (
                  <span className="font-mono text-[10px] px-1.5 py-0.2 rounded-full bg-brand/10 text-brand">
                    {activeSubTab === 'tuesday' ? `自动 ${tueRefreshIntervalSec}s` : '已暂停'}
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
                <span>窗口一 · 周一候选池</span>
                <span className="font-mono tabular-nums text-[11px] px-1.5 py-0.2 rounded bg-subtle text-ink-secondary">
                  {candidateRows.length > 0
                    ? candidateRows.length
                    : (stats.monday_pool_count ?? 0)}
                </span>
              </button>
            </div>

            {/* Final Union Pool: Window 2 ∪ Window 3 */}
            <div className={activeSubTab === 'overlap' ? '' : 'hidden'} aria-hidden={activeSubTab !== 'overlap'}>
              <PoolWindowSection
                isActive={isActive && activeSubTab === 'overlap'}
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
                liveQuotes={overlapLiveQuotes}
                marketState={marketState}
                liveLoading={overlapLiveLoading}
                liveError={overlapLiveError}
                liveSource={overlapLiveSource}
                liveUpdatedAt={overlapLiveUpdatedAt}
                liveRefreshIntervalSec={overlapRefreshIntervalSec}
                liveRefreshSelectAriaLabel="最终并集实时行情自动刷新间隔"
                onRefreshLiveQuotes={() => void handleRefreshOverlapLiveQuotes()}
                onLiveRefreshIntervalChange={setOverlapRefreshIntervalSec}
                headerExtra={refreshToolbar}
                onBatchAddToTheme={onAddStocksToTheme}
                onOpenKline={onOpenKline}
              />
            </div>

            {/* Window 3: Wednesday Live (wed_amount > tue_amount) */}
            <div className={activeSubTab === 'wednesday' ? '' : 'hidden'} aria-hidden={activeSubTab !== 'wednesday'}>
              <PoolWindowSection
                isActive={isActive && activeSubTab === 'wednesday'}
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
                liveQuotes={wedLiveQuotes}
                marketState={marketState}
                liveLoading={wedLiveLoading}
                liveError={wedLiveError}
                liveSource={wedLiveSource}
                liveUpdatedAt={wedLiveUpdatedAt}
                liveRefreshIntervalSec={wedRefreshIntervalSec}
                liveRefreshSelectAriaLabel="窗口三实时行情自动刷新间隔"
                onRefreshLiveQuotes={() => void handleRefreshWedLiveQuotes()}
                onLiveRefreshIntervalChange={setWedRefreshIntervalSec}
                headerExtra={!window3Frozen ? refreshToolbar : undefined}
                onBatchAddToTheme={onAddStocksToTheme}
                onOpenKline={onOpenKline}
              />
            </div>

            {/* Window 2: Tuesday Live / Frozen (tue_amount > mon_amount) */}
            <div className={activeSubTab === 'tuesday' ? '' : 'hidden'} aria-hidden={activeSubTab !== 'tuesday'}>
              <PoolWindowSection
                isActive={isActive && activeSubTab === 'tuesday'}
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
                liveQuotes={tueLiveQuotes}
                marketState={marketState}
                liveLoading={tueLiveLoading}
                liveError={tueLiveError}
                liveSource={tueLiveSource}
                liveUpdatedAt={tueLiveUpdatedAt}
                liveRefreshIntervalSec={tueRefreshIntervalSec}
                liveRefreshSelectAriaLabel="窗口二实时行情自动刷新间隔"
                onRefreshLiveQuotes={() => void handleRefreshTueLiveQuotes()}
                onLiveRefreshIntervalChange={setTueRefreshIntervalSec}
                headerExtra={!window2Frozen ? refreshToolbar : undefined}
                onBatchAddToTheme={onAddStocksToTheme}
                onOpenKline={onOpenKline}
              />
            </div>

            {/* Window 1: Frozen Monday Candidate Pool */}
            <div className={activeSubTab === 'candidate' ? '' : 'hidden'} aria-hidden={activeSubTab !== 'candidate'}>
              <MondayCandidatePoolSection
                isActive={isActive && activeSubTab === 'candidate'}
                mode="wednesday"
                runId={detail.id}
                rows={candidateRows}
                colorScheme={colorScheme}
                isStatic={isStatic}
                emptyText="该历史记录为旧版全量归档，未单独保存窗口一候选池快照"
                exportUrl={(format) => api.getWednesdayExportUrl(detail.id, 'candidate', format)}
                exportFilename={(format) =>
                  `wednesday_candidate_${detail.week_monday}.${format === 'csv' ? 'csv' : 'txt'}`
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
