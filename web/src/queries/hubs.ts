import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { pollMs } from '../lib/pollTier'

// GET /api/v1/hubs: one health row per connected provider hub.
export interface HubHealth {
  id: string
  connected: boolean
  checked_at?: string | null
  features?: string[]
  status: 'ok' | 'degraded' | 'disconnected'
  error?: string
  // Present for root callers only; each counter may be absent.
  summary?: HubSummary
}

export interface HubSummary {
  zones?: number
  dns_records?: number
  tunnels?: number
  tunnels_healthy?: number
  drift_open?: number
  instances?: number
  security_groups?: number
  vpcs?: number
  hosted_zones?: number
}

export interface HubsResponse {
  hubs: HubHealth[]
}

export const hubsKey = ['hubs'] as const
const HUBS_POLL_MS = pollMs('steady')

/** A 404 means an older server without the route: null, never an error. */
export async function fetchHubs(
  signal?: AbortSignal,
): Promise<HubsResponse | null> {
  const res = await fetch('/api/v1/hubs', { signal })
  if (res.status === 404) return null
  if (!res.ok)
    throw new ApiError(res.status, `fetch hubs failed: ${res.status}`)
  const body = (await res.json()) as Partial<HubsResponse>
  return { hubs: Array.isArray(body.hubs) ? body.hubs : [] }
}

export function useHubs() {
  return useQuery({
    queryKey: hubsKey,
    retry: false,
    queryFn: ({ signal }) => fetchHubs(signal),
    refetchInterval: HUBS_POLL_MS,
  })
}

export function findHub(
  data: HubsResponse | null | undefined,
  id: string,
): HubHealth | undefined {
  return data?.hubs.find((h) => h.id === id)
}

// ref: 25dc551b051b
