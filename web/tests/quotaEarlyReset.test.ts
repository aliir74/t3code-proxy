import { describe, expect, test } from 'bun:test';
import { normalizeQuotaHistory } from '../src/services/api/quotaHistory';
import { buildPoolView, HOUR_MS as H, recordedDrainRate } from '../src/features/quota/poolModel';
import {
  buildResetLanes,
  projectResetLane,
  upcomingResets,
} from '../src/features/quota/resetCalendarModel';

const now = Date.UTC(2026, 11, 15, 12);
const original = now + 48 * H;
const refill = now - H;
const options = {
  now,
  spanStart: now - 72 * H,
  spanEnd: now + 180 * H,
  provider: 'codex',
  window: 'weekly',
  burnWindowHours: 3,
  futureUsage: 'same' as const,
};

// Synthetic management response. The failed poll brackets an unexpected weekly refill.
function recorded(next: number | null, provider = 'codex') {
  const reading = (t: number, used: number, reset: number | null) => ({
    t,
    auth_index: 'sample',
    windows: {
      seven_day: { used_percent: used, resets_at: reset, period_hours: 168 },
      five_hour: { used_percent: 30, resets_at: now + H, period_hours: 5 },
    },
  });
  return normalizeQuotaHistory({
    enabled: true,
    interval_seconds: 600,
    now,
    accounts: [{ auth_index: 'sample', provider, plan: 'plus' }],
    samples: [
      reading(now - 3 * H, 80, original),
      reading(now - 2 * H, 83, original),
      { t: now - 1.5 * H, auth_index: 'sample', error: 'request failed' },
      reading(refill, 3, next),
      reading(now, 6, next),
    ],
  });
}

describe('early weekly refills', () => {
  test.each([original, refill + 168 * H, now + 12 * H, null])(
    'preserves the observed boundary and uses the latest schedule (%s)',
    (next) => {
      const history = recorded(next);
      const [week, short] = buildResetLanes(history, { now });
      expect(week.observed).toMatchObject([{ at: refill, unspent: 17 }]);
      expect(short.observed).toEqual([]);
      expect(upcomingResets([week, short], now, 5).map((event) => event.at)).toEqual(
        next === null ? [] : [next]
      );
      const bars = projectResetLane(week, options.spanStart, options.spanEnd, now);
      expect(bars.filter((bar) => bar.state === 'past')).toMatchObject([
        { startMs: original - 168 * H, endMs: refill, remaining: 17 },
      ]);
      if (next !== null) {
        expect(bars.find((bar) => bar.state === 'live')).toMatchObject({
          startMs: refill,
          endMs: next,
          remaining: 94,
        });
      }
      const view = buildPoolView(history, options);
      expect(view.current).toBe(94);
      expect(view.jumps.filter((jump) => !jump.projected)).toMatchObject([
        { t: refill, amount: 80 },
      ]);
      expect(view.nextReset?.at ?? null).toBe(next);
      expect(view.burnEstimate.ticks).toBe(9);
      expect(view.burnEstimate.sustainedRate).toBeCloseTo(3);
      expect(view.burnRate).toBeCloseTo(3);
      expect(recordedDrainRate(view, 3).at(-1)!.value).toBeCloseTo(3);
      expect(view.projected.find((point) => point.t === now + H)!.value).toBeCloseTo(91);
    }
  );

  test('a postponed deadline and a one-point correction do not imply a refill', () => {
    const history = recorded(now + 140 * H);
    history.samples[3].windows.seven_day.usedPercent = 82;
    history.samples[4].windows.seven_day.usedPercent = 85;
    const [week] = buildResetLanes(history, { now: original + H });
    expect(week.observed).toEqual([]);
    expect(week.resetsAt).toBe(now + 140 * H);
    expect(buildPoolView(history, options).burnEstimate.ticks).toBe(6);
  });

  test('an early refill and the next scheduled one each close exactly one window', () => {
    const history = recorded(original);
    const [week] = buildResetLanes(history, { now: original + H });
    expect(week.observed).toMatchObject([
      { at: refill, unspent: 17 },
      { at: original, unspent: 94 },
    ]);
    const bars = projectResetLane(week, options.spanStart, options.spanEnd, original + H);
    expect(bars.map((bar) => bar.remaining)).toEqual([17, 94, 100]);
  });

  test('a deadline delayed across a poll creates neither a spike nor a second charge', () => {
    const history = recorded(now + H);
    const oldDeadline = now - 0.5 * H;
    history.samples[3].windows.seven_day = {
      usedPercent: 85,
      periodHours: 168,
      resetsAt: oldDeadline,
    };
    history.samples[4].windows.seven_day.usedPercent = 86;
    const [week] = buildResetLanes(history, { now });
    expect(week.observed).toEqual([]);
    const view = buildPoolView(history, options);
    expect(view.burnEstimate.ticks).toBe(6);
    expect(view.jumps.filter((jump) => !jump.projected)).toEqual([]);
    expect(view.nextReset?.at).toBe(now + H);
  });

  test('a later deadline correction is unavailable to a forecast made before that poll', () => {
    const history = recorded(now + H);
    history.samples[3].windows.seven_day.resetsAt = now - 0.5 * H;
    const earlier = { ...options, now: now - 0.25 * H };
    const prefix = { ...history, samples: history.samples.slice(0, -1) };
    expect(buildPoolView(history, earlier)).toEqual(buildPoolView(prefix, earlier));
  });

  test('a new period opening between polls can confirm a refill even after heavy use', () => {
    const history = recorded(refill + 168 * H);
    history.samples[3].windows.seven_day.usedPercent = 15;
    history.samples[4].windows.seven_day.usedPercent = 18;
    expect(buildResetLanes(history, { now })[0].observed).toMatchObject([
      { at: refill, unspent: 17 },
    ]);
    expect(buildPoolView(history, options).burnEstimate.ticks).toBe(21);
  });

  test('a repeated expired deadline cannot overwrite newer reported usage', () => {
    const history = recorded(refill);
    history.samples[0].windows.seven_day.resetsAt = refill;
    history.samples[1].windows.seven_day.resetsAt = refill;
    const [week] = buildResetLanes(history, { now });
    expect(week.observed).toEqual([{ at: refill, unspent: 17 }]);
    expect(week.remaining).toBe(94);
    expect(buildPoolView(history, options).current).toBe(94);
  });

  test('invalid dates are not interpreted as refills or scheduled resets', () => {
    for (const value of [0, -1, '0', 1e18]) {
      const history = normalizeQuotaHistory({
        samples: [
          { t: now, auth_index: 'a', windows: { weekly: { used_percent: 88, resets_at: value } } },
        ],
      });
      expect(history.samples[0].windows.weekly.resetsAt).toBeNull();
    }
  });

  test('an undone Antigravity spike is absent in both views', () => {
    const history = recorded(now + 160 * H, 'antigravity');
    history.samples[4].windows.seven_day = {
      usedPercent: 85,
      periodHours: 168,
      resetsAt: original,
    };
    const [week] = buildResetLanes(history, { now });
    expect(week.observed).toEqual([]);
    const view = buildPoolView(history, {
      ...options,
      provider: 'antigravity',
      window: 'seven_day',
    });
    expect(view.burnEstimate.ticks).toBe(5);
  });
});

