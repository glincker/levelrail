import type { FileRouteTypes } from '@/routeTree.gen'
import { useAwsStatus } from '@/queries/awsHub'
import { useCloudflareHub } from '@/queries/cloudflareHub'
import { useDoStatus } from '@/queries/digitaloceanHub'
import { useHetznerStatus } from '@/queries/hetznerHub'
import type { HubHealth } from '@/queries/hubs'

export type HubStatus =
  'connected' | 'degraded' | 'not-connected' | 'loading' | 'error'

/** Maps one row of GET /api/v1/hubs to the badge state. */
export function hubStatusFromHealth(h: HubHealth): HubStatus {
  if (h.status === 'degraded') return 'degraded'
  if (h.status === 'ok' && h.connected) return 'connected'
  return 'not-connected'
}

export interface HubDefinition {
  id: string
  /** Brand name, shown as is and never translated. */
  name: string
  /** Brand mark key for BrandTile. */
  brand: string
  to: FileRouteTypes['to']
  /** Key in the common namespace for the one line summary. */
  summaryKey:
    | 'hubs.summary.cloudflare'
    | 'hubs.summary.hetzner'
    | 'hubs.summary.aws'
    | 'hubs.summary.digitalocean'
  /** Listed but not openable yet; leave unset until a provider is announced. */
  comingSoon?: boolean
  /** Probe used only when the hubs endpoint is missing or has no row for this hub. */
  useStatus: () => HubStatus
}

function useCloudflareStatus(): HubStatus {
  const q = useCloudflareHub()
  if (q.isPending) return 'loading'
  if (q.isError) return 'error'
  return q.data.connected ? 'connected' : 'not-connected'
}

function useHetznerProbe(): HubStatus {
  const q = useHetznerStatus()
  if (q.isPending) return 'loading'
  if (q.isError) return 'error'
  return q.data.connected ? 'connected' : 'not-connected'
}

function useAwsProbe(): HubStatus {
  const q = useAwsStatus()
  if (q.isPending) return 'loading'
  if (q.isError) return 'error'
  return q.data.connected ? 'connected' : 'not-connected'
}

function useDoProbe(): HubStatus {
  const q = useDoStatus()
  if (q.isPending) return 'loading'
  if (q.isError) return 'error'
  return q.data.connected ? 'connected' : 'not-connected'
}

// Adding a provider is one entry here plus its route under /hubs.
export const HUBS: readonly HubDefinition[] = [
  {
    id: 'cloudflare',
    name: 'Cloudflare',
    brand: 'cloudflare',
    to: '/hubs/cloudflare',
    summaryKey: 'hubs.summary.cloudflare',
    useStatus: useCloudflareStatus,
  },
  {
    id: 'hetzner',
    name: 'Hetzner',
    brand: 'hetzner',
    to: '/hubs/hetzner',
    summaryKey: 'hubs.summary.hetzner',
    useStatus: useHetznerProbe,
  },
  {
    id: 'digitalocean',
    name: 'DigitalOcean',
    brand: 'digitalocean',
    to: '/hubs/digitalocean',
    summaryKey: 'hubs.summary.digitalocean',
    useStatus: useDoProbe,
  },
  {
    id: 'aws',
    name: 'AWS',
    brand: 'aws',
    to: '/hubs/aws',
    summaryKey: 'hubs.summary.aws',
    useStatus: useAwsProbe,
  },
]

// ref: 5744ebb6b694
