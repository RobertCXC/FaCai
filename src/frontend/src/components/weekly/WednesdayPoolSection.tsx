import React, { useCallback, useMemo } from 'react';
import { api } from '../../api/client';
import type { ColorScheme } from '../../types/common';
import type { StockRow } from '../../types/screener';
import type {
  WednesdayMarketState,
  WednesdayStockRow,
} from '../../types/weeklyWindow';
import { formatAmountYuan } from '../../utils/format';
import type { LiveQuote } from '../../utils/liveQuotes';
import {
  WeeklyPoolTableSection,
  type WeeklyPoolColumn,
} from './WeeklyPoolTableSection';
import {
  compareLiveQuoteField,
  compareNullableNumber,
  compareWeeklyTaxonomy,
  createWeeklyIdentityColumns,
  createWeeklyLiveColumns,
  createWeeklyMcapColumn,
  matchesWeeklySearch,
  toFiniteLiveQuote,
  type WeeklyLiveValues,
} from './weeklyColumns';

export type WednesdayPoolSortKey =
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

export function resolveWednesdayLiveQuote(
  row: WednesdayStockRow,
  liveQuote: LiveQuote | undefined,
  marketState: WednesdayMarketState | null,
  poolType: 'overlap' | 'tuesday' | 'wednesday',
): WeeklyLiveValues {
  const finite = toFiniteLiveQuote(liveQuote);
  if (finite) {
    return finite;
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

export interface WednesdayPoolSectionProps {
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
  defaultSortKey: WednesdayPoolSortKey;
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

export const WednesdayPoolSection: React.FC<WednesdayPoolSectionProps> = ({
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

  const resolveLive = useCallback(
    (row: WednesdayStockRow) =>
      resolveWednesdayLiveQuote(row, liveQuotes[row.code], marketState, poolType),
    [liveQuotes, marketState, poolType],
  );

  const sortComparator = useCallback(
    (
      a: WednesdayStockRow,
      b: WednesdayStockRow,
      sortKey: WednesdayPoolSortKey,
      sortAsc: boolean,
    ) => {
      if (sortKey === 'taxonomy') {
        return compareWeeklyTaxonomy(
          a,
          b,
          sortAsc,
          (x, y) =>
            (y.wed_vs_mon_ratio ?? y.tue_vs_mon_ratio ?? 0) -
            (x.wed_vs_mon_ratio ?? x.tue_vs_mon_ratio ?? 0),
        );
      }
      if (
        sortKey === 'live_price' ||
        sortKey === 'live_change_pct' ||
        sortKey === 'live_amount'
      ) {
        return compareLiveQuoteField(a, b, sortKey, sortAsc, resolveLive);
      }
      const getVal = (r: WednesdayStockRow): number | null => {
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
      return compareNullableNumber(getVal(a), getVal(b), sortAsc);
    },
    [resolveLive],
  );

  const columns = useMemo<
    WeeklyPoolColumn<WednesdayStockRow, WednesdayPoolSortKey>[]
  >(() => {
    const baseCols: WeeklyPoolColumn<WednesdayStockRow, WednesdayPoolSortKey>[] = [
      ...createWeeklyIdentityColumns<WednesdayStockRow, WednesdayPoolSortKey>({
        taxonomySortKey: 'taxonomy',
        taxonomyThClassName: 'py-2 px-2.5 font-medium',
      }),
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
      ...createWeeklyLiveColumns<WednesdayStockRow, WednesdayPoolSortKey>({
        priceKey: 'live_price',
        changePctKey: 'live_change_pct',
        amountKey: 'live_amount',
        colorScheme,
        resolveLive,
      }),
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

    baseCols.push(
      createWeeklyMcapColumn<WednesdayStockRow, WednesdayPoolSortKey>({
        sortKey: 'mcap_yi',
        label: '市值(亿)',
      }),
    );

    return baseCols;
  }, [colorScheme, poolType, resolveLive, showWednesdayCols]);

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
      matchesSearch={matchesWeeklySearch}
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
      liveRefreshSelectAriaLabel={
        liveRefreshSelectAriaLabel ?? `${title}实时行情自动刷新间隔`
      }
      onRefreshLiveQuotes={onRefreshLiveQuotes}
      onLiveRefreshIntervalChange={onLiveRefreshIntervalChange}
      onAddStocksToTheme={onBatchAddToTheme}
      actionHeaderLabel="K 线"
      onRowClick={(_, list, idx) => {
        const stockList = list.map((x) =>
          toStockRowFromWed(x, tagLabel, liveQuotes[x.code]),
        );
        onOpenKline(stockList[idx], stockList, idx);
      }}
    />
  );
};
