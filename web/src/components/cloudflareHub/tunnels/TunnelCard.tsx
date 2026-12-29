import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  KeyGlassIcon,
  PencilGlassIcon,
  TrashGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatDate } from '@/lib/formatDate'
import { HostnameCheck } from '../mapping/HostnameCheck'
import { TunnelSteps } from './TunnelSteps'
import {
  useTunnelStatus,
  type Tunnel,
  type TunnelStatus,
} from '../../../queries/cloudflareTunnels'

const WHY = {
  down: 'tunnels.whyDown',
  inactive: 'tunnels.whyInactive',
  degraded: 'tunnels.whyDegraded',
} as const

const DOT: Record<TunnelStatus, string> = {
  healthy: 'bg-tone-success-solid',
  degraded: 'bg-tone-warning-solid',
  down: 'bg-tone-danger-solid',
  inactive: 'bg-tone-neutral-solid',
}

export function TunnelCard({
  tunnel,
  canWrite,
  onHostnames,
  onRun,
  onDelete,
}: Readonly<{
  tunnel: Tunnel
  canWrite: boolean
  onHostnames: () => void
  onRun: () => void
  onDelete: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const live = useTunnelStatus(tunnel.id).data
  const status = live?.status ?? tunnel.status
  const connectors = live?.connectors ?? tunnel.connectors
  const colos = [...new Set(connectors.map((c) => c.colo).filter(Boolean))]
  const editable = tunnel.managed && canWrite
  return (
    <li className="grid gap-2 rounded-xl bg-muted/40 p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span
          aria-hidden="true"
          className={`size-2 shrink-0 rounded-full ${DOT[status]}`}
        />
        <h3 className="min-w-0 text-sm font-medium break-all">{tunnel.name}</h3>
        <span className="text-xs text-muted-foreground">
          {t(`tunnels.status.${status}`)}
        </span>
        <Badge variant={tunnel.managed ? 'info' : 'muted'}>
          {tunnel.managed ? t('managed.levelrail') : t('tunnels.readOnly')}
        </Badge>
        <span className="text-xs text-muted-foreground">
          {formatDate(tunnel.created_at)}
        </span>
        {editable ? (
          <div className="ml-auto flex gap-1">
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={onHostnames}
            >
              <PencilGlassIcon />
              {t('tunnels.hostnamesBtn')}
            </Button>
            <Button type="button" size="sm" variant="ghost" onClick={onRun}>
              <KeyGlassIcon />
              {t('tunnels.runBtn')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              aria-label={t('tunnels.deleteTitle')}
              onClick={onDelete}
            >
              <TrashGlassIcon />
            </Button>
          </div>
        ) : null}
      </div>
      {status === 'healthy' ? null : (
        <p className="text-xs text-muted-foreground">{t(WHY[status])}</p>
      )}
      {editable ? (
        <TunnelSteps
          connected={connectors.length > 0}
          hostnames={tunnel.hostnames}
          onRun={onRun}
          onHostnames={onHostnames}
        />
      ) : null}
      <div className="flex flex-wrap items-center gap-1.5 text-xs">
        <span className="text-muted-foreground">
          {t('tunnels.connectors', { count: connectors.length })}
        </span>
        {colos.map((c) => (
          <Badge key={c} variant="muted">
            {c}
          </Badge>
        ))}
      </div>
      {tunnel.hostnames.length > 0 ? (
        <ul className="grid gap-0.5 font-mono text-xs">
          {tunnel.hostnames.map((h) => (
            <li
              key={`${h.hostname}${h.path ?? ''}`}
              className="flex flex-wrap items-center gap-2"
            >
              {h.cname_ok === false ? (
                <span
                  role="img"
                  aria-label={t('tunnels.cnameMissing')}
                  title={t('tunnels.cnameMissing')}
                >
                  <TriangleAlertGlassIcon className="size-3.5 text-tone-warning" />
                </span>
              ) : (
                <span
                  role="img"
                  aria-label={t('tunnels.cnameOk')}
                  title={t('tunnels.cnameOk')}
                >
                  <CheckGlassIcon className="size-3.5 text-tone-success" />
                </span>
              )}
              <span className="break-all">
                {h.hostname}
                {h.path ?? ''}
              </span>
              <span className="text-muted-foreground">{h.service}</span>
              <HostnameCheck hostname={h.hostname} />
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-xs text-muted-foreground">
          {t('tunnels.noHostnames')}
        </p>
      )}
    </li>
  )
}

// ref: 42b6f7138b88
