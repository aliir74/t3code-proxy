import { useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/Button';
import { Skeleton } from '@/components/ui/Skeleton';
import type { ErrorLogViewerState } from './model/errorLogViewer';
import styles from './LogsPage.module.scss';

export function LogPreview({
  state,
  onRetry,
}: {
  state: ErrorLogViewerState;
  onRetry: () => void;
}) {
  const { t } = useTranslation();
  const preview = useRef<HTMLDivElement>(null);
  if (state.status === 'closed') return null;
  return (
    <div
      ref={preview}
      className={styles.preview}
      tabIndex={-1}
      role="region"
      aria-label={t('logs.log_content')}
      aria-busy={state.status === 'loading'}
    >
      {state.status === 'loading' && (
        <>
          <span role="status" className="sr-only">
            {t('logs.loading')}
          </span>
          <Skeleton height="100%" />
        </>
      )}
      {state.status === 'error' && (
        <div className={`error-box ${styles.errorRow}`}>
          <span role="alert">{state.message}</span>
          <Button
            variant="secondary"
            size="sm"
            onClick={() => {
              // Retry replaces this button. Keep focus inside the dialog.
              preview.current?.focus();
              onRetry();
            }}
          >
            {t('logs.retry')}
          </Button>
        </div>
      )}
      {state.status === 'ready' &&
        (state.text ? (
          <pre
            className={styles.errorLogContent}
            spellCheck={false}
            tabIndex={0}
            aria-label={t('logs.log_content')}
          >
            {state.text}
          </pre>
        ) : (
          <div role="status" className="hint">
            {t('logs.error_log_empty_content')}
          </div>
        ))}
    </div>
  );
}
