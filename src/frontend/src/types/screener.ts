import type {
  AppearanceMeta,
  AppearanceStats,
  MarketType,
  StrategyType,
} from './common';

export interface StrategyInfo {
  id: string;
  name: string;
  short_name: string;
  description: string;
  markets: MarketType[];
  category: string;
  default_sort_key: string;
  has_rs_metrics: boolean;
  uses_align_days: boolean;
  uses_yfinance: boolean;
  order: number;
}

export const FALLBACK_STRATEGIES: StrategyInfo[] = [
  {
    id: 'stage2',
    name: 'Stage 2 趋势模板',
    short_name: 'Stage 2',
    description: '《股票魔法师》第二阶段趋势模板：严格多头排列、52周强度、中长线斜率与连续齐头向上。',
    markets: ['ashare', 'us'],
    category: 'trend',
    default_sort_key: 'rs_score',
    has_rs_metrics: true,
    uses_align_days: true,
    uses_yfinance: true,
    order: 10,
  },
  {
    id: 'livermore',
    name: 'Livermore 放量波段',
    short_name: 'Livermore',
    description: '利弗莫尔强势放量波段：站稳50/200日均线多头上方，叠加10日相对放量突破信号。',
    markets: ['ashare', 'us'],
    category: 'momentum',
    default_sort_key: 'relative_volume_10d',
    has_rs_metrics: false,
    uses_align_days: false,
    uses_yfinance: false,
    order: 20,
  },
  {
    id: 'vcp',
    name: '真·VCP 波动收缩',
    short_name: '真·VCP',
    description: '美股封神/A股趋势中军：放宽短期MA5/10缠绕，捕捉Stage 2中回撤逐级收窄、右侧紧绷地量与枢轴突破。',
    markets: ['ashare', 'us'],
    category: 'pattern',
    default_sort_key: 'setup_score',
    has_rs_metrics: true,
    uses_align_days: false,
    uses_yfinance: true,
    order: 30,
  },
  {
    id: 'pocket_pivot',
    name: '口袋支点 + 均线粘合',
    short_name: '口袋支点',
    description: '专治A股追突破吃面：均线高度粘合或贴近10/20/50日线启动，当日阳量大于过去10日所有阴线最大成交量。',
    markets: ['ashare', 'us'],
    category: 'pattern',
    default_sort_key: 'setup_score',
    has_rs_metrics: true,
    uses_align_days: false,
    uses_yfinance: true,
    order: 40,
  },
  {
    id: 'n_pullback',
    name: 'N字回踩二波',
    short_name: 'N字二波',
    description: 'A股波段高胜率图像：标志性放量突破大阳/涨停后2~7日极度缩量回踩、不破阳柱底，迎反包或贴线低吸。',
    markets: ['ashare', 'us'],
    category: 'pattern',
    default_sort_key: 'setup_score',
    has_rs_metrics: true,
    uses_align_days: false,
    uses_yfinance: true,
    order: 50,
  },
  {
    id: 'ep_htf',
    name: 'EP 跳空 / 高位旗形',
    short_name: 'EP/旗形',
    description: '美股爆发招牌 & A股缺口不补：捕捉当日放量跳空天量突破（EP）及随后3~12日缺口不补、缩量紧绷旗形。',
    markets: ['ashare', 'us'],
    category: 'pattern',
    default_sort_key: 'setup_score',
    has_rs_metrics: true,
    uses_align_days: false,
    uses_yfinance: true,
    order: 60,
  },
  {
    id: 'weekly_breakout',
    name: '周线大底突破',
    short_name: '周线大底',
    description: '双市大牛源头：日线自动重采样为周线，筛选26~52周长期大箱体、30周线走平转多并新鲜放量破左峰标的。',
    markets: ['ashare', 'us'],
    category: 'weekly',
    default_sort_key: 'setup_score',
    has_rs_metrics: true,
    uses_align_days: false,
    uses_yfinance: true,
    order: 70,
  },
];

export function findStrategyInfo(
  strategyId: string,
  strategies: StrategyInfo[] = FALLBACK_STRATEGIES,
): StrategyInfo | undefined {
  return (
    strategies.find((s) => s.id === strategyId) ||
    FALLBACK_STRATEGIES.find((s) => s.id === strategyId)
  );
}

export function getStrategyName(
  strategyId: string,
  strategies: StrategyInfo[] = FALLBACK_STRATEGIES,
): string {
  return findStrategyInfo(strategyId, strategies)?.name || strategyId;
}

export function getStrategyShortName(
  strategyId: string,
  strategies: StrategyInfo[] = FALLBACK_STRATEGIES,
): string {
  return findStrategyInfo(strategyId, strategies)?.short_name || strategyId;
}

