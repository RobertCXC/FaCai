import React, { useCallback, useMemo } from 'react';
import { ArrowRightLeft, Lock, RefreshCw } from 'lucide-react';
import { api } from '../../api/client';
import type { ColorScheme } from '../../types/common';
import type { StockRow } from '../../types/screener';
import type {
  TuesdayMarketState,
  TuesdayMatchedRow,
  TuesdayRunDetail,
  TuesdayWindow3Row,
} from '../../types/weeklyWindow';
import { getPriceChangeTextClass } from '../../utils/colorScheme';
import { formatAmountYuan, formatPct, formatSignedAmountYuan } from '../../utils/format';
import type { LiveQuote } from '../../utils/liveQuotes';
import {
  StockThemeCell,
  compareStockTaxonomy,
  matchesStockTaxonomy,
} from '../StockThemeCell';
import {
  WeeklyPoolTableSection,
  type WeeklyPoolColumn,
} from './WeeklyPoolTableSection';

export function resolveWindow2LiveQuote(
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

export function resolveWindow3LiveQuote(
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

function matchesTuesdaySearch(
  r: { code: string; name: string; board: string; industry?: string | null; core_themes?: string[] | null; user_themes?: string[] | null },
  q: string,
): boolean {
  return (
    r.code.toLowerCase().includes(q) ||
    r.name.toLowerCase().includes(q) ||
    r.board.toLowerCase().includes(q) ||
    matchesStockTaxonomy(r, q)
  );
}

interface TuesdayWindow3SectionProps {
  isActive?: boolean;
  detail: TuesdayRunDetail;
  rows: TuesdayWindow3Row[];
  window3Frozen: boolean;
  marketState: TuesdayMarketState | null;
  stateBadge: { label: string; cls: string } | null;
  quoteSource: string;
  refreshedAt: string;
  wedRefreshedAt: string;
  refreshLoading: boolean;
  refreshIntervalSec: 0 | 10 | 30 | 60;
  onRefreshTuesday: () => void;
  onRefreshIntervalChange: (sec: 0 | 10 | 30 | 60) => void;
  liveQuotes: Record<string, LiveQuote>;
  liveLoading: boolean;
  liveError: string | null;
  liveSource: string;
  liveUpdatedAt: string;
  liveRefreshIntervalSec: 0 | 10 | 30 | 60;
  onRefreshLiveQuotes: () => void;
  onLiveRefreshIntervalChange: (sec: 0 | 10 | 30 | 60) => void;
  colorScheme: ColorScheme;
  onAddStocksToTheme?: (stocks: { symbol: string; name: string }[]) => void;
  onOpenKline: (stock: StockRow, list?: StockRow[], index?: number) => void;
}

export const TuesdayWindow3Section: React.FC<TuesdayWindow3SectionProps> = ({
  isActive = true,
  detail,
  rows,
  window3Frozen,
  marketState,
  stateBadge,
  quoteSource,
  refreshedAt,
  wedRefreshedAt,
  refreshLoading,
  refreshIntervalSec,
  onRefreshTuesday,
  onRefreshIntervalChange,
  liveQuotes,
  liveLoading,
  liveError,
  liveSource,
  liveUpdatedAt,
  liveRefreshIntervalSec,
  onRefreshLiveQuotes,
  onLiveRefreshIntervalChange,
  colorScheme,
  onAddStocksToTheme,
  onOpenKline,
}) => {
  const sortComparator = useCallback(
    (a: TuesdayWindow3Row, b: TuesdayWindow3Row, sortKey: Window3SortKey, sortAsc: boolean) => {
      if (sortKey === 'taxonomy') {
        const cmp = compareStockTaxonomy(a, b, sortAsc);
        if (cmp !== 0) return cmp;
        return (b.high_breakout_pct ?? 0) - (a.high_breakout_pct ?? 0);
      }
      if (sortKey === 'trigger_time') {
        const ta = a.trigger_time || '';
        const tb = b.trigger_time || '';
        if (!ta && !tb) return 0;
        if (!ta) return 1;
        if (!tb) return -1;
        const cmp = ta.localeCompare(tb);
        if (cmp !== 0) return sortAsc ? cmp : -cmp;
        return (b.high_breakout_pct ?? 0) - (a.high_breakout_pct ?? 0);
      }
      if (
        sortKey === 'live_price' ||
        sortKey === 'live_change_pct' ||
        sortKey === 'live_amount'
      ) {
        const la = resolveWindow3LiveQuote(a, liveQuotes[a.code], marketState);
        const lb = resolveWindow3LiveQuote(b, liveQuotes[b.code], marketState);
        const va =
          sortKey === 'live_price'
            ? la.price
            : sortKey === 'live_change_pct'
              ? la.changePct
              : la.amountYuan;
        const vb =
          sortKey === 'live_price'
            ? lb.price
            : sortKey === 'live_change_pct'
              ? lb.changePct
              : lb.amountYuan;
        if (va == null && vb == null) return 0;
        if (va == null) return 1;
        if (vb == null) return -1;
        const diff = va - vb;
        return sortAsc ? diff : -diff;
      }
      const va = a[sortKey];
      const vb = b[sortKey];
      if (va == null && vb == null) return 0;
      if (va == null) return 1;
      if (vb == null) return -1;
      const diff = Number(va) - Number(vb);
      return sortAsc ? diff : -diff;
    },
    [liveQuotes, marketState],
  );

  const columns = useMemo<WeeklyPoolColumn<TuesdayWindow3Row, Window3SortKey>[]>(
    () => [
      {
        id: 'name',
        label: '代码 / 名称',
        thClassName: 'py-2 px-3 font-medium',
        renderCell: (row) => (
          <td className="py-2 px-3">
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
        title: '按行业与主题中文拼音排序',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5">
            <StockThemeCell row={row} />
          </td>
        ),
      },
      {
        id: 'live_price',
        label: '实时价',
        sortKey: 'live_price',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium text-brand whitespace-nowrap',
        renderCell: (row) => {
          const live = resolveWindow3LiveQuote(row, liveQuotes[row.code], marketState);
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
        thClassName: 'py-2 px-2.5 font-medium text-brand whitespace-nowrap',
        renderCell: (row) => {
          const live = resolveWindow3LiveQuote(row, liveQuotes[row.code], marketState);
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
        thClassName: 'py-2 px-2.5 font-medium text-brand whitespace-nowrap',
        renderCell: (row) => {
          const live = resolveWindow3LiveQuote(row, liveQuotes[row.code], marketState);
          return (
            <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-ink bg-brand/5">
              {formatAmountYuan(live.amountYuan)}
            </td>
          );
        },
      },
      {
        id: 'wed_price',
        label: '周三现价',
        sortKey: 'wed_price',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums font-medium text-ink">
            {row.wed_price != null ? row.wed_price.toFixed(2) : '-'}
          </td>
        ),
      },
      {
        id: 'wed_change_pct',
        label: '周三涨跌',
        sortKey: 'wed_change_pct',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td
            className={`py-2 px-2.5 text-right tabular-nums font-medium ${getPriceChangeTextClass(
              row.wed_change_pct,
              colorScheme,
            )}`}
          >
            {formatPct(row.wed_change_pct)}
          </td>
        ),
      },
      {
        id: 'wed_high',
        label: '周三最高',
        sortKey: 'wed_high',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium text-brand whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums font-bold text-brand bg-brand/5">
            {row.wed_high != null ? row.wed_high.toFixed(2) : '-'}
          </td>
        ),
      },
      {
        id: 'tue_high',
        label: '周二最高',
        sortKey: 'tue_high',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
            {row.tue_high != null ? row.tue_high.toFixed(2) : '-'}
          </td>
        ),
      },
      {
        id: 'high_breakout_pct',
        label: '突破幅度',
        sortKey: 'high_breakout_pct',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium text-brand whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums font-bold text-brand bg-brand/5">
            {formatPct(row.high_breakout_pct)}
          </td>
        ),
      },
      {
        id: 'wed_amount',
        label: '周三成交额',
        sortKey: 'wed_amount',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
            {formatAmountYuan(row.wed_amount)}
          </td>
        ),
      },
      {
        id: 'trigger_time',
        label: '触发时刻',
        sortKey: 'trigger_time',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right font-mono tabular-nums text-ink-secondary">
            {row.trigger_time || row.as_of_time || '-'}
          </td>
        ),
      },
      {
        id: 'mon_amount_rank',
        label: '周一额排',
        sortKey: 'mon_amount_rank',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
            #{row.mon_amount_rank}
          </td>
        ),
      },
      {
        id: 'mcap_yi',
        label: '总市值(亿)',
        sortKey: 'mcap_yi',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
            {row.mcap_yi != null ? row.mcap_yi.toFixed(1) : '-'}
          </td>
        ),
      },
    ],
    [liveQuotes, marketState, colorScheme],
  );

  const badge = window3Frozen ? (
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
  ) : undefined;

  const emptyText = !detail.wed_date
    ? '对应周三休市，无周三突破转移窗口'
    : marketState === 'wed_trading'
      ? '当前尚未发现「周三日内最高价 > 周二全天最高价」的窗口二标的'
      : marketState === 'wed_pre_market' || marketState === 'trading' || marketState === 'pre_market'
        ? `待周三（${detail.wed_date}）09:25 开盘后自动监测窗口二突破周二高点并原子移入`
        : '本周三未出现突破周二全天最高价的标的';

  const subtitle =
    '数据源自周二收盘冻结的窗口二：周三盘中满足「周三截至当前日内最高价 ＞ 周二全天最高价」（严格大于、前复权、不看成交额）即原子移入本窗口并从窗口二移出，按股票代码去重且永不回写窗口二' +
    (wedRefreshedAt
      ? ` · ${quoteSource || '实时'}更新于 ${wedRefreshedAt}`
      : refreshedAt
        ? ` · 最近刷新 ${refreshedAt}`
        : '');

  return (
    <WeeklyPoolTableSection
      isActive={isActive}
      title="窗口三 · 周三突破周二最高价独立窗口"
      icon={
        <span className="inline-flex items-center justify-center w-5 h-5 rounded-md bg-brand/10 text-brand">
          <ArrowRightLeft className="w-3.5 h-3.5" />
        </span>
      }
      subtitle={subtitle}
      badge={badge}
      accent
      rows={rows}
      getCode={(r) => r.code}
      getName={(r) => r.name}
      matchesSearch={matchesTuesdaySearch}
      columns={columns}
      defaultSortKey="high_breakout_pct"
      sortComparator={sortComparator}
      getInitialSortAsc={(key) =>
        key === 'mon_amount_rank' || key === 'taxonomy' || key === 'trigger_time'
      }
      getSortStatusText={(key, asc, count) =>
        `已按${W3_SORT_LABELS[key]}${asc ? '升序' : '降序'}排列，共 ${count} 条`
      }
      tableCaption="周三突破周二全天最高价独立窗口标的列表（支持点击表头按指标排序）"
      regionAriaLabel="周三突破周二最高价窗口"
      resetKey={detail.id}
      emptyText={emptyText}
      exportUrl={(format) => api.getTuesdayExportUrl(detail.id, 'window3', format)}
      exportFilename={(format) =>
        `tuesday_window3_${detail.week_monday}.${format === 'csv' ? 'csv' : 'txt'}`
      }
      headerExtra={
        <>
          <button
            type="button"
            disabled={refreshLoading}
            onClick={onRefreshTuesday}
            className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand/10 hover:bg-brand/20 border border-brand/30 text-xs font-medium text-brand disabled:opacity-50 transition-colors cursor-pointer"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${refreshLoading ? 'animate-spin' : ''}`} />
            {refreshLoading ? '刷新中...' : '刷新实时筛选'}
          </button>
          <select
            value={refreshIntervalSec}
            onChange={(e) =>
              onRefreshIntervalChange(Number(e.target.value) as 0 | 10 | 30 | 60)
            }
            aria-label="周二见自动刷新间隔"
            title="自动刷新间隔"
            className="h-8 px-2 rounded-lg border border-control bg-canvas text-xs text-ink focus:outline-none focus:border-brand cursor-pointer"
          >
            <option value={0}>手动筛选</option>
            <option value={10}>每 10 秒</option>
            <option value={30}>每 30 秒</option>
            <option value={60}>每 60 秒</option>
          </select>
        </>
      }
      liveLoading={liveLoading}
      liveError={liveError}
      liveSource={liveSource}
      liveUpdatedAt={liveUpdatedAt}
      liveRefreshIntervalSec={liveRefreshIntervalSec}
      liveRefreshSelectAriaLabel="窗口三实时行情自动刷新间隔"
      onRefreshLiveQuotes={onRefreshLiveQuotes}
      onLiveRefreshIntervalChange={onLiveRefreshIntervalChange}
      onAddStocksToTheme={onAddStocksToTheme}
      showRowAddToTheme
      onRowClick={(_, list, idx) => {
        const stockList = list.map((item) =>
          toStockRowFromWindow3(item, liveQuotes[item.code]),
        );
        onOpenKline(stockList[idx], stockList, idx);
      }}
    />
  );
};

