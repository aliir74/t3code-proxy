import { isReadingStale, type PoolAccountRow } from './accountRows';

// Compare one window per provider. Summing 5-hour and weekly limits would count
// the same allowance twice. Keep missing readings distinct from an empty pool.
export function summarizeCapacity(
  rows: readonly PoolAccountRow[],
  primary: string | null,
  now: number,
  interval: number
) {
  const enabled = rows.filter((row) => !row.disabled && row.signIn !== 'required');
  const key =
    primary && enabled.some((row) => row.windows[primary])
      ? primary
      : enabled.flatMap((row) => Object.keys(row.windows).filter((k) => row.windows[k]))[0];
  let total = 0;
  let left = 0;
  let measured = 0;
  let stale = false;
  let nextReset: number | null = null;
  for (const row of enabled) {
    const reading = key ? row.windows[key] : null;
    if (!reading) continue;
    measured++;
    total += row.weight;
    left += row.weight * reading.remaining;
    stale ||= Boolean(row.error) || isReadingStale(reading.readAt, now, interval);
    if (reading.resetsAt !== null && reading.resetsAt > now) {
      nextReset = Math.min(nextReset ?? Infinity, reading.resetsAt);
    }
  }
  return {
    key,
    percent: total > 0 ? left / total : null,
    measured,
    enabled: enabled.length,
    stale,
    nextReset,
  };
}
