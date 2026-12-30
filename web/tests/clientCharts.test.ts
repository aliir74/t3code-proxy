import { describe, expect, test } from 'bun:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createInstance } from 'i18next';
import { I18nextProvider } from 'react-i18next';
import en from '@/i18n/locales/en.json';
import { clientSeries, usageBuckets, usagePercent } from '@/features/clients/usage';
import { UsageCharts } from '@/features/clients/UsageCharts';
import { Breakdown } from '@/features/clients/Breakdown';
import type { ClientUsageReport, ClientUsageRow } from '@/services/api/clientUsage';

const i18n = createInstance();
await i18n.init({ lng: 'en', resources: { en: { translation: en } } });
const render = (component: ReturnType<typeof createElement>) =>
  renderToStaticMarkup(createElement(I18nextProvider, { i18n }, component));
const tokens = {
  input_tokens: 90,
  cached_tokens: 55,
  output_tokens: 10,
  reasoning_tokens: 3,
  total_tokens: 100,
};
const stats = { ...tokens, avg_latency_ms: 1120 };
const client = (label: string, requests: number): ClientUsageRow => ({
  ...stats,
  requests,
  label,
  key_hash: 'key-' + label,
  failed: 0,
  configured: true,
  share_percent: 50,
  last_seen_ms: Date.parse('2026-12-29T00:02Z'),
});
const a = client('Studio', 3);
const b = client('Mobile', 2);
const report: ClientUsageReport = {
  since_ms: Date.parse('2026-12-22T00:03Z'),
  now_ms: Date.parse('2026-12-29T00:03Z'),
  summary: {
    ...stats,
    active_clients: 2,
    configured_clients: 2,
    total_requests: 5,
    failed_requests: 0,
    total_tokens: 200,
  },
  clients: [a, b],
  daily: [
    { ...a, client_label: a.label, day: '2026-12-29' },
    { ...b, client_label: b.label, day: '2026-12-22' },
  ],
  models: [a, b].map((c) => ({ ...c, client_label: c.label, model: c.label + '-model' })),
  recent: [],
};
describe('client usage', () => {
  test('the header has a readable label for each connection state', () => {
    for (const status of ['connecting', 'connected', 'disconnected', 'error']) {
      expect(i18n.exists('common.' + status + '_status')).toBe(true);
    }
  });
  test('only individual client slices have a clickable stroke, including a sole client', () => {
    const ring = (clients: ClientUsageRow[]) =>
      render(
        createElement(UsageCharts, {
          report: { ...report, clients, daily: [] },
          chart: clientSeries(clients, 'requests', null),
          metric: 'requests',
          selected: null,
          onSelect: () => {},
          onMetric: () => {},
        })
      );
    expect(ring([a, b])).toMatch(/<path [^>]*A 50 50 0 1 1 /);
    expect(ring([a])).toMatch(/<circle [^>]*pointer-events="stroke"/);
    const grouped = ring(Array.from({ length: 7 }, (_, i) => client(String(i), i + 1)));
    expect(grouped.match(/<path [^>]*pointer-events="stroke"/g)).toHaveLength(5);
    expect(grouped).toMatch(/<path [^>]*pointer-events="none"/);
  });
  test('token meters use exact counts even when the server rounds to zero or 100 percent', () => {
    const table = (total: number) => {
      const clients = [
        { ...a, total_tokens: total ? total - 1 : 0, share_percent: total ? 100 : 0 },
        { ...b, total_tokens: total ? 1 : 0, share_percent: 0 },
      ];
      return render(
        createElement(Breakdown, {
          report: { ...report, clients, summary: { ...report.summary, total_tokens: total } },
          chart: clientSeries(clients, 'total_tokens', null),
          selected: null,
          onSelect: () => {},
        })
      );
    };
    const tiny = table(10000);
    expect(tiny).toContain('&lt;0.1%');
    expect(tiny).toContain('&gt;99.9%');
    expect(tiny).toContain('width:0.01%');
    expect(table(0)).not.toContain('0%</div>');
  });
  test('preserves both partial UTC days, zero days and the selected metric independently of recent events', () => {
    const chart = clientSeries(report.clients, 'requests', null);
    const buckets = usageBuckets(report, chart, 'requests', null);
    expect(buckets.map((d) => d.total)).toEqual([2, 0, 0, 0, 0, 0, 0, 3]);
    expect(buckets[0].values).toEqual([0, 2]);
    expect(usageBuckets(report, chart, 'total_tokens', a).map((d) => d.total)).toEqual([
      0, 0, 0, 0, 0, 0, 0, 100,
    ]);
  });
  test('bounds all-time charts by grouping days and preserves volume', () => {
    const chart = clientSeries(report.clients, 'requests', null);
    const buckets = usageBuckets(
      { ...report, since_ms: 0, now_ms: Date.parse('2027-03-12T00:02Z') },
      chart,
      'requests',
      null
    );
    expect(buckets.length).toBeLessThanOrEqual(31);
    expect(buckets[0].from).toBe(Date.parse('2026-12-22'));
    expect(buckets.at(-1)?.to).toBe(Date.parse('2027-03-12'));
    expect(buckets.reduce((n, d) => n + d.total, 0)).toBe(chart.total);
  });
  test('a client with failed requests and no tokens ranks by the selected metric', () => {
    const broken = { ...client('Broken', 200), total_tokens: 0, failed: 200 };
    const clients = [...Array.from({ length: 5 }, (_, i) => client(String(i), i + 1)), broken];
    const failures = clientSeries(clients, 'failed', null);
    expect(failures.series[0].client).toBe(broken);
    expect(failures.series[0].value).toBe(failures.total);
    expect(clientSeries(clients, 'requests', null).series[0].client).toBe(broken);
    const tokens = clientSeries(clients, 'total_tokens', null);
    expect(tokens.index.has(broken.key_hash)).toBe(false);
    expect(new Set(failures.series.map((s) => s.color)).size).toBe(failures.series.length);
    expect(failures.series[1].color).toBe(tokens.series[0].color);
    expect(clients[0].label).toBe('0');
  });
  test('groups extra clients in both charts and keeps the selected one visible', () => {
    const clients = Array.from({ length: 8 }, (_, i) => client(String(i), i + 1));
    const selected = clients[0];
    const chart = clientSeries(clients, 'requests', selected);
    expect(chart.total).toBe(36);
    expect(chart.series.map((s) => s.value)).toEqual([8, 7, 6, 5, 1, 9]);
    expect(chart.series.map((s) => s.start)).toEqual([0, 8, 15, 21, 26, 27]);
    const daily = clients.map((c) => ({ ...c, day: '2026-12-29', client_label: c.label }));
    expect(
      usageBuckets({ ...report, clients, daily }, chart, 'requests', null).at(-1)?.values
    ).toEqual([8, 7, 6, 5, 1, 9]);
  });
  test('handles zero failures, zero totals and small shares without implying perfect success', () => {
    const chart = clientSeries(report.clients, 'failed', null);
    const html = render(
      createElement(UsageCharts, {
        report,
        chart,
        metric: 'failed',
        selected: null,
        onSelect: () => {},
        onMetric: () => {},
      })
    );
    expect(html).toContain('No failed requests');
    expect(html).not.toContain('NaN');
    expect(usagePercent(0, 0)).toBe('–');
    expect(usagePercent(1, 10000)).toBe('<0.1%');
    expect(usagePercent(9999, 10000)).toBe('>99.9%');
  });
  test('a selected client filters model rows, identifies the recent limit and never prints the key hash', () => {
    const chart = clientSeries(report.clients, 'requests', a);
    const recent = [
      {
        ...tokens,
        execution_id: 'ev',
        timestamp_ms: 1,
        client_label: b.label,
        key_hash: b.key_hash,
        provider: 'sample',
        model: 'recent-model',
        endpoint: '/',
        status_code: 200,
        failed: false,
        latency_ms: 35,
      },
    ];
    const html = render(
      createElement(Breakdown, {
        report: { ...report, recent },
        chart,
        selected: a,
        onSelect: () => {},
      })
    );
    expect(html).toContain('Studio-model');
    expect(html).not.toContain('Mobile-model');
    expect(html).not.toContain('recent-model');
    expect(html).toContain('The latest request was from a different client');
    expect(html).not.toContain(a.key_hash);
  });
});
