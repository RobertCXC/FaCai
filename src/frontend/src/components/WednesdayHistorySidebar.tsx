import React from 'react';
import { Clock, Lock } from 'lucide-react';
import type { WednesdayRunSummary } from '../types/weeklyWindow';
import { formatShortTime } from '../utils/format';
import { HistorySidebarShell } from './common/HistorySidebarShell';

interface WednesdayHistorySidebarProps {
  isPanelActive?: boolean;
  runs: WednesdayRunSummary[];
  selectedId: number | null;
  onSelectRun: (runId: number) => void;
  onDeleteRun: (runId: number) => void;
}

export const WednesdayHistorySidebar: React.FC<WednesdayHistorySidebarProps> = ({
  isPanelActive = true,
  runs,
  selectedId,
  onSelectRun,
  onDeleteRun,
}) => {
  return (
    <HistorySidebarShell
      isPanelActive={isPanelActive}
      title="历史记录"
      expandLabel="展开周三见历史"
      collapseLabel="收起周三见历史"
      items={runs}
      getKey={(run) => run.id}
      isActive={(run) => selectedId === run.id}
      onSelect={(run) => onSelectRun(run.id)}
      onDelete={(run) => onDeleteRun(run.id)}
      getDeleteAriaLabel={(run) => `删除周三见记录 #${run.id}`}
      emptyText="暂无历史记录，请在右侧点击「生成 / 冻结周三见候选池」建立首份记录。"
      renderItem={(run, active) => (
        <>
          <div className="flex items-center justify-between gap-2 mb-1.5 pr-5">
            <span className="font-mono text-xs font-semibold tabular-nums text-ink truncate">
              {run.mon_date} ~ {run.wed_date.slice(5)}
            </span>
            <span
              className={`text-xs font-mono font-semibold tabular-nums shrink-0 ${
                active ? 'text-brand' : 'text-ink-secondary'
              }`}
            >
              并:{run.overlap_count}
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-1.5 mb-1.5 text-[10px] font-mono tabular-nums text-ink-secondary">
            <span
              className={`inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded ${
                active ? 'bg-white/80 text-ink-secondary' : 'bg-subtle text-ink-secondary'
              }`}
            >
              <Lock className="w-2.5 h-2.5" />
              池 {run.monday_pool_count}
            </span>
            <span
              className={`px-1.5 py-0.5 rounded ${
                active ? 'bg-white/80 text-ink-secondary' : 'bg-subtle text-ink-secondary'
              }`}
            >
              二 {run.tuesday_count} / 三 {run.wednesday_count}
            </span>
            {(run.wed_last_as_of_time || run.tue_last_as_of_time) && (
              <span
                className={`px-1.5 py-0.5 rounded ${
                  active ? 'bg-white/80 text-brand' : 'bg-subtle text-ink-secondary'
                }`}
              >
                {run.wed_last_as_of_time
                  ? `三 ${run.wed_last_as_of_time}`
                  : `二 ${run.tue_last_as_of_time}`}
              </span>
            )}
          </div>

          <div className="flex items-center justify-between text-[11px] text-ink-muted font-mono tabular-nums">
            <span className="flex items-center gap-1">
              <Clock className="w-3 h-3 text-ink-muted" />
              {formatShortTime(run.created_at)}
            </span>
            <span>
              {run.duration_sec > 0 ? `${run.duration_sec.toFixed(1)}s` : '已冻结'}
            </span>
          </div>
        </>
      )}
    />
  );
};
