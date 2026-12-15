import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useSlowAfter } from '../../../lib/useSlowAfter'
import { Skeleton } from '@/components/ui/skeleton'
import { expiryState } from '@/lib/cloudflareHub'
import { formatDateTime } from '../../../lib/formatDate'
import { isCfUnavailable } from '../../../queries/cloudflareApi'
import {
  useCloudflareOverview,
  type HealthStatus,
  type OverviewSection,
  type ProtectPosture,
} from '../../../queries/cloudflareOverview'
import { actionKey } from '../activity/activityModel'
import { DriftAlertsRow } from './DriftAlertsRow'

const HEALTH_BADGE = {
  ok: 'success',
  degraded: 'warning',
  down: 'destructive',
  not_connected: 'muted',
} as const satisfies Record<HealthStatus, string>
const POSTURE_BADGE = {
  protected: 'success',
  partial: 'warning',
  open: 'destructive',
  unknown: 'muted',
} as const satisfies Record<ProtectPosture, string>
const ACTIVITY_SHOWN = 5
const EMPTY_HEALTH = {
  status: 'not_connected' as HealthStatus,
  token: { valid: false, expires_at: null },
  last_sync_at: null,
}
const EMPTY_DRIFT = { total: 0, by_kind: { dns: 0, tunnel: 0, access: 0 } }
const EMPTY_PROTECT = {
  posture: 'unknown' as ProtectPosture,
  apps_open: 0,
  apps_protected: 0,
}
const EMPTY_CERTS = { expiring: [], warn_days: 0 }

function Card({
  title,
  action,
  onAction,
  failed,
  onRetry,
  children,
}: Readonly<{
  title: string
  action: string
  onAction: () => void
  failed?: boolean
  onRetry?: () => void
  children: ReactNode
}>) {
  const { t } = useTranslation('cloudflareHub')
  if (failed) {
    return (
      <section
        aria-label={title}
        className="grid content-between gap-3 rounded-xl bg-muted/40 p-3"
      >
        <div className="grid gap-2">
          <h2 className="text-xs font-medium text-muted-foreground">{title}</h2>
          <p role="status" className="text-xs text-muted-foreground">
            {t('overview.sectionError')}
          </p>
        </div>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="w-fit"
          onClick={onRetry}
        >
          {t('freshness.retry')}
        </Button>
      </section>
    )
  }
  return (
    <section
      aria-label={title}
      className="grid content-between gap-3 rounded-xl bg-muted/40 p-3"
    >
      <div className="grid gap-2">
        <h2 className="text-xs font-medium text-muted-foreground">{title}</h2>
        {children}
      </div>
      <Button
        type="button"
        size="sm"
        variant="ghost"
        className="w-fit"
        onClick={onAction}
      >
        {action}
      </Button>
    </section>
  )
}

