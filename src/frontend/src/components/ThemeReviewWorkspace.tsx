import React, { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  Archive,
  ArchiveRestore,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  CandlestickChart,
  CheckCircle2,
  ExternalLink,
  FolderPlus,
  Layers,
  Loader2,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  Send,
  ShieldAlert,
  Table2,
  Tag,
  Trash2,
  Upload,
  X,
} from 'lucide-react';
import { api, openExternalURL } from '../api/client';
import {
  CHARACTER_BADGE_CLASSES,
  RECOGNITION_BADGE_CLASSES,
  RELEVANCE_BADGE_CLASSES,
} from '../styles/tokens';
import { getPriceChangeTextClass } from '../utils/colorScheme';
import { formatAmountYuanShort, formatDateTime, formatPct } from '../utils/format';
import { fetchLiveQuotes, type LiveQuote } from '../utils/liveQuotes';
import { normalizeAshareCode6, toAshareTxSymbol } from '../utils/stockCode';
import { AppearanceBadge } from './AppearanceBadge';
import { StockThemeCell } from './StockThemeCell';
import { ThemeImportModal } from './ThemeImportModal';
import { ThemeMindMap } from './ThemeMindMap';
import {
  CHARACTER_OPTIONS,
  RECOGNITION_OPTIONS,
  RELEVANCE_OPTIONS,
  type CharacterType,
  type ColorScheme,
  type LongbridgeStatus,
  type RecognitionType,
  type RelevanceType,
  type StockLookupResponse,
  type StockRow,
  type Theme,
  type ThemeMarketType,
  type ThemePushLongbridgeResponse,
  type ThemeStockItem,
} from '../types/screener';

type ThemeSortKey =
  | 'live_price'
  | 'live_change_pct'
  | 'live_amount'
  | 'days_30d'
  | 'updated_at';

const THEME_SORT_LABELS: Record<ThemeSortKey, string> = {
  live_price: '实时价',
  live_change_pct: '涨跌幅',
  live_amount: '成交额',
  days_30d: '30日上榜',
  updated_at: '更新时间',
};

