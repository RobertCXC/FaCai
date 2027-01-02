import React, { useEffect, useRef, useState } from 'react';
import { AlertCircle, CheckCircle2, Loader2, Plus, Tag } from 'lucide-react';
import { api } from '../../api/client';
import type {
  CharacterType,
  RecognitionType,
  RelevanceType,
  StockLookupResponse,
  ThemeMarketType,
} from '../../types/screener';
import { GeneTagSelects } from './GeneTagSelects';

interface ThemeQuickAddFormProps {
  market: ThemeMarketType;
  themeId: number;
  subThemeOptions: string[];
  onAdded: () => Promise<void>;
  onClearBannerError: () => void;
}

export const ThemeQuickAddForm: React.FC<ThemeQuickAddFormProps> = ({
  market,
  themeId,
  subThemeOptions,
  onAdded,
  onClearBannerError,
}) => {
  const [symbolInput, setSymbolInput] = useState('');
  const [lookupResult, setLookupResult] = useState<StockLookupResponse | null>(null);
  const [lookupError, setLookupError] = useState<string | null>(null);
  const [lookingUp, setLookingUp] = useState(false);
  const lookupSeqRef = useRef(0);
  const inFlightLookupKeyRef = useRef<string | null>(null);
  const lastLookupRef = useRef<{ key: string; at: number; ok: boolean } | null>(null);

  const [addRelevance, setAddRelevance] = useState<RelevanceType | ''>('');
  const [addCharacter, setAddCharacter] = useState<CharacterType | ''>('');
  const [addRecognition, setAddRecognition] = useState<RecognitionType | ''>('');
  const [addSubTheme, setAddSubTheme] = useState('');
  const [addLogic, setAddLogic] = useState('');
  const [showUsExtraTags, setShowUsExtraTags] = useState(false);
  const [addingStock, setAddingStock] = useState(false);

  useEffect(() => {
    lookupSeqRef.current += 1;
    inFlightLookupKeyRef.current = null;
    lastLookupRef.current = null;
    setSymbolInput('');
    setLookupResult(null);
    setLookupError(null);
    setLookingUp(false);
    setAddRelevance('');
    setAddCharacter('');
    setAddRecognition('');
    setAddSubTheme('');
    setAddLogic('');
    setShowUsExtraTags(false);
  }, [market]);

  useEffect(() => {
    lookupSeqRef.current += 1;
    inFlightLookupKeyRef.current = null;
    lastLookupRef.current = null;
    setLookupResult(null);
    setLookupError(null);
    setLookingUp(false);
    setSymbolInput('');
    setAddLogic('');
  }, [themeId]);

  const handleLookupSymbol = async (raw: string, source: 'blur' | 'click') => {
    const trimmed = raw.trim();
    if (!trimmed) {
      lookupSeqRef.current += 1;
      inFlightLookupKeyRef.current = null;
      lastLookupRef.current = null;
      setLookupResult(null);
      setLookupError(null);
      return;
    }

    const key = `${market}:${trimmed.toUpperCase()}`;
    if (inFlightLookupKeyRef.current === key) {
      return;
    }
    const last = lastLookupRef.current;
    const now = Date.now();
    if (last && last.key === key) {
      // Avoid duplicate requests when onBlur + onClick fire in the same interaction,
      // or when blurring again after a successful lookup for unchanged input.
      if (now - last.at < 350 || (source === 'blur' && last.ok)) {
        return;
      }
    }

    const seq = ++lookupSeqRef.current;
    inFlightLookupKeyRef.current = key;
    lastLookupRef.current = { key, at: now, ok: false };
    setLookingUp(true);
    setLookupError(null);
    try {
      const res = await api.lookupStock(trimmed, market);
      if (seq === lookupSeqRef.current) {
        setLookupResult(res);
        lastLookupRef.current = { key, at: Date.now(), ok: true };
      }
    } catch (err: unknown) {
      if (seq === lookupSeqRef.current) {
        setLookupResult(null);
        setLookupError(err instanceof Error ? err.message : '行情校验失败');
        lastLookupRef.current = { key, at: Date.now(), ok: false };
      }
    } finally {
      if (inFlightLookupKeyRef.current === key) {
        inFlightLookupKeyRef.current = null;
      }
      if (seq === lookupSeqRef.current) {
        setLookingUp(false);
      }
    }
  };

  const handleAddStock = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!themeId || !symbolInput.trim()) return;
    lookupSeqRef.current += 1;
    inFlightLookupKeyRef.current = null;
    lastLookupRef.current = null;
    setLookingUp(false);
    setAddingStock(true);
    onClearBannerError();
    setLookupError(null);
    try {
      await api.addThemeStock(themeId, {
        symbol: symbolInput.trim(),
        sub_theme: addSubTheme.trim(),
        relevance: addRelevance || null,
        character: addCharacter || null,
        recognition: addRecognition || null,
        core_logic: addLogic.trim(),
      });
      lookupSeqRef.current += 1;
      inFlightLookupKeyRef.current = null;
      lastLookupRef.current = null;
      setSymbolInput('');
      setLookupResult(null);
      setAddSubTheme('');
      setAddRelevance('');
      setAddCharacter('');
      setAddRecognition('');
      setAddLogic('');
      await onAdded();
    } catch (err: unknown) {
      setLookupError(err instanceof Error ? err.message : '添加标的失败');
    } finally {
      setAddingStock(false);
    }
  };

  return (
    <section className="rounded-xl bg-surface p-4 shadow-card space-y-2.5">
      <div className="flex items-center justify-between">
        <span className="text-xs font-semibold text-ink flex items-center gap-1.5">
          <Plus className="w-3.5 h-3.5 text-brand" />
          3 秒极速入库（自动校验代码并补全名称）
        </span>
        {market === 'us' && (
          <button
            type="button"
            onClick={() => setShowUsExtraTags((v) => !v)}
            className="inline-flex items-center gap-1 text-[11px] font-medium text-ink-secondary hover:text-brand cursor-pointer"
          >
            <Tag className="w-3 h-3" />
            {showUsExtraTags ? '收起基因标签' : '补充基因标签（可选）'}
          </button>
        )}
      </div>

      <form onSubmit={handleAddStock} className="flex flex-wrap items-center gap-2">
        <div className="flex items-center gap-1.5">
          <input
            type="text"
            value={symbolInput}
            onChange={(e) => {
              setSymbolInput(e.target.value);
              lastLookupRef.current = null;
              if (lookupResult) setLookupResult(null);
              if (lookupError) setLookupError(null);
            }}
            onBlur={() => void handleLookupSymbol(symbolInput, 'blur')}
            placeholder={
              market === 'ashare' ? '输入代码如 600519 / 300750' : '输入代码如 NVDA / BRK.B'
            }
            className="h-8 w-48 rounded-lg bg-surface border border-control px-3 text-xs font-mono text-ink placeholder:text-ink-muted placeholder:font-sans focus:border-brand focus:outline-none"
          />
          <button
            type="button"
            disabled={lookingUp || !symbolInput.trim()}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => void handleLookupSymbol(symbolInput, 'click')}
            className="h-8 px-3 rounded-lg bg-surface hover:bg-row-hover border border-control text-[11px] font-medium text-ink-secondary hover:text-ink disabled:opacity-40 cursor-pointer"
          >
            {lookingUp ? '校验中...' : '校验'}
          </button>
        </div>

        {(market === 'ashare' || showUsExtraTags) && (
          <GeneTagSelects
            variant="form"
            relevance={addRelevance}
            character={addCharacter}
            recognition={addRecognition}
            onRelevanceChange={setAddRelevance}
            onCharacterChange={setAddCharacter}
            onRecognitionChange={setAddRecognition}
          />
        )}

        <input
          type="text"
          maxLength={60}
          list="sub-theme-datalist"
          value={addSubTheme}
          onChange={(e) => setAddSubTheme(e.target.value)}
          placeholder="细分方向（可选，如：电解质）"
          className="h-8 w-44 rounded-lg bg-surface border border-control px-3 text-xs text-ink placeholder:text-ink-muted focus:border-brand focus:outline-none"
        />
        <datalist id="sub-theme-datalist">
          {subThemeOptions.map((opt) => (
            <option key={opt} value={opt} />
          ))}
        </datalist>

        <input
          type="text"
          maxLength={200}
          value={addLogic}
          onChange={(e) => setAddLogic(e.target.value)}
          placeholder={
            market === 'ashare'
              ? '一句话实锤（如：供货核心模组占营收40%）'
              : '一句话逻辑备注（可选）'
          }
          className="h-8 flex-1 min-w-[220px] rounded-lg bg-surface border border-control px-3 text-xs text-ink placeholder:text-ink-muted focus:border-brand focus:outline-none"
        />

        <button
          type="submit"
          disabled={addingStock || !symbolInput.trim()}
          className="inline-flex items-center gap-1.5 h-8 px-3.5 rounded-lg text-xs font-semibold bg-brand hover:bg-brand-hover text-white disabled:opacity-40 cursor-pointer"
        >
          {addingStock ? (
            <Loader2 className="w-3.5 h-3.5 animate-spin" />
          ) : (
            <Plus className="w-3.5 h-3.5" />
          )}
          加入主题
        </button>
      </form>

      {(lookupResult || lookupError) && (
        <div className="text-xs">
          {lookupResult ? (
            <span className="inline-flex items-center gap-1.5 px-3 py-1 rounded-lg bg-emerald-bg text-emerald">
              <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
              校验通过：
              <strong className="font-mono">{lookupResult.symbol}</strong>
              <span className="text-ink">{lookupResult.name}</span>
              <span className="text-[11px] text-ink-secondary">
                （数据源：{lookupResult.source}）
              </span>
            </span>
          ) : (
            <span className="inline-flex items-center gap-1.5 px-3 py-1 rounded-lg bg-crimson-bg text-crimson">
              <AlertCircle className="w-3.5 h-3.5 shrink-0" />
              {lookupError}
            </span>
          )}
        </div>
      )}
    </section>
  );
};
