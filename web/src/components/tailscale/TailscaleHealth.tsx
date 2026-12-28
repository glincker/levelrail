import { useTranslation } from 'react-i18next'
import {
  BoxGlassIcon,
  ExternalLinkGlassIcon,
  GlobeGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import { BrandTile } from '@/components/BrandLogoBadge'
import { PathDiagram, type PathState } from '@/components/kit/PathDiagram'
import { Button } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import type { TailscaleStatus } from '../../queries/tailscale'
import { healthState, type HealthState } from './healthState'
import { formatDate } from '@/lib/formatDate'

const ADMIN = 'https://login.tailscale.com/admin'

// Problems only the tailnet admin console can clear.
const FIX_LINKS: Record<string, string> = {
  needs_approval: `${ADMIN}/machines`,
  https_disabled: `${ADMIN}/dns`,
  funnel_not_allowed: `${ADMIN}/acls`,
  bad_tags: `${ADMIN}/acls`,
}

type Hops = [PathState, PathState, PathState, PathState]

const HOPS: Record<HealthState, Hops> = {
  off: ['idle', 'idle', 'idle', 'idle'],
  paused: ['idle', 'idle', 'idle', 'idle'],
  host: ['ok', 'ok', 'ok', 'idle'],
  connected: ['ok', 'ok', 'ok', 'ok'],
  connecting: ['idle', 'busy', 'busy', 'idle'],
  degraded: ['ok', 'ok', 'warn', 'idle'],
  error: ['idle', 'down', 'idle', 'idle'],
}

/** The state as one headline, the traffic path, and at most one primary action. */
export function TailscaleHealth({
  settings,
  busy,
  onTurnOn,
}: Readonly<{
  settings: TailscaleStatus
  busy: boolean
  onTurnOn: () => void
}>) {
  const { t } = useTranslation('tailscale')
  const state = healthState(settings)
  const [device, network, server, app] = HOPS[state]
  const node = settings.node ?? settings.host.node
  const served = settings.serves
  const open = served.find((s) => s.target === 'dashboard')?.url
  const isPublic = served.some((s) => s.public)
  const problem = settings.problem
  const fix = problem ? FIX_LINKS[problem] : undefined

  return (
    <div className="space-y-6">
      <div className="flex min-h-9 flex-wrap items-center justify-between gap-3">
        <p
          role="status"
          className="text-lg font-semibold text-balance text-foreground"
        >
          {problem
            ? t(`problem.${problem}`)
            : t(`health.${state}`, { tailnet: node?.tailnet ?? '' })}
        </p>
        {state === 'paused' ? (
          <Button type="button" disabled={busy} onClick={onTurnOn}>
            {t('health.turnOn')}
          </Button>
        ) : null}
        {fix ? (
          <Button
            render={<a href={fix} target="_blank" rel="noreferrer" />}
            nativeButton={false}
          >
            {t('health.fix')}
            <ExternalLinkGlassIcon size="1.4em" aria-hidden="true" />
          </Button>
        ) : null}
        {state === 'connected' && open ? (
          <Button
            render={<a href={open} target="_blank" rel="noreferrer" />}
            nativeButton={false}
          >
            {t('health.open')}
            <ExternalLinkGlassIcon size="1.4em" aria-hidden="true" />
          </Button>
        ) : null}
      </div>
      {settings.message && problem ? (
        <p className="text-sm text-tone-warning">{settings.message}</p>
      ) : null}
      {settings.commands?.length ? (
        <CodeBlock
          code={settings.commands.join('\n')}
          label={t('commands')}
          wrap
        />
      ) : null}
      <PathDiagram
        label={t('path.label')}
        stops={[
          {
            id: 'device',
            label: isPublic ? t('path.anyone') : t('path.device'),
            icon: <GlobeGlassIcon className="size-6" />,
            state: isPublic && device === 'ok' ? 'warn' : device,
          },
          {
            id: 'tailscale',
            label: 'Tailscale',
            detail: node?.addresses[0],
            icon: <BrandTile name="tailscale" label="Tailscale" size="sm" />, // i18n-ignore
            state: network,
          },
          {
            id: 'server',
            label: t('path.server'),
            detail: node?.name,
            icon: <ServerGlassIcon className="size-6" />,
            state: server,
          },
          {
            id: 'app',
            label: t('path.app'),
            detail: served.length
              ? served.map((s) => s.app ?? t('serve.dashboard')).join(', ')
              : undefined,
            icon: <BoxGlassIcon className="size-6" />,
            state: served.length ? app : 'idle',
          },
        ]}
      />
      {node?.expires_soon && node.expires_at ? (
        <p className="text-sm text-tone-warning">
          {t('expires', {
            date: formatDate(node.expires_at),
          })}
        </p>
      ) : null}
    </div>
  )
}
