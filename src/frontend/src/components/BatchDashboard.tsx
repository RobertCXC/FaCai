import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { BarChart3, Layers, Sparkles, Timer } from 'lucide-react';
import { api, downloadExportFile } from '../api/client';
import { downloadBatchCodes, downloadBatchCsv } from '../utils/staticExport';
import { OverviewCollapsible } from './common/OverviewCollapsible';
import { FunnelAndCharts } from './FunnelAndCharts';
import { ResultsTable } from './ResultsTable';
import {
  ScreenerStockTable,
  type ScreenerSortKey,
} from './screener/ScreenerStockTable';
import type { ColorScheme } from '../types/common';
import {
  FALLBACK_STRATEGIES,
  getStrategyName,
  getStrategyShortName,
  type BatchDetail,
  type ResonanceStockRow,
  type RunDetail,
  type StockRow,
  type StrategyInfo,
} from '../types/screener';

interface BatchDashboardProps {
  batch: BatchDetail;
  strategies?: StrategyInfo[];
  colorScheme: ColorScheme;
  staticMode?: boolean;
  activeTab: 'resonance' | number;
  onActiveTabChange: (tab: 'resonance' | number) => void;
  onSelectStock: (stock: StockRow, list?: StockRow[], index?: number) => void;
  onInspectAppearance?: (stock: StockRow, asOf?: string) => void;
  onOpenLongbridgeSyncForRun?: (run: RunDetail) => void;
  onOpenLongbridgeSyncForBatch?: (minHits: number) => void;
  onAddStocksToTheme?: (stocks: { symbol: string; name: string }[]) => void;
}

