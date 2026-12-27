import { describe, expect, test } from 'bun:test';
import { early, original, outage, quotaCycles, revised, start } from './fixtures/quotaCycles';
import {
  buildAccountTracks,
  buildPoolView,
  estimateBurnRate,
  HOUR_MS as H,
} from '../src/features/quota/poolModel';
import { buildResetLanes } from '../src/features/quota/resetCalendarModel';

for (const provider of ['codex', 'claude'] as const) {
  describe(provider + ' three-week replay', () => {
    const { history, hourly } = quotaCycles(provider);
    const viewAt = (now: number) =>
      buildPoolView(history, {
        provider,
        window: 'weekly',
        now,
        spanStart: now - H,
        spanEnd: now + 3 * H,
        futureUsage: 'same',
        burnWindowHours: 3,
      });

    for (const window of ['weekly', 'five_hour']) {
      test(window + ' next-hour error and forecast coverage', () => {
        const tracks = buildAccountTracks(history, provider, window);
        const cost = window === 'weekly' ? 1 / 3 : 100 / 24;
        let error = 0;
        let ready = 0;
        let activeReady = 0;
        let active = 0;
        let activeError = 0;
        // Score every hour, including provisional estimates. No future
        // observations or corrected deadlines reach the estimator.
        for (const [hour, units] of hourly.entries()) {
          const now = start + hour * H;
          const prefix = tracks.map((track) => ({
            ...track,
            points: track.points.filter((p) => p.t <= now),
          }));
          const estimate = estimateBurnRate(prefix, now, 3);
          error += Math.abs(estimate.rate - units * cost);
          if (estimate.ready) ready++;
          if (units > 0) {
            active++;
            activeError += Math.abs(estimate.rate - units * cost);
            if (estimate.ready) activeReady++;
          }
        }
        const mae = error / hourly.length;
        expect(ready).toBeGreaterThan(0.9 * hourly.length);
        expect(activeReady).toBeGreaterThan(0.9 * active);
        expect(mae).toBeLessThan(window === 'weekly' ? 0.8 : 8.5);
        expect(activeError / active).toBeLessThan(window === 'weekly' ? 1.2 : 12.5);
      });
    }

    test('early refill, revised deadline in a repeated hour and later weekly renewals', () => {
      const lanes = buildResetLanes(history, { now: history.now });
      const week = lanes.find((l) => l.authIndex === 'primary' && l.windowKey === 'seven_day')!;
      expect(week.observed.map((reset) => reset.at)).toEqual([
        early,
        revised,
        revised + 168 * H,
        revised + 336 * H,
      ]);
      expect(week.observed[0].originalDeadline).toBe(original);
      expect(viewAt(original - 1).nextReset?.at).toBe(original);
      expect(viewAt(original).nextReset?.at).toBe(revised);
      expect(viewAt(revised - 1).current).toBe(viewAt(original).current);
      expect(viewAt(revised).current).toBeGreaterThan(viewAt(original).current);
    });

    test('a quiet weekend is measurable, an outage and the first returning poll are not', () => {
      expect(viewAt(start + 144 * H).burnEstimate).toMatchObject({ ready: true, rate: 0 });
      for (const now of [outage + 2 * H, outage + 8 * H]) {
        const view = viewAt(now);
        expect(view.burnEstimate).toMatchObject({ ready: false, rate: 0 });
        expect(view.projected).toEqual([]);
      }
      expect(viewAt(outage + 10 * H).burnEstimate.ready).toBe(true);
    });

    test('the five-hour cap diverts work to the reserve until the primary resets', () => {
      const view = viewAt(start + 12 * H);
      expect(view.max).toBe(150);
      const [primary, reserve] = view.accounts;
      const at = (line: typeof primary, hour: number) =>
        line.projected.filter((p) => p.t <= start + hour * H).at(-1)!.value;
      expect(at(primary, 13)).toBe(at(primary, 12));
      expect(at(reserve, 13)).toBeLessThan(at(reserve, 12));
      expect(at(primary, 14)).toBeLessThan(at(primary, 13));
      expect(at(reserve, 14)).toBe(at(reserve, 13));
    });
  });
}