interface TuesdayWindow2SectionProps {
  isActive?: boolean;
  detail: TuesdayRunDetail;
  rows: TuesdayMatchedRow[];
  window3Count: number;
  window2Frozen: boolean;
  marketState: TuesdayMarketState | null;
  stateBadge: { label: string; cls: string } | null;
  refreshedAt: string;
  refreshLoading: boolean;
  refreshIntervalSec: 0 | 10 | 30 | 60;
  onRefreshTuesday: () => void;
  onRefreshIntervalChange: (sec: 0 | 10 | 30 | 60) => void;
  liveQuotes: Record<string, LiveQuote>;
  liveLoading: boolean;
  liveError: string | null;
  liveSource: string;
  liveUpdatedAt: string;
  liveRefreshIntervalSec: 0 | 10 | 30 | 60;
  onRefreshLiveQuotes: () => void;
  onLiveRefreshIntervalChange: (sec: 0 | 10 | 30 | 60) => void;
  colorScheme: ColorScheme;
  onAddStocksToTheme?: (stocks: { symbol: string; name: string }[]) => void;
  onOpenKline: (stock: StockRow, list?: StockRow[], index?: number) => void;
}

export const TuesdayWindow2Section: React.FC<TuesdayWindow2SectionProps> = ({
  isActive = true,
  detail,
  rows,
  window3Count,
  window2Frozen,
  marketState,
  stateBadge,
  refreshedAt,
  refreshLoading,
  refreshIntervalSec,
  onRefreshTuesday,
  onRefreshIntervalChange,
  liveQuotes,
  liveLoading,
  liveError,
  liveSource,
  liveUpdatedAt,
  liveRefreshIntervalSec,
  onRefreshLiveQuotes,
  onLiveRefreshIntervalChange,
  colorScheme,
  onAddStocksToTheme,
  onOpenKline,
}) => {
  const showWedPreviewOnW2 = useMemo(
    () => rows.some((r) => typeof r.wed_high === 'number' && r.wed_high > 0),
    [rows],
  );

  const sortComparator = useCallback(
    (a: TuesdayMatchedRow, b: TuesdayMatchedRow, sortKey: MatchedSortKey, sortAsc: boolean) => {
      if (sortKey === 'taxonomy') {
        const cmp = compareStockTaxonomy(a, b, sortAsc);
        if (cmp !== 0) return cmp;
        return (b.tue_vs_mon_full_ratio ?? 0) - (a.tue_vs_mon_full_ratio ?? 0);
      }
      if (
        sortKey === 'live_price' ||
        sortKey === 'live_change_pct' ||
        sortKey === 'live_amount'
      ) {
        const la = resolveWindow2LiveQuote(a, liveQuotes[a.code], marketState);
        const lb = resolveWindow2LiveQuote(b, liveQuotes[b.code], marketState);
        const va =
          sortKey === 'live_price'
            ? la.price
            : sortKey === 'live_change_pct'
              ? la.changePct
              : la.amountYuan;
        const vb =
          sortKey === 'live_price'
            ? lb.price
            : sortKey === 'live_change_pct'
              ? lb.changePct
              : lb.amountYuan;
        if (va == null && vb == null) return 0;
        if (va == null) return 1;
        if (vb == null) return -1;
        const diff = va - vb;
        return sortAsc ? diff : -diff;
      }
      const va = a[sortKey];
      const vb = b[sortKey];
      if (va == null && vb == null) return 0;
      if (va == null) return 1;
      if (vb == null) return -1;
      const diff = Number(va) - Number(vb);
      return sortAsc ? diff : -diff;
    },
    [liveQuotes, marketState],
  );

  const columns = useMemo<WeeklyPoolColumn<TuesdayMatchedRow, MatchedSortKey>[]>(() => {
    const baseCols: WeeklyPoolColumn<TuesdayMatchedRow, MatchedSortKey>[] = [
      {
        id: 'name',
        label: '代码 / 名称',
        thClassName: 'py-2 px-3 font-medium',
        renderCell: (row) => (
          <td className="py-2 px-3">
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
        title: '按行业与主题中文拼音排序（无行业/主题排在最后）',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5">
            <StockThemeCell row={row} />
          </td>
        ),
      },
      {
        id: 'live_price',
        label: '实时价',
        sortKey: 'live_price',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium text-brand whitespace-nowrap',
        renderCell: (row) => {
          const live = resolveWindow2LiveQuote(row, liveQuotes[row.code], marketState);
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
        thClassName: 'py-2 px-2.5 font-medium text-brand whitespace-nowrap',
        renderCell: (row) => {
          const live = resolveWindow2LiveQuote(row, liveQuotes[row.code], marketState);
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
        thClassName: 'py-2 px-2.5 font-medium text-brand whitespace-nowrap',
        renderCell: (row) => {
          const live = resolveWindow2LiveQuote(row, liveQuotes[row.code], marketState);
          return (
            <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-ink bg-brand/5">
              {formatAmountYuan(live.amountYuan)}
            </td>
          );
        },
      },
      {
        id: 'tue_price',
        label: '周二价格',
        sortKey: 'tue_price',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums font-medium text-ink">
            {row.tue_price.toFixed(2)}
          </td>
        ),
      },
      {
        id: 'tue_change_pct',
        label: '周二涨跌',
        sortKey: 'tue_change_pct',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td
            className={`py-2 px-2.5 text-right tabular-nums font-medium ${getPriceChangeTextClass(
              row.tue_change_pct,
              colorScheme,
            )}`}
          >
            {formatPct(row.tue_change_pct)}
          </td>
        ),
      },
      {
        id: 'tue_high',
        label: '周二最高',
        sortKey: 'tue_high',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums font-medium text-ink">
            {row.tue_high != null ? row.tue_high.toFixed(2) : '-'}
          </td>
        ),
      },
    ];

    if (showWedPreviewOnW2) {
      baseCols.push({
        id: 'wed_high',
        label: '周三最高',
        sortKey: 'wed_high',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
            {row.wed_high != null ? row.wed_high.toFixed(2) : '-'}
          </td>
        ),
      });
    }

    baseCols.push(
      {
        id: 'tue_cum_amount',
        label: '周二当日额',
        sortKey: 'tue_cum_amount',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium text-brand whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums font-medium text-ink bg-brand/5">
            {formatAmountYuan(row.tue_cum_amount)}
          </td>
        ),
      },
      {
        id: 'mon_amount',
        label: '周一总成交额',
        sortKey: 'mon_amount',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
            {formatAmountYuan(row.mon_amount)}
          </td>
        ),
      },
      {
        id: 'tue_vs_mon_full_ratio',
        label: '超周一量比',
        sortKey: 'tue_vs_mon_full_ratio',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium text-brand whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums font-bold text-brand bg-brand/5">
            {row.tue_vs_mon_full_ratio != null
              ? `${row.tue_vs_mon_full_ratio.toFixed(2)}x`
              : '-'}
          </td>
        ),
      },
      {
        id: 'diff_amount',
        label: '超额增量',
        sortKey: 'diff_amount',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
            {formatSignedAmountYuan(row.diff_amount)}
          </td>
        ),
      },
      {
        id: 'mon_amount_rank',
        label: '周一额排',
        sortKey: 'mon_amount_rank',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
            #{row.mon_amount_rank}
          </td>
        ),
      },
      {
        id: 'mcap_yi',
        label: '总市值(亿)',
        sortKey: 'mcap_yi',
        align: 'right',
        thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
        renderCell: (row) => (
          <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
            {row.mcap_yi != null ? row.mcap_yi.toFixed(1) : '-'}
          </td>
        ),
      },
    );

    return baseCols;
  }, [liveQuotes, marketState, colorScheme, showWedPreviewOnW2]);

  const badge = window2Frozen ? (
    <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-medium bg-canvas border border-hairline text-ink-secondary">
      周二收盘已冻结 · 已向窗口三移出 {window3Count} 只
    </span>
  ) : stateBadge ? (
    <span
      className={`inline-flex items-center px-2 py-0.5 rounded-full text-[11px] font-medium border ${stateBadge.cls}`}
    >
      {stateBadge.label}
    </span>
  ) : undefined;

  const emptyText =
    marketState === 'pre_market'
      ? `周二（${detail.tue_date}）尚未进入交易时段，09:25 集合竞价后可点击「刷新实时筛选」动态筛选。`
      : window3Count > 0
        ? `窗口二全部 ${window3Count} 只标的均已在周三突破周二最高价并移入窗口三`
        : '当前暂无满足条件的窗口二剩余标的';

  const subtitle =
    (window2Frozen
      ? `周二（${detail.tue_date}）收盘后名单已锁定，周三不再重算成交额；触发突破周二最高价的标的自动移入窗口三，未触发标的保留在此供复盘对比`
      : `仅在冻结候选池（${detail.candidate_pool.length} 只）中动态筛选：周二当日成交金额 ＞ 该股周一总成交金额`) +
    (refreshedAt ? ` · 周二更新于 ${refreshedAt}` : '');

  return (
    <WeeklyPoolTableSection
      isActive={isActive}
      title="窗口二 · 周二超周一总成交额池"
      countLabel={`当前剩余 ${rows.length} 只`}
      icon={window2Frozen ? <Lock className="w-3.5 h-3.5 text-brand" /> : undefined}
      subtitle={subtitle}
      badge={badge}
      rows={rows}
      getCode={(r) => r.code}
      getName={(r) => r.name}
      matchesSearch={matchesTuesdaySearch}
      columns={columns}
      defaultSortKey="tue_vs_mon_full_ratio"
      sortComparator={sortComparator}
      getInitialSortAsc={(key) => key === 'mon_amount_rank' || key === 'taxonomy'}
      regionAriaLabel="周二见窗口二列表"
      resetKey={detail.id}
      emptyText={emptyText}
      exportUrl={(format) => api.getTuesdayExportUrl(detail.id, 'matched', format)}
      exportFilename={(format) =>
        `tuesday_matched_${detail.week_monday}.${format === 'csv' ? 'csv' : 'txt'}`
      }
      headerExtra={
        !window2Frozen ? (
          <>
            <button
              type="button"
              disabled={refreshLoading}
              onClick={onRefreshTuesday}
              className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand/10 hover:bg-brand/20 border border-brand/30 text-xs font-medium text-brand disabled:opacity-50 transition-colors cursor-pointer"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${refreshLoading ? 'animate-spin' : ''}`} />
              {refreshLoading ? '刷新中...' : '刷新周二对比'}
            </button>
            <select
              value={refreshIntervalSec}
              onChange={(e) =>
                onRefreshIntervalChange(Number(e.target.value) as 0 | 10 | 30 | 60)
              }
              aria-label="周二见自动刷新间隔"
              title="自动刷新间隔"
              className="h-8 px-2 rounded-lg border border-control bg-canvas text-xs text-ink focus:outline-none focus:border-brand cursor-pointer"
            >
              <option value={0}>手动筛选</option>
              <option value={10}>每 10 秒</option>
              <option value={30}>每 30 秒</option>
              <option value={60}>每 60 秒</option>
            </select>
          </>
        ) : undefined
      }
      liveLoading={liveLoading}
      liveError={liveError}
      liveSource={liveSource}
      liveUpdatedAt={liveUpdatedAt}
      liveRefreshIntervalSec={liveRefreshIntervalSec}
      liveRefreshSelectAriaLabel="窗口二实时行情自动刷新间隔"
      onRefreshLiveQuotes={onRefreshLiveQuotes}
      onLiveRefreshIntervalChange={onLiveRefreshIntervalChange}
      onAddStocksToTheme={onAddStocksToTheme}
      showRowAddToTheme
      onRowClick={(_, list, idx) => {
        const stockList = list.map((item) =>
          toStockRowFromMatched(item, liveQuotes[item.code]),
        );
        onOpenKline(stockList[idx], stockList, idx);
      }}
    />
  );
};
