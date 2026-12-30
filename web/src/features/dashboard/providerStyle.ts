import type { CSSProperties } from 'react';
import { getTypeColor } from '@/features/authFiles/constants';
import type { ResolvedTheme } from '@/types';

export const providerStyle = (id: string, theme: ResolvedTheme) => {
  const color =
    id === 'claude' || id === 'codex' || id === 'kimi'
      ? `var(--series-${id})`
      : id === 'gemini' || id === 'gemini-cli'
        ? 'var(--series-gemini)'
        : getTypeColor(id, theme).text;
  return { '--series': color } as CSSProperties;
};
