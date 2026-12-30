import { useState } from 'react';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/Button';
import { EmptyState } from '@/components/ui/EmptyState';
import { IconAlertTriangle, IconSidebarActivity } from '@/components/ui/icons';
import { Skeleton } from '@/components/ui/Skeleton';
import { useThemeStore } from '@/stores';
import { layoutBreakpoint, useRememberedSize } from '@/hooks/useRememberedSize';
import { getAuthFileIcon } from '@/features/authFiles/constants';
import { QUOTA_TAB_ORDER, HISTORY_ONLY_PROVIDERS } from '@/features/quota/constants';
import { formatPercent } from '@/utils/format';
import { ThroughputChart, ThroughputTable } from './components/ThroughputChart';
import { useDashboardOverview } from './hooks/useDashboardOverview';
import { providerStyle } from './providerStyle';
import type { ProviderTraffic } from './types';
import { bucketRangeLabel, intervalTraffic, providerLabel, splitWindowMinutes } from './utils';
import s from './dashboard.module.scss';

const quotaProviders = new Set<string>([...QUOTA_TAB_ORDER, ...HISTORY_ONLY_PROVIDERS]);

function providerPath(provider: ProviderTraffic) {
  if (!provider.accounts) return '/ai-providers';
  return quotaProviders.has(provider.id)
    ? `/quota?provider=${encodeURIComponent(provider.id)}`
    : '/auth-files';
}

