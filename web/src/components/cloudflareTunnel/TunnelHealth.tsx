import { useTranslation } from 'react-i18next'
import {
  CableGlassIcon,
  ExternalLinkGlassIcon,
  GlobeGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon } from '@/components/BrandIcon'
import { PathDiagram, type PathState } from '@/components/kit'
import { Button } from '@/components/ui/button'
import type { LoggedRoute, TunnelState } from '@/queries/cloudflareTunnel'

type Hop = 'visitor' | 'cloudflare' | 'tunnel' | 'server'

// Where the path breaks for each state; the first stop is the public internet.
const HOPS: Record<TunnelState, Record<Hop, PathState>> = {
  connected: { visitor: 'ok', cloudflare: 'ok', tunnel: 'ok', server: 'ok' },
  connecting: {
    visitor: 'idle',
    cloudflare: 'busy',
    tunnel: 'busy',
    server: 'idle',
  },
  degraded: { visitor: 'ok', cloudflare: 'ok', tunnel: 'ok', server: 'warn' },
  error: {
    visitor: 'idle',
    cloudflare: 'idle',
    tunnel: 'down',
    server: 'idle',
  },
  off: { visitor: 'idle', cloudflare: 'idle', tunnel: 'idle', server: 'idle' },
}

/** The state as one headline, the traffic path, and at most one primary action. */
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
  const { t: tPath } = useTranslation('tunnelPublish')
  const failing = routes.filter((r) => r.error).length
  const first = routes[0]?.hostname
  const hops = HOPS[state]
  return (
    <div className="space-y-6">
      <div className="flex min-h-9 flex-wrap items-center justify-between gap-3">
        <p
          role="status"
          className="text-lg font-semibold text-balance text-foreground"
        >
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
            <ExternalLinkGlassIcon size="1.4em" aria-hidden="true" />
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
      <PathDiagram
        label={tPath('path.label')}
        stops={[
          {
            id: 'visitor',
            label: tPath('path.visitor'),
            icon: <GlobeGlassIcon className="size-6" />,
            state: hops.visitor,
          },
          {
            id: 'cloudflare',
            label: tPath('path.cloudflare'),
            icon: <BrandIcon name="cloudflare" className="size-7" />,
            state: hops.cloudflare,
          },
          {
            id: 'tunnel',
            label: tPath('path.tunnel'),
            icon: <CableGlassIcon className="size-6" />,
            state: hops.tunnel,
          },
          {
            id: 'server',
            label: tPath('path.server'),
            icon: <ServerGlassIcon className="size-6" />,
            state: hops.server,
          },
        ]}
      />
    </div>
  )
}
