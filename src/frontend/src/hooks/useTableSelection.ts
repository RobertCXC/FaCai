import { useCallback, useMemo, useState } from 'react';

export function useTableSelection<T>(
  visibleRows: T[],
  getCode: (row: T) => string,
) {
  const [selectedCodes, setSelectedCodes] = useState<Set<string>>(() => new Set());

  const visibleCodes = useMemo(
    () => visibleRows.map(getCode).filter(Boolean),
    [visibleRows, getCode],
  );

  const allSelected = useMemo(
    () => visibleCodes.length > 0 && visibleCodes.every((c) => selectedCodes.has(c)),
    [visibleCodes, selectedCodes],
  );

  const toggleOne = useCallback((code: string) => {
    setSelectedCodes((prev) => {
      const next = new Set(prev);
      if (next.has(code)) {
        next.delete(code);
      } else {
        next.add(code);
      }
      return next;
    });
  }, []);

  const toggleAll = useCallback(() => {
    setSelectedCodes((prev) => {
      const next = new Set(prev);
      if (allSelected) {
        visibleCodes.forEach((c) => next.delete(c));
      } else {
        visibleCodes.forEach((c) => next.add(c));
      }
      return next;
    });
  }, [allSelected, visibleCodes]);

  const clear = useCallback(() => {
    setSelectedCodes(new Set());
  }, []);

  return {
    selectedCodes,
    setSelectedCodes,
    visibleCodes,
    allSelected,
    toggleOne,
    toggleAll,
    clear,
  };
}
