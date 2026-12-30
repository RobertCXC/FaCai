import type {
  AShareRunParams,
  BatchDetail,
  BatchSummary,
  CharacterType,
  KlineResponse,
  LongbridgeStatus,
  LongbridgeSyncResponse,
  MarketType,
  RecognitionType,
  RelevanceType,
  RunDetail,
  RunSummary,
  StockAppearanceHistoryResponse,
  StockLookupResponse,
  StrategyInfo,
  TaskStatus,
  Theme,
  ThemeImportDuplicatePolicy,
  ThemeImportFormat,
  ThemeImportResponse,
  ThemeMarketType,
  ThemePushLongbridgeResponse,
  ThemeStockBatchCreateResponse,
  ThemeStockBatchItem,
  ThemeStockItem,
  TuesdayRefreshResponse,
  TuesdayRunDetail,
  TuesdayRunSummary,
  USRunParams,
  WednesdayRefreshResponse,
  WednesdayRunDetail,
  WednesdayRunSummary,
} from '../types/screener';

export interface APIInfo {
  baseUrl: string;
  token: string;
}

interface WailsAppBridge {
  GetAPIInfo: () => Promise<APIInfo>;
  OpenExternalURL: (rawURL: string) => Promise<void>;
  SaveFileDialog: (defaultFilename: string, content: string) => Promise<string>;
}

declare global {
  interface Window {
    go?: {
      main?: {
        App?: WailsAppBridge;
      };
    };
  }
}

export interface LiveQuotesProxyItem {
  code?: string;
  price: number;
  prev_close?: number | null;
  change_pct: number;
  amount: number;
  high?: number | null;
  low?: number | null;
  open?: number | null;
  volume?: number | null;
  time?: string | null;
  source?: string | null;
}

export interface LiveQuotesProxyResponse {
  source?: string;
  quotes: Record<string, LiveQuotesProxyItem>;
}

let cachedInfoPromise: Promise<APIInfo> | null = null;

function getWailsBridge(): WailsAppBridge | undefined {
  return window.go?.main?.App;
}

export function isDesktopRuntime(): boolean {
  return typeof getWailsBridge()?.GetAPIInfo === 'function';
}

export function getAPIInfo(): Promise<APIInfo> {
  if (!cachedInfoPromise) {
    const bridge = getWailsBridge();
    if (bridge?.GetAPIInfo) {
      cachedInfoPromise = bridge.GetAPIInfo();
    } else {
      cachedInfoPromise = Promise.resolve({ baseUrl: '', token: '' });
    }
  }
  return cachedInfoPromise;
}

export async function getTaskEventsUrl(taskId: string): Promise<string> {
  const { baseUrl, token } = await getAPIInfo();
  const path = `${baseUrl}/api/tasks/${taskId}/events`;
  if (!token) return path;
  const sep = path.includes('?') ? '&' : '?';
  return `${path}${sep}token=${encodeURIComponent(token)}`;
}

export async function openExternalURL(url: string): Promise<void> {
  let parsed: URL;
  try {
    parsed = new URL(url);
  } catch {
    return;
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    return;
  }
  const bridge = getWailsBridge();
  if (bridge?.OpenExternalURL) {
    await bridge.OpenExternalURL(parsed.href);
    return;
  }
  window.open(parsed.href, '_blank', 'noopener,noreferrer');
}

function triggerWebTextDownload(filename: string, content: string, mimeType: string): string {
  const blob = new Blob([content], { type: mimeType });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  return filename;
}

export async function saveCSVWithBOM(filename: string, content: string): Promise<string> {
  const withBOM = content.startsWith('\ufeff') ? content : `\ufeff${content}`;
  const bridge = getWailsBridge();
  if (bridge?.SaveFileDialog) {
    return bridge.SaveFileDialog(filename, withBOM);
  }
  return triggerWebTextDownload(filename, withBOM, 'text/csv;charset=utf-8;');
}

