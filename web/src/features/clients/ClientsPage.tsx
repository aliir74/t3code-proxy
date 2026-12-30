import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, IconButton } from '@/components/ui/Button';
import { EmptyState } from '@/components/ui/EmptyState';
import { IconRefreshCw, IconSidebarAccounts } from '@/components/ui/icons';
import { Skeleton } from '@/components/ui/Skeleton';
import { SegmentedControl, type TabItem } from '@/components/ui/Tabs';
import { clientUsageApi, type ClientUsageQuery, type ClientUsageReport } from '@/services/api';
import { useAuthStore } from '@/stores';
import { Breakdown } from './Breakdown';
import { UsageCharts } from './UsageCharts';
import { clientSeries, type Metric } from './usage';
import s from './clients.module.scss';

type RangeKey = 'today' | '7d' | '30d' | 'all';

function buildQuery(range: RangeKey): ClientUsageQuery {
  if (range === 'today') {
    const start = new Date();
    start.setHours(0, 0, 0, 0);
    return { since: start.getTime(), recent: 50 };
  }
  if (range === '7d') return { days: 7, recent: 50 };
  if (range === '30d') return { days: 30, recent: 50 };
  return { days: 'all', recent: 50 };
}

export function ClientsPage() {
  const { t } = useTranslation();
  const connectionStatus = useAuthStore((state) => state.connectionStatus);
  const connected = connectionStatus === 'connected';

  const [range, setRange] = useState<RangeKey>('7d');
  const [metric, setMetric] = useState<Metric>('requests');
  const [selectedClientHash, setSelectedClientHash] = useState<string | null>(null);
  const [report, setReport] = useState<ClientUsageReport | null>(null);

  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const requestRef = useRef(0);

  const load = useCallback(
    async (targetRange: RangeKey) => {
      const requestID = ++requestRef.current;
      setRefreshing(connected);
      setError(null);
      if (!connected) return;
      try {
        const next = await clientUsageApi.getUsage(buildQuery(targetRange));
        if (requestID !== requestRef.current) return;
        setReport(next);
        setSelectedClientHash((hash) =>
          next.clients.some((c) => c.key_hash === hash) ? hash : null
        );
      } catch (err) {
        if (requestID !== requestRef.current) return;
        const message = err instanceof Error ? err.message : String(err);
        setError(message);
      } finally {
        if (requestID === requestRef.current) {
          setRefreshing(false);
        }
      }
    },
    [connected]
  );

  useEffect(() => {
    void load(range);
    return () => {
      requestRef.current += 1;
    };
  }, [load, range]);

  const rangeItems: ReadonlyArray<TabItem<RangeKey>> = useMemo(
    () => [
      { value: 'today', label: t('clients.range_today') },
      { value: '7d', label: t('clients.range_7d') },
      { value: '30d', label: t('clients.range_30d') },
      { value: 'all', label: t('clients.range_all') },
    ],
    [t]
  );

  const selected = report?.clients.find((c) => c.key_hash === selectedClientHash) ?? null;
  const chart = useMemo(
    () => clientSeries(report?.clients ?? [], metric, selected),
    [report, metric, selected]
  );
  const busy = !connected || !report;
  const summary = report?.summary;
  const refresh = () => void load(range);
  return (
    <div className={s.page}>
      <div className={s.heading}>
        <h1>{t('clients.title')}</h1>
        <span>
          {summary &&
            t('clients.activity', {
              active: summary.active_clients,
              configured: summary.configured_clients,
            })}
        </span>
        <SegmentedControl
          items={rangeItems}
          value={range}
          onChange={setRange}
          ariaLabel={t('clients.range_aria')}
        />
        <IconButton
          variant="secondary"
          icon={<IconRefreshCw size={15} />}
          aria-label={t('clients.refresh')}
          disabled={!connected}
          loading={connected && refreshing}
          onClick={refresh}
        />
      </div>
      {connected && error ? (
        <div role="alert" className={s.errorRow}>
          {t('clients.load_failed', { message: error })}
          <Button variant="secondary" size="sm" onClick={refresh}>
            {t('clients.retry')}
          </Button>
        </div>
      ) : busy ? (
        <div className={s.loading} aria-busy="true">
          <div className={s.charts}>
            <Skeleton />
            <Skeleton />
          </div>
          <Skeleton height={30} />
          <Skeleton height={290} />
        </div>
      ) : (
        <>
          {report.summary.total_requests > 0 ? (
            <UsageCharts
              chart={chart}
              metric={metric}
              selected={selected}
              report={report}
              onMetric={setMetric}
              onSelect={(client) => setSelectedClientHash(client?.key_hash ?? null)}
            />
          ) : (
            <EmptyState
              icon={<IconSidebarAccounts size={18} />}
              title={t('clients.empty_title')}
              description={t('clients.empty_description')}
            />
          )}
          {report.clients.length > 0 && (
            <Breakdown
              report={report}
              chart={chart}
              selected={selected}
              onSelect={(client) => setSelectedClientHash(client?.key_hash ?? null)}
            />
          )}
        </>
      )}
    </div>
  );
}
