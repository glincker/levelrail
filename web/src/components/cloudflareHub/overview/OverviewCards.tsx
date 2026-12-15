import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ActivityGlassIcon,
  CertificateGlassIcon,
  GitCompareGlassIcon,
  PlugGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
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
import {
  CARD_SURFACE,
  CardAction,
  CardHead,
  StatusPill,
  type Glyph,
  type Tone,
} from './overviewTone'

const HEALTH_TONE = {
  ok: 'success',
  degraded: 'warning',
  down: 'danger',
  not_connected: 'neutral',
} as const satisfies Record<HealthStatus, Tone>
const POSTURE_TONE = {
  protected: 'success',
  partial: 'warning',
  open: 'danger',
  unknown: 'neutral',
} as const satisfies Record<ProtectPosture, Tone>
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
  tone,
  icon,
  action,
  onAction,
  failed,
  reason,
  onRetry,
  children,
}: Readonly<{
  title: string
  tone: Tone
  icon: Glyph
  action: string
  onAction: () => void
  failed?: boolean
  reason?: string
  onRetry?: () => void
  children: ReactNode
}>) {
  const { t } = useTranslation('cloudflareHub')
  if (failed) {
    return (
      <section aria-label={title} className={CARD_SURFACE}>
        <CardHead tone="neutral" icon={icon} title={title} />
        <div className="grid gap-1">
          <p role="status" className="text-sm font-medium text-foreground">
            {t('overview.sectionError')}
          </p>
          {reason ? (
            <p className="text-xs text-muted-foreground">{reason}</p>
          ) : null}
        </div>
        <div className="mt-auto flex border-t border-border pt-2">
          <Button type="button" size="sm" variant="outline" onClick={onRetry}>
            {t('freshness.retry')}
          </Button>
        </div>
      </section>
    )
  }
  return (
    <section aria-label={title} className={CARD_SURFACE}>
      <CardHead tone={tone} icon={icon} title={title} />
      <div className="grid gap-2">{children}</div>
      <CardAction onClick={onAction}>{action}</CardAction>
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
  const errs = o.section_errors ?? {}
  // One plain reason per failed section: why it failed, not just that it did.
  const why = (name: OverviewSection) =>
    errs[name] === 'timeout'
      ? t('overview.reason.timeout')
      : errs[name]
        ? t('overview.reason.unavailable')
        : t('overview.reason.missing')
  const sectionTitle: Record<OverviewSection, string> = {
    health: t('overview.health.title'),
    drift: t('overview.drift.title'),
    protect: t('overview.protect.title'),
    certs: t('overview.certs.title'),
    activity: t('overview.activity.title'),
  }
  const failedNames = (Object.keys(errs) as OverviewSection[])
    .filter((k) => errs[k])
    .map((k) => sectionTitle[k])
  const driftTone: Tone = d.total > 0 ? 'warning' : 'success'
  const certTone: Tone =
    c.expiring.length === 0
      ? 'success'
      : c.expiring.some(
            (x) =>
              expiryState(x.expires_at, now, c.warn_days).state === 'expired',
          )
        ? 'danger'
        : 'warning'
  return (
    <div className="grid items-stretch gap-3 sm:grid-cols-2 xl:grid-cols-3">
      <Card
        title={t('overview.health.title')}
        tone={HEALTH_TONE[h.status]}
        icon={PlugGlassIcon}
        failed={bad('health', health)}
        reason={why('health')}
        onRetry={retry}
        action={t('overview.health.action')}
        onAction={open('token')}
      >
        <StatusPill tone={HEALTH_TONE[h.status]}>
          {t(`overview.health.status.${h.status}`)}
        </StatusPill>
        <p className="text-sm font-medium text-foreground">
          {h.last_sync_at
            ? t('overview.health.synced', {
                at: formatDateTime(h.last_sync_at, {
                  dateStyle: 'medium',
                  timeStyle: 'short',
                }),
              })
            : t('overview.health.neverSynced')}
        </p>
        {h.status === 'degraded' && failedNames.length > 0 ? (
          <p className="text-xs text-tone-warning">
            {t('overview.health.degradedWhy', {
              sections: failedNames.join(', '),
            })}
          </p>
        ) : null}
        {tokenState.state === 'soon' || tokenState.state === 'expired' ? (
          <StatusPill tone="warning">
            {tokenState.state === 'expired'
              ? t('overview.health.tokenExpired')
              : t('overview.health.tokenSoon', { count: tokenState.daysLeft })}
          </StatusPill>
        ) : null}
      </Card>
      <Card
        title={t('overview.drift.title')}
        tone={driftTone}
        icon={GitCompareGlassIcon}
        failed={bad('drift', drift)}
        reason={why('drift')}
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
            <p className="text-3xl font-semibold text-foreground tabular-nums">
              {d.total}
            </p>
            <p className="text-xs text-muted-foreground">
              {t('overview.drift.kinds', {
                dns: d.by_kind.dns,
                tunnel: d.by_kind.tunnel,
                access: d.by_kind.access,
              })}
            </p>
          </>
        ) : (
          <p className="text-sm font-medium text-foreground">
            {t('overview.drift.none')}
          </p>
        )}
        <DriftAlertsRow />
      </Card>
      <Card
        title={t('overview.protect.title')}
        tone={POSTURE_TONE[p.posture]}
        icon={ShieldCheckGlassIcon}
        failed={bad('protect', protect)}
        reason={why('protect')}
        onRetry={retry}
        action={t('overview.protect.action')}
        onAction={open('access')}
      >
        <StatusPill tone={POSTURE_TONE[p.posture]}>
          {t(`overview.protect.posture.${p.posture}`)}
        </StatusPill>
        <p className="text-sm font-medium text-foreground">
          {t('overview.protect.counts', {
            open: p.apps_open,
            protected: p.apps_protected,
          })}
        </p>
      </Card>
      <Card
        title={t('overview.certs.title')}
        tone={certTone}
        icon={CertificateGlassIcon}
        failed={bad('certs', certs)}
        reason={why('certs')}
        onRetry={retry}
        action={t('overview.certs.action')}
        onAction={open('certificates')}
      >
        {c.expiring.length > 0 ? (
          <ul className="grid gap-1.5 text-sm">
            {c.expiring.slice(0, 3).map((x) => {
              const s = expiryState(x.expires_at, now, c.warn_days)
              return (
                <li
                  key={x.id}
                  className="flex flex-wrap items-center gap-x-2 gap-y-0.5"
                >
                  <span className="min-w-0 font-medium break-all text-foreground">
                    {x.hostname}
                  </span>
                  <StatusPill
                    tone={s.state === 'expired' ? 'danger' : 'warning'}
                  >
                    {s.state === 'expired'
                      ? t('overview.certs.expired')
                      : t('overview.certs.days', { count: s.daysLeft })}
                  </StatusPill>
                </li>
              )
            })}
          </ul>
        ) : (
          <p className="text-sm font-medium text-foreground">
            {t('overview.certs.none', { count: c.warn_days })}
          </p>
        )}
      </Card>
      <Card
        title={t('overview.activity.title')}
        tone="neutral"
        icon={ActivityGlassIcon}
        failed={bad('activity', o.activity)}
        reason={why('activity')}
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
                    className="shrink-0 text-muted-foreground tabular-nums"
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
          <p className="text-sm font-medium text-foreground">
            {t('overview.activity.none')}
          </p>
        )}
      </Card>
    </div>
  )
}

// ref: 0c10e0531dbd
