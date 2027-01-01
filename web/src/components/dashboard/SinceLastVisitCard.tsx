import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  BellRingGlassIcon,
  CircleXGlassIcon,
  RefreshCwGlassIcon,
  RocketGlassIcon,
  UndoGlassIcon,
} from '@thesvg/ui-react'
import { RelativeTime } from '@/components/kit'
import { cn } from '@/lib/utils'
import { useAlertHistory } from '../../queries/alertNoise'
import {
  deployLogsPath,
  deploymentsRecentOptions,
} from '../../queries/deployments'
import type { Deployment } from '../../types/deployment'
import { FLOATING_CARD } from './cardStyle'
import { ClipReveal } from '@/components/ui/ClipReveal'

const FETCH_LIMIT = 50
const ROWS_SHOWN = 6

type Kind = 'failed' | 'deployed' | 'restarted' | 'rolledBack' | 'alert'

interface Event {
  id: string
  kind: Kind
  at: string
  name: string
  deploy?: Deployment
}

const ICON: Record<Kind, ReactNode> = {
  failed: <CircleXGlassIcon className="size-5 text-tone-danger" />,
  deployed: <RocketGlassIcon className="size-5 text-tone-success" />,
  restarted: <RefreshCwGlassIcon className="size-5 text-tone-warning" />,
  rolledBack: <UndoGlassIcon className="size-5 text-tone-warning" />,
  alert: <BellRingGlassIcon className="size-5 text-tone-warning" />,
}

const TILES = [
  ['deploys', 'deployed'],
  ['failures', 'failed'],
  ['restarts', 'restarted'],
  ['rollbacks', 'rolledBack'],
  ['alerts', 'alert'],
] as const

function kindOf(d: Deployment): Kind {
  if (d.status === 'failed') return 'failed'
  if (d.status === 'rolled_back' || d.trigger === 'rollback')
    return 'rolledBack'
  return d.trigger === 'restart' ? 'restarted' : 'deployed'
}

const ROW_CLASS =
  'flex items-center gap-3 rounded-lg px-2 py-1.5 transition-colors hover:bg-muted/50 focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none'

function EventRow({ event }: { event: Event }) {
  const { t } = useTranslation('dashboard')
  const body = (action: 'logs' | 'deploys' | 'alerts') => (
    <>
      <span aria-hidden="true" className="flex shrink-0">
        {ICON[event.kind]}
      </span>
      <span className="min-w-0 flex-1 truncate text-sm">
        <ClipReveal
          text={t(`sinceVisit.row.${event.kind}`, { name: event.name })}
        />
        {t(`sinceVisit.row.${event.kind}`, { name: event.name })}
      </span>
      <span className="shrink-0 text-xs whitespace-nowrap text-muted-foreground max-sm:hidden">
        <RelativeTime at={event.at} />
      </span>
      <span className="shrink-0 text-xs font-medium underline underline-offset-4">
        {t(`sinceVisit.action.${action}`)}
      </span>
    </>
  )
  if (!event.deploy) {
    return (
      <Link to="/alerts" className={ROW_CLASS}>
        {body('alerts')}
      </Link>
    )
  }
  if (event.kind === 'failed') {
    return (
      <Link {...deployLogsPath(event.deploy)} className={ROW_CLASS}>
        {body('logs')}
      </Link>
    )
  }
  return (
    <Link
      to="/apps/$name/deploys"
      params={{ name: event.deploy.app }}
      className={ROW_CLASS}
    >
      {body('deploys')}
    </Link>
  )
}

function Summary({ since }: { since: number }) {
  const { t } = useTranslation('dashboard')
  const deploys = useQuery(deploymentsRecentOptions(FETCH_LIMIT))
  const alerts = useAlertHistory({
    event: 'fired',
    limit: FETCH_LIMIT,
    scoped: true,
  })
  const newer = (at: string) => Date.parse(at) > since
  const fromDeploys: Event[] = (deploys.data ?? [])
    .map((d) => ({
      id: d.id,
      kind: kindOf(d),
      at: d.finished_at ?? d.started_at,
      name: d.app,
      deploy: d,
    }))
    .filter((e) => newer(e.at))
  const fromAlerts: Event[] = (alerts.data ?? [])
    .filter((a) => newer(a.at))
    .map((a) => ({ id: a.id, kind: 'alert', at: a.at, name: a.rule_name }))
  const events = [...fromDeploys, ...fromAlerts]
  if (events.length === 0) return null
  // Failures first, then newest, so what needs a fix is never cut off.
  const rows = events
    .sort(
      (a, b) =>
        Number(b.kind === 'failed') - Number(a.kind === 'failed') ||
        Date.parse(b.at) - Date.parse(a.at),
    )
    .slice(0, ROWS_SHOWN)
  return (
    <section
      aria-label={t('sinceVisit.title')}
      className={cn('space-y-3 rounded-xl p-4 sm:p-5', FLOATING_CARD)}
    >
      <h2 className="text-sm font-semibold text-foreground">
        {t('sinceVisit.title')}
      </h2>
      <dl className="flex flex-wrap gap-2">
        {TILES.map(([label, kind]) => {
          const count = events.filter((e) => e.kind === kind).length
          if (count === 0) return null
          const full =
            (kind === 'alert' ? fromAlerts : fromDeploys).length >= FETCH_LIMIT
          return (
            <div
              key={kind}
              className="flex items-center gap-2 rounded-xl bg-muted/50 px-3 py-2"
            >
              <span aria-hidden="true" className="flex">
                {ICON[kind]}
              </span>
              <dt className="order-last text-xs text-muted-foreground">
                {t(`sinceVisit.${label}`)}
              </dt>
              <dd className="text-lg font-semibold tabular-nums">
                {full ? `${String(count)}+` : count}
              </dd>
            </div>
          )
        })}
      </dl>
      <ul>
        {rows.map((e) => (
          <li key={e.id}>
            <EventRow event={e} />
          </li>
        ))}
      </ul>
    </section>
  )
}

/** SinceLastVisitCard sums up what happened since this browser last showed the home page. */
export function SinceLastVisitCard({ since }: { since: number | null }) {
  return since === null ? null : <Summary since={since} />
}

// ref: da689ec8601c
