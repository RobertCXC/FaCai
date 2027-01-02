import { useCallback, useEffect, useRef, useState } from 'react';
import { fetchLiveQuotes, type LiveQuote } from '../utils/liveQuotes';
import { toAshareTxSymbol } from '../utils/stockCode';
import { useAutoRefresh } from './useAutoRefresh';

export interface LiveQuoteTarget {
  code: string;
  tx_symbol?: string;
}

export interface UseLiveQuotesOptions {
  items: LiveQuoteTarget[];
  enabled?: boolean;
  intervalSec?: number;
  resetKey?: string | number | null;
  autoFetchKey?: string | number | null;
  useProxy?: boolean;
  errorMessage?: string;
}

export interface LiveQuoteRefreshOptions {
  skipIfInFlight?: boolean;
  itemsOverride?: LiveQuoteTarget[];
  merge?: boolean;
}

export interface SeedQuotesMeta {
  source?: string;
  updatedAt?: string;
  clearError?: boolean;
}

function buildQueryItems(rows: LiveQuoteTarget[]): Array<{ code: string; tx_symbol: string }> {
  const seen = new Set<string>();
  const queryItems: Array<{ code: string; tx_symbol: string }> = [];
  for (const r of rows) {
    const code = (r.code || '').trim();
    if (!code || seen.has(code)) continue;
    seen.add(code);
    queryItems.push({
      code,
      tx_symbol: r.tx_symbol || toAshareTxSymbol(code),
    });
  }
  return queryItems;
}

export function useLiveQuotes({
  items,
  enabled = true,
  intervalSec = 0,
  resetKey,
  autoFetchKey,
  useProxy = true,
  errorMessage = '实时行情获取失败',
}: UseLiveQuotesOptions) {
  const [quotes, setQuotes] = useState<Record<string, LiveQuote>>({});
  const [source, setSource] = useState<string>('');
  const [updatedAt, setUpdatedAt] = useState<string>('');
  const [loading, setLoading] = useState<boolean>(false);
  const [error, setError] = useState<string | null>(null);

  const itemsRef = useRef(items);
  itemsRef.current = items;
  const quotesRef = useRef<Record<string, LiveQuote>>({});
  const errorMessageRef = useRef(errorMessage);
  errorMessageRef.current = errorMessage;

  const reqRef = useRef<{
    id: number;
    controller: AbortController | null;
    inFlight: boolean;
  }>({ id: 0, controller: null, inFlight: false });
  const lastAutoFetchedKeyRef = useRef<string | number | null>(null);

  const reset = useCallback(() => {
    reqRef.current.controller?.abort();
    reqRef.current = { id: reqRef.current.id + 1, controller: null, inFlight: false };
    lastAutoFetchedKeyRef.current = null;
    quotesRef.current = {};
    setQuotes({});
    setSource('');
    setUpdatedAt('');
    setError(null);
    setLoading(false);
  }, []);

  const seedQuotes = useCallback(
    (next: Record<string, LiveQuote>, meta?: SeedQuotesMeta) => {
      quotesRef.current = next;
      setQuotes(next);
      if (meta?.source !== undefined) setSource(meta.source);
      if (meta?.updatedAt !== undefined) setUpdatedAt(meta.updatedAt);
      if (meta?.clearError) setError(null);
    },
    [],
  );

  const refresh = useCallback(
    async (opts?: LiveQuoteRefreshOptions) => {
      if (!enabled) return;
      const sourceItems = opts?.itemsOverride ?? itemsRef.current;
      const queryItems = buildQueryItems(sourceItems);
      if (queryItems.length === 0) return;
      if (opts?.skipIfInFlight && reqRef.current.inFlight) return;

      reqRef.current.controller?.abort();
      const controller = new AbortController();
      const reqId = reqRef.current.id + 1;
      reqRef.current = { id: reqId, controller, inFlight: true };
      setLoading(true);
      setError(null);

      try {
        const res = await fetchLiveQuotes(queryItems, useProxy, {
          signal: controller.signal,
        });
        if (reqRef.current.id !== reqId) return;
        const nextQuotes = opts?.merge
          ? { ...quotesRef.current, ...res.quotes }
          : res.quotes;
        quotesRef.current = nextQuotes;
        setQuotes(nextQuotes);
        setSource(res.source);
        setUpdatedAt(new Date().toLocaleTimeString('zh-CN', { hour12: false }));
      } catch (err: unknown) {
        if (
          reqRef.current.id !== reqId ||
          controller.signal.aborted ||
          (err instanceof DOMException && err.name === 'AbortError')
        ) {
          return;
        }
        setError(err instanceof Error ? err.message : errorMessageRef.current);
      } finally {
        if (reqRef.current.id === reqId) {
          reqRef.current.inFlight = false;
          setLoading(false);
        }
      }
    },
    [enabled, useProxy],
  );

  useEffect(() => {
    reset();
    return () => {
      reqRef.current.controller?.abort();
      reqRef.current.inFlight = false;
    };
  }, [resetKey, reset]);

  useEffect(() => {
    if (!enabled) {
      reqRef.current.controller?.abort();
      if (reqRef.current.inFlight) {
        reqRef.current.inFlight = false;
        setLoading(false);
      }
      return;
    }
    if (autoFetchKey == null || autoFetchKey === '') return;
    if (lastAutoFetchedKeyRef.current === autoFetchKey) return;
    let cancelled = false;
    void refresh().then(() => {
      if (!cancelled && !reqRef.current.controller?.signal.aborted) {
        lastAutoFetchedKeyRef.current = autoFetchKey;
      }
    });
    return () => {
      cancelled = true;
    };
  }, [enabled, autoFetchKey, refresh]);

  useAutoRefresh(
    (opts) => refresh(opts),
    intervalSec,
    enabled && items.length > 0,
  );

  return {
    quotes,
    quotesRef,
    source,
    updatedAt,
    loading,
    error,
    refresh,
    seedQuotes,
    reset,
  };
}
