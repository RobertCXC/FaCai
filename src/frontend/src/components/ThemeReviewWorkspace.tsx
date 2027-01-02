import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  CheckCircle2,
  Layers,
  Loader2,
  Send,
  ShieldAlert,
  X,
} from 'lucide-react';
import { api } from '../api/client';
import { useLiveQuotes } from '../hooks/useLiveQuotes';
import { usePreserveScroll } from '../hooks/usePreserveScroll';
import { normalizeAshareCode6 } from '../utils/stockCode';
import { EmptyState, ErrorBanner } from './common/StatusStates';
import { compareStockTaxonomy } from './StockThemeCell';
import { ThemeImportModal } from './ThemeImportModal';
import { ThemeQuickAddForm } from './theme/ThemeQuickAddForm';
import { ThemeSidebar } from './theme/ThemeSidebar';
import { ThemeStocksTable, type ThemeSortKey } from './theme/ThemeStocksTable';
import type { ColorScheme, LongbridgeStatus } from '../types/common';
import type { StockRow } from '../types/screener';
import type {
  CharacterType,
  RecognitionType,
  RelevanceType,
  Theme,
  ThemeMarketType,
  ThemePushLongbridgeResponse,
  ThemeStockItem,
} from '../types/theme';

const THEME_SORT_LABELS: Record<ThemeSortKey, string> = {
  taxonomy: '核心主题',
  live_price: '实时价',
  live_change_pct: '涨跌幅',
  live_amount: '成交额',
  days_30d: '30日上榜',
  sub_theme: '细分方向',
  updated_at: '更新时间',
};

