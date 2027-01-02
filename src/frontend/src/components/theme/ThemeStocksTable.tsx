import React, { useEffect, useId, useState } from 'react';
import {
  CandlestickChart,
  ExternalLink,
  Network,
  RefreshCw,
  Search,
  Table2,
  Tag,
  Trash2,
} from 'lucide-react';
import { openExternalURL } from '../../api/client';
import type { ColorScheme } from '../../types/common';
import type { StockRow } from '../../types/screener';
import type {
  CharacterType,
  RecognitionType,
  RelevanceType,
  Theme,
  ThemeMarketType,
  ThemeStockItem,
} from '../../types/theme';
import { getPriceChangeTextClass } from '../../utils/colorScheme';
import { formatAmountYuanShort, formatDateTime, formatPct } from '../../utils/format';
import type { LiveQuote } from '../../utils/liveQuotes';
import { normalizeAshareCode6 } from '../../utils/stockCode';
import { AppearanceBadge } from '../AppearanceBadge';
import { SortableTh } from '../common/SortableTh';
import { LoadingState } from '../common/StatusStates';
import { StockThemeCell } from '../StockThemeCell';
import { ThemeMindMap } from '../ThemeMindMap';
import { GenePillSelectCells, GeneTagSelects } from './GeneTagSelects';

export type ThemeSortKey =
  | 'taxonomy'
  | 'live_price'
  | 'live_change_pct'
  | 'live_amount'
  | 'days_30d'
  | 'sub_theme'
  | 'updated_at';

interface ThemeStocksTableProps {
  theme: Theme;
  stocks: ThemeStockItem[];
  displayedStocks: ThemeStockItem[];
  loadingStocks: boolean;
  colorScheme: ColorScheme;
  conceptsMap: Record<string, string[]>;
  liveQuotes: Record<string, LiveQuote>;
  liveLoading: boolean;
  liveError: string | null;
  liveSource: string;
  liveUpdatedAt: string;
  refreshIntervalSec: 0 | 10 | 30 | 60;
  onRefreshIntervalChange: (sec: 0 | 10 | 30 | 60) => void;
  onRefreshLiveQuotes: () => void;
  searchFilter: string;
  onSearchFilterChange: (val: string) => void;
  relevanceFilter: RelevanceType | '';
  onRelevanceFilterChange: (val: RelevanceType | '') => void;
  characterFilter: CharacterType | '';
  onCharacterFilterChange: (val: CharacterType | '') => void;
  recognitionFilter: RecognitionType | '';
  onRecognitionFilterChange: (val: RecognitionType | '') => void;
  onResetFilters: () => void;
  sortKey: ThemeSortKey | null;
  sortAsc: boolean;
  sortStatusText: string;
  onSort: (key: ThemeSortKey) => void;
  onSelectTheme: (themeId: number) => void;
  onUpdateStockField: (
    linkId: number,
    patch: {
      sub_theme?: string;
      relevance?: RelevanceType | null;
      character?: CharacterType | null;
      recognition?: RecognitionType | null;
      core_logic?: string;
    },
  ) => Promise<void>;
  onRemoveStock: (linkId: number) => Promise<void>;
  onInspectAppearance?: (target: {
    market: ThemeMarketType;
    symbol: string;
    name: string;
  }) => void;
  onOpenKline?: (
    stock: StockRow,
    market: ThemeMarketType,
    list: StockRow[],
    index: number,
  ) => void;
}

