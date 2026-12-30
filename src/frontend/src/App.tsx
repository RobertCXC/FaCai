import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { BarChart3, Flame, Layers, Radar, Sparkles, TrendingUp } from 'lucide-react';
import { api, isDesktopRuntime } from './api/client';
import { AddToThemeModal, type PendingThemeStock } from './components/AddToThemeModal';
import { AppearanceHistoryModal } from './components/AppearanceHistoryModal';
import { BatchDashboard } from './components/BatchDashboard';
import { FunnelAndCharts } from './components/FunnelAndCharts';
import { HistorySidebar, type HistorySelection } from './components/HistorySidebar';
import { KlineModal } from './components/KlineModal';
import { LongbridgeSyncModal } from './components/LongbridgeSyncModal';
import { ParameterPanel } from './components/ParameterPanel';
import { ResultsTable } from './components/ResultsTable';
import { TaskProgressBar } from './components/TaskProgressBar';
import { ThemeReviewWorkspace } from './components/ThemeReviewWorkspace';
import { TuesdayHistorySidebar } from './components/TuesdayHistorySidebar';
import { TuesdayWorkspace } from './components/TuesdayWorkspace';
import { WednesdayHistorySidebar } from './components/WednesdayHistorySidebar';
import { WednesdayWorkspace } from './components/WednesdayWorkspace';
import {
  DEFAULT_ASHARE_PARAMS,
  DEFAULT_US_PARAMS,
  FALLBACK_STRATEGIES,
  getStrategyName,
  type AShareRunParams,
  type BatchDetail,
  type BatchSummary,
  type ColorScheme,
  type MarketType,
  type RunDetail,
  type RunSummary,
  type StockRow,
  type StrategyInfo,
  type TaskStatus,
  type ThemeMarketType,
  type TuesdayRunDetail,
  type TuesdayRunSummary,
  type USRunParams,
  type WednesdayRunDetail,
  type WednesdayRunSummary,
} from './types/screener';

type WorkspaceTab = 'screener' | 'tuesday' | 'wednesday' | 'themes';

const STRATEGY_SELECTION_STORAGE_KEY = 'givemimoney.selectedStrategies.v1';

