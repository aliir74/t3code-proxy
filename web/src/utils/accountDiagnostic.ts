import type { TFunction } from 'i18next';

// An upstream diagnostic can quote a whole request, including headers or a
// signed URL. Drop the entire diagnostic instead of guessing where a secret ends.
const privateField =
  /\b(?:authorization|cookie|(?:access|refresh|id|session)[-_ ]?token|(?:x[-_])?api[-_ ]?key|client[-_ ]?secret|password|token|signature|key)["'\s]*(?:[:=]|%3[ad])/i;
const privateValue =
  /\b(?:bearer\s+|basic\s+[a-z\d+/]{8}|(?:sk-|xai-|AIza|gh[pousr]_)[\w-]{6,}|eyJ[\w-]+\.[\w-]+\.)|https?:\/\/[^\s/]+@/i;

export function accountDiagnostic(t: TFunction, error: unknown): string {
  const message = error instanceof Error ? error.message : typeof error === 'string' ? error : '';
  if (!message.trim()) return t('common.unknown_error');
  if (!privateField.test(message) && !privateValue.test(message)) return message;
  const status = message.match(/\bHTTP\s+([45]\d\d)\b/i);
  return status ? `HTTP ${status[1]}` : t('common.private_diagnostic');
}
