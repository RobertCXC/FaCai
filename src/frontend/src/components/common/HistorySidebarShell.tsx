import React, { useRef } from 'react';
import { History, PanelLeftClose, PanelLeftOpen, Trash2 } from 'lucide-react';
import { usePreserveScroll } from '../../hooks/usePreserveScroll';
import { useSidebarCollapsed } from '../../hooks/useSidebarCollapsed';

export interface HistorySidebarShellProps<T> {
  isPanelActive?: boolean;
  title: string;
  icon?: React.ReactNode;
  items: T[];
  getKey: (item: T) => string | number;
  isActive: (item: T) => boolean;
  onSelect: (item: T) => void;
  onDelete?: (item: T) => void;
  deleteTitle?: string;
  getDeleteAriaLabel?: (item: T) => string;
  emptyText?: React.ReactNode;
  expandLabel?: string;
  collapseLabel?: string;
  hideOnMobile?: boolean;
  renderItem: (item: T, active: boolean) => React.ReactNode;
}

export function HistorySidebarShell<T>({
  isPanelActive = true,
  title,
  icon,
  items,
  getKey,
  isActive,
  onSelect,
  onDelete,
  deleteTitle = '删除记录',
  getDeleteAriaLabel,
  emptyText = '暂无历史记录',
  expandLabel,
  collapseLabel,
  hideOnMobile = false,
  renderItem,
}: HistorySidebarShellProps<T>) {
  const [collapsed, setCollapsed] = useSidebarCollapsed();
  const listRef = useRef<HTMLDivElement>(null);
  usePreserveScroll(listRef, isPanelActive && !collapsed);

  const expandText = expandLabel ?? `展开${title}`;
  const collapseText = collapseLabel ?? `收起${title}`;
  const responsivePrefix = hideOnMobile ? 'hidden lg:flex' : 'flex';

  if (collapsed) {
    return (
      <aside
        className={`${responsivePrefix} w-11 shrink-0 border-r border-hairline bg-surface flex-col items-center py-3 gap-3`}
      >
        <button
          type="button"
          onClick={() => setCollapsed(false)}
          title={expandText}
          aria-label={expandText}
          className="p-1.5 rounded-lg text-ink-secondary hover:text-ink hover:bg-subtle transition-colors cursor-pointer"
        >
          <PanelLeftOpen className="w-4 h-4" />
        </button>
        <span className="text-[11px] font-mono tabular-nums text-ink-muted">
          {items.length}
        </span>
      </aside>
    );
  }

  return (
    <aside
      className={`${responsivePrefix} w-64 shrink-0 border-r border-hairline bg-surface flex-col h-full`}
    >
      <div className="h-11 px-3.5 flex items-center justify-between border-b border-hairline shrink-0">
        <span className="text-xs font-semibold text-ink flex items-center gap-1.5">
          {icon ?? <History className="w-3.5 h-3.5 text-brand" />}
          {title}
          <span className="text-[11px] font-mono font-medium tabular-nums text-ink-muted">
            ({items.length})
          </span>
        </span>

        <button
          type="button"
          onClick={() => setCollapsed(true)}
          title={collapseText}
          aria-label={collapseText}
          className="p-1 rounded-lg text-ink-muted hover:text-ink hover:bg-subtle transition-colors cursor-pointer"
        >
          <PanelLeftClose className="w-3.5 h-3.5" />
        </button>
      </div>

      <div ref={listRef} className="flex-1 overflow-y-auto p-2.5 space-y-1.5">
        {items.length === 0 ? (
          <div className="text-center py-10 px-4 text-xs text-ink-muted leading-relaxed">
            {emptyText}
          </div>
        ) : (
          items.map((item) => {
            const active = isActive(item);
            const key = getKey(item);
            return (
              <div
                key={key}
                role="button"
                tabIndex={0}
                onClick={() => onSelect(item)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault();
                    onSelect(item);
                  }
                }}
                className={`group relative rounded-lg px-3 py-2.5 cursor-pointer transition-colors overflow-hidden ${
                  active ? 'bg-brand-tint' : 'bg-transparent hover:bg-row-hover'
                }`}
              >
                {active && (
                  <span
                    className="absolute left-0 top-1.5 bottom-1.5 w-[3px] rounded-r bg-brand"
                    aria-hidden="true"
                  />
                )}

                {renderItem(item, active)}

                {onDelete && (
                  <button
                    type="button"
                    title={deleteTitle}
                    aria-label={getDeleteAriaLabel ? getDeleteAriaLabel(item) : deleteTitle}
                    onClick={(e) => {
                      e.stopPropagation();
                      onDelete(item);
                    }}
                    className="opacity-0 group-hover:opacity-100 focus:opacity-100 absolute top-2 right-2 p-1 rounded-md text-ink-muted hover:text-crimson hover:bg-white/80 transition-opacity cursor-pointer"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                )}
              </div>
            );
          })
        )}
      </div>
    </aside>
  );
}
