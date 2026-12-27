/**
 * Quota error message resolution shared by the quota page and auth-files cards.
 */

import { accountDiagnostic } from '@/utils/accountDiagnostic';
import type { TFunction } from 'i18next';

/** 配额接口错误 → 用户可读文案（404=后端需升级，403=检查凭证）。 */
export const resolveQuotaErrorMessage = (
  t: TFunction,
  status: number | undefined,
  fallback: string
): string => {
  if (status === 404) return t('common.quota_update_required');
  if (status === 401 || status === 403) return t('common.quota_check_credential');
  if (status === 429) return t('common.quota_retry_later');
  if (status !== undefined && status >= 500 && status < 600) return t('common.quota_provider_down');
  return accountDiagnostic(t, fallback);
};