export interface AShareRunParams {
  strategy: StrategyType;
  min_mcap: number;
  min_avg_amount: number;
  min_price: number;
  align_days: number;
  include_gem: boolean;
  include_star: boolean;
  scan_limit: number;
  workers: number;
  top: number;
  use_proxy: boolean;
  clean_chart_filter: boolean;
}

export interface USRunParams {
  strategy: StrategyType;
  top: number;
  align_days: number;
  use_yfinance: boolean;
  clean_chart_filter: boolean;
}

export const DEFAULT_ASHARE_PARAMS: AShareRunParams = {
  strategy: 'stage2',
  min_mcap: 50,
  min_avg_amount: 1.0,
  min_price: 5.0,
  align_days: 7,
  include_gem: true,
  include_star: true,
  scan_limit: 800,
  workers: 12,
  top: 0,
  use_proxy: false,
  clean_chart_filter: true,
};

export const DEFAULT_US_PARAMS: USRunParams = {
  strategy: 'stage2',
  top: 30,
  align_days: 7,
  use_yfinance: true,
  clean_chart_filter: true,
};

export interface FunnelStep {
  name: string;
  count: number;
  dropped: number;
  note: string;
}

export interface PatternCount {
  tag: string;
  count: number;
}

export interface RunSummary {
  id: number;
  market: MarketType;
  strategy: StrategyType;
  batch_id?: number | null;
  status: string;
  params: Record<string, unknown>;
  data_source: string | null;
  result_count: number;
  duration_sec: number;
  error_message: string | null;
  created_at: string;
}

export interface StockRow {
  code?: string;
  symbol?: string;
  longbridge_symbol?: string;
  name: string;
  board?: string;
  exchange?: string;
  industry?: string | null;
  core_themes?: string[] | null;
  user_themes?: string[] | null;
  trade_date?: string;
  close: number;
  change_pct: number;
  rs_score?: number | null;
  perf_3m_pct?: number | null;
  perf_6m_pct?: number | null;
  perf_1y_pct?: number | null;
  pct_from_52w_high?: number | null;
  pct_above_52w_low?: number | null;
  relative_volume_10d?: number | null;
  turnover_pct?: number | null;
  amount_20d_avg_yi?: number | null;
  market_cap_yi?: number | null;
  market_cap_b?: number | null;
  SMA10?: number | null;
  SMA20?: number | null;
  SMA50?: number | null;
  SMA150?: number | null;
  SMA200?: number | null;
  aligned_days?: number | null;
  dist_ma5_pct?: number | null;
  dist_sma10_pct?: number | null;
  dist_ma20_pct?: number | null;
  sma200_1m_chg_pct?: number | null;
  vol_contraction_ratio?: number | null;
  vol_5_30_ratio?: number | null;
  setup_score?: number | null;
  chart_quality_score?: number | null;
  overhead_supply_pct?: number | null;
  pivot_price?: number | null;
  stop_loss_struct?: number | null;
  setup_detail?: string | null;
  pattern_tag: string;
  stop_loss_7pct?: number | null;
  appearance_30d?: AppearanceStats | null;
  [key: string]: unknown;
}

export interface RunDetail extends RunSummary {
  appearance_meta?: AppearanceMeta | null;
  stats: Record<string, unknown>;
  funnel_steps: FunnelStep[];
  pattern_counts: PatternCount[];
  results: StockRow[];
}

export interface BatchChildRunBrief {
  id: number;
  strategy: StrategyType;
  status: string;
  result_count: number;
  duration_sec: number;
  error_message: string | null;
}

export interface BatchSummary {
  id: number;
  market: MarketType;
  strategies: string[];
  status: string;
  params: Record<string, unknown>;
  data_source: string | null;
  total_unique_count: number;
  resonance_count: number;
  duration_sec: number;
  error_message: string | null;
  created_at: string;
  runs: BatchChildRunBrief[];
}

export interface ResonanceStockRow extends StockRow {
  matched_strategies: string[];
  matched_strategy_names: string[];
  match_count: number;
  total_strategies: number;
  strategy_patterns?: Record<string, string>;
  pattern_tags?: string[];
  best_rank?: number;
}

export interface BatchDetail extends BatchSummary {
  appearance_meta?: AppearanceMeta | null;
  run_details: RunDetail[];
  resonance_results: ResonanceStockRow[];
}

export interface TaskStatus {
  task_id: string;
  market: MarketType;
  strategy: StrategyType;
  is_batch?: boolean;
  strategies?: string[];
  status: 'running' | 'completed' | 'failed' | 'cancelled';
  stage: string;
  progress: number;
  done: number;
  total: number;
  kept: number;
  elapsed_sec: number;
  run_id: number | null;
  batch_id?: number | null;
  run_ids?: number[];
  strategy_counts?: Record<string, number>;
  error: string | null;
  logs: string[];
}
