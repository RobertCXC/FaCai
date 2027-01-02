export type MarketType = 'ashare' | 'us';
export type StrategyType = string;
export type KlineIntervalType = 'daily' | 'weekly';
export type ColorScheme = 'cn' | 'us'; // cn = 红涨绿跌, us = 绿涨红跌

export interface AppearanceStats {
  days_30d: number;
  observed_days_30d: number;
  sessions_30d: number;
  observed_sessions_30d: number;
  strategy_hits_30d: number;
  distinct_strategies_30d: number;
  strategies_30d: string[];
  streak_days: number;
  first_seen: string | null;
  last_seen: string | null;
  is_first_appearance: boolean;
  window_start: string;
  window_end: string;
  window_days: number;
  calendar_source?: 'index' | 'observed_fallback';
}

export interface AppearanceMeta {
  market: MarketType;
  window_days: number;
  window_start: string;
  window_end: string;
  observed_days_30d: number;
  observed_sessions_30d: number;
  calendar_source?: 'index' | 'observed_fallback';
}

export interface AppearanceRunEntry {
  date: string;
  run_id: number;
  batch_id: number | null;
  strategy: string;
  pattern_tag: string;
  close: number | null;
  change_pct: number | null;
  rs_score: number | null;
  created_at: string;
}

export interface AppearanceDayEntry {
  date: string;
  strategies: string[];
  pattern_tags: string[];
  runs: AppearanceRunEntry[];
}

export interface StockAppearanceHistoryResponse {
  market: MarketType;
  symbol: string;
  summary: AppearanceStats;
  daily_history: AppearanceDayEntry[];
}

export interface CandlePoint {
  time: string;
  open: number;
  high: number;
  low: number;
  close: number;
  volume: number;
}

export interface MaPoint {
  time: string;
  value: number;
}

export interface KlineResponse {
  market: MarketType;
  symbol: string;
  interval?: KlineIntervalType;
  source: string;
  candles: CandlePoint[];
  ma: Record<string, MaPoint[]>;
  latest_close: number | null;
  latest_amount?: number | null;
  stop_loss_7pct: number | null;
}

export interface LongbridgeStatus {
  sdk_installed: boolean;
  configured: boolean;
  auth_mode: string;
  has_dotenv: boolean;
  message: string;
}

export interface LongbridgeSyncResponse {
  group_name: string;
  dry_run: boolean;
  action: string;
  count: number;
  previous_count: number | null;
  symbols: string[];
  message: string;
}
