import { describe, expect, test } from 'bun:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import '../src/i18n/index';
import { QuotaPoolCard } from '@/features/quota/components/QuotaPoolCard';
import { buildQuotaHistoryFixture } from '@/features/quota/__fixtures__/quotaHistory';
import { defaultPoolSpan, focusChartWindows, providerWindows } from '@/features/quota/poolModel';
import { normalizeQuotaHistory, type QuotaHistory } from '@/services/api/quotaHistory';

const now = Date.UTC(2026, 10, 14, 12);
const history = normalizeQuotaHistory(buildQuotaHistoryFixture(now).payload);
const span = defaultPoolSpan(now);

function charts(data: QuotaHistory, loading = false, drainRate = false) {
  return renderToStaticMarkup(
    createElement(QuotaPoolCard, {
      provider: 'claude',
      chartsOnly: true,
      drainRate,
      history: data,
      windows: focusChartWindows(providerWindows(data, 'claude')),
      weights: {},
      weightsMode: 'local',
      onSaveWeights: async () => {},
      showAccounts: false,
      spanStart: span.start,
      spanEnd: span.end,
      now,
      burnWindowHours: 3,
      futureUsage: 'same',
      resolvedTheme: 'dark',
      locale: 'en',
      accountCount: 6,
      loading,
    })
  );
}

describe('Overview charts', () => {
  test('starts with the overall week even if a scoped limit arrived first', () => {
    const windows = providerWindows(history, 'claude').reverse();
    expect(focusChartWindows(windows)[0]).toBe('seven_day');
    expect(focusChartWindows([])).toEqual([]);
  });

  test('offers the reported limits, draws one forecast and omits account identifiers', () => {
    const markup = charts(history);
    expect(markup).toContain('Fable weekly');
    expect(markup).toContain('5-hour');
    expect(markup).toContain('of 600%');
    expect(markup).toContain('%/h');
    expect(markup.match(/<svg /g)).toHaveLength(1);
    expect(markup).not.toContain('@example.com');
    expect(markup).toContain('type="range"');
    expect(markup).toContain('aria-label="Explore Weekly over time"');
    expect(markup).toMatch(/aria-valuetext="Weekly: [^"]+ of 600% left"/);
  });

  test('a single reading has no burn estimate and a missing window has no tab', () => {
    const latest = history.samples.findLast(
      (sample) => sample.authIndex === 'c1' && !sample.error
    )!;
    const markup = charts({
      ...history,
      samples: [{ ...latest, windows: { seven_day: latest.windows.seven_day } }],
    });
    expect(markup).toContain('Collecting data');
    expect(markup).not.toContain('%/h');
    expect(markup).not.toContain('Fable weekly');
    expect(markup).not.toContain('role="tablist"');
  });

  test('drain mode uses hourly units for the graph and keeps the capacity headline', () => {
    const markup = charts(history, false, true);
    expect(markup).toContain('Weekly hourly use over 3h');
    expect(markup).toContain('of 600%');
    expect(markup).toContain('0%/h');
    expect(markup).not.toContain(' left');
  });

  test('distinguishes loading from an account with no readings', () => {
    const empty = { ...history, samples: [] };
    expect(charts(empty, true)).toContain('aria-busy="true"');
    expect(charts(empty)).toContain('No quota reading');
    expect(charts(empty)).not.toContain('type="range"');
  });

  test('failed polls never render provider error details as chart values', () => {
    const failed = {
      ...history,
      samples: history.samples.map((sample) => ({ ...sample, error: 'upstream detail' })),
    };
    const markup = charts(failed);
    expect(markup).toContain('No quota reading');
    expect(markup).not.toMatch(/upstream detail|NaN|Infinity|Invalid Date|type="range"/);
  });
});
