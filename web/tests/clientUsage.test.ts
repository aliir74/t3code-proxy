import { describe, expect, mock, test } from 'bun:test';
import { apiClient } from '@/services/api/client';
import { clientUsageApi } from '@/services/api/clientUsage';

describe('clientUsageApi', () => {
  test('queries the v8 client usage observability route with parameters', async () => {
    const getSpy = mock(async () => ({
      since_ms: 0,
      now_ms: 1000,
      summary: {
        total_requests: 2,
        failed_requests: 0,
        active_clients: 2,
        configured_clients: 4,
        input_tokens: 1500,
        cached_tokens: 400,
        output_tokens: 200,
        reasoning_tokens: 50,
        total_tokens: 1750,
        avg_latency_ms: 900,
      },
      clients: [],
      models: [],
      daily: [],
      recent: [],
    }));
    const originalGet = apiClient.get;
    apiClient.get = getSpy as unknown as typeof apiClient.get;
    try {
      const report = await clientUsageApi.getUsage({ days: 7, recent: 50 });
      expect(report.summary.active_clients).toBe(2);
      expect(getSpy).toHaveBeenCalledTimes(1);
      const [path, config] = getSpy.mock.calls[0] as unknown as [
        string,
        { params: { days: number; recent: number } },
      ];
      expect(path).toBe('/observability/usage/clients');
      expect(config.params).toEqual({ days: 7, recent: 50 });
    } finally {
      apiClient.get = originalGet;
    }
  });
});
