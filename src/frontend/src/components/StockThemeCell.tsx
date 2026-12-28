import React from 'react';

export interface StockTaxonomyData {
  industry?: string | null;
  core_themes?: string[] | null;
  user_themes?: string[] | null;
}

interface ThemeTagItem {
  label: string;
  source: 'user' | 'auto';
}

export function getStockTaxonomy(row: StockTaxonomyData): {
  industry: string;
  themes: ThemeTagItem[];
  allLabels: string[];
} {
  const industry = typeof row.industry === 'string' ? row.industry.trim() : '';
  const userThemes = Array.isArray(row.user_themes) ? row.user_themes : [];
  const coreThemes = Array.isArray(row.core_themes) ? row.core_themes : [];

  const seen = new Set<string>();
  if (industry) {
    seen.add(industry);
  }

  const themes: ThemeTagItem[] = [];
  const pushTag = (raw: unknown, source: 'user' | 'auto') => {
    if (themes.length >= 2) return;
    if (typeof raw !== 'string') return;
    const label = raw.trim();
    if (!label || seen.has(label)) return;
    seen.add(label);
    themes.push({ label, source });
  };

  // Prioritize local「题材复盘」annotations ahead of auto-fetched F10 concepts / US sectors.
  for (const t of userThemes) pushTag(t, 'user');
  for (const t of coreThemes) pushTag(t, 'auto');

  const allLabels = [
    ...(industry ? [industry] : []),
    ...userThemes.map((t) => (typeof t === 'string' ? t.trim() : '')).filter(Boolean),
    ...coreThemes.map((t) => (typeof t === 'string' ? t.trim() : '')).filter(Boolean),
  ];

  return { industry, themes, allLabels };
}

export function matchesStockTaxonomy(row: StockTaxonomyData, keywordLower: string): boolean {
  if (!keywordLower) return false;
  const { allLabels } = getStockTaxonomy(row);
  return allLabels.some((label) => label.toLowerCase().includes(keywordLower));
}

export function getStockTaxonomySortKey(row: StockTaxonomyData): string {
  const { industry, themes } = getStockTaxonomy(row);
  return [industry, ...themes.map((t) => t.label)].filter(Boolean).join(' / ');
}

export function compareStockTaxonomy(a: StockTaxonomyData, b: StockTaxonomyData, asc: boolean): number {
  const ka = getStockTaxonomySortKey(a);
  const kb = getStockTaxonomySortKey(b);
  if (!ka && !kb) return 0;
  if (!ka) return 1;
  if (!kb) return -1;
  const cmp = ka.localeCompare(kb, 'zh-CN');
  return asc ? cmp : -cmp;
}

interface StockThemeCellProps {
  row: StockTaxonomyData;
}

export const StockThemeCell: React.FC<StockThemeCellProps> = ({ row }) => {
  const { industry, themes } = getStockTaxonomy(row);

  if (!industry && themes.length === 0) {
    return <span className="text-ink-muted">—</span>;
  }

  const hasUserTag = themes.some((t) => t.source === 'user');
  const titleParts: string[] = [];
  if (industry) titleParts.push(`行业：${industry}`);
  const userList = Array.isArray(row.user_themes) ? row.user_themes.filter(Boolean) : [];
  const coreList = Array.isArray(row.core_themes) ? row.core_themes.filter(Boolean) : [];
  if (userList.length > 0) titleParts.push(`题材复盘：${userList.join(' / ')}`);
  if (coreList.length > 0) titleParts.push(`概念/板块：${coreList.join(' / ')}`);

  return (
    <div className="flex flex-col gap-1 max-w-[200px]" title={titleParts.join('\n')}>
      {industry && (
        <span className="text-[11px] font-medium text-ink-secondary truncate leading-tight">
          {industry}
        </span>
      )}
      {themes.length > 0 && (
        <div className="flex flex-wrap items-center gap-1">
          {themes.map((item, idx) => {
            const isUser = item.source === 'user';
            const cls = isUser
              ? 'bg-brand/10 text-brand border border-brand/25 font-medium'
              : !hasUserTag && idx === 0
                ? 'bg-brand/10 text-brand border border-brand/20 font-medium'
                : 'bg-canvas text-ink-secondary border border-hairline';
            return (
              <span
                key={`${item.source}-${item.label}`}
                className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] leading-none whitespace-nowrap ${cls}`}
              >
                {isUser && <span className="w-1 h-1 rounded-full bg-brand shrink-0" />}
                {item.label}
              </span>
            );
          })}
        </div>
      )}
    </div>
  );
};