test('manual polls capture two off-grid refills and the intervening drain', () => {
  const minute = H / 60;
  const history = normalizeQuotaHistory({
    interval_seconds: 600,
    accounts: [{ auth_index: 'a', provider: 'codex' }],
    samples: [
      [9, 80],
      [7, 2],
      [4, 60],
      [2, 5],
    ].map(([ago, used]) => ({
      t: now - ago * minute,
      auth_index: 'a',
      windows: { seven_day: { used_percent: used, period_hours: 168, resets_at: original } },
    })),
  });
  const view = buildPoolView(history, options);
  const events = [now - 7 * minute, now - 2 * minute];
  expect(view.jumps.filter((j) => !j.projected).map((j) => j.t)).toEqual(events);
  expect(buildResetLanes(history, { now })[0].observed.map((r) => r.at)).toEqual(events);
  expect(view.current).toBe(95);
});

test('corrupt timestamps, duplicate accounts and implausible periods cannot inflate a pool', () => {
  const account = { auth_index: 'a', provider: 'codex' };
  const history = normalizeQuotaHistory(
    {
      now: 1e30,
      accounts: [null, account, account, { auth_index: 'b', provider: 'constructor' }],
      samples: [0, -1, 1e25, 'invalid', now].map((t) => ({
        t,
        auth_index: 'a',
        windows: {
          seven_day: { used_percent: 70, period_hours: 1e-10, resets_at: now + H },
          five_hour: { used_percent: -1, period_hours: 5 },
        },
      })),
    },
    now
  );
  expect(history.now).toBe(now);
  expect(history.accounts).toHaveLength(1);
  expect(history.samples).toHaveLength(1);
  expect(history.samples[0].windows.five_hour.usedPercent).toBeNull();
  const view = buildPoolView(history, { ...options, futureUsage: 'none' });
  expect(view.current).toBe(30);
  expect(view.max).toBe(100);
  expect(view.projected.length).toBeLessThan(1000);
  expect(view.projected.at(-1)?.value).toBe(100);
});
