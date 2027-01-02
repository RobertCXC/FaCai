import React, { useMemo } from 'react';
import { Clock, Layers, Sparkles } from 'lucide-react';
import {
  FALLBACK_STRATEGIES,
  getStrategyShortName,
  type BatchSummary,
  type RunSummary,
  type StrategyInfo,
} from '../types/screener';
import { formatShortTime } from '../utils/format';
import { HistorySidebarShell } from './common/HistorySidebarShell';

export type HistorySelection =
  | { kind: 'batch'; id: number }
  | { kind: 'run'; id: number };

interface HistorySidebarProps {
  isPanelActive?: boolean;
  batches: BatchSummary[];
  standaloneRuns: RunSummary[];
  strategies?: StrategyInfo[];
  selection: HistorySelection | null;
  onSelectBatch: (batchId: number, initialTab?: 'resonance' | number) => void;
  onSelectRun: (runId: number) => void;
  onDeleteBatch: (batchId: number) => void;
  onDeleteRun: (runId: number) => void;
}

type HistoryEntry =
  | { kind: 'batch'; created_at: string; id: number; batch: BatchSummary }
  | { kind: 'run'; created_at: string; id: number; run: RunSummary };

export const HistorySidebar: React.FC<HistorySidebarProps> = ({
  isPanelActive = true,
  batches,
  standaloneRuns,
  strategies = FALLBACK_STRATEGIES,
  selection,
  onSelectBatch,
  onSelectRun,
  onDeleteBatch,
  onDeleteRun,
}) => {
  const timeline = useMemo<HistoryEntry[]>(() => {
    const items: HistoryEntry[] = [
      ...batches.map((b) => ({
        kind: 'batch' as const,
        created_at: b.created_at,
        id: b.id,
        batch: b,
      })),
      ...standaloneRuns.map((r) => ({
        kind: 'run' as const,
        created_at: r.created_at,
        id: r.id,
        run: r,
      })),
    ];
    return items.sort((a, b) => {
      const timeCmp = b.created_at.localeCompare(a.created_at);
      if (timeCmp !== 0) return timeCmp;
      if (a.kind !== b.kind) return a.kind === 'batch' ? -1 : 1;
      return b.id - a.id;
    });
  }, [batches, standaloneRuns]);

  return (
    <HistorySidebarShell
      isPanelActive={isPanelActive}
      title="运行历史"
      items={timeline}
      getKey={(entry) => `${entry.kind}-${entry.id}`}
      isActive={(entry) =>
        selection?.kind === entry.kind && selection.id === entry.id
      }
      onSelect={(entry) => {
        if (entry.kind === 'batch') {
          onSelectBatch(entry.batch.id, 'resonance');
        } else {
          onSelectRun(entry.run.id);
        }
      }}
      onDelete={(entry) => {
        if (entry.kind === 'batch') {
          onDeleteBatch(entry.batch.id);
        } else {
          onDeleteRun(entry.run.id);
        }
      }}
      getDeleteAriaLabel={(entry) =>
        entry.kind === 'batch'
          ? `删除批次 #${entry.batch.id}`
          : `删除记录 #${entry.run.id}`
      }
      emptyText="暂无历史记录，请在右侧勾选策略并点击「开始在线选股」或「一键运行」。"
      renderItem={(entry, active) => {
        if (entry.kind === 'batch') {
          const batch = entry.batch;
          return (
            <>
              <div className="flex items-center justify-between gap-2 mb-1.5 pr-5">
                <div className="flex items-center gap-1.5 min-w-0">
                  <span
                    className={`text-[10px] font-mono font-medium px-1.5 py-0.5 rounded-md shrink-0 ${
                      active ? 'bg-white/80 text-brand' : 'bg-subtle text-ink-secondary'
                    }`}
                  >
                    {batch.market === 'ashare' ? 'A股' : '美股'}
                  </span>
                  <span className="inline-flex items-center gap-1 text-xs font-semibold text-ink truncate">
                    <Layers className="w-3 h-3 text-ink-secondary shrink-0" />
                    批量 · {batch.strategies.length} 策略
                  </span>
                </div>
                <span
                  className={`text-xs font-mono font-semibold tabular-nums shrink-0 ${
                    active ? 'text-brand' : 'text-ink-secondary'
                  }`}
                >
                  {batch.total_unique_count} 只
                </span>
              </div>

              <div className="flex flex-wrap items-center gap-1 mb-1.5">
                {batch.resonance_count > 0 && (
                  <span className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded text-[10px] font-mono font-semibold bg-emerald-bg text-emerald">
                    <Sparkles className="w-2.5 h-2.5" />
                    共振 {batch.resonance_count}
                  </span>
                )}
                {batch.runs.map((child) => (
                  <button
                    key={child.id}
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      onSelectBatch(batch.id, child.id);
                    }}
                    title={`直接查看 ${getStrategyShortName(child.strategy, strategies)} 明细`}
                    className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] font-mono transition-colors cursor-pointer ${
                      active
                        ? 'bg-white/80 text-ink-secondary hover:text-ink'
                        : 'bg-subtle text-ink-secondary hover:text-ink'
                    }`}
                  >
                    <span className="font-sans">
                      {getStrategyShortName(child.strategy, strategies)}
                    </span>
                    <span className="tabular-nums text-ink-muted">{child.result_count}</span>
                  </button>
                ))}
              </div>

              <div className="flex items-center justify-between text-[11px] text-ink-muted font-mono tabular-nums">
                <span className="flex items-center gap-1">
                  <Clock className="w-3 h-3 text-ink-muted" />
                  {formatShortTime(batch.created_at)}
                </span>
                <span>{batch.duration_sec > 0 ? `${batch.duration_sec.toFixed(1)}s` : '已缓存'}</span>
              </div>
            </>
          );
        }

        const run = entry.run;
        return (
          <>
            <div className="flex items-center justify-between gap-2 mb-1.5 pr-5">
              <div className="flex items-center gap-1.5 min-w-0">
                <span
                  className={`text-[10px] font-mono font-medium px-1.5 py-0.5 rounded-md shrink-0 ${
                    active ? 'bg-white/80 text-brand' : 'bg-subtle text-ink-secondary'
                  }`}
                >
                  {run.market === 'ashare' ? 'A股' : '美股'}
                </span>
                <span
                  className={`text-xs truncate ${
                    active ? 'font-semibold text-ink' : 'font-medium text-ink'
                  }`}
                >
                  {getStrategyShortName(run.strategy, strategies)}
                </span>
              </div>
              <span
                className={`text-xs font-mono font-semibold tabular-nums shrink-0 ${
                  active ? 'text-brand' : 'text-ink-secondary'
                }`}
              >
                {run.result_count} 只
              </span>
            </div>

            <div className="flex items-center justify-between text-[11px] text-ink-muted font-mono tabular-nums">
              <span className="flex items-center gap-1">
                <Clock className="w-3 h-3 text-ink-muted" />
                {formatShortTime(run.created_at)}
              </span>
              <span>
                {run.duration_sec > 0 ? `${run.duration_sec.toFixed(1)}s` : 'CSV导入'}
              </span>
            </div>
          </>
        );
      }}
    />
  );
};