export function OverviewCards({
  onSelectTab,
}: Readonly<{ onSelectTab: (id: string) => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const q = useCloudflareOverview(true)
  // Captured once so badges do not flicker between renders.
  const [now] = useState(() => Date.now())
  const slow = useSlowAfter(q.isPending)
  // A pending query that is not fetching (paused or disabled) would show skeletons forever.
  if (q.isPending && q.fetchStatus === 'fetching') {
    return (
      <div className="grid gap-2">
        <div
          aria-hidden="true"
          className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3"
        >
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-28 rounded-xl" />
          ))}
        </div>
        {slow ? (
          <p
            role="status"
            className="flex items-center gap-2 text-xs text-muted-foreground"
          >
            {t('freshness.slow')}
            <Button
              size="sm"
              variant="outline"
              onClick={() => void q.refetch()}
            >
              {t('freshness.retry')}
            </Button>
          </p>
        ) : null}
      </div>
    )
  }
  const o = q.data
  if (q.isError || q.isPending || !o) {
    if (q.isError && isCfUnavailable(q.error)) return null
    return (
      <p role="status" className="text-xs text-muted-foreground">
        {t('overview.loadError')}
      </p>
    )
  }
  const { health, drift, protect, certs } = o
  // Placeholders only feed bodies that a failed card never shows.
  const h = health ?? EMPTY_HEALTH
  const d = drift ?? EMPTY_DRIFT
  const p = protect ?? EMPTY_PROTECT
  const c = certs ?? EMPTY_CERTS
  const activity = o.activity ?? []
  // A section the server flagged, or one that arrived missing, is an error note, never a skeleton.
  const bad = (name: OverviewSection, present: unknown) =>
    Boolean(o.section_errors?.[name]) || !present
  const retry = () => void q.refetch()
  const expires = health?.token.expires_at ?? undefined
  const tokenState = expiryState(expires, now, certs?.warn_days ?? 0)
  const open = (id: string) => () => onSelectTab(id)
  return (
    <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
      <Card
        title={t('overview.health.title')}
        failed={bad('health', health)}
        onRetry={retry}
        action={t('overview.health.action')}
        onAction={open('token')}
      >
        <Badge variant={HEALTH_BADGE[h.status]} className="w-fit">
          {t(`overview.health.status.${h.status}`)}
        </Badge>
        <p className="text-xs text-muted-foreground">
          {h.last_sync_at
            ? t('overview.health.synced', {
                at: formatDateTime(h.last_sync_at, {
                  dateStyle: 'medium',
                  timeStyle: 'short',
                }),
              })
            : t('overview.health.neverSynced')}
        </p>
        {tokenState.state === 'soon' || tokenState.state === 'expired' ? (
          <Badge variant="warning" className="w-fit">
            {tokenState.state === 'expired'
              ? t('overview.health.tokenExpired')
              : t('overview.health.tokenSoon', { count: tokenState.daysLeft })}
          </Badge>
        ) : null}
      </Card>
      <Card
        title={t('overview.drift.title')}
        failed={bad('drift', drift)}
        onRetry={retry}
        action={
          (drift?.total ?? 0) > 0
            ? t('overview.drift.action')
            : t('overview.drift.actionEmpty')
        }
        onAction={open(d.total > 0 ? 'drift' : 'dns')}
      >
        {d.total > 0 ? (
          <>
            <p className="text-2xl font-semibold tabular-nums">{d.total}</p>
            <p className="text-xs text-muted-foreground">
              {t('overview.drift.kinds', {
                dns: d.by_kind.dns,
                tunnel: d.by_kind.tunnel,
                access: d.by_kind.access,
              })}
            </p>
          </>
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('overview.drift.none')}
          </p>
        )}
        <DriftAlertsRow />
      </Card>
      <Card
        title={t('overview.protect.title')}
        failed={bad('protect', protect)}
        onRetry={retry}
        action={t('overview.protect.action')}
        onAction={open('access')}
      >
        <Badge variant={POSTURE_BADGE[p.posture]} className="w-fit">
          {t(`overview.protect.posture.${p.posture}`)}
        </Badge>
        <p className="text-xs text-muted-foreground">
          {t('overview.protect.counts', {
            open: p.apps_open,
            protected: p.apps_protected,
          })}
        </p>
      </Card>
      <Card
        title={t('overview.certs.title')}
        failed={bad('certs', certs)}
        onRetry={retry}
        action={t('overview.certs.action')}
        onAction={open('certificates')}
      >
        {c.expiring.length > 0 ? (
          <ul className="grid gap-1 text-sm">
            {c.expiring.slice(0, 3).map((x) => {
              const s = expiryState(x.expires_at, now, c.warn_days)
              return (
                <li
                  key={x.id}
                  className="flex flex-wrap items-center gap-x-2 gap-y-0.5"
                >
                  <span className="min-w-0 break-all">{x.hostname}</span>
                  <Badge variant={s.state === 'ok' ? 'muted' : 'warning'}>
                    {s.state === 'expired'
                      ? t('overview.certs.expired')
                      : t('overview.certs.days', { count: s.daysLeft })}
                  </Badge>
                </li>
              )
            })}
          </ul>
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('overview.certs.none', { count: c.warn_days })}
          </p>
        )}
      </Card>
      <Card
        title={t('overview.activity.title')}
        failed={bad('activity', o.activity)}
        onRetry={retry}
        action={t('overview.activity.action')}
        onAction={open('activity')}
      >
        {activity.length > 0 ? (
          <ul className="grid gap-1 text-xs">
            {activity.slice(0, ACTIVITY_SHOWN).map((a) => {
              const key = actionKey(a.action)
              const label = key ? t(`activity.action.${key}`) : a.action
              // The target is dropped when the action text already names it.
              const needle = a.target.toLowerCase()
              const repeated =
                !needle ||
                a.action.toLowerCase().includes(needle) ||
                label.toLowerCase().includes(needle)
              return (
                <li key={a.id} className="flex gap-2">
                  <time
                    dateTime={a.at}
                    className="shrink-0 text-muted-foreground"
                  >
                    {formatDateTime(a.at, {
                      dateStyle: 'short',
                      timeStyle: 'short',
                    })}
                  </time>
                  <span className="min-w-0 break-words">
                    {repeated ? label : `${label} ${a.target}`}
                  </span>
                </li>
              )
            })}
          </ul>
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('overview.activity.none')}
          </p>
        )}
      </Card>
    </div>
  )
}

// ref: 0c10e0531dbd
