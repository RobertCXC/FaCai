import { getPriceChangeTextClass } from '../../utils/colorScheme';
import { formatAmountYuan, formatPct } from '../../utils/format';
import type { ColorScheme } from '../../types/common';
import type { LiveQuote } from '../../utils/liveQuotes';
import {
  StockThemeCell,
  compareStockTaxonomy,
  matchesStockTaxonomy,
} from '../StockThemeCell';
import type { WeeklyPoolColumn } from './WeeklyPoolTableSection';

export interface WeeklyLiveValues {
  price: number | null;
  changePct: number | null;
  amountYuan: number | null;
}

export interface WeeklyCommonRow {
  code: string;
  name: string;
  board: string;
  industry?: string | null;
  core_themes?: string[] | null;
  user_themes?: string[] | null;
  mcap_yi?: number | null;
}

export function matchesWeeklySearch(row: WeeklyCommonRow, queryLower: string): boolean {
  return (
    row.code.toLowerCase().includes(queryLower) ||
    row.name.toLowerCase().includes(queryLower) ||
    row.board.toLowerCase().includes(queryLower) ||
    matchesStockTaxonomy(row, queryLower)
  );
}

export function toFiniteLiveQuote(
  liveQuote: LiveQuote | undefined,
): WeeklyLiveValues | null {
  if (!liveQuote || !Number.isFinite(liveQuote.price) || liveQuote.price <= 0) {
    return null;
  }
  return {
    price: liveQuote.price,
    changePct: Number.isFinite(liveQuote.changePct) ? liveQuote.changePct : null,
    amountYuan:
      Number.isFinite(liveQuote.amountYuan) && liveQuote.amountYuan >= 0
        ? liveQuote.amountYuan
        : null,
  };
}

export function compareNullableNumber(
  va: number | null | undefined,
  vb: number | null | undefined,
  sortAsc: boolean,
): number {
  if (va == null && vb == null) return 0;
  if (va == null) return 1;
  if (vb == null) return -1;
  const diff = Number(va) - Number(vb);
  return sortAsc ? diff : -diff;
}

export function compareLiveQuoteField<TRow>(
  a: TRow,
  b: TRow,
  field: 'live_price' | 'live_change_pct' | 'live_amount',
  sortAsc: boolean,
  resolveLive: (row: TRow) => WeeklyLiveValues,
): number {
  const la = resolveLive(a);
  const lb = resolveLive(b);
  const pick = (v: WeeklyLiveValues) =>
    field === 'live_price'
      ? v.price
      : field === 'live_change_pct'
        ? v.changePct
        : v.amountYuan;
  return compareNullableNumber(pick(la), pick(lb), sortAsc);
}

export function compareWeeklyTaxonomy<TRow extends WeeklyCommonRow>(
  a: TRow,
  b: TRow,
  sortAsc: boolean,
  tieBreaker: (a: TRow, b: TRow) => number,
): number {
  const cmp = compareStockTaxonomy(a, b, sortAsc);
  if (cmp !== 0) return cmp;
  return tieBreaker(a, b);
}

export function createWeeklyIdentityColumns<
  TRow extends WeeklyCommonRow,
  TSortKey extends string,
>(opts: {
  taxonomySortKey: TSortKey;
  taxonomyTitle?: string;
  nameThClassName?: string;
  taxonomyThClassName?: string;
}): WeeklyPoolColumn<TRow, TSortKey>[] {
  return [
    {
      id: 'name',
      label: '代码 / 名称',
      thClassName: opts.nameThClassName ?? 'py-2 px-3 font-medium',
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
      sortKey: opts.taxonomySortKey,
      title: opts.taxonomyTitle ?? '按行业与主题中文拼音排序',
      thClassName: opts.taxonomyThClassName ?? 'py-2 px-2.5 font-medium whitespace-nowrap',
      renderCell: (row) => (
        <td className="py-2 px-2.5">
          <StockThemeCell row={row} />
        </td>
      ),
    },
  ];
}

export function createWeeklyLiveColumns<TRow, TSortKey extends string>(opts: {
  priceKey: TSortKey;
  changePctKey: TSortKey;
  amountKey: TSortKey;
  colorScheme: ColorScheme;
  resolveLive: (row: TRow) => WeeklyLiveValues;
}): WeeklyPoolColumn<TRow, TSortKey>[] {
  const { priceKey, changePctKey, amountKey, colorScheme, resolveLive } = opts;
  return [
    {
      id: 'live_price',
      label: '实时价',
      sortKey: priceKey,
      align: 'right',
      thClassName: 'py-2 px-2.5 font-medium text-brand whitespace-nowrap',
      renderCell: (row) => {
        const live = resolveLive(row);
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
      sortKey: changePctKey,
      align: 'right',
      thClassName: 'py-2 px-2.5 font-medium text-brand whitespace-nowrap',
      renderCell: (row) => {
        const live = resolveLive(row);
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
      sortKey: amountKey,
      align: 'right',
      thClassName: 'py-2 px-2.5 font-medium text-brand whitespace-nowrap',
      renderCell: (row) => {
        const live = resolveLive(row);
        return (
          <td className="py-2 px-2.5 text-right tabular-nums font-semibold text-ink bg-brand/5">
            {formatAmountYuan(live.amountYuan)}
          </td>
        );
      },
    },
  ];
}

export function createWeeklyMcapColumn<
  TRow extends WeeklyCommonRow,
  TSortKey extends string,
>(opts: {
  sortKey: TSortKey;
  label?: string;
}): WeeklyPoolColumn<TRow, TSortKey> {
  return {
    id: 'mcap_yi',
    label: opts.label ?? '总市值(亿)',
    sortKey: opts.sortKey,
    align: 'right',
    thClassName: 'py-2 px-2.5 font-medium whitespace-nowrap',
    renderCell: (row) => (
      <td className="py-2 px-2.5 text-right tabular-nums text-ink-secondary">
        {row.mcap_yi != null ? row.mcap_yi.toFixed(1) : '-'}
      </td>
    ),
  };
}
