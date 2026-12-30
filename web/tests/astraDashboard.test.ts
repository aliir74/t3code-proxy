import { describe, expect, spyOn, test } from 'bun:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createInstance } from 'i18next';
import { I18nextProvider } from 'react-i18next';
import en from '@/i18n/locales/en.json';
import { QuotaTimeline } from '@/features/quota/components/QuotaTimeline';
import { apiKeyUsageApi, authFilesApi } from '@/services/api';
import { fetchActivitySnapshot } from '@/features/dashboard/hooks/useDashboardOverview';
import { intervalTraffic, providerTraffic } from '@/features/dashboard/utils';
import {
  accountList,
  forecastRange,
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
  test('refreshes both sources together and rejects mixed ten-minute windows', async () => {
    const bucket = (time: string) => [{ time, success: 1, failed: 0 }];
    const files = spyOn(authFilesApi, 'list').mockResolvedValue({ files: [] });
    const keys = spyOn(apiKeyUsageApi, 'getUsage').mockResolvedValue({});
    try {
      expect(await fetchActivitySnapshot()).toMatchObject({ files: [], partial: false });
      files.mockResolvedValue({ files: [{ name: 'a', recentRequests: bucket('11:50-12:00') }] });
      keys.mockResolvedValue({ codex: { '|example': { recent_requests: bucket('12:00-12:10') } } });
      expect(await fetchActivitySnapshot()).toBeNull();
      files.mockResolvedValue({
        files: [{ name: 'a', disabled: true, recent_requests: bucket('12:00-12:10') }],
      });
      const next = await fetchActivitySnapshot();
      expect(next?.files[0].disabled).toBe(true);
      expect(next?.usageByProvider.get('codex')?.size).toBe(1);
      expect(files).toHaveBeenCalledTimes(3);
      expect(keys).toHaveBeenCalledTimes(3);
      keys.mockRejectedValue(new Error('unsupported'));
      const partial = await fetchActivitySnapshot();
      expect(partial?.partial).toBe(true);
      expect(partial?.usageByProvider.size).toBe(0);
      expect(partial?.files).toHaveLength(1);
    } finally {
      files.mockRestore();
      keys.mockRestore();
    }
  });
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
  test('shows the reported quota name in the timeline and its tooltip', async () => {
    const i18n = createInstance();
    await i18n.init({ lng: 'en', resources: { en: { translation: en } } });
    const key = 'group_gemini_models_gemini_weekly';
    const label = 'Gemini Models weekly';
    const base = line();
    const timeline = createElement(QuotaTimeline, {
      lines: [{ ...base, provider: 'antigravity', summary: { ...base.summary, key } }],
      windows: { antigravity: { labels: { [key]: label } } },
      span: timelineSpan(now, 7),
      theme: 'light',
      locale: 'en',
      filter: '',
      onFilter: () => {},
    });
    const html = renderToStaticMarkup(createElement(I18nextProvider, { i18n }, timeline));
    expect(html).toContain('title="' + label + '"');
    expect(html).toContain('<small>' + label + '</small>');
  });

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
  test('the warning survives zooming in past the predicted depletion', () => {
    const later = normalizeQuotaHistory({
      enabled: true,
      now,
      interval_seconds: 600,
      accounts: [{ auth_index: 'a', provider: 'claude', weight: 1 }],
      samples: Array.from({ length: 19 }, (_, i) => ({
        auth_index: 'a',
        t: now - ((18 - i) * H) / 6,
        windows: { seven_day: { used_percent: i, period_hours: 168, resets_at: now + 48 * H } },
      })),
    });
    const rows = buildPoolAccountRows(later, 'claude', [input], now);
    const [day, week, fortnight] = ([1, 7, 14] as const).map((days) =>
      providerTimeline('claude', rows, 'seven_day', later, undefined, timelineSpan(now, days))
    );
    expect(week.gap?.empty).toBeGreaterThan(now + 12 * H);
    expect(day.view?.poolEmptyAt).toBeNull();
    expect(day.gap).toEqual(week.gap);
    expect(week.gap).toEqual(fortnight.gap);
    expect(forecastRange(now, now + 10 * H)).toBe(1);
    expect(forecastRange(now, now + 48 * H)).toBe(7);
    expect(forecastRange(now, now + 120 * H)).toBe(14);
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
