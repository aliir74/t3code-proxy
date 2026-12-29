import { apiClient } from './client';

export interface ClientUsageSummary {
  total_requests: number;
  failed_requests: number;
  active_clients: number;
  configured_clients: number;
  input_tokens: number;
  cached_tokens: number;
  output_tokens: number;
  reasoning_tokens: number;
  total_tokens: number;
  avg_latency_ms: number;
}

export interface ClientUsageRow {
  label: string;
  key_hash: string;
  configured: boolean;
  requests: number;
  failed: number;
  input_tokens: number;
  cached_tokens: number;
  output_tokens: number;
  reasoning_tokens: number;
  total_tokens: number;
  share_percent: number;
  avg_latency_ms: number;
  last_seen_ms: number;
}

export interface ClientModelUsageRow {
  client_label: string;
  key_hash: string;
  model: string;
  requests: number;
  failed: number;
  input_tokens: number;
  cached_tokens: number;
  output_tokens: number;
  reasoning_tokens: number;
  total_tokens: number;
}

export interface ClientDailyUsageRow {
  day: string;
  client_label: string;
  key_hash: string;
  requests: number;
  failed: number;
  total_tokens: number;
}

export interface ClientRecentEvent {
  execution_id: string;
  timestamp_ms: number;
  client_label: string;
  key_hash: string;
  provider: string;
  model: string;
  endpoint: string;
  status_code: number;
  failed: boolean;
  latency_ms: number;
  input_tokens: number;
  cached_tokens: number;
  output_tokens: number;
  reasoning_tokens: number;
  total_tokens: number;
}

export interface ClientUsageReport {
  since_ms: number;
  now_ms: number;
  summary: ClientUsageSummary;
  clients: ClientUsageRow[];
  models: ClientModelUsageRow[];
  daily: ClientDailyUsageRow[];
  recent: ClientRecentEvent[];
}

export interface ClientUsageQuery {
  days?: '7' | '30' | 'all' | number;
  since?: number;
  recent?: number;
}

const CLIENT_USAGE_TIMEOUT_MS = 15 * 1000;

export const clientUsageApi = {
  getUsage: (query: ClientUsageQuery = {}) =>
    apiClient.get<ClientUsageReport>('/observability/usage/clients', {
      params: query,
      timeout: CLIENT_USAGE_TIMEOUT_MS,
    }),
};
