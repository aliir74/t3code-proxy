import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/Button';
import { EmptyState } from '@/components/ui/EmptyState';
import { IconSidebarAccounts } from '@/components/ui/icons';
import { PageHeader } from '@/components/ui/PageHeader';
import { Section } from '@/components/ui/Section';
import { Skeleton } from '@/components/ui/Skeleton';
import { Stat } from '@/components/ui/Stat';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/Table';
import { SegmentedControl, type TabItem } from '@/components/ui/Tabs';
import {
  clientUsageApi,
  type ClientUsageQuery,
  type ClientUsageReport,
} from '@/services/api';
import { useAuthStore } from '@/stores';
import styles from './clients.module.scss';

type RangeKey = 'today' | '7d' | '30d' | 'all';

const DASH = '—';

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

function formatTimestamp(ms: number): string {
  if (!ms) return DASH;
  const date = new Date(ms);
  return date.toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

function formatCompactTokens(value: number): string {
  return value.toLocaleString();
}

export function ClientsPage() {
  const { t } = useTranslation();
  const connectionStatus = useAuthStore((state) => state.connectionStatus);
  const connected = connectionStatus === 'connected';

  const [range, setRange] = useState<RangeKey>('7d');
  const [selectedClientHash, setSelectedClientHash] = useState<string | null>(null);
  const [report, setReport] = useState<ClientUsageReport | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const requestRef = useRef(0);

  const load = useCallback(
    async (targetRange: RangeKey, isInitial: boolean) => {
      const requestID = ++requestRef.current;
      if (!connected) {
        setLoading(true);
        return;
      }
      if (isInitial) {
        setLoading(true);
      } else {
        setRefreshing(true);
      }
      setError(null);
      try {
        const next = await clientUsageApi.getUsage(buildQuery(targetRange));
        if (requestID !== requestRef.current) return;
        setReport(next);
      } catch (err) {
        if (requestID !== requestRef.current) return;
        const message = err instanceof Error ? err.message : String(err);
        setError(message);
      } finally {
        if (requestID === requestRef.current) {
          setLoading(false);
          setRefreshing(false);
        }
      }
    },
    [connected]
  );

  useEffect(() => {
    void load(range, report === null);
    // Intentionally keyed on connected and range; report null check avoids flickering on range changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [connected, range]);

  useEffect(
    () => () => {
      requestRef.current += 1;
    },
    []
  );

  const rangeItems: ReadonlyArray<TabItem<RangeKey>> = useMemo(
    () => [
      { value: 'today', label: t('clients.range_today') },
      { value: '7d', label: t('clients.range_7d') },
      { value: '30d', label: t('clients.range_30d') },
      { value: 'all', label: t('clients.range_all') },
    ],
    [t]
  );

  const selectedClient = useMemo(
    () => report?.clients.find((c) => c.key_hash === selectedClientHash) ?? null,
    [report, selectedClientHash]
  );

  const filteredModels = useMemo(() => {
    if (!report) return [];
    if (!selectedClientHash) return report.models;
    return report.models.filter((row) => row.key_hash === selectedClientHash);
  }, [report, selectedClientHash]);

  const filteredRecent = useMemo(() => {
    if (!report) return [];
    if (!selectedClientHash) return report.recent;
    return report.recent.filter((row) => row.key_hash === selectedClientHash);
  }, [report, selectedClientHash]);

  const header = (
    <PageHeader
      title={t('clients.title')}
      description={t('clients.description')}
      actions={
        <div className={styles.controls}>
          <SegmentedControl
            items={rangeItems}
            value={range}
            onChange={(nextRange) => setRange(nextRange)}
            ariaLabel={t('clients.range_aria')}
            size="sm"
          />
          <Button
            variant="secondary"
            size="sm"
            disabled={!connected || refreshing}
            onClick={() => void load(range, false)}
          >
            {t('clients.refresh')}
          </Button>
        </div>
      }
    />
  );

  if (error) {
    return (
      <>
        {header}
        <div className={styles.errorRow}>
          <div className="error-box" role="alert">
            {t('clients.load_failed', { message: error })}
          </div>
          <Button variant="secondary" size="sm" onClick={() => void load(range, false)}>
            {t('clients.retry')}
          </Button>
        </div>
      </>
    );
  }

  if (loading || !connected || !report) {
    return (
      <>
        {header}
        <div className={styles.stats} aria-busy="true">
          {Array.from({ length: 4 }, (_, index) => (
            <Stat
              key={index}
              label={<Skeleton width={96} height={10} inline />}
              value={<Skeleton width={64} height={16} inline />}
              reserveHint
            />
          ))}
        </div>
        <Skeleton height={220} />
        <Skeleton height={180} />
      </>
    );
  }

  const { summary } = report;
  const hasTraffic = summary.total_requests > 0;

  return (
    <>
      {header}

      <div className={styles.stats}>
        <Stat
          reserveHint
          label={t('clients.stat_active_clients')}
          value={summary.active_clients.toLocaleString()}
          unit={t('clients.of_total', { total: summary.configured_clients })}
        />
        <Stat
          reserveHint
          label={t('clients.stat_requests')}
          value={summary.total_requests.toLocaleString()}
          hint={
            hasTraffic
              ? t('clients.stat_requests_hint', {
                  failed: summary.failed_requests.toLocaleString(),
                })
              : undefined
          }
        />
        <Stat
          reserveHint
          label={t('clients.stat_tokens')}
          value={formatCompactTokens(summary.total_tokens)}
          hint={
            hasTraffic
              ? t('clients.stat_tokens_hint', {
                  cached: formatCompactTokens(summary.cached_tokens),
                })
              : undefined
          }
        />
        <Stat
          reserveHint
          label={t('clients.stat_latency')}
          value={
            hasTraffic
              ? t('clients.ms_value', { value: summary.avg_latency_ms.toLocaleString() })
              : DASH
          }
        />
      </div>

      {report.clients.length === 0 ? (
        <EmptyState
          icon={<IconSidebarAccounts size={16} />}
          title={t('clients.empty_title')}
          description={t('clients.empty_description')}
        />
      ) : (
        <>
          <Section
            title={t('clients.by_client_title')}
            description={t('clients.by_client_description')}
            actions={
              selectedClient ? (
                <div className={styles.filterChip}>
                  <Button
                    variant="secondary"
                    size="sm"
                    onClick={() => setSelectedClientHash(null)}
                  >
                    {t('clients.clear_filter', { client: selectedClient.label })}
                  </Button>
                </div>
              ) : undefined
            }
          >
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('clients.col_client')}</TableHead>
                  <TableHead alignRight>{t('clients.col_requests')}</TableHead>
                  <TableHead alignRight>{t('clients.col_failed')}</TableHead>
                  <TableHead alignRight>{t('clients.col_input')}</TableHead>
                  <TableHead alignRight>{t('clients.col_cached')}</TableHead>
                  <TableHead alignRight>{t('clients.col_output')}</TableHead>
                  <TableHead alignRight>{t('clients.col_reasoning')}</TableHead>
                  <TableHead alignRight>{t('clients.col_total_tokens')}</TableHead>
                  <TableHead alignRight>{t('clients.col_share')}</TableHead>
                  <TableHead alignRight>{t('clients.col_avg_latency')}</TableHead>
                  <TableHead alignRight>{t('clients.col_last_active')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {report.clients.map((client) => {
                  const isSelected = selectedClientHash === client.key_hash;
                  return (
                    <TableRow
                      key={client.key_hash}
                      className={isSelected ? styles.selectedRow : undefined}
                    >
                      <TableCell>
                        <button
                          type="button"
                          className={styles.clientButton}
                          onClick={() =>
                            setSelectedClientHash(isSelected ? null : client.key_hash)
                          }
                        >
                          <span>{client.label}</span>
                          {!client.configured ? (
                            <span className={styles.inactiveTag}>
                              {t('clients.removed_key')}
                            </span>
                          ) : null}
                        </button>
                      </TableCell>
                      <TableCell alignRight className={styles.tabular}>
                        {client.requests.toLocaleString()}
                      </TableCell>
                      <TableCell alignRight>
                        <span className={client.failed > 0 ? styles.failed : styles.tabular}>
                          {client.failed.toLocaleString()}
                        </span>
                      </TableCell>
                      <TableCell alignRight className={styles.tabular}>
                        {client.input_tokens.toLocaleString()}
                      </TableCell>
                      <TableCell alignRight className={styles.tabular}>
                        {client.cached_tokens.toLocaleString()}
                      </TableCell>
                      <TableCell alignRight className={styles.tabular}>
                        {client.output_tokens.toLocaleString()}
                      </TableCell>
                      <TableCell alignRight className={styles.tabular}>
                        {client.reasoning_tokens.toLocaleString()}
                      </TableCell>
                      <TableCell alignRight className={styles.tabular}>
                        {client.total_tokens.toLocaleString()}
                      </TableCell>
                      <TableCell alignRight>
                        <span className={styles.shareCell}>
                          <span className={styles.shareTrack} aria-hidden="true">
                            <span
                              className={styles.shareFill}
                              style={{
                                width: `${Math.min(100, Math.max(0, client.share_percent))}%`,
                              }}
                            />
                          </span>
                          <span className={styles.shareValue}>
                            {client.share_percent.toFixed(1)}%
                          </span>
                        </span>
                      </TableCell>
                      <TableCell alignRight className={styles.tabular}>
                        {client.requests > 0
                          ? t('clients.ms_value', {
                              value: client.avg_latency_ms.toLocaleString(),
                            })
                          : DASH}
                      </TableCell>
                      <TableCell alignRight className={styles.muted}>
                        {formatTimestamp(client.last_seen_ms)}
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </Section>

          {!hasTraffic ? (
            <EmptyState
              icon={<IconSidebarAccounts size={16} />}
              title={t('clients.empty_title')}
              description={t('clients.empty_description')}
            />
          ) : (
            <>
              <Section
                title={
                  selectedClient
                    ? t('clients.by_model_filtered_title', { client: selectedClient.label })
                    : t('clients.by_model_title')
                }
              >
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t('clients.col_client')}</TableHead>
                      <TableHead>{t('clients.col_model')}</TableHead>
                      <TableHead alignRight>{t('clients.col_requests')}</TableHead>
                      <TableHead alignRight>{t('clients.col_failed')}</TableHead>
                      <TableHead alignRight>{t('clients.col_input')}</TableHead>
                      <TableHead alignRight>{t('clients.col_cached')}</TableHead>
                      <TableHead alignRight>{t('clients.col_output')}</TableHead>
                      <TableHead alignRight>{t('clients.col_total_tokens')}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {filteredModels.map((row) => (
                      <TableRow key={`${row.key_hash}:${row.model}`}>
                        <TableCell>{row.client_label}</TableCell>
                        <TableCell>{row.model}</TableCell>
                        <TableCell alignRight className={styles.tabular}>
                          {row.requests.toLocaleString()}
                        </TableCell>
                        <TableCell alignRight>
                          <span className={row.failed > 0 ? styles.failed : styles.tabular}>
                            {row.failed.toLocaleString()}
                          </span>
                        </TableCell>
                        <TableCell alignRight className={styles.tabular}>
                          {row.input_tokens.toLocaleString()}
                        </TableCell>
                        <TableCell alignRight className={styles.tabular}>
                          {row.cached_tokens.toLocaleString()}
                        </TableCell>
                        <TableCell alignRight className={styles.tabular}>
                          {row.output_tokens.toLocaleString()}
                        </TableCell>
                        <TableCell alignRight className={styles.tabular}>
                          {row.total_tokens.toLocaleString()}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </Section>

              <Section
                title={
                  selectedClient
                    ? t('clients.recent_filtered_title', { client: selectedClient.label })
                    : t('clients.recent_title')
                }
              >
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t('clients.col_time')}</TableHead>
                      <TableHead>{t('clients.col_client')}</TableHead>
                      <TableHead>{t('clients.col_model')}</TableHead>
                      <TableHead alignRight>{t('clients.col_status')}</TableHead>
                      <TableHead alignRight>{t('clients.col_input')}</TableHead>
                      <TableHead alignRight>{t('clients.col_output')}</TableHead>
                      <TableHead alignRight>{t('clients.col_total_tokens')}</TableHead>
                      <TableHead alignRight>{t('clients.col_latency')}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {filteredRecent.map((item) => (
                      <TableRow key={item.execution_id}>
                        <TableCell className={styles.muted}>
                          {formatTimestamp(item.timestamp_ms)}
                        </TableCell>
                        <TableCell>{item.client_label}</TableCell>
                        <TableCell>{item.model}</TableCell>
                        <TableCell alignRight>
                          <span className={item.failed ? styles.failed : styles.ok}>
                            {item.status_code}
                          </span>
                        </TableCell>
                        <TableCell alignRight className={styles.tabular}>
                          {item.input_tokens.toLocaleString()}
                        </TableCell>
                        <TableCell alignRight className={styles.tabular}>
                          {item.output_tokens.toLocaleString()}
                        </TableCell>
                        <TableCell alignRight className={styles.tabular}>
                          {item.total_tokens.toLocaleString()}
                        </TableCell>
                        <TableCell alignRight className={styles.tabular}>
                          {t('clients.ms_value', { value: item.latency_ms.toLocaleString() })}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </Section>
            </>
          )}
        </>
      )}
    </>
  );
}