export const BatchDashboard: React.FC<BatchDashboardProps> = ({
  batch,
  strategies = FALLBACK_STRATEGIES,
  colorScheme,
  staticMode = false,
  activeTab,
  onActiveTabChange,
  onSelectStock,
  onInspectAppearance,
  onOpenLongbridgeSyncForRun,
  onOpenLongbridgeSyncForBatch,
  onAddStocksToTheme,
}) => {
  const [minHits, setMinHits] = useState<number>(1);
  const [filterStrategy, setFilterStrategy] = useState<string>('ALL');
  const [overviewOpen, setOverviewOpen] = useState(false);

  useEffect(() => {
    setMinHits(1);
    setFilterStrategy('ALL');
  }, [batch.id]);

  const isAshare = batch.market === 'ashare';

  const activeChildRun = useMemo(() => {
    if (activeTab === 'resonance') return null;
    return batch.run_details.find((r) => r.id === activeTab) || null;
  }, [batch.run_details, activeTab]);

  const hasAnyRs = useMemo(
    () => batch.resonance_results.some((r) => typeof r.rs_score === 'number'),
    [batch.resonance_results],
  );

  const hitThresholdCounts = useMemo(() => {
    const maxK = Math.max(2, batch.strategies.length);
    const items: { min: number; count: number; label: string }[] = [
      { min: 1, count: batch.resonance_results.length, label: '全部去重' },
      {
        min: 2,
        count: batch.resonance_results.filter((r) => r.match_count >= 2).length,
        label: '多策略共振 >=2',
      },
    ];
    if (maxK >= 3) {
      items.push({
        min: 3,
        count: batch.resonance_results.filter((r) => r.match_count >= 3).length,
        label: '强共振 >=3',
      });
    }
    if (maxK >= 4) {
      items.push({
        min: maxK,
        count: batch.resonance_results.filter((r) => r.match_count >= maxK).length,
        label: `全命中 (${maxK}/${maxK})`,
      });
    }
    return items;
  }, [batch.resonance_results, batch.strategies.length]);

  const customFilter = useCallback(
    (row: ResonanceStockRow) => {
      if (row.match_count < minHits) return false;
      if (filterStrategy !== 'ALL' && !row.matched_strategies.includes(filterStrategy)) {
        return false;
      }
      return true;
    },
    [minHits, filterStrategy],
  );

  const tieBreaker = useCallback(
    (a: ResonanceStockRow, b: ResonanceStockRow, sortKey: ScreenerSortKey) => {
      if (sortKey === 'taxonomy') {
        const hitDiff = b.match_count - a.match_count;
        if (hitDiff !== 0) return hitDiff;
        return Number(b.rs_score ?? -1e9) - Number(a.rs_score ?? -1e9);
      }
      const daysDiff = (b.appearance_30d?.days_30d ?? 0) - (a.appearance_30d?.days_30d ?? 0);
      if (sortKey === 'days_30d') {
        const streakDiff = (b.appearance_30d?.streak_days ?? 0) - (a.appearance_30d?.streak_days ?? 0);
        if (streakDiff !== 0) return streakDiff;
      }
      const hitDiff = b.match_count - a.match_count;
      if (hitDiff !== 0) return hitDiff;
      if (daysDiff !== 0) return daysDiff;
      const rsDiff = Number(b.rs_score ?? -1e9) - Number(a.rs_score ?? -1e9);
      if (rsDiff !== 0) return rsDiff;
      return Number(b.relative_volume_10d ?? -1e9) - Number(a.relative_volume_10d ?? -1e9);
    },
    [],
  );

  const handleExportDynamic = useCallback(
    async (format: 'csv' | 'codes') => {
      const suffix = minHits > 1 ? `_min${minHits}` : '';
      const ext = format === 'csv' ? 'csv' : 'txt';
      await downloadExportFile(
        api.getBatchExportUrl(batch.id, format, minHits),
        `${batch.market}_resonance_batch${batch.id}${suffix}.${ext}`,
        format === 'csv',
      );
    },
    [batch.id, batch.market, minHits],
  );

  const maxStrategyResultCount = Math.max(
    1,
    ...batch.run_details.map((r) => r.result_count),
  );

  return (
    <div className="space-y-3.5">
      {/* Batch Title & Strategy Tabs Card */}
      <div className="rounded-xl bg-surface shadow-card overflow-hidden">
        <div className="px-4 pt-3.5 pb-2.5 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Layers className="w-4 h-4 text-ink-secondary" />
            <h2 className="text-sm font-semibold text-ink tabular-nums">
              批量运行 #{batch.id} · {isAshare ? 'A 股' : '美股'}多策略选股
            </h2>
            <span className="text-[11px] font-mono tabular-nums px-2 py-0.5 rounded-md bg-subtle text-ink-secondary">
              {batch.strategies.length} 个策略
            </span>
          </div>
          <span className="text-xs text-ink-muted">
            点击切换「共振汇总」或各策略独立漏斗，点击任意标的查看多均线 K 线
          </span>
        </div>

        {/* Sub-Navigation Tab Bar */}
        <div
          className="px-3 border-t border-hairline flex items-center gap-1 overflow-x-auto"
          role="tablist"
          aria-label="批次策略结果视图"
        >
          <button
            type="button"
            role="tab"
            aria-selected={activeTab === 'resonance'}
            onClick={() => onActiveTabChange('resonance')}
            className={`shrink-0 inline-flex items-center gap-1.5 px-3 py-2.5 text-xs border-b-2 transition-colors cursor-pointer ${
              activeTab === 'resonance'
                ? 'border-brand text-brand font-semibold'
                : 'border-transparent text-ink-secondary hover:text-ink font-medium'
            }`}
          >
            <Sparkles className="w-3.5 h-3.5" />
            <span>多策略共振汇总</span>
            <span className="font-mono tabular-nums text-[11px] px-1.5 py-0.2 rounded bg-subtle text-ink-secondary">
              {batch.total_unique_count}
            </span>
            {batch.resonance_count > 0 && (
              <span className="font-mono tabular-nums text-[10px] font-semibold px-1.5 py-0.2 rounded-full bg-emerald-bg text-emerald">
                共振 {batch.resonance_count}
              </span>
            )}
          </button>

          {batch.run_details.map((childRun) => {
            const isTabActive = activeTab === childRun.id;
            return (
              <button
                key={childRun.id}
                type="button"
                role="tab"
                aria-selected={isTabActive}
                onClick={() => onActiveTabChange(childRun.id)}
                className={`shrink-0 inline-flex items-center gap-1.5 px-3 py-2.5 text-xs border-b-2 transition-colors cursor-pointer ${
                  isTabActive
                    ? 'border-brand text-brand font-semibold'
                    : 'border-transparent text-ink-secondary hover:text-ink font-medium'
                }`}
              >
                <BarChart3 className="w-3.5 h-3.5 opacity-70" />
                <span>{getStrategyName(childRun.strategy, strategies)}</span>
                <span className="font-mono tabular-nums text-[11px] px-1.5 py-0.2 rounded bg-subtle text-ink-secondary">
                  {childRun.result_count}
                </span>
              </button>
            );
          })}
        </div>
      </div>

      {/* Tab Body */}
      {activeTab === 'resonance' ? (
        <div className="space-y-3.5">
          {/* Collapsible Resonance Overview */}
          <OverviewCollapsible
            title="共振汇总概览"
            open={overviewOpen}
            onToggle={() => setOverviewOpen((v) => !v)}
            summary={
              <>
                {batch.strategies.length} 策略 · 去重 {batch.total_unique_count} 只 · 共振{' '}
                <span className="text-emerald font-semibold">{batch.resonance_count}</span> 只 ·
                耗时 {batch.duration_sec > 0 ? `${batch.duration_sec.toFixed(1)}s` : '已缓存'}
              </>
            }
            kpis={[
              {
                label: '联合运行策略',
                value: batch.strategies.length,
                icon: <Layers className="w-3.5 h-3.5" />,
                subtext: batch.strategies
                  .map((sid) => getStrategyShortName(sid, strategies))
                  .join(' · '),
              },
              {
                label: '去重命中总数',
                value: batch.total_unique_count,
                icon: <BarChart3 className="w-3.5 h-3.5" />,
                subtext: `数据源：${batch.data_source || '未知'}`,
              },
              {
                label: '多策略共振标的',
                value: batch.resonance_count,
                valueClassName: 'text-emerald',
                icon: <Sparkles className="w-3.5 h-3.5" />,
                iconContainerClassName: 'bg-emerald-bg text-emerald',
                subtext: '同时命中 >= 2 个策略的强信号',
              },
              {
                label: '批量总耗时',
                value: batch.duration_sec > 0 ? `${batch.duration_sec.toFixed(1)}s` : '已缓存',
                icon: <Timer className="w-3.5 h-3.5" />,
                subtext: (
                  <span className="font-mono tabular-nums">
                    {batch.created_at.slice(0, 19).replace('T', ' ')}
                  </span>
                ),
              },
            ]}
          >
            {/* Per-Strategy Hit Overview Strip */}
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
              {batch.run_details.map((childRun) => {
                const ratio = Math.round((childRun.result_count / maxStrategyResultCount) * 100);
                return (
                  <button
                    key={childRun.id}
                    type="button"
                    onClick={() => onActiveTabChange(childRun.id)}
                    className="text-left rounded-xl bg-surface px-3.5 py-3 shadow-card hover:bg-row-hover transition-colors cursor-pointer group"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-xs font-semibold text-ink truncate group-hover:text-brand">
                        {getStrategyName(childRun.strategy, strategies)}
                      </span>
                      <span className="text-xs font-mono font-bold tabular-nums text-ink shrink-0">
                        {childRun.result_count} 只
                      </span>
                    </div>
                    <div className="mt-2 h-1.5 w-full rounded-full bg-subtle overflow-hidden">
                      <div
                        className="h-full rounded-full bg-brand/80 transition-all"
                        style={{ width: `${Math.max(4, ratio)}%` }}
                      />
                    </div>
                    <div className="mt-1.5 text-[11px] text-ink-muted flex items-center justify-between">
                      <span>点击查看独立漏斗与明细</span>
                      <span className="font-mono">#{childRun.id}</span>
                    </div>
                  </button>
                );
              })}
            </div>
          </OverviewCollapsible>

          {/* Resonance Summary Table */}
          <ScreenerStockTable
            resetKey={batch.id}
            rows={batch.resonance_results}
            market={batch.market}
            colorScheme={colorScheme}
            strategies={strategies}
            staticMode={staticMode}
            defaultSortKey="match_count"
            showMatchColumn
            showRsScore={hasAnyRs}
            multiPatternTags
            customFilter={customFilter}
            tieBreaker={tieBreaker}
            exportCsvLabel="导出汇总 CSV"
            emptyText={
              minHits >= 2
                ? '本批次暂无同时命中多个策略的共振标的，可点击「全部去重」查看全部结果'
                : '没有符合当前过滤条件的标的'
            }
            onExportDynamic={handleExportDynamic}
            onExportStaticCsv={() => downloadBatchCsv(batch, minHits)}
            onExportStaticCodes={() => downloadBatchCodes(batch, minHits)}
            onOpenLongbridgeSync={
              onOpenLongbridgeSyncForBatch
                ? () => onOpenLongbridgeSyncForBatch(minHits)
                : undefined
            }
            onSelectStock={onSelectStock}
            onInspectAppearance={
              onInspectAppearance ? (stock) => onInspectAppearance(stock, batch.created_at) : undefined
            }
            onAddStocksToTheme={onAddStocksToTheme}
            filterPills={
              <div className="flex flex-wrap items-center gap-1.5">
                {hitThresholdCounts.map((item) => {
                  const active = minHits === item.min;
                  const isResonanceBtn = item.min >= 2;
                  return (
                    <button
                      key={item.min}
                      type="button"
                      onClick={() => setMinHits(item.min)}
                      className={`px-3 py-1 rounded-full text-[11px] font-medium transition-all cursor-pointer ${
                        active
                          ? isResonanceBtn
                            ? 'bg-emerald text-white font-semibold'
                            : 'bg-ink text-white font-semibold'
                          : isResonanceBtn
                            ? 'bg-emerald-bg text-emerald hover:opacity-90'
                            : 'bg-subtle text-ink-secondary hover:text-ink'
                      }`}
                    >
                      {item.label}{' '}
                      <span className="font-mono tabular-nums">({item.count})</span>
                    </button>
                  );
                })}
              </div>
            }
            toolbarSubRow={
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="text-[11px] text-ink-muted mr-1">包含策略：</span>
                  <button
                    type="button"
                    onClick={() => setFilterStrategy('ALL')}
                    className={`px-2.5 py-0.5 rounded-md text-[11px] transition-colors cursor-pointer ${
                      filterStrategy === 'ALL'
                        ? 'bg-brand-tint text-ink font-semibold border border-brand-border'
                        : 'text-ink-secondary hover:text-ink hover:bg-subtle'
                    }`}
                  >
                    不限
                  </button>
                  {batch.strategies.map((sid) => {
                    const active = filterStrategy === sid;
                    return (
                      <button
                        key={sid}
                        type="button"
                        onClick={() => setFilterStrategy(active ? 'ALL' : sid)}
                        className={`px-2.5 py-0.5 rounded-md text-[11px] transition-colors cursor-pointer ${
                          active
                            ? 'bg-brand-tint text-ink font-semibold border border-brand-border'
                            : 'text-ink-secondary hover:text-ink hover:bg-subtle'
                        }`}
                      >
                        {getStrategyShortName(sid, strategies)}
                      </button>
                    );
                  })}
                </div>
                {batch.appearance_meta && (
                  <span className="text-[11px] font-mono tabular-nums text-ink-muted">
                    30日窗口 {batch.appearance_meta.window_start.slice(5)} ~{' '}
                    {batch.appearance_meta.window_end.slice(5)} · 共{' '}
                    {batch.appearance_meta.observed_days_30d} 个选股日
                  </span>
                )}
              </div>
            }
          />
        </div>
      ) : activeChildRun ? (
        <div className="space-y-3.5">
          <FunnelAndCharts run={activeChildRun} strategies={strategies} />
          <ResultsTable
            run={activeChildRun}
            strategies={strategies}
            colorScheme={colorScheme}
            staticMode={staticMode}
            onSelectStock={onSelectStock}
            onInspectAppearance={
              onInspectAppearance
                ? (stock) => onInspectAppearance(stock, activeChildRun.created_at)
                : undefined
            }
            onOpenLongbridgeSync={
              onOpenLongbridgeSyncForRun
                ? () => onOpenLongbridgeSyncForRun(activeChildRun)
                : undefined
            }
            onAddStocksToTheme={onAddStocksToTheme}
          />
        </div>
      ) : null}
    </div>
  );
};
