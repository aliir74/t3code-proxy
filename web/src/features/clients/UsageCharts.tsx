import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { SegmentedControl } from '@/components/ui/Tabs';
import { IconX } from '@/components/ui/icons';
import { axisMax } from '@/features/dashboard/utils';
import type { ClientUsageReport, ClientUsageRow } from '@/services/api';
import { formatCompactNumber as compact } from '@/utils/format';
import { usageBuckets, usagePercent, type ClientSeries, type Metric } from './usage';
import s from './clients.module.scss';

interface ChartProps {
  report: ClientUsageReport;
  chart: ClientSeries;
  metric: Metric;
  selected: ClientUsageRow | null;
  onSelect: (client: ClientUsageRow | null) => void;
  onMetric: (metric: Metric) => void;
}

const day = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', timeZone: 'UTC' });

// Give each slice its own hit area, independent of SVG dash hit testing.
function slicePath(start: number, size: number) {
  const point = (fraction: number) => {
    const angle = fraction * 2 * Math.PI;
    return [60 + 50 * Math.cos(angle), 60 + 50 * Math.sin(angle)].join(' ');
  };
  const span = size - Math.min(0.0055, size / 6);
  return 'M ' + point(start) + ' A 50 50 0 ' + (span > 0.5 ? 1 : 0) + ' 1 ' + point(start + span);
}

function History({ report, chart, metric, selected }: ChartProps) {
  const { t } = useTranslation();
  const bars = useRef<HTMLDivElement>(null);
  const [tip, setTip] = useState<{ index: number; clicked?: boolean } | null>(null);
  const focus = tip?.index ?? null;
  const visible = focus !== null;
  useEffect(() => {
    if (!visible) return;
    const outside = (event: PointerEvent) => {
      if (!bars.current?.contains(event.target as Node)) setTip(null);
    };
    const escape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setTip(null);
    };
    document.addEventListener('pointerdown', outside, true);
    document.addEventListener('keydown', escape);
    return () => {
      document.removeEventListener('pointerdown', outside, true);
      document.removeEventListener('keydown', escape);
    };
  }, [visible]);
  const buckets = useMemo(
    () => usageBuckets(report, chart, metric, selected),
    [report, chart, metric, selected]
  );
  const peak = Math.max(...buckets.map((b) => b.total));
  const max = axisMax(peak, 4);
  const active = focus === null ? undefined : buckets[focus];
  const dateLabel = (b: (typeof buckets)[number]) =>
    b.from === b.to ? day.format(b.from) : day.format(b.from) + ' – ' + day.format(b.to);
  const interval = Math.ceil(buckets.length / 4);
  const position = focus === null ? 0 : (100 * (focus + 0.5)) / buckets.length;
  return (
    <div className={s.history}>
      <div className={s.plot}>
        {[0, 1, 2, 3, 4].map((i) => (
          <span className={s.grid} key={i} aria-hidden="true" style={{ bottom: i * 25 + '%' }}>
            <span>{compact((i * max) / 4)}</span>
          </span>
        ))}
        <div
          ref={bars}
          className={s.bars}
          onPointerLeave={(e) => {
            if (e.pointerType === 'mouse') setTip(null);
          }}
        >
          {buckets.map((bucket, i) => {
            const label = dateLabel(bucket);
            const values = bucket.values
              .map((value, j) =>
                value
                  ? (chart.series[j].client?.label ?? t('clients.others')) +
                    ' ' +
                    value.toLocaleString()
                  : ''
              )
              .filter(Boolean);
            return (
              <button
                key={bucket.from}
                type="button"
                aria-label={[label, bucket.total.toLocaleString(), ...values].join(', ')}
                onFocus={(e) => {
                  if (e.currentTarget.matches(':focus-visible')) setTip({ index: i });
                }}
                onBlur={() => setTip(null)}
                onPointerEnter={(e) => {
                  if (e.pointerType === 'mouse') setTip({ index: i });
                }}
                onClick={() =>
                  setTip((prev) =>
                    prev?.index === i && prev.clicked ? null : { index: i, clicked: true }
                  )
                }
                data-active={focus === i}
              >
                {bucket.values.map((value, j) =>
                  value > 0 ? (
                    <span
                      key={j}
                      style={{
                        height: (100 * value) / max + '%',
                        background: chart.series[j].color,
                      }}
                    />
                  ) : null
                )}
                <time
                  data-dense={buckets.length > 8}
                  data-show={
                    i === buckets.length - 1 ||
                    (i % interval === 0 && i + interval <= buckets.length - 1)
                  }
                  data-edge={
                    buckets.length > 8
                      ? i === 0
                        ? 'first'
                        : i === buckets.length - 1
                          ? 'last'
                          : undefined
                      : undefined
                  }
                >
                  {day.format(bucket.from)}
                </time>
              </button>
            );
          })}
        </div>
        {active && focus !== null && (
          <div
            role="status"
            className={s.tooltip}
            style={{
              left: position + '%',
              transform: 'translateX(-' + position + '%)',
            }}
          >
            <strong>
              {dateLabel(active)} <b>{active.total.toLocaleString()}</b>
            </strong>
            {active.values.map(
              (v, j) =>
                v > 0 && (
                  <div key={j}>
                    <i style={{ background: chart.series[j].color }} />
                    <span>{chart.series[j].client?.label ?? t('clients.others')}</span>
                    <b>{v.toLocaleString()}</b>
                  </div>
                )
            )}
          </div>
        )}
      </div>
      <div className={s.axisNote}>
        <span>
          {t('clients.activity', {
            active: report.summary.active_clients,
            configured: report.summary.configured_clients,
          })}
        </span>
        {t(buckets[0].from === buckets[0].to ? 'clients.daily' : 'clients.grouped', {
          days: buckets[0].days,
        })}
      </div>
    </div>
  );
}

