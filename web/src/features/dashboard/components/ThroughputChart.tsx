import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Collapsible } from '@/components/ui/Collapsible';
import { useThemeStore } from '@/stores';
import { providerStyle } from '../providerStyle';
import { formatCompactNumber, formatPercent } from '@/utils/format';
import { TRAFFIC_BUCKET_MINUTES, type TrafficWindow, type ProviderTraffic } from '../types';
import { axisMax, bucketRangeLabel, providerLabel } from '../utils';
import styles from './ThroughputChart.module.scss';

interface ThroughputChartProps {
  traffic: TrafficWindow;
  providers: ProviderTraffic[];
  failures: boolean;
  selected: number;
  onSelect: (time: string | null) => void;
}

export function ThroughputChart({
  traffic,
  providers,
  failures,
  selected,
  onSelect,
}: ThroughputChartProps) {
  const { t } = useTranslation();
  const theme = useThemeStore((state) => state.resolvedTheme);
  const [activeIndex, setActiveIndex] = useState<number | null>(null);
  const { buckets, totalSuccess, totalFailure, total, peakTotal } = traffic;
  const peak = failures ? Math.max(...buckets.map((b) => b.failed)) : peakTotal;
  const scaleMax = axisMax(peak, 4);
  const ticks = Array.from({ length: 5 }, (_, i) => ({ ratio: i / 4, value: (scaleMax * i) / 4 }));
  const summary = t('dashboard.chart_summary', {
    total,
    success: totalSuccess,
    failed: totalFailure,
    minutes: traffic.windowMinutes,
  });

  const active = activeIndex === null ? null : buckets[activeIndex];
  const activeTotal = active ? active.success + active.failed : 0;
  const count = buckets.length;

  return (
    <figure className={styles.chart} aria-label={summary}>
      <div className={styles.plot}>
        <div className={styles.yAxis} aria-hidden="true">
          {ticks.map((tick) => (
            <span key={tick.ratio} style={{ top: `${(1 - tick.ratio) * 100}%` }}>
              {formatCompactNumber(tick.value)}
            </span>
          ))}
        </div>

        <div className={styles.canvas}>
          {ticks.map((tick) => (
            <span
              key={tick.ratio}
              className={
                tick.ratio === 0 ? `${styles.gridline} ${styles.baseline}` : styles.gridline
              }
              style={{ top: `${(1 - tick.ratio) * 100}%` }}
              aria-hidden="true"
            />
          ))}

          <div
            className={styles.columns}
            role="group"
            aria-label={t('dashboard.inspect_interval', { minutes: TRAFFIC_BUCKET_MINUTES })}
            onMouseLeave={() => setActiveIndex(null)}
          >
            {buckets.map((bucket, index) => {
              const time = bucketRangeLabel(bucket.time, index, count);
              return (
                <button
                  key={time}
                  className={styles.column}
                  aria-label={t('dashboard.interval', {
                    time,
                    total: bucket.success + bucket.failed,
                    failed: bucket.failed,
                  })}
                  aria-pressed={index === selected}
                  data-muted={selected >= 0 && index !== selected}
                  onFocus={() => setActiveIndex(index)}
                  onBlur={() => setActiveIndex(null)}
                  onMouseEnter={() => setActiveIndex(index)}
                  onClick={() => {
                    onSelect(index === selected ? null : time);
                    setActiveIndex(null);
                  }}
                  onKeyDown={(e) => {
                    if (e.key === 'Escape') {
                      onSelect(null);
                      setActiveIndex(null);
                    }
                  }}
                >
                  {providers.map((provider) => {
                    const part = provider.buckets[index];
                    const value = failures ? part.failed : part.success + part.failed;
                    return value > 0 ? (
                      <span
                        key={provider.id}
                        className={styles.bar}
                        style={{
                          ...providerStyle(provider.id, theme),
                          height: (value / scaleMax) * 100 + '%',
                        }}
                      />
                    ) : null;
                  })}
                </button>
              );
            })}
          </div>

          {active && activeIndex !== null ? (
            <div
              className={styles.tooltip}
              style={{
                left: `${((activeIndex + 0.5) / count) * 100}%`,
                transform:
                  activeIndex < count * 0.27
                    ? 'translateX(-10%)'
                    : activeIndex > count * 0.7
                      ? 'translateX(-90%)'
                      : 'translateX(-50%)',
              }}
              role="status"
            >
              <span className={styles.tooltipTime}>
                {bucketRangeLabel(active.time, activeIndex, count)}
              </span>
              <span className={styles.tooltipRow}>
                <span className={`${styles.swatch} ${styles.success}`} aria-hidden="true" />
                {t('dashboard.success')}
                <b>{active.success.toLocaleString()}</b>
              </span>
              <span className={styles.tooltipRow}>
                <span className={`${styles.swatch} ${styles.failure}`} aria-hidden="true" />
                {t('dashboard.failed')}
                <b>{active.failed.toLocaleString()}</b>
              </span>
              <span className={styles.tooltipRow}>
                {t('dashboard.success_rate')}
                <b>{activeTotal > 0 ? formatPercent((active.success / activeTotal) * 100) : '—'}</b>
              </span>
            </div>
          ) : null}
        </div>
      </div>

      <div className={styles.xAxis} aria-hidden="true">
        {buckets.map((bucket, index) => {
          if (index % 2) return null;
          return (
            <span
              key={index}
              data-major={index === 0 || index === Math.floor(count / 2)}
              style={{ left: (index / count) * 100 + '%' }}
            >
              {bucket.time?.split('-')[0] || bucketRangeLabel(bucket.time, index, count)}
            </span>
          );
        })}
        <span>{buckets[buckets.length - 1]?.time?.split('-')[1] || t('quota_pool.now')}</span>
      </div>
      <figcaption className={styles.legend}>
        {providers.map((provider) => (
          <span
            key={provider.id}
            className={styles.legendItem}
            style={providerStyle(provider.id, theme)}
          >
            <i className={styles.swatch} />
            {providerLabel(provider.id, t('dashboard.provider_unknown'))}
            <b>{(failures ? provider.failure : provider.total).toLocaleString()}</b>
          </span>
        ))}
        <span className={styles.hint}>
          {failures && !totalFailure
            ? t('dashboard.no_failures')
            : t('dashboard.inspect_interval', { minutes: TRAFFIC_BUCKET_MINUTES })}
        </span>
      </figcaption>
    </figure>
  );
}

export function ThroughputTable({ buckets }: Pick<TrafficWindow, 'buckets'>) {
  const { t } = useTranslation();
  const count = buckets.length;
  return (
    <Collapsible className={styles.tableToggle} label={t('dashboard.chart_table')}>
      <table className={styles.table}>
        <thead>
          <tr>
            <th scope="col">{t('dashboard.chart_table_window')}</th>
            <th scope="col">{t('dashboard.success')}</th>
            <th scope="col">{t('dashboard.failed')}</th>
            <th scope="col">{t('dashboard.success_rate')}</th>
          </tr>
        </thead>
        <tbody>
          {buckets.map((bucket, index) => {
            const bucketTotal = bucket.success + bucket.failed;
            return (
              <tr key={bucket.time ?? index}>
                <th scope="row">{bucketRangeLabel(bucket.time, index, count)}</th>
                <td>{bucket.success.toLocaleString()}</td>
                <td>{bucket.failed.toLocaleString()}</td>
                <td>
                  {bucketTotal > 0 ? formatPercent((bucket.success / bucketTotal) * 100) : '—'}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </Collapsible>
  );
}
