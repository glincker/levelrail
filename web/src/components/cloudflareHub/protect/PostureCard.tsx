import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CertificateGlassIcon,
  LockGlassIcon,
  RouteGlassIcon,
  ShieldAlertGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import {
  isActiveRollout,
  isProtectAbsent,
  useProtectConfirm,
  useProtectRollback,
  useProtectStatus,
  type ProtectFinding,
  type ProtectStatus,
  type Rollout,
} from '../../../queries/cloudflareProtect'
import { ApiError } from '../../../lib/apiError'
import { isNoAccess, protectMessage } from './protectErrors'
import { ScoreRing } from './ScoreRing'
import type { Glyph } from '../overview/overviewTone'

const ProtectSheet = lazy(() => import('./ProtectSheet'))

const SEVERITY_RANK = { critical: 0, warn: 1, info: 2 } as const
const SEVERITY_BADGE = {
  critical: 'destructive',
  warn: 'warning',
  info: 'muted',
} as const

function Chip({
  on,
  icon: Icon,
  children,
}: Readonly<{ on?: boolean; icon: Glyph; children: string }>) {
  return (
    <li
      className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium ${on ? 'border-tone-success-border bg-tone-success-soft text-tone-success' : 'border-border bg-muted text-muted-foreground'}`}
    >
      <Icon aria-hidden="true" className="size-3.5" />
      {children}
    </li>
  )
}

function Facts({ status }: Readonly<{ status: ProtectStatus }>) {
  const { t } = useTranslation('cloudflareHub')
  const e = status.exposure
  return (
    <ul aria-label={t('protect.exposure')} className="flex flex-wrap gap-1.5">
      <Chip
        on={e.public_ports.length === 0}
        icon={
          e.public_ports.length === 0 ? CheckGlassIcon : ShieldAlertGlassIcon
        }
      >
        {e.public_ports.length === 0
          ? t('protect.portsNone')
          : t('protect.ports', { ports: e.public_ports.join(', ') })}
      </Chip>
      <Chip on={e.behind_tunnel} icon={RouteGlassIcon}>
        {e.behind_tunnel ? t('protect.tunnelOn') : t('protect.tunnelOff')}
      </Chip>
      <Chip on={e.behind_access} icon={LockGlassIcon}>
        {e.behind_access ? t('protect.accessOn') : t('protect.accessOff')}
      </Chip>
      <Chip on={e.tls === 'valid'} icon={CertificateGlassIcon}>
        {t(`protect.tls.${e.tls}`)}
      </Chip>
    </ul>
  )
}

function Findings({ items }: Readonly<{ items: ProtectFinding[] }>) {
  const { t } = useTranslation('cloudflareHub')
  const top = [...items]
    .sort((a, b) => SEVERITY_RANK[a.severity] - SEVERITY_RANK[b.severity])
    .slice(0, 3)
  if (top.length === 0) {
    return (
      <p className="text-xs text-muted-foreground">{t('protect.noFindings')}</p>
    )
  }
  return (
    <ul aria-label={t('protect.findings')} className="grid gap-1">
      {top.map((f) => (
        <li key={f.id} className="flex items-start gap-2 text-sm">
          <Badge variant={SEVERITY_BADGE[f.severity]}>
            {t(`protect.severity.${f.severity}`)}
          </Badge>
          <span className="min-w-0 break-words">
            {f.title}
            <span className="block text-xs text-muted-foreground">
              {f.detail}
            </span>
          </span>
        </li>
      ))}
    </ul>
  )
}

// Shown only when the dashboard was opened through the rollout's own host,
// so the confirm request proves the new path works.
export function ConfirmButton({ rollout }: Readonly<{ rollout: Rollout }>) {
  const { t } = useTranslation('cloudflareHub')
  const confirm = useProtectConfirm()
  const [error, setError] = useState('')
  if (
    rollout.state !== 'pending_verify' ||
    window.location.hostname !== rollout.confirm_host
  ) {
    return null
  }
  const onClick = () => {
    setError('')
    confirm.mutate(
      { rollout_id: rollout.id },
      {
        onError: (e) =>
          setError(
            e instanceof ApiError && e.code === 'confirm_wrong_path'
              ? t('protect.confirmWrongPath')
              : protectMessage(e, t),
          ),
      },
    )
  }
  return (
    <div className="grid gap-1">
      <Button size="sm" disabled={confirm.isPending} onClick={onClick}>
        {t('protect.confirm')}
      </Button>
      {error ? (
        <p role="alert" className="text-xs text-destructive">
          {error}
        </p>
      ) : null}
    </div>
  )
}

// Hidden quietly when the control plane has no protect endpoint (404 or 501).
export function PostureCard({
  canWrite,
  app,
}: Readonly<{ canWrite: boolean; app?: string }>) {
  const { t } = useTranslation('cloudflareHub')
  const status = useProtectStatus(true, app)
  const rollback = useProtectRollback()
  const [open, setOpen] = useState(false)
  const [error, setError] = useState('')
  if (isProtectAbsent(status.error)) return null
  if (status.isPending) {
    return (
      <section
        aria-label={t('protect.title')}
        aria-busy="true"
        className="flex items-center gap-4 rounded-xl border border-border bg-card p-4 shadow-card"
      >
        <Skeleton className="size-14 rounded-full" />
        <div className="grid flex-1 gap-2">
          <Skeleton className="h-4 w-40" />
          <Skeleton className="h-4 w-64 max-w-full" />
          <span role="status" className="sr-only">
            {t('protect.loading')}
          </span>
        </div>
      </section>
    )
  }
  if (status.isError) {
    if (isNoAccess(status.error)) {
      return (
        <p role="status" className="text-xs text-muted-foreground">
          {t('protect.noAccess')}
        </p>
      )
    }
    return (
      <div
        role="alert"
        className="flex flex-wrap items-center gap-3 rounded-xl bg-muted/40 p-3 text-sm"
      >
        <span>{t('protect.loadError')}</span>
        <Button
          size="sm"
          variant="outline"
          disabled={status.isFetching}
          onClick={() => void status.refetch()}
        >
          {t('protect.retry')}
        </Button>
      </div>
    )
  }
  const s = status.data
  const rollout = s.rollout
  const active = isActiveRollout(rollout)
  const suggests = s.findings.some((f) => f.suggestion === 'protect')
  const doRollback = () => {
    setError('')
    rollback.mutate(
      { rollout_id: rollout?.id },
      { onError: (e) => setError(protectMessage(e, t)) },
    )
  }
  return (
    <section
      aria-label={t('protect.title')}
      className="flex flex-wrap items-center gap-x-6 gap-y-3 rounded-xl border border-border bg-card p-4 text-card-foreground shadow-card"
    >
      <ScoreRing score={s.score} />
      <div className="grid min-w-56 flex-1 gap-2">
        <h3 className="text-sm font-semibold text-foreground">
          {t('protect.title')}
        </h3>
        <p className="text-base font-semibold text-foreground">
          {t(
            s.score >= 80
              ? 'protect.verdict.good'
              : s.score >= 50
                ? 'protect.verdict.fair'
                : 'protect.verdict.poor',
          )}
        </p>
        <Facts status={s} />
        <Findings items={s.findings} />
        {error ? (
          <p role="alert" className="text-xs text-destructive">
            {error}
          </p>
        ) : null}
      </div>
      <div className="flex flex-col items-end gap-2">
        {active ? (
          <>
            <Badge variant="warning">
              {t(`protect.state.${rollout.state}`)}
            </Badge>
            <ConfirmButton rollout={rollout} />
            <div className="flex gap-2">
              <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
                {t('protect.continue')}
              </Button>
              <Button
                size="sm"
                variant="destructive"
                disabled={!canWrite || rollback.isPending}
                onClick={doRollback}
              >
                {t('protect.rollback')}
              </Button>
            </div>
          </>
        ) : suggests ? (
          <Button size="sm" disabled={!canWrite} onClick={() => setOpen(true)}>
            {t('protect.protect')}
          </Button>
        ) : (
          <Button
            size="sm"
            variant="outline"
            disabled={!canWrite}
            onClick={() => setOpen(true)}
          >
            {t('protect.reviewSetup')}
          </Button>
        )}
      </div>
      {open ? (
        <Suspense
          fallback={
            <span role="status" className="sr-only">
              {t('protect.loading')}
            </span>
          }
        >
          <ProtectSheet
            status={s}
            canWrite={canWrite}
            app={app}
            onClose={() => setOpen(false)}
          />
        </Suspense>
      ) : null}
    </section>
  )
}

// ref: 169b7a50a5c2