interface ThemeReviewWorkspaceProps {
  isActive?: boolean;
  initialTarget?: { market: ThemeMarketType; themeId: number } | null;
  colorScheme?: ColorScheme;
  onConsumeInitialTarget?: () => void;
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

export const ThemeReviewWorkspace: React.FC<ThemeReviewWorkspaceProps> = ({
  isActive = true,
  initialTarget,
  colorScheme = 'cn',
  onConsumeInitialTarget,
  onInspectAppearance,
  onOpenKline,
}) => {
  const mainRef = useRef<HTMLElement>(null);
  usePreserveScroll(mainRef, isActive);

  const [market, setMarket] = useState<ThemeMarketType>(initialTarget?.market ?? 'ashare');
  const [includeArchived, setIncludeArchived] = useState(false);
  const [themes, setThemes] = useState<Theme[]>([]);
  const [selectedThemeId, setSelectedThemeId] = useState<number | null>(
    initialTarget?.themeId ?? null,
  );
  const [loadingThemes, setLoadingThemes] = useState(false);
  const [showImportModal, setShowImportModal] = useState(false);

  // Theme stocks & filters
  const [stocks, setStocks] = useState<ThemeStockItem[]>([]);
  const [loadingStocks, setLoadingStocks] = useState(false);
  const [searchFilter, setSearchFilter] = useState('');
  const [debouncedUsSearch, setDebouncedUsSearch] = useState('');
  const [relevanceFilter, setRelevanceFilter] = useState<RelevanceType | ''>('');
  const [characterFilter, setCharacterFilter] = useState<CharacterType | ''>('');
  const [recognitionFilter, setRecognitionFilter] = useState<RecognitionType | ''>('');
  const [sortKey, setSortKey] = useState<ThemeSortKey | null>(null);
  const [sortAsc, setSortAsc] = useState(false);
  const [sortStatusText, setSortStatusText] = useState('');

  // Longbridge status & direct push
  const [lbStatus, setLbStatus] = useState<LongbridgeStatus | null>(null);
  const [pushingLb, setPushingLb] = useState(false);
  const [pushResult, setPushResult] = useState<ThemePushLongbridgeResponse | null>(null);
  const [bannerError, setBannerError] = useState<string | null>(null);

  // A-share core concepts + live trading quotes
  const [conceptsMap, setConceptsMap] = useState<Record<string, string[]>>({});
  const conceptsLoadingRef = useRef<Set<string>>(new Set());
  const conceptsMapRef = useRef<Record<string, string[]>>(conceptsMap);
  conceptsMapRef.current = conceptsMap;
  const [refreshIntervalSec, setRefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);

  const selectedTheme = themes.find((t) => t.id === selectedThemeId) || null;

  useEffect(() => {
    if (initialTarget) {
      setMarket(initialTarget.market);
      setSelectedThemeId(initialTarget.themeId);
      onConsumeInitialTarget?.();
    }
  }, [initialTarget, onConsumeInitialTarget]);

  const loadThemes = useCallback(
    async (preferThemeId?: number | null) => {
      setLoadingThemes(true);
      try {
        const list = await api.listThemes(market, includeArchived);
        setThemes(list);
        setSelectedThemeId((prev) => {
          const targetId = preferThemeId !== undefined ? preferThemeId : prev;
          if (targetId && list.some((t) => t.id === targetId)) {
            return targetId;
          }
          return list.length > 0 ? list[0].id : null;
        });
      } catch (err: unknown) {
        setBannerError(err instanceof Error ? err.message : '加载主题列表失败');
      } finally {
        setLoadingThemes(false);
      }
    },
    [market, includeArchived],
  );

  useEffect(() => {
    void loadThemes();
    setPushResult(null);
    setSearchFilter('');
    setRelevanceFilter('');
    setCharacterFilter('');
    setRecognitionFilter('');
  }, [loadThemes]);

  useEffect(() => {
    setSortKey(null);
    setSortAsc(false);
    setSortStatusText('');
  }, [market]);

  useEffect(() => {
    if (market === 'us') {
      api
        .getLongbridgeStatus()
        .then(setLbStatus)
        .catch(() => {
          // ignore status fetch error
        });
    }
  }, [market]);

  useEffect(() => {
    if (market !== 'us') {
      setDebouncedUsSearch('');
      return;
    }
    const trimmed = searchFilter.trim();
    if (!trimmed) {
      setDebouncedUsSearch('');
      return;
    }
    const timer = window.setTimeout(() => {
      setDebouncedUsSearch(trimmed);
    }, 250);
    return () => window.clearTimeout(timer);
  }, [market, searchFilter]);

  const loadStocks = useCallback(async () => {
    if (!selectedThemeId) {
      setStocks([]);
      return;
    }
    setLoadingStocks(true);
    try {
      const rows = await api.listThemeStocks(selectedThemeId, {
        search: market === 'ashare' ? undefined : debouncedUsSearch,
        relevance: relevanceFilter,
        character: characterFilter,
        recognition: recognitionFilter,
      });
      setStocks(rows);
    } catch (err: unknown) {
      setBannerError(err instanceof Error ? err.message : '加载主题标的失败');
    } finally {
      setLoadingStocks(false);
    }
  }, [selectedThemeId, market, debouncedUsSearch, relevanceFilter, characterFilter, recognitionFilter]);

  useEffect(() => {
    void loadStocks();
  }, [loadStocks]);

  useEffect(() => {
    setPushResult(null);
  }, [selectedThemeId]);

  const stocksKey = useMemo(() => {
    if (stocks.length === 0) return '';
    return Array.from(
      new Set(stocks.map((s) => normalizeAshareCode6(s.symbol)).filter(Boolean)),
    )
      .sort()
      .join(',');
  }, [stocks]);

  const liveQuoteItems = useMemo(
    () =>
      selectedTheme?.market === 'ashare'
        ? stocks.map((s) => ({ code: normalizeAshareCode6(s.symbol) }))
        : [],
    [selectedTheme?.market, stocks],
  );

  const {
    quotes: liveQuotes,
    source: liveSource,
    updatedAt: liveUpdatedAt,
    loading: liveLoading,
    error: liveError,
    refresh: handleRefreshLiveQuotes,
  } = useLiveQuotes({
    items: liveQuoteItems,
    enabled: isActive && selectedTheme?.market === 'ashare' && stocks.length > 0,
    intervalSec: refreshIntervalSec,
    resetKey: selectedThemeId,
    autoFetchKey:
      selectedTheme?.market === 'ashare' && stocksKey
        ? `${selectedThemeId ?? ''}:${stocksKey}`
        : null,
    errorMessage: '实时成交行情获取失败',
  });

  // Fetch core concepts for newly visible A-share theme stocks.
  useEffect(() => {
    if (!isActive || market !== 'ashare' || !stocksKey) return;
    const missingCodes: string[] = [];
    for (const code6 of stocksKey.split(',')) {
      if (!code6) continue;
      if (conceptsMapRef.current[code6] === undefined && !conceptsLoadingRef.current.has(code6)) {
        missingCodes.push(code6);
      }
    }
    if (missingCodes.length === 0) return;
    missingCodes.forEach((c) => conceptsLoadingRef.current.add(c));
    let cancelled = false;
    api
      .getStockConcepts(missingCodes)
      .then((res) => {
        if (cancelled) return;
        setConceptsMap((prev) => {
          const next = { ...prev };
          for (const c of missingCodes) {
            next[c] = Array.isArray(res[c]) ? res[c] : [];
          }
          return next;
        });
      })
      .catch(() => {
        // leave uncached so user retry can re-fetch
      })
      .finally(() => {
        missingCodes.forEach((c) => conceptsLoadingRef.current.delete(c));
      });
    return () => {
      cancelled = true;
    };
  }, [isActive, market, stocksKey]);

  const displayedStocks = useMemo(() => {
    let filtered = stocks;
    if (market === 'ashare') {
      const q = searchFilter.trim().toLowerCase();
      if (q) {
        filtered = stocks.filter((row) => {
          const code6 = normalizeAshareCode6(row.symbol);
          const autoConcepts = conceptsMap[code6] || [];
          return (
            row.symbol.toLowerCase().includes(q) ||
            row.name.toLowerCase().includes(q) ||
            (row.sub_theme || '').toLowerCase().includes(q) ||
            (row.core_logic || '').toLowerCase().includes(q) ||
            row.other_themes.some((ot) => ot.name.toLowerCase().includes(q)) ||
            autoConcepts.some((c) => c.toLowerCase().includes(q))
          );
        });
      }
    }

    const activeSortKey =
      sortKey &&
      (market === 'ashare' ||
        (sortKey !== 'taxonomy' &&
          sortKey !== 'live_price' &&
          sortKey !== 'live_change_pct' &&
          sortKey !== 'live_amount'))
        ? sortKey
        : null;

    if (!activeSortKey) return filtered;

    if (activeSortKey === 'taxonomy') {
      const toTaxonomy = (row: ThemeStockItem) => {
        const code6 = normalizeAshareCode6(row.symbol);
        return {
          core_themes: code6 ? conceptsMap[code6] : undefined,
          user_themes: row.other_themes.map((ot) => ot.name),
        };
      };
      return [...filtered].sort((a, b) =>
        compareStockTaxonomy(toTaxonomy(a), toTaxonomy(b), sortAsc),
      );
    }

    if (activeSortKey === 'sub_theme') {
      return [...filtered].sort((a, b) => {
        const sa = (a.sub_theme || '').trim();
        const sb = (b.sub_theme || '').trim();
        if (!sa && !sb) return 0;
        if (!sa) return 1;
        if (!sb) return -1;
        const cmp = sa.localeCompare(sb, 'zh-CN');
        return sortAsc ? cmp : -cmp;
      });
    }

    const getSortValue = (row: ThemeStockItem, key: ThemeSortKey): number | null => {
      if (key === 'live_price' || key === 'live_change_pct' || key === 'live_amount') {
        const code6 = normalizeAshareCode6(row.symbol);
        const lq = code6 ? liveQuotes[code6] : undefined;
        if (!lq) return null;
        const val =
          key === 'live_price'
            ? lq.price
            : key === 'live_change_pct'
              ? lq.changePct
              : lq.amountYuan;
        return Number.isFinite(val) ? val : null;
      }
      if (key === 'days_30d') {
        const days = row.appearance_30d?.days_30d;
        return typeof days === 'number' && Number.isFinite(days) ? days : null;
      }
      if (key === 'updated_at') {
        const ts = Date.parse(row.updated_at);
        return Number.isFinite(ts) ? ts : null;
      }
      return null;
    };

    return [...filtered].sort((a, b) => {
      const va = getSortValue(a, activeSortKey);
      const vb = getSortValue(b, activeSortKey);
      if (va == null && vb == null) return 0;
      if (va == null) return 1;
      if (vb == null) return -1;
      const diff = va - vb;
      if (diff !== 0) return sortAsc ? diff : -diff;
      if (activeSortKey === 'days_30d') {
        const streakDiff =
          (b.appearance_30d?.streak_days ?? 0) - (a.appearance_30d?.streak_days ?? 0);
        if (streakDiff !== 0) return streakDiff;
        return (
          (b.appearance_30d?.strategy_hits_30d ?? 0) -
          (a.appearance_30d?.strategy_hits_30d ?? 0)
        );
      }
      return 0;
    });
  }, [market, stocks, searchFilter, conceptsMap, sortKey, sortAsc, liveQuotes]);

  const handleSort = (key: ThemeSortKey) => {
    const initialAsc = key === 'taxonomy' || key === 'sub_theme';
    let nextAsc = initialAsc;
    if (sortKey === key) {
      nextAsc = !sortAsc;
      setSortAsc(nextAsc);
    } else {
      setSortKey(key);
      setSortAsc(initialAsc);
    }
    const dirLabel = nextAsc ? '升序' : '降序';
    setSortStatusText(
      `已按${THEME_SORT_LABELS[key]}${dirLabel}排列，共 ${displayedStocks.length} 只标的`,
    );
  };

  const handleCreateTheme = async (name: string, description: string): Promise<boolean> => {
    setBannerError(null);
    try {
      const created = await api.createTheme({ name, market, description });
      await loadThemes(created.id);
      return true;
    } catch (err: unknown) {
      setBannerError(err instanceof Error ? err.message : '创建主题失败');
      return false;
    }
  };

  const handleSaveThemeEdit = async (
    themeId: number,
    name: string,
    description: string,
  ): Promise<boolean> => {
    setBannerError(null);
    try {
      await api.updateTheme(themeId, { name, description });
      await loadThemes(themeId);
      return true;
    } catch (err: unknown) {
      setBannerError(err instanceof Error ? err.message : '更新主题失败');
      return false;
    }
  };

  const handleToggleArchive = async (theme: Theme) => {
    setBannerError(null);
    try {
      await api.updateTheme(theme.id, { is_archived: !theme.is_archived });
      await loadThemes();
    } catch (err: unknown) {
      setBannerError(err instanceof Error ? err.message : '切换归档状态失败');
    }
  };

  const handleDeleteTheme = async (themeId: number) => {
    setBannerError(null);
    try {
      await api.deleteTheme(themeId);
      await loadThemes();
    } catch (err: unknown) {
      setBannerError(err instanceof Error ? err.message : '删除主题失败');
    }
  };

  const handleUpdateStockField = async (
    linkId: number,
    patch: {
      sub_theme?: string;
      relevance?: RelevanceType | null;
      character?: CharacterType | null;
      recognition?: RecognitionType | null;
      core_logic?: string;
    },
  ) => {
    if (!selectedThemeId) return;
    setBannerError(null);
    try {
      const updated = await api.updateThemeStock(selectedThemeId, linkId, patch);
      setStocks((prev) => prev.map((row) => (row.id === linkId ? updated : row)));
    } catch (err: unknown) {
      setBannerError(err instanceof Error ? err.message : '更新标的信息失败');
    }
  };

  const handleRemoveStock = async (linkId: number) => {
    if (!selectedThemeId) return;
    setBannerError(null);
    try {
      await api.deleteThemeStock(selectedThemeId, linkId);
      await Promise.all([loadStocks(), loadThemes(selectedThemeId)]);
    } catch (err: unknown) {
      setBannerError(err instanceof Error ? err.message : '移出标的失败');
    }
  };

  const handlePushLongbridge = async () => {
    if (!selectedTheme || selectedTheme.market !== 'us') return;
    setPushingLb(true);
    setBannerError(null);
    setPushResult(null);
    try {
      const res = await api.pushThemeToLongbridge(selectedTheme.id);
      setPushResult(res);
    } catch (err: unknown) {
      setBannerError(err instanceof Error ? err.message : '推送长桥失败');
    } finally {
      setPushingLb(false);
    }
  };

  const subThemeOptions = useMemo(
    () =>
      Array.from(new Set(stocks.map((s) => (s.sub_theme || '').trim()).filter(Boolean))).sort(
        (a, b) => a.localeCompare(b, 'zh-CN'),
      ),
    [stocks],
  );

  return (
    <div className="flex-1 flex overflow-hidden">
      <ThemeSidebar
        isActive={isActive}
        market={market}
        onMarketChange={setMarket}
        includeArchived={includeArchived}
        onIncludeArchivedChange={setIncludeArchived}
        themes={themes}
        selectedThemeId={selectedThemeId}
        loadingThemes={loadingThemes}
        onSelectTheme={setSelectedThemeId}
        onCreateTheme={handleCreateTheme}
        onSaveThemeEdit={handleSaveThemeEdit}
        onToggleArchive={handleToggleArchive}
        onDeleteTheme={handleDeleteTheme}
        onOpenImport={() => setShowImportModal(true)}
      />

      <main ref={mainRef} className="flex-1 overflow-y-auto">
        <div className="max-w-[1480px] mx-auto p-4 lg:p-5 space-y-4">
          {bannerError && (
            <ErrorBanner message={bannerError} onDismiss={() => setBannerError(null)} />
          )}

          {!selectedTheme ? (
            <EmptyState
              icon={<Layers className="w-7 h-7 text-brand mx-auto" />}
              title={`请选择或创建一个${market === 'ashare' ? ' A 股' : '美股'}细分主题`}
              description={
                market === 'ashare'
                  ? '沉淀每个 A 股题材的核心正宗标的、股性与历史辨识度，盘中一键直达东方财富看盘。'
                  : '归类美股细分赛道，复盘时点击「推送到长桥」即可一键覆盖写入【动态复盘】分组。'
              }
            />
          ) : (
            <>
              {/* Theme Header */}
              <section className="rounded-xl bg-surface px-5 py-4 shadow-card flex flex-wrap items-center justify-between gap-4">
                <div className="space-y-1">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="text-[11px] font-mono font-semibold px-2 py-0.5 rounded-full bg-subtle text-ink-secondary">
                      {selectedTheme.market === 'ashare' ? 'A股' : '美股'}
                    </span>
                    <h2 className="text-base font-semibold text-ink">{selectedTheme.name}</h2>
                    <span className="text-xs font-mono tabular-nums text-ink-muted">
                      ({selectedTheme.stock_count} 只标的)
                    </span>
                    {selectedTheme.is_archived && (
                      <span className="text-[11px] px-2.5 py-0.5 rounded-full bg-subtle text-ink-muted">
                        已归档
                      </span>
                    )}
                  </div>
                  {selectedTheme.description && (
                    <p className="text-xs text-ink-secondary">{selectedTheme.description}</p>
                  )}
                </div>

                {selectedTheme.market === 'us' && (
                  <div className="flex items-center gap-2.5 flex-wrap">
                    {lbStatus && (
                      <span
                        title={lbStatus.message}
                        className="inline-flex items-center gap-1.5 text-[11px] px-3 py-1 rounded-full bg-subtle text-ink-secondary"
                      >
                        <span
                          className={`w-1.5 h-1.5 rounded-full ${
                            lbStatus.configured ? 'bg-[#10B981]' : 'bg-[#F59E0B]'
                          }`}
                        />
                        {lbStatus.configured ? '长桥已就绪 · 目标组【动态复盘】' : '长桥未就绪'}
                      </span>
                    )}

                    <button
                      type="button"
                      disabled={pushingLb || (lbStatus !== null && !lbStatus.configured)}
                      onClick={() => void handlePushLongbridge()}
                      className="inline-flex items-center gap-1.5 h-8 px-3.5 rounded-lg text-xs font-semibold bg-brand hover:bg-brand-hover text-white transition-colors cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed"
                    >
                      {pushingLb ? (
                        <Loader2 className="w-3.5 h-3.5 animate-spin" />
                      ) : (
                        <Send className="w-3.5 h-3.5" />
                      )}
                      推送到长桥【动态复盘】
                    </button>
                  </div>
                )}
              </section>

              {/* Longbridge Push Result Banner */}
              {pushResult && (
                <div
                  className={`rounded-xl px-4 py-3 text-xs space-y-2 shadow-card ${
                    pushResult.failed_count === 0
                      ? 'bg-emerald-bg text-ink'
                      : pushResult.success_count > 0
                        ? 'bg-ochre-bg text-ink'
                        : 'bg-crimson-bg text-crimson'
                  }`}
                >
                  <div className="flex items-center justify-between gap-3">
                    <div className="flex items-center gap-2 font-semibold">
                      {pushResult.failed_count === 0 ? (
                        <CheckCircle2 className="w-4 h-4 text-emerald shrink-0" />
                      ) : (
                        <ShieldAlert className="w-4 h-4 text-ochre shrink-0" />
                      )}
                      <span>{pushResult.message}</span>
                    </div>
                    <button
                      type="button"
                      onClick={() => setPushResult(null)}
                      className="p-0.5 text-ink-muted hover:text-ink cursor-pointer"
                    >
                      <X className="w-4 h-4" />
                    </button>
                  </div>

                  {pushResult.succeeded_symbols.length > 0 && (
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="text-[11px] text-ink-secondary">
                        成功 ({pushResult.success_count})：
                      </span>
                      {pushResult.succeeded_symbols.map((sym) => (
                        <span
                          key={sym}
                          className="px-2 py-0.5 rounded-md bg-surface font-mono text-[11px] text-ink"
                        >
                          {sym}
                        </span>
                      ))}
                    </div>
                  )}

                  {pushResult.failed_symbols.length > 0 && (
                    <div className="space-y-1">
                      <span className="text-[11px] text-crimson font-semibold">
                        失败代码 ({pushResult.failed_count})：
                      </span>
                      <div className="flex flex-wrap gap-2">
                        {pushResult.failed_symbols.map((f) => (
                          <span
                            key={f.symbol}
                            className="px-2 py-0.5 rounded-md bg-surface text-[11px] font-mono text-crimson"
                          >
                            {f.symbol} ({f.reason})
                          </span>
                        ))}
                      </div>
                    </div>
                  )}
                </div>
              )}

              <ThemeQuickAddForm
                market={selectedTheme.market}
                themeId={selectedTheme.id}
                subThemeOptions={subThemeOptions}
                onClearBannerError={() => setBannerError(null)}
                onAdded={async () => {
                  await Promise.all([loadStocks(), loadThemes(selectedTheme.id)]);
                }}
              />

              <ThemeStocksTable
                theme={selectedTheme}
                stocks={stocks}
                displayedStocks={displayedStocks}
                loadingStocks={loadingStocks}
                colorScheme={colorScheme}
                conceptsMap={conceptsMap}
                liveQuotes={liveQuotes}
                liveLoading={liveLoading}
                liveError={liveError}
                liveSource={liveSource}
                liveUpdatedAt={liveUpdatedAt}
                refreshIntervalSec={refreshIntervalSec}
                onRefreshIntervalChange={setRefreshIntervalSec}
                onRefreshLiveQuotes={() => void handleRefreshLiveQuotes()}
                searchFilter={searchFilter}
                onSearchFilterChange={setSearchFilter}
                relevanceFilter={relevanceFilter}
                onRelevanceFilterChange={setRelevanceFilter}
                characterFilter={characterFilter}
                onCharacterFilterChange={setCharacterFilter}
                recognitionFilter={recognitionFilter}
                onRecognitionFilterChange={setRecognitionFilter}
                onResetFilters={() => {
                  setSearchFilter('');
                  setRelevanceFilter('');
                  setCharacterFilter('');
                  setRecognitionFilter('');
                }}
                sortKey={sortKey}
                sortAsc={sortAsc}
                sortStatusText={sortStatusText}
                onSort={handleSort}
                onSelectTheme={setSelectedThemeId}
                onUpdateStockField={handleUpdateStockField}
                onRemoveStock={handleRemoveStock}
                onInspectAppearance={onInspectAppearance}
                onOpenKline={onOpenKline}
              />
            </>
          )}
        </div>
      </main>

      {showImportModal && (
        <ThemeImportModal
          initialMarket={market}
          onClose={() => setShowImportModal(false)}
          onImported={async (importedMarket, targetThemeId) => {
            if (importedMarket !== market) {
              setMarket(importedMarket);
              if (targetThemeId) setSelectedThemeId(targetThemeId);
            } else {
              await loadThemes(targetThemeId ?? undefined);
              if (targetThemeId && targetThemeId === selectedThemeId) {
                await loadStocks();
              }
            }
          }}
        />
      )}
    </div>
  );
};
