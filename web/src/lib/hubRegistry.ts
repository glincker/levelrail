import type { FileRouteTypes } from '@/routeTree.gen'
import { useCloudflareHub } from '@/queries/cloudflareHub'

export type HubStatus = 'connected' | 'not-connected' | 'loading' | 'error'

export interface HubDefinition {
  id: string
  /** Brand name, shown as is and never translated. */
  name: string
  /** Brand mark key for BrandTile. */
  brand: string
  to: FileRouteTypes['to']
  /** Key in the common namespace for the one line summary. */
  summaryKey: 'hubs.summary.cloudflare'
  /** Listed but not openable yet; leave unset until a provider is announced. */
  comingSoon?: boolean
  /** Connection state from the provider's own query. */
  useStatus: () => HubStatus
}

function useCloudflareStatus(): HubStatus {
  const q = useCloudflareHub()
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
]

// ref: 5744ebb6b694
