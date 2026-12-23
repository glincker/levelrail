import {
  CheckGlassIcon,
  CircleXGlassIcon,
  ServerGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { BrandIcon, isBrandIconName } from '../BrandIcon'
import { useNow } from '../../hooks/useNow'
import { nodeProviderBrand } from '../../lib/providerBrands'
import type { NodeResource } from '../../types/nodeDetail'
import type { NodeResourceUsage } from '../../types/fleetResourceUsage'
import {
  diskPercent,
  heartbeatAgeSeconds,
  isHeartbeatStale,
  memoryPercent,
  pressureLevel,
} from './pressureLevels'

type Health = 'online' | 'pressure' | 'offline' | 'pending'

const HEALTH_CLASS: Record<Health, string> = {
  online:
    'ring-tone-success-border bg-tone-success-soft text-tone-success shadow-[0_0_14px_-4px_var(--tone-success-solid)]',
  pressure:
    'ring-tone-warning-border bg-tone-warning-soft text-tone-warning shadow-[0_0_14px_-4px_var(--tone-warning-solid)]',
  offline:
    'ring-tone-danger-border bg-tone-danger-soft text-tone-danger shadow-[0_0_14px_-4px_var(--tone-danger-solid)]',
  pending: 'ring-border bg-transparent text-muted-foreground',
}

// Tick matches the heartbeat label so the live halo drops when an agent goes quiet.
const HEALTH_TICK_MS = 5000

function healthOf(
  node: NodeResource,
  usage: NodeResourceUsage | undefined,
): Health {
  if (node.status === 'offline') return 'offline'
  if (node.status !== 'online') return 'pending'
  const levels = [
    usage?.host_cpu_busy_percent ?? null,
    memoryPercent(usage),
    diskPercent(usage),
  ].map((p) => (p === null ? 'ok' : pressureLevel(p)))
  return levels.some((l) => l !== 'ok') ? 'pressure' : 'online'
}

/** Round status glyph for a server row: ring colour is the health, halo pulses when live. */
export function NodeHealthGlyph({
  node,
  usage,
}: {
  node: NodeResource
  usage?: NodeResourceUsage
}) {
  const { t } = useTranslation('nodes')
  const nowMs = useNow(HEALTH_TICK_MS)
  const health = healthOf(node, usage)
  const live =
    health === 'online' &&
    !isHeartbeatStale(heartbeatAgeSeconds(node.last_seen_at, nowMs))
  const brand = node.provider ? nodeProviderBrand(node.provider) : ''
  const healthText =
    health === 'pressure' ? t('row.healthPressure') : t(`status.${node.status}`)
  return (
    <span
      role="img"
      aria-label={t('row.healthLabel', { name: node.name, status: healthText })}
      data-health={health}
      data-live={live ? '' : undefined}
      className={`relative grid size-9 shrink-0 place-items-center rounded-full ring-1 ring-inset ${HEALTH_CLASS[health]}`}
    >
      <ServerGlassIcon aria-hidden="true" className="size-[18px]" />
      <span
        aria-hidden="true"
        className="absolute -top-1 -right-1 grid size-4 place-items-center rounded-full bg-card shadow-sm"
      >
        {health === 'online' ? (
          <CheckGlassIcon className="size-3 text-tone-success" />
        ) : health === 'pressure' ? (
          <TriangleAlertGlassIcon className="size-3 text-tone-warning" />
        ) : health === 'offline' ? (
          <CircleXGlassIcon className="size-3 text-tone-danger" />
        ) : (
          <span className="size-1.5 rounded-full bg-muted-foreground/50" />
        )}
      </span>
      {brand && isBrandIconName(brand) ? (
        <span
          aria-hidden="true"
          className="absolute -right-1 -bottom-1 grid size-4 place-items-center rounded-full bg-card shadow-sm ring-2 ring-card"
        >
          <BrandIcon name={brand} className="size-2.5" />
        </span>
      ) : null}
    </span>
  )
}

// ref: 31879d6ba8c6