function loadSavedStrategySelections(): Record<MarketType, string[]> | null {
  try {
    const raw = window.localStorage.getItem(STRATEGY_SELECTION_STORAGE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<Record<MarketType, unknown>>;
    const ashare = Array.isArray(parsed.ashare)
      ? parsed.ashare.filter((x): x is string => typeof x === 'string')
      : [];
    const us = Array.isArray(parsed.us)
      ? parsed.us.filter((x): x is string => typeof x === 'string')
      : [];
    return { ashare, us };
  } catch {
    return null;
  }
}

export const App: React.FC = () => {
  const [market, setMarket] = useState<MarketType>('ashare');
  const [strategies, setStrategies] = useState<StrategyInfo[]>(FALLBACK_STRATEGIES);
  const [selectedStrategiesByMarket, setSelectedStrategiesByMarket] = useState<
    Record<MarketType, string[]>
  >(() => {
    const saved = loadSavedStrategySelections();
    return {
      ashare:
        saved && saved.ashare.length > 0
          ? saved.ashare
          : FALLBACK_STRATEGIES.filter((s) => s.markets.includes('ashare')).map((s) => s.id),
      us:
        saved && saved.us.length > 0
          ? saved.us
          : FALLBACK_STRATEGIES.filter((s) => s.markets.includes('us')).map((s) => s.id),
    };
  });

  const [ashareParams, setAshareParams] = useState<AShareRunParams>(DEFAULT_ASHARE_PARAMS);
  const [usParams, setUsParams] = useState<USRunParams>(DEFAULT_US_PARAMS);

  const [batches, setBatches] = useState<BatchSummary[]>([]);
  const [runs, setRuns] = useState<RunSummary[]>([]);
  const [selection, setSelection] = useState<HistorySelection | null>(null);
  const [runDetail, setRunDetail] = useState<RunDetail | null>(null);
  const [batchDetail, setBatchDetail] = useState<BatchDetail | null>(null);
  const [batchActiveTab, setBatchActiveTab] = useState<'resonance' | number>('resonance');

  const [activeTask, setActiveTask] = useState<TaskStatus | null>(null);
  const [errorBanner, setErrorBanner] = useState<string | null>(null);

  const [colorScheme, setColorScheme] = useState<ColorScheme>('cn');
  const [klineTarget, setKlineTarget] = useState<{
    market: MarketType;
    stock: StockRow;
    asOf?: string;
    list?: StockRow[];
    index?: number;
  } | null>(null);
  const [appearanceTarget, setAppearanceTarget] = useState<{
    market: MarketType | ThemeMarketType;
    symbol: string;
    name: string;
    asOf?: string;
    stock?: StockRow;
  } | null>(null);
  const [longbridgeTarget, setLongbridgeTarget] = useState<
    | { kind: 'run'; run: RunDetail }
    | { kind: 'batch'; batch: BatchDetail; minHits: number }
    | null
  >(null);

  const [activeTab, setActiveTab] = useState<WorkspaceTab>('screener');
  const isDesktop = isDesktopRuntime();
  const [tuesdayRuns, setTuesdayRuns] = useState<TuesdayRunSummary[]>([]);
  const [tuesdayDetail, setTuesdayDetail] = useState<TuesdayRunDetail | null>(null);
  const [wednesdayRuns, setWednesdayRuns] = useState<WednesdayRunSummary[]>([]);
  const [wednesdayDetail, setWednesdayDetail] = useState<WednesdayRunDetail | null>(null);
  const [pendingThemeStocks, setPendingThemeStocks] = useState<{
    market: ThemeMarketType;
    stocks: PendingThemeStock[];
  } | null>(null);
  const [themeTarget, setThemeTarget] = useState<{
    market: ThemeMarketType;
    themeId: number;
  } | null>(null);

  const sseCleanupRef = useRef<(() => void) | null>(null);

  const standaloneRuns = useMemo(
    () => runs.filter((r) => r.batch_id == null),
    [runs],
  );

  // Sync strategy registry from backend and ensure saved selections only keep valid IDs
  useEffect(() => {
    api
      .listStrategies()
      .then((list) => {
        if (list.length === 0) return;
        setStrategies(list);
        setSelectedStrategiesByMarket((prev) => {
          const next: Record<MarketType, string[]> = { ashare: [], us: [] };
          for (const m of ['ashare', 'us'] as MarketType[]) {
            const validIds = list.filter((s) => s.markets.includes(m)).map((s) => s.id);
            const validSet = new Set(validIds);
            const kept = prev[m].filter((id) => validSet.has(id));
            next[m] = kept.length > 0 ? kept : validIds;
          }
          return next;
        });
      })
      .catch(() => {
        // fallback strategies already populated
      });
  }, []);

  useEffect(() => {
    try {
      window.localStorage.setItem(
        STRATEGY_SELECTION_STORAGE_KEY,
        JSON.stringify(selectedStrategiesByMarket),
      );
    } catch {
      // ignore storage errors
    }
  }, [selectedStrategiesByMarket]);

  const loadRunDetail = useCallback(async (runId: number) => {
    try {
      const detail = await api.getRunDetail(runId);
      setSelection({ kind: 'run', id: runId });
      setRunDetail(detail);
      setBatchDetail(null);
      setColorScheme(detail.market === 'ashare' ? 'cn' : 'us');
    } catch (err: unknown) {
      setErrorBanner(err instanceof Error ? err.message : '加载历史详情失败');
    }
  }, []);

  const loadBatchDetail = useCallback(
    async (batchId: number, initialTab: 'resonance' | number = 'resonance') => {
      try {
        const detail = await api.getBatchDetail(batchId);
        setSelection({ kind: 'batch', id: batchId });
        setBatchDetail(detail);
        setBatchActiveTab(initialTab);
        setRunDetail(null);
        setColorScheme(detail.market === 'ashare' ? 'cn' : 'us');
      } catch (err: unknown) {
        setErrorBanner(err instanceof Error ? err.message : '加载批量运行详情失败');
      }
    },
    [],
  );

  const dismissFinishedTask = useCallback(() => {
    setActiveTask((prev) => (prev && prev.status !== 'running' ? null : prev));
  }, []);

  const handleSelectRun = useCallback(
    async (runId: number) => {
      dismissFinishedTask();
      await loadRunDetail(runId);
    },
    [dismissFinishedTask, loadRunDetail],
  );

  const handleSelectBatch = useCallback(
    async (batchId: number, initialTab: 'resonance' | number = 'resonance') => {
      dismissFinishedTask();
      await loadBatchDetail(batchId, initialTab);
    },
    [dismissFinishedTask, loadBatchDetail],
  );

  const refreshHistory = useCallback(
    async (selectFirstIfEmpty = false) => {
      try {
        const [batchList, runList] = await Promise.all([
          api.listBatches(50),
          api.listRuns(50),
        ]);
        setBatches(batchList);
        setRuns(runList);

        if (selectFirstIfEmpty) {
          const soloRuns = runList.filter((r) => r.batch_id == null);
          const latestBatch = batchList[0];
          const latestRun = soloRuns[0];
          if (latestBatch && (!latestRun || latestBatch.created_at >= latestRun.created_at)) {
            await loadBatchDetail(latestBatch.id, 'resonance');
          } else if (latestRun) {
            await loadRunDetail(latestRun.id);
          }
        }
      } catch (err: unknown) {
        setErrorBanner(err instanceof Error ? err.message : '加载历史列表失败');
      }
    },
    [loadBatchDetail, loadRunDetail],
  );

  const loadLatestWednesday = useCallback(async () => {
    try {
      const detail = await api.getLatestWednesdayRun();
      setWednesdayDetail(detail);
    } catch (err: unknown) {
      setErrorBanner(err instanceof Error ? err.message : '加载「周三见」历史结果失败');
    }
  }, []);

  const loadWednesdayRunDetail = useCallback(async (runId: number) => {
    try {
      const detail = await api.getWednesdayRunDetail(runId);
      setWednesdayDetail(detail);
    } catch (err: unknown) {
      setErrorBanner(err instanceof Error ? err.message : '加载「周三见」结果详情失败');
    }
  }, []);

  const refreshWednesdayHistory = useCallback(
    async (selectFirstIfEmpty = false) => {
      try {
        const list = await api.listWednesdayRuns();
        setWednesdayRuns(list);
        if (selectFirstIfEmpty) {
          if (list.length > 0) {
            await loadWednesdayRunDetail(list[0].id);
          } else {
            setWednesdayDetail(null);
          }
        }
      } catch (err: unknown) {
        setErrorBanner(err instanceof Error ? err.message : '加载「周三见」历史列表失败');
      }
    },
    [loadWednesdayRunDetail],
  );

  const handleDeleteWednesdayRun = useCallback(
    async (runId: number) => {
      try {
        await api.deleteWednesdayRun(runId);
        const remaining = wednesdayRuns.filter((r) => r.id !== runId);
        setWednesdayRuns(remaining);
        if (wednesdayDetail?.id === runId) {
          if (remaining.length > 0) {
            await loadWednesdayRunDetail(remaining[0].id);
          } else {
            setWednesdayDetail(null);
          }
        }
      } catch (err: unknown) {
        setErrorBanner(err instanceof Error ? err.message : '删除「周三见」历史记录失败');
      }
    },
    [loadWednesdayRunDetail, wednesdayDetail?.id, wednesdayRuns],
  );

  const loadLatestTuesday = useCallback(async () => {
    try {
      const detail = await api.getLatestTuesdayRun();
      setTuesdayDetail(detail);
    } catch (err: unknown) {
      setErrorBanner(err instanceof Error ? err.message : '加载「周二见」历史结果失败');
    }
  }, []);

  const loadTuesdayRunDetail = useCallback(async (runId: number) => {
    try {
      const detail = await api.getTuesdayRunDetail(runId);
      setTuesdayDetail(detail);
    } catch (err: unknown) {
      setErrorBanner(err instanceof Error ? err.message : '加载「周二见」结果详情失败');
    }
  }, []);

  const refreshTuesdayHistory = useCallback(
    async (selectFirstIfEmpty = false) => {
      try {
        const list = await api.listTuesdayRuns();
        setTuesdayRuns(list);
        if (selectFirstIfEmpty) {
          if (list.length > 0) {
            await loadTuesdayRunDetail(list[0].id);
          } else {
            setTuesdayDetail(null);
          }
        }
      } catch (err: unknown) {
        setErrorBanner(err instanceof Error ? err.message : '加载「周二见」历史列表失败');
      }
    },
    [loadTuesdayRunDetail],
  );

  const handleDeleteTuesdayRun = useCallback(
    async (runId: number) => {
      try {
        await api.deleteTuesdayRun(runId);
        const remaining = tuesdayRuns.filter((r) => r.id !== runId);
        setTuesdayRuns(remaining);
        if (tuesdayDetail?.id === runId) {
          if (remaining.length > 0) {
            await loadTuesdayRunDetail(remaining[0].id);
          } else {
            setTuesdayDetail(null);
          }
        }
      } catch (err: unknown) {
        setErrorBanner(err instanceof Error ? err.message : '删除「周二见」历史记录失败');
      }
    },
    [loadTuesdayRunDetail, tuesdayDetail?.id, tuesdayRuns],
  );

  const attachTaskStream = useCallback(
    (taskId: string) => {
      sseCleanupRef.current?.();
      sseCleanupRef.current = api.subscribeTaskEvents(taskId, (status) => {
        setActiveTask(status);
        if (status.status === 'completed') {
          if (status.strategy === 'tuesday_see') {
            void refreshTuesdayHistory(false).then(() => {
              if (status.run_id) {
                void loadTuesdayRunDetail(status.run_id);
              } else {
                void loadLatestTuesday();
              }
            });
            return;
          }
          if (status.strategy === 'wednesday_see') {
            void refreshWednesdayHistory(false).then(() => {
              if (status.run_id) {
                void loadWednesdayRunDetail(status.run_id);
              } else {
                void loadLatestWednesday();
              }
            });
            return;
          }
          if (status.batch_id) {
            refreshHistory(false).then(() => {
              if (status.batch_id) {
                loadBatchDetail(status.batch_id, 'resonance');
              }
            });
          } else if (status.run_id) {
            refreshHistory(false).then(() => {
              if (status.run_id) {
                loadRunDetail(status.run_id);
              }
            });
          }
        }
      });
    },
    [
      loadBatchDetail,
      loadLatestTuesday,
      loadLatestWednesday,
      loadRunDetail,
      loadTuesdayRunDetail,
      loadWednesdayRunDetail,
      refreshHistory,
      refreshTuesdayHistory,
      refreshWednesdayHistory,
    ],
  );

  useEffect(() => {
    refreshHistory(true);
    if (isDesktop) {
      void refreshTuesdayHistory(true);
      void refreshWednesdayHistory(true);
    }
    api
      .getActiveTask()
      .then((task) => {
        if (task && task.status === 'running') {
          setActiveTask(task);
          attachTaskStream(task.task_id);
        }
      })
      .catch(() => {
        // ignore
      });

    return () => {
      sseCleanupRef.current?.();
    };
  }, [attachTaskStream, isDesktop, refreshHistory, refreshTuesdayHistory, refreshWednesdayHistory]);

  const currentSelectedStrategies = selectedStrategiesByMarket[market];

  const handleSelectedStrategiesChange = (next: string[]) => {
    setSelectedStrategiesByMarket((prev) => ({ ...prev, [market]: next }));
  };

  const handleStartRun = async () => {
    setErrorBanner(null);
    const chosen = selectedStrategiesByMarket[market];
    if (!chosen || chosen.length === 0) {
      setErrorBanner('请至少勾选一个选股策略。');
      return;
    }

    try {
      let task: TaskStatus;
      if (chosen.length >= 2) {
        task = await api.startBatchRun(market, chosen, ashareParams, usParams);
      } else {
        const sid = chosen[0];
        task = await api.startRun(
          market,
          { ...ashareParams, strategy: sid },
          { ...usParams, strategy: sid },
        );
      }
      setActiveTask(task);
      attachTaskStream(task.task_id);
    } catch (err: unknown) {
      setErrorBanner(err instanceof Error ? err.message : '启动选股任务失败');
    }
  };

  const handleCancelRun = async () => {
    if (!activeTask) return;
    try {
      const updated = await api.cancelTask(activeTask.task_id);
      setActiveTask(updated);
    } catch (err: unknown) {
      setErrorBanner(err instanceof Error ? err.message : '取消任务失败');
    }
  };

  const handleStartWednesdayRun = async (opts: {
    use_proxy: boolean;
    top_n?: number;
    week_monday?: string;
  }) => {
    setErrorBanner(null);
    try {
      const task = await api.startWednesdayRun({
        use_proxy: opts.use_proxy,
        top_n: opts.top_n,
        week_monday: opts.week_monday,
      });
      setActiveTask(task);
      attachTaskStream(task.task_id);
    } catch (err: unknown) {
      setErrorBanner(err instanceof Error ? err.message : '启动「周三见」任务失败');
    }
  };

  const handleStartTuesdayRun = async (opts: {
    use_proxy: boolean;
    top_n?: number;
    week_monday?: string;
  }) => {
    setErrorBanner(null);
    try {
      const task = await api.startTuesdayRun({
        use_proxy: opts.use_proxy,
        top_n: opts.top_n,
        week_monday: opts.week_monday,
      });
      setActiveTask(task);
      attachTaskStream(task.task_id);
    } catch (err: unknown) {
      setErrorBanner(err instanceof Error ? err.message : '启动「周二见」任务失败');
    }
  };

  const selectFallbackAfterDelete = useCallback(
    async (nextBatches: BatchSummary[], nextStandaloneRuns: RunSummary[]) => {
      const topBatch = nextBatches[0];
      const topRun = nextStandaloneRuns[0];
      if (topBatch && (!topRun || topBatch.created_at >= topRun.created_at)) {
        await loadBatchDetail(topBatch.id, 'resonance');
      } else if (topRun) {
        await loadRunDetail(topRun.id);
      } else {
        setSelection(null);
        setRunDetail(null);
        setBatchDetail(null);
      }
    },
    [loadBatchDetail, loadRunDetail],
  );

  const handleDeleteBatch = async (batchId: number) => {
    try {
      await api.deleteBatch(batchId);
      const nextBatches = batches.filter((b) => b.id !== batchId);
      const nextRuns = runs.filter((r) => r.batch_id !== batchId);
      setBatches(nextBatches);
      setRuns(nextRuns);
      if (selection?.kind === 'batch' && selection.id === batchId) {
        await selectFallbackAfterDelete(
          nextBatches,
          nextRuns.filter((r) => r.batch_id == null),
        );
      }
    } catch (err: unknown) {
      setErrorBanner(err instanceof Error ? err.message : '删除批量记录失败');
    }
  };

  const handleDeleteRun = async (runId: number) => {
    try {
      await api.deleteRun(runId);
      const nextRuns = runs.filter((r) => r.id !== runId);
      setRuns(nextRuns);
      if (selection?.kind === 'run' && selection.id === runId) {
        await selectFallbackAfterDelete(
          batches,
          nextRuns.filter((r) => r.batch_id == null),
        );
      }
    } catch (err: unknown) {
      setErrorBanner(err instanceof Error ? err.message : '删除历史记录失败');
    }
  };

  const isRunning = activeTask?.status === 'running';

  return (
    <div className="h-screen flex flex-col overflow-hidden bg-canvas text-ink">
      {/* Top Modern Header */}
      <header className="h-12 shrink-0 border-b border-hairline bg-surface px-4 flex items-center justify-between gap-4">
        <div className="flex items-center gap-6 h-full">
          <div className="flex items-center gap-2.5">
            <div className="w-7 h-7 rounded-lg bg-brand flex items-center justify-center">
              <TrendingUp className="w-4 h-4 text-white" />
            </div>
            <div className="flex items-baseline gap-2">
              <h1 className="text-sm font-semibold tracking-tight text-ink">GiveMiMoney</h1>
              <span className="hidden md:inline text-[11px] text-ink-muted">
                趋势选股与题材复盘终端
              </span>
            </div>
          </div>

          <nav className="flex items-center h-full gap-1" aria-label="主工作区导航">
            <button
              type="button"
              onClick={() => setActiveTab('screener')}
              className={`h-full inline-flex items-center gap-1.5 px-3 text-xs transition-colors border-b-2 cursor-pointer ${
                activeTab === 'screener'
                  ? 'border-brand text-brand font-semibold'
                  : 'border-transparent text-ink-secondary hover:text-ink font-medium'
              }`}
            >
              <Radar className="w-3.5 h-3.5" />
              趋势选股看板
            </button>
            {isDesktop && (
              <>
                <button
                  type="button"
                  onClick={() => {
                    setActiveTab('tuesday');
                    if (tuesdayDetail?.id) {
                      void loadTuesdayRunDetail(tuesdayDetail.id);
                    }
                  }}
                  className={`h-full inline-flex items-center gap-1.5 px-3 text-xs transition-colors border-b-2 cursor-pointer ${
                    activeTab === 'tuesday'
                      ? 'border-brand text-brand font-semibold'
                      : 'border-transparent text-ink-secondary hover:text-ink font-medium'
                  }`}
                >
                  <Flame className="w-3.5 h-3.5" />
                  周二见
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setActiveTab('wednesday');
                    if (wednesdayDetail?.id) {
                      void loadWednesdayRunDetail(wednesdayDetail.id);
                    }
                  }}
                  className={`h-full inline-flex items-center gap-1.5 px-3 text-xs transition-colors border-b-2 cursor-pointer ${
                    activeTab === 'wednesday'
                      ? 'border-brand text-brand font-semibold'
                      : 'border-transparent text-ink-secondary hover:text-ink font-medium'
                  }`}
                >
                  <Sparkles className="w-3.5 h-3.5" />
                  周三见
                </button>
              </>
            )}
            <button
              type="button"
              onClick={() => setActiveTab('themes')}
              className={`h-full inline-flex items-center gap-1.5 px-3 text-xs transition-colors border-b-2 cursor-pointer ${
                activeTab === 'themes'
                  ? 'border-brand text-brand font-semibold'
                  : 'border-transparent text-ink-secondary hover:text-ink font-medium'
              }`}
            >
              <Layers className="w-3.5 h-3.5" />
              细分领域复盘
            </button>
          </nav>
        </div>

        {/* Global Quote Convention Toggle */}
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => setColorScheme((prev) => (prev === 'cn' ? 'us' : 'cn'))}
            title="切换涨跌配色习惯（红涨绿跌 / 绿涨红跌）"
            className="inline-flex items-center gap-2 h-8 px-3 rounded-lg border border-control bg-surface hover:bg-row-hover text-xs font-medium text-ink-secondary hover:text-ink transition-colors cursor-pointer"
          >
            <span className="inline-flex items-center gap-1" aria-hidden="true">
              <span
                className={`w-1.5 h-1.5 rounded-full ${
                  colorScheme === 'cn' ? 'bg-crimson' : 'bg-emerald'
                }`}
              />
              <span
                className={`w-1.5 h-1.5 rounded-full ${
                  colorScheme === 'cn' ? 'bg-emerald' : 'bg-crimson'
                }`}
              />
            </span>
            <span>{colorScheme === 'cn' ? '红涨绿跌' : '绿涨红跌'}</span>
          </button>
        </div>
      </header>

      {activeTab === 'themes' ? (
        <ThemeReviewWorkspace
          initialTarget={themeTarget}
          colorScheme={colorScheme}
          onConsumeInitialTarget={() => setThemeTarget(null)}
          onInspectAppearance={(target) =>
            setAppearanceTarget({
              market: target.market,
              symbol: target.symbol,
              name: target.name,
            })
          }
          onOpenKline={(stock, targetMarket, list, index) =>
            setKlineTarget({ market: targetMarket, stock, list, index })
          }
        />
      ) : isDesktop && activeTab === 'tuesday' ? (
        <div className="flex-1 flex overflow-hidden">
          <TuesdayHistorySidebar
            runs={tuesdayRuns}
            selectedId={tuesdayDetail?.id ?? null}
            onSelectRun={(runId) => void loadTuesdayRunDetail(runId)}
            onDeleteRun={(runId) => void handleDeleteTuesdayRun(runId)}
          />
          <div className="flex-1 flex flex-col min-w-0 overflow-hidden">
            {errorBanner && (
              <div className="max-w-[1480px] w-full mx-auto px-4 pt-3 shrink-0">
                <div className="rounded-xl bg-crimson-bg px-4 py-3 text-xs text-crimson shadow-card flex items-center justify-between">
                  <span>{errorBanner}</span>
                  <button
                    type="button"
                    onClick={() => setErrorBanner(null)}
                    className="text-crimson hover:underline ml-4 font-medium cursor-pointer"
                  >
                    关闭
                  </button>
                </div>
              </div>
            )}
            <TuesdayWorkspace
              detail={tuesdayDetail}
              activeTask={activeTask}
              colorScheme={colorScheme}
              onStartRun={handleStartTuesdayRun}
              onCancelTask={handleCancelRun}
              onDismissTask={() => setActiveTask(null)}
              onAddStocksToTheme={(stocks) =>
                setPendingThemeStocks({
                  market: 'ashare',
                  stocks,
                })
              }
              onDetailUpdated={(updated) => {
                setTuesdayDetail(updated);
                setTuesdayRuns((prev) =>
                  prev.map((item) =>
                    item.id === updated.id
                      ? {
                          ...item,
                          matched_count: updated.matched_pool.length,
                          window3_count: updated.window3_pool.length,
                          window2_frozen: updated.window2_frozen,
                          window3_frozen: updated.window3_frozen,
                          last_as_of_time: updated.last_as_of_time,
                          last_refreshed_at: updated.last_refreshed_at,
                          wed_last_as_of_time: updated.wed_last_as_of_time,
                          wed_last_refreshed_at: updated.wed_last_refreshed_at,
                        }
                      : item,
                  ),
                );
              }}
              onOpenKline={(stock, list, index) =>
                setKlineTarget({ market: 'ashare', stock, list, index })
              }
            />
          </div>
        </div>
      ) : isDesktop && activeTab === 'wednesday' ? (
        <div className="flex-1 flex overflow-hidden">
          <WednesdayHistorySidebar
            runs={wednesdayRuns}
            selectedId={wednesdayDetail?.id ?? null}
            onSelectRun={(runId) => void loadWednesdayRunDetail(runId)}
            onDeleteRun={(runId) => void handleDeleteWednesdayRun(runId)}
          />
          <div className="flex-1 flex flex-col min-w-0 overflow-hidden">
            {errorBanner && (
              <div className="max-w-[1480px] w-full mx-auto px-4 pt-3 shrink-0">
                <div className="rounded-xl bg-crimson-bg px-4 py-3 text-xs text-crimson shadow-card flex items-center justify-between">
                  <span>{errorBanner}</span>
                  <button
                    type="button"
                    onClick={() => setErrorBanner(null)}
                    className="text-crimson hover:underline ml-4 font-medium cursor-pointer"
                  >
                    关闭
                  </button>
                </div>
              </div>
            )}
            <WednesdayWorkspace
              detail={wednesdayDetail}
              activeTask={activeTask}
              colorScheme={colorScheme}
              onStartRun={handleStartWednesdayRun}
              onCancelTask={handleCancelRun}
              onDismissTask={() => setActiveTask(null)}
              onAddStocksToTheme={(stocks) =>
                setPendingThemeStocks({
                  market: 'ashare',
                  stocks,
                })
              }
              onDetailUpdated={(updated) => {
                setWednesdayDetail(updated);
                setWednesdayRuns((prev) =>
                  prev.map((item) =>
                    item.id === updated.id
                      ? {
                          ...item,
                          tuesday_count: updated.tuesday_pool.length,
                          wednesday_count: updated.wednesday_pool.length,
                          overlap_count: updated.overlap_pool.length,
                          window2_frozen: updated.window2_frozen,
                          window3_frozen: updated.window3_frozen,
                          tue_last_as_of_time: updated.tue_last_as_of_time,
                          tue_last_refreshed_at: updated.tue_last_refreshed_at,
                          wed_last_as_of_time: updated.wed_last_as_of_time,
                          wed_last_refreshed_at: updated.wed_last_refreshed_at,
                        }
                      : item,
                  ),
                );
              }}
              onOpenKline={(stock, list, index) =>
                setKlineTarget({ market: 'ashare', stock, list, index })
              }
            />
          </div>
        </div>
      ) : (
        <div className="flex-1 flex overflow-hidden">
          <HistorySidebar
            batches={batches}
            standaloneRuns={standaloneRuns}
            strategies={strategies}
            selection={selection}
            onSelectBatch={handleSelectBatch}
            onSelectRun={handleSelectRun}
            onDeleteBatch={handleDeleteBatch}
            onDeleteRun={handleDeleteRun}
          />

          <main className="flex-1 overflow-y-auto">
            <div className="max-w-[1480px] mx-auto p-4 space-y-3.5">
              {/* Top Parameter Control Panel */}
              <ParameterPanel
                market={market}
                onMarketChange={setMarket}
                strategies={strategies}
                selectedStrategies={currentSelectedStrategies}
                onSelectedStrategiesChange={handleSelectedStrategiesChange}
                ashareParams={ashareParams}
                onAshareParamsChange={setAshareParams}
                usParams={usParams}
                onUsParamsChange={setUsParams}
                isRunning={isRunning}
                onStartRun={handleStartRun}
                onCancelRun={handleCancelRun}
              />

              {/* Error Banner */}
              {errorBanner && (
                <div className="rounded-xl bg-crimson-bg px-4 py-3 text-xs text-crimson shadow-card flex items-center justify-between">
                  <span>{errorBanner}</span>
                  <button
                    type="button"
                    onClick={() => setErrorBanner(null)}
                    className="text-crimson hover:underline ml-4 font-medium cursor-pointer"
                  >
                    关闭
                  </button>
                </div>
              )}

              {/* Live Task Progress */}
              {activeTask && (
                <TaskProgressBar
                  task={activeTask}
                  strategies={strategies}
                  onDismiss={() => setActiveTask(null)}
                />
              )}

              {/* Dashboard Body: Batch View OR Single Run View */}
              {batchDetail ? (
                <BatchDashboard
                  batch={batchDetail}
                  strategies={strategies}
                  colorScheme={colorScheme}
                  activeTab={batchActiveTab}
                  onActiveTabChange={setBatchActiveTab}
                  onSelectStock={(stock, list, index) =>
                    setKlineTarget({
                      market: batchDetail.market,
                      stock,
                      asOf: batchDetail.created_at,
                      list,
                      index,
                    })
                  }
                  onInspectAppearance={(stock, asOf) =>
                    setAppearanceTarget({
                      market: batchDetail.market,
                      symbol: String(stock.code || stock.symbol || ''),
                      name: String(stock.name || ''),
                      asOf: asOf || batchDetail.created_at,
                      stock,
                    })
                  }
                  onOpenLongbridgeSyncForRun={(childRun) =>
                    setLongbridgeTarget({ kind: 'run', run: childRun })
                  }
                  onOpenLongbridgeSyncForBatch={(minHits) =>
                    setLongbridgeTarget({ kind: 'batch', batch: batchDetail, minHits })
                  }
                  onAddStocksToTheme={(stocks) =>
                    setPendingThemeStocks({
                      market: batchDetail.market,
                      stocks,
                    })
                  }
                />
              ) : runDetail ? (
                <div className="space-y-3.5">
                  <div className="flex flex-wrap items-center justify-between gap-2 px-0.5">
                    <div className="flex items-center gap-2">
                      <BarChart3 className="w-4 h-4 text-ink-secondary" />
                      <h2 className="text-sm font-semibold text-ink tabular-nums">
                        运行记录 #{runDetail.id} ·{' '}
                        {runDetail.market === 'ashare' ? 'A 股' : '美股'}{' '}
                        {getStrategyName(runDetail.strategy, strategies)}
                      </h2>
                    </div>
                    <span className="text-xs text-ink-muted">
                      点击表格任意行查看交互式 K 线与 MA5~MA200 均线，或勾选加入细分主题
                    </span>
                  </div>

                  <FunnelAndCharts run={runDetail} strategies={strategies} />

                  <ResultsTable
                    run={runDetail}
                    strategies={strategies}
                    colorScheme={colorScheme}
                    onSelectStock={(stock, list, index) =>
                      setKlineTarget({
                        market: runDetail.market,
                        stock,
                        asOf: runDetail.created_at,
                        list,
                        index,
                      })
                    }
                    onInspectAppearance={(stock) =>
                      setAppearanceTarget({
                        market: runDetail.market,
                        symbol: String(stock.code || stock.symbol || ''),
                        name: String(stock.name || ''),
                        asOf: runDetail.created_at,
                        stock,
                      })
                    }
                    onOpenLongbridgeSync={() =>
                      setLongbridgeTarget({ kind: 'run', run: runDetail })
                    }
                    onAddStocksToTheme={(stocks) =>
                      setPendingThemeStocks({
                        market: runDetail.market,
                        stocks,
                      })
                    }
                  />
                </div>
              ) : (
                <div className="rounded-xl bg-surface shadow-card py-20 text-center space-y-2.5">
                  <Radar className="w-7 h-7 text-brand mx-auto" />
                  <div className="text-sm font-semibold text-ink">尚未选定运行记录</div>
                  <p className="text-xs text-ink-secondary max-w-md mx-auto leading-relaxed">
                    在上方选择 A 股或美股市场并勾选一个或多个策略，点击「一键运行」，系统将共享拉取行情与日线，自动生成各策略筛选漏斗与多策略共振看板。
                  </p>
                </div>
              )}
            </div>
          </main>
        </div>
      )}

      {/* K-Line Modal */}
      {klineTarget && (
        <KlineModal
          market={klineTarget.market}
          stock={klineTarget.stock}
          stocks={klineTarget.list}
          currentIndex={klineTarget.index}
          onNavigate={(nextIndex) => {
            setKlineTarget((prev) => {
              if (!prev || !prev.list || !prev.list[nextIndex]) return prev;
              return { ...prev, stock: prev.list[nextIndex], index: nextIndex };
            });
          }}
          asOf={klineTarget.asOf}
          colorScheme={colorScheme}
          disableKeyboard={Boolean(pendingThemeStocks)}
          onAddToTheme={() => {
            const sym = String(klineTarget.stock.code || klineTarget.stock.symbol || '').trim();
            if (!sym) return;
            setPendingThemeStocks({
              market: klineTarget.market,
              stocks: [
                {
                  symbol: sym,
                  name: String(klineTarget.stock.name || ''),
                },
              ],
            });
          }}
          onClose={() => setKlineTarget(null)}
          onInspectAppearance={() => {
            const current = klineTarget;
            setKlineTarget(null);
            setAppearanceTarget({
              market: current.market,
              symbol: String(current.stock.code || current.stock.symbol || ''),
              name: String(current.stock.name || ''),
              asOf: current.asOf,
              stock: current.stock,
            });
          }}
        />
      )}

      {/* 30-Day Appearance History Modal */}
      {appearanceTarget && (
        <AppearanceHistoryModal
          market={appearanceTarget.market}
          symbol={appearanceTarget.symbol}
          name={appearanceTarget.name}
          asOf={appearanceTarget.asOf}
          strategies={strategies}
          colorScheme={colorScheme}
          onClose={() => setAppearanceTarget(null)}
          onOpenKline={
            appearanceTarget.stock
              ? () => {
                  setKlineTarget({
                    market: appearanceTarget.market,
                    stock: appearanceTarget.stock!,
                    asOf: appearanceTarget.asOf,
                  });
                }
              : undefined
          }
        />
      )}

      {/* Longbridge Sync Modal (Single Run or Batch Resonance) */}
      {longbridgeTarget && longbridgeTarget.kind === 'run' && longbridgeTarget.run.market === 'us' && (
        <LongbridgeSyncModal
          run={longbridgeTarget.run}
          onClose={() => setLongbridgeTarget(null)}
        />
      )}
      {longbridgeTarget &&
        longbridgeTarget.kind === 'batch' &&
        longbridgeTarget.batch.market === 'us' && (
          <LongbridgeSyncModal
            batch={longbridgeTarget.batch}
            initialMinHits={longbridgeTarget.minHits}
            onClose={() => setLongbridgeTarget(null)}
          />
        )}

      {/* Add To Theme Modal */}
      {pendingThemeStocks && (
        <AddToThemeModal
          market={pendingThemeStocks.market}
          stocks={pendingThemeStocks.stocks}
          onClose={() => setPendingThemeStocks(null)}
          onAdded={() => {
            if (activeTab === 'tuesday' && tuesdayDetail?.id) {
              void loadTuesdayRunDetail(tuesdayDetail.id);
            } else if (activeTab === 'wednesday' && wednesdayDetail?.id) {
              void loadWednesdayRunDetail(wednesdayDetail.id);
            } else if (batchDetail?.id) {
              void loadBatchDetail(batchDetail.id, batchActiveTab);
            } else if (runDetail?.id) {
              void loadRunDetail(runDetail.id);
            }
          }}
          onNavigateToTheme={(targetMarket, targetThemeId) => {
            setKlineTarget(null);
            setThemeTarget({ market: targetMarket, themeId: targetThemeId });
            setActiveTab('themes');
          }}
        />
      )}
    </div>
  );
};

export default App;
