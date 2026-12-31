import React from 'react';
import { ChevronDown, ChevronUp } from 'lucide-react';

export interface OverviewKpiItem {
  label: string;
  value: React.ReactNode;
  valueClassName?: string;
  icon: React.ReactNode;
  iconContainerClassName?: string;
  subtext: React.ReactNode;
}

interface OverviewCollapsibleProps {
  title: string;
  summary: React.ReactNode;
  open: boolean;
  onToggle: () => void;
  kpis: OverviewKpiItem[];
  children?: React.ReactNode;
}

export const OverviewCollapsible: React.FC<OverviewCollapsibleProps> = ({
  title,
  summary,
  open,
  onToggle,
  kpis,
  children,
}) => {
  return (
    <div className="space-y-2.5">
      <div className="rounded-xl bg-surface px-4 py-2.5 shadow-card flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-ink-secondary">
          <span className="font-semibold text-ink">{title}</span>
          {!open && (
            <span className="font-mono tabular-nums text-[11px] text-ink-muted">
              {summary}
            </span>
          )}
        </div>
        <button
          type="button"
          onClick={onToggle}
          aria-expanded={open}
          className="inline-flex items-center gap-1 text-[11px] font-medium text-ink-muted hover:text-ink transition-colors cursor-pointer shrink-0"
        >
          {open ? (
            <>
              收起概览 <ChevronUp className="w-3.5 h-3.5" />
            </>
          ) : (
            <>
              展开概览 <ChevronDown className="w-3.5 h-3.5" />
            </>
          )}
        </button>
      </div>

      {open && (
        <div className="space-y-3.5">
          <div className="grid grid-cols-2 lg:grid-cols-4 gap-4">
            {kpis.map((kpi) => (
              <div key={kpi.label} className="rounded-xl bg-surface px-4 py-3.5 shadow-card">
                <div className="flex items-start justify-between gap-2">
                  <span className="text-xs font-medium text-ink-secondary">{kpi.label}</span>
                  <span
                    className={`w-7 h-7 rounded-full flex items-center justify-center shrink-0 ${
                      kpi.iconContainerClassName ?? 'bg-subtle text-ink-muted'
                    }`}
                  >
                    {kpi.icon}
                  </span>
                </div>
                <div
                  className={`mt-1 text-2xl font-bold font-mono tabular-nums tracking-tight ${
                    kpi.valueClassName ?? 'text-ink'
                  }`}
                >
                  {kpi.value}
                </div>
                <div className="mt-1 text-[11px] text-ink-muted truncate">{kpi.subtext}</div>
              </div>
            ))}
          </div>

          {children}
        </div>
      )}
    </div>
  );
};
