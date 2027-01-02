import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { api, downloadExportFile } from '../api/client';
import { PATTERN_BADGE_CLASSES } from '../styles/tokens';
import { downloadRunCodes, downloadRunCsv } from '../utils/staticExport';
import {
  ScreenerStockTable,
  type ScreenerSortKey,
} from './screener/ScreenerStockTable';
import type { ColorScheme } from '../types/common';
import {
  FALLBACK_STRATEGIES,
  findStrategyInfo,
  type RunDetail,
  type StockRow,
  type StrategyInfo,
} from '../types/screener';

interface ResultsTableProps {
  run: RunDetail;
  strategies?: StrategyInfo[];
  colorScheme: ColorScheme;
  staticMode?: boolean;
  onSelectStock: (stock: StockRow, list?: StockRow[], index?: number) => void;
  onInspectAppearance?: (stock: StockRow) => void;
  onOpenLongbridgeSync?: () => void;
  onAddStocksToTheme?: (stocks: { symbol: string; name: string }[]) => void;
}

export const ResultsTable: React.FC<ResultsTableProps> = ({
  run,
  strategies = FALLBACK_STRATEGIES,
  colorScheme,
  staticMode = false,
  onSelectStock,
  onInspectAppearance,
  onOpenLongbridgeSync,
  onAddStocksToTheme,
}) => {
  const strategyInfo = findStrategyInfo(run.strategy, strategies);
  const hasSetupMetrics =
    strategyInfo?.default_sort_key === 'setup_score' ||
    run.results.some((r) => typeof r.setup_score === 'number');
  const hasQualityMetrics = run.results.some((r) => typeof r.chart_quality_score === 'number');
  const hasAlignedDays =
    run.strategy === 'stage2' || run.results.some((r) => typeof r.aligned_days === 'number');
  const hasRsMetrics =
    strategyInfo?.has_rs_metrics ??
    run.results.some((r) => typeof r.rs_score === 'number');

  const defaultSortKey: ScreenerSortKey = hasSetupMetrics
    ? 'setup_score'
    : strategyInfo?.default_sort_key === 'rs_score' || hasRsMetrics
      ? 'rs_score'
      : 'relative_volume_10d';

  const [selectedPattern, setSelectedPattern] = useState<string>('ALL');

  useEffect(() => {
    setSelectedPattern('ALL');
  }, [run.id]);

  const patterns = useMemo(
    () => run.pattern_counts.map((p) => p.tag),
    [run.pattern_counts],
  );

  const customFilter = useCallback(
    (row: StockRow) => selectedPattern === 'ALL' || row.pattern_tag === selectedPattern,
    [selectedPattern],
  );

  const tieBreaker = useCallback((a: StockRow, b: StockRow, sortKey: ScreenerSortKey) => {
    if (sortKey === 'taxonomy') {
      return (b.appearance_30d?.days_30d ?? 0) - (a.appearance_30d?.days_30d ?? 0);
    }
    if (sortKey === 'days_30d') {
      const streakDiff = (b.appearance_30d?.streak_days ?? 0) - (a.appearance_30d?.streak_days ?? 0);
      if (streakDiff !== 0) return streakDiff;
      return (
        (b.appearance_30d?.strategy_hits_30d ?? 0) -
        (a.appearance_30d?.strategy_hits_30d ?? 0)
      );
    }
    return 0;
  }, []);

  const handleExportDynamic = useCallback(
    async (format: 'csv' | 'codes') => {
      const ext = format === 'csv' ? 'csv' : 'txt';
      await downloadExportFile(
        api.getExportUrl(run.id, format),
        `${run.market}_${run.strategy}_run${run.id}.${ext}`,
        format === 'csv',
      );
    },
    [run.id, run.market, run.strategy],
  );

  return (
    <ScreenerStockTable
      resetKey={run.id}
      rows={run.results}
      market={run.market}
      colorScheme={colorScheme}
      strategies={strategies}
      staticMode={staticMode}
      defaultSortKey={defaultSortKey}
      showSetupScore={hasSetupMetrics}
      showChartQuality={hasQualityMetrics}
      showRsScore={hasRsMetrics}
      showAlignedDays={hasAlignedDays}
      showPctFrom52wHigh={hasRsMetrics}
      customFilter={customFilter}
      tieBreaker={tieBreaker}
      onExportDynamic={handleExportDynamic}
      onExportStaticCsv={() => downloadRunCsv(run)}
      onExportStaticCodes={() => downloadRunCodes(run)}
      onOpenLongbridgeSync={onOpenLongbridgeSync}
      onSelectStock={onSelectStock}
      onInspectAppearance={onInspectAppearance}
      onAddStocksToTheme={onAddStocksToTheme}
      filterPills={
        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onClick={() => setSelectedPattern('ALL')}
            className={`px-3 py-1 rounded-full text-[11px] font-medium transition-all cursor-pointer ${
              selectedPattern === 'ALL'
                ? 'bg-ink text-white font-semibold'
                : 'bg-subtle text-ink-secondary hover:text-ink'
            }`}
          >
            全部 <span className="font-mono tabular-nums">({run.results.length})</span>
          </button>
          {patterns.map((tag) => {
            const active = selectedPattern === tag;
            const badgeClass =
              PATTERN_BADGE_CLASSES[tag] || 'bg-subtle text-ink-secondary';
            return (
              <button
                key={tag}
                type="button"
                onClick={() => setSelectedPattern(active ? 'ALL' : tag)}
                className={`px-3 py-1 rounded-full text-[11px] font-medium transition-all cursor-pointer ${badgeClass} ${
                  active
                    ? 'ring-1 ring-current font-semibold'
                    : 'opacity-80 hover:opacity-100'
                }`}
              >
                {tag}
              </button>
            );
          })}
        </div>
      }
    />
  );
};
