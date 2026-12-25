import React, { useEffect, useState } from 'react';
import {
  fetchHealth,
  getAPIInfo,
  isDesktopRuntime,
  openExternalURL,
  saveCSVWithBOM,
  subscribePingEvents,
  type HealthResponse,
} from './api/client';

const LAUNCH_COUNT_KEY = 'givememoney.launchCount.v1';

export const App: React.FC = () => {
  const [apiBase, setApiBase] = useState<string>('');
  const [health, setHealth] = useState<HealthResponse | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [events, setEvents] = useState<string[]>([]);
  const [sseState, setSseState] = useState<'idle' | 'streaming' | 'done' | 'error'>('idle');
  const [launchCount, setLaunchCount] = useState<number>(0);
  const [saveMsg, setSaveMsg] = useState<string>('');

  useEffect(() => {
    const prev = Number.parseInt(window.localStorage.getItem(LAUNCH_COUNT_KEY) || '0', 10) || 0;
    const next = prev + 1;
    window.localStorage.setItem(LAUNCH_COUNT_KEY, String(next));
    setLaunchCount(next);

    let active = true;
    (async () => {
      try {
        const info = await getAPIInfo();
        if (!active) return;
        setApiBase(info.baseUrl || '(同源相对路径)');
        const data = await fetchHealth();
        if (!active) return;
        setHealth(data);
      } catch (err) {
        if (!active) return;
        setError(err instanceof Error ? err.message : String(err));
      }
    })();

    return () => {
      active = false;
    };
  }, []);

  const runSSE = async () => {
    setEvents([]);
    setError(null);
    setSseState('streaming');
    try {
      await subscribePingEvents(
        (msg) => setEvents((prev) => [...prev, msg]),
        () => setSseState('done'),
        (err) => {
          setError(err);
          setSseState('error');
        },
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setSseState('error');
    }
  };

  const handleExportSample = async () => {
    setSaveMsg('');
    try {
      const saved = await saveCSVWithBOM('sample.csv', 'symbol,name\nAAPL.US,Apple Inc.\n');
      setSaveMsg(saved ? `已导出：${saved}` : '已取消导出');
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  return (
    <main className="shell">
      <header className="hero">
        <h1>GiveMeMoney</h1>
        <p className="subtitle">Go + React + Wails v2（内嵌本地 HTTP 服务）最小可运行骨架</p>
      </header>

      <section className="card">
        <h2>运行态自检</h2>
        <dl className="grid">
          <dt>前端运行时</dt>
          <dd>{isDesktopRuntime() ? 'Wails Desktop' : 'Web Browser'}</dd>
          <dt>API 基址</dt>
          <dd><code>{apiBase || '加载中...'}</code></dd>
          <dt>Origin</dt>
          <dd><code>{window.location.origin}</code></dd>
          <dt>localStorage 计数</dt>
          <dd>{launchCount}</dd>
          <dt>后端模式</dt>
          <dd>{health?.mode ?? '-'}</dd>
          <dt>SQLite 版本</dt>
          <dd>{health?.sqlite_version ?? '-'}</dd>
          <dt>上海时间</dt>
          <dd><code>{health?.time_shanghai ?? '-'}</code></dd>
          <dt>纽约时间</dt>
          <dd><code>{health?.time_newyork ?? '-'}</code></dd>
        </dl>
        {error && <p className="error" role="alert">{error}</p>}
      </section>

      <section className="card">
        <div className="actions">
          <button type="button" onClick={runSSE} disabled={sseState === 'streaming'}>
            {sseState === 'streaming' ? 'SSE 推送中...' : '测试 SSE 推送'}
          </button>
          <button type="button" className="secondary" onClick={handleExportSample}>
            导出示例 CSV（UTF-8 BOM）
          </button>
          <button
            type="button"
            className="secondary"
            onClick={() => void openExternalURL('https://wails.io')}
          >
            打开外链
          </button>
        </div>
        {saveMsg && <p className="hint">{saveMsg}</p>}
        {events.length > 0 && (
          <pre className="log">{events.join('\n')}</pre>
        )}
      </section>
    </main>
  );
};
