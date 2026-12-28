/**
 * A single ticking clock shared by every component that renders a countdown.
 *
 * Relative time ("in 3 hours") goes stale on its own — nothing re-renders when
 * a minute passes, so a long-lived tab silently lies. The naive fix is a timer
 * per component, which on the quota page means one per card body, all firing at
 * slightly different offsets and each scheduling its own wake-up.
 *
 * This is one timer for the whole app instead, started when the first consumer
 * subscribes and cleared when the last one leaves. Idle pages pay nothing.
 *
 * React-free by design: the store contract (`subscribe` / `getSnapshot`) is
 * exactly what `useSyncExternalStore` wants, and the timer functions are
 * injectable so tests never touch a real clock.
 */

import { MINUTE_MS } from './durations';

export interface SharedClock {
  subscribe(listener: () => void): () => void;
  /**
   * The current instant.
   *
   * MUST be referentially stable between ticks. Returning a fresh `Date.now()`
   * on every call makes React's `useSyncExternalStore` see a changed snapshot
   * on every render, warn ("The result of getSnapshot should be cached"), and
   * re-render forever. The value is therefore cached and only advanced by the
   * timer callback.
   */
  getSnapshot(): number;
  /** Re-reads the time now, for when its source was corrected. */
  refresh(): void;
}

export interface SharedClockOptions {
  intervalMs?: number;
  now?: () => number;
  setTimer?: (fn: () => void, ms: number) => unknown;
  clearTimer?: (id: unknown) => void;
}

export interface TestableSharedClock extends SharedClock {
  /** Live subscriber count — exposed so tests can assert timer lifecycle. */
  subscriberCount(): number;
}

export function createSharedClock(options: SharedClockOptions = {}): TestableSharedClock {
  const {
    intervalMs = MINUTE_MS,
    now = Date.now,
    setTimer = (fn, ms) => setInterval(fn, ms),
    clearTimer = (id) => clearInterval(id as ReturnType<typeof setInterval>),
  } = options;

  const listeners = new Set<() => void>();
  let current = now();
  let timerId: unknown = null;

  const tick = () => {
    current = now();
    listeners.forEach((listener) => listener());
  };

  return {
    subscribe(listener: () => void) {
      listeners.add(listener);
      if (timerId === null) {
        // First subscriber: resynchronize before starting, so a clock that sat
        // idle for an hour doesn't hand out a stale snapshot for one interval.
        current = now();
        timerId = setTimer(tick, intervalMs);
      }
      return () => {
        listeners.delete(listener);
        if (listeners.size === 0 && timerId !== null) {
          clearTimer(timerId);
          timerId = null;
        }
      };
    },
    getSnapshot() {
      return current;
    },
    refresh: tick,
    subscriberCount() {
      return listeners.size;
    },
  };
}

let hubOffsetMs = 0;

/** The hub's time. Samples and resets carry it, so a wrong device clock must not judge them. */
export const hubNow = (): number => Date.now() + hubOffsetMs;

/** The app-wide minute clock, on hub time. Import this rather than making another one. */
export const MINUTE_CLOCK: SharedClock = createSharedClock({ now: hubNow });

/**
 * Follow the hub time stated in a response to a request sent and received at these device times.
 * Changes under a minute are ignored, so ordinary drift never moves the page.
 * Returns whether the clock was corrected.
 */
export function syncHubClock(hubMs: number, sentAt: number, receivedAt: number): boolean {
  // The hub answered somewhere between the two, so a slow response alone is not skew.
  const skew = hubMs < sentAt ? hubMs - sentAt : Math.max(0, hubMs - receivedAt);
  if (Math.abs(skew - hubOffsetMs) <= MINUTE_MS) return false;
  hubOffsetMs = skew;
  MINUTE_CLOCK.refresh();
  return true;
}
