import { expect, test } from 'bun:test';
import { summarizeCapacity } from '@/features/quota/capacity';
import type { PoolAccountRow } from '@/features/quota/accountRows';

const now = 4_000_000;
const row = (remaining: number | null, weight = 1, reset = now + 9000): PoolAccountRow => ({
  authIndex: 'sample',
  label: 'sample',
  disabled: false,
  plan: null,
  weight,
  weekly: null,
  fiveHour: null,
  exhausted: false,
  isNext: false,
  lastReadAt: now,
  error: '',
  windows: { weekly: remaining === null ? null : { remaining, resetsAt: reset, readAt: now } },
});

test('compares plan-weighted shares and only counts accounts with a reading', () => {
  const summary = summarizeCapacity(
    [row(100), row(0, 3, now + 20), row(null), { ...row(100, 9), disabled: true }],
    'weekly',
    now,
    600
  );
  expect(summary).toEqual({
    key: 'weekly',
    percent: 25,
    enabled: 3,
    measured: 2,
    nextReset: now + 20,
    stale: false,
  });
});

test('unread is distinct from empty and past reset times stay out of sorting', () => {
  expect(summarizeCapacity([row(null)], 'weekly', now, 600).percent).toBeNull();
  expect(summarizeCapacity([row(0, 1, now - 1)], 'weekly', now, 600)).toMatchObject({
    percent: 0,
    nextReset: null,
  });
});

test('uses one fallback period and flags old or failed reads', () => {
  const short = { ...row(null), windows: { short: { remaining: 42, resetsAt: null, readAt: 1 } } };
  expect(summarizeCapacity([short], 'weekly', now, 60)).toMatchObject({
    key: 'short',
    percent: 42,
    stale: true,
  });
  expect(
    summarizeCapacity([short, { ...row(50), error: 'unavailable' }], 'weekly', now, 60)
  ).toMatchObject({ key: 'weekly', percent: 50, stale: true, measured: 1 });
});
