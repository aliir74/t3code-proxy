import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { IconChevronDown, IconChevronLeft } from '@/components/ui/icons';
import { getAuthFileIcon, getTypeColor, getTypeLabel } from '@/features/authFiles/constants';
import type { ResolvedTheme } from '@/types';
import type { PoolAccountRow } from '../accountRows';
import { summarizeCapacity } from '../capacity';
import { formatDuration, formatPoolPercent, formatResetInstant } from '../poolFormat';
import { windowLabel } from '../poolWindowLabels';
import styles from './CapacitySummary.module.scss';

interface Props {
  providers: readonly string[];
  rows: Record<string, PoolAccountRow[]>;
  windows: Record<string, { primary: string | null; labels: Record<string, string> }>;
  now: number;
  interval: number;
  theme: ResolvedTheme;
  locale: string;
  onSelect: (provider: string) => void;
}

export function CapacitySummary({
  providers,
  rows,
  windows,
  now,
  interval,
  theme,
  locale,
  onSelect,
}: Props) {
  const { t } = useTranslation();
  const [order, setOrder] = useState<'provider' | 'percent' | 'nextReset'>('provider');
  const [reverse, setReverse] = useState(false);
  const items = providers.map((provider) => ({
    provider,
    ...summarizeCapacity(rows[provider] ?? [], windows[provider]?.primary ?? null, now, interval),
  }));
  if (order !== 'provider') {
    items.sort((a, b) => {
      const left = a[order];
      const right = b[order];
      if (left === null || right === null) return Number(left === null) - Number(right === null);
      return reverse ? right - left : left - right;
    });
  }
  const sortButton = (field: typeof order, title: string) => (
    <button
      type="button"
      aria-pressed={order === field}
      onClick={() => {
        setReverse(order === field && !reverse);
        setOrder(field);
      }}
    >
      {title}
      {order === field && field !== 'provider' && (
        <IconChevronDown
          size={13}
          className={reverse ? '' : styles.asc}
          aria-label={t(reverse ? 'capacity.descending' : 'capacity.ascending')}
        />
      )}
    </button>
  );

  if (!items.length) return null;
  return (
    <div className={styles.panel} role="region" aria-label={t('capacity.title')}>
      <div className={styles.heading}>
        <h2>{t('capacity.title')}</h2>
        <span>{t('capacity.hint')}</span>
      </div>
      <div className={styles.columns}>
        {sortButton('provider', t('capacity.provider'))}
        <span className={styles.window}>{t('capacity.window')}</span>
        {sortButton('percent', t('capacity.left'))}
        <span className={styles.readings}>{t('capacity.readings')}</span>
        {sortButton('nextReset', t('capacity.next'))}
      </div>
      {items.map(({ provider, key, percent, enabled, measured, nextReset, stale }) => {
        const icon = getAuthFileIcon(provider, theme);
        const label = key ? windowLabel(t, key, windows[provider]?.labels) : '';
        return (
          <button
            type="button"
            key={provider}
            className={styles.row}
            onClick={() => onSelect(provider)}
          >
            <span className={styles.provider}>
              {icon && <img src={icon} alt="" width={18} height={18} />}
              <span>{getTypeLabel(t, provider)}</span>
            </span>
            <span className={styles.window} title={label}>
              {label || '—'}
            </span>
            <span className={styles.gauge}>
              <span className={styles.track} aria-hidden="true">
                {percent !== null && (
                  <span
                    style={{
                      width: percent + '%',
                      backgroundColor: getTypeColor(provider, theme).text,
                    }}
                  />
                )}
              </span>
              <strong>{percent === null ? '—' : formatPoolPercent(percent)}</strong>
            </span>
            <span className={styles.readings}>
              <span className={styles.full}>{t('capacity.coverage', { measured, enabled })}</span>
              <span className={styles.short}>
                {t('capacity.mobile_coverage', { measured, enabled })}
              </span>
              {stale && <span className={styles.stale}>{t('capacity.stale')}</span>}
            </span>
            <span
              className={styles.reset}
              title={nextReset ? formatResetInstant(nextReset, now, locale) : undefined}
            >
              {nextReset ? formatDuration(nextReset - now) : '—'}
            </span>
            <IconChevronLeft size={14} className={styles.arrow} aria-hidden="true" />
          </button>
        );
      })}
    </div>
  );
}