export const ThemeStocksTable: React.FC<ThemeStocksTableProps> = ({
  theme,
  stocks,
  displayedStocks,
  loadingStocks,
  colorScheme,
  conceptsMap,
  liveQuotes,
  liveLoading,
  liveError,
  liveSource,
  liveUpdatedAt,
  refreshIntervalSec,
  onRefreshIntervalChange,
  onRefreshLiveQuotes,
  searchFilter,
  onSearchFilterChange,
  relevanceFilter,
  onRelevanceFilterChange,
  characterFilter,
  onCharacterFilterChange,
  recognitionFilter,
  onRecognitionFilterChange,
  onResetFilters,
  sortKey,
  sortAsc,
  sortStatusText,
  onSort,
  onSelectTheme,
  onUpdateStockField,
  onRemoveStock,
  onInspectAppearance,
  onOpenKline,
}) => {
  const [viewMode, setViewMode] = useState<'table' | 'mindmap'>('table');
  const [logicDrafts, setLogicDrafts] = useState<Record<number, string>>({});
  const [subThemeDrafts, setSubThemeDrafts] = useState<Record<number, string>>({});
  const [expandedUsRowTags, setExpandedUsRowTags] = useState<Record<number, boolean>>({});
  const tableCaptionId = useId();

  useEffect(() => {
    setLogicDrafts(Object.fromEntries(stocks.map((r) => [r.id, r.core_logic || ''])));
    setSubThemeDrafts(Object.fromEntries(stocks.map((r) => [r.id, r.sub_theme || ''])));
  }, [stocks]);

  const hasActiveFilters = Boolean(
    searchFilter.trim() || relevanceFilter || characterFilter || recognitionFilter,
  );
  const isAshare = theme.market === 'ashare';

  const buildKlineList = (): StockRow[] =>
    displayedStocks.map((s) => {
      const sCode6 = isAshare ? normalizeAshareCode6(s.symbol) : '';
      const sQuote = sCode6 ? liveQuotes[sCode6] : undefined;
      return {
        code: s.symbol,
        symbol: s.symbol,
        name: s.name,
        close: sQuote ? sQuote.price : Number.NaN,
        change_pct: sQuote ? sQuote.changePct : Number.NaN,
        core_themes: sCode6 ? conceptsMap[sCode6] : undefined,
        user_themes: [theme.name, ...s.other_themes.map((ot) => ot.name)],
        pattern_tag: '',
        appearance_30d: s.appearance_30d,
      };
    });

  return (
    <section className="rounded-xl bg-surface shadow-card overflow-hidden">
      <div className="px-4 py-3.5 border-b border-hairline flex flex-wrap items-center justify-between gap-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative">
            <Search className="w-3.5 h-3.5 text-ink-muted absolute left-2.5 top-1/2 -translate-y-1/2" />
            <input
              type="text"
              placeholder={
                isAshare ? '搜索代码、名称、主题或逻辑...' : '搜索代码、名称或逻辑...'
              }
              value={searchFilter}
              onChange={(e) => onSearchFilterChange(e.target.value)}
              className="h-8 pl-8 pr-3 w-52 rounded-lg bg-surface border border-control text-xs text-ink placeholder:text-ink-muted focus:border-brand focus:outline-none"
            />
          </div>

          {isAshare && (
            <GeneTagSelects
              variant="filter"
              relevance={relevanceFilter}
              character={characterFilter}
              recognition={recognitionFilter}
              onRelevanceChange={onRelevanceFilterChange}
              onCharacterChange={onCharacterFilterChange}
              onRecognitionChange={onRecognitionFilterChange}
            />
          )}

          {hasActiveFilters && (
            <button
              type="button"
              onClick={onResetFilters}
              className="h-8 px-3 rounded-lg text-xs font-medium text-ink-secondary hover:text-ink bg-subtle cursor-pointer"
            >
              重置筛选
            </button>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2.5">
          {isAshare && (
            <div className="inline-flex items-center gap-1.5">
              {liveUpdatedAt && (
                <span className="hidden xl:inline text-[11px] font-mono tabular-nums text-ink-muted">
                  {liveSource || '实时'} {liveUpdatedAt}
                </span>
              )}
              <button
                type="button"
                disabled={liveLoading || stocks.length === 0}
                onClick={onRefreshLiveQuotes}
                className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand/10 hover:bg-brand/20 border border-brand/30 text-xs font-medium text-brand disabled:opacity-50 transition-colors cursor-pointer"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${liveLoading ? 'animate-spin' : ''}`} />
                {liveLoading ? '刷新中...' : '刷新实时'}
              </button>
              <select
                value={refreshIntervalSec}
                onChange={(e) =>
                  onRefreshIntervalChange(Number(e.target.value) as 0 | 10 | 30 | 60)
                }
                aria-label="自动刷新实时行情间隔"
                title="自动刷新实时行情间隔"
                className="h-8 px-2 rounded-lg border border-control bg-surface text-xs text-ink focus:outline-none focus:border-brand cursor-pointer"
              >
                <option value={0}>手动</option>
                <option value={10}>10s</option>
                <option value={30}>30s</option>
                <option value={60}>60s</option>
              </select>
            </div>
          )}

          <span className="text-xs font-mono tabular-nums text-ink-muted">
            当前显示 {displayedStocks.length} 只
          </span>
          <div
            className="inline-flex rounded-lg bg-subtle p-0.5"
            role="group"
            aria-label="切换展示视图"
          >
            <button
              type="button"
              onClick={() => setViewMode('table')}
              className={`inline-flex items-center gap-1 px-2.5 py-1 rounded-md text-[11px] transition-all cursor-pointer ${
                viewMode === 'table'
                  ? 'bg-surface text-ink font-semibold shadow-xs'
                  : 'text-ink-secondary hover:text-ink font-medium'
              }`}
            >
              <Table2 className="w-3.5 h-3.5" />
              表格
            </button>
            <button
              type="button"
              onClick={() => setViewMode('mindmap')}
              className={`inline-flex items-center gap-1 px-2.5 py-1 rounded-md text-[11px] transition-all cursor-pointer ${
                viewMode === 'mindmap'
                  ? 'bg-surface text-ink font-semibold shadow-xs'
                  : 'text-ink-secondary hover:text-ink font-medium'
              }`}
            >
              <Network className="w-3.5 h-3.5" />
              思维导图
            </button>
          </div>
        </div>
      </div>

      {isAshare && liveError && (
        <div className="mx-4 mt-3 px-3 py-2 rounded-lg bg-crimson/10 border border-crimson/30 text-xs text-crimson">
          {liveError}
        </div>
      )}

      {viewMode === 'mindmap' ? (
        loadingStocks ? (
          <LoadingState text="正在加载标的列表..." />
        ) : (
          <ThemeMindMap
            theme={theme}
            stocks={displayedStocks}
            onRemoveStock={onRemoveStock}
            onSelectOtherTheme={onSelectTheme}
          />
        )
      ) : (
        <>
          <p role="status" className="sr-only">
            {sortStatusText}
          </p>
          <div
            role="region"
            aria-labelledby={tableCaptionId}
            tabIndex={0}
            className="overflow-x-auto max-h-[62vh]"
          >
            <table className="w-full text-left border-collapse">
              <caption id={tableCaptionId} className="sr-only">
                {theme.name} 细分领域复盘标的列表
              </caption>
              <thead className="sticky top-0 z-10 bg-[#F9FAFB]">
                <tr className="border-b border-hairline text-[11px] font-semibold text-ink-secondary whitespace-nowrap">
                  <th scope="col" className="py-3 px-3.5">
                    #
                  </th>
                  <th scope="col" className="py-3 px-3.5">
                    代码 / 名称
                  </th>
                  {isAshare && (
                    <>
                      <SortableTh
                        label="核心主题"
                        sortKey="taxonomy"
                        currentKey={sortKey}
                        asc={sortAsc}
                        onSort={onSort}
                        title="按题材与核心概念中文拼音排序（无主题排在最后）"
                        className="py-3 px-3.5 whitespace-nowrap"
                      />
                      <SortableTh
                        label="实时价"
                        sortKey="live_price"
                        currentKey={sortKey}
                        asc={sortAsc}
                        onSort={onSort}
                        align="right"
                      />
                      <SortableTh
                        label="涨跌幅"
                        sortKey="live_change_pct"
                        currentKey={sortKey}
                        asc={sortAsc}
                        onSort={onSort}
                        align="right"
                      />
                      <SortableTh
                        label="成交额"
                        sortKey="live_amount"
                        currentKey={sortKey}
                        asc={sortAsc}
                        onSort={onSort}
                        align="right"
                      />
                    </>
                  )}
                  <SortableTh
                    label="30日上榜"
                    sortKey="days_30d"
                    currentKey={sortKey}
                    asc={sortAsc}
                    onSort={onSort}
                    align="right"
                    title="近 30 天内出现在趋势选股结果中的去重交易日数"
                  />
                  <SortableTh
                    label="细分方向"
                    sortKey="sub_theme"
                    currentKey={sortKey}
                    asc={sortAsc}
                    onSort={onSort}
                    title="按细分方向中文拼音排序（未填写排在最后）"
                    className="py-3 px-3.5 whitespace-nowrap"
                  />
                  {isAshare && (
                    <>
                      <th scope="col" className="py-3 px-3.5">
                        相关度（纯度）
                      </th>
                      <th scope="col" className="py-3 px-3.5">
                        股性（弹性）
                      </th>
                      <th scope="col" className="py-3 px-3.5">
                        历史辨识度
                      </th>
                    </>
                  )}
                  <th scope="col" className="py-3 px-3.5 min-w-[240px]">
                    {isAshare ? '一句话实锤' : '一句话逻辑'}
                  </th>
                  <SortableTh
                    label="更新时间"
                    sortKey="updated_at"
                    currentKey={sortKey}
                    asc={sortAsc}
                    onSort={onSort}
                  />
                  <th scope="col" className="py-3 px-3.5 text-right whitespace-nowrap">
                    操作
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[#F1F3F5] text-xs bg-surface">
                {loadingStocks ? (
                  <tr>
                    <td colSpan={isAshare ? 14 : 7} className="py-12 text-center text-ink-muted">
                      <LoadingState className="py-0" text="正在加载标的列表..." />
                    </td>
                  </tr>
                ) : displayedStocks.length === 0 ? (
                  <tr>
                    <td colSpan={isAshare ? 14 : 7} className="py-12 text-center text-ink-muted">
                      {hasActiveFilters
                        ? '没有符合当前筛选条件的标的'
                        : '该主题下暂无标的，请在上方输入股票代码快速添加'}
                    </td>
                  </tr>
                ) : (
                  displayedStocks.map((row, idx) => {
                    const logicDraft = logicDrafts[row.id] ?? row.core_logic ?? '';
                    const subThemeDraft = subThemeDrafts[row.id] ?? row.sub_theme ?? '';
                    const usExpanded = Boolean(expandedUsRowTags[row.id]);
                    const hasUsTags = Boolean(
                      row.relevance || row.character || row.recognition,
                    );
                    const code6 = isAshare ? normalizeAshareCode6(row.symbol) : '';
                    const lq = code6 ? liveQuotes[code6] : undefined;
                    const autoConcepts = code6 ? conceptsMap[code6] : undefined;
                    const chgClass = getPriceChangeTextClass(lq?.changePct, colorScheme);

                    return (
                      <tr
                        key={row.id}
                        className="hover:bg-row-hover transition-colors align-middle"
                      >
                        <td className="py-3 px-3.5 font-mono tabular-nums text-ink-muted">
                          {idx + 1}
                        </td>

                        <td className="py-3 px-3.5">
                          <button
                            type="button"
                            onClick={() => {
                              if (!onOpenKline) return;
                              const list = buildKlineList();
                              onOpenKline(list[idx], row.market, list, idx);
                            }}
                            className={`text-left group ${
                              onOpenKline ? 'cursor-pointer' : 'cursor-default'
                            }`}
                            title={
                              onOpenKline ? '查看 K 线（支持键盘上下/左右键连续切换）' : undefined
                            }
                          >
                            <div
                              className={`font-mono font-semibold text-ink leading-tight ${
                                onOpenKline ? 'group-hover:text-brand' : ''
                              }`}
                            >
                              {row.symbol}
                            </div>
                            <div className="text-[11px] text-ink-secondary mt-0.5 leading-tight">
                              {row.name}
                            </div>
                          </button>
                          {row.other_themes.length > 0 && (
                            <div className="flex flex-wrap gap-1 mt-1">
                              {row.other_themes.map((ot) => (
                                <button
                                  key={ot.id}
                                  type="button"
                                  title={`切换至主题「${ot.name}」`}
                                  onClick={() => onSelectTheme(ot.id)}
                                  className="px-2 py-0.5 rounded-full bg-subtle hover:bg-brand-tint text-[10px] text-ink-secondary hover:text-brand cursor-pointer"
                                >
                                  +{ot.name}
                                </button>
                              ))}
                            </div>
                          )}
                        </td>

                        {isAshare && (
                          <>
                            <td className="py-3 px-3.5">
                              <StockThemeCell
                                row={{
                                  core_themes: autoConcepts,
                                  user_themes: row.other_themes.map((ot) => ot.name),
                                }}
                              />
                            </td>
                            <td className="py-3 px-3.5 text-right font-mono tabular-nums font-semibold text-ink whitespace-nowrap">
                              {lq ? lq.price.toFixed(2) : '—'}
                            </td>
                            <td
                              className={`py-3 px-3.5 text-right font-mono tabular-nums font-semibold whitespace-nowrap ${chgClass}`}
                            >
                              {lq != null ? formatPct(lq.changePct, { empty: '—' }) : '—'}
                            </td>
                            <td className="py-3 px-3.5 text-right font-mono tabular-nums text-ink-secondary whitespace-nowrap">
                              {lq ? formatAmountYuanShort(lq.amountYuan) : '—'}
                            </td>
                          </>
                        )}

                        <td className="py-3 px-3.5 text-right whitespace-nowrap">
                          <AppearanceBadge
                            stats={row.appearance_30d}
                            onClick={
                              onInspectAppearance
                                ? () =>
                                    onInspectAppearance({
                                      market: row.market,
                                      symbol: row.symbol,
                                      name: row.name,
                                    })
                                : undefined
                            }
                          />
                        </td>

                        <td className="py-3 px-3.5">
                          <input
                            type="text"
                            maxLength={60}
                            list="sub-theme-datalist"
                            value={subThemeDraft}
                            placeholder="可选..."
                            onChange={(e) =>
                              setSubThemeDrafts((prev) => ({
                                ...prev,
                                [row.id]: e.target.value,
                              }))
                            }
                            onBlur={() => {
                              if (subThemeDraft.trim() !== (row.sub_theme || '').trim()) {
                                void onUpdateStockField(row.id, {
                                  sub_theme: subThemeDraft.trim(),
                                });
                              }
                            }}
                            onKeyDown={(e) => {
                              if (e.key === 'Enter') {
                                e.currentTarget.blur();
                              }
                            }}
                            className="w-32 h-7 rounded-lg bg-transparent border border-transparent hover:border-control focus:bg-surface focus:border-brand px-2 text-xs text-ink placeholder:text-ink-muted focus:outline-none transition-colors"
                          />
                        </td>

                        {isAshare && (
                          <GenePillSelectCells
                            relevance={row.relevance}
                            character={row.character}
                            recognition={row.recognition}
                            onUpdate={(patch) => void onUpdateStockField(row.id, patch)}
                          />
                        )}

                        <td className="py-3 px-3.5 space-y-1.5">
                          <input
                            type="text"
                            maxLength={200}
                            value={logicDraft}
                            placeholder={
                              isAshare ? '点击补充一句话实锤...' : '点击补充一句话逻辑...'
                            }
                            onChange={(e) =>
                              setLogicDrafts((prev) => ({
                                ...prev,
                                [row.id]: e.target.value,
                              }))
                            }
                            onBlur={() => {
                              if (logicDraft.trim() !== (row.core_logic || '').trim()) {
                                void onUpdateStockField(row.id, {
                                  core_logic: logicDraft.trim(),
                                });
                              }
                            }}
                            onKeyDown={(e) => {
                              if (e.key === 'Enter') {
                                e.currentTarget.blur();
                              }
                            }}
                            className="w-full h-8 rounded-lg bg-transparent border border-transparent hover:border-control focus:bg-surface focus:border-brand px-2.5 text-xs text-ink placeholder:text-ink-muted focus:outline-none transition-colors"
                          />

                          {!isAshare && (hasUsTags || usExpanded) && (
                            <div className="flex flex-wrap items-center gap-1.5 pt-0.5 px-1">
                              <GeneTagSelects
                                variant="compact"
                                relevance={row.relevance || ''}
                                character={row.character || ''}
                                recognition={row.recognition || ''}
                                onRelevanceChange={(val) =>
                                  void onUpdateStockField(row.id, {
                                    relevance: val || null,
                                  })
                                }
                                onCharacterChange={(val) =>
                                  void onUpdateStockField(row.id, {
                                    character: val || null,
                                  })
                                }
                                onRecognitionChange={(val) =>
                                  void onUpdateStockField(row.id, {
                                    recognition: val || null,
                                  })
                                }
                              />
                            </div>
                          )}
                        </td>

                        <td className="py-3 px-3.5 font-mono text-[11px] tabular-nums text-ink-muted whitespace-nowrap">
                          {formatDateTime(row.updated_at)}
                        </td>

                        <td className="py-3 px-3.5 text-right whitespace-nowrap">
                          <div className="inline-flex items-center gap-1.5">
                            {onOpenKline && (
                              <button
                                type="button"
                                onClick={() => {
                                  const list = buildKlineList();
                                  onOpenKline(list[idx], row.market, list, idx);
                                }}
                                title="查看交互式 K 线"
                                aria-label={`查看 ${row.symbol} K线`}
                                className="p-1.5 rounded-lg bg-surface hover:bg-brand-tint text-ink-secondary hover:text-brand border border-control hover:border-brand-border transition-colors cursor-pointer"
                              >
                                <CandlestickChart className="w-3.5 h-3.5" />
                              </button>
                            )}
                            {isAshare && row.eastmoney_url && (
                              <a
                                href={row.eastmoney_url}
                                onClick={(e) => {
                                  e.preventDefault();
                                  void openExternalURL(row.eastmoney_url!);
                                }}
                                className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-surface hover:bg-brand-tint text-[11px] font-medium text-ink-secondary hover:text-brand border border-control hover:border-brand-border transition-colors"
                              >
                                东财K线
                                <ExternalLink className="w-3 h-3" />
                              </a>
                            )}

                            {!isAshare && !hasUsTags && (
                              <button
                                type="button"
                                title="补充基因标签"
                                onClick={() =>
                                  setExpandedUsRowTags((prev) => ({
                                    ...prev,
                                    [row.id]: !prev[row.id],
                                  }))
                                }
                                className="p-1.5 rounded-lg text-ink-muted hover:text-brand hover:bg-subtle cursor-pointer"
                              >
                                <Tag className="w-3.5 h-3.5" />
                              </button>
                            )}

                            <button
                              type="button"
                              title="从当前主题移出"
                              onClick={() => void onRemoveStock(row.id)}
                              className="p-1.5 rounded-lg text-ink-muted hover:text-crimson hover:bg-subtle cursor-pointer"
                            >
                              <Trash2 className="w-3.5 h-3.5" />
                            </button>
                          </div>
                        </td>
                      </tr>
                    );
                  })
                )}
              </tbody>
            </table>
          </div>
        </>
      )}
    </section>
  );
};