export function UsageCharts(props: ChartProps) {
  const { t } = useTranslation();
  const { selected, chart, metric, onSelect, onMetric, report } = props;
  const { series, total } = chart;
  const items = [
    { value: 'requests', label: t('clients.col_requests') },
    { value: 'total_tokens', label: t('clients.tokens') },
    { value: 'failed', label: t('clients.col_failed') },
  ] as const;
  const label = items.find((i) => i.value === metric)?.label;
  const shareTitle = {
    requests: t('clients.share_requests'),
    total_tokens: t('clients.share_total_tokens'),
    failed: t('clients.share_failed'),
  }[metric];
  const current = selected ?? report.summary;
  const count = selected?.requests ?? report.summary.total_requests;
  const failed = selected?.failed ?? report.summary.failed_requests;
  const latency = current.avg_latency_ms;
  const displayLatency =
    latency < 1000
      ? t('clients.ms_value', { value: latency })
      : t('clients.s_value', {
          value: (latency / 1000).toLocaleString(undefined, { maximumFractionDigits: 1 }),
        });
  const share = (value: number) => usagePercent(value, total);
  const segments = series.filter((entry) => entry.value > 0);
  return (
    <div className={s.charts}>
      <section>
        <div className={s.chartHead}>
          <h2>
            {selected ? (
              <button
                className={s.clear}
                onClick={() => onSelect(null)}
                aria-label={t('clients.clear_filter', { client: selected.label })}
              >
                <span>{selected.label}</span>
                <IconX size={14} />
              </button>
            ) : (
              t('clients.all_clients')
            )}
          </h2>
          <SegmentedControl
            items={items}
            size="sm"
            ariaLabel={t('clients.metric')}
            value={metric}
            onChange={onMetric}
          />
        </div>
        <div className={s.stats}>
          <div>
            <b>{compact(count)}</b>
            {t('clients.stat_requests')}
          </div>
          <div>
            <b className={count && !failed ? s.good : undefined}>
              {usagePercent(count - failed, count)}
            </b>
            {t('dashboard.success_rate')}
          </div>
          <div>
            <b>{compact(current.total_tokens)}</b>
            {t('clients.stat_tokens')}
          </div>
          <div>
            <b>{count ? displayLatency : '–'}</b>
            {t('clients.stat_latency')}
          </div>
        </div>
        <History key={metric + ':' + report.now_ms + ':' + selected?.key_hash} {...props} />
      </section>
      <section className={s.share}>
        <h2>{shareTitle}</h2>
        <div className={s.mix}>
          <div className={s.donut} aria-hidden="true">
            <svg viewBox="0 0 120 120">
              {!total && <circle cx="60" cy="60" r="50" stroke="var(--border)" />}
              {segments.map(({ client, value, start, color }, i) => {
                const slice = {
                  'data-selectable': !!client,
                  pointerEvents: client ? 'stroke' : 'none',
                  stroke: color,
                  opacity: !selected || selected === client ? 1 : 0.24,
                  onClick: client ? () => onSelect(client === selected ? null : client) : undefined,
                };
                return segments.length === 1 ? (
                  <circle key={i} cx="60" cy="60" r="50" {...slice} />
                ) : (
                  <path key={i} d={slicePath(start / total, value / total)} {...slice} />
                );
              })}
            </svg>
            <div>
              <strong>{selected ? share(selected[metric]) : compact(total)}</strong>
              <span>{selected?.label ?? label}</span>
            </div>
          </div>
          <div className={s.legend}>
            {series.map(({ client, value, color }) => {
              const name = client?.label ?? t('clients.others');
              return (
                <button
                  key={client?.key_hash ?? 'others'}
                  type="button"
                  disabled={!client}
                  aria-pressed={!!client && selected === client}
                  onClick={() => onSelect(client === selected ? null : client)}
                >
                  <i style={{ background: color }} />
                  <span title={name}>{name}</span>
                  <b>{share(value)}</b>
                </button>
              );
            })}
          </div>
        </div>
        <div className={s.hint}>
          {total === 0
            ? t(metric === 'failed' ? 'clients.no_failures' : 'clients.no_tokens')
            : t('clients.filter_hint')}
        </div>
      </section>
    </div>
  );
}
