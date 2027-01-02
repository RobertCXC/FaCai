import { useCallback, useEffect, useState } from 'react';

const SIDEBAR_COLLAPSED_STORAGE_KEY = 'givemimoney.sidebarCollapsed.v1';

const listeners = new Set<(collapsed: boolean) => void>();

function readSidebarCollapsed(): boolean {
  try {
    return window.localStorage.getItem(SIDEBAR_COLLAPSED_STORAGE_KEY) === '1';
  } catch {
    return false;
  }
}

function writeSidebarCollapsed(collapsed: boolean): void {
  try {
    window.localStorage.setItem(SIDEBAR_COLLAPSED_STORAGE_KEY, collapsed ? '1' : '0');
  } catch {
    // ignore storage errors
  }
}

/**
 * Shared collapsed state for all collapsible left sidebars, persisted in localStorage
 * and synchronized across every mounted workspace tab. Defaults to expanded (`false`).
 */
export function useSidebarCollapsed(): [boolean, (next: boolean) => void] {
  const [collapsed, setCollapsedState] = useState<boolean>(() => readSidebarCollapsed());

  useEffect(() => {
    const sync = (next: boolean) => setCollapsedState(next);
    listeners.add(sync);

    const handleStorage = (e: StorageEvent) => {
      if (e.key === SIDEBAR_COLLAPSED_STORAGE_KEY) {
        setCollapsedState(e.newValue === '1');
      }
    };
    window.addEventListener('storage', handleStorage);

    return () => {
      listeners.delete(sync);
      window.removeEventListener('storage', handleStorage);
    };
  }, []);

  const setCollapsed = useCallback((next: boolean) => {
    writeSidebarCollapsed(next);
    listeners.forEach((listener) => listener(next));
  }, []);

  return [collapsed, setCollapsed];
}
