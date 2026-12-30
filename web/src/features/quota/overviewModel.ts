import type { QuotaHistory } from '@/services/api';
import { formatPlanName } from './poolPrefs';
import { summarizeCapacity } from './capacity';
import { isReadingStale, type WindowReading, type PoolAccountRow } from './accountRows';
import { buildPoolView, DAY_MS, type PlanWeights, type SeriesPoint } from './poolModel';

export type TimelineDays = 1 | 7 | 14;
export function timelineSpan(now: number, days: TimelineDays) {
  const start = now - (days === 7 ? 4 : days / 2) * DAY_MS;
  return { start, end: start + days * DAY_MS, now };
}
export type TimelineSpan = ReturnType<typeof timelineSpan>;

export function forecastRange(now: number, reset: number): TimelineDays {
  return ([1, 7, 14] as const).find((days) => timelineSpan(now, days).end >= reset) ?? 14;
}

export function providerTimeline(
  provider: string,
  rows: readonly PoolAccountRow[],
  primary: string | null,
  history: QuotaHistory,
  weights: PlanWeights | undefined,
  span: TimelineSpan
) {
  const summary = summarizeCapacity(rows, primary, span.now, history.intervalSeconds);
  const view = summary.key
    ? buildPoolView(history, {
        provider,
        window: summary.key,
        weights,
        now: span.now,
        spanStart: span.start,
        spanEnd: span.end,
        burnWindowHours: 3,
        futureUsage: 'same',
      })
    : null;
  const empty = view?.forecastEmptyAt;
  const reset = summary.nextReset;
  // Do not infer an outage from stale, partial or missing readings.
  const gap =
    empty != null &&
    reset != null &&
    empty < reset &&
    view?.burnEstimate.ready &&
    !summary.stale &&
    summary.enabled === summary.measured
      ? { empty, reset }
      : null;
  const units = new Map(
    view?.tracks.map((track) => [track.authIndex, Math.round(track.share * 1000) / 10])
  );
  return { provider, rows, summary, view, gap, units };
}
export type Timeline = ReturnType<typeof providerTimeline>;

// Do not extend a series into unobserved history. At a reset the last sample wins.
export function timelineValue(points: readonly SeriesPoint[], at: number) {
  if (!points.length || at < points[0].t || at > points[points.length - 1].t) return null;
  let lo = 0,
    hi = points.length;
  while (lo < hi) {
    const mid = (lo + hi) >>> 1;
    if (points[mid].t <= at) lo = mid + 1;
    else hi = mid;
  }
  const a = points[lo - 1],
    b = points[lo];
  if (!b || b.value >= a.value) return a.value;
  return a.value + ((b.value - a.value) * (at - a.t)) / (b.t - a.t);
}

export function accountList(
  timelines: Timeline[],
  provider: string,
  search: string,
  coolingOnly: boolean,
  showEmails: boolean,
  sort: 'reset' | 'left' | 'account',
  reverse: boolean
) {
  const query = search.trim().toLowerCase();
  const rows = timelines
    .filter((line) => !provider || line.provider === provider)
    .flatMap((line) =>
      line.rows.map((row, index) => ({
        row,
        number: index + 1,
        units: line.units.get(row.authIndex),
        provider: line.provider,
        reading: line.summary.key ? row.windows[line.summary.key] : null,
      }))
    )
    .filter(
      ({ row, provider }) =>
        (!coolingOnly || (row.accountStatus === 'cooling' && !row.disabled)) &&
        [provider, row.plan, formatPlanName(row.plan), showEmails ? row.label : '']
          .join(' ')
          .toLowerCase()
          .includes(query)
    );
  return rows.sort((a, b) => {
    const sign = reverse ? -1 : 1;
    if (sort === 'account')
      return sign * (showEmails ? a.row.label.localeCompare(b.row.label) : a.number - b.number);
    const field = sort === 'left' ? 'remaining' : 'resetsAt';
    const x = a.reading?.[field],
      y = b.reading?.[field];
    return x == null || y == null ? Number(x == null) - Number(y == null) : sign * (x - y);
  });
}

export function overviewStatus(
  row: PoolAccountRow,
  reading: WindowReading | null,
  now: number,
  interval: number
) {
  if (row.disabled || row.accountStatus === 'disabled') return 'disabled';
  if (row.signIn) return 'signin';
  if (row.accountStatus === 'cooling') return 'cooling';
  if (row.accountStatus === 'error') return 'unavailable';
  if (row.error) return 'error';
  if (row.exhausted) return 'empty';
  if (!reading) return 'unknown';
  if (isReadingStale(reading.readAt, now, interval)) return 'stale';
  return row.accountStatus === 'warning' ? 'warning' : 'active';
}
