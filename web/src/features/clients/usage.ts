import { formatPercent } from '@/utils/format';
import type { ClientUsageReport, ClientUsageRow } from '@/services/api/clientUsage';

export type Metric = 'requests' | 'total_tokens' | 'failed';
const dayMs = 86_400_000;
const colors = ['codex', 'gemini', 'claude', 'kimi', 'extra'];

interface Series {
  client: ClientUsageRow | null;
  color: string;
  value: number;
  start: number;
}

// Keep a small, nonzero share visible even if rounding would hide it.
export function usagePercent(value: number, total: number) {
  if (!total) return '–';
  const percent = (100 * value) / total;
  if (value > 0 && percent < 0.1) return '<0.1%';
  if (value < total && percent > 99.9) return '>99.9%';
  return formatPercent(percent);
}

// The API sorts by tokens. Rank by the chosen metric before grouping smaller
// clients, so even a zero-token failure can lead the chart.
export function clientSeries(
  clients: ClientUsageRow[],
  metric: Metric,
  selected: ClientUsageRow | null
) {
  const visible = [...clients].sort((a, b) => b[metric] - a[metric]).slice(0, colors.length);
  if (selected && !visible.includes(selected)) visible[visible.length - 1] = selected;
  // Preserve the original palette slots for clients that remain visible.
  const base = clients.slice(0, colors.length);
  const free = colors.filter((_, i) => !visible.includes(base[i]));
  let total = 0;
  const series: Series[] = visible.map((client) => {
    const color = colors[base.indexOf(client)] ?? free.shift();
    const start = total;
    total += client[metric];
    return { client, color: 'var(--series-' + color + ')', value: client[metric], start };
  });
  const index = new Map(visible.map((client, i) => [client.key_hash, i]));
  if (clients.length > visible.length) {
    const value = clients.reduce((n, c) => (index.has(c.key_hash) ? n : n + c[metric]), 0);
    series.push({ client: null, color: 'var(--muted-foreground)', value, start: total });
    total += value;
  }
  return { series, total, index };
}

export type ClientSeries = ReturnType<typeof clientSeries>;

// The store keys days in UTC. A rolling week can include two partial
// days. Keep both and fill gaps without extending "All" back to 1970.
export function usageBuckets(
  report: ClientUsageReport,
  chart: ClientSeries,
  metric: Metric,
  selected: ClientUsageRow | null
) {
  const end = Math.floor(report.now_ms / dayMs);
  const dayNumber = (day: string) => Date.parse(day + 'T00:00:00Z') / dayMs;
  const start =
    report.since_ms > 0
      ? Math.floor(report.since_ms / dayMs)
      : report.daily.reduce((first, row) => Math.min(first, dayNumber(row.day)), end);
  const length = Math.max(1, end - start + 1);
  const step = Math.ceil(length / 31);
  const buckets = Array.from({ length: Math.ceil(length / step) }, (_, i) => ({
    from: (start + i * step) * dayMs,
    to: Math.min(end, start + (i + 1) * step - 1) * dayMs,
    days: step,
    values: chart.series.map(() => 0),
    total: 0,
  }));
  for (const row of report.daily) {
    if (selected && row.key_hash !== selected.key_hash) continue;
    const bucket = buckets[Math.floor((dayNumber(row.day) - start) / step)];
    if (!bucket) continue;
    const i = chart.index.get(row.key_hash) ?? chart.series.length - 1;
    bucket.values[i] += row[metric];
    bucket.total += row[metric];
  }
  return buckets;
}
