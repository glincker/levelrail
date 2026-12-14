import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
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
import { hubStepUpMessage } from '../../../hooks/useHubStepUp'
import { ScoreRing } from './ScoreRing'

const ProtectSheet = lazy(() => import('./ProtectSheet'))

const SEVERITY_RANK = { critical: 0, warn: 1, info: 2 } as const
const SEVERITY_BADGE = {
  critical: 'destructive',
  warn: 'warning',
  info: 'muted',
} as const

function Chip({ on, children }: Readonly<{ on?: boolean; children: string }>) {
  return (
    <li
      className={`rounded-full px-2.5 py-0.5 text-xs font-medium ${on ? 'bg-tone-success-soft text-tone-success' : 'bg-muted text-muted-foreground'}`}
    >
      {children}
    </li>
  )
}

function Facts({ status }: Readonly<{ status: ProtectStatus }>) {
  const { t } = useTranslation('cloudflareHub')
  const e = status.exposure
  return (
    <ul aria-label={t('protect.exposure')} className="flex flex-wrap gap-1.5">
      <Chip on={e.public_ports.length === 0}>
        {e.public_ports.length === 0
          ? t('protect.portsNone')
          : t('protect.ports', { ports: e.public_ports.join(', ') })}
      </Chip>
      <Chip on={e.behind_tunnel}>
        {e.behind_tunnel ? t('protect.tunnelOn') : t('protect.tunnelOff')}
      </Chip>
      <Chip on={e.behind_access}>
        {e.behind_access ? t('protect.accessOn') : t('protect.accessOff')}
      </Chip>
      <Chip on={e.tls === 'valid'}>{t(`protect.tls.${e.tls}`)}</Chip>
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
              : e.message,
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
  if (status.isPending || isProtectAbsent(status.error)) return null
  if (status.isError) {
    return (
      <p role="alert" className="text-xs text-destructive">
        {status.error.message}
      </p>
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
      { onError: (e) => setError(hubStepUpMessage(e, t)) },
    )
  }
  return (
    <section
      aria-label={t('protect.title')}
      className="flex flex-wrap items-center gap-x-5 gap-y-3 rounded-xl bg-muted/40 p-3"
    >
      <ScoreRing score={s.score} />
      <div className="grid min-w-56 flex-1 gap-2">
        <h3 className="text-sm font-semibold">{t('protect.title')}</h3>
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
        ) : null}
      </div>
      {open ? (
        <Suspense fallback={null}>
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
