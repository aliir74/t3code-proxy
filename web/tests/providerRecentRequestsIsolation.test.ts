import { describe, expect, test } from 'bun:test';
import { createProviderRecentRequestsCacheController } from '../src/components/providers/hooks/useProviderRecentRequests';

import { getProviderTotalStats } from '../src/components/providers/utils';
import { normalizeUsageKey, usageFingerprint } from '../src/utils/recentRequests';

test('redacted usage matches the correct configured endpoint across hub versions', () => {
  const key =
    'sha256:484b1ea43c571294e03173a5793e77cd8bad843cdff4afae99b1c2ab36b87a55|740a69d981630e40cc5aff94c01709cddbbf3ea132ae060ac10d422252242301';
  const url = 'https://example.test/usage';
  const credential = 'usage-fixture';
  expect(normalizeUsageKey(key)).toBe(key);
  expect(normalizeUsageKey(`${url}|${credential}`)).toBe(key);
  expect(normalizeUsageKey('missing separator')).toBeNull();
  expect(key.split('|')[1]).toBe(usageFingerprint(credential));
  const usage = new Map([
    ['codex', new Map([[key, { success: 7, failed: 2, recentRequests: [] }]])],
  ]);
  expect(getProviderTotalStats(usage, 'Codex', credential, url)).toEqual({
    success: 7,
    failure: 2,
  });
  expect(getProviderTotalStats(usage, 'Codex', credential, url + '/other').success).toBe(0);
});

describe('provider recent request cache isolation', () => {
  test('creates a fresh cache when the backend or management key changes', () => {
    const controller = createProviderRecentRequestsCacheController();
    const serverA = controller.forScope('https://server-a.example', 'key-a');
    serverA.cachedUsageByProvider = new Map([['provider-a', new Map()]]);
    serverA.cachedAt = Date.now();
    serverA.inFlightRequest = Promise.resolve(serverA.cachedUsageByProvider);

    const serverB = controller.forScope('https://server-b.example', 'key-b');

    expect(serverB).not.toBe(serverA);
    expect(serverB.cachedUsageByProvider.size).toBe(0);
    expect(serverB.cachedAt).toBe(0);
    expect(serverB.inFlightRequest).toBeNull();

    serverA.cachedUsageByProvider = new Map([['late-provider-a', new Map()]]);
    expect(controller.forScope('https://server-b.example', 'key-b')).toBe(serverB);
    expect(serverB.cachedUsageByProvider.size).toBe(0);
  });

  test('reuses the cache only within the same connection scope', () => {
    const controller = createProviderRecentRequestsCacheController();
    const first = controller.forScope('https://server.example', 'key-a');

    expect(controller.forScope('https://server.example', 'key-a')).toBe(first);
    expect(controller.forScope('https://server.example', 'key-b')).not.toBe(first);
  });
});
