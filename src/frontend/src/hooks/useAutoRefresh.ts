import { useEffect, useRef } from 'react';

/**
 * Periodic auto-refresh timer that skips ticks when the tab is hidden
 * and passes `{ skipIfInFlight: true }` to prevent overlapping requests.
 */
export function useAutoRefresh(
  callback: (opts: { skipIfInFlight: true }) => void | Promise<void>,
  intervalSec: number,
  enabled: boolean,
): void {
  const callbackRef = useRef(callback);
  callbackRef.current = callback;

  useEffect(() => {
    if (!enabled || intervalSec <= 0) return;
    const timer = window.setInterval(() => {
      if (document.hidden) return;
      void callbackRef.current({ skipIfInFlight: true });
    }, intervalSec * 1000);
    return () => window.clearInterval(timer);
  }, [intervalSec, enabled]);
}