function parseFilenameFromContentDisposition(
  header: string | null,
  fallbackFilename: string,
): string {
  if (!header) return fallbackFilename;
  const utf8Match = header.match(/filename\*\s*=\s*UTF-8''([^;]+)/i);
  if (utf8Match?.[1]) {
    try {
      return decodeURIComponent(utf8Match[1].trim().replace(/^"|"$/g, ''));
    } catch {
      // fall through
    }
  }
  const plainMatch = header.match(/filename\s*=\s*(?:"([^"]+)"|([^;\s]+))/i);
  const raw = (plainMatch?.[1] || plainMatch?.[2] || '').trim();
  return raw || fallbackFilename;
}

async function parseErrorDetail(resp: Response): Promise<string> {
  let detail = `HTTP ${resp.status}`;
  try {
    const body = await resp.json();
    if (body?.detail) {
      detail = typeof body.detail === 'string' ? body.detail : JSON.stringify(body.detail);
    }
  } catch {
    // ignore non-json error body
  }
  return detail;
}

export async function downloadExportFile(
  apiPath: string,
  fallbackFilename: string,
  addCsvBom?: boolean,
): Promise<string> {
  const { baseUrl, token } = await getAPIInfo();
  const headers = new Headers();
  if (token) {
    headers.set('X-App-Token', token);
  }
  const resp = await fetch(`${baseUrl}${apiPath}`, { headers });
  if (!resp.ok) {
    throw new Error(await parseErrorDetail(resp));
  }

  const filename = parseFilenameFromContentDisposition(
    resp.headers.get('content-disposition'),
    fallbackFilename,
  );
  const contentType = (resp.headers.get('content-type') || '').toLowerCase();
  const shouldAddBom =
    addCsvBom ??
    (filename.toLowerCase().endsWith('.csv') || contentType.includes('text/csv'));

  let text = await resp.text();
  if (shouldAddBom && !text.startsWith('\ufeff')) {
    text = `\ufeff${text}`;
  }

  const bridge = getWailsBridge();
  if (bridge?.SaveFileDialog) {
    return bridge.SaveFileDialog(filename, text);
  }
  const mime = shouldAddBom ? 'text/csv;charset=utf-8;' : 'text/plain;charset=utf-8;';
  return triggerWebTextDownload(filename, text, mime);
}

