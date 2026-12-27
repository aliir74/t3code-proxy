import { normalizeQuotaHistory } from '../../src/services/api/quotaHistory';

const H = 3_600_000;
const step = H / 6;
const week = 168 * H;
// Monday before the New York fall-back. The first renewal is in the repeated hour.
export const start = Date.parse('2026-10-26T00:00:00-04:00');
export const original = Date.parse('2026-11-01T01:50:00-04:00');
export const revised = Date.parse('2026-11-01T01:10:00-05:00');
export const early = start + 60 * H;
export const outage = start + (9 * 24 + 8) * H;

// Integer work units keep the oracle independent of rounded provider counters,
// missed readings and reset inference. A unit costs 1/3 weekly point on Pro,
// twice that on Plus. Each five-hour allowance buys 8% of the weekly one.
export function quotaCycles(provider: 'codex' | 'claude') {
  const percent = provider === 'codex' ? Math.floor : (n: number) => Math.round(n * 10) / 10;
  const accounts = [
    { auth_index: 'primary', provider, weight: 2, plan: provider === 'codex' ? 'pro' : 'max' },
    { auth_index: 'reserve', provider, weight: 1, plan: provider === 'codex' ? 'plus' : 'pro' },
  ];
  const states = accounts.map(({ weight }, index) => ({
    capacity: 150 * weight,
    weekEnd: original + index * 12 * H,
    shortEnd: 0,
    weekly: 0,
    short: 0,
  }));
  const samples = [];
  const hourly = Array<number>(3 * 168).fill(0);
  for (let i = 0; i <= hourly.length * 6; i++) {
    const t = start + i * step;
    const hour = Math.floor(i / 6);
    const day = Math.floor(hour / 24);
    const working = day % 7 < 5 && hour % 24 >= 8 && hour % 24 < 18;
    // A midday burst pushes work onto the smaller login until the first refills.
    let demand = working ? (hour % 24 === 11 ? 2 : 1) : 0;
    for (const [index, state] of states.entries()) {
      if (index === 0 && t === original) state.weekEnd = revised;
      if (index === 0 && t === early) state.weekly = 0;
      if (t >= state.weekEnd) {
        state.weekly = 0;
        state.weekEnd += week;
      }
      if (t >= state.shortEnd) {
        state.short = 0;
        state.shortEnd = 0;
      }

      const auth_index = accounts[index].auth_index;
      if (t >= outage && t < outage + 8 * H) {
        // Half the polls time out, the others never run. Work continues.
        if (i % 2 === 0) samples.push({ t, auth_index, error: 'timeout' });
      } else {
        const windows = {
          seven_day: {
            used_percent: percent((100 * state.weekly) / state.capacity),
            period_hours: 168,
            resets_at: state.weekEnd,
          },
          five_hour: {
            used_percent: percent((100 * state.short) / (state.capacity * 0.08)),
            period_hours: 5,
            resets_at: state.shortEnd || null,
          },
        };
        samples.push({
          t,
          auth_index,
          windows: t === early - step ? { five_hour: windows.five_hour } : windows,
        });
      }

      const served = Math.min(
        demand,
        state.capacity - state.weekly,
        state.capacity * 0.08 - state.short
      );
      if (!served) continue;
      if (!state.shortEnd) state.shortEnd = t + 5 * H;
      state.weekly += served;
      state.short += served;
      hourly[hour] += served;
      demand -= served;
    }
  }
  const now = start + hourly.length * H;
  const history = normalizeQuotaHistory({
    enabled: true,
    now,
    interval_seconds: 600,
    accounts,
    samples,
  });
  return { history, hourly };
}
