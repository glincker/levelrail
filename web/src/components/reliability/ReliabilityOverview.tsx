import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { formatCalendarDate } from '@/lib/formatDate'
import type {
  ReliabilityReport,
  RestoreProofState,
} from '../../queries/reliabilityReport'
import { DailyBars } from './DailyBars'
import { ClipReveal } from '@/components/ui/ClipReveal'

const PROOF_STATES: readonly RestoreProofState[] = [
  'proven',
  'stale',
  'never',
  'failing',
  'none',
]

const PROOF_FILL: Record<RestoreProofState, string> = {
  proven: 'fill-tone-success-solid',
  stale: 'fill-tone-warning-solid',
  never: 'fill-tone-warning-solid',
  failing: 'fill-tone-danger-solid',
  none: 'fill-muted-foreground',
}

// The header says (UTC), so the dates are formatted in UTC too.
const utcDay = (value: string) =>
  formatCalendarDate(`${value.slice(0, 10)}T00:00:00`)

const CARD = 'break-inside-avoid rounded-xl border border-border bg-card p-4'

function percent(value: number | null): string {
  return value === null ? '-' : `${value.toFixed(2)}%`
}

function Bar({ share, className }: { share: number; className: string }) {
  return (
    <svg
      viewBox="0 0 100 8"
      preserveAspectRatio="none"
      className="h-2 w-full rounded-full bg-muted"
      aria-hidden="true"
    >
      <rect width={share} height="8" className={className} />
    </svg>
  )
}

export function ReliabilityOverview({ report }: { report: ReliabilityReport }) {
  const { t } = useTranslation('reliability')
  const { apps } = report
  const days = apps[0]?.daily.map((d) => d.day) ?? []
  const perDay = (
    key: 'deploys_ok' | 'deploys_failed' | 'restarts' | 'alerts',
  ) =>
    days.map((_, i) => apps.reduce((n, a) => n + (a.daily[i]?.[key] ?? 0), 0))
  const sum = (key: 'deploys' | 'deploys_failed' | 'restarts' | 'alerts') =>
    apps.reduce((n, a) => n + a[key], 0)
  const uptimes = apps.flatMap((a) =>
    a.uptime_percent === null ? [] : [a.uptime_percent],
  )
  const deploys = sum('deploys')
  const proofCount = (state: RestoreProofState) =>
    apps.filter((a) => a.restore_state === state).length
  const withData = apps.length - proofCount('none')

  const tiles = [
    {
      label: t('tiles.uptime'),
      value: percent(
        uptimes.length
          ? uptimes.reduce((a, b) => a + b, 0) / uptimes.length
          : null,
      ),
    },
    {
      label: t('tiles.deploySuccess'),
      value: percent(
        deploys ? ((deploys - sum('deploys_failed')) / deploys) * 100 : null,
      ),
    },
    { label: t('tiles.restarts'), value: String(sum('restarts')) },
    { label: t('tiles.alerts'), value: String(sum('alerts')) },
    {
      label: t('tiles.restores'),
      value: withData ? `${proofCount('proven')}/${withData}` : '-',
    },
  ]

  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground tabular-nums">
        {t('period', { from: utcDay(report.from), to: utcDay(report.to) })}
      </p>
      <dl className="grid grid-cols-2 gap-3 md:grid-cols-5">
        {tiles.map((tile) => (
          <div
            key={tile.label}
            className={`${CARD} last:col-span-2 md:last:col-span-1`}
          >
            <dt className="text-xs text-muted-foreground">{tile.label}</dt>
            <dd className="mt-1 text-2xl font-semibold tabular-nums">
              {tile.value}
            </dd>
          </div>
        ))}
      </dl>

      <div className="grid gap-4 lg:grid-cols-2">
        <DailyBars
          title={t('charts.deploys')}
          days={days}
          series={[
            {
              label: t('charts.succeeded'),
              className: 'fill-tone-success-solid',
              values: perDay('deploys_ok'),
            },
            {
              label: t('charts.failed'),
              className: 'fill-tone-danger-solid',
              values: perDay('deploys_failed'),
            },
          ]}
        />
        <DailyBars
          title={t('charts.incidents')}
          days={days}
          series={[
            {
              label: t('tiles.restarts'),
              className: 'fill-tone-danger-solid',
              values: perDay('restarts'),
            },
            {
              label: t('tiles.alerts'),
              className: 'fill-tone-warning-solid',
              values: perDay('alerts'),
            },
          ]}
        />
        <section className={CARD}>
          <h2 className="text-sm font-medium">{t('charts.uptimeByApp')}</h2>
          <ul className="mt-3 space-y-2">
            {apps.map((a) => (
              <li key={a.name} className="text-xs">
                <div className="flex justify-between gap-2">
                  <span className="truncate">
                    <ClipReveal text={a.name} />
                    {a.name}
                  </span>
                  <span className="text-muted-foreground tabular-nums">
                    {a.uptime_percent === null
                      ? t('notMonitored')
                      : percent(a.uptime_percent)}
                  </span>
                </div>
                <Bar
                  share={a.uptime_percent ?? 0}
                  className="fill-tone-success-solid"
                />
              </li>
            ))}
          </ul>
        </section>
        <section className={CARD}>
          <h2 className="text-sm font-medium">{t('charts.restoreProofs')}</h2>
          <ul className="mt-3 space-y-2">
            {PROOF_STATES.map((state) => (
              <li key={state} className="text-xs">
                <div className="flex justify-between gap-2">
                  <span>{t(`state.${state}`)}</span>
                  <span className="text-muted-foreground tabular-nums">
                    {proofCount(state)}
                  </span>
                </div>
                <Bar
                  share={(proofCount(state) / apps.length) * 100}
                  className={PROOF_FILL[state]}
                />
              </li>
            ))}
          </ul>
        </section>
      </div>

      <div className="overflow-x-auto rounded-xl border border-border bg-card print:overflow-visible">
        <table className="w-full text-sm whitespace-nowrap">
          <thead className="text-left text-xs text-muted-foreground">
            <tr>
              <th className="p-3 font-medium">{t('columns.app')}</th>
              <th className="p-3 font-medium">{t('tiles.uptime')}</th>
              <th className="p-3 font-medium">{t('columns.deploys')}</th>
              <th className="p-3 font-medium">{t('tiles.deploySuccess')}</th>
              <th className="p-3 font-medium">{t('tiles.restarts')}</th>
              <th className="p-3 font-medium">{t('tiles.alerts')}</th>
              <th className="p-3 font-medium">{t('columns.restore')}</th>
            </tr>
          </thead>
          <tbody>
            {apps.map((a) => (
              <tr
                key={a.name}
                className="break-inside-avoid border-t border-border tabular-nums"
              >
                <th scope="row" className="p-3 text-left font-medium">
                  <Link
                    to="/apps/$name"
                    params={{ name: a.name }}
                    className="hover:underline"
                  >
                    {a.name}
                  </Link>
                </th>
                <td className="p-3">{percent(a.uptime_percent)}</td>
                <td className="p-3">{a.deploys}</td>
                <td className="p-3">{percent(a.deploy_success_percent)}</td>
                <td className="p-3">
                  {a.restarts_truncated
                    ? t('atLeast', { count: a.restarts })
                    : a.restarts}
                  {a.oom_restarts ? (
                    <span className="ml-1 text-xs text-tone-danger">
                      {t('oom', { count: a.oom_restarts })}
                    </span>
                  ) : null}
                </td>
                <td className="p-3">{a.alerts}</td>
                <td className="p-3">{t(`state.${a.restore_state}`)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}

// ref: c43240a6927e
