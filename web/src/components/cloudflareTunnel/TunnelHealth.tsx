import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import type { LoggedRoute, TunnelState } from '@/queries/cloudflareTunnel'
import { cn } from '@/lib/utils'

const TONE: Record<TunnelState, string> = {
  connected: 'border-tone-success bg-tone-success-soft',
  connecting: 'border-border bg-muted/40',
  degraded: 'border-tone-warning-border bg-tone-warning-soft',
  error: 'border-destructive bg-muted/40',
  off: 'border-border bg-muted/40',
}

/** One headline and at most one primary action. */
export function TunnelHealth({
  state,
  routes,
  onTurnOn,
  busy,
}: Readonly<{
  state: TunnelState
  routes: LoggedRoute[]
  /** Set only when a token is saved and the connector is off. */
  onTurnOn?: () => void
  busy: boolean
}>) {
  const { t } = useTranslation('cloudflareTunnel')
  const failing = routes.filter((r) => r.error).length
  const first = routes[0]?.hostname
  return (
    <div
      role="status"
      className={cn(
        'flex flex-wrap items-center justify-between gap-3 rounded-xl border p-4',
        TONE[state],
      )}
    >
      <p className="text-base font-semibold text-foreground">
        {failing > 0
          ? t('health.failing', { count: failing })
          : t(`health.${state}`)}
      </p>
      {onTurnOn ? (
        <Button type="button" disabled={busy} onClick={onTurnOn}>
          {t('health.turnOn')}
        </Button>
      ) : null}
      {state === 'connected' && first ? (
        <Button
          render={
            <a href={`https://${first}`} target="_blank" rel="noreferrer" />
          }
          nativeButton={false}
        >
          {t('health.open')}
        </Button>
      ) : null}
      {state === 'degraded' && failing > 0 ? (
        <Button
          render={<a href="/hubs/cloudflare?tab=tunnels" />}
          nativeButton={false}
        >
          {t('health.fix')}
        </Button>
      ) : null}
    </div>
  )
}
