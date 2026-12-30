import { UI_TOKENS } from '../styles/tokens';
import type { ColorScheme } from '../types/screener';

export interface MoveDirectionColors {
  upText: string;
  downText: string;
  upHex: string;
  downHex: string;
}

export function getMoveDirectionColors(colorScheme: ColorScheme): MoveDirectionColors {
  if (colorScheme === 'cn') {
    return {
      upText: 'text-crimson',
      downText: 'text-emerald',
      upHex: UI_TOKENS.crimson,
      downHex: UI_TOKENS.emerald,
    };
  }
  return {
    upText: 'text-emerald',
    downText: 'text-crimson',
    upHex: UI_TOKENS.emerald,
    downHex: UI_TOKENS.crimson,
  };
}

export function getPriceChangeTextClass(
  val: number | null | undefined,
  colorScheme: ColorScheme,
): string {
  if (val == null || val === 0 || !Number.isFinite(val)) return 'text-ink-secondary';
  const { upText, downText } = getMoveDirectionColors(colorScheme);
  return val > 0 ? upText : downText;
}
