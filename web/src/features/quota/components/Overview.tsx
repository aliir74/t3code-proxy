import { Fragment, useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useLocation } from 'react-router-dom';
import { countLogins } from '@/utils/quota/mistralBudgets';
import { layoutBreakpoint, useRememberedSize } from '@/hooks/useRememberedSize';
import { startOfDay } from '../quotaTimelineModel';
import { getAuthFileIcon, getTypeLabel } from '@/features/authFiles/constants';
import { providerStyle } from '@/features/dashboard/providerStyle';
import {
  IconAlertTriangle,
  IconChevronLeft,
  IconEye,
  IconEyeOff,
  IconInfo,
  IconRefreshCw,
  IconSearch,
} from '@/components/ui/icons';
import { Modal } from '@/components/ui/Modal';
import { Skeleton } from '@/components/ui/Skeleton';
import type { ResolvedTheme } from '@/types';
import type { QuotaHistory } from '@/services/api';
import { formatDuration, formatPoolPercent, formatResetInstant } from '../poolFormat';
import { formatPlanName } from '../poolPrefs';
import { windowLabel } from '../poolWindowLabels';
import { type PlanWeights } from '../poolModel';
import {
  overviewStatus,
  accountList,
  forecastRange,
  providerTimeline,
  timelineSpan,
  type TimelineDays,
} from '../overviewModel';
import type { PoolAccountRow } from '../accountRows';
import { QuotaTimeline } from './QuotaTimeline';
import s from './Overview.module.scss';

