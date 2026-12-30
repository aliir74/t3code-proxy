import { useCallback, useEffect, useMemo, useState } from 'react';
import { useDeviceNow } from '@/hooks/useNow';
import { resolveAccountStatus } from '@/features/authFiles/accountRow';
import { providerTraffic } from '../utils';
import { authFilesApi } from '@/services/api';
import { useAuthStore, useConfigStore, useModelsStore } from '@/stores';
import { useApiKeysForModels } from '@/hooks/useApiKeysForModels';
import { useLatestRequest } from '@/hooks/useLatestRequest';
import { useProviderRecentRequests } from '@/components/providers/hooks/useProviderRecentRequests';
import {
  mergeRecentRequestBucketGroups,
  normalizeRecentRequestUsageEntry,
  usageFingerprint,
  type RecentRequestBucket,
} from '@/utils/recentRequests';
import type { Config } from '@/types';
import { getErrorMessage } from '@/utils/helpers';
import type { AuthFileItem } from '@/types/authFile';
import {
  TRAFFIC_BUCKET_MINUTES,
  type CredentialHealth,
  type DashboardCounts,
  type ProviderTraffic,
  type TrafficWindow,
} from '../types';

const EMPTY_TRAFFIC: TrafficWindow = {
  buckets: [],
  totalSuccess: 0,
  totalFailure: 0,
  total: 0,
  successRate: null,
  peakTotal: 0,
  peakIndex: -1,
  windowMinutes: 0,
};

const providerIdOfAuthFile = (file: AuthFileItem): string => {
  const candidate = String(file.type ?? file.provider ?? '')
    .trim()
    .toLowerCase();
  return candidate && candidate !== 'empty' ? candidate : 'unknown';
};

const buildTrafficWindow = (bucketGroups: RecentRequestBucket[][]): TrafficWindow => {
  const buckets = mergeRecentRequestBucketGroups(bucketGroups);
  if (buckets.length === 0) {
    return EMPTY_TRAFFIC;
  }

  let totalSuccess = 0;
  let totalFailure = 0;
  let peakTotal = 0;
  let peakIndex = -1;

  buckets.forEach((bucket, index) => {
    const bucketTotal = bucket.success + bucket.failed;
    totalSuccess += bucket.success;
    totalFailure += bucket.failed;
    if (bucketTotal > peakTotal) {
      peakTotal = bucketTotal;
      peakIndex = index;
    }
  });

  const total = totalSuccess + totalFailure;

  return {
    buckets,
    totalSuccess,
    totalFailure,
    total,
    successRate: total > 0 ? (totalSuccess / total) * 100 : null,
    peakTotal,
    peakIndex,
    windowMinutes: buckets.length * TRAFFIC_BUCKET_MINUTES,
  };
};

interface ProviderAccumulator {
  credentials: number;
  active: number;
  accounts: number;
  bucketGroups: RecentRequestBucket[][];
}

const createAccumulator = (): ProviderAccumulator => ({
  credentials: 0,
  active: 0,
  accounts: 0,
  bucketGroups: [],
});

export const getProviderKeyCounts = (config: Config) => ({
  gemini: config.geminiApiKeys?.length ?? 0,
  interactions: config.interactionsApiKeys?.length ?? 0,
  codex: config.codexApiKeys?.length ?? 0,
  meta: config.metaApiKeys?.length ?? 0,
  xai: config.xaiApiKeys?.length ?? 0,
  claude: config.claudeApiKeys?.length ?? 0,
  vertex: config.vertexApiKeys?.length ?? 0,
  openai: config.openaiCompatibility?.length ?? 0,
});

/**
 * Everything the Activity page needs.
 *
 * Traffic comes from two disjoint sources: `api-key-usage` (API keys inline in the config)
 * and `auth-files` (file/runtime accounts). The backend keeps them apart, but plugin-provided
 * credentials could in theory match both, so rows are de-duplicated by `account_type` + `account`.
 */