async function apiFetch<T>(path: string, init?: RequestInit): Promise<T> {
  const { baseUrl, token } = await getAPIInfo();
  const headers = new Headers(init?.headers);
  if (init?.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  if (token) {
    headers.set('X-App-Token', token);
  }
  const resp = await fetch(`${baseUrl}${path}`, {
    ...init,
    headers,
  });

  if (!resp.ok) {
    throw new Error(await parseErrorDetail(resp));
  }
  return resp.json() as Promise<T>;
}

const LIVE_QUOTE_PROXY_BATCH_SIZE = 240;
const LIVE_QUOTE_PROXY_CONCURRENCY = 3;

export interface FetchLiveQuotesProxyOptions {
  lite?: boolean;
  signal?: AbortSignal;
}

export async function fetchLiveQuotesProxy(
  codes: string[],
  options: FetchLiveQuotesProxyOptions = {},
): Promise<LiveQuotesProxyResponse> {
  const normalized = Array.from(
    new Set(codes.map((c) => c.trim()).filter(Boolean)),
  );
  if (normalized.length === 0) {
    return { source: 'none', quotes: {} };
  }

  const batches: string[][] = [];
  for (let i = 0; i < normalized.length; i += LIVE_QUOTE_PROXY_BATCH_SIZE) {
    batches.push(normalized.slice(i, i + LIVE_QUOTE_PROXY_BATCH_SIZE));
  }

  const results: LiveQuotesProxyResponse[] = new Array(batches.length);
  let nextIdx = 0;
  const workerCount = Math.min(LIVE_QUOTE_PROXY_CONCURRENCY, batches.length);

  const runWorker = async () => {
    while (true) {
      if (options.signal?.aborted) {
        throw new DOMException('Aborted', 'AbortError');
      }
      const idx = nextIdx++;
      if (idx >= batches.length) return;
      const qs = new URLSearchParams({ codes: batches[idx].join(',') });
      if (options.lite) {
        qs.set('lite', '1');
      }
      results[idx] = await apiFetch<LiveQuotesProxyResponse>(
        `/api/quotes/live?${qs.toString()}`,
        options.signal ? { signal: options.signal } : undefined,
      );
    }
  };

  await Promise.all(Array.from({ length: workerCount }, () => runWorker()));

  const mergedQuotes: Record<string, LiveQuotesProxyItem> = {};
  let source = '';
  for (const res of results) {
    if (!res) continue;
    if (!source && res.source && res.source !== 'none') {
      source = res.source;
    }
    if (res.quotes) {
      Object.assign(mergedQuotes, res.quotes);
    }
  }

  return {
    source: source || '后端实时',
    quotes: mergedQuotes,
  };
}

export const api = {
  listStrategies: (market?: MarketType) => {
    const qs = market ? `?market=${encodeURIComponent(market)}` : '';
    return apiFetch<StrategyInfo[]>(`/api/strategies${qs}`);
  },

  getActiveTask: () => apiFetch<TaskStatus | null>('/api/tasks/active'),

  startRun: (
    market: MarketType,
    ashareParams?: AShareRunParams,
    usParams?: USRunParams,
  ) =>
    apiFetch<TaskStatus>('/api/runs', {
      method: 'POST',
      body: JSON.stringify({
        market,
        ashare_params: market === 'ashare' ? ashareParams : undefined,
        us_params: market === 'us' ? usParams : undefined,
      }),
    }),

  startBatchRun: (
    market: MarketType,
    strategies: string[],
    ashareParams?: AShareRunParams,
    usParams?: USRunParams,
  ) =>
    apiFetch<TaskStatus>('/api/batches', {
      method: 'POST',
      body: JSON.stringify({
        market,
        strategies,
        ashare_params: market === 'ashare' ? ashareParams : undefined,
        us_params: market === 'us' ? usParams : undefined,
      }),
    }),

  cancelTask: (taskId: string) =>
    apiFetch<TaskStatus>(`/api/tasks/${taskId}/cancel`, { method: 'POST' }),

  listRuns: (limit = 50, market?: MarketType) => {
    const qs = new URLSearchParams({ limit: String(limit) });
    if (market) qs.set('market', market);
    return apiFetch<RunSummary[]>(`/api/runs?${qs.toString()}`);
  },

  getRunDetail: (runId: number) => apiFetch<RunDetail>(`/api/runs/${runId}`),

  deleteRun: (runId: number) =>
    apiFetch<{ deleted: boolean }>(`/api/runs/${runId}`, { method: 'DELETE' }),

  listBatches: (limit = 50, market?: MarketType) => {
    const qs = new URLSearchParams({ limit: String(limit) });
    if (market) qs.set('market', market);
    return apiFetch<BatchSummary[]>(`/api/batches?${qs.toString()}`);
  },

  getBatchDetail: (batchId: number) => apiFetch<BatchDetail>(`/api/batches/${batchId}`),

  deleteBatch: (batchId: number) =>
    apiFetch<{ deleted: boolean }>(`/api/batches/${batchId}`, { method: 'DELETE' }),

  getExportUrl: (runId: number, format: 'csv' | 'codes') =>
    `/api/runs/${runId}/export?format=${format}`,

  getBatchExportUrl: (batchId: number, format: 'csv' | 'codes', minHits = 1) =>
    `/api/batches/${batchId}/export?format=${format}&min_hits=${minHits}`,

  getKline: (market: MarketType, symbol: string, interval: 'daily' | 'weekly' = 'daily') =>
    apiFetch<KlineResponse>(
      `/api/kline/${market}/${encodeURIComponent(symbol)}?interval=${interval}`,
    ),

  getLongbridgeStatus: () => apiFetch<LongbridgeStatus>('/api/longbridge/status'),

  syncLongbridge: (payload: {
    run_id?: number;
    batch_id?: number;
    min_hits?: number;
    group_name: string;
    top_n: number;
    dry_run: boolean;
  }) =>
    apiFetch<LongbridgeSyncResponse>('/api/longbridge/sync', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  subscribeTaskEvents: (
    taskId: string,
    onUpdate: (status: TaskStatus) => void,
    onError?: () => void,
  ): (() => void) => {
    let closed = false;
    let es: EventSource | null = null;
    getTaskEventsUrl(taskId)
      .then((url) => {
        if (closed) return;
        es = new EventSource(url);
        es.onmessage = (event) => {
          try {
            const data = JSON.parse(event.data) as TaskStatus;
            onUpdate(data);
            if (data.status !== 'running') {
              es?.close();
            }
          } catch {
            // ignore parse errors
          }
        };
        es.onerror = () => {
          es?.close();
          onError?.();
        };
      })
      .catch(() => {
        if (!closed) {
          onError?.();
        }
      });
    return () => {
      closed = true;
      es?.close();
    };
  },

  lookupStock: (symbol: string, market: ThemeMarketType) => {
    const qs = new URLSearchParams({ symbol, market });
    return apiFetch<StockLookupResponse>(`/api/stocks/lookup?${qs.toString()}`);
  },

  getStockAppearances: (
    market: MarketType | ThemeMarketType,
    symbol: string,
    asOf?: string,
    days = 30,
  ) => {
    const qs = new URLSearchParams({
      market,
      symbol,
      days: String(days),
    });
    if (asOf) qs.set('as_of', asOf);
    return apiFetch<StockAppearanceHistoryResponse>(`/api/stocks/appearances?${qs.toString()}`);
  },

  listThemes: (market?: ThemeMarketType, includeArchived = false) => {
    const qs = new URLSearchParams();
    if (market) qs.set('market', market);
    if (includeArchived) qs.set('include_archived', 'true');
    const query = qs.toString();
    return apiFetch<Theme[]>(`/api/themes${query ? `?${query}` : ''}`);
  },

  createTheme: (payload: { name: string; market: ThemeMarketType; description?: string }) =>
    apiFetch<Theme>('/api/themes', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateTheme: (
    themeId: number,
    payload: { name?: string; description?: string; is_archived?: boolean },
  ) =>
    apiFetch<Theme>(`/api/themes/${themeId}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteTheme: (themeId: number) =>
    apiFetch<{ deleted: boolean }>(`/api/themes/${themeId}`, { method: 'DELETE' }),

  listThemeStocks: (
    themeId: number,
    filters?: {
      search?: string;
      relevance?: RelevanceType | '';
      character?: CharacterType | '';
      recognition?: RecognitionType | '';
    },
  ) => {
    const qs = new URLSearchParams();
    if (filters?.search?.trim()) qs.set('search', filters.search.trim());
    if (filters?.relevance) qs.set('relevance', filters.relevance);
    if (filters?.character) qs.set('character', filters.character);
    if (filters?.recognition) qs.set('recognition', filters.recognition);
    const query = qs.toString();
    return apiFetch<ThemeStockItem[]>(
      `/api/themes/${themeId}/stocks${query ? `?${query}` : ''}`,
    );
  },

  addThemeStock: (
    themeId: number,
    payload: {
      symbol: string;
      sub_theme?: string;
      relevance?: RelevanceType | null;
      character?: CharacterType | null;
      recognition?: RecognitionType | null;
      core_logic?: string;
    },
  ) =>
    apiFetch<ThemeStockItem>(`/api/themes/${themeId}/stocks`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  batchAddThemeStocks: (themeId: number, items: ThemeStockBatchItem[]) =>
    apiFetch<ThemeStockBatchCreateResponse>(`/api/themes/${themeId}/stocks/batch`, {
      method: 'POST',
      body: JSON.stringify({ items }),
    }),

  updateThemeStock: (
    themeId: number,
    linkId: number,
    payload: {
      sub_theme?: string;
      relevance?: RelevanceType | null;
      character?: CharacterType | null;
      recognition?: RecognitionType | null;
      core_logic?: string;
    },
  ) =>
    apiFetch<ThemeStockItem>(`/api/themes/${themeId}/stocks/${linkId}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteThemeStock: (themeId: number, linkId: number) =>
    apiFetch<{ deleted: boolean }>(`/api/themes/${themeId}/stocks/${linkId}`, {
      method: 'DELETE',
    }),

  pushThemeToLongbridge: (themeId: number) =>
    apiFetch<ThemePushLongbridgeResponse>(`/api/themes/${themeId}/push-longbridge`, {
      method: 'POST',
    }),

  importThemes: (payload: {
    content: string;
    market: ThemeMarketType;
    format?: ThemeImportFormat;
    on_duplicate?: ThemeImportDuplicatePolicy;
    dry_run: boolean;
  }) =>
    apiFetch<ThemeImportResponse>('/api/themes/import', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  startWednesdayRun: (payload?: {
    use_proxy?: boolean;
    workers?: number;
    top_n?: number;
    week_monday?: string;
  }) =>
    apiFetch<TaskStatus>('/api/wednesday/run', {
      method: 'POST',
      body: JSON.stringify(payload || {}),
    }),

  getLatestWednesdayRun: () => apiFetch<WednesdayRunDetail | null>('/api/wednesday/latest'),

  listWednesdayRuns: (limit = 50) =>
    apiFetch<WednesdayRunSummary[]>(`/api/wednesday/runs?limit=${limit}`),

  getWednesdayRunDetail: (runId: number) =>
    apiFetch<WednesdayRunDetail>(`/api/wednesday/${runId}`),

  deleteWednesdayRun: (runId: number) =>
    apiFetch<{ deleted: boolean; id: number }>(`/api/wednesday/${runId}`, {
      method: 'DELETE',
    }),

  refreshWednesdayRun: (runId: number) =>
    apiFetch<WednesdayRefreshResponse>(`/api/wednesday/${runId}/refresh`, {
      method: 'POST',
    }),

  getWednesdayExportUrl: (
    runId: number,
    pool: 'overlap' | 'tuesday' | 'wednesday' | 'candidate',
    format: 'csv' | 'codes',
  ) => `/api/wednesday/${runId}/export?pool=${pool}&format=${format}`,

  startTuesdayRun: (payload?: {
    use_proxy?: boolean;
    workers?: number;
    top_n?: number;
    week_monday?: string;
  }) =>
    apiFetch<TaskStatus>('/api/tuesday/run', {
      method: 'POST',
      body: JSON.stringify(payload || {}),
    }),

  getLatestTuesdayRun: () => apiFetch<TuesdayRunDetail | null>('/api/tuesday/latest'),

  listTuesdayRuns: (limit = 50) =>
    apiFetch<TuesdayRunSummary[]>(`/api/tuesday/runs?limit=${limit}`),

  getTuesdayRunDetail: (runId: number) =>
    apiFetch<TuesdayRunDetail>(`/api/tuesday/${runId}`),

  deleteTuesdayRun: (runId: number) =>
    apiFetch<{ deleted: boolean; id: number }>(`/api/tuesday/${runId}`, {
      method: 'DELETE',
    }),

  refreshTuesdayRun: (runId: number) =>
    apiFetch<TuesdayRefreshResponse>(`/api/tuesday/${runId}/refresh`, {
      method: 'POST',
    }),

  getTuesdayExportUrl: (
    runId: number,
    pool: 'window3' | 'matched' | 'candidate',
    format: 'csv' | 'codes',
  ) => `/api/tuesday/${runId}/export?pool=${pool}&format=${format}`,

  getLiveQuotes: (codes: string[]) => fetchLiveQuotesProxy(codes),

  getStockConcepts: async (codes: string[]): Promise<Record<string, string[]>> => {
    const normalized = Array.from(new Set(codes.map((c) => c.trim()).filter(Boolean)));
    if (normalized.length === 0) return {};
    const out: Record<string, string[]> = {};
    const batchSize = 100;
    for (let i = 0; i < normalized.length; i += batchSize) {
      const batch = normalized.slice(i, i + batchSize);
      const qs = new URLSearchParams({ codes: batch.join(',') });
      const res = await apiFetch<{ concepts: Record<string, string[]> }>(
        `/api/quotes/concepts?${qs.toString()}`,
      );
      if (res?.concepts) {
        Object.assign(out, res.concepts);
      }
    }
    return out;
  },
};