interface Props {
  history: QuotaHistory;
  notice: ReactNode;
  providers: string[];
  rows: Record<string, PoolAccountRow[]>;
  windows: Record<string, { primary: string | null; labels: Record<string, string> }>;
  weights: (provider: string) => PlanWeights | undefined;
  now: number;
  locale: string;
  theme: ResolvedTheme;
  busy: boolean;
  loading: boolean;
  refresh: () => void;
  showEmails: boolean;
  toggleEmails: () => void;
  renderDetail: (
    provider: string,
    row: PoolAccountRow,
    windows: { key: string; label: string }[]
  ) => ReactNode;
  onView: (view: string) => void;
}
export function Overview({
  history,
  notice,
  providers,
  rows,
  windows,
  weights,
  now,
  locale,
  theme,
  busy,
  loading,
  refresh,
  showEmails,
  toggleEmails,
  renderDetail,
  onView,
}: Props) {
  const { t } = useTranslation();
  const location = useLocation();
  const [days, setDays] = useState<TimelineDays>(7);
  const [provider, setProvider] = useState<string>(
    () => new URLSearchParams(location.search).get('provider') ?? ''
  );
  const [query, setQuery] = useState('');
  const [cooling, setCooling] = useState(false);
  const [expanded, setExpanded] = useState('');
  const [dialog, setDialog] = useState<string | null>(null);
  const [sort, setSort] = useState<'reset' | 'left' | 'account'>('reset');
  const [reverse, setReverse] = useState(false);
  const [schedule, setSchedule] = useState(false);
  const span = useMemo(() => timelineSpan(now, days), [now, days]);
  const lines = useMemo(
    () =>
      providers.map((p) =>
        providerTimeline(p, rows[p], windows[p].primary, history, weights(p), span)
      ),
    [providers, rows, windows, history, weights, span]
  );
  const selected = providers.includes(provider) ? provider : '';
  const coolingCount = lines.reduce(
    (sum, line) =>
      sum + countLogins(line.rows.filter((r) => r.accountStatus === 'cooling' && !r.disabled)),
    0
  );
  const measured = lines.filter((line) => line.summary.percent !== null);
  const [plotRef, plotHeight] = useRememberedSize<HTMLDivElement>(
    `overview.plot.${layoutBreakpoint()}`,
    !loading && lines.length > 0
  );
  const [toolbarRef, toolbarHeight] = useRememberedSize<HTMLDivElement>(
    `overview.toolbar.${layoutBreakpoint()}`,
    !loading
  );
  const match = accountList(
    lines,
    selected,
    query,
    cooling && coolingCount > 0,
    showEmails,
    schedule ? 'reset' : sort,
    !schedule && reverse
  );
  const visible = schedule
    ? match.filter(
        ({ row, reading }) =>
          !row.disabled &&
          row.signIn !== 'required' &&
          reading?.resetsAt != null &&
          reading.resetsAt > now
      )
    : match;
  const risk = lines.filter((l) => l.gap).sort((a, b) => a.gap!.empty - b.gap!.empty)[0];
  const inspected = lines.find((l) => l.provider === dialog);
  const filter = (id: string) => {
    setProvider(id);
    setQuery('');
    setCooling(false);
    setExpanded('');
  };
  const order = (field: typeof sort, label: string) => (
    <button
      onClick={() => {
        setSort(field);
        setReverse(sort === field && !reverse);
      }}
    >
      {label}
      {sort === field ? (reverse ? ' ↓' : ' ↑') : ''}
    </button>
  );
  const mask = showEmails ? t('quota_management.hide_emails') : t('quota_management.show_emails');
  const weekly =
    measured.length > 0 && lines.every((l) => !l.summary.key || l.summary.key === 'seven_day');
  return (
    <div className={s.overview}>
      <div className={s.heading}>
        <h1>
          {weekly ? t('overview.weekly') : t('overview.title')}
          <button aria-label={t('overview.help')} onClick={() => setDialog('help')}>
            <IconInfo size={16} />
          </button>
        </h1>
        {(loading || measured.length > 0) && (
          <>
            <div className={s.legend}>
              <span>{t('overview.history')}</span>
              <span>{t('overview.forecast')}</span>
            </div>
            <div className={s.switcher}>
              {([1, 7, 14] as const).map((n) => (
                <button key={n} aria-pressed={n === days} onClick={() => setDays(n)}>
                  {n === 1 ? t('overview.day') : t('overview.days', { count: n })}
                </button>
              ))}
            </div>
          </>
        )}
      </div>
      {loading ? (
        <>
          <Skeleton height={plotHeight ?? (layoutBreakpoint() === 'wide' ? 325 : 420)} />
          <Skeleton height={toolbarHeight ?? (layoutBreakpoint() === 'wide' ? 34 : 110)} />
          <Skeleton height={460} />
        </>
      ) : (
        <>
          {(lines.length > 0 || notice) && (
            <div ref={plotRef} className={s.panel}>
              {measured.length > 0 && (
                <QuotaTimeline
                  key={days}
                  lines={measured}
                  windows={windows}
                  span={span}
                  locale={locale}
                  theme={theme}
                  filter={selected}
                  onFilter={filter}
                />
              )}
              {notice && (
                <div role="status" className={s.pending}>
                  <span>{notice}</span>
                </div>
              )}
              {!notice && measured.length < lines.length && (
                <div className={s.pending}>
                  {t('overview.waiting', { count: lines.length - measured.length })}
                </div>
              )}
              {risk?.gap && (
                <div className={s.alert}>
                  <span>
                    <IconAlertTriangle size={16} />{' '}
                    {t('overview.gap', {
                      name: getTypeLabel(t, risk.provider),
                      gap: formatDuration(risk.gap.reset - risk.gap.empty),
                    })}
                  </span>
                  <button onClick={() => setDialog(risk.provider)}>
                    {t('overview.inspect', { name: getTypeLabel(t, risk.provider) })} →
                  </button>
                </div>
              )}
            </div>
          )}
          <div ref={toolbarRef} className={s.toolbar}>
            {lines.length > 0 && (
              <div className={s.views}>
                <button aria-pressed={!schedule} onClick={() => setSchedule(false)}>
                  {t('nav.auth_files')} <small>{countLogins(match.map(({ row }) => row))}</small>
                </button>
                <button aria-pressed={schedule} onClick={() => setSchedule(true)}>
                  {t('overview.schedule')}
                </button>
              </div>
            )}
            <div className={s.controls}>
              {lines.length > 0 && (
                <>
                  {coolingCount > 0 && (
                    <button
                      className={s.control}
                      aria-pressed={cooling}
                      onClick={() => {
                        filter('');
                        setCooling(!cooling);
                      }}
                    >
                      <i />
                      {t('overview.cooling_count', { count: coolingCount })}
                    </button>
                  )}
                  <label className={`${s.control} ${s.search}`}>
                    <IconSearch size={15} />
                    <input
                      type="search"
                      aria-label={t('overview.search')}
                      placeholder={t('overview.search')}
                      value={query}
                      onChange={(e) => setQuery(e.target.value)}
                    />
                  </label>
                  <select
                    className={s.control}
                    aria-label={t('quota_overview.filter_label')}
                    value={selected}
                    onChange={(e) => filter(e.target.value)}
                  >
                    <option value="">{t('overview.all')}</option>
                    {providers.map((p) => (
                      <option key={p} value={p}>
                        {getTypeLabel(t, p)}
                      </option>
                    ))}
                  </select>
                </>
              )}
              <button
                className={s.square}
                onClick={() => {
                  setQuery('');
                  toggleEmails();
                }}
                title={mask}
                aria-label={mask}
              >
                {showEmails ? <IconEyeOff size={16} /> : <IconEye size={16} />}
              </button>
              <button
                className={s.square}
                title={t('quota_overview.refresh')}
                aria-label={t('quota_overview.refresh')}
                onClick={refresh}
                disabled={busy}
              >
                <IconRefreshCw size={15} />
              </button>
            </div>
          </div>
          {lines.length > 0 && (
            <div className={s.panel}>
              {!schedule && (
                <div className={`${s.row} ${s.tableHead}`}>
                  {order('account', t('quota_accounts.col_account'))}
                  <span>{t('dashboard.col_provider')}</span>
                  <span>{t('quota_accounts.col_plan')}</span>
                  <span>{t('overview.status')}</span>
                  {order('left', t('capacity.left'))}
                  {order('reset', t('overview.reset_in'))}
                </div>
              )}
              {schedule && visible.length === 0 && match.length > 0 && (
                <div className={s.empty}>{t('overview.no_resets')}</div>
              )}
              {match.length === 0 && (
                <div className={s.empty}>
                  {t('overview.no_match')}{' '}
                  <button onClick={() => filter('')}>{t('overview.clear')}</button>
                </div>
              )}
              {visible.map(({ provider: p, row, reading, units, number }, index) => {
                const key = p + ':' + row.authIndex;
                const icon = getAuthFileIcon(p, theme);
                const name = getTypeLabel(t, p);
                const left = reading?.remaining;
                const reset = reading?.resetsAt;
                const state = overviewStatus(row, reading, now, history.intervalSeconds);
                const status = t(`overview.state.${state}`);
                const label = showEmails ? row.label : t('overview.hidden', { count: number });
                const date = reset ? formatResetInstant(reset, now, locale) : '–';
                const previous = visible[index - 1]?.reading?.resetsAt;
                return (
                  <Fragment key={key}>
                    {schedule &&
                      reset &&
                      (!previous || startOfDay(previous) !== startOfDay(reset)) && (
                        <div className={s.date}>
                          <strong>
                            {new Date(reset).toLocaleDateString(locale, {
                              weekday: 'short',
                              month: 'short',
                              day: 'numeric',
                            })}
                          </strong>
                          <span>{formatDuration(reset - now)}</span>
                        </div>
                      )}
                    {schedule && reset ? (
                      <button
                        className={s.event}
                        aria-expanded={expanded === key}
                        onClick={() => setExpanded(expanded === key ? '' : key)}
                      >
                        <time>
                          {new Date(reset).toLocaleTimeString(locale, {
                            hour: '2-digit',
                            minute: '2-digit',
                            hour12: false,
                          })}
                        </time>
                        <span className={s.provider}>
                          {icon && <img width={18} height={18} src={icon} alt="" />}
                          {name}
                        </span>
                        <span className={s.account}>{label}</span>
                        <span className={s.plan}>{formatPlanName(row.plan)}</span>
                        <span className={s.refill}>
                          {units == null
                            ? date
                            : t('overview.refill', { amount: units.toLocaleString(locale) })}
                        </span>
                        <IconChevronLeft size={14} />
                      </button>
                    ) : (
                      <button
                        className={s.row}
                        style={providerStyle(p, theme)}
                        aria-expanded={expanded === key}
                        onClick={() => setExpanded(expanded === key ? '' : key)}
                      >
                        <span className={s.account}>
                          {icon && <img width={17} height={17} src={icon} alt="" />}
                          <span>
                            {label}
                            <small>{`${name} · ${status}`}</small>
                          </span>
                        </span>
                        <span className={s.provider}>
                          {icon && <img width={18} height={18} src={icon} alt="" />}
                          {name}
                        </span>
                        <span className={s.plan}>{formatPlanName(row.plan)}</span>
                        <span className={s.status} data-state={state}>
                          <i />
                          {status}
                        </span>
                        <span className={s.meter}>
                          <span aria-hidden="true">
                            {Array.from({ length: 24 }, (_, i) => (
                              <i
                                key={i}
                                style={{
                                  background: i < (left ?? 0) * 0.24 ? 'var(--series)' : undefined,
                                }}
                              />
                            ))}
                          </span>
                          <b className={left != null && left < 20 ? s.warning : ''}>
                            {left == null ? '–' : formatPoolPercent(left)}
                          </b>
                        </span>
                        <span className={s.countdown} title={date}>
                          {reset ? formatDuration(reset - now) : '–'}
                        </span>
                        <IconChevronLeft size={14} />
                      </button>
                    )}
                    {expanded === key && (
                      <div className={s.detail}>
                        {renderDetail(
                          p,
                          row,
                          Object.keys(row.windows).map((k) => ({
                            key: k,
                            label: windowLabel(t, k, windows[p].labels),
                          }))
                        )}
                      </div>
                    )}
                  </Fragment>
                );
              })}
            </div>
          )}
          {lines.length > 0 && (
            <div className={s.more}>
              {(['pools', 'charts', 'resets'] as const).map((value) => (
                <button className={s.control} key={value} onClick={() => onView(value)}>
                  {t(`quota_overview.view_${value}`)}
                </button>
              ))}
            </div>
          )}
        </>
      )}
      <Modal
        open={dialog !== null}
        onClose={() => setDialog(null)}
        title={inspected ? getTypeLabel(t, inspected.provider) : t('overview.help')}
      >
        {inspected?.gap ? (
          <div className={s.explanation}>
            <p>
              {t('overview.explain_gap', {
                empty: formatResetInstant(inspected.gap.empty, now, locale),
                reset: formatResetInstant(inspected.gap.reset, now, locale),
              })}
            </p>
            <button
              className={s.control}
              onClick={() => {
                filter(inspected.provider);
                if (inspected.gap) setDays(forecastRange(now, inspected.gap.reset));
                setSchedule(false);
                setDialog(null);
              }}
            >
              {t('overview.focus')}
            </button>
          </div>
        ) : (
          <p>{t('overview.explain')}</p>
        )}
      </Modal>
    </div>
  );
}
