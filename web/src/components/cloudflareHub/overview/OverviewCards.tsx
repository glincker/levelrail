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

function Card({
  title,
  action,
  onAction,
  children,
}: Readonly<{
  title: string
  action: string
  onAction: () => void
  children: ReactNode
}>) {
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
  const malformed = !o?.health || !o.drift || !o.protect || !o.certs
  if (q.isError || q.isPending || malformed) {
    if (q.isError && isCfUnavailable(q.error)) return null
    return (
      <p role="status" className="text-xs text-muted-foreground">
        {t('overview.loadError')}
      </p>
    )
  }
  const expires = o.health.token.expires_at ?? undefined
  const tokenState = expiryState(expires, now, o.certs.warn_days)
  const open = (id: string) => () => onSelectTab(id)
  return (
    <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
      <Card
        title={t('overview.health.title')}
        action={t('overview.health.action')}
        onAction={open('token')}
      >
        <Badge variant={HEALTH_BADGE[o.health.status]} className="w-fit">
          {t(`overview.health.status.${o.health.status}`)}
        </Badge>
        <p className="text-xs text-muted-foreground">
          {o.health.last_sync_at
            ? t('overview.health.synced', {
                at: formatDateTime(o.health.last_sync_at, {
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
        action={
          o.drift.total > 0
            ? t('overview.drift.action')
            : t('overview.drift.actionEmpty')
        }
        onAction={open(o.drift.total > 0 ? 'drift' : 'dns')}
      >
        {o.drift.total > 0 ? (
          <>
            <p className="text-2xl font-semibold tabular-nums">
              {o.drift.total}
            </p>
            <p className="text-xs text-muted-foreground">
              {t('overview.drift.kinds', {
                dns: o.drift.by_kind.dns,
                tunnel: o.drift.by_kind.tunnel,
                access: o.drift.by_kind.access,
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
        action={t('overview.protect.action')}
        onAction={open('access')}
      >
        <Badge variant={POSTURE_BADGE[o.protect.posture]} className="w-fit">
          {t(`overview.protect.posture.${o.protect.posture}`)}
        </Badge>
        <p className="text-xs text-muted-foreground">
          {t('overview.protect.counts', {
            open: o.protect.apps_open,
            protected: o.protect.apps_protected,
          })}
        </p>
      </Card>
      <Card
        title={t('overview.certs.title')}
        action={t('overview.certs.action')}
        onAction={open('certificates')}
      >
        {o.certs.expiring.length > 0 ? (
          <ul className="grid gap-1 text-sm">
            {o.certs.expiring.slice(0, 3).map((c) => {
              const s = expiryState(c.expires_at, now, o.certs.warn_days)
              return (
                <li
                  key={c.id}
                  className="flex flex-wrap items-center gap-x-2 gap-y-0.5"
                >
                  <span className="min-w-0 break-all">{c.hostname}</span>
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
            {t('overview.certs.none', { count: o.certs.warn_days })}
          </p>
        )}
      </Card>
      <Card
        title={t('overview.activity.title')}
        action={t('overview.activity.action')}
        onAction={open('activity')}
      >
        {o.activity.length > 0 ? (
          <ul className="grid gap-1 text-xs">
            {o.activity.slice(0, ACTIVITY_SHOWN).map((a) => {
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
