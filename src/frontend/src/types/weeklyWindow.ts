export interface WednesdayAvailableWeek {
  week_monday: string;
  prev_trade_date?: string;
  mon_date: string;
  tue_date: string;
  wed_date: string;
  tue_confirmed?: boolean;
  wed_confirmed?: boolean;
  label: string;
}

export interface WednesdayCandidateRow {
  code: string;
  symbol: string;
  tx_symbol: string;
  name: string;
  board: string;
  prev_trade_date?: string;
  mon_date: string;
  tue_date: string;
  wed_date: string;
  mon_amount_rank: number;
  prev_high: number;
  mon_high: number;
  high_diff_pct?: number | null;
  mon_close: number;
  mon_change_pct: number | null;
  mon_amount: number;
  tue_amount?: number | null;
  tue_close?: number | null;
  tue_change_pct?: number | null;
  mcap_yi: number | null;
  industry?: string | null;
  core_themes?: string[] | null;
  user_themes?: string[] | null;
}

export interface WednesdayStockRow {
  code: string;
  symbol: string;
  tx_symbol: string;
  name: string;
  board: string;
  close: number;
  change_pct: number | null;
  prev_trade_date?: string;
  mon_date: string;
  tue_date: string;
  wed_date: string;
  mon_amount_rank?: number;
  prev_high?: number | null;
  mon_high?: number | null;
  mon_close?: number | null;
  mon_amount?: number;
  tue_price?: number | null;
  tue_amount?: number | null;
  wed_price?: number | null;
  wed_amount?: number | null;
  mon_vol_rank?: number;
  mon_vol?: number;
  tue_vol?: number | null;
  wed_vol?: number | null;
  tue_vs_mon_ratio: number | null;
  wed_vs_tue_ratio?: number | null;
  wed_vs_mon_ratio: number | null;
  mon_change_pct: number | null;
  tue_change_pct: number | null;
  wed_change_pct: number | null;
  in_tuesday_pool: boolean;
  in_wednesday_pool: boolean;
  as_of_time?: string;
  mcap_yi: number | null;
  industry?: string | null;
  core_themes?: string[] | null;
  user_themes?: string[] | null;
}

export interface WednesdayRunSummary {
  id: number;
  week_monday: string;
  prev_trade_date?: string;
  mon_date: string;
  tue_date: string;
  wed_date: string;
  top_n?: number;
  data_source: string | null;
  duration_sec: number;
  frozen_at?: string;
  monday_pool_count: number;
  tuesday_count: number;
  wednesday_count: number;
  overlap_count: number;
  window2_frozen?: boolean;
  window3_frozen?: boolean;
  tue_last_as_of_time?: string;
  tue_last_refreshed_at?: string;
  wed_last_as_of_time?: string;
  wed_last_refreshed_at?: string;
  created_at: string;
}

export interface WednesdayRunDetail {
  id: number;
  week_monday: string;
  prev_trade_date?: string;
  mon_date: string;
  tue_date: string;
  wed_date: string;
  top_n?: number;
  data_source: string | null;
  duration_sec: number;
  frozen_at?: string;
  stats: {
    universe_count?: number;
    raw_top_count?: number;
    excluded_in_top_count?: number;
    is_monday_direct?: boolean;
    kline_ok?: number;
    kline_fail?: number;
    monday_top_count?: number;
    monday_pool_count?: number;
    tuesday_pool_count?: number;
    wednesday_pool_count?: number;
    overlap_count?: number;
    top_n?: number;
  };
  available_weeks: WednesdayAvailableWeek[];
  candidate_pool?: WednesdayCandidateRow[];
  overlap_pool: WednesdayStockRow[];
  tuesday_pool: WednesdayStockRow[];
  wednesday_pool: WednesdayStockRow[];
  window2_frozen?: boolean;
  window3_frozen?: boolean;
  tue_last_as_of_time?: string;
  tue_last_refreshed_at?: string;
  wed_last_as_of_time?: string;
  wed_last_refreshed_at?: string;
  created_at: string;
}

export type WednesdayMarketState =
  | 'pre_market'
  | 'tue_trading'
  | 'tue_closed'
  | 'wed_pre_market'
  | 'wed_trading'
  | 'wed_closed'
  | 'historical_closed';

export interface WednesdayRefreshResponse {
  run_id: number;
  tue_date: string;
  wed_date: string;
  market_state: WednesdayMarketState;
  quote_source: string;
  tue_as_of_time: string;
  wed_as_of_time: string;
  minute_slot: number;
  tue_refreshed_at: string;
  wed_refreshed_at: string;
  candidate_count: number;
  quoted_count: number;
  tuesday_count: number;
  wednesday_count: number;
  overlap_count: number;
  window2_frozen: boolean;
  window3_frozen: boolean;
  candidate_pool: WednesdayCandidateRow[];
  tuesday_pool: WednesdayStockRow[];
  wednesday_pool: WednesdayStockRow[];
  overlap_pool: WednesdayStockRow[];
  message: string;
}