export function useDashboardOverview() {
  const connectionStatus = useAuthStore((state) => state.connectionStatus);
  const apiBase = useAuthStore((state) => state.apiBase);
  const config = useConfigStore((state) => state.config);
  const fetchConfig = useConfigStore((state) => state.fetchConfig);

  const models = useModelsStore((state) => state.models);
  const modelsLoading = useModelsStore((state) => state.loading);
  const modelsError = useModelsStore((state) => state.error);
  const fetchModelsFromStore = useModelsStore((state) => state.fetchModels);

  const connected = connectionStatus === 'connected';
  const resolveApiKeysForModels = useApiKeysForModels();

  const {
    usageByProvider,
    refreshRecentRequests,
    isLoading: usageLoading,
  } = useProviderRecentRequests({
    enabled: connected,
  });

  const [authFiles, setAuthFiles] = useState<AuthFileItem[] | null>(null);
  const [authFilesError, setAuthFilesError] = useState('');

  const beginAuthFilesRequest = useLatestRequest();
  const loadAuthFiles = useCallback(async () => {
    if (!connected) return;
    const isCurrent = beginAuthFilesRequest();
    try {
      const response = await authFilesApi.list();
      if (!isCurrent()) return;
      setAuthFiles(response.files);
      setAuthFilesError('');
    } catch (err: unknown) {
      if (!isCurrent()) return;
      setAuthFiles(null);
      setAuthFilesError(getErrorMessage(err) || 'error');
    }
  }, [connected, beginAuthFilesRequest]);

  const loadModels = useCallback(async () => {
    if (!connected || !apiBase) return;
    try {
      const apiKeys = await resolveApiKeysForModels();
      await fetchModelsFromStore(apiBase, apiKeys[0]);
    } catch {
      // A failed model list must not break the rest of the page.
    }
  }, [connected, apiBase, resolveApiKeysForModels, fetchModelsFromStore]);

  useEffect(() => {
    if (!connected) return;
    void fetchConfig().catch(() => undefined);
    void loadAuthFiles();
    void loadModels();
  }, [connected, fetchConfig, loadAuthFiles, loadModels]);

  const refresh = useCallback(async () => {
    if (!connected) return;
    await Promise.allSettled([
      fetchConfig(true),
      loadAuthFiles(),
      loadModels(),
      refreshRecentRequests(),
    ]);
  }, [connected, fetchConfig, loadAuthFiles, loadModels, refreshRecentRequests]);

  const providerKeyCounts = useMemo(() => (config ? getProviderKeyCounts(config) : null), [config]);

  const deviceNow = useDeviceNow();
  const accounts = useMemo(
    () => authFiles?.map((file) => ({ file, status: resolveAccountStatus(file, deviceNow).kind })),
    [authFiles, deviceNow]
  );
  const { traffic, providers } = useMemo(() => {
    const accumulators = new Map<string, ProviderAccumulator>();
    const allBucketGroups: RecentRequestBucket[][] = [];
    const usageKeyFingerprints = new Set<string>();

    const accumulatorFor = (providerId: string): ProviderAccumulator => {
      const existing = accumulators.get(providerId);
      if (existing) return existing;
      const created = createAccumulator();
      accumulators.set(providerId, created);
      return created;
    };

    usageByProvider.forEach((entriesByKey, providerId) => {
      const accumulator = accumulatorFor(providerId);
      entriesByKey.forEach((entry, compositeKey) => {
        const [, fingerprint] = compositeKey.split('|');
        if (fingerprint) usageKeyFingerprints.add(fingerprint);
        accumulator.credentials += 1;
        if (entry.recentRequests.length > 0) {
          accumulator.bucketGroups.push(entry.recentRequests);
          allBucketGroups.push(entry.recentRequests);
        }
      });
    });

    accounts?.forEach(({ file, status }) => {
      const accumulator = accumulatorFor(providerIdOfAuthFile(file));
      accumulator.accounts += 1;
      if (status === 'active' || status === 'warning') accumulator.active += 1;
      const accountType = String(file.account_type ?? '')
        .trim()
        .toLowerCase();
      const account = String(file.account ?? '').trim();
      // Skip credentials already counted through api-key-usage.
      if (
        accountType === 'api_key' &&
        account &&
        usageKeyFingerprints.has(usageFingerprint(account))
      ) {
        return;
      }

      const entry = normalizeRecentRequestUsageEntry(file);
      accumulator.credentials += 1;
      if (entry.recentRequests.length > 0) {
        accumulator.bucketGroups.push(entry.recentRequests);
        allBucketGroups.push(entry.recentRequests);
      }
    });

    const traffic = buildTrafficWindow(allBucketGroups);
    const providerRows: ProviderTraffic[] = Array.from(accumulators.entries())
      .map(([id, { credentials, accounts, active, bucketGroups }]) =>
        providerTraffic({ id, credentials, accounts, active }, bucketGroups, traffic.buckets.length)
      )
      .filter((row) => row.total > 0)
      .sort(
        (a, b) => b.total - a.total || b.credentials - a.credentials || a.id.localeCompare(b.id)
      );

    return {
      traffic,
      providers: providerRows,
    };
  }, [usageByProvider, accounts]);

  const credentials = useMemo<CredentialHealth | null>(() => {
    if (!accounts) return null;

    let disabled = 0;
    let unavailable = 0;
    const countsByType = new Map<string, number>();

    accounts.forEach(({ file, status }) => {
      if (status === 'disabled') {
        disabled += 1;
      } else if (status === 'error' || status === 'cooling') {
        unavailable += 1;
      }
      const type = providerIdOfAuthFile(file);
      countsByType.set(type, (countsByType.get(type) ?? 0) + 1);
    });

    return {
      total: accounts.length,
      active: accounts.length - disabled - unavailable,
      disabled,
      unavailable,
      byType: Array.from(countsByType.entries())
        .map(([type, count]) => ({ type, count }))
        .sort((a, b) => b.count - a.count || a.type.localeCompare(b.type)),
    };
  }, [accounts]);

  const counts = useMemo<DashboardCounts>(
    () => ({
      managementKeys: config ? (config.apiKeys?.length ?? 0) : null,
      providerKeys: providerKeyCounts
        ? Object.values(providerKeyCounts).reduce((sum, count) => sum + count, 0)
        : null,
      credentials: authFiles ? authFiles.length : null,
      models: modelsLoading || modelsError ? null : models.length,
    }),
    [config, providerKeyCounts, authFiles, models.length, modelsLoading, modelsError]
  );

  return {
    connectionStatus,
    connected,
    /** True until the first account list has arrived or failed. */
    loading:
      connected &&
      !authFilesError &&
      (authFiles === null || (usageLoading && !usageByProvider.size && !traffic.total)),
    error: authFilesError,
    config,
    counts,
    providerKeyCounts,
    traffic,
    providers,
    credentials,
    refresh,
  };
}
