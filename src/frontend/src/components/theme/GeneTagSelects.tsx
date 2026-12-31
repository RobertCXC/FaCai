import React from 'react';
import {
  CHARACTER_BADGE_CLASSES,
  RECOGNITION_BADGE_CLASSES,
  RELEVANCE_BADGE_CLASSES,
} from '../../styles/tokens';
import {
  CHARACTER_OPTIONS,
  RECOGNITION_OPTIONS,
  RELEVANCE_OPTIONS,
  type CharacterType,
  type RecognitionType,
  type RelevanceType,
} from '../../types/screener';

interface GeneTagSelectsProps {
  relevance: RelevanceType | '';
  character: CharacterType | '';
  recognition: RecognitionType | '';
  onRelevanceChange: (val: RelevanceType | '') => void;
  onCharacterChange: (val: CharacterType | '') => void;
  onRecognitionChange: (val: RecognitionType | '') => void;
  variant: 'form' | 'filter' | 'compact';
}

export const GeneTagSelects: React.FC<GeneTagSelectsProps> = ({
  relevance,
  character,
  recognition,
  onRelevanceChange,
  onCharacterChange,
  onRecognitionChange,
  variant,
}) => {
  const cls =
    variant === 'compact'
      ? 'rounded-lg bg-surface border border-control px-2 py-0.5 text-[10px] text-ink-secondary cursor-pointer'
      : 'h-8 rounded-lg bg-surface border border-control px-2.5 text-xs text-ink focus:border-brand focus:outline-none cursor-pointer';

  const labels =
    variant === 'filter'
      ? { rel: '全部相关度', char: '全部股性', rec: '全部辨识度' }
      : variant === 'compact'
        ? { rel: '相关度', char: '股性', rec: '辨识度' }
        : { rel: '相关度（可选）', char: '股性（可选）', rec: '辨识度（可选）' };

  return (
    <>
      <select
        value={relevance}
        onChange={(e) => onRelevanceChange(e.target.value as RelevanceType | '')}
        aria-label="相关度"
        className={cls}
      >
        <option value="">{labels.rel}</option>
        {RELEVANCE_OPTIONS.map((opt) => (
          <option key={opt} value={opt}>
            {opt}
          </option>
        ))}
      </select>

      <select
        value={character}
        onChange={(e) => onCharacterChange(e.target.value as CharacterType | '')}
        aria-label="股性"
        className={cls}
      >
        <option value="">{labels.char}</option>
        {CHARACTER_OPTIONS.map((opt) => (
          <option key={opt} value={opt}>
            {opt}
          </option>
        ))}
      </select>

      <select
        value={recognition}
        onChange={(e) => onRecognitionChange(e.target.value as RecognitionType | '')}
        aria-label="辨识度"
        className={cls}
      >
        <option value="">{labels.rec}</option>
        {RECOGNITION_OPTIONS.map((opt) => (
          <option key={opt} value={opt}>
            {opt}
          </option>
        ))}
      </select>
    </>
  );
};

interface GenePillSelectsProps {
  relevance: RelevanceType | null;
  character: CharacterType | null;
  recognition: RecognitionType | null;
  onUpdate: (patch: {
    relevance?: RelevanceType | null;
    character?: CharacterType | null;
    recognition?: RecognitionType | null;
  }) => void;
}

export const GenePillSelectCells: React.FC<GenePillSelectsProps> = ({
  relevance,
  character,
  recognition,
  onUpdate,
}) => {
  return (
    <>
      <td className="py-3 px-3.5">
        <select
          value={relevance || ''}
          onChange={(e) =>
            onUpdate({ relevance: (e.target.value as RelevanceType) || null })
          }
          aria-label="相关度"
          className={`rounded-full px-2.5 py-1 text-[11px] focus:outline-none cursor-pointer ${
            relevance ? RELEVANCE_BADGE_CLASSES[relevance] : 'bg-subtle text-ink-muted'
          }`}
        >
          <option value="">未标注</option>
          {RELEVANCE_OPTIONS.map((opt) => (
            <option key={opt} value={opt}>
              {opt}
            </option>
          ))}
        </select>
      </td>

      <td className="py-3 px-3.5">
        <select
          value={character || ''}
          onChange={(e) =>
            onUpdate({ character: (e.target.value as CharacterType) || null })
          }
          aria-label="股性"
          className={`rounded-full px-2.5 py-1 text-[11px] focus:outline-none cursor-pointer ${
            character ? CHARACTER_BADGE_CLASSES[character] : 'bg-subtle text-ink-muted'
          }`}
        >
          <option value="">未标注</option>
          {CHARACTER_OPTIONS.map((opt) => (
            <option key={opt} value={opt}>
              {opt}
            </option>
          ))}
        </select>
      </td>

      <td className="py-3 px-3.5">
        <select
          value={recognition || ''}
          onChange={(e) =>
            onUpdate({ recognition: (e.target.value as RecognitionType) || null })
          }
          aria-label="辨识度"
          className={`rounded-full px-2.5 py-1 text-[11px] focus:outline-none cursor-pointer ${
            recognition ? RECOGNITION_BADGE_CLASSES[recognition] : 'bg-subtle text-ink-muted'
          }`}
        >
          <option value="">未标注</option>
          {RECOGNITION_OPTIONS.map((opt) => (
            <option key={opt} value={opt}>
              {opt}
            </option>
          ))}
        </select>
      </td>
    </>
  );
};