export interface TuesdayAvailableWeek {
  week_monday: string;
  prev_trade_date: string;
  mon_date: string;
  tue_date: string;
  wed_date?: string;
  tue_confirmed?: boolean;
  wed_confirmed?: boolean;
  label: string;
}

export interface TuesdayCandidateRow {
  code: string;
  symbol: string;
  tx_symbol: string;
  name: string;
  board: string;
  prev_trade_date: string;
  mon_date: string;
  tue_date: string;
  wed_date?: string;
  mon_amount_rank: number;
  prev_high: number;
  mon_high: number;
  high_diff_pct: number | null;
  mon_close: number;
  mon_change_pct: number | null;
  mon_amount: number;
  mcap_yi: number | null;
  has_curve?: boolean;
  industry?: string | null;
  core_themes?: string[] | null;
  user_themes?: string[] | null;
}

export interface TuesdayMatchedRow extends TuesdayCandidateRow {
  tue_price: number;
  tue_change_pct: number | null;
  tue_high?: number | null;
  tue_cum_amount: number;
  mon_same_time_amount?: number;
  diff_amount: number;
  tue_vs_mon_same_time_ratio?: number | null;
  tue_vs_mon_full_ratio: number | null;
  as_of_time: string;
  wed_price?: number | null;
  wed_change_pct?: number | null;
  wed_high?: number | null;
  wed_amount?: number | null;
  wed_gap_pct?: number | null;
}

export interface TuesdayWindow3Row extends TuesdayMatchedRow {
  tue_high: number;
  wed_price: number;
  wed_change_pct: number | null;
  wed_high: number;
  wed_amount: number | null;
  high_breakout_pct: number | null;
  trigger_time: string;
  as_of_time: string;
}

export interface TuesdayRunSummary {
  id: number;
  week_monday: string;
  prev_trade_date: string;
  mon_date: string;
  tue_date: string;
  wed_date: string;
  top_n: number;
  data_source: string | null;
  duration_sec: number;
  frozen_at: string;
  monday_top_count: number;
  candidate_count: number;
  matched_count: number;
  window3_count: number;
  window2_frozen: boolean;
  window3_frozen: boolean;
  last_as_of_time: string;
  last_refreshed_at: string;
  wed_last_as_of_time: string;
  wed_last_refreshed_at: string;
  created_at: string;
}

export interface TuesdayRunDetail {
  id: number;
  week_monday: string;
  prev_trade_date: string;
  mon_date: string;
  tue_date: string;
  wed_date: string;
  top_n: number;
  data_source: string | null;
  duration_sec: number;
  frozen_at: string;
  stats: {
    universe_count?: number;
    raw_top_count?: number;
    excluded_in_top_count?: number;
    is_monday_direct?: boolean;
    kline_ok?: number;
    kline_fail?: number;
    monday_top_count?: number;
    candidate_count?: number;
    curves_ok?: number;
    curves_fail?: number;
    matched_count?: number;
    window3_count?: number;
    top_n?: number;
  };
  available_weeks: TuesdayAvailableWeek[];
  candidate_pool: TuesdayCandidateRow[];
  matched_pool: TuesdayMatchedRow[];
  window2_frozen: boolean;
  window3_frozen: boolean;
  window3_pool: TuesdayWindow3Row[];
  last_as_of_time: string;
  last_refreshed_at: string;
  wed_last_as_of_time: string;
  wed_last_refreshed_at: string;
  created_at: string;
}

export type TuesdayMarketState =
  | 'pre_market'
  | 'trading'
  | 'closed'
  | 'wed_pre_market'
  | 'wed_trading'
  | 'wed_closed'
  | 'historical_closed';

export interface TuesdayRefreshResponse {
  run_id: number;
  tue_date: string;
  wed_date: string;
  market_state: TuesdayMarketState;
  quote_source: string;
  as_of_time: string;
  wed_as_of_time: string;
  minute_slot: number;
  refreshed_at: string;
  wed_refreshed_at: string;
  candidate_count: number;
  quoted_count: number;
  matched_count: number;
  window3_count: number;
  window2_frozen: boolean;
  window3_frozen: boolean;
  matched_pool: TuesdayMatchedRow[];
  window3_pool: TuesdayWindow3Row[];
  message: string;
}
