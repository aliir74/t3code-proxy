import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { IconChevronDown, IconInfo, IconX } from '@/components/ui/icons';
import { Modal } from '@/components/ui/Modal';
import type {
  ClientUsageReport,
  ClientUsageRow,
  ClientModelUsageRow,
  ClientRecentEvent,
} from '@/services/api';
import { formatCompactNumber as compact } from '@/utils/format';
import { usagePercent, type ClientSeries } from './usage';
import s from './clients.module.scss';

const timestamp = new Intl.DateTimeFormat(undefined, {
  month: 'short',
  day: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
});
type Detail =
  | ClientUsageReport['summary']
  | (ClientUsageRow & { tokenShare: string })
  | ClientModelUsageRow
  | ClientRecentEvent;

function Details({ row, open, close }: { row: Detail; open: boolean; close: () => void }) {
  const { t } = useTranslation();
  const title =
    'client_label' in row
      ? row.client_label + ' · ' + row.model
      : 'label' in row
        ? row.label
        : t('clients.all_clients');
  const event = 'execution_id' in row;
  const count = 'requests' in row ? row.requests : 'total_requests' in row ? row.total_requests : 1;
  const failed = 'failed_requests' in row ? row.failed_requests : Number(row.failed);
  const fields = [
    ...('configured_clients' in row
      ? [
          [t('clients.active'), row.active_clients],
          [t('clients.configured'), row.configured_clients],
        ]
      : []),
    ...(event
      ? [
          [t('clients.col_time'), timestamp.format(row.timestamp_ms)],
          [t('clients.col_status'), row.status_code],
          [
            t('clients.col_latency'),
            t('clients.ms_value', { value: row.latency_ms.toLocaleString() }),
          ],
        ]
      : [
          [t('clients.col_requests'), count.toLocaleString()],
          [t('clients.col_failed'), failed.toLocaleString()],
        ]),
    ...('avg_latency_ms' in row
      ? [
          [
            t('clients.col_avg_latency'),
            count ? t('clients.ms_value', { value: row.avg_latency_ms.toLocaleString() }) : '–',
          ],
        ]
      : []),
    ...('last_seen_ms' in row
      ? [
          [
            t('clients.col_last_active'),
            row.last_seen_ms ? timestamp.format(row.last_seen_ms) : '–',
          ],
          [t('clients.token_share'), row.tokenShare],
        ]
      : []),
    [t('clients.col_input'), row.input_tokens.toLocaleString()],
    [t('clients.col_cached'), row.cached_tokens.toLocaleString()],
    [t('clients.col_output'), row.output_tokens.toLocaleString()],
    [t('clients.col_reasoning'), row.reasoning_tokens.toLocaleString()],
    [t('clients.col_total_tokens'), row.total_tokens.toLocaleString()],
  ];
  return (
    <Modal open={open} onClose={close} title={title} width={400}>
      <dl className={s.details}>
        {fields.map(([label, value]) => (
          <div key={label}>
            <dt>{label}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
    </Modal>
  );
}

interface Props {
  report: ClientUsageReport;
  selected: ClientUsageRow | null;
  chart: ClientSeries;
  onSelect: (client: ClientUsageRow | null) => void;
}

export function Breakdown({ report, selected, chart, onSelect }: Props) {
  const { t } = useTranslation();
  const [detail, setDetail] = useState<Detail | null>(null);
  const color = (key: string) =>
    chart.series[chart.index.get(key) ?? chart.series.length - 1].color;
  const matches = (row: { key_hash: string }) => !selected || row.key_hash === selected.key_hash;
  const models = report.models.filter(matches);
  const recent = report.recent.filter(matches);
  const maxLatency = recent.reduce((max, r) => Math.max(max, r.latency_ms), 1);
  const totalTokens = report.summary.total_tokens;
  const tokens = selected?.total_tokens ?? totalTokens;
  const tokenShare = (row: ClientUsageRow) => usagePercent(row.total_tokens, totalTokens);
  const ms = (latency: number) => t('clients.ms_value', { value: latency.toLocaleString() });
  return (
    <>
      <section>
        <div className={s.sectionHead}>
          <h2>{t('clients.by_client_title')}</h2>
          {selected ? (
            <button className={s.clear} onClick={() => onSelect(null)}>
              <span>{t('clients.clear_filter', { client: selected.label })}</span>
              <IconX size={14} />
            </button>
          ) : (
            <button onClick={() => setDetail(report.summary)}>
              {t('clients.view_totals')}
              <IconInfo size={15} />
            </button>
          )}
        </div>
        <div className={s.clients}>
          <div className={s.labels}>
            <span>{t('clients.col_client')}</span>
            <span>{t('clients.token_share')}</span>
            <span>{t('clients.col_total_tokens')}</span>
            <span>{t('clients.col_requests')}</span>
            <span>{t('clients.col_failed')}</span>
            <span>{t('clients.col_avg_latency')}</span>
          </div>
          {report.clients.map((row) => (
            <div className={s.row} data-selected={selected === row} key={row.key_hash}>
              <button
                type="button"
                className={s.name}
                onClick={() => onSelect(row === selected ? null : row)}
                aria-pressed={selected === row}
              >
                <i style={{ background: color(row.key_hash) }} />
                <span>
                  <strong title={row.label}>{row.label}</strong>
                  <small>
                    {!row.configured && <em>{t('clients.removed_key')} · </em>}
                    {row.last_seen_ms ? timestamp.format(row.last_seen_ms) : t('clients.inactive')}
                  </small>
                </span>
              </button>
              <div className={s.meter}>
                <span>
                  <i
                    style={{
                      width: (totalTokens ? (100 * row.total_tokens) / totalTokens : 0) + '%',
                      background: color(row.key_hash),
                    }}
                  />
                </span>
                {tokenShare(row)}
              </div>
              <span className={s.rowTokens}>
                <span>{row.total_tokens.toLocaleString()}</span>
                <small>{t('clients.token_count', { value: compact(row.total_tokens) })}</small>
              </span>
              <span>{row.requests.toLocaleString()}</span>
              <span className={row.failed ? s.failed : undefined}>
                {row.failed.toLocaleString()}
              </span>
              <span>{row.requests ? ms(row.avg_latency_ms) : '–'}</span>
              <button
                className={s.more}
                aria-label={t('clients.details', { client: row.label })}
                onClick={() => setDetail({ ...row, tokenShare: tokenShare(row) })}
              >
                <IconChevronDown size={16} />
              </button>
            </div>
          ))}
        </div>
      </section>
      {report.summary.total_requests > 0 && (
        <div className={s.lists}>
          <section>
            <div className={s.sectionHead}>
              <h2>
                {selected
                  ? t('clients.by_model_filtered_title', { client: selected.label })
                  : t('clients.by_model_title')}
              </h2>
              <span>{t('clients.col_total_tokens')}</span>
            </div>
            <div className={s.list}>
              {models.length === 0 && <p>{t('clients.no_models')}</p>}
              {models.map((row) => (
                <button key={row.key_hash + ':' + row.model} onClick={() => setDetail(row)}>
                  <i style={{ background: color(row.key_hash) }} />
                  <span>
                    <strong>{row.model}</strong>
                    <small>{row.client_label}</small>
                  </span>
                  <span className={s.track}>
                    <i
                      style={{
                        width: (tokens ? (100 * row.total_tokens) / tokens : 0) + '%',
                        background: color(row.key_hash),
                      }}
                    />
                  </span>
                  <b>{compact(row.total_tokens)}</b>
                  <IconChevronDown size={14} />
                </button>
              ))}
            </div>
          </section>
          <section>
            <div className={s.sectionHead}>
              <h2>
                {selected
                  ? t('clients.recent_filtered_title', { client: selected.label })
                  : t('clients.recent_title')}
              </h2>
              <span>{t('clients.col_latency')}</span>
            </div>
            <div className={s.list}>
              {recent.length === 0 && (
                <p>{t('clients.no_recent', { count: report.recent.length })}</p>
              )}
              {recent.map((row, i) => (
                <button key={row.execution_id + ':' + i} onClick={() => setDetail(row)}>
                  <span className={row.failed ? s.failed : s.good}>{row.status_code}</span>
                  <span>
                    <strong>
                      {row.client_label} · {row.model}
                    </strong>
                    <small>{timestamp.format(row.timestamp_ms)}</small>
                  </span>
                  <span className={s.track}>
                    <i
                      style={{
                        width: (100 * row.latency_ms) / maxLatency + '%',
                        background: row.failed ? 'var(--destructive)' : 'var(--success)',
                      }}
                    />
                  </span>
                  <b>{ms(row.latency_ms)}</b>
                  <IconChevronDown size={14} />
                </button>
              ))}
            </div>
          </section>
        </div>
      )}
      {/* Keep the dialog mounted through close so it can restore keyboard focus. */}
      <Details
        open={detail !== null}
        row={detail ?? report.summary}
        close={() => setDetail(null)}
      />
    </>
  );
}