export function DashboardPage() {
  const { t } = useTranslation();
  const {
    connected,
    loading,
    error,
    misaligned,
    partial,
    counts,
    traffic,
    providers,
    credentials,
    refresh,
  } = useDashboardOverview();
  const theme = useThemeStore((state) => state.resolvedTheme);
  const [failures, setFailures] = useState(false);
  const [selected, setSelected] = useState<string | null>(null);
  const busy = loading || !connected;
  const [panelRef, height] = useRememberedSize<HTMLDivElement>(
    `activity.panel.${layoutBreakpoint()}`,
    !busy && !error && !misaligned
  );
  const { buckets, total, totalFailure, successRate, windowMinutes } = traffic;
  const { hours, minutes } = splitWindowMinutes(windowMinutes);
  const windowLabel =
    hours === 0
      ? t('dashboard.window_m', { minutes })
      : minutes === 0
        ? t('dashboard.window_h', { hours })
        : t('dashboard.window_hm', { hours, minutes });
  const start = buckets[0]?.time?.split('-')[0];
  const end = buckets[buckets.length - 1]?.time?.split('-')[1];
  const name = (id: string) => providerLabel(id, t('dashboard.provider_unknown'));
  const header = (
    <div className={s.heading}>
      <h1>{t('dashboard.title')}</h1>
      {!busy && windowMinutes > 0 && (
        <span>
          {t('dashboard.window_badge', { window: windowLabel })}
          {start && end && (
            <time>
              {' '}
              · {start} – {end}
            </time>
          )}
        </span>
      )}
    </div>
  );
  if (error || misaligned)
    return (
      <>
        {header}
        <div className={s.errorRow}>
          <div className="error-box" role="alert">
            {misaligned
              ? t('dashboard.misaligned')
              : t('dashboard.load_failed', { message: error })}
          </div>
          <Button variant="secondary" size="sm" onClick={() => void refresh()}>
            {t('dashboard.retry')}
          </Button>
        </div>
      </>
    );
  if (busy)
    return (
      <div className={s.activity} aria-busy="true">
        {header}
        <Skeleton height={height ?? (layoutBreakpoint() === 'wide' ? 354 : 384)} />
        <Skeleton height={26} />
        <Skeleton height={254} />
      </div>
    );

  // Keep a selected interval tied to its time as the rolling window advances.
  const index = buckets.findIndex(
    (bucket, i) => bucketRangeLabel(bucket.time, i, buckets.length) === selected
  );
  const rows =
    index < 0 ? providers : providers.map((provider) => intervalTraffic(provider, index));
  const windowTotal = index < 0 ? total : buckets[index].success + buckets[index].failed;
  const failed = index < 0 ? totalFailure : buckets[index].failed;
  const worst = rows.reduce<ProviderTraffic | undefined>(
    (max, row) => (!max || row.failure > max.failure ? row : max),
    undefined
  );
  const share = (n: number) => (windowTotal ? formatPercent((100 * n) / windowTotal) : '–');
  const accountHint = credentials
    ? t('dashboard.stat_accounts_hint', {
        unavailable: credentials.unavailable,
        disabled: credentials.disabled,
      })
    : '';
  return (
    <div className={s.activity}>
      {header}
      {partial && (
        <div className={s.errorRow} role="status">
          <IconAlertTriangle size={16} />
          {t('dashboard.partial')}
          <Button variant="secondary" size="sm" onClick={() => void refresh()}>
            {t('dashboard.retry')}
          </Button>
        </div>
      )}
      <div ref={panelRef} className={s.panel}>
        <div className={s.stats}>
          <div>
            <b>{total.toLocaleString()}</b>
            {t('dashboard.stat_requests')}
          </div>
          <div>
            <b data-good={successRate !== null && successRate >= 95}>
              {successRate === null ? '–' : formatPercent(successRate)}
            </b>
            {t('dashboard.success_rate')}
          </div>
          <div>
            <b className={totalFailure ? s.failed : ''}>{totalFailure.toLocaleString()}</b>
            {t('dashboard.failed')}
          </div>
          <div>
            <b>
              {windowMinutes
                ? (total / windowMinutes).toLocaleString(undefined, { maximumFractionDigits: 1 })
                : '–'}
            </b>
            {t('dashboard.rate')}
          </div>
          {total > 0 && (
            <div className={s.modes}>
              <button aria-pressed={!failures} onClick={() => setFailures(false)}>
                {t('dashboard.stat_requests')}
              </button>
              <button aria-pressed={failures} onClick={() => setFailures(true)}>
                {t('dashboard.failures')}
              </button>
            </div>
          )}
        </div>
        {total ? (
          <ThroughputChart
            traffic={traffic}
            providers={providers}
            failures={failures}
            selected={index}
            onSelect={setSelected}
          />
        ) : (
          <EmptyState
            icon={<IconSidebarActivity size={16} />}
            title={t('dashboard.empty_title')}
            description={t('dashboard.empty_description')}
          />
        )}
      </div>
      <div className={s.subheading}>
        {total > 0 && <h2>{t('dashboard.providers_title')}</h2>}
        {index >= 0 && (
          <button
            onClick={() => setSelected(null)}
            aria-label={t('dashboard.clear_interval', { time: selected })}
          >
            {selected} ×
          </button>
        )}
        <div>
          <span title={accountHint}>
            <strong>{credentials ? `${credentials.active}/${credentials.total}` : '–'}</strong>{' '}
            {t('dashboard.active')}
          </span>
          <span>
            <strong>{counts.models?.toLocaleString() ?? '–'}</strong> {t('dashboard.models')}
          </span>
        </div>
      </div>
      {total > 0 && (
        <>
          <div className={s.panel}>
            <table className={s.providers}>
              <thead>
                <tr>
                  <th>{t('dashboard.col_provider')}</th>
                  <th>{t('dashboard.col_requests')}</th>
                  <th>{t('dashboard.share')}</th>
                  <th>{t('dashboard.failed')}</th>
                  <th>{t('dashboard.success_rate')}</th>
                  <th>{t('dashboard.active_now')}</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((row) => {
                  const icon = getAuthFileIcon(row.id, theme);
                  return (
                    <tr key={row.id} style={providerStyle(row.id, theme)}>
                      <th scope="row">
                        <Link to={providerPath(row)}>
                          {icon && <img src={icon} width={21} height={21} alt="" />}
                          <span>{name(row.id)}</span>
                        </Link>
                      </th>
                      <td>
                        <strong>{row.total.toLocaleString()}</strong>
                      </td>
                      <td>
                        <div className={s.share}>
                          <i>
                            <b
                              style={{
                                width: windowTotal ? (100 * row.total) / windowTotal + '%' : 0,
                              }}
                            />
                          </i>
                          {share(row.total)}
                        </div>
                      </td>
                      <td className={row === worst && failed > 0 ? s.failed : ''}>
                        {row.failure.toLocaleString()}
                      </td>
                      <td>{row.successRate === null ? '–' : formatPercent(row.successRate, 2)}</td>
                      <td>
                        {row.accounts ? `${row.active} / ${row.accounts}` : '–'}
                        <span aria-hidden="true">↗</span>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
            {worst && failed > 0 && (
              <Link className={s.insight} to={providerPath(worst)}>
                <IconAlertTriangle size={16} />
                <span>
                  {t('dashboard.failure_share', {
                    provider: name(worst.id),
                    failures: formatPercent((worst.failure * 100) / failed),
                    traffic: share(worst.total),
                  })}
                </span>
                <b>
                  {worst.accounts
                    ? t('dashboard.view_accounts', { provider: name(worst.id) })
                    : t('nav.ai_providers')}
                </b>{' '}
                →
              </Link>
            )}
          </div>
          <ThroughputTable buckets={buckets} />
        </>
      )}
    </div>
  );
}
