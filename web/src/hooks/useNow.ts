/**
 * Current instant, refreshed once a minute, from a clock shared app-wide.
 */

import { useSyncExternalStore } from 'react';
import { createSharedClock, MINUTE_CLOCK } from '@/utils/time/sharedClock';

const noopSubscribe = () => () => {};

/**
 * Frozen snapshot for the disabled path and for SSR.
 *
 * Captured once at module load rather than per call: `useSyncExternalStore`
 * requires a stable snapshot, and `renderToStaticMarkup` (used by
 * tests/quotaTimelineRendering.test.ts) calls `getServerSnapshot`, so this
 * cannot be `Date.now`.
 */
const FROZEN_NOW = Date.now();
const frozenSnapshot = () => FROZEN_NOW;

/**
 * @param enabled pass false to opt out of minute re-renders — the hook still
 * runs (rules of hooks) but subscribes to nothing and returns a frozen value.
 * Callers that only need `now` in one branch should gate here rather than
 * calling the hook conditionally.
 */
export function useNow(enabled = true): number {
  return useSyncExternalStore(
    enabled ? MINUTE_CLOCK.subscribe : noopSubscribe,
    enabled ? MINUTE_CLOCK.getSnapshot : frozenSnapshot,
    frozenSnapshot
  );
}

// Cooldown remaining_seconds is relative to receipt on the device, independent of hub clock drift.
const deviceClock = createSharedClock();
export function useDeviceNow() {
  return useSyncExternalStore(deviceClock.subscribe, deviceClock.getSnapshot, frozenSnapshot);
}
