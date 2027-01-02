import type { AppearanceStats, MarketType } from './common';

export type ThemeMarketType = MarketType;
export type RelevanceType = '核心正宗' | '产业链受益' | '纯情绪蹭概念';
export type CharacterType = '连板妖股' | '趋势中军' | '20cm弹性' | '跟风老庄';
export type RecognitionType = '老龙头' | '核心前排' | '补涨小弟';

export const RELEVANCE_OPTIONS: RelevanceType[] = [
  '核心正宗',
  '产业链受益',
  '纯情绪蹭概念',
];

export const CHARACTER_OPTIONS: CharacterType[] = [
  '连板妖股',
  '趋势中军',
  '20cm弹性',
  '跟风老庄',
];

export const RECOGNITION_OPTIONS: RecognitionType[] = [
  '老龙头',
  '核心前排',
  '补涨小弟',
];

export interface StockLookupResponse {
  symbol: string;
  name: string;
  market: ThemeMarketType;
  source: string;
  eastmoney_url: string | null;
}

export interface Theme {
  id: number;
  name: string;
  market: ThemeMarketType;
  description: string;
  is_archived: boolean;
  stock_count: number;
  created_at: string;
  updated_at: string;
}

export interface ThemeRefItem {
  id: number;
  name: string;
}

export interface ThemeStockItem {
  id: number;
  theme_id: number;
  symbol: string;
  name: string;
  market: ThemeMarketType;
  sub_theme: string;
  relevance: RelevanceType | null;
  character: CharacterType | null;
  recognition: RecognitionType | null;
  core_logic: string;
  updated_at: string;
  eastmoney_url: string | null;
  other_themes: ThemeRefItem[];
  appearance_30d?: AppearanceStats | null;
}

export interface ThemeStockBatchItem {
  symbol: string;
  name: string;
  sub_theme?: string;
  relevance?: RelevanceType | null;
  character?: CharacterType | null;
  recognition?: RecognitionType | null;
  core_logic?: string;
}

export interface ThemeStockBatchCreateResponse {
  added_count: number;
  skipped_count: number;
  added_items: ThemeStockItem[];
  skipped_symbols: string[];
}

export interface LongbridgeFailedSymbol {
  symbol: string;
  reason: string;
}

export interface ThemePushLongbridgeResponse {
  group_name: string;
  action: string;
  success_count: number;
  failed_count: number;
  previous_count: number;
  succeeded_symbols: string[];
  failed_symbols: LongbridgeFailedSymbol[];
  message: string;
}

export type ThemeImportFormat = 'auto' | 'json' | 'text';
export type ThemeImportDuplicatePolicy = 'skip' | 'update';

export interface ThemeImportStockError {
  symbol: string;
  reason: string;
}

export interface ThemeImportStockReport {
  symbol: string;
  name: string;
  status: 'add' | 'update' | 'skip';
  sub_theme: string;
  relevance: RelevanceType | null;
  character: CharacterType | null;
  recognition: RecognitionType | null;
  core_logic: string;
}

export interface ThemeImportThemeReport {
  theme_id: number | null;
  name: string;
  description: string;
  action: 'create' | 'merge';
  added_count: number;
  updated_count: number;
  skipped_count: number;
  error_count: number;
  stocks: ThemeImportStockReport[];
  errors: ThemeImportStockError[];
  warnings: string[];
}

export interface ThemeImportResponse {
  detected_format: 'json' | 'text';
  dry_run: boolean;
  market: ThemeMarketType;
  on_duplicate: ThemeImportDuplicatePolicy;
  created_themes: number;
  merged_themes: number;
  added_stocks: number;
  updated_stocks: number;
  skipped_stocks: number;
  error_count: number;
  last_theme_id: number | null;
  warnings: string[];
  themes: ThemeImportThemeReport[];
}
