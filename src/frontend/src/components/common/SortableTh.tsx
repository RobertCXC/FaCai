import React from 'react';
import { ArrowDown, ArrowUp, ArrowUpDown } from 'lucide-react';

export interface SortableThProps<K extends string> {
  label: React.ReactNode;
  sortKey: K;
  currentKey: K | null;
  asc: boolean;
  onSort: (key: K) => void;
  align?: 'left' | 'right' | 'center';
  title?: string;
  showIdleIcon?: boolean;
  className?: string;
}

export function SortableTh<K extends string>({
  label,
  sortKey,
  currentKey,
  asc,
  onSort,
  align = 'left',
  title,
  showIdleIcon = true,
  className = 'py-3 px-3.5',
}: SortableThProps<K>) {
  const isSorted = currentKey === sortKey;
  const alignClass =
    align === 'right' ? 'text-right' : align === 'center' ? 'text-center' : '';
  const btnJustify =
    align === 'right'
      ? 'justify-end w-full'
      : align === 'center'
        ? 'justify-center w-full'
        : '';

  return (
    <th
      scope="col"
      aria-sort={isSorted ? (asc ? 'ascending' : 'descending') : undefined}
      title={title}
      className={`${className} ${alignClass} select-none`}
    >
      <button
        type="button"
        aria-description="Sortable"
        onClick={() => onSort(sortKey)}
        className={`inline-flex items-center gap-1 min-h-[24px] hover:text-ink transition-colors cursor-pointer ${btnJustify}`}
      >
        <span>{label}</span>
        <span aria-hidden="true" className="inline-flex items-center">
          {isSorted ? (
            asc ? (
              <ArrowUp className="w-3 h-3 text-brand" />
            ) : (
              <ArrowDown className="w-3 h-3 text-brand" />
            )
          ) : showIdleIcon ? (
            <ArrowUpDown className="w-3 h-3 text-ink-muted/60" />
          ) : null}
        </span>
      </button>
    </th>
  );
}
