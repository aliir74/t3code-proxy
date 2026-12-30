import { memo, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { getAuthFileIcon, getTypeLabel } from '@/features/authFiles/constants';
import { providerStyle } from '@/features/dashboard/providerStyle';
import { IconChevronLeft } from '@/components/ui/icons';
import type { ResolvedTheme } from '@/types';
import { HOUR_MS, type SeriesPoint } from '../poolModel';
import {
  formatDuration,
  formatMonthDay,
  formatPoolPercent,
  formatResetInstant,
  formatWeekdayTime,
} from '../poolFormat';
import { windowLabel } from '../poolWindowLabels';
import { timelineValue, type Timeline, type TimelineSpan } from '../overviewModel';
import { countLogins } from '@/utils/quota/mistralBudgets';
import s from './Overview.module.scss';

const pointX = (span: TimelineSpan, time: number) =>
  ((time - span.start) / (span.end - span.start)) * 100;
const pointY = (value: number, max: number) => 96 - 92 * Math.min(1, Math.max(0, value / max));

const Plot = memo(function Plot({ line, span }: { line: Timeline; span: TimelineSpan }) {
  const id = useId();
  const view = line.view;
  if (!view?.max) return null;
  const x = (time: number) => Number((pointX(span, time) * 10).toFixed(2));
  const y = (value: number) => Number(pointY(value, view.max).toFixed(2));
  function curve(points: SeriesPoint[], forecast: boolean) {
    if (points.length < 2) return null;
    const d = points.map(({ t, value }, i) => `${i ? 'L' : 'M'}${x(t)},${y(value)}`).join('');
    return (
      <g>
        <path
          d={`${d}V100H${x(points[0].t)}Z`}
          fill={`url(#${id})`}
          opacity={forecast ? 0.38 : 1}
        />
        <path
          d={d}
          fill="none"
          stroke="currentColor"
          strokeWidth={1.7}
          strokeDasharray={forecast ? '5 4' : undefined}
          vectorEffect="non-scaling-stroke"
        />
      </g>
    );
  }
  return (
    <svg aria-hidden="true" viewBox="0 0 1000 100" preserveAspectRatio="none">
      <defs>
        <linearGradient id={id} x1="0" y1="0" x2="0" y2="1">
          <stop stopColor="currentColor" stopOpacity=".23" />
          <stop offset="1" stopColor="currentColor" stopOpacity=".01" />
        </linearGradient>
      </defs>
      {curve(view.recorded, false)}
      {curve(view.projected, true)}
    </svg>
  );
});

interface Props {
  lines: Timeline[];
  windows: Record<string, { labels: Record<string, string> }>;
  span: TimelineSpan;
  theme: ResolvedTheme;
  locale: string;
  filter: string;
  onFilter: (provider: string) => void;
}
export function QuotaTimeline({ lines, windows, span, theme, locale, filter, onFilter }: Props) {
  const { t } = useTranslation();
  const [hover, setHover] = useState<number | null>(null);
  const [pin, setPin] = useState<number | null>(null);
  const cursor = pin ?? hover;
  const day = span.end - span.start <= 24 * HOUR_MS;
  const count = day ? 6 : 7;
  const nowX = pointX(span, span.now);
  const at = span.start + ((cursor ?? nowX) * (span.end - span.start)) / 100;
  const marks = Array.from(
    { length: count + 1 },
    (_, i) => span.start + (i * (span.end - span.start)) / count
  );
  const position = (e: React.PointerEvent | React.MouseEvent) => {
    const box = e.currentTarget.getBoundingClientRect();
    return Math.min(100, Math.max(0, ((e.clientX - box.left) * 100) / box.width));
  };
  return (
    <>
      <div className={`${s.lane} ${s.labels}`}>
        <span>{t('dashboard.col_provider')}</span>
        <span>{t('capacity.left')}</span>
        <div className={s.axis}>
          {marks.map((time, i) => {
            const pos = pointX(span, time);
            if (Math.abs(pos - nowX) < 1) return null;
            return (
              <span
                key={i}
                style={{
                  left: pos + '%',
                  transform: `translateX(-${i === 0 ? 0 : i === count ? 100 : 50}%)`,
                }}
              >
                {day
                  ? new Date(time).toLocaleTimeString(locale, {
                      hour: '2-digit',
                      minute: '2-digit',
                      hour12: false,
                    })
                  : formatMonthDay(time, locale)}
              </span>
            );
          })}
          <b style={{ left: nowX + '%' }}>{t('quota_pool.now')}</b>
        </div>
        <span>{t('capacity.next')}</span>
      </div>
      {lines.map((line) => {
        const { provider, summary, rows, view } = line;
        const name = getTypeLabel(t, provider);
        const icon = getAuthFileIcon(provider, theme);
        const pct = summary.percent;
        const time = summary.nextReset;
        const value = view?.max
          ? timelineValue(at > span.now ? view.projected : view.recorded, at)
          : null;
        const reading =
          value !== null && view?.max ? formatPoolPercent((100 * value) / view.max) : '–';
        const period = summary.key ? windowLabel(t, summary.key, windows[provider]?.labels) : '';
        const coverage =
          summary.measured < summary.enabled
            ? t('capacity.coverage', { measured: summary.measured, enabled: summary.enabled })
            : period;
        return (
          <div className={s.lane} style={providerStyle(provider, theme)} key={provider}>
            <button
              className={s.identity}
              aria-pressed={filter === provider}
              onClick={() => onFilter(filter === provider ? '' : provider)}
            >
              {icon && <img src={icon} width="28" height="28" alt="" />}
              <span>
                <strong>{name}</strong>
                <small>{t('quota_pool.accounts_count', { count: countLogins(rows) })}</small>
              </span>
            </button>
            <div className={s.balance} title={period}>
              <strong className={pct !== null && pct < 20 ? s.warning : ''}>
                {pct === null ? '–' : formatPoolPercent(pct)}
              </strong>
              <small>
                {summary.stale
                  ? t('capacity.stale')
                  : summary.measured < summary.enabled || !view?.max || summary.key !== 'seven_day'
                    ? coverage
                    : t('overview.units', {
                        left: Math.round(view.current),
                        max: Math.round(view.max),
                      })}
              </small>
            </div>
            <div
              role="slider"
              tabIndex={0}
              aria-label={t('overview.inspect_chart', { name })}
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={Number((cursor ?? nowX).toFixed(2))}
              aria-valuetext={`${formatWeekdayTime(at, locale)} · ${reading}`}
              className={s.plot}
              onPointerMove={(e) => {
                if (e.pointerType === 'mouse') setHover(position(e));
              }}
              onPointerLeave={() => setHover(null)}
              onClick={(e) => {
                const x = position(e);
                setPin(pin !== null && Math.abs(pin - x) < 1 ? null : x);
              }}
              onBlur={() => setPin(null)}
              onKeyDown={(e) => {
                if (e.key === 'Escape') {
                  setPin(null);
                  setHover(null);
                  return;
                }
                if (
                  !['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Home', 'End'].includes(
                    e.key
                  )
                )
                  return;
                e.preventDefault();
                const step = (100 * HOUR_MS) / (span.end - span.start) / (day ? 6 : 1);
                setPin(
                  e.key === 'Home'
                    ? 0
                    : e.key === 'End'
                      ? 100
                      : Math.min(
                          100,
                          Math.max(
                            0,
                            (pin ?? nowX) +
                              (e.key === 'ArrowLeft' || e.key === 'ArrowDown' ? -step : step)
                          )
                        )
                );
              }}
            >
              {marks.slice(1, -1).map((time, i) => (
                <i key={i} style={{ left: pointX(span, time) + '%' }} />
              ))}
              <i className={s.now} style={{ left: nowX + '%' }} />
              {view?.max ? (
                <>
                  <Plot line={line} span={span} />
                  <b
                    className={s.dot}
                    style={{
                      left: nowX + '%',
                      top: `calc(10px + (100% - 20px) * ${pointY(view.current, view.max) / 100})`,
                    }}
                  />
                </>
              ) : null}
              {cursor === null && !view?.projected.length && (
                <span className={s.collect}>{t('overview.pending')}</span>
              )}
              {cursor !== null && (
                <div className={s.cursor} style={{ left: cursor + '%' }}>
                  <b style={cursor > 52 ? { right: 5 } : { left: 5 }}>
                    {formatWeekdayTime(at, locale)} · {reading}
                  </b>
                </div>
              )}
            </div>
            <button
              className={s.reset}
              onClick={() => onFilter(filter === provider ? '' : provider)}
              aria-label={
                t('overview.filter', { name }) +
                (time ? ' · ' + formatResetInstant(time, span.now, locale) : '')
              }
            >
              <span>
                {time ? formatDuration(time - span.now) : '–'}
                <small>{time ? formatResetInstant(time, span.now, locale) : '–'}</small>
              </span>
              <IconChevronLeft size={14} />
            </button>
          </div>
        );
      })}
    </>
  );
}
