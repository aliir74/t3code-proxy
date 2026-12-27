import { describe, expect, test } from 'bun:test';
import i18n from '../src/i18n/index';
import { accountDiagnostic } from '../src/utils/accountDiagnostic';
import { resolveQuotaErrorMessage } from '../src/utils/quota/errors';
import { formatDuration } from '../src/features/quota/poolFormat';
import { resolveAccountStatus } from '../src/features/authFiles/accountRow';
import type { AuthFileItem } from '../src/types';

const t = i18n.t.bind(i18n);

describe('account diagnostics', () => {
  test.each([
    'Authorization: Bearer fixture-private',
    '{"refresh_token":"fixture-private"}',
    'request failed at https://example.invalid/?api_key=fixture-private',
    'invalid sk-fixture-private',
    'access_token%3Dfixture-private',
    'https://user:fixture-private@example.invalid',
    'x-api-key: fixture-private',
  ])('does not repeat credentials from %s', (message) => {
    expect(accountDiagnostic(t, new Error(message))).toBe(t('common.private_diagnostic'));
    expect(accountDiagnostic(t, 'HTTP 401 ' + message)).toBe('HTTP 401');
  });

  test('gives recovery advice for known statuses without echoing the body', () => {
    for (const [status, key] of [
      [401, 'quota_check_credential'],
      [403, 'quota_check_credential'],
      [429, 'quota_retry_later'],
      [503, 'quota_provider_down'],
    ] as const) {
      expect(resolveQuotaErrorMessage(t, status, 'private body')).toBe(t('common.' + key));
    }
    expect(resolveQuotaErrorMessage(t, undefined, 'HTTP 502')).toBe('HTTP 502');
    expect(accountDiagnostic(t, 'refresh token expired')).toBe('refresh token expired');
  });
});

test('an unavailable account counts down its own cooldown, independent of model timers', () => {
  const file: AuthFileItem = {
    name: 'account.json',
    status: 'error',
    unavailable: true,
    cooldownSnapshot: {
      receivedAtMs: 1000,
      records: [
        { scope: 'model', modelKey: 'a', reason: 'quota', remainingSeconds: 5, retryAt: 'unused' },
        {
          scope: 'credential',
          reason: 'credential_quota',
          remainingSeconds: 95,
          retryAt: 'unused',
        },
      ],
    },
  };
  expect(resolveAccountStatus(file, 2000)).toMatchObject({
    kind: 'cooling',
    cooldownSeconds: 94,
    coolingModels: 1,
  });
  expect(resolveAccountStatus(file, 7000)).toMatchObject({
    kind: 'cooling',
    cooldownSeconds: 89,
    coolingModels: 0,
  });
  expect(resolveAccountStatus({ ...file, disabled: true }, 7000).kind).toBe('disabled');
  expect(resolveAccountStatus(file, 96000).kind).toBe('error');
});

test('countdowns distinguish elapsed, imminent and whole-minute resets', () => {
  expect(formatDuration(-1)).toBe('0m');
  expect(formatDuration(0)).toBe('0m');
  expect(formatDuration(59000)).toBe('<1m');
  expect(formatDuration(60000)).toBe('1m');
  expect(formatDuration(3599999)).toBe('59m');
  expect(formatDuration(3600000)).toBe('1h 0m');
});
