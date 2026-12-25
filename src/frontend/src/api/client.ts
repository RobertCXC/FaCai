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

export interface HealthResponse {
  status: string;
  mode: 'server' | 'desktop';
  sqlite_version: string;
  time_shanghai: string;
  time_newyork: string;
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

async function apiFetch<T>(path: string, init?: RequestInit): Promise<T> {
  const { baseUrl, token } = await getAPIInfo();
  const headers = new Headers(init?.headers);
  if (token) {
    headers.set('X-App-Token', token);
  }
  const resp = await fetch(`${baseUrl}${path}`, { ...init, headers });
  const body = (await resp.json().catch(() => ({}))) as { detail?: string } & T;
  if (!resp.ok) {
    throw new Error(body.detail || `请求失败（HTTP ${resp.status}）`);
  }
  return body;
}

export function fetchHealth(): Promise<HealthResponse> {
  return apiFetch<HealthResponse>('/api/health');
}

export async function subscribePingEvents(
  onMessage: (data: string) => void,
  onDone: () => void,
  onError: (err: string) => void,
): Promise<() => void> {
  const { baseUrl, token } = await getAPIInfo();
  const query = token ? `?token=${encodeURIComponent(token)}` : '';
  const es = new EventSource(`${baseUrl}/api/events/ping${query}`);
  let received = 0;

  es.onmessage = (ev) => {
    received += 1;
    onMessage(ev.data);
    if (received >= 3) {
      es.close();
      onDone();
    }
  };
  es.onerror = () => {
    es.close();
    if (received > 0) {
      onDone();
    } else {
      onError('SSE 连接中断或鉴权失败');
    }
  };
  return () => es.close();
}

export async function openExternalURL(url: string): Promise<void> {
  const bridge = getWailsBridge();
  if (bridge?.OpenExternalURL) {
    await bridge.OpenExternalURL(url);
    return;
  }
  window.open(url, '_blank', 'noopener,noreferrer');
}

export async function saveCSVWithBOM(filename: string, content: string): Promise<string> {
  const withBOM = content.startsWith('\ufeff') ? content : `\ufeff${content}`;
  const bridge = getWailsBridge();
  if (bridge?.SaveFileDialog) {
    return bridge.SaveFileDialog(filename, withBOM);
  }
  const blob = new Blob([withBOM], { type: 'text/csv;charset=utf-8;' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
  return filename;
}
