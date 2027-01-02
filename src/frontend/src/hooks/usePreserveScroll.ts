import { useEffect, useLayoutEffect, useRef, type RefObject } from 'react';

/**
 * Preserves `scrollTop` and `scrollLeft` across CSS `display: none` (`hidden`)
 * toggles where Chromium/WebView2 resets scrollable container offsets to 0.
 */
export function usePreserveScroll(
  ref: RefObject<HTMLElement | null>,
  isActive: boolean,
): void {
  const posRef = useRef<{ top: number; left: number }>({ top: 0, left: 0 });
  const activeRef = useRef(isActive);
  activeRef.current = isActive;

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const handleScroll = () => {
      if (!activeRef.current) return;
      posRef.current = {
        top: el.scrollTop,
        left: el.scrollLeft,
      };
    };
    el.addEventListener('scroll', handleScroll, { passive: true });
    return () => {
      el.removeEventListener('scroll', handleScroll);
    };
  }, [ref]);

  useLayoutEffect(() => {
    if (!isActive) return;
    const el = ref.current;
    if (!el) return;
    const { top, left } = posRef.current;
    if (el.scrollTop !== top) {
      el.scrollTop = top;
    }
    if (el.scrollLeft !== left) {
      el.scrollLeft = left;
    }
  }, [ref, isActive]);
}
