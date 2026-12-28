import React, { useCallback, useEffect, useRef, useState } from 'react';
import { createChart, ColorType, LineStyle, type IChartApi } from 'lightweight-charts';
import {
  AlertCircle,
  CalendarDays,
  ChevronLeft,
  ChevronRight,
  ExternalLink,
  Keyboard,
  Loader2,
  Lock,
  Unlock,
  X,
} from 'lucide-react';
import { api, openExternalURL } from '../api/client';
import {
  KLINE_MA_CONFIG,
  PATTERN_BADGE_CLASSES,
  UI_TOKENS,
  WEEKLY_KLINE_MA_CONFIG,
} from '../styles/tokens';
import type {
  AppearanceStats,
  ColorScheme,
  KlineIntervalType,
  KlineResponse,
  MarketType,
  StockRow,
} from '../types/screener';
import { getAppearanceBadgeTone } from './AppearanceBadge';

const NAV_HINT_DISMISSED_KEY = 'givememoney.klineNavHintDismissed.v2';
const ZOOM_LOCKED_KEY = 'givememoney.klineZoomLocked.v1';
const ZOOM_LOCKED_SPANS_KEY = 'givememoney.klineZoomSpans.v1';

const MIN_VISIBLE_BARS = 10;
const RIGHT_MARGIN_BARS = 4;
const ZOOM_IN_FACTOR = 0.8;
const ZOOM_OUT_FACTOR = 1.25;

type LockedSpanMap = Partial<Record<KlineIntervalType, number>>;

function readNavHintDismissed(): boolean {
  try {
    return window.localStorage.getItem(NAV_HINT_DISMISSED_KEY) === '1';
  } catch {
    return false;
  }
}

function readZoomLocked(): boolean {
  try {
    return window.localStorage.getItem(ZOOM_LOCKED_KEY) === '1';
  } catch {
    return false;
  }
}

