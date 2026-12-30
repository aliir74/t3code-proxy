import {
  mergeRecentRequestBucketGroups,
  sumRecentRequests,
  type RecentRequestBucket,
} from '@/utils/recentRequests';
import { TRAFFIC_BUCKET_MINUTES, type ProviderTraffic } from './types';

/** Provider display names. Proper nouns, so not in i18n. */
const PROVIDER_LABELS: Record<string, string> = {
  gemini: 'Gemini',
  'gemini-interactions': 'Interactions API',
  aistudio: 'AI Studio',
  codex: 'Codex',
  claude: 'Claude',
  devin: 'Devin',
  meta: 'Muse (Meta)',
  xai: 'xAI',
  vertex: 'Vertex AI',
  openai: 'OpenAI Compatible',
  'openai-compatibility': 'OpenAI Compatible',
  qwen: 'Qwen',
  kimi: 'Kimi',
  iflow: 'iFlow',
  antigravity: 'Antigravity',
};

/**
 * Provider display name; unknown ids are capitalised, `unknown` is localised by the caller.
 */
export function providerLabel(id: string, unknownLabel: string): string {
  if (id === 'unknown' || !id) return unknownLabel;
  return PROVIDER_LABELS[id] ?? id.charAt(0).toUpperCase() + id.slice(1);
}

export interface WindowParts {
  hours: number;
  minutes: number;
}

/** Split window minutes into hours and minutes for i18n interpolation. */
export function splitWindowMinutes(totalMinutes: number): WindowParts {
  const safe = Math.max(0, Math.round(totalMinutes));
  return { hours: Math.floor(safe / 60), minutes: safe % 60 };
}

/** Bucket count to covered minutes. */
export function bucketsToMinutes(bucketCount: number): number {
  return bucketCount * TRAFFIC_BUCKET_MINUTES;
}

export type MeterTone = 'good' | 'warning' | 'critical' | 'idle';

/** Success rate to severity. The number is always shown; colour is only a second channel. */
export function toneForSuccessRate(rate: number | null): MeterTone {
  if (rate === null) return 'idle';
  if (rate >= 95) return 'good';
  if (rate >= 80) return 'warning';
  return 'critical';
}

/** Tick ladder, finer than 1/2/5 so a peak of 112 does not round up to 200. */
const STEP_LADDER = [1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10] as const;

/** Round up to a readable tick (ladder step x 10^n). */
export function niceCeil(value: number): number {
  if (value <= 0) return 1;
  const magnitude = 10 ** Math.floor(Math.log10(value));
  const normalized = value / magnitude;
  const step = STEP_LADDER.find((candidate) => normalized <= candidate) ?? 10;
  return step * magnitude;
}

/**
 * Y-axis maximum: round the tick step first, then multiply by the interval count, so every
 * gridline lands on an integer and the top stays close to the peak.
 */
export function axisMax(peak: number, intervals: number): number {
  if (peak <= 0 || intervals <= 0) return Math.max(1, intervals);
  const step = Math.max(1, Math.ceil(niceCeil(peak / intervals)));
  return step * intervals;
}

// Match the hub's right-aligned series even when an account was added mid-window.
// Lifetime totals include requests outside this chart.
export function providerTraffic(
  provider: Pick<ProviderTraffic, 'id' | 'credentials' | 'accounts' | 'active'>,
  groups: RecentRequestBucket[][],
  count: number
): ProviderTraffic {
  const recent = mergeRecentRequestBucketGroups(groups);
  const buckets = [
    ...Array.from({ length: count - recent.length }, () => ({ success: 0, failed: 0 })),
    ...recent,
  ];
  const { success, failure } = sumRecentRequests(buckets);
  const total = success + failure;
  return {
    ...provider,
    buckets,
    success,
    failure,
    total,
    successRate: total ? (100 * success) / total : null,
  };
}

export function intervalTraffic(provider: ProviderTraffic, index: number): ProviderTraffic {
  const { success, failed: failure } = provider.buckets[index];
  const total = success + failure;
  return {
    ...provider,
    success,
    failure,
    total,
    successRate: total ? (100 * success) / total : null,
  };
}

export function bucketRangeLabel(time: string | undefined, index: number, count: number) {
  return time || `-${(count - index) * TRAFFIC_BUCKET_MINUTES}m`;
}