interface ThemeReviewWorkspaceProps {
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
  initialTarget,
  colorScheme = 'cn',
  onConsumeInitialTarget,
  onInspectAppearance,
  onOpenKline,
}) => {
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  const [market, setMarket] = useState<ThemeMarketType>(initialTarget?.market ?? 'ashare');
  const [includeArchived, setIncludeArchived] = useState(false);
  const [themes, setThemes] = useState<Theme[]>([]);
  const [selectedThemeId, setSelectedThemeId] = useState<number | null>(
    initialTarget?.themeId ?? null,
  );
  const [loadingThemes, setLoadingThemes] = useState(false);

  // Theme creation / edit / delete states
  const [showCreateForm, setShowCreateForm] = useState(false);
  const [newThemeName, setNewThemeName] = useState('');
  const [newThemeDesc, setNewThemeDesc] = useState('');
  const [creatingTheme, setCreatingTheme] = useState(false);

  const [editingThemeId, setEditingThemeId] = useState<number | null>(null);
  const [editThemeName, setEditThemeName] = useState('');
  const [editThemeDesc, setEditThemeDesc] = useState('');
  const [confirmDeleteThemeId, setConfirmDeleteThemeId] = useState<number | null>(null);
  const [showImportModal, setShowImportModal] = useState(false);
  const [viewMode, setViewMode] = useState<'table' | 'mindmap'>('table');

  // Theme stocks & filters
  const [stocks, setStocks] = useState<ThemeStockItem[]>([]);
  const [loadingStocks, setLoadingStocks] = useState(false);
  const [searchFilter, setSearchFilter] = useState('');
  const [relevanceFilter, setRelevanceFilter] = useState<RelevanceType | ''>('');
  const [characterFilter, setCharacterFilter] = useState<CharacterType | ''>('');
  const [recognitionFilter, setRecognitionFilter] = useState<RecognitionType | ''>('');
  const [sortKey, setSortKey] = useState<ThemeSortKey | null>(null);
  const [sortAsc, setSortAsc] = useState(false);
  const [sortStatusText, setSortStatusText] = useState('');
  const tableCaptionId = useId();

  // Quick-add form
  const [symbolInput, setSymbolInput] = useState('');
  const [lookupResult, setLookupResult] = useState<StockLookupResponse | null>(null);
  const [lookupError, setLookupError] = useState<string | null>(null);
  const [lookingUp, setLookingUp] = useState(false);
  const lookupSeqRef = React.useRef(0);
  const [addRelevance, setAddRelevance] = useState<RelevanceType | ''>('');
  const [addCharacter, setAddCharacter] = useState<CharacterType | ''>('');
  const [addRecognition, setAddRecognition] = useState<RecognitionType | ''>('');
  const [addSubTheme, setAddSubTheme] = useState('');
  const [addLogic, setAddLogic] = useState('');
  const [showUsExtraTags, setShowUsExtraTags] = useState(false);
  const [addingStock, setAddingStock] = useState(false);

  // Inline logic & sub-theme edits keyed by link id
  const [logicDrafts, setLogicDrafts] = useState<Record<number, string>>({});
  const [subThemeDrafts, setSubThemeDrafts] = useState<Record<number, string>>({});
  const [expandedUsRowTags, setExpandedUsRowTags] = useState<Record<number, boolean>>({});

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
  const stocksRef = useRef<ThemeStockItem[]>(stocks);
  stocksRef.current = stocks;
  const [liveQuotes, setLiveQuotes] = useState<Record<string, LiveQuote>>({});
  const [liveLoading, setLiveLoading] = useState(false);
  const [liveError, setLiveError] = useState<string | null>(null);
  const [liveUpdatedAt, setLiveUpdatedAt] = useState<string | null>(null);
  const [liveSource, setLiveSource] = useState<string | null>(null);
  const [refreshIntervalSec, setRefreshIntervalSec] = useState<0 | 10 | 30 | 60>(0);
  const liveReqRef = useRef<{ id: number; controller: AbortController | null; inFlight: boolean }>({
    id: 0,
    controller: null,
    inFlight: false,
  });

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
    loadThemes();
    setPushResult(null);
    setSymbolInput('');
    setLookupResult(null);
    setLookupError(null);
    setAddRelevance('');
    setAddCharacter('');
    setAddRecognition('');
    setAddSubTheme('');
    setAddLogic('');
    setShowUsExtraTags(false);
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

  const loadStocks = useCallback(async () => {
    if (!selectedThemeId) {
      setStocks([]);
      return;
    }
    setLoadingStocks(true);
    try {
      const rows = await api.listThemeStocks(selectedThemeId, {
        search: market === 'ashare' ? undefined : searchFilter,
        relevance: relevanceFilter,
        character: characterFilter,
        recognition: recognitionFilter,
      });
      setStocks(rows);
      setLogicDrafts(Object.fromEntries(rows.map((r) => [r.id, r.core_logic || ''])));
      setSubThemeDrafts(Object.fromEntries(rows.map((r) => [r.id, r.sub_theme || ''])));
    } catch (err: unknown) {
      setBannerError(err instanceof Error ? err.message : '加载主题标的失败');
    } finally {
      setLoadingStocks(false);
    }
  }, [selectedThemeId, market, searchFilter, relevanceFilter, characterFilter, recognitionFilter]);

  useEffect(() => {
    loadStocks();
  }, [loadStocks]);

  useEffect(() => {
    setPushResult(null);
    setLookupResult(null);
    setLookupError(null);
    setSymbolInput('');
    setAddLogic('');
  }, [selectedThemeId]);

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
        (sortKey !== 'live_price' &&
          sortKey !== 'live_change_pct' &&
          sortKey !== 'live_amount'))
        ? sortKey
        : null;

    if (!activeSortKey) return filtered;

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
    let nextAsc = false;
    if (sortKey === key) {
      nextAsc = !sortAsc;
      setSortAsc(nextAsc);
    } else {
      setSortKey(key);
      setSortAsc(false);
    }
    const dirLabel = nextAsc ? '升序' : '降序';
    setSortStatusText(
      `已按${THEME_SORT_LABELS[key]}${dirLabel}排列，共 ${displayedStocks.length} 只标的`,
    );
  };

  const getAriaSort = (key: ThemeSortKey): 'ascending' | 'descending' | undefined => {
    if (sortKey !== key) return undefined;
    return sortAsc ? 'ascending' : 'descending';
  };

  const renderSortIcon = (key: ThemeSortKey) => {
    if (sortKey !== key) {
      return <ArrowUpDown aria-hidden="true" className="w-3 h-3 text-ink-muted/60 shrink-0" />;
    }
    return sortAsc ? (
      <ArrowUp aria-hidden="true" className="w-3 h-3 text-brand shrink-0" />
    ) : (
      <ArrowDown aria-hidden="true" className="w-3 h-3 text-brand shrink-0" />
    );
  };

  const stocksKey = useMemo(() => {
    if (stocks.length === 0) return '';
    return Array.from(
      new Set(stocks.map((s) => normalizeAshareCode6(s.symbol)).filter(Boolean)),
    )
      .sort()
      .join(',');
  }, [stocks]);

  // Fetch core concepts for newly visible A-share theme stocks.
  useEffect(() => {
    if (market !== 'ashare' || !stocksKey) return;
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
  }, [market, stocksKey]);

  const handleRefreshLiveQuotes = useCallback(
    async (opts?: { skipIfInFlight?: boolean }) => {
      const curStocks = stocksRef.current;
      if (selectedTheme?.market !== 'ashare' || curStocks.length === 0) return;
      if (opts?.skipIfInFlight && liveReqRef.current.inFlight) return;

      liveReqRef.current.controller?.abort();
      const controller = new AbortController();
      const reqId = liveReqRef.current.id + 1;
      liveReqRef.current = { id: reqId, controller, inFlight: true };
      setLiveLoading(true);
      setLiveError(null);

      try {
        const queryItems = curStocks.map((s) => {
          const code6 = normalizeAshareCode6(s.symbol);
          return { code: code6, tx_symbol: toAshareTxSymbol(code6) };
        });
        const { quotes, source } = await fetchLiveQuotes(queryItems, true, {
          signal: controller.signal,
        });
        if (liveReqRef.current.id !== reqId) return;
        setLiveQuotes(quotes);
        setLiveSource(source);
        setLiveUpdatedAt(new Date().toLocaleTimeString('zh-CN', { hour12: false }));
      } catch (err: unknown) {
        if (
          liveReqRef.current.id !== reqId ||
          controller.signal.aborted ||
          (err instanceof DOMException && err.name === 'AbortError')
        ) {
          return;
        }
        setLiveError(err instanceof Error ? err.message : '实时成交行情获取失败');
      } finally {
        if (liveReqRef.current.id === reqId) {
          liveReqRef.current.inFlight = false;
          setLiveLoading(false);
        }
      }
    },
    [selectedTheme?.market],
  );

  useEffect(() => {
    liveReqRef.current.controller?.abort();
    liveReqRef.current.inFlight = false;
    setLiveQuotes({});
    setLiveError(null);
    setLiveUpdatedAt(null);
    setLiveSource(null);
    if (selectedTheme?.market === 'ashare' && stocksKey) {
      void handleRefreshLiveQuotes();
    }
    return () => {
      liveReqRef.current.controller?.abort();
      liveReqRef.current.inFlight = false;
    };
  }, [selectedThemeId, selectedTheme?.market, stocksKey, handleRefreshLiveQuotes]);

  useEffect(() => {
    if (refreshIntervalSec <= 0 || selectedTheme?.market !== 'ashare' || !stocksKey) {
      return;
    }
    const timer = window.setInterval(() => {
      if (document.hidden) return;
      void handleRefreshLiveQuotes({ skipIfInFlight: true });
    }, refreshIntervalSec * 1000);
    return () => window.clearInterval(timer);
  }, [refreshIntervalSec, selectedTheme?.market, stocksKey, handleRefreshLiveQuotes]);

  const handleCreateTheme = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newThemeName.trim()) return;
    setCreatingTheme(true);
    setBannerError(null);
    try {
      const created = await api.createTheme({
        name: newThemeName.trim(),
        market,
        description: newThemeDesc.trim(),
      });
      setNewThemeName('');
      setNewThemeDesc('');
      setShowCreateForm(false);
      await loadThemes(created.id);
    } catch (err: unknown) {
      setBannerError(err instanceof Error ? err.message : '创建主题失败');
    } finally {
      setCreatingTheme(false);
    }
  };

  const handleSaveThemeEdit = async (themeId: number) => {
    if (!editThemeName.trim()) return;
    setBannerError(null);
    try {
      await api.updateTheme(themeId, {
        name: editThemeName.trim(),
        description: editThemeDesc.trim(),
      });
      setEditingThemeId(null);
      await loadThemes(themeId);
    } catch (err: unknown) {
      setBannerError(err instanceof Error ? err.message : '更新主题失败');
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
      setConfirmDeleteThemeId(null);
      await loadThemes();
    } catch (err: unknown) {
      setBannerError(err instanceof Error ? err.message : '删除主题失败');
    }
  };

  const handleLookupSymbol = async (raw: string) => {
    const trimmed = raw.trim();
    const seq = ++lookupSeqRef.current;
    if (!trimmed) {
      setLookupResult(null);
      setLookupError(null);
      return;
    }
    setLookingUp(true);
    setLookupError(null);
    try {
      const res = await api.lookupStock(trimmed, market);
      if (seq === lookupSeqRef.current) {
        setLookupResult(res);
      }
    } catch (err: unknown) {
      if (seq === lookupSeqRef.current) {
        setLookupResult(null);
        setLookupError(err instanceof Error ? err.message : '行情校验失败');
      }
    } finally {
      if (seq === lookupSeqRef.current) {
        setLookingUp(false);
      }
    }
  };

  const handleAddStock = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedThemeId || !symbolInput.trim()) return;
    lookupSeqRef.current += 1;
    setLookingUp(false);
    setAddingStock(true);
    setBannerError(null);
    setLookupError(null);
    try {
      await api.addThemeStock(selectedThemeId, {
        symbol: symbolInput.trim(),
        sub_theme: addSubTheme.trim(),
        relevance: addRelevance || null,
        character: addCharacter || null,
        recognition: addRecognition || null,
        core_logic: addLogic.trim(),
      });
      lookupSeqRef.current += 1;
      setSymbolInput('');
      setLookupResult(null);
      setAddSubTheme('');
      setAddRelevance('');
      setAddCharacter('');
      setAddRecognition('');
      setAddLogic('');
      await Promise.all([loadStocks(), loadThemes(selectedThemeId)]);
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : '添加标的失败';
      setLookupError(msg);
    } finally {
      setAddingStock(false);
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
      setLogicDrafts((prev) => ({ ...prev, [linkId]: updated.core_logic || '' }));
      setSubThemeDrafts((prev) => ({ ...prev, [linkId]: updated.sub_theme || '' }));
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

  const hasActiveFilters = Boolean(
    searchFilter.trim() || relevanceFilter || characterFilter || recognitionFilter,
  );

  const subThemeOptions = Array.from(
    new Set(stocks.map((s) => (s.sub_theme || '').trim()).filter(Boolean)),
  ).sort((a, b) => a.localeCompare(b, 'zh-CN'));

  return (
    <div className="flex-1 flex overflow-hidden">
      {/* Left Theme Sidebar */}
      {sidebarCollapsed ? (
        <aside className="w-11 shrink-0 border-r border-hairline bg-surface flex flex-col items-center py-3 gap-3">
          <button
            type="button"
            onClick={() => setSidebarCollapsed(false)}
            title="展开主题清单"
            aria-label="展开主题清单"
            className="p-1.5 rounded-lg text-ink-secondary hover:text-ink hover:bg-subtle transition-colors cursor-pointer"
          >
            <PanelLeftOpen className="w-4 h-4" />
          </button>
          <span className="text-[11px] font-mono tabular-nums text-ink-muted">
            {themes.length}
          </span>
        </aside>
      ) : (
        <aside className="w-64 shrink-0 border-r border-hairline bg-surface flex flex-col h-full">
          {/* Market Switcher & Collapse Header */}
          <div className="p-3 border-b border-hairline space-y-2.5 shrink-0">
            <div className="flex items-center justify-between gap-2">
              <div
                className="flex-1 grid grid-cols-2 rounded-lg bg-subtle p-1"
                role="group"
                aria-label="切换题材市场"
              >
                <button
                  type="button"
                  onClick={() => setMarket('ashare')}
                  className={`py-1 rounded-md text-xs transition-all cursor-pointer ${
                    market === 'ashare'
                      ? 'bg-surface text-brand font-semibold shadow-xs'
                      : 'text-ink-secondary hover:text-ink font-medium'
                  }`}
                >
                  A 股题材
                </button>
                <button
                  type="button"
                  onClick={() => setMarket('us')}
                  className={`py-1 rounded-md text-xs transition-all cursor-pointer ${
                    market === 'us'
                      ? 'bg-surface text-brand font-semibold shadow-xs'
                      : 'text-ink-secondary hover:text-ink font-medium'
                  }`}
                >
                  美股赛道
                </button>
              </div>

              <button
                type="button"
                onClick={() => setSidebarCollapsed(true)}
                title="收起主题清单"
                aria-label="收起主题清单"
                className="p-1.5 rounded-lg text-ink-muted hover:text-ink hover:bg-subtle transition-colors cursor-pointer"
              >
                <PanelLeftClose className="w-3.5 h-3.5" />
              </button>
            </div>

            <button
              type="button"
              onClick={() => setShowCreateForm((v) => !v)}
              className="w-full inline-flex items-center justify-center gap-1.5 h-8 px-3 rounded-lg text-xs font-semibold bg-brand hover:bg-brand-hover text-white transition-colors cursor-pointer"
            >
              <FolderPlus className="w-3.5 h-3.5" />
              新建{market === 'ashare' ? ' A 股' : '美股'}主题
            </button>

            <button
              type="button"
              onClick={() => setShowImportModal(true)}
              className="w-full inline-flex items-center justify-center gap-1.5 h-8 px-3 rounded-lg text-xs font-medium bg-surface hover:bg-row-hover text-ink-secondary hover:text-ink border border-control transition-colors cursor-pointer"
            >
              <Upload className="w-3.5 h-3.5" />
              标准格式导入（AI）
            </button>

            {showCreateForm && (
              <form
                onSubmit={handleCreateTheme}
                className="rounded-lg bg-canvas p-2.5 space-y-2"
              >
                <input
                  type="text"
                  placeholder={market === 'ashare' ? '主题名称（如：稳定币）' : '主题名称（如：量子计算）'}
                  value={newThemeName}
                  onChange={(e) => setNewThemeName(e.target.value)}
                  autoFocus
                  className="h-8 w-full rounded-lg bg-surface border border-control px-2.5 text-xs text-ink placeholder:text-ink-muted focus:border-brand focus:outline-none"
                />
                <input
                  type="text"
                  placeholder="简要说明（可选）"
                  value={newThemeDesc}
                  onChange={(e) => setNewThemeDesc(e.target.value)}
                  className="h-8 w-full rounded-lg bg-surface border border-control px-2.5 text-xs text-ink placeholder:text-ink-muted focus:border-brand focus:outline-none"
                />
                <div className="flex items-center justify-end gap-1.5">
                  <button
                    type="button"
                    onClick={() => setShowCreateForm(false)}
                    className="px-2 py-1 rounded-lg text-[11px] text-ink-secondary hover:text-ink cursor-pointer"
                  >
                    取消
                  </button>
                  <button
                    type="submit"
                    disabled={creatingTheme || !newThemeName.trim()}
                    className="px-2.5 py-1 rounded-lg bg-brand hover:bg-brand-hover text-[11px] font-semibold text-white disabled:opacity-40 cursor-pointer"
                  >
                    {creatingTheme ? '创建中...' : '创建'}
                  </button>
                </div>
              </form>
            )}
          </div>

          {/* Theme List (rounded items without harsh dividers) */}
          <div className="flex-1 overflow-y-auto p-2.5 space-y-1.5">
            {loadingThemes && themes.length === 0 ? (
              <div className="py-10 flex justify-center text-ink-muted">
                <Loader2 className="w-4 h-4 animate-spin" />
              </div>
            ) : themes.length === 0 ? (
              <div className="text-center py-10 px-4 text-xs text-ink-muted leading-relaxed">
                暂无{market === 'ashare' ? ' A 股' : '美股'}主题，点击上方按钮创建一个细分赛道。
              </div>
            ) : (
              themes.map((t) => {
                const active = t.id === selectedThemeId;
                const isEditing = editingThemeId === t.id;
                const isConfirmDelete = confirmDeleteThemeId === t.id;

                if (isEditing) {
                  return (
                    <div key={t.id} className="rounded-lg bg-brand-tint p-2.5 space-y-2">
                      <input
                        type="text"
                        value={editThemeName}
                        onChange={(e) => setEditThemeName(e.target.value)}
                        className="h-8 w-full rounded-lg bg-surface border border-control px-2.5 text-xs text-ink focus:border-brand focus:outline-none"
                      />
                      <input
                        type="text"
                        placeholder="主题说明（可选）"
                        value={editThemeDesc}
                        onChange={(e) => setEditThemeDesc(e.target.value)}
                        className="h-8 w-full rounded-lg bg-surface border border-control px-2.5 text-xs text-ink focus:border-brand focus:outline-none"
                      />
                      <div className="flex justify-end gap-1.5">
                        <button
                          type="button"
                          onClick={() => setEditingThemeId(null)}
                          className="px-2 py-1 rounded-lg text-[11px] text-ink-secondary hover:text-ink cursor-pointer"
                        >
                          取消
                        </button>
                        <button
                          type="button"
                          onClick={() => handleSaveThemeEdit(t.id)}
                          className="px-2.5 py-1 rounded-lg bg-brand hover:bg-brand-hover text-[11px] font-medium text-white cursor-pointer"
                        >
                          保存
                        </button>
                      </div>
                    </div>
                  );
                }

                return (
                  <div
                    key={t.id}
                    onClick={() => {
                      setSelectedThemeId(t.id);
                      setConfirmDeleteThemeId(null);
                    }}
                    className={`group relative rounded-lg px-3 py-2.5 cursor-pointer transition-colors overflow-hidden ${
                      active ? 'bg-brand-tint' : 'bg-transparent hover:bg-row-hover'
                    } ${t.is_archived ? 'opacity-65' : ''}`}
                  >
                    {active && (
                      <span
                        className="absolute left-0 top-1.5 bottom-1.5 w-[3px] rounded-r bg-brand"
                        aria-hidden="true"
                      />
                    )}

                    <div className="flex items-center justify-between gap-2">
                      <div className="flex items-center gap-1.5 min-w-0">
                        <span
                          className={`text-xs truncate ${
                            active ? 'font-semibold text-ink' : 'font-medium text-ink'
                          }`}
                        >
                          {t.name}
                        </span>
                        {t.is_archived && (
                          <span className="text-[10px] px-1.5 py-0.5 rounded-full bg-subtle text-ink-muted shrink-0">
                            已归档
                          </span>
                        )}
                      </div>
                      <span
                        className={`text-[11px] font-mono tabular-nums px-1.5 py-0.5 rounded-md shrink-0 ${
                          active
                            ? 'bg-white/80 text-brand font-semibold'
                            : 'bg-subtle text-ink-secondary'
                        }`}
                      >
                        {t.stock_count}
                      </span>
                    </div>

                    {t.description && (
                      <p className="text-[11px] text-ink-secondary truncate mt-1">{t.description}</p>
                    )}

                    {/* Row Actions */}
                    <div
                      className={`mt-2 pt-1.5 flex items-center justify-end gap-1 ${
                        active || isConfirmDelete
                          ? 'opacity-100'
                          : 'opacity-0 group-hover:opacity-100'
                      } transition-opacity`}
                      onClick={(e) => e.stopPropagation()}
                    >
                      {isConfirmDelete ? (
                        <>
                          <span className="text-[10px] text-crimson font-medium mr-auto">
                            确认删除？
                          </span>
                          <button
                            type="button"
                            onClick={() => handleDeleteTheme(t.id)}
                            className="px-2 py-0.5 rounded-md bg-crimson hover:opacity-90 text-[10px] font-medium text-white cursor-pointer"
                          >
                            确定
                          </button>
                          <button
                            type="button"
                            onClick={() => setConfirmDeleteThemeId(null)}
                            className="px-2 py-0.5 rounded-md bg-surface border border-control text-[10px] text-ink-secondary cursor-pointer"
                          >
                            取消
                          </button>
                        </>
                      ) : (
                        <>
                          <button
                            type="button"
                            title="重命名 / 编辑说明"
                            onClick={() => {
                              setEditingThemeId(t.id);
                              setEditThemeName(t.name);
                              setEditThemeDesc(t.description);
                            }}
                            className="p-1 rounded-md text-ink-muted hover:text-ink hover:bg-white/80 cursor-pointer"
                          >
                            <Pencil className="w-3 h-3" />
                          </button>
                          <button
                            type="button"
                            title={t.is_archived ? '取消归档' : '归档主题'}
                            onClick={() => handleToggleArchive(t)}
                            className="p-1 rounded-md text-ink-muted hover:text-ochre hover:bg-white/80 cursor-pointer"
                          >
                            {t.is_archived ? (
                              <ArchiveRestore className="w-3 h-3" />
                            ) : (
                              <Archive className="w-3 h-3" />
                            )}
                          </button>
                          <button
                            type="button"
                            title="删除主题"
                            onClick={() => setConfirmDeleteThemeId(t.id)}
                            className="p-1 rounded-md text-ink-muted hover:text-crimson hover:bg-white/80 cursor-pointer"
                          >
                            <Trash2 className="w-3 h-3" />
                          </button>
                        </>
                      )}
                    </div>
                  </div>
                );
              })
            )}
          </div>

          {/* Footer Archive Toggle */}
          <div className="px-3.5 py-2.5 border-t border-hairline bg-surface shrink-0">
            <label className="inline-flex items-center gap-2 text-xs text-ink-secondary cursor-pointer">
              <input
                type="checkbox"
                checked={includeArchived}
                onChange={(e) => setIncludeArchived(e.target.checked)}
                className="rounded border-control accent-brand cursor-pointer"
              />
              显示已归档主题
            </label>
          </div>
        </aside>
      )}

      {/* Main Content */}
      <main className="flex-1 overflow-y-auto">
        <div className="max-w-[1480px] mx-auto p-4 lg:p-5 space-y-4">
          {bannerError && (
            <div className="rounded-xl bg-crimson-bg px-4 py-3 text-xs text-crimson shadow-card flex items-center justify-between">
              <span className="flex items-center gap-2">
                <AlertCircle className="w-4 h-4 shrink-0" />
                {bannerError}
              </span>
              <button
                type="button"
                onClick={() => setBannerError(null)}
                className="text-crimson hover:underline ml-4 font-medium cursor-pointer"
              >
                关闭
              </button>
            </div>
          )}

          {!selectedTheme ? (
            <div className="rounded-xl bg-surface shadow-card py-20 text-center space-y-2.5">
              <Layers className="w-7 h-7 text-brand mx-auto" />
              <div className="text-sm font-semibold text-ink">
                请选择或创建一个{market === 'ashare' ? ' A 股' : '美股'}细分主题
              </div>
              <p className="text-xs text-ink-secondary max-w-md mx-auto leading-relaxed">
                {market === 'ashare'
                  ? '沉淀每个 A 股题材的核心正宗标的、股性与历史辨识度，盘中一键直达东方财富看盘。'
                  : '归类美股细分赛道，复盘时点击「推送到长桥」即可一键覆盖写入【动态复盘】分组。'}
              </p>
            </div>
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
                      onClick={handlePushLongbridge}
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

              {/* 3-Second Quick-Add Bar */}
              <section className="rounded-xl bg-surface p-4 shadow-card space-y-2.5">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-semibold text-ink flex items-center gap-1.5">
                    <Plus className="w-3.5 h-3.5 text-brand" />
                    3 秒极速入库（自动校验代码并补全名称）
                  </span>
                  {selectedTheme.market === 'us' && (
                    <button
                      type="button"
                      onClick={() => setShowUsExtraTags((v) => !v)}
                      className="inline-flex items-center gap-1 text-[11px] font-medium text-ink-secondary hover:text-brand cursor-pointer"
                    >
                      <Tag className="w-3 h-3" />
                      {showUsExtraTags ? '收起基因标签' : '补充基因标签（可选）'}
                    </button>
                  )}
                </div>

                <form onSubmit={handleAddStock} className="flex flex-wrap items-center gap-2">
                  <div className="flex items-center gap-1.5">
                    <input
                      type="text"
                      value={symbolInput}
                      onChange={(e) => {
                        setSymbolInput(e.target.value);
                        if (lookupResult) setLookupResult(null);
                        if (lookupError) setLookupError(null);
                      }}
                      onBlur={() => handleLookupSymbol(symbolInput)}
                      placeholder={
                        selectedTheme.market === 'ashare'
                          ? '输入代码如 600519 / 300750'
                          : '输入代码如 NVDA / BRK.B'
                      }
                      className="h-8 w-48 rounded-lg bg-surface border border-control px-3 text-xs font-mono text-ink placeholder:text-ink-muted placeholder:font-sans focus:border-brand focus:outline-none"
                    />
                    <button
                      type="button"
                      disabled={lookingUp || !symbolInput.trim()}
                      onClick={() => handleLookupSymbol(symbolInput)}
                      className="h-8 px-3 rounded-lg bg-surface hover:bg-row-hover border border-control text-[11px] font-medium text-ink-secondary hover:text-ink disabled:opacity-40 cursor-pointer"
                    >
                      {lookingUp ? '校验中...' : '校验'}
                    </button>
                  </div>

                  {(selectedTheme.market === 'ashare' || showUsExtraTags) && (
                    <>
                      <select
                        value={addRelevance}
                        onChange={(e) => setAddRelevance(e.target.value as RelevanceType | '')}
                        className="h-8 rounded-lg bg-surface border border-control px-2.5 text-xs text-ink focus:border-brand focus:outline-none cursor-pointer"
                      >
                        <option value="">相关度（可选）</option>
                        {RELEVANCE_OPTIONS.map((opt) => (
                          <option key={opt} value={opt}>
                            {opt}
                          </option>
                        ))}
                      </select>

                      <select
                        value={addCharacter}
                        onChange={(e) => setAddCharacter(e.target.value as CharacterType | '')}
                        className="h-8 rounded-lg bg-surface border border-control px-2.5 text-xs text-ink focus:border-brand focus:outline-none cursor-pointer"
                      >
                        <option value="">股性（可选）</option>
                        {CHARACTER_OPTIONS.map((opt) => (
                          <option key={opt} value={opt}>
                            {opt}
                          </option>
                        ))}
                      </select>

                      <select
                        value={addRecognition}
                        onChange={(e) => setAddRecognition(e.target.value as RecognitionType | '')}
                        className="h-8 rounded-lg bg-surface border border-control px-2.5 text-xs text-ink focus:border-brand focus:outline-none cursor-pointer"
                      >
                        <option value="">辨识度（可选）</option>
                        {RECOGNITION_OPTIONS.map((opt) => (
                          <option key={opt} value={opt}>
                            {opt}
                          </option>
                        ))}
                      </select>
                    </>
                  )}

                  <input
                    type="text"
                    maxLength={60}
                    list="sub-theme-datalist"
                    value={addSubTheme}
                    onChange={(e) => setAddSubTheme(e.target.value)}
                    placeholder="细分方向（可选，如：电解质）"
                    className="h-8 w-44 rounded-lg bg-surface border border-control px-3 text-xs text-ink placeholder:text-ink-muted focus:border-brand focus:outline-none"
                  />
                  <datalist id="sub-theme-datalist">
                    {subThemeOptions.map((opt) => (
                      <option key={opt} value={opt} />
                    ))}
                  </datalist>

                  <input
                    type="text"
                    maxLength={200}
                    value={addLogic}
                    onChange={(e) => setAddLogic(e.target.value)}
                    placeholder={
                      selectedTheme.market === 'ashare'
                        ? '一句话实锤（如：供货核心模组占营收40%）'
                        : '一句话逻辑备注（可选）'
                    }
                    className="h-8 flex-1 min-w-[220px] rounded-lg bg-surface border border-control px-3 text-xs text-ink placeholder:text-ink-muted focus:border-brand focus:outline-none"
                  />

                  <button
                    type="submit"
                    disabled={addingStock || !symbolInput.trim()}
                    className="inline-flex items-center gap-1.5 h-8 px-3.5 rounded-lg text-xs font-semibold bg-brand hover:bg-brand-hover text-white disabled:opacity-40 cursor-pointer"
                  >
                    {addingStock ? (
                      <Loader2 className="w-3.5 h-3.5 animate-spin" />
                    ) : (
                      <Plus className="w-3.5 h-3.5" />
                    )}
                    加入主题
                  </button>
                </form>

                {/* Live lookup status */}
                {(lookupResult || lookupError) && (
                  <div className="text-xs">
                    {lookupResult ? (
                      <span className="inline-flex items-center gap-1.5 px-3 py-1 rounded-lg bg-emerald-bg text-emerald">
                        <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
                        校验通过：
                        <strong className="font-mono">{lookupResult.symbol}</strong>
                        <span className="text-ink">{lookupResult.name}</span>
                        <span className="text-[11px] text-ink-secondary">
                          （数据源：{lookupResult.source}）
                        </span>
                      </span>
                    ) : (
                      <span className="inline-flex items-center gap-1.5 px-3 py-1 rounded-lg bg-crimson-bg text-crimson">
                        <AlertCircle className="w-3.5 h-3.5 shrink-0" />
                        {lookupError}
                      </span>
                    )}
                  </div>
                )}
              </section>

              {/* Filter & Stocks Table */}
              <section className="rounded-xl bg-surface shadow-card overflow-hidden">
                <div className="px-4 py-3.5 border-b border-hairline flex flex-wrap items-center justify-between gap-2.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <div className="relative">
                      <Search className="w-3.5 h-3.5 text-ink-muted absolute left-2.5 top-1/2 -translate-y-1/2" />
                      <input
                        type="text"
                        placeholder={
                          selectedTheme.market === 'ashare'
                            ? '搜索代码、名称、主题或逻辑...'
                            : '搜索代码、名称或逻辑...'
                        }
                        value={searchFilter}
                        onChange={(e) => setSearchFilter(e.target.value)}
                        className="h-8 pl-8 pr-3 w-52 rounded-lg bg-surface border border-control text-xs text-ink placeholder:text-ink-muted focus:border-brand focus:outline-none"
                      />
                    </div>

                    {selectedTheme.market === 'ashare' && (
                      <>
                        <select
                          value={relevanceFilter}
                          onChange={(e) =>
                            setRelevanceFilter(e.target.value as RelevanceType | '')
                          }
                          className="h-8 rounded-lg bg-surface border border-control px-2.5 text-xs text-ink focus:border-brand focus:outline-none cursor-pointer"
                        >
                          <option value="">全部相关度</option>
                          {RELEVANCE_OPTIONS.map((opt) => (
                            <option key={opt} value={opt}>
                              {opt}
                            </option>
                          ))}
                        </select>

                        <select
                          value={characterFilter}
                          onChange={(e) =>
                            setCharacterFilter(e.target.value as CharacterType | '')
                          }
                          className="h-8 rounded-lg bg-surface border border-control px-2.5 text-xs text-ink focus:border-brand focus:outline-none cursor-pointer"
                        >
                          <option value="">全部股性</option>
                          {CHARACTER_OPTIONS.map((opt) => (
                            <option key={opt} value={opt}>
                              {opt}
                            </option>
                          ))}
                        </select>

                        <select
                          value={recognitionFilter}
                          onChange={(e) =>
                            setRecognitionFilter(e.target.value as RecognitionType | '')
                          }
                          className="h-8 rounded-lg bg-surface border border-control px-2.5 text-xs text-ink focus:border-brand focus:outline-none cursor-pointer"
                        >
                          <option value="">全部辨识度</option>
                          {RECOGNITION_OPTIONS.map((opt) => (
                            <option key={opt} value={opt}>
                              {opt}
                            </option>
                          ))}
                        </select>
                      </>
                    )}

                    {hasActiveFilters && (
                      <button
                        type="button"
                        onClick={() => {
                          setSearchFilter('');
                          setRelevanceFilter('');
                          setCharacterFilter('');
                          setRecognitionFilter('');
                        }}
                        className="h-8 px-3 rounded-lg text-xs font-medium text-ink-secondary hover:text-ink bg-subtle cursor-pointer"
                      >
                        重置筛选
                      </button>
                    )}
                  </div>

                  <div className="flex flex-wrap items-center gap-2.5">
                    {selectedTheme.market === 'ashare' && (
                      <div className="inline-flex items-center gap-1.5">
                        {liveUpdatedAt && (
                          <span className="hidden xl:inline text-[11px] font-mono tabular-nums text-ink-muted">
                            {liveSource || '实时'} {liveUpdatedAt}
                          </span>
                        )}
                        <button
                          type="button"
                          disabled={liveLoading || stocks.length === 0}
                          onClick={() => void handleRefreshLiveQuotes()}
                          className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg bg-brand/10 hover:bg-brand/20 border border-brand/30 text-xs font-medium text-brand disabled:opacity-50 transition-colors cursor-pointer"
                        >
                          <RefreshCw className={`w-3.5 h-3.5 ${liveLoading ? 'animate-spin' : ''}`} />
                          {liveLoading ? '刷新中...' : '刷新实时'}
                        </button>
                        <select
                          value={refreshIntervalSec}
                          onChange={(e) =>
                            setRefreshIntervalSec(Number(e.target.value) as 0 | 10 | 30 | 60)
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

                {selectedTheme.market === 'ashare' && liveError && (
                  <div className="mx-4 mt-3 px-3 py-2 rounded-lg bg-crimson/10 border border-crimson/30 text-xs text-crimson">
                    {liveError}
                  </div>
                )}

                {viewMode === 'mindmap' ? (
                  loadingStocks ? (
                    <div className="py-16 text-center text-xs text-ink-muted">
                      <Loader2 className="w-5 h-5 animate-spin inline mr-2" />
                      正在加载标的列表...
                    </div>
                  ) : (
                    <ThemeMindMap
                      theme={selectedTheme}
                      stocks={displayedStocks}
                      onRemoveStock={handleRemoveStock}
                      onSelectOtherTheme={(otherId) => setSelectedThemeId(otherId)}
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
                        {selectedTheme.name} 细分领域复盘标的列表
                      </caption>
                      <thead className="sticky top-0 z-10 bg-[#F9FAFB]">
                        <tr className="border-b border-hairline text-[11px] font-semibold text-ink-secondary whitespace-nowrap">
                          <th scope="col" className="py-3 px-3.5">#</th>
                          <th scope="col" className="py-3 px-3.5">代码 / 名称</th>
                          {selectedTheme.market === 'ashare' && (
                            <>
                              <th scope="col" className="py-3 px-3.5 whitespace-nowrap">核心主题</th>
                              <th
                                scope="col"
                                aria-sort={getAriaSort('live_price')}
                                className="p-0 text-right whitespace-nowrap"
                              >
                                <button
                                  type="button"
                                  aria-description="Sortable"
                                  onClick={() => handleSort('live_price')}
                                  className="w-full min-h-[24px] py-3 px-3.5 inline-flex items-center justify-end gap-1 font-semibold hover:text-ink focus-visible:outline-offset-[-2px] transition-colors cursor-pointer"
                                >
                                  <span>实时价</span>
                                  {renderSortIcon('live_price')}
                                </button>
                              </th>
                              <th
                                scope="col"
                                aria-sort={getAriaSort('live_change_pct')}
                                className="p-0 text-right whitespace-nowrap"
                              >
                                <button
                                  type="button"
                                  aria-description="Sortable"
                                  onClick={() => handleSort('live_change_pct')}
                                  className="w-full min-h-[24px] py-3 px-3.5 inline-flex items-center justify-end gap-1 font-semibold hover:text-ink focus-visible:outline-offset-[-2px] transition-colors cursor-pointer"
                                >
                                  <span>涨跌幅</span>
                                  {renderSortIcon('live_change_pct')}
                                </button>
                              </th>
                              <th
                                scope="col"
                                aria-sort={getAriaSort('live_amount')}
                                className="p-0 text-right whitespace-nowrap"
                              >
                                <button
                                  type="button"
                                  aria-description="Sortable"
                                  onClick={() => handleSort('live_amount')}
                                  className="w-full min-h-[24px] py-3 px-3.5 inline-flex items-center justify-end gap-1 font-semibold hover:text-ink focus-visible:outline-offset-[-2px] transition-colors cursor-pointer"
                                >
                                  <span>成交额</span>
                                  {renderSortIcon('live_amount')}
                                </button>
                              </th>
                            </>
                          )}
                          <th
                            scope="col"
                            aria-sort={getAriaSort('days_30d')}
                            className="p-0 text-right whitespace-nowrap"
                            title="近 30 天内出现在趋势选股结果中的去重交易日数"
                          >
                            <button
                              type="button"
                              aria-description="Sortable"
                              onClick={() => handleSort('days_30d')}
                              className="w-full min-h-[24px] py-3 px-3.5 inline-flex items-center justify-end gap-1 font-semibold hover:text-ink focus-visible:outline-offset-[-2px] transition-colors cursor-pointer"
                            >
                              <span>30日上榜</span>
                              {renderSortIcon('days_30d')}
                            </button>
                          </th>
                          <th scope="col" className="py-3 px-3.5 whitespace-nowrap">细分方向</th>
                          {selectedTheme.market === 'ashare' && (
                            <>
                              <th scope="col" className="py-3 px-3.5">相关度（纯度）</th>
                              <th scope="col" className="py-3 px-3.5">股性（弹性）</th>
                              <th scope="col" className="py-3 px-3.5">历史辨识度</th>
                            </>
                          )}
                          <th scope="col" className="py-3 px-3.5 min-w-[240px]">
                            {selectedTheme.market === 'ashare' ? '一句话实锤' : '一句话逻辑'}
                          </th>
                          <th
                            scope="col"
                            aria-sort={getAriaSort('updated_at')}
                            className="p-0 whitespace-nowrap"
                          >
                            <button
                              type="button"
                              aria-description="Sortable"
                              onClick={() => handleSort('updated_at')}
                              className="w-full min-h-[24px] py-3 px-3.5 inline-flex items-center justify-start gap-1 font-semibold hover:text-ink focus-visible:outline-offset-[-2px] transition-colors cursor-pointer"
                            >
                              <span>更新时间</span>
                              {renderSortIcon('updated_at')}
                            </button>
                          </th>
                          <th scope="col" className="py-3 px-3.5 text-right whitespace-nowrap">操作</th>
                        </tr>
                      </thead>
                    <tbody className="divide-y divide-[#F1F3F5] text-xs bg-surface">
                      {loadingStocks ? (
                        <tr>
                          <td
                            colSpan={selectedTheme.market === 'ashare' ? 14 : 7}
                            className="py-12 text-center text-ink-muted"
                          >
                            <Loader2 className="w-5 h-5 animate-spin inline mr-2" />
                            正在加载标的列表...
                          </td>
                        </tr>
                      ) : displayedStocks.length === 0 ? (
                        <tr>
                          <td
                            colSpan={selectedTheme.market === 'ashare' ? 14 : 7}
                            className="py-12 text-center text-ink-muted"
                          >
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
                          const code6 =
                            selectedTheme.market === 'ashare'
                              ? normalizeAshareCode6(row.symbol)
                              : '';
                          const lq = code6 ? liveQuotes[code6] : undefined;
                          const autoConcepts = code6 ? conceptsMap[code6] : undefined;
                          const chgClass = getPriceChangeTextClass(lq?.changePct, colorScheme);

                          const buildKlineList = (): StockRow[] =>
                            displayedStocks.map((s) => {
                              const sCode6 =
                                selectedTheme.market === 'ashare'
                                  ? normalizeAshareCode6(s.symbol)
                                  : '';
                              const sQuote = sCode6 ? liveQuotes[sCode6] : undefined;
                              return {
                                code: s.symbol,
                                symbol: s.symbol,
                                name: s.name,
                                close: sQuote ? sQuote.price : Number.NaN,
                                change_pct: sQuote ? sQuote.changePct : Number.NaN,
                                core_themes: sCode6 ? conceptsMap[sCode6] : undefined,
                                user_themes: [
                                  selectedTheme.name,
                                  ...s.other_themes.map((ot) => ot.name),
                                ],
                                pattern_tag: '',
                                appearance_30d: s.appearance_30d,
                              };
                            });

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
                                  className={`text-left group ${onOpenKline ? 'cursor-pointer' : 'cursor-default'}`}
                                  title={onOpenKline ? '查看 K 线（支持键盘上下/左右键连续切换）' : undefined}
                                >
                                  <div className={`font-mono font-semibold text-ink leading-tight ${onOpenKline ? 'group-hover:text-brand' : ''}`}>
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
                                        onClick={() => setSelectedThemeId(ot.id)}
                                        className="px-2 py-0.5 rounded-full bg-subtle hover:bg-brand-tint text-[10px] text-ink-secondary hover:text-brand cursor-pointer"
                                      >
                                        +{ot.name}
                                      </button>
                                    ))}
                                  </div>
                                )}
                              </td>

                              {selectedTheme.market === 'ashare' && (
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
                                    {lq != null
                                      ? formatPct(lq.changePct, { empty: '—' })
                                      : '—'}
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
                                      handleUpdateStockField(row.id, {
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

                              {selectedTheme.market === 'ashare' && (
                                <>
                                  <td className="py-3 px-3.5">
                                    <select
                                      value={row.relevance || ''}
                                      onChange={(e) =>
                                        handleUpdateStockField(row.id, {
                                          relevance:
                                            (e.target.value as RelevanceType) || null,
                                        })
                                      }
                                      className={`rounded-full px-2.5 py-1 text-[11px] focus:outline-none cursor-pointer ${
                                        row.relevance
                                          ? RELEVANCE_BADGE_CLASSES[row.relevance]
                                          : 'bg-subtle text-ink-muted'
                                      }`}
                                    >
                                      <option value="">未标注</option>
                                      {RELEVANCE_OPTIONS.map((opt) => (
                                        <option key={opt} value={opt}>
                                          {opt}
                                        </option>
                                      ))}
                                    </select>
                                  </td>

                                  <td className="py-3 px-3.5">
                                    <select
                                      value={row.character || ''}
                                      onChange={(e) =>
                                        handleUpdateStockField(row.id, {
                                          character:
                                            (e.target.value as CharacterType) || null,
                                        })
                                      }
                                      className={`rounded-full px-2.5 py-1 text-[11px] focus:outline-none cursor-pointer ${
                                        row.character
                                          ? CHARACTER_BADGE_CLASSES[row.character]
                                          : 'bg-subtle text-ink-muted'
                                      }`}
                                    >
                                      <option value="">未标注</option>
                                      {CHARACTER_OPTIONS.map((opt) => (
                                        <option key={opt} value={opt}>
                                          {opt}
                                        </option>
                                      ))}
                                    </select>
                                  </td>

                                  <td className="py-3 px-3.5">
                                    <select
                                      value={row.recognition || ''}
                                      onChange={(e) =>
                                        handleUpdateStockField(row.id, {
                                          recognition:
                                            (e.target.value as RecognitionType) || null,
                                        })
                                      }
                                      className={`rounded-full px-2.5 py-1 text-[11px] focus:outline-none cursor-pointer ${
                                        row.recognition
                                          ? RECOGNITION_BADGE_CLASSES[row.recognition]
                                          : 'bg-subtle text-ink-muted'
                                      }`}
                                    >
                                      <option value="">未标注</option>
                                      {RECOGNITION_OPTIONS.map((opt) => (
                                        <option key={opt} value={opt}>
                                          {opt}
                                        </option>
                                      ))}
                                    </select>
                                  </td>
                                </>
                              )}

                              <td className="py-3 px-3.5 space-y-1.5">
                                <input
                                  type="text"
                                  maxLength={200}
                                  value={logicDraft}
                                  placeholder={
                                    selectedTheme.market === 'ashare'
                                      ? '点击补充一句话实锤...'
                                      : '点击补充一句话逻辑...'
                                  }
                                  onChange={(e) =>
                                    setLogicDrafts((prev) => ({
                                      ...prev,
                                      [row.id]: e.target.value,
                                    }))
                                  }
                                  onBlur={() => {
                                    if (logicDraft.trim() !== (row.core_logic || '').trim()) {
                                      handleUpdateStockField(row.id, {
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

                                {selectedTheme.market === 'us' && (hasUsTags || usExpanded) && (
                                  <div className="flex flex-wrap items-center gap-1.5 pt-0.5 px-1">
                                    <select
                                      value={row.relevance || ''}
                                      onChange={(e) =>
                                        handleUpdateStockField(row.id, {
                                          relevance:
                                            (e.target.value as RelevanceType) || null,
                                        })
                                      }
                                      className="rounded-lg bg-surface border border-control px-2 py-0.5 text-[10px] text-ink-secondary cursor-pointer"
                                    >
                                      <option value="">相关度</option>
                                      {RELEVANCE_OPTIONS.map((opt) => (
                                        <option key={opt} value={opt}>
                                          {opt}
                                        </option>
                                      ))}
                                    </select>
                                    <select
                                      value={row.character || ''}
                                      onChange={(e) =>
                                        handleUpdateStockField(row.id, {
                                          character:
                                            (e.target.value as CharacterType) || null,
                                        })
                                      }
                                      className="rounded-lg bg-surface border border-control px-2 py-0.5 text-[10px] text-ink-secondary cursor-pointer"
                                    >
                                      <option value="">股性</option>
                                      {CHARACTER_OPTIONS.map((opt) => (
                                        <option key={opt} value={opt}>
                                          {opt}
                                        </option>
                                      ))}
                                    </select>
                                    <select
                                      value={row.recognition || ''}
                                      onChange={(e) =>
                                        handleUpdateStockField(row.id, {
                                          recognition:
                                            (e.target.value as RecognitionType) || null,
                                        })
                                      }
                                      className="rounded-lg bg-surface border border-control px-2 py-0.5 text-[10px] text-ink-secondary cursor-pointer"
                                    >
                                      <option value="">辨识度</option>
                                      {RECOGNITION_OPTIONS.map((opt) => (
                                        <option key={opt} value={opt}>
                                          {opt}
                                        </option>
                                      ))}
                                    </select>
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
                                  {selectedTheme.market === 'ashare' && row.eastmoney_url && (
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

                                  {selectedTheme.market === 'us' && !hasUsTags && (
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
                                    onClick={() => handleRemoveStock(row.id)}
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
