import type { MarketType } from '../types/screener';

export function normalizeAshareCode6(symbol: string): string {
  const s = symbol.trim().toUpperCase();
  const m = s.match(/(\d{6})/);
  return m ? m[1] : s.split('.')[0];
}

/**
 * Convert an A-share code (6-digit, 600519.SH, or sh600519) to Tencent qt symbol.
 * Strictly maps 92/8/4 -> bj, 90/6/5 -> sh, others -> sz.
 */
export function toAshareTxSymbol(code: string): string {
  const trimmed = code.trim();
  if (!trimmed) return '';
  const lower = trimmed.toLowerCase();
  if (lower.startsWith('sh') || lower.startsWith('sz') || lower.startsWith('bj')) {
    return lower;
  }
  const code6 = normalizeAshareCode6(trimmed);
  if (!code6) return '';
  if (code6.startsWith('92') || code6.startsWith('8') || code6.startsWith('4')) {
    return `bj${code6}`;
  }
  if (code6.startsWith('90') || code6.startsWith('6') || code6.startsWith('5')) {
    return `sh${code6}`;
  }
  return `sz${code6}`;
}

export function normalizeSymbolForMarket(raw: string, market: MarketType): string {
  const clean = raw.trim().toUpperCase();
  if (!clean) return '';
  if (market === 'ashare') {
    const code = clean.includes('.') ? clean.split('.')[0] : clean;
    return /^\d{6}$/.test(code) ? code : clean;
  }
  return clean.replace(/\.US$/, '');
}

export function getStockCode(row: { code?: unknown; symbol?: unknown }): string {
  return String(row.code || row.symbol || '');
}
