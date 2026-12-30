import { describe, expect, test } from 'bun:test';
import { intervalTraffic, providerTraffic } from '@/features/dashboard/utils';
import {
  accountList,
  overviewStatus,
  providerTimeline,
  timelineSpan,
  timelineValue,
} from '@/features/quota/overviewModel';
import { buildPoolAccountRows } from '@/features/quota/accountRows';
import { HOUR_MS as H } from '@/features/quota/poolModel';
import { normalizeQuotaHistory } from '@/services/api/quotaHistory';

const provider = { id: 'codex', credentials: 2, accounts: 2, active: 1 };
describe('Activity window', () => {
  test('aligns a short series to the right and adds credentials consistently across intervals', () => {
    const traffic = providerTraffic(
      provider,
      [
        [
          { success: 12, failed: 0 },
          { success: 8, failed: 2 },
        ],
        [{ success: 5, failed: 1 }],
      ],
      3
    );
    expect(traffic).toMatchObject({ total: 28, failure: 3, success: 25 });
    expect(intervalTraffic(traffic, 0)).toMatchObject({ total: 0, successRate: null });
    expect(intervalTraffic(traffic, 1)).toMatchObject({ total: 12, successRate: 100 });
    expect(intervalTraffic(traffic, 2)).toMatchObject({
      total: 16,
      failure: 3,
      successRate: 81.25,
    });
  });
  test('never invents activity for a provider with no recent requests', () => {
    expect(providerTraffic(provider, [], 3)).toMatchObject({
      total: 0,
      successRate: null,
      buckets: Array(3).fill({ success: 0, failed: 0 }),
    });
  });
});

const now = Date.UTC(2026, 11, 29, 12);
const history = normalizeQuotaHistory({
  enabled: true,
  now,
  interval_seconds: 600,
  accounts: [{ auth_index: 'a', provider: 'claude', weight: 1 }],
  samples: Array.from({ length: 19 }, (_, i) => ({
    auth_index: 'a',
    t: now - ((18 - i) * H) / 6,
    windows: {
      seven_day: { used_percent: 78 + i, period_hours: 168, resets_at: now + 10 * H },
    },
  })),
});
const input = {
  authIndex: 'a',
  label: 'private@example.com',
  plan: 'max_20x',
  disabled: false,
  accountStatus: 'cooling' as const,
};
const [row] = buildPoolAccountRows(history, 'claude', [input], now);
const line = (rows = [row]) =>
  providerTimeline('claude', rows, 'seven_day', history, undefined, timelineSpan(now, 7));

describe('Overview', () => {
  test('starts each range at its correct lookback and includes now', () => {
    for (const [days, hours] of [
      [1, 12],
      [7, 96],
      [14, 168],
    ] as const) {
      const span = timelineSpan(now, days);
      expect(now - span.start).toBe(hours * H);
      expect(span.end - span.start).toBe(days * 24 * H);
    }
  });
  test('does not interpolate across a reset or extend before and after readings', () => {
    const points = [
      { t: 0, value: 50 },
      { t: 2, value: 20 },
      { t: 2, value: 100 },
      { t: 4, value: 80 },
      { t: 6, value: 95 },
    ];
    expect([-1, 1, 2, 3, 5, 7].map((at) => timelineValue(points, at))).toEqual([
      null,
      35,
      100,
      90,
      80,
      null,
    ]);
    expect(timelineValue([], 0)).toBeNull();
  });
  test('warns only when a measured pool will empty before reset', () => {
    const complete = line();
    expect(complete.gap?.reset).toBe(now + 10 * H);
    expect(complete.gap?.empty).toBeLessThan(now + 10 * H);
    expect(complete.units.get('a')).toBe(100);
    expect(line([{ ...row, error: 'failed' }]).gap).toBeNull();
    expect(line([row, { ...row, authIndex: 'b', windows: {} }]).gap).toBeNull();
    expect(line([{ ...row, windows: {} }]).view).toBeNull();
  });
  test('only a timed restriction counts as cooling', () => {
    expect(overviewStatus(row, row.weekly, now, 600)).toBe('cooling');
    const revoked = { ...row, accountStatus: 'error' as const };
    expect(overviewStatus(revoked, row.weekly, now, 600)).toBe('unavailable');
    expect(accountList([line([revoked])], '', '', true, true, 'reset', false)).toHaveLength(0);
  });
  test('filters by provider, plan and cooling state, excluding labels from masked search', () => {
    const lines = [
      line([row, { ...row, label: 'other', authIndex: 'b', accountStatus: 'active' }]),
    ];
    const filter = (query: string, reveal = false, onlyCooling = false, provider = 'claude') =>
      accountList(lines, provider, query, onlyCooling, reveal, 'reset', false);
    expect(filter('private')).toHaveLength(0);
    expect(filter('private', true)).toHaveLength(1);
    expect(filter('max 20x')).toHaveLength(2);
    expect(filter('claude', false, true)).toHaveLength(1);
    expect(filter('', false, false, 'codex')).toHaveLength(0);
  });
});