function readZoomSpans(): LockedSpanMap {
  try {
    const raw = window.localStorage.getItem(ZOOM_LOCKED_SPANS_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as Record<string, unknown>;
    const out: LockedSpanMap = {};
    for (const key of ['daily', 'weekly'] as const) {
      const val = parsed?.[key];
      if (typeof val === 'number' && Number.isFinite(val) && val >= MIN_VISIBLE_BARS) {
        out[key] = val;
      }
    }
    return out;
  } catch {
    return {};
  }
}

function writeZoomSpans(spans: LockedSpanMap): void {
  try {
    window.localStorage.setItem(ZOOM_LOCKED_SPANS_KEY, JSON.stringify(spans));
  } catch {
    // ignore storage errors
  }
}

function clearZoomSpans(): void {
  try {
    window.localStorage.removeItem(ZOOM_LOCKED_SPANS_KEY);
  } catch {
    // ignore storage errors
  }
}

interface KlineModalProps {
  market: MarketType;
  stock: StockRow;
  stocks?: StockRow[];
  currentIndex?: number;
  onNavigate?: (index: number) => void;
  asOf?: string;
  colorScheme: ColorScheme;
  onClose: () => void;
  onInspectAppearance?: () => void;
  staticKlineLoader?: (interval: KlineIntervalType, stock?: StockRow) => Promise<KlineResponse>;
  externalUrl?: string;
  externalLabel?: string;
  hideAppearanceFetch?: boolean;
}

export const KlineModal: React.FC<KlineModalProps> = ({
  market,
  stock,
  stocks,
  currentIndex,
  onNavigate,
  asOf,
  colorScheme,
  onClose,
  onInspectAppearance,
  staticKlineLoader,
  externalUrl,
  externalLabel = '外部行情',
  hideAppearanceFetch = false,
}) => {
  const symbol = String(stock.code || stock.symbol || '');
  const listLength = stocks?.length ?? 0;
  const resolvedIndex =
    typeof currentIndex === 'number' && currentIndex >= 0 && currentIndex < listLength
      ? currentIndex
      : -1;
  const canNavigate = Boolean(onNavigate && listLength > 1 && resolvedIndex >= 0);

  const chartContainerRef = useRef<HTMLDivElement | null>(null);
  const chartRef = useRef<IChartApi | null>(null);
  const klineCacheRef = useRef<Map<string, KlineResponse>>(new Map());
  // Keep initial interval based on the first opened stock; preserve user choice while flipping.
  const [interval, setInterval] = useState<KlineIntervalType>(() =>
    String(stock.pattern_tag || '').startsWith('周线') ? 'weekly' : 'daily',
  );
  const [data, setData] = useState<KlineResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [enabledDailyMa, setEnabledDailyMa] = useState<Record<string, boolean>>(() =>
    Object.fromEntries(KLINE_MA_CONFIG.map((m) => [m.key, m.defaultOn])),
  );
  const [enabledWeeklyMa, setEnabledWeeklyMa] = useState<Record<string, boolean>>(() =>
    Object.fromEntries(WEEKLY_KLINE_MA_CONFIG.map((m) => [m.key, m.defaultOn])),
  );
  const [fetchedAppearance, setFetchedAppearance] = useState<AppearanceStats | null>(null);
  const [navHintDismissed, setNavHintDismissed] = useState<boolean>(readNavHintDismissed);
  const [zoomLocked, setZoomLocked] = useState<boolean>(readZoomLocked);
  const dataRef = useRef<KlineResponse | null>(data);
  dataRef.current = data;
  const intervalRef = useRef<KlineIntervalType>(interval);
  intervalRef.current = interval;
  const zoomLockedRef = useRef<boolean>(zoomLocked);
  zoomLockedRef.current = zoomLocked;
  const lockedSpansRef = useRef<LockedSpanMap>(zoomLocked ? readZoomSpans() : {});
  const appearanceStats = stock.appearance_30d ?? fetchedAppearance;

  const dismissNavHint = useCallback(() => {
    setNavHintDismissed(true);
    try {
      window.localStorage.setItem(NAV_HINT_DISMISSED_KEY, '1');
    } catch {
      // ignore storage errors
    }
  }, []);

  const toggleZoomLock = useCallback(() => {
    const next = !zoomLockedRef.current;
    zoomLockedRef.current = next;
    setZoomLocked(next);
    try {
      window.localStorage.setItem(ZOOM_LOCKED_KEY, next ? '1' : '0');
    } catch {
      // ignore storage errors
    }
    if (next) {
      const range = chartRef.current?.timeScale().getVisibleLogicalRange();
      if (range && Number.isFinite(range.to - range.from) && range.to - range.from > 0) {
        lockedSpansRef.current[intervalRef.current] = Math.max(
          MIN_VISIBLE_BARS,
          range.to - range.from,
        );
        writeZoomSpans(lockedSpansRef.current);
      }
    } else {
      lockedSpansRef.current = {};
      clearZoomSpans();
    }
  }, []);

  const handleGoPrev = useCallback(() => {
    if (!canNavigate || !onNavigate) return;
    const prevIdx = (resolvedIndex - 1 + listLength) % listLength;
    onNavigate(prevIdx);
  }, [canNavigate, onNavigate, resolvedIndex, listLength]);

  const handleGoNext = useCallback(() => {
    if (!canNavigate || !onNavigate) return;
    const nextIdx = (resolvedIndex + 1) % listLength;
    onNavigate(nextIdx);
  }, [canNavigate, onNavigate, resolvedIndex, listLength]);

  const handleZoom = useCallback((direction: 'in' | 'out') => {
    const chart = chartRef.current;
    const currentData = dataRef.current;
    if (!chart || !currentData || currentData.candles.length === 0) return;

    const timeScale = chart.timeScale();
    const range = timeScale.getVisibleLogicalRange();
    if (!range) return;

    const currentSpan = range.to - range.from;
    if (!Number.isFinite(currentSpan) || currentSpan <= 0) return;

    const len = currentData.candles.length;
    const maxSpan = Math.max(len + 8, MIN_VISIBLE_BARS);
    const factor = direction === 'in' ? ZOOM_IN_FACTOR : ZOOM_OUT_FACTOR;
    const nextSpan = Math.min(maxSpan, Math.max(MIN_VISIBLE_BARS, currentSpan * factor));

    let nextTo: number = range.to;
    let nextFrom: number = nextTo - nextSpan;
    if (nextFrom < -RIGHT_MARGIN_BARS && nextTo < len + RIGHT_MARGIN_BARS) {
      const shift = Math.min(-RIGHT_MARGIN_BARS - nextFrom, len + RIGHT_MARGIN_BARS - nextTo);
      nextFrom += shift;
      nextTo += shift;
    }

    timeScale.setVisibleLogicalRange({ from: nextFrom, to: nextTo });

    if (zoomLockedRef.current) {
      lockedSpansRef.current[intervalRef.current] = nextSpan;
      writeZoomSpans(lockedSpansRef.current);
    }
  }, []);

  useEffect(() => {
    setFetchedAppearance(null);
    if (stock.appearance_30d || hideAppearanceFetch) return;
    let active = true;
    api
      .getStockAppearances(market, symbol, asOf, 30)
      .then((res) => {
        if (active) setFetchedAppearance(res.summary);
      })
      .catch(() => {
        // non-blocking enrichment
      });
    return () => {
      active = false;
    };
  }, [market, symbol, asOf, stock.appearance_30d, hideAppearanceFetch]);

  const maConfig = interval === 'weekly' ? WEEKLY_KLINE_MA_CONFIG : KLINE_MA_CONFIG;
  const enabledMa = interval === 'weekly' ? enabledWeeklyMa : enabledDailyMa;
  const setEnabledMa = interval === 'weekly' ? setEnabledWeeklyMa : setEnabledDailyMa;

  useEffect(() => {
    let active = true;
    const cacheKey = `${market}|${symbol}|${interval}`;
    const cached = klineCacheRef.current.get(cacheKey);
    if (cached) {
      setData(cached);
      setError(null);
      setLoading(false);
    } else {
      setLoading(true);
      setError(null);
      const promise = staticKlineLoader
        ? staticKlineLoader(interval, stock)
        : api.getKline(market, symbol, interval);
      promise
        .then((res) => {
          klineCacheRef.current.set(cacheKey, res);
          if (active) setData(res);
        })
        .catch((err: unknown) => {
          if (active) setError(err instanceof Error ? err.message : '加载 K 线失败');
        })
        .finally(() => {
          if (active) setLoading(false);
        });
    }

    return () => {
      active = false;
    };
  }, [market, symbol, interval, staticKlineLoader, stock]);

  // Silently preload the next stock's K-line for the current interval
  useEffect(() => {
    if (!canNavigate || !stocks || loading) return;
    const nextStock = stocks[(resolvedIndex + 1) % listLength];
    if (!nextStock) return;
    const nextSym = String(nextStock.code || nextStock.symbol || '');
    if (!nextSym || nextSym === symbol) return;
    const nextCacheKey = `${market}|${nextSym}|${interval}`;
    if (klineCacheRef.current.has(nextCacheKey)) return;

    let cancelled = false;
    const timer = window.setTimeout(() => {
      if (cancelled) return;
      const promise = staticKlineLoader
        ? staticKlineLoader(interval, nextStock)
        : api.getKline(market, nextSym, interval);
      promise
        .then((res) => {
          if (!cancelled) {
            klineCacheRef.current.set(nextCacheKey, res);
          }
        })
        .catch(() => {
          // non-blocking preload failure
        });
    }, 120);

    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [canNavigate, stocks, resolvedIndex, listLength, loading, market, symbol, interval, staticKlineLoader]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        onClose();
        return;
      }
      if (e.altKey || e.ctrlKey || e.metaKey) return;
      const target = e.target as HTMLElement | null;
      const tag = target?.tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target?.isContentEditable) {
        return;
      }
      if (e.key === 'ArrowLeft') {
        if (!canNavigate) return;
        e.preventDefault();
        handleGoPrev();
      } else if (e.key === 'ArrowRight') {
        if (!canNavigate) return;
        e.preventDefault();
        handleGoNext();
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        handleZoom('in');
      } else if (e.key === 'ArrowDown') {
        e.preventDefault();
        handleZoom('out');
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [onClose, canNavigate, handleGoPrev, handleGoNext, handleZoom]);

  useEffect(() => {
    if (!data || !chartContainerRef.current) return;

    const upHex = colorScheme === 'cn' ? UI_TOKENS.crimson : UI_TOKENS.emerald;
    const downHex = colorScheme === 'cn' ? UI_TOKENS.emerald : UI_TOKENS.crimson;

    const chart = createChart(chartContainerRef.current, {
      layout: {
        background: { type: ColorType.Solid, color: UI_TOKENS.surface },
        textColor: UI_TOKENS.inkSecondary,
        fontFamily: UI_TOKENS.fontMono,
      },
      grid: {
        vertLines: { color: '#F4F4F5' },
        horzLines: { color: '#F4F4F5' },
      },
      crosshair: {
        mode: 0,
        vertLine: { color: '#A1A1AA', labelBackgroundColor: UI_TOKENS.brand },
        horzLine: { color: '#A1A1AA', labelBackgroundColor: UI_TOKENS.brand },
      },
      rightPriceScale: { borderColor: UI_TOKENS.hairline },
      timeScale: { borderColor: UI_TOKENS.hairline, timeVisible: false },
      width: chartContainerRef.current.clientWidth,
      height: 440,
    });

    const candleSeries = chart.addCandlestickSeries({
      upColor: upHex,
      downColor: downHex,
      borderVisible: false,
      wickUpColor: upHex,
      wickDownColor: downHex,
    });

    candleSeries.setData(
      data.candles.map((c) => ({
        time: c.time,
        open: c.open,
        high: c.high,
        low: c.low,
        close: c.close,
      })),
    );

    // Structural stop-loss & pivot horizontal price lines
    const structStop =
      typeof stock.stop_loss_struct === 'number' ? stock.stop_loss_struct : null;
    if (structStop) {
      candleSeries.createPriceLine({
        price: structStop,
        color: UI_TOKENS.ochre,
        lineWidth: 2,
        lineStyle: LineStyle.Dashed,
        axisLabelVisible: true,
        title: `结构止损 ${structStop.toFixed(2)}`,
      });
    }

    const pivotPrice = typeof stock.pivot_price === 'number' ? stock.pivot_price : null;
    if (pivotPrice) {
      candleSeries.createPriceLine({
        price: pivotPrice,
        color: '#0284C7',
        lineWidth: 1,
        lineStyle: LineStyle.Dotted,
        axisLabelVisible: true,
        title: `关键枢轴 ${pivotPrice.toFixed(2)}`,
      });
    }

    // 7% stop-loss horizontal price line
    const stopPrice =
      typeof stock.stop_loss_7pct === 'number' ? stock.stop_loss_7pct : data.stop_loss_7pct;
    if (stopPrice) {
      candleSeries.createPriceLine({
        price: stopPrice,
        color: UI_TOKENS.crimson,
        lineWidth: 1,
        lineStyle: LineStyle.Dashed,
        axisLabelVisible: true,
        title: `7%止损 ${stopPrice.toFixed(2)}`,
      });
    }

    // Volume histogram overlay at bottom (soft opacity on pure white)
    const volSeries = chart.addHistogramSeries({
      priceFormat: { type: 'volume' },
      priceScaleId: '',
    });
    volSeries.priceScale().applyOptions({
      scaleMargins: { top: 0.82, bottom: 0 },
    });
    volSeries.setData(
      data.candles.map((c) => ({
        time: c.time,
        value: c.volume,
        color: c.close >= c.open ? `${upHex}40` : `${downHex}40`,
      })),
    );

    // Moving average lines
    for (const cfg of maConfig) {
      if (!enabledMa[cfg.key]) continue;
      const pts = data.ma[cfg.key];
      if (!pts || pts.length === 0) continue;
      const line = chart.addLineSeries({
        color: cfg.color,
        lineWidth: cfg.key === 'ma200' || cfg.key === 'ma50' || cfg.key === 'ma30' ? 2 : 1,
        priceLineVisible: false,
        lastValueVisible: false,
      });
      line.setData(pts);
    }

    chartRef.current = chart;

    // Show locked span if enabled, or latest ~130 daily bars / ~75 weekly bars by default
    const len = data.candles.length;
    const defaultSpan = interval === 'weekly' ? 75 : 130;
    const savedSpan = zoomLockedRef.current ? lockedSpansRef.current[interval] : undefined;
    const targetSpan =
      typeof savedSpan === 'number' && Number.isFinite(savedSpan) && savedSpan > 0
        ? Math.max(MIN_VISIBLE_BARS, savedSpan)
        : null;

    if (targetSpan !== null) {
      if (len + RIGHT_MARGIN_BARS > targetSpan) {
        chart.timeScale().setVisibleLogicalRange({
          from: len + RIGHT_MARGIN_BARS - targetSpan,
          to: len + RIGHT_MARGIN_BARS,
        });
      } else {
        chart.timeScale().fitContent();
      }
    } else if (len > defaultSpan) {
      chart.timeScale().setVisibleLogicalRange({
        from: len - defaultSpan,
        to: len + RIGHT_MARGIN_BARS,
      });
    } else {
      chart.timeScale().fitContent();
    }

    const container = chartContainerRef.current;
    let interactionRaf = 0;
    const syncZoomSpanOnInteraction = () => {
      if (interactionRaf) window.cancelAnimationFrame(interactionRaf);
      interactionRaf = window.requestAnimationFrame(() => {
        interactionRaf = 0;
        if (!zoomLockedRef.current) return;
        const r = chart.timeScale().getVisibleLogicalRange();
        if (r && Number.isFinite(r.to - r.from) && r.to - r.from > 0) {
          lockedSpansRef.current[interval] = Math.max(MIN_VISIBLE_BARS, r.to - r.from);
          writeZoomSpans(lockedSpansRef.current);
        }
      });
    };
    container.addEventListener('wheel', syncZoomSpanOnInteraction, { passive: true });
    container.addEventListener('pointerup', syncZoomSpanOnInteraction, { passive: true });

    const handleResize = () => {
      if (chartContainerRef.current) {
        chart.applyOptions({ width: chartContainerRef.current.clientWidth });
      }
    };
    window.addEventListener('resize', handleResize);
    return () => {
      window.removeEventListener('resize', handleResize);
      container.removeEventListener('wheel', syncZoomSpanOnInteraction);
      container.removeEventListener('pointerup', syncZoomSpanOnInteraction);
      if (interactionRaf) window.cancelAnimationFrame(interactionRaf);
      chartRef.current = null;
      chart.remove();
    };
  }, [
    data,
    enabledMa,
    maConfig,
    interval,
    colorScheme,
    stock.stop_loss_7pct,
    stock.stop_loss_struct,
    stock.pivot_price,
  ]);

  const hasClose = typeof stock.close === 'number' && Number.isFinite(stock.close);
  const hasChangePct =
    typeof stock.change_pct === 'number' && Number.isFinite(stock.change_pct);
  const hasStop7 =
    typeof stock.stop_loss_7pct === 'number' && Number.isFinite(stock.stop_loss_7pct);
  const chg = hasChangePct ? Number(stock.change_pct) : 0;
  const upText = colorScheme === 'cn' ? 'text-crimson' : 'text-emerald';
  const downText = colorScheme === 'cn' ? 'text-emerald' : 'text-crimson';
  const chgClass = chg > 0 ? upText : chg < 0 ? downText : 'text-ink-secondary';
  const badgeClass =
    PATTERN_BADGE_CLASSES[stock.pattern_tag] || 'bg-subtle text-ink-secondary';

  return (
    <div
      className="fixed inset-0 z-50 bg-zinc-900/30 flex items-center justify-center p-4"
      onClick={onClose}
      role="dialog"
      aria-modal="true"
      aria-label={`${symbol} ${stock.name} K线详情`}
    >
      <div
        className="w-full max-w-5xl rounded-xl bg-surface shadow-modal overflow-hidden"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="px-5 py-3.5 border-b border-hairline flex items-center justify-between gap-4">
          <div className="flex items-center gap-3 flex-wrap min-w-0">
            <span className="font-mono text-base font-bold text-ink">{symbol}</span>
            <span className="text-sm font-medium text-ink-secondary">{stock.name}</span>
            {stock.pattern_tag && (
              <span
                className={`inline-flex items-center text-[11px] font-medium px-2.5 py-0.5 rounded-full ${badgeClass}`}
              >
                {stock.pattern_tag}
              </span>
            )}
            {data && (
              <span className="text-[11px] text-ink-muted">数据源：{data.source}</span>
            )}
          </div>
          <div className="flex items-center gap-2 shrink-0">
            {canNavigate && (
              <div
                className="inline-flex items-center rounded-lg border border-control bg-canvas/60 p-0.5"
                role="group"
                aria-label="切换上一只或下一只股票"
              >
                <button
                  type="button"
                  onClick={handleGoPrev}
                  title="上一只 (←)"
                  aria-label="上一只股票"
                  className="inline-flex items-center gap-0.5 h-6 px-2 rounded-md text-[11px] font-medium text-ink-secondary hover:text-ink hover:bg-surface transition-colors cursor-pointer"
                >
                  <ChevronLeft className="w-3.5 h-3.5" />
                  上一只
                </button>
                <span className="px-2 font-mono text-[11px] font-semibold tabular-nums text-ink-secondary select-none">
                  {resolvedIndex + 1} / {listLength}
                </span>
                <button
                  type="button"
                  onClick={handleGoNext}
                  title="下一只 (→)"
                  aria-label="下一只股票"
                  className="inline-flex items-center gap-0.5 h-6 px-2 rounded-md text-[11px] font-medium text-ink-secondary hover:text-ink hover:bg-surface transition-colors cursor-pointer"
                >
                  下一只
                  <ChevronRight className="w-3.5 h-3.5" />
                </button>
              </div>
            )}
            <button
              type="button"
              onClick={toggleZoomLock}
              aria-pressed={zoomLocked}
              aria-label="锁定缩放"
              title={
                zoomLocked
                  ? '已锁定缩放比例：切换股票时保留当前缩放（点击取消锁定）'
                  : '锁定缩放比例：点击后切换股票将保留当前 K 线缩放'
              }
              className={`inline-flex items-center justify-center gap-1 h-7 min-w-7 px-2 rounded-lg border text-[11px] font-medium transition-colors cursor-pointer ${
                zoomLocked
                  ? 'border-brand bg-brand text-white hover:bg-brand-hover'
                  : 'border-control bg-surface text-ink-secondary hover:text-ink hover:bg-row-hover'
              }`}
            >
              {zoomLocked ? (
                <Lock className="w-3.5 h-3.5" aria-hidden="true" />
              ) : (
                <Unlock className="w-3.5 h-3.5" aria-hidden="true" />
              )}
              <span className="hidden sm:inline">锁定缩放</span>
            </button>
            {externalUrl && (
              <a
                href={externalUrl}
                onClick={(e) => {
                  e.preventDefault();
                  void openExternalURL(externalUrl);
                }}
                className="inline-flex items-center gap-1 h-7 px-2.5 rounded-lg border border-control bg-surface hover:bg-row-hover text-[11px] font-medium text-ink-secondary hover:text-ink transition-colors"
              >
                {externalLabel}
                <ExternalLink className="w-3 h-3" />
              </a>
            )}
            <button
              type="button"
              onClick={onClose}
              aria-label="关闭 K 线弹窗"
              className="p-1.5 rounded-lg text-ink-muted hover:text-ink hover:bg-subtle transition-colors cursor-pointer"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        {/* One-time dismissible keyboard shortcut hint */}
        {!navHintDismissed && (
          <div className="px-5 py-2 bg-brand-tint/70 border-b border-brand-border/60 flex items-center justify-between gap-3 text-xs text-ink">
            <div className="flex items-center gap-2 min-w-0 flex-wrap">
              <Keyboard className="w-3.5 h-3.5 text-brand shrink-0" aria-hidden="true" />
              <span>
                {canNavigate ? (
                  <>
                    小提示：按
                    <kbd className="mx-1 px-1.5 py-0.5 rounded bg-surface border border-control font-mono text-[11px] font-semibold text-ink">
                      ←
                    </kbd>
                    /
                    <kbd className="mx-1 px-1.5 py-0.5 rounded bg-surface border border-control font-mono text-[11px] font-semibold text-ink">
                      →
                    </kbd>
                    切换上一只 / 下一只股票（首尾循环），按
                    <kbd className="mx-1 px-1.5 py-0.5 rounded bg-surface border border-control font-mono text-[11px] font-semibold text-ink">
                      ↑
                    </kbd>
                    /
                    <kbd className="mx-1 px-1.5 py-0.5 rounded bg-surface border border-control font-mono text-[11px] font-semibold text-ink">
                      ↓
                    </kbd>
                    放大 / 缩小 K 线图。
                  </>
                ) : (
                  <>
                    小提示：按
                    <kbd className="mx-1 px-1.5 py-0.5 rounded bg-surface border border-control font-mono text-[11px] font-semibold text-ink">
                      ↑
                    </kbd>
                    /
                    <kbd className="mx-1 px-1.5 py-0.5 rounded bg-surface border border-control font-mono text-[11px] font-semibold text-ink">
                      ↓
                    </kbd>
                    放大 / 缩小 K 线图，点击右上角锁图标可保留缩放比例。
                  </>
                )}
              </span>
            </div>
            <button
              type="button"
              onClick={dismissNavHint}
              className="shrink-0 px-2.5 py-1 rounded-md text-[11px] font-medium text-brand hover:bg-surface border border-brand-border/70 transition-colors cursor-pointer"
            >
              不再提醒
            </button>
          </div>
        )}

        {/* Metrics strip */}
        <div className="px-5 py-2.5 bg-canvas/70 border-b border-hairline flex flex-wrap items-center gap-x-6 gap-y-1 text-xs font-mono tabular-nums text-ink-secondary">
          {hasClose && (
            <span>
              <span className="font-sans text-ink-muted">收盘：</span>
              <strong className="text-ink font-semibold">{Number(stock.close).toFixed(2)}</strong>
            </span>
          )}
          {hasChangePct && (
            <span>
              <span className="font-sans text-ink-muted">涨跌：</span>
              <strong className={`font-semibold ${chgClass}`}>
                {chg > 0 ? `+${chg.toFixed(2)}%` : `${chg.toFixed(2)}%`}
              </strong>
            </span>
          )}
          {typeof stock.setup_score === 'number' && (
            <span>
              <span className="font-sans text-ink-muted">形态评分：</span>
              <strong className="text-brand font-semibold">{stock.setup_score.toFixed(1)}</strong>
            </span>
          )}
          {typeof stock.chart_quality_score === 'number' && (
            <span>
              <span className="font-sans text-ink-muted">画质：</span>
              <strong className="text-emerald font-semibold">
                {stock.chart_quality_score.toFixed(0)}
              </strong>
            </span>
          )}
          {typeof stock.rs_score === 'number' && (
            <span>
              <span className="font-sans text-ink-muted">RS评分：</span>
              <strong className="text-ink font-semibold">{stock.rs_score.toFixed(1)}</strong>
            </span>
          )}
          {typeof stock.aligned_days === 'number' && (
            <span>
              <span className="font-sans text-ink-muted">均线齐头：</span>
              <strong className="text-ink font-semibold">{stock.aligned_days}日</strong>
            </span>
          )}
          {typeof stock.pct_from_52w_high === 'number' && (
            <span>
              <span className="font-sans text-ink-muted">距52周高：</span>
              <strong className="text-ink font-semibold">
                {stock.pct_from_52w_high.toFixed(1)}%
              </strong>
            </span>
          )}
          {typeof stock.vol_contraction_ratio === 'number' && (
            <span>
              <span className="font-sans text-ink-muted">VCP收敛比：</span>
              <strong className="text-brand font-semibold">{stock.vol_contraction_ratio}</strong>
            </span>
          )}
          {typeof stock.stop_loss_struct === 'number' && (
            <span>
              <span className="font-sans text-ink-muted">结构止损：</span>
              <strong className="text-ochre font-semibold">
                {stock.stop_loss_struct.toFixed(2)}
              </strong>
            </span>
          )}
          {hasStop7 && (
            <span>
              <span className="font-sans text-ink-muted">7%止损：</span>
              <strong className="text-crimson font-semibold">
                {Number(stock.stop_loss_7pct).toFixed(2)}
              </strong>
            </span>
          )}
          {appearanceStats && appearanceStats.days_30d > 0 && (
            <button
              type="button"
              onClick={onInspectAppearance}
              title={`近 30 天去重上榜 ${appearanceStats.days_30d} 天 · 累计 ${appearanceStats.strategy_hits_30d} 策略次（点击查看明细）`}
              className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-mono tabular-nums transition-opacity hover:opacity-90 ${getAppearanceBadgeTone(appearanceStats.days_30d)} ${onInspectAppearance ? 'cursor-pointer' : 'cursor-default'}`}
            >
              <CalendarDays className="w-3 h-3" />
              30日 {appearanceStats.days_30d}
              {appearanceStats.observed_days_30d > 0
                ? `/${appearanceStats.observed_days_30d}`
                : ''}
              天
              {appearanceStats.streak_days >= 2 ? ` · 连${appearanceStats.streak_days}` : ''}
            </button>
          )}
          {stock.setup_detail && (
            <span className="font-sans text-[11px] text-ink-secondary">
              {String(stock.setup_detail)}
            </span>
          )}
        </div>

        {/* Interval & MA toggles */}
        <div className="px-5 py-2.5 border-b border-hairline flex flex-wrap items-center justify-between gap-2 bg-surface">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="text-[11px] font-medium text-ink-muted mr-1">均线叠加：</span>
            {maConfig.map((m) => (
              <button
                key={m.key}
                type="button"
                onClick={() => setEnabledMa((prev) => ({ ...prev, [m.key]: !prev[m.key] }))}
                className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg text-[11px] font-mono border transition-colors cursor-pointer ${
                  enabledMa[m.key]
                    ? 'bg-subtle text-ink border-control font-medium'
                    : 'bg-surface text-ink-muted border-hairline hover:text-ink-secondary'
                }`}
              >
                <span
                  className="w-2 h-2 rounded-full"
                  style={{ backgroundColor: enabledMa[m.key] ? m.color : '#CBD5E1' }}
                />
                {m.label}
              </button>
            ))}
          </div>

          <div
            className="inline-flex rounded-lg bg-subtle p-0.5"
            role="group"
            aria-label="切换K线周期"
          >
            <button
              type="button"
              onClick={() => setInterval('daily')}
              className={`px-2.5 py-1 rounded-md text-[11px] transition-all cursor-pointer ${
                interval === 'daily'
                  ? 'bg-surface text-brand font-semibold shadow-xs'
                  : 'text-ink-secondary hover:text-ink font-medium'
              }`}
            >
              日线
            </button>
            <button
              type="button"
              onClick={() => setInterval('weekly')}
              className={`px-2.5 py-1 rounded-md text-[11px] transition-all cursor-pointer ${
                interval === 'weekly'
                  ? 'bg-surface text-brand font-semibold shadow-xs'
                  : 'text-ink-secondary hover:text-ink font-medium'
              }`}
            >
              周线
            </button>
          </div>
        </div>

        {/* Chart Area */}
        <div className="p-4 bg-surface">
          {loading ? (
            <div
              key="kline-loading"
              className="h-[440px] flex flex-col items-center justify-center gap-2 text-ink-secondary text-xs"
            >
              <Loader2 className="w-5 h-5 animate-spin text-brand" />
              正在拉取历史日线并计算多周期均线...
            </div>
          ) : error ? (
            <div
              key="kline-error"
              className="h-[440px] flex flex-col items-center justify-center gap-3 text-crimson text-xs px-6 text-center"
            >
              <AlertCircle className="w-5 h-5" />
              <div>{error}</div>
              {externalUrl && (
                <a
                  href={externalUrl}
                  onClick={(e) => {
                    e.preventDefault();
                    void openExternalURL(externalUrl);
                  }}
                  className="inline-flex items-center gap-1.5 h-8 px-3.5 rounded-lg bg-brand hover:bg-brand-hover text-white text-xs font-medium transition-colors"
                >
                  {externalLabel}
                  <ExternalLink className="w-3.5 h-3.5" />
                </a>
              )}
            </div>
          ) : (
            <div key="kline-chart" ref={chartContainerRef} className="w-full h-[440px]" />
          )}
        </div>
      </div>
    </div>
  );
};
