import { useCallback, useState } from 'react';
import type { MarketType } from '../types/common';
import type { StockRow } from '../types/screener';
import type { ThemeMarketType } from '../types/theme';
import { getStockCode } from '../utils/stockCode';

export interface KlineTarget {
  market: MarketType;
  stock: StockRow;
  asOf?: string;
  list?: StockRow[];
  index?: number;
}

export interface AppearanceTarget {
  market: MarketType | ThemeMarketType;
  symbol: string;
  name: string;
  asOf?: string;
  stock?: StockRow;
}

export function useStockModals() {
  const [klineTarget, setKlineTarget] = useState<KlineTarget | null>(null);
  const [appearanceTarget, setAppearanceTarget] = useState<AppearanceTarget | null>(null);

  const openKline = useCallback((target: KlineTarget) => {
    setKlineTarget(target);
  }, []);

  const closeKline = useCallback(() => {
    setKlineTarget(null);
  }, []);

  const navigateKline = useCallback((nextIndex: number) => {
    setKlineTarget((prev) => {
      if (!prev || !prev.list || !prev.list[nextIndex]) return prev;
      return { ...prev, stock: prev.list[nextIndex], index: nextIndex };
    });
  }, []);

  const openAppearance = useCallback((target: AppearanceTarget) => {
    setAppearanceTarget(target);
  }, []);

  const closeAppearance = useCallback(() => {
    setAppearanceTarget(null);
  }, []);

  const inspectAppearanceFromKline = useCallback(() => {
    setKlineTarget((current) => {
      if (current) {
        const sym = getStockCode(current.stock).trim();
        if (sym) {
          setAppearanceTarget({
            market: current.market,
            symbol: sym,
            name: String(current.stock.name || sym),
            asOf: current.asOf,
            stock: current.stock,
          });
        }
      }
      return null;
    });
  }, []);

  const openKlineFromAppearance = useCallback(() => {
    if (!appearanceTarget?.stock) return;
    setKlineTarget({
      market: appearanceTarget.market,
      stock: appearanceTarget.stock,
      asOf: appearanceTarget.asOf,
    });
  }, [appearanceTarget]);

  return {
    klineTarget,
    appearanceTarget,
    openKline,
    closeKline,
    navigateKline,
    openAppearance,
    closeAppearance,
    inspectAppearanceFromKline,
    openKlineFromAppearance,
  };
}
