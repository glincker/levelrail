import { useTranslation } from 'react-i18next'
import {
  CableGlassIcon,
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleMinusGlassIcon,
  ExternalLinkGlassIcon,
  GlobeGlassIcon,
  ServerGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon } from '@/components/BrandIcon'
import { PathDiagram, type PathState } from '@/components/kit'
import { Button } from '@/components/ui/button'
import { useCloudflareConnected } from '@/hooks/useCloudflareSource'
import type { LoggedRoute, TunnelState } from '@/queries/cloudflareTunnel'
import { TUNNELS_URL } from './connectorCommands'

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

const MARKS = {
  ok: { Icon: CircleCheckGlassIcon, tone: 'text-tone-success' },
  warn: { Icon: TriangleAlertGlassIcon, tone: 'text-tone-warning' },
  down: { Icon: CircleAlertGlassIcon, tone: 'text-tone-danger' },
  busy: { Icon: CableGlassIcon, tone: 'text-tone-info' },
  idle: { Icon: CircleMinusGlassIcon, tone: 'text-foreground' },
}

const STATE_MARK: Record<TunnelState, keyof typeof MARKS> = {
  connected: 'ok',
  connecting: 'busy',
  degraded: 'warn',
  error: 'down',
  off: 'idle',
}

// Its own component so the hub is only asked when there is a route to add.
function AddRoute() {
  const { t } = useTranslation('cloudflareTunnel')
  const inHub = useCloudflareConnected()
  return (
    <Button
      nativeButton={false}
      render={
        inHub ? (
          <a href="/hubs/cloudflare?tab=tunnels" />
        ) : (
          <a href={TUNNELS_URL} target="_blank" rel="noreferrer" />
        )
      }
    >
      {t('health.addRoute')}
      {inHub ? null : <ExternalLinkGlassIcon size="1.4em" aria-hidden="true" />}
    </Button>
  )
}

/** The state as one headline, the traffic path, and at most one primary action. */
export function TunnelHealth({
  state,
  routes,
  routesKnown,
  onTurnOn,
  onRetry,
  busy,
}: Readonly<{
  state: TunnelState
  routes: LoggedRoute[]
  /** False while loading or when this account cannot read routes. */
  routesKnown: boolean
  /** Set only when a token is saved and the connector is off. */
  onTurnOn?: () => void
  /** Set only when the connector failed or never came up. */
  onRetry?: () => void
  busy: boolean
}>) {
  const { t } = useTranslation('cloudflareTunnel')
  const { t: tPath } = useTranslation('tunnelPublish')
  const failing = routes.filter((r) => r.error).length
  const first = routes[0]?.hostname
  const connected = state === 'connected'
  const noRoutes = connected && routesKnown && routes.length === 0
  const hops = noRoutes
    ? { ...HOPS.connected, server: 'warn' as const }
    : HOPS[state]
  const { Icon, tone } = MARKS[noRoutes ? 'warn' : STATE_MARK[state]]
  let headline = t(`health.${state}`)
  if (failing > 0) headline = t('health.failing', { count: failing })
  else if (noRoutes) headline = t('health.noRoutes')
  else if (connected && !first) headline = t('health.linked')
  return (
    <div className="space-y-6">
      <div className="flex min-h-9 flex-wrap items-center justify-between gap-3">
        <p
          role="status"
          className="flex items-center gap-2 text-lg font-semibold text-balance text-foreground"
        >
          <Icon aria-hidden="true" className={`size-6 shrink-0 ${tone}`} />
          {headline}
        </p>
        {onTurnOn ? (
          <Button type="button" disabled={busy} onClick={onTurnOn}>
            {t('health.turnOn')}
          </Button>
        ) : null}
        {onRetry ? (
          <Button type="button" disabled={busy} onClick={onRetry}>
            {t('health.retry')}
          </Button>
        ) : null}
        {noRoutes ? <AddRoute /> : null}
        {connected && first ? (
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
